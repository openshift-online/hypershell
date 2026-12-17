package apps

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"time"

	core "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	ep "github.com/envoyproxy/go-control-plane/envoy/service/ext_proc/v3"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	authzFilter  = "envoy.filters.http.ext_authz"
	streamFilter = "envoy.filters.http.ext_proc"
)

// The decision travels only in Envoy's request metadata. A user header cannot
// select a different installation or turn a protected stream into a public one.
func streamDecision(r route, public bool) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s\x00%s\x00%t", r.Gateway.Name, r.Host, r.Version, r.IP+"\x00"+r.PodUID+"\x00"+r.SandboxID, public))))
}

type streamMonitor struct {
	ep.UnimplementedExternalProcessorServer
	c *controller
}

func (m streamMonitor) nextCheck(host, decision string, now time.Time) time.Duration {
	m.c.mu.RLock()

	r, ok := m.c.index[host]
	if deadline := m.c.syncExpiry[r.Gateway.Name]; m.c.managed && deadline.Before(r.Until) {
		r.Until = deadline
	}
	served, public := m.c.routeVerifiedLocked(host, now), m.c.public[host] == r.Version
	m.c.mu.RUnlock()
	if !ok || !served || !now.Before(r.Until) || decision != streamDecision(r, public) {
		return 0
	}
	// Leave time to deliver the reset before the advertised lease expires.
	return min(time.Second, r.Until.Sub(now)-500*time.Millisecond)
}

// Process holds a header-only RPC for the lifetime of each HTTP stream.
// Returning a gRPC error resets an already upgraded connection. Graceful EOF
// would allow Envoy to keep forwarding after the route was withdrawn.
func (m streamMonitor) Process(s ep.ExternalProcessor_ProcessServer) error {
	req, err := s.Recv()
	if err != nil {
		return err
	}
	fields := req.GetMetadataContext().GetFilterMetadata()[authzFilter].GetFields()
	host, decision := fields["host"].GetStringValue(), fields["decision"].GetStringValue()
	// Only the OAuth2 Proxy routes may set reserved cookies. Any other value,
	// including a missing one, filters the response (OSG-SVCX-13).
	application := fields[responseFilterKey].GetStringValue() != "platform"
	// Envoy also runs the encoder of this filter for a local reply of the
	// authorization filter (a denial or the sign-in redirect), on a stream
	// that starts with the response headers. Filter its cookies and end the
	// stream without an error, so the local reply reaches the client.
	if response := req.GetResponseHeaders(); response != nil {
		return s.Send(&ep.ProcessingResponse{Response: &ep.ProcessingResponse_ResponseHeaders{ResponseHeaders: filterSetCookies(response, true)}})
	}
	delay := m.nextCheck(host, decision, time.Now())
	if req.GetRequestHeaders() == nil || delay <= 0 {
		return status.Error(codes.PermissionDenied, "inactive application route")
	}
	if err := s.Send(&ep.ProcessingResponse{Response: &ep.ProcessingResponse_RequestHeaders{RequestHeaders: &ep.HeadersResponse{}}}); err != nil {
		return err
	}
	// The goroutine only receives. The handler answers the response headers
	// with the cookie filter, so nothing sends after the handler returns.
	// When Envoy ends its side of the stream, the monitor keeps running until
	// the HTTP stream ends, so that a withdrawal can still reset it.
	received := make(chan *ep.ProcessingRequest)
	go func() {
		for {
			next, err := s.Recv()
			if err != nil {
				return
			}
			select {
			case received <- next:
			case <-s.Context().Done():
				return
			}
		}
	}()
	tick := time.NewTimer(delay)
	defer tick.Stop()
	for {
		select {
		case <-s.Context().Done():
			return s.Context().Err()
		case next := <-received:
			response := next.GetResponseHeaders()
			if response == nil {
				return status.Error(codes.InvalidArgument, "unexpected processing request")
			}
			if err := s.Send(&ep.ProcessingResponse{Response: &ep.ProcessingResponse_ResponseHeaders{ResponseHeaders: filterSetCookies(response, application)}}); err != nil {
				return err
			}
		case <-tick.C:
			delay = m.nextCheck(host, decision, time.Now())
			if delay <= 0 {
				return status.Error(codes.PermissionDenied, "application access withdrawn")
			}
			tick.Reset(delay)
		}
	}
}

// filterSetCookies removes from an application response every Set-Cookie
// field that sets a reserved cookie, has a Domain attribute or cannot be
// parsed, and keeps the others in order (OSG-SVCX-13). It returns no mutation
// when nothing is removed. It never logs or reports a cookie value.
func filterSetCookies(response *ep.HttpHeaders, application bool) *ep.HeadersResponse {
	if !application {
		return &ep.HeadersResponse{}
	}
	var kept []string
	dropped := false
	for _, h := range response.GetHeaders().GetHeaders() {
		if !strings.EqualFold(h.GetKey(), "set-cookie") {
			continue
		}
		if v := headerValue(h); allowedSetCookie(v) {
			kept = append(kept, v)
		} else {
			dropped = true
		}
	}
	if !dropped {
		return &ep.HeadersResponse{}
	}
	// Envoy applies remove_headers before set_headers.
	mutation := &ep.HeaderMutation{RemoveHeaders: []string{"set-cookie"}}
	for _, v := range kept {
		mutation.SetHeaders = append(mutation.SetHeaders, &core.HeaderValueOption{Header: &core.HeaderValue{Key: "set-cookie", RawValue: []byte(v)}, AppendAction: core.HeaderValueOption_APPEND_IF_EXISTS_OR_ADD})
	}
	return &ep.HeadersResponse{Response: &ep.CommonResponse{HeaderMutation: mutation}}
}

// Send only the authority, the response Set-Cookie fields for the cookie
// filter and the trusted authorization decision. In particular the processor
// never receives request cookies, access tokens or bodies. Envoy omits
// default values in its active configuration dump.
func streamConfig(cluster string) object {
	return object{
		"@type":            "type.googleapis.com/envoy.extensions.filters.http.ext_proc.v3.ExternalProcessor",
		"grpc_service":     object{"envoy_grpc": object{"cluster_name": cluster}},
		"message_timeout":  "2s",
		"forward_rules":    object{"allowed_headers": object{"patterns": []any{object{"exact": ":authority"}, object{"exact": "set-cookie"}}}},
		"metadata_options": object{"forwarding_namespaces": object{"untyped": []any{authzFilter}}},
		"processing_mode":  object{"request_header_mode": "SEND", "response_header_mode": "SEND"},
	}
}

func streamPatch(sni, cluster string) object {
	return object{
		"applyTo": "HTTP_FILTER",
		"match": object{"context": "GATEWAY", "listener": object{
			"portNumber": int64(443),
			"filterChain": object{"sni": sni, "filter": object{
				"name":      "envoy.filters.network.http_connection_manager",
				"subFilter": object{"name": authzFilter},
			}},
		}},
		"patch": object{"operation": "INSERT_AFTER", "value": object{
			"name": streamFilter, "typed_config": streamConfig(cluster),
		}},
	}
}

// Reset streams when the control connection stops responding, even if the
// operating system has not yet detected a broken TCP connection.
func streamKeepalive() object { return object{"interval": "4s", "timeout": "3s"} }
