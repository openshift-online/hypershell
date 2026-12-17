package appsverifier

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base32"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	label        = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")
	gatewayLabel = regexp.MustCompile("^openshell-[0-9a-f]{16}$")
	errDenied    = errors.New("inventory did not confirm workload")
)

type installation struct{ Namespace, Domain string }
type settings struct{ Installations []installation }

func scopes() (map[string]EnvoyScope, error) {
	b, err := os.ReadFile(filepath.Join(ServerDir, "settings.json"))
	if err != nil {
		return nil, fmt.Errorf("read installation settings: %w", err)
	}
	var config settings
	if decode(b, &config) != nil || len(config.Installations) == 0 {
		return nil, errors.New("invalid installation settings")
	}
	allowed := map[string]EnvoyScope{}
	domains := map[string]bool{}
	for _, i := range config.Installations {
		if !label.MatchString(i.Namespace) || !strings.HasPrefix(i.Domain, "apps.") || domains[i.Domain] || allowed[controllerDNS(i.Namespace)].Domain != "" {
			return nil, errors.New("invalid or duplicate verifier scope")
		}
		for _, part := range strings.Split(i.Domain, ".") {
			if !label.MatchString(part) {
				return nil, errors.New("invalid domain")
			}
		}
		domains[i.Domain] = true
		allowed[controllerDNS(i.Namespace)] = EnvoyScope{SystemNamespace: i.Namespace, Domain: i.Domain, GatewayNamespace: gatewayNS}
	}
	return allowed, nil
}

func (t Target) Host(domain string) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{t.Gateway, t.Workspace, t.Sandbox, t.Service}, "\x00")))
	return strings.ToLower(base32.StdEncoding.EncodeToString(sum[:10])) + "." + domain
}

func (t Target) Valid() bool {
	return gatewayLabel.MatchString(t.Gateway) && label.MatchString(t.Workspace) && len(t.Workspace) <= 36 && label.MatchString(t.Sandbox) &&
		(t.Service == "" || label.MatchString(t.Service)) && t.WorkspaceUID != "" && t.Revision != "" && t.SandboxID != "" && t.Supervisor.ContainerID != "" &&
		t.Supervisor.UID != "" && label.MatchString(t.Supervisor.Name) && len(t.Root) > 0
}

type resolver func(context.Context, Resolve) (Answer, error)

func verify(scope map[string]EnvoyScope, pod Workload, resolve resolver, publishers ...publisher) operation[Request, Evidence] {
	identities := make(map[string]*publicationEvidence, len(scope))
	for who := range scope {
		identities[who] = &publicationEvidence{}
	}
	return func(ctx context.Context, who, source string, q Request) (Evidence, error) {
		s, ok := scope[who]
		if !ok || q.Installation != s.SystemNamespace || pod.Name != q.Replica.Name || pod.UID != q.Replica.UID || q.Replica.ContainerID == "" ||
			(q.Target != nil && !q.Target.Valid()) {
			return Evidence{}, errDenied
		}
		s.LocalAuthorization = q.LocalAuthorization
		publication := q.Policy
		q.Policy = nil
		if publication != nil && (q.Target != nil || !q.LocalAuthorization || len(publishers) != 1) {
			return Evidence{}, errDenied
		}
		lookup := Resolve{q, source}
		if publication != nil {
			until, err := identities[who].verify(ctx, lookup, resolve, true)
			if err != nil {
				return Evidence{}, errDenied
			}
			for i, r := range publication.Snapshot.Routes {
				if until.Before(r.Until) {
					publication.Snapshot.Routes[i].Until = until
				}
			}
			if publication.Receipt > 0 {
				publication.events = &ServiceCounts{}
			}
			if ctx.Err() != nil || publishers[0](s, *publication) != nil {
				return Evidence{}, errDenied
			}
			return Evidence{Published: true, Events: publication.events}, nil
		}
		a, err := resolve(ctx, lookup)
		if err != nil {
			if q.Target == nil {
				identities[who].invalidate()
			}
			return Evidence{}, errDenied
		}
		if q.Target == nil {
			e, err := InspectEnvoy(ctx, s)
			if err != nil {
				return Evidence{}, fmt.Errorf("local inspection: %w", err)
			}
			if q.LocalAuthorization && len(publishers) == 1 {
				_, err = identities[who].verify(ctx, lookup, resolve, false)
			} else {
				_, err = resolve(ctx, lookup)
			}
			if err != nil {
				return Evidence{}, errDenied
			}
			return Evidence{Envoy: &e}, nil
		}
		e, err := probe(ctx, a.IP, q.Target.Host(s.Domain), q.Target.Root)
		if err != nil {
			return Evidence{}, err
		}
		// A workload may have been replaced while the handshake was in flight.
		after, err := resolve(ctx, lookup)
		if err != nil || after != a {
			return Evidence{}, errDenied
		}
		return e, nil
	}
}

func probe(ctx context.Context, ip, host string, root []byte) (Evidence, error) {
	addr, err := netip.ParseAddr(ip)
	if err != nil || !addr.IsGlobalUnicast() || addr.Zone() != "" {
		return Evidence{}, errDenied
	}
	return handshake(ctx, net.JoinHostPort(ip, "9443"), host, root)
}

func handshake(ctx context.Context, address, host string, root []byte) (Evidence, error) {
	tc := hybridConfig()
	tc.ServerName = host
	tc.RootCAs = x509.NewCertPool()
	if !tc.RootCAs.AppendCertsFromPEM(root) {
		return Evidence{}, errDenied
	}
	dialer := tls.Dialer{Config: tc}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		var invalid *tls.CertificateVerificationError
		if errors.As(err, &invalid) || errors.Is(err, errHybrid) {
			return Evidence{Failure: "invalid"}, nil
		}
		return Evidence{Failure: "unreachable"}, nil
	}
	defer func() { _ = conn.Close() }()
	secure, ok := conn.(*tls.Conn)
	if !ok {
		return Evidence{}, errDenied
	}
	state := secure.ConnectionState()
	if len(state.VerifiedChains) == 0 {
		return Evidence{}, errDenied
	}
	var out Evidence
	for _, crt := range state.VerifiedChains[0] {
		out.Chain = append(out.Chain, crt.Raw)
	}
	return out, nil
}

// Run starts only the unprivileged verifier. It has no Kubernetes client.
func Run(ctx context.Context) error {
	policy, err := scopes()
	if err != nil {
		return err
	}
	me := self()
	if me.UID == "" || me.Name == "" {
		return errors.New("missing replica identity")
	}
	c := &credentials{dir: ServerDir, identity: verifierDNS}
	if _, err := c.load(time.Now()); err != nil {
		return err
	}
	resolve := func(ctx context.Context, q Resolve) (Answer, error) {
		return exchange[Resolve, Answer](ctx, c, inventoryDNS+":9445", inventoryDNS, q)
	}
	return runReplica(ctx, c, policy, me, resolve)
}

// Authority must resolve targets from independently observed live objects.
type Authority func(context.Context, string, Resolve) (Answer, error)

func RunInventory(ctx context.Context, authorize Authority) error {
	policy, err := scopes()
	if err != nil {
		return err
	}
	c := &credentials{dir: ServerDir, identity: inventoryDNS}
	op := func(ctx context.Context, peer, source string, q Resolve) (Answer, error) {
		if _, ok := policy[controllerDNS(q.Request.Installation)]; !ok || q.Request.Policy != nil || peer != verifierDNS || (q.Request.Target != nil && !q.Request.Target.Valid()) {
			return Answer{}, errDenied
		}
		return authorize(ctx, source, q)
	}
	if _, err := c.load(time.Now()); err != nil {
		return err
	}
	return serve(ctx, ":9445", c.server(map[string]EnvoyScope{verifierDNS: {}}), serveRPC(op))
}
