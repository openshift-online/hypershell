package apps

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	auth "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"
	tp "github.com/envoyproxy/go-control-plane/envoy/type/v3"
	"github.com/openshift-online/hypershell/components/control-plane/internal/appsedge"
	cpotel "github.com/openshift-online/hypershell/components/control-plane/internal/otel"
)

// Check receives only request metadata from Envoy. OAuth endpoints have
// separate routes. Platform credentials never reach the supervisor; in
// application-managed authentication one well-formed Bearer credential does
// (OSG-SVCX-13).
func (c *controller) Check(ctx context.Context, in *auth.CheckRequest) (*auth.CheckResponse, error) {
	req := in.GetAttributes().GetRequest().GetHttp()
	host := strings.TrimSuffix(req.GetHost(), ":443")
	// Browsers can reuse an HTTP/2 connection across wildcard hosts.
	// Reject before lookup so the client can retry with the correct SNI
	// without disclosing whether this host has a route (OSG-SVCX-08.03).
	if c.appGateway && in.GetAttributes().GetTlsSession().GetSni() != host {
		return appsedge.Deny(tp.StatusCode_MisdirectedRequest), nil
	}
	r, ok, public := c.lookup(host)
	if !ok {
		return appsedge.Deny(tp.StatusCode_NotFound), nil
	}
	if c.appGateway {
		// A stale listener can merge duplicate fields and lose the original
		// bytes. Do not authorize managed traffic until it sends raw headers.
		if c.managed && (req.GetHeaderMap() == nil || len(req.GetHeaders()) != 0) {
			return appsedge.Deny(tp.StatusCode_Forbidden), nil
		}
		// The application Gateway checks every request on the service
		// filter chain. The TLS SNI must name the requested host
		// (OSG-SVCX-08), and the host must have a served route.
		if !c.isServed(host) || (c.managed && !c.currentSupervisor(ctx, r)) {
			return appsedge.Deny(tp.StatusCode_NotFound), nil
		}
	} else if in.Attributes.ContextExtensions["installation"] != r.Version {
		return appsedge.Deny(tp.StatusCode_NotFound), nil
	}
	d := appsedge.Decision{
		Host: host, Epoch: streamDecision(r, public), Public: public, OAuthPaths: c.appGateway, ServiceEvent: cpotel.ServiceEvent,
		Current: func() bool {
			current, live, stillPublic := c.lookup(host)
			return live && current.Version == r.Version && current.Generation == r.Generation && stillPublic == public && (!c.appGateway || c.isServed(host))
		},
	}
	if !public {
		c.mu.RLock()
		d.Verifier = c.verifiers[r.Gateway.Name]
		c.mu.RUnlock()
		base := "http://127.0.0.1:"
		d.Client = r.Gateway.AuthClient
		if d.Client != nil {
			base = "https://" + r.Gateway.AuthIP + ":"
		} else {
			d.Client = &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		}
		d.Endpoint = base + strconv.Itoa(r.Gateway.AuthPort) + "/oauth2/auth"
	}
	return d.Check(ctx, req)
}

func (c *controller) isServed(host string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.routeVerifiedLocked(host, time.Now()) && (!c.managed || time.Now().Before(c.syncExpiry[c.index[host].Gateway.Name]))
}
