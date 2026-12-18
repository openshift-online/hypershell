// Package appsedge authorizes requests using short-lived policy published
// by one installation's authenticated controller. It needs no cluster access.
package appsedge

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base32"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	auth "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"
	ep "github.com/envoyproxy/go-control-plane/envoy/service/ext_proc/v3"

	"github.com/openshift-online/hypershell/components/control-plane/internal/hybridtls"
)

// Config is provisioned locally, independently of policy updates.
type Config struct {
	Installation, Domain, Issuer string
	IssuerCA                     []byte
	ServiceEvent                 func(context.Context, string, int64)
}

// Snapshot replaces the entire installation's policy, including withdrawals.
// All deadlines are absolute. Transport retries cannot extend a lease.
type Snapshot struct {
	Installation string
	IssuedAt     time.Time
	Routes       []Route
}

// Route is one validated supervisor binding and its authorization deadline.
// ProxyCA contains only the gateway's public OAuth2 Proxy trust bundle.
type Route struct {
	Host, Gateway, Workspace, Sandbox, Service string
	Version, Generation, PodUID, SandboxID, IP string
	Public                                     bool
	Until                                      time.Time
	ProxyCA                                    []byte
}

const maxAge = 5 * time.Second

var (
	label        = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")
	gatewayLabel = regexp.MustCompile("^openshell-[0-9a-f]{16}$")
)

type proxy struct {
	client   *http.Client
	endpoint string
	verifier *oidc.IDTokenVerifier
	caHash   [32]byte
}

type route struct {
	Route
	proxy     *proxy
	epoch     string
	withdrawn chan struct{}
}

type policy struct {
	peer     [32]byte
	issuedAt time.Time
	routes   map[string]route
	proxies  map[string]*proxy
}

// Engine serves the authorization and stream filters of one installation.
type Engine struct {
	auth.UnimplementedAuthorizationServer
	ep.UnimplementedExternalProcessorServer
	installation, domain, issuer string
	keys                         oidc.KeySet
	writer                       sync.Mutex
	current                      atomic.Pointer[policy]
	serviceEvent                 func(context.Context, string, int64)
}

func client(ca []byte) (*http.Client, error) {
	var pool *x509.CertPool
	if len(ca) > 0 {
		pool = x509.NewCertPool()
		if !pool.AppendCertsFromPEM(ca) {
			return nil, errors.New("invalid CA bundle")
		}
	}
	return &http.Client{
		Timeout: 3 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: pool, VerifyConnection: hybridtls.Verify},
			MaxIdleConnsPerHost: 16, IdleConnTimeout: time.Minute,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, nil
}

// New validates local trust configuration without network I/O. The key set
// fetches signing keys lazily, shared across gateways and policy renewals.
func New(ctx context.Context, cfg Config) (*Engine, error) {
	if !label.MatchString(cfg.Installation) || len(cfg.Domain) > 236 {
		return nil, errors.New("invalid installation or domain")
	}
	for _, part := range strings.Split(cfg.Domain, ".") {
		if !label.MatchString(part) {
			return nil, errors.New("invalid domain")
		}
	}
	issuer, err := url.Parse(cfg.Issuer)
	if err != nil || issuer.Scheme != "https" || issuer.Hostname() == "" || issuer.User != nil || strings.ContainsAny(cfg.Issuer, "?#") {
		return nil, errors.New("invalid issuer")
	}
	hc, err := client(cfg.IssuerCA)
	if err != nil {
		return nil, err
	}
	keys := oidc.NewRemoteKeySet(oidc.ClientContext(ctx, hc), strings.TrimSuffix(cfg.Issuer, "/")+"/protocol/openid-connect/certs")
	e := &Engine{serviceEvent: cfg.ServiceEvent, installation: cfg.Installation, domain: cfg.Domain, issuer: cfg.Issuer, keys: keys}
	e.current.Store(&policy{})
	return e, nil
}

func hostname(gateway, workspace, sandbox, service, domain string) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{gateway, workspace, sandbox, service}, "\x00")))
	return strings.ToLower(base32.StdEncoding.EncodeToString(sum[:10])) + "." + domain
}

func (r Route) valid(domain string, issuedAt time.Time) bool {
	ip, err := netip.ParseAddr(r.IP)
	return err == nil && ip.IsGlobalUnicast() && ip.Zone() == "" &&
		gatewayLabel.MatchString(r.Gateway) && label.MatchString(r.Workspace) && len(r.Workspace) <= 36 &&
		label.MatchString(r.Sandbox) && (r.Service == "" || label.MatchString(r.Service)) &&
		r.Host == hostname(r.Gateway, r.Workspace, r.Sandbox, r.Service, domain) &&
		r.Version != "" && r.Generation != "" && r.PodUID != "" && r.SandboxID != "" &&
		r.Until.After(issuedAt) && !r.Until.After(issuedAt.Add(maxAge))
}

func (e *Engine) proxyFor(r Route, old, next *policy) (*proxy, error) {
	if r.Public {
		return nil, nil
	}
	if len(r.ProxyCA) == 0 {
		return nil, errors.New("missing gateway CA")
	}
	sum := sha256.Sum256(r.ProxyCA)
	if p := next.proxies[r.Gateway]; p != nil {
		if p.caHash != sum {
			return nil, errors.New("conflicting gateway CAs")
		}
		return p, nil
	}
	p := old.proxies[r.Gateway]
	if p == nil || p.caHash != sum {
		hc, err := client(r.ProxyCA)
		if err != nil {
			return nil, err
		}
		p = &proxy{
			client: hc, caHash: sum,
			endpoint: "https://hypershell-service-auth." + r.Gateway + ".svc:4443/oauth2/auth",
			verifier: oidc.NewVerifier(e.issuer, e.keys, &oidc.Config{ClientID: "hypershell-services-" + r.Gateway}),
		}
	}
	next.proxies[r.Gateway] = p
	return p, nil
}

// A decision is continuous only if the exact binding and trust remain
// unchanged and there was no lapse. A change followed by an immediate
// rollback still invalidates every outstanding authorization.
func (r route) continuous(prev route, now time.Time) bool {
	return prev.Until.After(now) && !r.Until.Before(prev.Until) &&
		r.Version == prev.Version && r.Generation == prev.Generation && r.PodUID == prev.PodUID &&
		r.SandboxID == prev.SandboxID && r.IP == prev.IP && r.Public == prev.Public && r.proxy == prev.proxy &&
		r.Gateway == prev.Gateway && r.Workspace == prev.Workspace && r.Sandbox == prev.Sandbox && r.Service == prev.Service
}

// Apply validates the entire update before publication. Readers never wait
// for an update. Rejected updates cannot renew the last accepted policy.
func (e *Engine) Apply(s Snapshot) error {
	return e.ApplyForPeer(s, [32]byte{})
}

// ApplyForPeer fences decisions by the client certificate that is allowed
// to use them. An SDS rotation invalidates streams on the old connection.
func (e *Engine) ApplyForPeer(s Snapshot, peer [32]byte) error {
	e.writer.Lock()
	defer e.writer.Unlock()
	now := time.Now()
	old := e.current.Load()
	if s.Installation != e.installation || !s.IssuedAt.After(old.issuedAt) || s.IssuedAt.After(now.Add(time.Second)) || !s.IssuedAt.Add(maxAge).After(now) {
		return errors.New("wrong installation, stale or replayed policy")
	}
	next := &policy{peer: peer, issuedAt: s.IssuedAt, routes: make(map[string]route, len(s.Routes)), proxies: make(map[string]*proxy)}
	for _, entry := range s.Routes {
		if _, duplicate := next.routes[entry.Host]; duplicate || !entry.valid(e.domain, s.IssuedAt) {
			return errors.New("invalid or duplicate route")
		}
		p, err := e.proxyFor(entry, old, next)
		if err != nil {
			return err
		}
		entry.ProxyCA = nil
		next.routes[entry.Host] = route{Route: entry, proxy: p}
	}
	now = time.Now()
	for host, r := range next.routes {
		prev := old.routes[host]
		if old.peer == peer && r.continuous(prev, now) {
			r.epoch, r.withdrawn = prev.epoch, prev.withdrawn
		} else {
			r.epoch, r.withdrawn = rand.Text(), make(chan struct{})
		}
		next.routes[host] = r
	}
	e.current.Store(next)
	for host, r := range old.routes {
		if next.routes[host].withdrawn != r.withdrawn {
			close(r.withdrawn)
		}
	}
	for gateway, p := range old.proxies {
		if next.proxies[gateway] != p {
			p.client.CloseIdleConnections()
		}
	}
	return nil
}

// Valid reports policy freshness, including an explicitly empty policy.
func (e *Engine) Valid(now time.Time) bool {
	issued := e.current.Load().issuedAt
	return !issued.IsZero() && !issued.After(now.Add(time.Second)) && issued.Add(maxAge).After(now)
}

func (e *Engine) lookup(host string) (route, bool, bool) {
	current := e.current.Load()
	r, ok := current.routes[host]
	now := time.Now()
	return r, ok && !current.issuedAt.After(now.Add(time.Second)) && r.Until.After(now), r.Public
}
