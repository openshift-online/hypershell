package apps

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/hybridtls"
	cpotel "github.com/openshift-online/hypershell/components/control-plane/internal/otel"

	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/transport/spdy"
	"k8s.io/streaming/pkg/httpstream"
)

// Supervisor listener certificate renewal (OSG-SVCX-26). A running
// OpenShell supervisor keeps the listener certificate it loaded at start;
// a renewed Secret does not change what the process serves. The controller
// therefore checks the certificate the process serves, never the Secret alone.
const (
	ReasonListenerCertificateRenewed    = "listener_certificate_renewed"
	ReasonListenerCertificateUnverified = "listener_certificate_unverified"

	// A served leaf that expires inside this window is withheld.
	listenerCertificateMinValid = 24 * time.Hour
	// Current and renewed results are checked again after this interval;
	// failed or unavailable checks retry sooner.
	listenerCertificateRecheck = 5 * time.Minute
	listenerCertificateRetry   = 30 * time.Second
	listenerCertificateTimeout = 5 * time.Second
	// A cached chain keeps a pod served for at most this long after its
	// last completed handshake, and a pod whose handshakes fail for this
	// long is invalid, not unknown, so the owner can restart it.
	listenerCertificateOfflineMax = 15 * time.Minute

	// The listener Certificate overlaps old and new leaves for 30 days so an
	// owner can restart a sandbox before the old leaf expires.
	listenerCertificateDuration    = "2160h"
	listenerCertificateRenewBefore = "720h"
)

type listenerState int

const (
	// listenerUnknown: not yet checked, or the check could not run.
	listenerUnknown listenerState = iota
	// listenerCurrent: serves the current leaf, valid beyond the window.
	listenerCurrent
	// listenerRenewed: serves a verified earlier leaf, valid beyond the window.
	listenerRenewed
	// listenerInvalid: fails verification or expires inside the window.
	listenerInvalid
)

func (s listenerState) serves() bool { return s == listenerCurrent || s == listenerRenewed }

// restartReason is the reason a supervisor with the listener needs a
// same-image restart, or "" when it needs none.
func (s listenerState) restartReason() string {
	switch s {
	case listenerRenewed:
		return ReasonListenerCertificateRenewed
	case listenerInvalid:
		return ReasonListenerCertificateUnverified
	}
	return ""
}

type listenerCheck struct {
	podUID      types.UID
	containerID string
	gateway     string
	state       listenerState
	at          time.Time
	running     bool
	// The chain the pod served at its last verified handshake, and the SNI
	// it was verified for. A pod serves the leaf it loaded at start or,
	// after a container restart, the current one, so a check that cannot
	// run re-verifies this chain instead of discarding the result.
	chain []*x509.Certificate
	sni   string
	// verifiedAt is the last completed handshake; failingSince is the first
	// failed check after it.
	verifiedAt   time.Time
	failingSince time.Time
}

// ListenerProbe returns the verified chain, leaf first, that a supervisor pod
// serves on its application listener for sni. It must verify the chain
// against roots, the hostname, TLS 1.3 and the hybrid key exchange.
type ListenerProbe func(ctx context.Context, pod *core.Pod, sni string, roots *x509.CertPool) ([]*x509.Certificate, error)

// listenerSlots bounds concurrent supervisor checks across all gateways.
var listenerSlots = make(chan struct{}, 8)

// errListenerVerification marks a completed handshake whose certificate or key
// exchange was rejected, as opposed to a check that could not run.
var errListenerVerification = errors.New("supervisor listener certificate rejected")

// errListenerStream marks a pod stream that could not be opened, for example
// one that the API server denies. The fault is on the controller side, so it
// never leads to a restart offer.
var errListenerStream = errors.New("supervisor pod stream unavailable")

// classifyListener compares the served leaf with the current listener leaf.
func classifyListener(served *x509.Certificate, current []byte, now time.Time) listenerState {
	if served == nil || len(current) == 0 {
		return listenerUnknown
	}
	if now.Before(served.NotBefore) || served.NotAfter.Sub(now) < listenerCertificateMinValid {
		return listenerInvalid
	}
	if sha256.Sum256(served.Raw) == sha256.Sum256(current) {
		return listenerCurrent
	}
	return listenerRenewed
}

func leafDER(pemBytes []byte) []byte {
	for {
		var block *pem.Block
		block, pemBytes = pem.Decode(pemBytes)
		if block == nil {
			return nil
		}
		if block.Type == "CERTIFICATE" {
			return block.Bytes
		}
	}
}

// Legacy entries are per pod. Verifier proofs also bind the host and
// route generation so that changing a declaration forces a fresh probe.
func (c *controller) listenerKey(r route) types.UID {
	if c.verificationMode() == "enforce" {
		return types.UID(r.PodUID + "/" + r.Host + "/" + r.Generation)
	}
	return types.UID(r.PodUID)
}

// verifiedServices keeps a host only while its supervisor serves a verified
// listener certificate that stays valid beyond the minimum window. Every
// other host is withheld (OSG-SVCX-26).
func (c *controller) verifiedServices(ctx context.Context, g Gateway, candidates []route, now time.Time) ([]appService, map[string]string) {
	var services []appService
	withheld := map[string]string{}
	live := map[types.UID]bool{}
	for _, r := range candidates {
		live[c.listenerKey(r)] = true
		if !c.listenerStateFor(ctx, r.Gateway, r.PodName, types.UID(r.PodUID), r.Host, now).serves() {
			withheld[r.Host] = ReasonListenerCertificate
			continue
		}
		services = append(services, appService{Host: r.Host, IP: r.IP, Generation: r.Generation, Workspace: r.Gateway.Workspace})
	}
	c.forgetListenerChecks(g, live)
	return services, withheld
}

// listenerStateFor returns the last result for the pod and starts a check when
// none is current. Callers treat every state except current and renewed as
// "do not serve".
func (c *controller) listenerStateFor(ctx context.Context, g Gateway, pod string, uid types.UID, sni string, now time.Time) listenerState {
	if uid == "" || pod == "" || sni == "" || ctx.Err() != nil {
		// A gateway that left the fleet records no new check.
		return listenerUnknown
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.clusterReason != "" {
		return listenerUnknown
	}
	if c.listenerChecks == nil {
		c.listenerChecks = map[types.UID]*listenerCheck{}
	}
	key := uid
	if c.verificationMode() == "enforce" {
		r, ok := c.index[sni]
		if !ok || r.PodUID != string(uid) || r.Generation == "" {
			return listenerUnknown
		}
		key = c.listenerKey(r)
	}
	check := c.listenerChecks[key]
	if check == nil {
		check = &listenerCheck{gateway: g.Name, podUID: uid}
		c.listenerChecks[key] = check
	}
	wait := listenerCertificateRetry
	if check.state.serves() {
		wait = listenerCertificateRecheck
	}
	if !check.running && (check.at.IsZero() || now.Sub(check.at) >= wait) && (c.listenerProbe != nil || c.verificationMode() == "enforce") {
		check.running = true
		go c.checkListener(ctx, g, pod, key, sni, check)
	}
	return check.state
}

// listenerStateOf returns the last result without starting a check.
func (c *controller) listenerStateOf(uid types.UID) listenerState {
	c.mu.RLock()
	defer c.mu.RUnlock()
	state := listenerUnknown
	for key, check := range c.listenerChecks {
		if (key == uid || check.podUID == uid) && check.state > state {
			state = check.state
		}
	}
	return state
}

// listenerChecked reports whether the pod has a result from a completed
// check, as opposed to a check that has not run yet.
func (c *controller) listenerChecked(uid types.UID) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for key, check := range c.listenerChecks {
		if (key == uid || check.podUID == uid) && (check.state != listenerUnknown || check.chain != nil) {
			return true
		}
	}
	return false
}

func (c *controller) checkListener(ctx context.Context, g Gateway, podName string, uid types.UID, sni string, started *listenerCheck) {
	chain, verifiedSNI, previous := started.chain, started.sni, started.state
	select {
	case listenerSlots <- struct{}{}:
		defer func() { <-listenerSlots }()
	case <-ctx.Done():
	}
	// Read the trust material on its own deadline, before the handshake, so
	// a handshake that runs out of time still leaves the material to verify
	// the cached chain against (OSG-SVCX-26.05).
	materialCtx, cancel := context.WithTimeout(ctx, listenerCertificateTimeout)
	current, pool, root, err := c.listenerMaterial(materialCtx, g)
	cancel()
	state := listenerUnknown
	// handshake: the pod completed a handshake that was classified.
	// settled: the failure says nothing about the pod (it is gone, or the
	// gateway has no trust material), so it never escalates to invalid.
	// local: the check failed on the controller side (trust material or pod
	// unreadable, pod stream not opened); a restart would not help.
	var handshake, settled, local bool
	var incarnation string
	switch {
	case errors.Is(err, errListenerMaterialMissing):
		// Nothing verifies without a trust root: withhold and forget.
		chain = nil
		settled = true
	case err != nil:
		local = true
		if chain != nil {
			state = reverifyListener(ctx, g, chain, verifiedSNI, nil, nil, previous)
		}
	default:
		probeCtx, cancel := context.WithTimeout(ctx, listenerCertificateTimeout)
		var served []*x509.Certificate
		var gone bool
		state, served, gone, local = c.probeListener(probeCtx, g, podName, started.podUID, sni, current, pool, root, &incarnation)
		cancel()
		handshake = served != nil || state == listenerInvalid
		if gone {
			chain = nil
			settled = true
		}
		if served != nil {
			chain, verifiedSNI = served, sni
		} else if !gone && state == listenerUnknown && chain != nil {
			state = reverifyListener(ctx, g, chain, verifiedSNI, current, pool, previous)
		}
	}
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if check := c.listenerChecks[uid]; check == started {
		switch {
		case handshake:
			check.verifiedAt, check.failingSince = now, time.Time{}
		case settled:
			check.verifiedAt, check.failingSince = time.Time{}, time.Time{}
		case check.failingSince.IsZero():
			check.failingSince = now
		}
		if !handshake && !settled {
			state = boundOffline(state, check.verifiedAt, check.failingSince, now, !local)
		}
		if e := c.pending[g.Name]; e != nil {
			notify(e.routes)
			notify(e.supervisors)
		}
		if check.state != state {
			slog.InfoContext(ctx, "Supervisor listener certificate checked", "gateway", g.Name, "pod", podName, "state", state.String())
		}
		if handshake || settled {
			check.containerID = incarnation
		}
		check.state, check.at, check.running = state, now, false
		check.chain, check.sni = chain, verifiedSNI
		if state == listenerInvalid {
			check.chain = nil
		}
	}
}

// probeListener returns the state and the verified chain of one handshake.
// gone reports that the pod no longer is the supervisor that was routed;
// local reports a failure on the controller side.
func (c *controller) probeListener(ctx context.Context, g Gateway, podName string, uid types.UID, sni string, current []byte, pool *x509.CertPool, root []byte, incarnation *string) (state listenerState, chain []*x509.Certificate, gone, local bool) {
	pod, err := c.kube.CoreV1().Pods(g.Namespace).Get(ctx, podName, meta.GetOptions{})
	if apierrors.IsNotFound(err) || (err == nil && pod.UID != uid) {
		return listenerUnknown, nil, true, false
	}
	if err != nil {
		slog.WarnContext(ctx, "Supervisor listener certificate check will retry", "gateway", g.Name, "pod", podName, "error", err)
		return listenerUnknown, nil, false, true
	}
	if _, ok := identifySupervisor(pod, g); !ok || (g.allWorkspaces && !c.liveWorkspace(ctx, g)) {
		return listenerUnknown, nil, true, false
	}
	served, err := c.listenerHandshake(ctx, pod, g, sni, pool, root)
	if errors.Is(err, errVerificationDenied) {
		return listenerUnknown, nil, true, true
	}
	if errors.Is(err, errListenerVerification) {
		slog.WarnContext(ctx, "Supervisor serves a listener certificate that fails verification", "gateway", g.Name, "pod", podName, "error", err)
		return listenerInvalid, nil, false, false
	}
	if err != nil || len(served) == 0 {
		slog.WarnContext(ctx, "Supervisor listener certificate check will retry", "gateway", g.Name, "pod", podName, "error", err)
		return listenerUnknown, nil, false, errors.Is(err, errListenerStream)
	}
	if c.verificationMode() == "enforce" {
		*incarnation = workload(pod, "supervisor").ContainerID
	}
	return classifyListener(served[0], current, time.Now()), served, false, false
}

// errListenerMaterialMissing reports that the listener Secret, its current
// leaf, or its trust root does not exist. Any other error is transient.
var errListenerMaterialMissing = errors.New("listener certificate material missing")

// listenerMaterial reads the current listener leaf and the gateway trust root.
func (c *controller) listenerMaterial(ctx context.Context, g Gateway) ([]byte, *x509.CertPool, []byte, error) {
	trust, err := c.kube.CoreV1().Secrets(g.GatewayNamespace).Get(ctx, listener, meta.GetOptions{})
	if apierrors.IsNotFound(err) {
		slog.WarnContext(ctx, "Supervisor listener certificate check has no listener Secret", "gateway", g.Name)
		return nil, nil, nil, fmt.Errorf("read listener secret: %w", errors.Join(errListenerMaterialMissing, err))
	}
	if err != nil {
		slog.WarnContext(ctx, "Supervisor listener certificate check will retry", "gateway", g.Name, "error", err)
		return nil, nil, nil, fmt.Errorf("read listener secret: %w", err)
	}
	current := leafDER(trust.Data["tls.crt"])
	pool := x509.NewCertPool()
	if len(current) == 0 || !pool.AppendCertsFromPEM(trust.Data["ca.crt"]) {
		slog.WarnContext(ctx, "Supervisor listener certificate check has no current listener material", "gateway", g.Name)
		return nil, nil, nil, errListenerMaterialMissing
	}
	return current, pool, trust.Data["ca.crt"], nil
}

// reverifyListener classifies the chain from the pod's last verified
// handshake when a new handshake could not run. It verifies the chain again
// against the current trust root and hostname, so a rotated root or an
// expiring leaf still withholds the host. Without a pool, after a transient
// failure to read the trust material, it keeps the previous state of a
// leaf that stays valid.
func reverifyListener(ctx context.Context, g Gateway, chain []*x509.Certificate, sni string, current []byte, pool *x509.CertPool, previous listenerState) listenerState {
	now := time.Now()
	leaf := chain[0]
	if now.Before(leaf.NotBefore) || leaf.NotAfter.Sub(now) < listenerCertificateMinValid {
		return listenerInvalid
	}
	if pool == nil {
		return previous
	}
	intermediates := x509.NewCertPool()
	for _, cert := range chain[1:] {
		intermediates.AddCert(cert)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: pool, Intermediates: intermediates, DNSName: sni, CurrentTime: now, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); err != nil {
		slog.WarnContext(ctx, "Supervisor listener certificate no longer verifies", "gateway", g.Name, "error", err)
		return listenerInvalid
	}
	return classifyListener(leaf, current, now)
}

// boundOffline limits how long a pod whose checks fail keeps its result.
// A re-verified cached chain serves for listenerCertificateOfflineMax after
// the last completed handshake. After that, and for a pod whose checks have
// failed that long, its routes stay withheld. When the last failure reached
// the pod (podSide), the pod is invalid and the owner is offered a restart;
// a controller-side failure leaves it unknown (OSG-SVCX-26.06).
func boundOffline(state listenerState, verifiedAt, failingSince time.Time, now time.Time, podSide bool) listenerState {
	lasting := state.serves() && (verifiedAt.IsZero() || now.Sub(verifiedAt) >= listenerCertificateOfflineMax) ||
		state == listenerUnknown && !failingSince.IsZero() && now.Sub(failingSince) >= listenerCertificateOfflineMax
	switch {
	case !lasting:
		return state
	case podSide:
		return listenerInvalid
	}
	return listenerUnknown
}

func (s listenerState) String() string {
	switch s {
	case listenerCurrent:
		return "current"
	case listenerRenewed:
		return "renewed"
	case listenerInvalid:
		return "invalid"
	}
	return "unknown"
}

// forgetListenerChecks drops this gateway's results for pods that no longer
// back a route.
func (c *controller) forgetListenerChecks(g Gateway, live map[types.UID]bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for uid, check := range c.listenerChecks {
		if check.gateway == g.Name && !live[uid] {
			delete(c.listenerChecks, uid)
		}
	}
}

// dropListenerChecksLocked drops every result of a gateway that left the
// fleet, including checks still running: a running check stores its result
// only into an entry that still exists. The caller holds c.mu.
func (c *controller) dropListenerChecksLocked(gateway string) {
	for uid, check := range c.listenerChecks {
		if check.gateway == gateway {
			delete(c.listenerChecks, uid)
		}
	}
}

// newListenerProbe builds the probe that reaches each supervisor's listener
// over an authenticated Kubernetes pod stream. No NetworkPolicy is opened and
// no application data is sent. Tests replace it.
var newListenerProbe = func(kube kubernetes.Interface) ListenerProbe {
	if kube == nil {
		return nil
	}
	config, err := rest.InClusterConfig()
	if err != nil {
		slog.Warn("Supervisor listener certificates cannot be checked outside the cluster; application routes stay withheld", "error", err)
		return nil
	}
	return func(ctx context.Context, pod *core.Pod, sni string, roots *x509.CertPool) ([]*x509.Certificate, error) {
		endpoint := kube.CoreV1().RESTClient().Post().Namespace(pod.Namespace).Resource("pods").Name(pod.Name).SubResource("portforward").URL()
		return servedListenerCertificate(ctx, config, endpoint, sni, roots)
	}
}

func servedListenerCertificate(ctx context.Context, config *rest.Config, endpoint *url.URL, sni string, roots *x509.CertPool) ([]*x509.Certificate, error) {
	conn, done, err := dialPortForward(ctx, config, endpoint)
	if err != nil {
		return nil, errors.Join(errListenerStream, err)
	}
	defer done()
	stream, err := forwardStream(conn, supervisorPort, 0)
	if err != nil {
		return nil, err
	}
	return verifiedLeaf(ctx, streamConn{stream}, sni, roots)
}

// verifiedLeaf runs one client handshake and returns the verified peer chain,
// leaf first.
// Curve and cipher lists stay unset (SEC-STD-05); hybridtls.Verify rejects a
// classical key exchange. Only a rejected certificate or key exchange is
// reported as errListenerVerification; any other failure means the check
// could not run.
func verifiedLeaf(ctx context.Context, raw net.Conn, sni string, roots *x509.CertPool) ([]*x509.Certificate, error) {
	client := tls.Client(raw, &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots, ServerName: sni, VerifyConnection: func(s tls.ConnectionState) error {
		if err := hybridtls.Verify(s); err != nil {
			return errors.Join(errListenerVerification, err)
		}
		return nil
	}})
	defer func() { _ = client.Close() }()
	if err := client.HandshakeContext(ctx); err != nil {
		cpotel.ServiceEvent(ctx, "supervisor_tls_failure", 1)
		var verify *tls.CertificateVerificationError
		if errors.As(err, &verify) {
			return nil, errors.Join(errListenerVerification, err)
		}
		return nil, err
	}
	peers := client.ConnectionState().PeerCertificates
	if len(peers) == 0 {
		return nil, errListenerVerification
	}
	return peers, nil
}

// dialPortForward opens an authenticated pod stream connection. done closes
// it; the connection also closes when ctx ends.
func dialPortForward(ctx context.Context, config *rest.Config, endpoint *url.URL) (httpstream.Connection, func(), error) {
	transport, upgrader, err := spdy.RoundTripperFor(config)
	if err != nil {
		return nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), nil)
	if err != nil {
		return nil, nil, err
	}
	const protocol = "portforward.k8s.io"
	conn, negotiated, err := spdy.NegotiateStreaming(upgrader, &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, req, protocol)
	if err != nil {
		return nil, nil, err
	}
	if negotiated != protocol {
		_ = conn.Close()
		return nil, nil, errors.New("unexpected Kubernetes streaming protocol")
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	return conn, func() {
		stop()
		_ = conn.Close()
	}, nil
}

func forwardStream(conn httpstream.Connection, port, id int) (httpstream.Stream, error) {
	h := http.Header{}
	h.Set(core.StreamType, core.StreamTypeError)
	h.Set(core.PortHeader, strconv.Itoa(port))
	h.Set(core.PortForwardRequestIDHeader, strconv.Itoa(id))
	errs, err := conn.CreateStream(h)
	if err != nil {
		return nil, err
	}
	_ = errs.Close()
	h.Set(core.StreamType, core.StreamTypeData)
	return conn.CreateStream(h)
}

// streamConn adapts a port-forward data stream to net.Conn for crypto/tls.
// Deadlines are enforced by closing the stream when the context ends.
type streamConn struct{ httpstream.Stream }

type pipeAddr struct{}

func (pipeAddr) Network() string { return "portforward" }
func (pipeAddr) String() string  { return "portforward" }

func (streamConn) LocalAddr() net.Addr              { return pipeAddr{} }
func (streamConn) RemoteAddr() net.Addr             { return pipeAddr{} }
func (streamConn) SetDeadline(time.Time) error      { return nil }
func (streamConn) SetReadDeadline(time.Time) error  { return nil }
func (streamConn) SetWriteDeadline(time.Time) error { return nil }
