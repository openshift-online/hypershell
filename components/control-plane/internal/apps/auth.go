package apps

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	core "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	auth "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"
	tp "github.com/envoyproxy/go-control-plane/envoy/type/v3"
	cpotel "github.com/openshift-online/hypershell/components/control-plane/internal/otel"
	"google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/types/known/structpb"
)

func header(k, v string) *core.HeaderValueOption {
	return &core.HeaderValueOption{Header: &core.HeaderValue{Key: k, Value: v}, AppendAction: core.HeaderValueOption_OVERWRITE_IF_EXISTS_OR_ADD}
}

func deny(code tp.StatusCode, h ...*core.HeaderValueOption) *auth.CheckResponse {
	return &auth.CheckResponse{Status: &status.Status{Code: int32(codes.Unauthenticated)}, HttpResponse: &auth.CheckResponse_DeniedResponse{DeniedResponse: &auth.DeniedHttpResponse{Status: &tp.HttpStatus{Code: code}, Headers: h}}}
}

type identity struct {
	Broker      string `json:"hs_broker"`
	DirectoryID string `json:"hs_directory_id"`
	UID         string `json:"sub"`
	Name        string `json:"name"`
	Email       string `json:"email"`
	Verified    bool   `json:"email_verified"`
	Type        string `json:"typ"`
}

// hyp0 brokers Red Hat SSO through the hub. Local realm users and
// Kubernetes logins do not establish a human broker session.
func (i identity) brokered() bool {
	return i.Broker == "hub" && strings.TrimSpace(i.DirectoryID) != ""
}

func (c *controller) authenticate(ctx context.Context, r route, headers map[string]string) (identity, bool) {
	var i identity
	token := headers["authorization"]
	browser := token == ""
	if browser {
		base := "http://127.0.0.1:"
		client := r.Gateway.AuthClient
		if client != nil {
			base = "https://" + r.Gateway.AuthIP + ":"
		} else {
			client = &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		}
		req, err := http.NewRequestWithContext(ctx, "GET", base+strconv.Itoa(r.Gateway.AuthPort)+"/oauth2/auth", nil)
		if err != nil {
			return i, false
		}
		req.Host = r.Host
		req.Header.Set("Cookie", headers["cookie"])
		req.Header.Set("X-Forwarded-Proto", "https")
		resp, err := client.Do(req)
		if err != nil {
			return i, false
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != 202 {
			return i, false
		}
		token = resp.Header.Get("Authorization")
	}
	raw, ok := strings.CutPrefix(token, "Bearer ")
	if !ok {
		return i, false
	}
	c.mu.RLock()
	verifier := c.verifiers[r.Gateway.Name]
	c.mu.RUnlock()
	if verifier == nil {
		return i, false
	}
	verified, err := verifier.Verify(ctx, raw)
	if err != nil || verified.Claims(&i) != nil || i.UID == "" || !i.brokered() || !browser && i.Type != "Bearer" {
		return identity{}, false
	}
	if !i.Verified {
		i.Email = ""
	}
	return i, true
}

// Only successful authorization emits request-local metadata for the
// independent Gateway RBAC check. A client header cannot provide it.
func permit(r route, public bool, ok *auth.OkHttpResponse) *auth.CheckResponse {
	return &auth.CheckResponse{Status: &status.Status{}, HttpResponse: &auth.CheckResponse_OkResponse{OkResponse: ok}, DynamicMetadata: &structpb.Struct{Fields: map[string]*structpb.Value{"authorized": structpb.NewStringValue("yes"), "host": structpb.NewStringValue(r.Host), "decision": structpb.NewStringValue(streamDecision(r, public))}}}
}

// Check receives only request metadata from Envoy. OAuth endpoints
// have separate routes. Credentials never reach the supervisor.
func (c *controller) Check(ctx context.Context, in *auth.CheckRequest) (*auth.CheckResponse, error) {
	req := in.GetAttributes().GetRequest().GetHttp()
	host := strings.TrimSuffix(req.GetHost(), ":443")
	// Browsers can reuse an HTTP/2 connection across wildcard hosts.
	// Reject before lookup so the client can retry with the correct SNI
	// without disclosing whether this host has a route (OSG-SVCX-08.03).
	if c.appGateway && in.GetAttributes().GetTlsSession().GetSni() != host {
		return deny(tp.StatusCode_MisdirectedRequest), nil
	}
	r, ok, public := c.lookup(host)
	if !ok {
		return deny(tp.StatusCode_NotFound), nil
	}
	h := req.Headers
	if c.appGateway {
		// The application Gateway checks every request on the service
		// filter chain. The TLS SNI must name the requested host
		// (OSG-SVCX-08), and the host must have a served route.
		if !c.isServed(host) || (c.managed && !c.currentSupervisor(ctx, r)) {
			return deny(tp.StatusCode_NotFound), nil
		}
		// The OAuth2 Proxy serves the sign-in and callback paths of the
		// host; it needs the session cookies but no identity header.
		if strings.HasPrefix(req.GetPath(), "/oauth2/") {
			return permit(r, public, &auth.OkHttpResponse{HeadersToRemove: []string{"authorization", "proxy-authorization", "x-hypershell-user-id", "x-hypershell-name", "x-hypershell-email"}}), nil
		}
	} else if in.Attributes.ContextExtensions["installation"] != r.Version {
		return deny(tp.StatusCode_NotFound), nil
	}
	if origin := h["origin"]; origin != "" && origin != "https://"+host {
		return deny(tp.StatusCode_Forbidden), nil
	}
	allow := &auth.OkHttpResponse{HeadersToRemove: []string{"authorization", "cookie", "proxy-authorization", "x-forwarded-access-token", "x-auth-request-access-token", "x-forwarded-user", "x-forwarded-email", "x-auth-request-user", "x-auth-request-email", "x-forwarded-groups", "x-forwarded-preferred-username", "x-auth-request-groups", "x-auth-request-preferred-username"}}

	if public {
		allow.HeadersToRemove = append(allow.HeadersToRemove, "x-hypershell-user-id", "x-hypershell-name", "x-hypershell-email")
	}
	if !public {
		i, valid := c.authenticate(ctx, r, h)
		if !valid {
			if h["authorization"] != "" || h["cookie"] != "" {
				cpotel.ServiceEvent(ctx, "auth_failure", 1)
			}
			if strings.HasPrefix(h["content-type"], "application/grpc") || h["authorization"] != "" || req.Method != "GET" || h["upgrade"] != "" {
				return deny(tp.StatusCode_Unauthorized), nil
			}
			rd := "/"
			if u, err := url.ParseRequestURI(req.Path); err == nil && strings.HasPrefix(u.Path, "/") && !strings.HasPrefix(u.Path, "//") && !strings.Contains(u.Path, "\\") {
				rd = u.RequestURI()
			}
			return deny(tp.StatusCode_Found, header("location", "/oauth2/start?rd="+url.QueryEscape(rd)), header("cache-control", "no-store")), nil
		}
		for k, v := range map[string]string{"x-hypershell-user-id": i.UID, "x-hypershell-name": i.Name, "x-hypershell-email": i.Email} {
			if v == "" || strings.ContainsAny(v, "\r\n\x00") {
				allow.HeadersToRemove = append(allow.HeadersToRemove, k)
			} else {
				allow.Headers = append(allow.Headers, header(k, v))
			}
		}
	}
	// Recheck after potentially slow identity-provider calls.
	current, live, stillPublic := c.lookup(host)
	if !live || current.Version != r.Version || current.Generation != r.Generation || stillPublic != public || (c.appGateway && !c.isServed(host)) {
		return deny(tp.StatusCode_NotFound), nil
	}
	return permit(r, public, allow), nil
}

func (c *controller) isServed(host string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.routeVerifiedLocked(host, time.Now()) && (!c.managed || time.Now().Before(c.syncExpiry[c.index[host].Gateway.Name]))
}
