package appsverifier

import (
	"context"
	"crypto/x509"
	"errors"
	"net"
	"net/netip"
	"time"
)

type Client struct {
	source       *credentials
	pod          Workload
	installation string
}

func NewClient(installation string) *Client {
	return &Client{source: &credentials{dir: ClientDir, identity: controllerDNS(installation)}, pod: self(), installation: installation}
}

func (c *Client) ask(ctx context.Context, ip string, replica Workload, t *Target, local bool) (Evidence, error) {
	addr, err := netip.ParseAddr(ip)
	if err != nil || !addr.IsGlobalUnicast() || addr.Zone() != "" || replica.UID == "" || replica.ContainerID == "" || c.pod.UID == "" {
		return Evidence{}, errDenied
	}
	q := Request{LocalAuthorization: local, Installation: c.installation, Controller: c.pod, Replica: replica, Target: t}
	return exchange[Request, Evidence](ctx, c.source, net.JoinHostPort(ip, "9444"), verifierDNS, q)
}

func (c *Client) Inspect(ctx context.Context, ip string, replica Workload, scope EnvoyScope) (EnvoyEvidence, error) {
	if scope.SystemNamespace != c.installation || scope.GatewayNamespace != gatewayNS {
		return EnvoyEvidence{}, errDenied
	}
	e, err := c.ask(ctx, ip, replica, nil, scope.LocalAuthorization)
	if err != nil {
		return EnvoyEvidence{}, err
	}
	if e.Envoy == nil || e.Chain != nil || e.Failure != "" {
		return EnvoyEvidence{}, errDenied
	}
	if err := ValidateEnvoyEvidence(scope, *e.Envoy); err != nil {
		return EnvoyEvidence{}, err
	}
	return *e.Envoy, nil
}

var (
	ErrInvalid     = errors.New("invalid supervisor certificate")
	ErrUnreachable = errors.New("supervisor handshake failed")
)

func (c *Client) Probe(ctx context.Context, ip string, replica Workload, t Target, sni string, pool *x509.CertPool) ([]*x509.Certificate, error) {
	e, err := c.ask(ctx, ip, replica, &t, false)
	if err != nil {
		return nil, err
	}
	if e.Envoy != nil || pool == nil || sni == "" {
		return nil, errDenied
	}
	if e.Failure != "" && len(e.Chain) == 0 {
		switch e.Failure {
		case "invalid":
			return nil, ErrInvalid
		case "unreachable":
			return nil, ErrUnreachable
		}
	}
	if e.Failure != "" || len(e.Chain) == 0 || len(e.Chain) > 10 {
		return nil, errDenied
	}
	extra := x509.NewCertPool()
	var leaf *x509.Certificate
	for i, b := range e.Chain {
		cert, err := x509.ParseCertificate(b)
		if err != nil {
			return nil, errDenied
		}
		if i == 0 {
			leaf = cert
		} else {
			extra.AddCert(cert)
		}
	}
	chains, err := leaf.Verify(x509.VerifyOptions{DNSName: sni, Roots: pool, Intermediates: extra, CurrentTime: time.Now()})
	if err != nil {
		return nil, ErrInvalid
	}
	return chains[0], nil
}
