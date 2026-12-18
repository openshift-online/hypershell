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
	// Envoy sends the local response to ext_proc even though it never
	// processed request headers. Mark the denial without granting access.
	return &auth.CheckResponse{
		Status:          &status.Status{Code: int32(codes.Unauthenticated)},
		HttpResponse:    &auth.CheckResponse_DeniedResponse{DeniedResponse: &auth.DeniedHttpResponse{Status: &tp.HttpStatus{Code: code}, Headers: h}},
		DynamicMetadata: &structpb.Struct{Fields: map[string]*structpb.Value{"denied": structpb.NewBoolValue(true)}},
	}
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

// authenticate checks a HyperShell SSO request. token is the caller's one
// Authorization value, and cookies holds only the reserved platform cookies:
// the OAuth2 Proxy never receives application cookies or credentials.
func (c *controller) authenticate(ctx context.Context, r route, token, cookies string) (identity, bool) {
	var i identity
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
		if cookies != "" {
			req.Header.Set("Cookie", cookies)
		}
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
// independent Gateway RBAC check. A client header cannot provide it. The
// cookie filter tells the stream monitor whether to filter the response
// Set-Cookie fields of the application (OSG-SVCX-13); only the OAuth2 Proxy
// routes may set reserved cookies.
func permit(r route, public bool, cookieFilter bool, ok *auth.OkHttpResponse) *auth.CheckResponse {
	filter := "application"
	if !cookieFilter {
		filter = "platform"
	}
	return &auth.CheckResponse{Status: &status.Status{}, HttpResponse: &auth.CheckResponse_OkResponse{OkResponse: ok}, DynamicMetadata: &structpb.Struct{Fields: map[string]*structpb.Value{"authorized": structpb.NewStringValue("yes"), "host": structpb.NewStringValue(r.Host), "decision": structpb.NewStringValue(streamDecision(r, public)), responseFilterKey: structpb.NewStringValue(filter)}}}
}

// responseFilterKey names the authorization metadata that selects the
// response cookie filter of the stream monitor.
const responseFilterKey = "set_cookie"

// setCookies replaces the forwarded Cookie header with value, or removes it.
func setCookies(ok *auth.OkHttpResponse, value string) {
	if value == "" {
		ok.HeadersToRemove = append(ok.HeadersToRemove, "cookie")
		return
	}
	ok.Headers = append(ok.Headers, header("cookie", value))
}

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
		return deny(tp.StatusCode_MisdirectedRequest), nil
	}
	r, ok, public := c.lookup(host)
	if !ok {
		return deny(tp.StatusCode_NotFound), nil
	}
	if c.appGateway {
		// A stale listener can merge duplicate fields and lose the original
		// bytes. Do not authorize managed traffic until it sends raw headers.
		if c.managed && (req.GetHeaderMap() == nil || len(req.GetHeaders()) != 0) {
			return deny(tp.StatusCode_Forbidden), nil
		}
		// The application Gateway checks every request on the service
		// filter chain. The TLS SNI must name the requested host
		// (OSG-SVCX-08), and the host must have a served route.
		if !c.isServed(host) || (c.managed && !c.currentSupervisor(ctx, r)) {
			return deny(tp.StatusCode_NotFound), nil
		}
	} else if in.Attributes.ContextExtensions["installation"] != r.Version {
		return deny(tp.StatusCode_NotFound), nil
	}
	// Decide on Authorization before any authentication call or forwarding,
	// in both modes and on the reserved OAuth paths (OSG-SVCX-13). The
	// response never echoes the value.
	authorization := requestFields(req, "authorization")
	if reason := authorizationRejection(authorization, public); reason != "" {
		cpotel.ServiceEvent(ctx, "authorization_rejected", 1)
		return deny(tp.StatusCode_BadRequest, header("cache-control", "no-store")), nil
	}
	token := ""
	if len(authorization) == 1 {
		token = authorization[0]
	}
	appCookies, platformCookies, cookiesOK := splitRequestCookies(requestFields(req, "cookie"))
	origins := requestFields(req, "origin")
	if len(origins) > 1 || (len(origins) == 1 && origins[0] != "https://"+host) {
		return deny(tp.StatusCode_Forbidden), nil
	}
	// The OAuth2 Proxy serves the sign-in and callback paths of the host in
	// both modes. It receives only the reserved cookies and no application
	// credential or identity header.
	if c.appGateway && reservedOAuthPath(req.GetPath()) {
		proxied := &auth.OkHttpResponse{HeadersToRemove: append(removedHeaders(req), "authorization")}
		setCookies(proxied, platformCookies)
		return permit(r, public, false, disjoint(proxied)), nil
	}
	// Caller identity and proxy credentials are removed in both modes. The
	// application receives only its own cookies; an ambiguous Cookie header
	// reaches it as no Cookie header.
	allow := &auth.OkHttpResponse{HeadersToRemove: removedHeaders(req)}
	if !cookiesOK {
		appCookies = ""
	}
	setCookies(allow, appCookies)
	if !public {
		// HyperShell SSO uses Authorization only for platform
		// authentication and never forwards it. A failed check never
		// falls back to application-managed rules.
		allow.HeadersToRemove = append(allow.HeadersToRemove, "authorization")
		i, valid := c.authenticate(ctx, r, token, platformCookies)
		if !valid {
			if token != "" || platformCookies != "" {
				cpotel.ServiceEvent(ctx, "auth_failure", 1)
			}
			types := requestFields(req, "content-type")
			if len(types) > 1 || (len(types) == 1 && strings.HasPrefix(types[0], "application/grpc")) || token != "" || req.Method != "GET" || len(requestFields(req, "upgrade")) != 0 {
				return deny(tp.StatusCode_Unauthorized), nil
			}
			rd := "/"
			if u, err := url.ParseRequestURI(req.Path); err == nil && strings.HasPrefix(u.Path, "/") && !strings.HasPrefix(u.Path, "//") && !strings.Contains(u.Path, "\\") {
				rd = u.RequestURI()
			}
			return deny(tp.StatusCode_Found, header("location", "/oauth2/start?rd="+url.QueryEscape(rd)), header("cache-control", "no-store")), nil
		}
		// Every caller X-HyperShell-* header is removed; add only the
		// verified identity, which overwrites a caller value.
		for k, v := range map[string]string{"x-hypershell-user-id": i.UID, "x-hypershell-name": i.Name, "x-hypershell-email": i.Email} {
			if v != "" && !strings.ContainsAny(v, "\r\n\x00") {
				allow.Headers = append(allow.Headers, header(k, v))
			}
		}
	}
	// Recheck after potentially slow identity-provider calls.
	current, live, stillPublic := c.lookup(host)
	if !live || current.Version != r.Version || current.Generation != r.Generation || stillPublic != public || (c.appGateway && !c.isServed(host)) {
		return deny(tp.StatusCode_NotFound), nil
	}
	return permit(r, public, true, disjoint(allow)), nil
}

// disjoint drops from the removal list every header that the response sets.
// Envoy removes headers after it sets them, so an overlap would remove the
// verified identity or the filtered Cookie header.
func disjoint(ok *auth.OkHttpResponse) *auth.OkHttpResponse {
	set := map[string]bool{}
	for _, h := range ok.Headers {
		set[strings.ToLower(h.GetHeader().GetKey())] = true
	}
	kept := ok.HeadersToRemove[:0]
	for _, k := range ok.HeadersToRemove {
		if !set[k] && !contains(kept, k) {
			kept = append(kept, k)
		}
	}
	ok.HeadersToRemove = kept
	return ok
}

func (c *controller) isServed(host string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.routeVerifiedLocked(host, time.Now()) && (!c.managed || time.Now().Before(c.syncExpiry[c.index[host].Gateway.Name]))
}
