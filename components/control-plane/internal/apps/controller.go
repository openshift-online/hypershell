// Package apps implements opt-in supervisor discovery for a co-located Envoy.
// Discovery is a controller loop. Application bodies never cross this API.
package apps

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/hybridtls"

	"github.com/coreos/go-oidc/v3/oidc"
	auth "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"
	"github.com/openshift-online/hypershell/components/control-plane/internal/keycloak"
	dm "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/datamodelv1"
	pb "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/openshellv1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

type Config struct {
	// LocalAuthorization is a deployment setting, never a gateway input.
	LocalAuthorization bool `json:"-"`

	SystemNamespace, PodCIDR, ProxyImage, IssuerIP string
	AdminID, AdminSecretFile                       string
	Domain, Issuer, IssuerCA                       string
	Gateways                                       []Gateway
	// Application Gateway gates (OSG-SVCX-21). TLSEnforcementApproval
	// records the approved support exception for the custom TLS
	// enforcement configuration; empty keeps exposure unavailable.
	GatewayName, GatewayNamespace, ListenerName string
	TLSEnforcementApproval                      string
	// AuthorizationTLSDir holds tls.crt, tls.key and ca.crt of the
	// controller's authorization listener that the application Gateway
	// calls for every request (OSG-SVCX-24), and client/tls.crt,
	// client/tls.key and client/ca.crt of the client certificate the
	// listener requires from the Gateway. Defaults to
	// /etc/hypershell-service-authz.
	AuthorizationTLSDir string
	// ServiceAccountName is the controller's own ServiceAccount in
	// SystemNamespace, the only subject of its namespace-scoped grants
	// (OSG-SVCX-27). Defaults to hypershell-controller.
	ServiceAccountName string
}
type Gateway struct {
	allWorkspaces                                                      bool // only set by managed fleet admission
	InlineCA, AuthName, AuthIP                                         string
	AuthClient                                                         *http.Client `json:"-"`
	GatewayNamespace                                                   string
	Name, Namespace, Endpoint, Workspace, Credentials, AppCA, ClientID string
	AuthPort                                                           int
}
type route struct {
	workspaceUID                types.UID
	Generation                  string
	PodName, PodUID, SandboxID  string
	Host, IP, Version           string
	Workspace, Sandbox, Service string
	Gateway                     Gateway
	Until                       time.Time
}
type controller struct {
	edgeChanged              chan struct{}
	edgeApplied              map[string]string
	edgePods, edgeNamespaces *edgeWatch
	readyWorkspaces          map[string]map[string]types.UID
	pending                  map[string]*gatewayEvents
	routeSlots, manageSlots  chan struct{}
	podReads                 supervisorReads
	restart                  RestartSandbox
	syncExpiry               map[string]time.Time
	auth.UnimplementedAuthorizationServer
	mu        sync.RWMutex
	health    map[string]*discoveryHealth
	connected map[string]bool
	managed   bool
	enabled   map[string]bool
	proxies   map[string]Gateway
	disabled  map[string]bool
	public    map[string]string
	index     map[string]route
	views     map[string][]route
	verifiers map[string]*oidc.IDTokenVerifier
	domain    string
	kube      kubernetes.Interface
	// Application Gateway runtime (OSG-SVCX-21 to OSG-SVCX-25).
	appGateway        bool
	inspection        *activeConfirmer
	ingress           *ingress
	clusterGeneration uint64
	clusterChecked    bool
	clusterReason     string
	records           map[string]routingRecord
	exposure          map[string][2]string
	served            map[string]bool
	servedBy          map[string]string
	// Served supervisor listener certificates (OSG-SVCX-26), by pod UID.
	listenerProbe  ListenerProbe
	listenerChecks map[types.UID]*listenerCheck
	// Last accepted discovery reader certificate, by gateway (OSG-SVXT-07).
	readers readerCache
	// Last log time of a dropped unreportable route, by gateway.
	unreportableMu     sync.Mutex
	unreportableLogged map[string]time.Time
}

func roots(path string) (*x509.CertPool, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(b) {
		return nil, fmt.Errorf("invalid CA at %s", path)
	}
	return pool, nil
}

// Hostname follows openshell-core::app_listener::service_route_hash_label.
func hostname(gateway, workspace, sandbox, service, domain string) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{gateway, workspace, sandbox, service}, "\x00")))
	return strings.ToLower(base32.StdEncoding.EncodeToString(sum[:10])) + "." + domain
}

func (c *controller) replace(ctx context.Context, g Gateway, s *pb.ServiceRouteSnapshot) error {
	if s == nil {
		return errors.New("missing discovery snapshot")
	}
	var next []route
	allowed := map[string]map[string]observedSupervisor{}
	uids := map[string]types.UID{}
	for _, r := range s.Routes {
		ep := r.GetEndpoint()
		ip, err := netip.ParseAddr(ep.GetHost())
		if r == nil || err != nil || !ip.IsGlobalUnicast() || ep.Port != 9443 || r.Workspace == "" || r.Sandbox == "" || r.InstallationVersion == "" || !r.ExpiresAt.IsValid() || !g.allWorkspaces && g.Workspace != "" && r.Workspace != g.Workspace || r.Hostname != hostname(g.Name, r.Workspace, r.Sandbox, r.Name, c.domain) {
			continue
		}
		if !reportableNames(r.Workspace, r.Sandbox, r.Name) {
			c.logUnreportable(ctx, g.Name, r.Workspace, r.Sandbox)
			continue
		}
		scoped := g
		if g.allWorkspaces {
			var ok bool
			scoped, ok = workspaceGateway(g, r.Workspace)
			if !ok {
				continue
			}
		}
		if _, seen := allowed[scoped.Namespace]; !seen {
			allowed[scoped.Namespace] = nil
			if g.allWorkspaces {
				ns, err := c.kube.CoreV1().Namespaces().Get(ctx, scoped.Namespace, meta.GetOptions{})
				if err != nil || !ownsWorkspace(scoped, ns) {
					continue
				}
				uids[scoped.Namespace] = ns.UID
			}
			allowed[scoped.Namespace], err = c.supervisorIPs(ctx, scoped)
			if err != nil {
				if !g.allWorkspaces {
					return err
				}
				slog.WarnContext(ctx, "Could not verify workspace supervisors", "gateway", g.Name, "workspace", r.Workspace, "error", err)
				continue
			}
		}
		owner := allowed[scoped.Namespace][ip.String()]
		if owner.name != r.Sandbox || !owner.listener {
			continue
		}
		next = append(next, route{workspaceUID: uids[scoped.Namespace], Host: r.Hostname, IP: ip.String(), PodName: owner.pod, PodUID: owner.version, SandboxID: owner.id, Version: fmt.Sprintf("%s-%d", r.InstallationVersion, r.DeclarationRevision), Gateway: scoped, Until: r.ExpiresAt.AsTime(), Workspace: r.Workspace, Sandbox: r.Sandbox, Service: r.Name})
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.managed {
		h := c.healthLocked(g.Name)
		if h.disconnected || c.connected[g.Name] != c.enabled[g.Name] {
			c.inventoryChangedLocked(g.Name)
		}
		h.disconnected, h.last = false, time.Now()
		if ev := c.pending[g.Name]; ev != nil {
			if len(s.Routes) != 0 || !c.enabled[g.Name] {
				ev.emptySince = time.Time{}
			} else if ev.emptySince.IsZero() || !c.connected[g.Name] {
				ev.emptySince = h.last
				notify(ev.manage)
			}
		}
		c.connected[g.Name] = c.enabled[g.Name]
		if !c.enabled[g.Name] {
			next = nil
		}
	}
	now := time.Now()
	live := func(rs []route) bool {
		for _, r := range rs {
			if now.Before(r.Until) {
				return true
			}
		}
		return false
	}
	if e := c.pending[g.Name]; e != nil && live(c.views[g.Name]) != live(next) {
		notify(e.manage)
		notify(e.inventory)
	}
	c.views[g.Name] = next
	c.reindexLocked(time.Now())
	return nil
}

func (c *controller) reindexLocked(now time.Time) {
	// Rebuild the index on snapshot replacement. Never resolve a duplicate by
	// arrival order, including duplicates in the same snapshot.
	index := map[string]route{}
	seen := map[string]bool{}
	for _, rs := range c.views {
		for _, r := range rs {
			if !now.Before(r.Until) {
				continue
			}
			if seen[r.Host] {
				delete(index, r.Host)
				continue
			}
			seen[r.Host] = true
			// Discovery establishes demand. Only publish after the installation's
			// authentication proxy and verifier are ready.
			if c.managed && r.Gateway.Credentials == "" {
				if r.Gateway.allWorkspaces {
					uid, prepared := c.readyWorkspaces[r.Gateway.Name][r.Gateway.Namespace]
					if !prepared || uid != r.workspaceUID {
						continue
					}
				}
				g, ready := c.proxies[r.Gateway.Name]
				if !ready {
					continue
				}
				g.Namespace, g.Workspace = r.Gateway.Namespace, r.Workspace
				r.Gateway = g
			}
			previous := c.index[r.Host]
			if previous.Version == r.Version && now.Before(previous.Until) && previous.IP == r.IP && previous.PodUID == r.PodUID && previous.SandboxID == r.SandboxID {
				r.Generation = previous.Generation
			} else {
				r.Generation = rand.Text()
			}
			index[r.Host] = r
		}
	}
	for host, version := range c.public {
		if index[host].Version != version || index[host].Generation != c.index[host].Generation || !now.Before(c.index[host].Until) {
			delete(c.public, host)
		}
	}
	for host, r := range c.index {
		if index[host].Generation != r.Generation {
			c.signalLocked(r.Gateway.Name)
			delete(c.served, host)
			delete(c.servedBy, host)
		}
	}
	for host, r := range index {
		if old := c.index[host]; old.Generation != r.Generation {
			c.signalLocked(r.Gateway.Name)
		} else if !old.Until.Equal(r.Until) {
			// A late renewal can arrive after the advertised refresh deadline.
			// This only wakes the in-memory diff, never Kubernetes reconciliation.
			c.inventoryChangedLocked(r.Gateway.Name)
		}
	}
	c.index = index
}

func (c *controller) active(now time.Time) map[string]route {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := map[string]route{}
	for host, r := range c.index {
		if now.Before(r.Until) {
			out[host] = r
		}
	}
	return out
}

func (c *controller) lookup(host string) (route, bool, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	r, ok := c.index[host]
	return r, ok && time.Now().Before(r.Until), ok && c.public[host] == r.Version
}

func (c *controller) watch(ctx context.Context, g Gateway) error {
	if c.managed {
		defer func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.connected[g.Name] {
				c.connected[g.Name] = false
				c.inventoryChangedLocked(g.Name)
			}
		}()
	}
	return rotateDiscovery(ctx, func(ctx context.Context, send func(*pb.ServiceRouteSnapshot) error) error {
		return c.readDiscovery(ctx, g, send)
	}, func(s *pb.ServiceRouteSnapshot) error { return c.replace(ctx, g, s) })
}

func discoveryScope(g Gateway) *dm.WorkspaceSelector {
	scope := &dm.WorkspaceSelector{Selection: &dm.WorkspaceSelector_AllWorkspaces{AllWorkspaces: &dm.AllWorkspaces{}}}
	if !g.allWorkspaces && g.Workspace != "" {
		scope.Selection = &dm.WorkspaceSelector_Workspace{Workspace: g.Workspace}
	}
	return scope
}

func (c *controller) readDiscovery(ctx context.Context, g Gateway, send func(*pb.ServiceRouteSnapshot) error) error {
	if g.Credentials == "" {
		cert, pool, err := readerTLS(ctx, c.kube, g.GatewayNamespace)
		if err != nil {
			return fmt.Errorf("load discovery reader credentials for gateway %s: %w", g.Name, err)
		}
		return c.watchWithReader(ctx, g.Name, cert, time.Now(), func(cert tls.Certificate, accepted func()) error {
			return watchRoutes(ctx, g, cert, pool, send, accepted)
		})
	}
	cert, err := tls.LoadX509KeyPair(g.Credentials+"/tls.crt", g.Credentials+"/tls.key")
	var pool *x509.CertPool
	if err == nil {
		pool, err = roots(g.Credentials + "/ca.crt")
	}
	if err != nil {
		return fmt.Errorf("load discovery reader credentials for gateway %s: %w", g.Name, err)
	}
	return watchRoutes(ctx, g, cert, pool, send, func() {})
}

// watchRoutes streams service route snapshots of the gateway to send. It
// calls accepted once, before the first snapshot is sent.
func watchRoutes(ctx context.Context, g Gateway, cert tls.Certificate, pool *x509.CertPool, send func(*pb.ServiceRouteSnapshot) error, accepted func()) error {
	tc := &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: pool, Certificates: []tls.Certificate{cert}, VerifyConnection: hybridtls.Verify}
	conn, err := grpc.NewClient(g.Endpoint, grpc.WithTransportCredentials(credentials.NewTLS(tc)))
	if err != nil {
		return fmt.Errorf("connect to gateway %s discovery: %w", g.Name, err)
	}
	defer func() { _ = conn.Close() }()
	stream, err := pb.NewServiceDiscoveryClient(conn).WatchServiceRoutes(ctx, &pb.WatchServiceRoutesRequest{WorkspaceScope: discoveryScope(g)})
	if err != nil {
		return fmt.Errorf("watch service routes of gateway %s: %w", g.Name, err)
	}
	for first := true; ; first = false {
		msg, err := stream.Recv()
		if err != nil {
			return fmt.Errorf("receive service routes of gateway %s: %w", g.Name, err)
		}
		if first {
			accepted()
		}
		if err = send(msg.Snapshot); err != nil {
			return fmt.Errorf("apply service routes of gateway %s: %w", g.Name, err)
		}
	}
}

func Run(ctx context.Context, kube kubernetes.Interface, path string, conn grpc.ClientConnInterface, d dynamic.Interface, clusterID string, restart RestartSandbox) error {
	return RunWithReadiness(ctx, kube, path, conn, d, clusterID, restart, nil)
}

// RunWithReadiness is Run, and also publishes each application ingress
// evaluation to readiness for the gateway reconciler's cutover checks
// (OSG-SVXT-02 precondition 3).
func RunWithReadiness(ctx context.Context, kube kubernetes.Interface, path string, conn grpc.ClientConnInterface, d dynamic.Interface, clusterID string, restart RestartSandbox, readiness *Readiness) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var cfg Config
	if err = json.Unmarshal(b, &cfg); err != nil {
		return err
	}
	cfg.applyIngressDefaults()
	if err := cfg.configureLocalAuthorization(conn != nil); err != nil {
		return err
	}
	if conn != nil {
		return runManaged(ctx, kube, cfg, conn, &ingress{cfg: cfg, d: d, readiness: readiness}, clusterID, restart)
	}
	if gate := IngressGate(cfg); gate != "" {
		return fmt.Errorf("application ingress unavailable: %s", gate)
	}
	if !strings.HasPrefix(cfg.Issuer, "https://") || cfg.Domain == "" || len(cfg.Gateways) == 0 && cfg.ProxyImage == "" {
		return errors.New("apps domain, HTTPS issuer and gateways required")
	}
	ca, err := roots(cfg.IssuerCA)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: ca, MinVersion: tls.VersionTLS13, VerifyConnection: hybridtls.Verify}}}
	ctx = oidc.ClientContext(ctx, client)
	keys := oidc.NewRemoteKeySet(ctx, strings.TrimSuffix(cfg.Issuer, "/")+"/protocol/openid-connect/certs")
	c := &controller{restart: restart, managed: conn != nil, proxies: map[string]Gateway{}, disabled: map[string]bool{}, connected: map[string]bool{}, enabled: map[string]bool{}, public: map[string]string{}, kube: kube, domain: cfg.Domain, views: map[string][]route{}, verifiers: map[string]*oidc.IDTokenVerifier{}}
	valid := regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,62}$")
	clients := map[string]bool{}
	ports := map[int]bool{}
	for _, g := range cfg.Gateways {
		if !valid.MatchString(g.Name) || !valid.MatchString(g.Namespace) || g.AuthPort < 1024 || g.AuthPort > 65535 || g.ClientID == "" || clients[g.ClientID] || ports[g.AuthPort] || c.verifiers[g.Name] != nil {
			return errors.New("invalid or duplicate apps gateway")
		}
		clients[g.ClientID] = true
		ports[g.AuthPort] = true
		c.verifiers[g.Name] = oidc.NewVerifier(cfg.Issuer, keys, &oidc.Config{ClientID: g.ClientID})
	}
	for _, g := range cfg.Gateways {
		if conn != nil {
			if g.GatewayNamespace == "" || g.Workspace != "default" || g.Namespace != g.GatewayNamespace+"-default" {
				return errors.New("invalid service workspace")
			}
			go c.sync(ctx, conn, g)
		}
		go func() {
			for ctx.Err() == nil {
				if !c.isEnabled(g.Name) {
					select {
					case <-ctx.Done():
						return
					case <-time.After(time.Second):
						continue
					}
				}
				if err := c.watch(ctx, g); err != nil && !errors.Is(err, io.EOF) && ctx.Err() == nil {
					slog.WarnContext(ctx, "Application discovery stream closed", "gateway", g.Name, "error", err)
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Second):
				}
			}
		}()
	}
	l, err := net.Listen("tcp", "127.0.0.1:19001")
	if err != nil {
		return err
	}
	server := grpc.NewServer()
	auth.RegisterAuthorizationServer(server, c)
	defer server.Stop()
	done := make(chan error, 2)
	if conn == nil {
		go func() { done <- c.serveLocal(ctx) }()
	}
	if cfg.AdminID != "" {
		secret, err := os.ReadFile(cfg.AdminSecretFile)
		if err != nil {
			return err
		}
		serverURL, realm, ok := strings.Cut(cfg.Issuer, "/realms/")
		if !ok || realm == "" || strings.Contains(realm, "/") {
			return errors.New("invalid Keycloak issuer")
		}
		admin := keycloak.NewAppsClient(serverURL, realm, cfg.AdminID, strings.TrimSpace(string(secret)), client)
		go c.callbacks(ctx, admin, cfg.Gateways)
		if cfg.ProxyImage != "" && conn != nil && d != nil && clusterID != "" {
			go c.fleet(ctx, d, conn, clusterID, admin, cfg, keys, nil)
		}
	}
	go func() { done <- server.Serve(l) }()
	select {
	case <-ctx.Done():
		return nil
	case err := <-done:
		return err
	}
}

func (c *controller) supervisorIPs(ctx context.Context, g Gateway) (map[string]observedSupervisor, error) {
	allowed := map[string]observedSupervisor{}
	pods, err := c.kube.CoreV1().Pods(g.Namespace).List(ctx, meta.ListOptions{LabelSelector: "openshell.ai/boundary-role=supervisor"})
	if err != nil {
		return nil, err
	}
	for i := range pods.Items {
		p := &pods.Items[i]
		if owner, ok := identifySupervisor(p, g); ok {
			ip := p.Status.PodIP
			if _, duplicate := allowed[ip]; duplicate {
				owner = observedSupervisor{}
			}
			allowed[ip] = owner
		}
	}
	return allowed, nil
}

// A fresh snapshot alone cannot protect against IP reuse between renewals.
// Verify the live owner at authorization, including the pod incarnation.
func (c *controller) currentSupervisor(ctx context.Context, r route) bool {
	if r.PodName == "" || r.PodUID == "" || r.SandboxID == "" || r.Gateway.Namespace != r.Gateway.GatewayNamespace+"-"+r.Workspace || r.Workspace != r.Gateway.Workspace || (!r.Gateway.allWorkspaces && r.Workspace != "default") || (r.Gateway.allWorkspaces && workspaceOwner(r.Gateway.Namespace) != r.Gateway.GatewayNamespace) {
		return false
	}
	p := c.livePod(ctx, r.Gateway.Namespace, r.PodName)
	if p == nil || p.Status.PodIP != r.IP {
		return false
	}
	if c.verificationMode() == "enforce" {
		c.mu.RLock()
		proof := c.listenerChecks[c.listenerKey(r)]
		current := proof != nil && proof.state.serves() && proof.containerID != "" && proof.containerID == workload(p, "supervisor").ContainerID
		c.mu.RUnlock()
		if !current {
			return false
		}
	}
	owner, ok := identifySupervisor(p, r.Gateway)
	return ok && owner.listener && owner.id == r.SandboxID && owner.name == r.Sandbox && owner.version == r.PodUID
}

// newController builds the managed runtime: the identity-provider client,
// the key set for token verification and the controller state.
func newController(ctx context.Context, kube kubernetes.Interface, cfg Config, conn grpc.ClientConnInterface, restart RestartSandbox) (*controller, *keycloak.Client, oidc.KeySet, error) {
	ca, err := roots(cfg.IssuerCA)
	if err != nil {
		return nil, nil, nil, err
	}
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: ca, MinVersion: tls.VersionTLS13, VerifyConnection: hybridtls.Verify}}}
	keys := oidc.NewRemoteKeySet(oidc.ClientContext(ctx, client), strings.TrimSuffix(cfg.Issuer, "/")+"/protocol/openid-connect/certs")
	secret, err := os.ReadFile(cfg.AdminSecretFile)
	if err != nil {
		return nil, nil, nil, err
	}
	serverURL, realm, ok := strings.Cut(cfg.Issuer, "/realms/")
	if !ok || realm == "" || strings.Contains(realm, "/") {
		return nil, nil, nil, errors.New("invalid Keycloak issuer")
	}
	admin := keycloak.NewAppsClient(serverURL, realm, cfg.AdminID, strings.TrimSpace(string(secret)), client)
	c := &controller{restart: restart, managed: conn != nil, proxies: map[string]Gateway{}, disabled: map[string]bool{}, connected: map[string]bool{}, enabled: map[string]bool{}, public: map[string]string{}, kube: kube, domain: cfg.Domain, views: map[string][]route{}, verifiers: map[string]*oidc.IDTokenVerifier{}, records: map[string]routingRecord{}, exposure: map[string][2]string{}, served: map[string]bool{}, servedBy: map[string]string{}, listenerProbe: newListenerProbe(kube), listenerChecks: map[types.UID]*listenerCheck{}}
	return c, admin, keys, nil
}

func (cfg *Config) configureLocalAuthorization(managed bool) error {
	switch os.Getenv("HYPERSHELL_APPS_LOCAL_AUTHORIZATION") {
	case "", "false":
		cfg.LocalAuthorization = false
	case "true":
		if !managed || os.Getenv("HYPERSHELL_APPS_VERIFIER_MODE") != "enforce" {
			return errors.New("local authorization requires managed verifier enforcement")
		}
		cfg.LocalAuthorization = true
	default:
		return errors.New("invalid application local authorization setting")
	}
	return nil
}
