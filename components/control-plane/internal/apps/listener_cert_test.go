package apps

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
)

type testIssuer struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

func newTestIssuer(t *testing.T) testIssuer {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "gateway CA"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(365 * 24 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return testIssuer{cert, key}
}

func (i testIssuer) leaf(t *testing.T, dns string, notAfter time.Time) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), DNSNames: []string{dns}, NotBefore: time.Now().Add(-time.Hour), NotAfter: notAfter, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, tpl, i.cert, &key.PublicKey, i.key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
}

func (i testIssuer) pool() *x509.CertPool {
	p := x509.NewCertPool()
	p.AddCert(i.cert)
	return p
}

// Verifies: OSG-SVCX-26.01
func TestClassifyListener(t *testing.T) {
	now := time.Now()
	ca := newTestIssuer(t)
	current := ca.leaf(t, "*."+testDomain, now.Add(60*24*time.Hour))
	earlier := ca.leaf(t, "*."+testDomain, now.Add(20*24*time.Hour))
	expiring := ca.leaf(t, "*."+testDomain, now.Add(23*time.Hour))
	future := ca.leaf(t, "*."+testDomain, now.Add(60*24*time.Hour))
	future.Leaf.NotBefore = now.Add(time.Hour)
	for _, tc := range []struct {
		name    string
		served  *x509.Certificate
		current []byte
		want    listenerState
	}{
		{"current leaf", current.Leaf, current.Leaf.Raw, listenerCurrent},
		{"earlier leaf still valid", earlier.Leaf, current.Leaf.Raw, listenerRenewed},
		{"leaf expires inside the window", expiring.Leaf, current.Leaf.Raw, listenerInvalid},
		{"current leaf expires inside the window", expiring.Leaf, expiring.Leaf.Raw, listenerInvalid},
		{"leaf not yet valid", future.Leaf, current.Leaf.Raw, listenerInvalid},
		{"no served leaf", nil, current.Leaf.Raw, listenerUnknown},
		{"no current leaf", current.Leaf, nil, listenerUnknown},
	} {
		if got := classifyListener(tc.served, tc.current, now); got != tc.want {
			t.Errorf("%s: got %s want %s", tc.name, got, tc.want)
		}
	}
	if !listenerCurrent.serves() || !listenerRenewed.serves() || listenerInvalid.serves() || listenerUnknown.serves() {
		t.Fatal("only current and renewed listeners serve")
	}
	if listenerCurrent.restartReason() != "" || listenerUnknown.restartReason() != "" || listenerRenewed.restartReason() != ReasonListenerCertificateRenewed || listenerInvalid.restartReason() != ReasonListenerCertificateUnverified {
		t.Fatal("restart reasons")
	}
}

// The check completes a real TLS 1.3 handshake and separates a rejected
// certificate or key exchange from a check that could not run.
// Verifies: OSG-SVCX-26.01
func TestVerifiedLeafHandshake(t *testing.T) {
	ca, other := newTestIssuer(t), newTestIssuer(t)
	sni := "web-demo." + testDomain
	good := ca.leaf(t, "*."+testDomain, time.Now().Add(48*time.Hour))
	for _, tc := range []struct {
		name     string
		cert     tls.Certificate
		roots    *x509.CertPool
		curves   []tls.CurveID
		rejected bool
	}{
		{name: "verified hybrid", cert: good, roots: ca.pool()},
		{name: "untrusted issuer", cert: other.leaf(t, "*."+testDomain, time.Now().Add(48*time.Hour)), roots: ca.pool(), rejected: true},
		{name: "wrong name", cert: ca.leaf(t, "*.other.example", time.Now().Add(48*time.Hour)), roots: ca.pool(), rejected: true},
		{name: "classical key exchange", cert: good, roots: ca.pool(), curves: []tls.CurveID{tls.X25519}, rejected: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// A buffered connection, like the port-forward stream; an
			// unbuffered pipe deadlocks when the client sends an alert.
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = l.Close() }()
			go func() {
				server, err := l.Accept()
				if err != nil {
					return
				}
				s := tls.Server(server, &tls.Config{Certificates: []tls.Certificate{tc.cert}, MinVersion: tls.VersionTLS13, CurvePreferences: tc.curves})
				_ = s.Handshake()
				_ = s.Close()
			}()
			client, err := net.Dial("tcp", l.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = client.Close() }()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			chain, err := verifiedLeaf(ctx, client, sni, tc.roots)
			if tc.rejected {
				if !errors.Is(err, errListenerVerification) {
					t.Fatalf("want rejection, got %v", err)
				}
				return
			}
			if err != nil || len(chain) == 0 || !chain[0].Equal(tc.cert.Leaf) {
				t.Fatalf("chain %v err %v", chain, err)
			}
		})
	}
	// A transport failure is not a certificate rejection.
	client, server := net.Pipe()
	_ = server.Close()
	if _, err := verifiedLeaf(t.Context(), client, sni, ca.pool()); err == nil || errors.Is(err, errListenerVerification) {
		t.Fatalf("transport failure classified as rejection: %v", err)
	}
}

func listenerFixture(t *testing.T, gid string) (Gateway, *core.Namespace, *core.Pod, string) {
	t.Helper()
	g, _ := discoveryGateway("openshell-"+gid, "managed")
	ns := &core.Namespace{ObjectMeta: meta.ObjectMeta{Name: g.Namespace, Labels: map[string]string{"openshell.ai/managed-by": "openshell", "openshell.ai/gateway-id": gid, "openshell.ai/sandbox-workspace": "default"}}}
	image := "registry.example/supervisor@sha256:" + strings.Repeat("a", 64)
	p := &core.Pod{ObjectMeta: meta.ObjectMeta{Namespace: g.Namespace, Name: "supervisor", UID: "old", Labels: map[string]string{"openshell.ai/boundary-role": "supervisor", "openshell.ai/managed-by": "openshell", "openshell.ai/gateway-id": gid, "openshell.ai/sandbox-id": "stable"}, OwnerReferences: []meta.OwnerReference{{Kind: "Sandbox", APIVersion: "agents.x-k8s.io/v1beta1", Name: "demo"}}}, Spec: core.PodSpec{Containers: []core.Container{{Name: "supervisor", Env: []core.EnvVar{{Name: "OPENSHELL_APP_LISTENER_ENABLED", Value: "true"}}}}}, Status: core.PodStatus{Conditions: []core.PodCondition{{Type: core.PodReady, Status: core.ConditionTrue}}, ContainerStatuses: []core.ContainerStatus{{Name: "supervisor", Ready: true, ImageID: image}}}}
	return g, ns, p, image
}

// A host is served only after its supervisor's served certificate is
// verified; an unverified or unchecked listener withholds the host.
// Verifies: OSG-SVCX-26.02
func TestVerifiedServicesWithholdUntilChecked(t *testing.T) {
	const gid = "deadbeefdeadbeef"
	g, ns, p, _ := listenerFixture(t, gid)
	ca := newTestIssuer(t)
	current := ca.leaf(t, "*."+testDomain, time.Now().Add(60*24*time.Hour))
	trust := &core.Secret{ObjectMeta: meta.ObjectMeta{Namespace: g.GatewayNamespace, Name: listener}, Data: map[string][]byte{"tls.crt": pemCert(current.Leaf), "ca.crt": pemCert(ca.cert)}}
	host := "web-demo." + testDomain
	r := route{Host: host, IP: "10.0.0.5", PodName: p.Name, PodUID: string(p.UID), Gateway: g}
	for _, tc := range []struct {
		name   string
		served *x509.Certificate
		err    error
		serve  bool
		state  listenerState
	}{
		{name: "current", served: current.Leaf, serve: true, state: listenerCurrent},
		{name: "renewed", served: ca.leaf(t, "*."+testDomain, time.Now().Add(20*24*time.Hour)).Leaf, serve: true, state: listenerRenewed},
		{name: "expiring", served: ca.leaf(t, "*."+testDomain, time.Now().Add(time.Hour)).Leaf, state: listenerInvalid},
		{name: "rejected", err: errListenerVerification, state: listenerInvalid},
		{name: "unreachable", err: errors.New("stream reset"), state: listenerUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probed := make(chan string, 4)
			c := &controller{kube: fake.NewSimpleClientset(ns, p, trust), listenerProbe: func(_ context.Context, pod *core.Pod, sni string, _ *x509.CertPool) ([]*x509.Certificate, error) {
				probed <- pod.Name + "/" + sni
				if tc.served == nil {
					return nil, tc.err
				}
				return []*x509.Certificate{tc.served}, tc.err
			}}
			services, withheld := c.verifiedServices(t.Context(), g, []route{r}, time.Now())
			if len(services) != 0 || withheld[host] != ReasonListenerCertificate {
				t.Fatalf("served before the check: %v %v", services, withheld)
			}
			if got := <-probed; got != p.Name+"/"+host {
				t.Fatalf("probe target %s", got)
			}
			waitListener(t, c, p.UID, tc.state)
			services, withheld = c.verifiedServices(t.Context(), g, []route{r}, time.Now())
			if tc.serve != (len(services) == 1 && len(withheld) == 0) || (!tc.serve && withheld[host] != ReasonListenerCertificate) {
				t.Fatalf("serve %v: %v %v", tc.serve, services, withheld)
			}
			// A replaced pod is checked again; results for pods that back
			// no route are dropped.
			c.verifiedServices(t.Context(), g, nil, time.Now())
			if c.listenerStateOf(p.UID) != listenerUnknown {
				t.Fatal("result for a pod without a route kept")
			}
		})
	}
}

// A supervisor that serves a renewed or unverified certificate is reported
// for a same-image restart, and the restart treats it as the original pod.
// Verifies: OSG-SVCX-26.03
func TestListenerCertificateRestart(t *testing.T) {
	const gid = "deadbeefdeadbeef"
	g, ns, p, image := listenerFixture(t, gid)
	cm := &core.ConfigMap{ObjectMeta: meta.ObjectMeta{Namespace: g.GatewayNamespace, Name: "openshell-gateway-config"}, Data: map[string]string{"gateway.toml": "[openshell.drivers.kubernetes]\nsupervisor_image = \"" + image + "\""}}
	reviewed := "stable:old:" + digestID(image)
	for _, tc := range []struct {
		state  listenerState
		reason string
		// unchecked: no completed check yet, as after a controller restart.
		unchecked bool
	}{{listenerRenewed, ReasonListenerCertificateRenewed, false}, {listenerInvalid, ReasonListenerCertificateUnverified, false}, {listenerCurrent, "", false}, {listenerUnknown, "", true}} {
		t.Run(tc.state.String(), func(t *testing.T) {
			stopped := false
			checks := map[types.UID]*listenerCheck{p.UID: {gateway: g.Name, state: tc.state, at: time.Now()}}
			if tc.unchecked {
				checks = nil
			}
			c := &controller{kube: fake.NewSimpleClientset(ns, p, cm), enabled: map[string]bool{g.Name: true}, connected: map[string]bool{g.Name: true},
				listenerChecks: checks,
				restart: func(_ context.Context, _, _, _, _, _ string, mayStop bool) (string, error) {
					stopped = mayStop
					return "starting", nil
				}}
			list, err := c.supervisors(t.Context(), g)
			if err != nil || len(list) != 1 || list[0].certificate != tc.reason || list[0].restartAllowed != (tc.reason != "") {
				t.Fatalf("observed %+v %v", list, err)
			}
			done := make(chan *pb.SupervisorRestart, 1)
			c.restartOne(t.Context(), g, &pb.SupervisorRestart{Version: reviewed, Sandbox: "demo", Operation: "op", State: "restarting"}, done)
			out := <-done
			if tc.reason != "" && (out.State != "starting" || !stopped) {
				t.Fatalf("certificate restart not issued: %+v", out)
			}
			if tc.unchecked && (out.State != "restarting" || stopped) {
				t.Fatalf("restart decided before the certificate was checked: %+v", out)
			}
			if tc.reason == "" && !tc.unchecked && (out.State != "failed" || stopped) {
				t.Fatalf("listener with a current certificate restarted: %+v", out)
			}
		})
	}
}

// The listener Certificate overlaps old and new leaves.
// Verifies: OSG-SVCX-26.04
func TestListenerCertificateLifetime(t *testing.T) {
	d, err := time.ParseDuration(listenerCertificateDuration)
	if err != nil {
		t.Fatal(err)
	}
	renew, err := time.ParseDuration(listenerCertificateRenewBefore)
	if err != nil {
		t.Fatal(err)
	}
	if renew < 7*24*time.Hour || renew >= d || renew <= listenerCertificateMinValid {
		t.Fatalf("renewBefore %s must leave restart time inside duration %s", renew, d)
	}
}

func pemCert(c *x509.Certificate) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})
}

func checkRunning(c *controller, uid types.UID) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	check := c.listenerChecks[uid]
	return check != nil && check.running
}

func waitListener(t *testing.T, c *controller, uid types.UID, want listenerState) {
	t.Helper()
	deadline := time.Now().Add(3 * listenerCertificateTimeout)
	for c.listenerStateOf(uid) != want || checkRunning(c, uid) {
		if time.Now().After(deadline) {
			t.Fatalf("state %s, want %s", c.listenerStateOf(uid), want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func recheckListener(c *controller, uid types.UID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.listenerChecks[uid].at = time.Time{}
}

// A check that cannot run keeps the verified result of the same pod, but
// re-verifies the served chain against the current trust root, so a
// rotated root withholds the host (emergency revocation).
// Verifies: OSG-SVCX-26.02, OSG-SVCX-26.05
func TestListenerResultSurvivesFailedCheckButNotRevocation(t *testing.T) {
	const gid = "deadbeefdeadbeef"
	g, ns, p, _ := listenerFixture(t, gid)
	ca, replacement := newTestIssuer(t), newTestIssuer(t)
	served := ca.leaf(t, "*."+testDomain, time.Now().Add(60*24*time.Hour))
	trust := &core.Secret{ObjectMeta: meta.ObjectMeta{Namespace: g.GatewayNamespace, Name: listener}, Data: map[string][]byte{"tls.crt": pemCert(served.Leaf), "ca.crt": pemCert(ca.cert)}}
	kube := fake.NewSimpleClientset(ns, p, trust)
	// mode 0 verifies, 1 fails at once, 2 hangs until the check times out.
	var mode atomic.Int32
	c := &controller{kube: kube, listenerProbe: func(ctx context.Context, _ *core.Pod, _ string, roots *x509.CertPool) ([]*x509.Certificate, error) {
		switch mode.Load() {
		case 1:
			return nil, errors.New("stream reset")
		case 2:
			<-ctx.Done()
			return nil, ctx.Err()
		}
		if _, err := served.Leaf.Verify(x509.VerifyOptions{Roots: roots}); err != nil {
			return nil, errors.Join(errListenerVerification, err)
		}
		return []*x509.Certificate{served.Leaf}, nil
	}}
	host := "web-demo." + testDomain
	r := route{Host: host, IP: "10.0.0.5", PodName: p.Name, PodUID: string(p.UID), Gateway: g}
	c.verifiedServices(t.Context(), g, []route{r}, time.Now())
	waitListener(t, c, p.UID, listenerCurrent)

	mode.Store(1)
	recheckListener(c, p.UID)
	c.verifiedServices(t.Context(), g, []route{r}, time.Now())
	time.Sleep(50 * time.Millisecond)
	waitListener(t, c, p.UID, listenerCurrent)
	if services, _ := c.verifiedServices(t.Context(), g, []route{r}, time.Now()); len(services) != 1 {
		t.Fatal("a failed check withheld a verified supervisor")
	}

	// Rotate the trust root and reissue the listener certificate. Each probe
	// outcome starts from a verified result for the old root.
	original := trust.Data
	reissued := replacement.leaf(t, "*."+testDomain, time.Now().Add(90*24*time.Hour))
	rotated := map[string][]byte{"tls.crt": pemCert(reissued.Leaf), "ca.crt": pemCert(replacement.cert)}
	check := func(m int32, data map[string][]byte, want listenerState) {
		t.Helper()
		trust.Data = data
		if _, err := kube.CoreV1().Secrets(g.GatewayNamespace).Update(t.Context(), trust, meta.UpdateOptions{}); err != nil {
			t.Fatal(err)
		}
		mode.Store(m)
		recheckListener(c, p.UID)
		c.verifiedServices(t.Context(), g, []route{r}, time.Now())
		time.Sleep(50 * time.Millisecond)
		waitListener(t, c, p.UID, want)
	}
	for _, m := range []int32{1, 2, 0} {
		check(0, original, listenerCurrent)
		check(m, rotated, listenerInvalid)
		if services, withheld := c.verifiedServices(t.Context(), g, []route{r}, time.Now()); len(services) != 0 || withheld[host] != ReasonListenerCertificate {
			t.Fatalf("leaf from a revoked root served (probe mode %d)", m)
		}
	}
}

// Verifies: OSG-SVCX-26.02, OSG-SVCX-26.05
func TestReverifyListener(t *testing.T) {
	ca, other := newTestIssuer(t), newTestIssuer(t)
	sni := "web-demo." + testDomain
	served := ca.leaf(t, "*."+testDomain, time.Now().Add(60*24*time.Hour))
	renewed := ca.leaf(t, "*."+testDomain, time.Now().Add(90*24*time.Hour))
	expiring := ca.leaf(t, "*."+testDomain, time.Now().Add(time.Hour))
	g := Gateway{Name: "g"}
	for _, tc := range []struct {
		name    string
		leaf    *x509.Certificate
		sni     string
		current []byte
		pool    *x509.CertPool
		want    listenerState
	}{
		{"current", served.Leaf, sni, served.Leaf.Raw, ca.pool(), listenerCurrent},
		{"renewed", served.Leaf, sni, renewed.Leaf.Raw, ca.pool(), listenerRenewed},
		{"rotated root", served.Leaf, sni, served.Leaf.Raw, other.pool(), listenerInvalid},
		{"other host", served.Leaf, "web.other.example", served.Leaf.Raw, ca.pool(), listenerInvalid},
		{"expiring", expiring.Leaf, sni, expiring.Leaf.Raw, ca.pool(), listenerInvalid},
		{"expiring without material", expiring.Leaf, sni, nil, nil, listenerInvalid},
		{"valid without material", served.Leaf, sni, nil, nil, listenerRenewed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := reverifyListener(t.Context(), g, []*x509.Certificate{tc.leaf}, tc.sni, tc.current, tc.pool, listenerRenewed); got != tc.want {
				t.Fatalf("state %s, want %s", got, tc.want)
			}
		})
	}
}

// A replaced pod or a missing listener Secret drops the cached chain, so a
// later failed check cannot keep serving it.
// Verifies: OSG-SVCX-26.02
func TestListenerCheckForgetsChain(t *testing.T) {
	for _, remove := range []string{"pod", "secret"} {
		t.Run(remove, func(t *testing.T) {
			g, ns, p, _ := listenerFixture(t, "deadbeefdeadbeef")
			ca := newTestIssuer(t)
			served := ca.leaf(t, "*."+testDomain, time.Now().Add(60*24*time.Hour))
			trust := &core.Secret{ObjectMeta: meta.ObjectMeta{Namespace: g.GatewayNamespace, Name: listener}, Data: map[string][]byte{"tls.crt": pemCert(served.Leaf), "ca.crt": pemCert(ca.cert)}}
			kube := fake.NewSimpleClientset(ns, p, trust)
			var fail atomic.Bool
			c := &controller{kube: kube, listenerProbe: func(context.Context, *core.Pod, string, *x509.CertPool) ([]*x509.Certificate, error) {
				if fail.Load() {
					return nil, errors.New("stream reset")
				}
				return []*x509.Certificate{served.Leaf}, nil
			}}
			host := "web-demo." + testDomain
			r := route{Host: host, IP: "10.0.0.5", PodName: p.Name, PodUID: string(p.UID), Gateway: g}
			c.verifiedServices(t.Context(), g, []route{r}, time.Now())
			waitListener(t, c, p.UID, listenerCurrent)

			var err error
			if remove == "pod" {
				err = kube.CoreV1().Pods(g.Namespace).Delete(t.Context(), p.Name, meta.DeleteOptions{})
			} else {
				err = kube.CoreV1().Secrets(g.GatewayNamespace).Delete(t.Context(), listener, meta.DeleteOptions{})
			}
			if err != nil {
				t.Fatal(err)
			}
			fail.Store(true)
			recheckListener(c, p.UID)
			c.verifiedServices(t.Context(), g, []route{r}, time.Now())
			time.Sleep(50 * time.Millisecond)
			waitListener(t, c, p.UID, listenerUnknown)
			if c.listenerChecked(p.UID) {
				t.Fatal("cached chain kept after the " + remove + " was removed")
			}
			if services, withheld := c.verifiedServices(t.Context(), g, []route{r}, time.Now()); len(services) != 0 || withheld[host] != ReasonListenerCertificate {
				t.Fatalf("host served after the %s was removed", remove)
			}
		})
	}
}

// Verifies: OSG-SVCX-26.06
func TestBoundOffline(t *testing.T) {
	now := time.Now()
	recent, old := now.Add(-time.Minute), now.Add(-listenerCertificateOfflineMax)
	for _, tc := range []struct {
		name              string
		state             listenerState
		verified, failing time.Time
		podSide           bool
		want              listenerState
	}{
		{"recent cached current", listenerCurrent, recent, recent, true, listenerCurrent},
		{"recent cached renewed", listenerRenewed, recent, recent, true, listenerRenewed},
		{"old cached current", listenerCurrent, old, recent, true, listenerInvalid},
		{"cached without handshake", listenerRenewed, time.Time{}, recent, true, listenerInvalid},
		{"new failures", listenerUnknown, time.Time{}, recent, true, listenerUnknown},
		{"lasting failures", listenerUnknown, time.Time{}, old, true, listenerInvalid},
		{"invalid stays", listenerInvalid, recent, recent, true, listenerInvalid},
		{"old cached, controller side", listenerCurrent, old, recent, false, listenerUnknown},
		{"lasting failures, controller side", listenerUnknown, time.Time{}, old, false, listenerUnknown},
		{"recent cached, controller side", listenerCurrent, recent, recent, false, listenerCurrent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := boundOffline(tc.state, tc.verified, tc.failing, now, tc.podSide); got != tc.want {
				t.Fatalf("state %s, want %s", got, tc.want)
			}
		})
	}
}

func ageListener(c *controller, uid types.UID, by time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	check := c.listenerChecks[uid]
	if !check.verifiedAt.IsZero() {
		check.verifiedAt = check.verifiedAt.Add(-by)
	}
	if !check.failingSince.IsZero() {
		check.failingSince = check.failingSince.Add(-by)
	}
	check.at = time.Time{}
}

// A pod whose handshakes keep failing (a TLS alert, a refused port, a denied
// pod stream) does not keep a cached result forever: after the offline
// limit it is invalid, its host stays withheld and the owner is offered a
// restart. A completed handshake clears the failure.
// Verifies: OSG-SVCX-26.06
func TestListenerFailuresBecomeInvalid(t *testing.T) {
	g, ns, p, _ := listenerFixture(t, "deadbeefdeadbeef")
	ca := newTestIssuer(t)
	served := ca.leaf(t, "*."+testDomain, time.Now().Add(60*24*time.Hour))
	trust := &core.Secret{ObjectMeta: meta.ObjectMeta{Namespace: g.GatewayNamespace, Name: listener}, Data: map[string][]byte{"tls.crt": pemCert(served.Leaf), "ca.crt": pemCert(ca.cert)}}
	var fail, denied atomic.Bool
	c := &controller{kube: fake.NewSimpleClientset(ns, p, trust), listenerProbe: func(context.Context, *core.Pod, string, *x509.CertPool) ([]*x509.Certificate, error) {
		if denied.Load() {
			return nil, errors.Join(errListenerStream, errors.New("pods \"supervisor\" is forbidden"))
		}
		if fail.Load() {
			return nil, errors.New("remote error: tls: internal error")
		}
		return []*x509.Certificate{served.Leaf}, nil
	}}
	host := "web-demo." + testDomain
	r := route{Host: host, IP: "10.0.0.5", PodName: p.Name, PodUID: string(p.UID), Gateway: g}
	run := func(want listenerState) {
		t.Helper()
		c.verifiedServices(t.Context(), g, []route{r}, time.Now())
		time.Sleep(50 * time.Millisecond)
		waitListener(t, c, p.UID, want)
	}

	// Never verified: unknown at first, invalid once failures last.
	fail.Store(true)
	run(listenerUnknown)
	if c.listenerStateOf(p.UID).restartReason() != "" {
		t.Fatal("restart offered on the first failure")
	}
	ageListener(c, p.UID, listenerCertificateOfflineMax)
	run(listenerInvalid)
	if c.listenerStateOf(p.UID).restartReason() != ReasonListenerCertificateUnverified {
		t.Fatal("no restart offered for a listener that never verified")
	}

	// A completed handshake clears the failure.
	fail.Store(false)
	recheckListener(c, p.UID)
	run(listenerCurrent)

	// Verified, then failing: the cached chain serves only within the limit.
	fail.Store(true)
	recheckListener(c, p.UID)
	run(listenerCurrent)
	ageListener(c, p.UID, listenerCertificateOfflineMax)
	run(listenerInvalid)
	if services, withheld := c.verifiedServices(t.Context(), g, []route{r}, time.Now()); len(services) != 0 || withheld[host] != ReasonListenerCertificate {
		t.Fatal("host served past the offline limit")
	}
	recheckListener(c, p.UID)
	run(listenerInvalid)

	// A denied pod stream is a controller-side fault: the host is withheld
	// past the limit, but no restart is offered.
	fail.Store(false)
	recheckListener(c, p.UID)
	run(listenerCurrent)
	denied.Store(true)
	recheckListener(c, p.UID)
	run(listenerCurrent)
	ageListener(c, p.UID, listenerCertificateOfflineMax)
	run(listenerUnknown)
	if c.listenerStateOf(p.UID).restartReason() != "" {
		t.Fatal("restart offered for a controller-side failure")
	}
	if services, _ := c.verifiedServices(t.Context(), g, []route{r}, time.Now()); len(services) != 0 {
		t.Fatal("host served past the offline limit after denied streams")
	}
}

// A gateway that leaves the fleet drops its listener certificate results,
// including a check still running, and records no new check afterwards.
func TestDeletedGatewayDropsListenerChecks(t *testing.T) {
	gone := Gateway{Name: "gone", GatewayNamespace: "openshell-gone"}
	kept := Gateway{Name: "kept", GatewayNamespace: "openshell-kept"}
	c := &controller{listenerChecks: map[types.UID]*listenerCheck{
		"idle":    {gateway: gone.Name, state: listenerCurrent},
		"running": {gateway: gone.Name, running: true},
		"other":   {gateway: kept.Name, state: listenerCurrent},
	}}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	c.manage(ctx, nil, nil, Config{}, gone, nil)
	if len(c.listenerChecks) != 1 || c.listenerChecks["other"] == nil {
		t.Fatalf("listener checks after deletion: %v", c.listenerChecks)
	}
	if got := c.listenerStateFor(ctx, gone, "pod", "late", "host.example", time.Now()); got != listenerUnknown || c.listenerChecks["late"] != nil {
		t.Fatalf("a cancelled gateway recorded a check: %v", got)
	}
}
