package appsedge

import (
	"errors"
	"io"
	"strings"
	"time"

	core "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	ep "github.com/envoyproxy/go-control-plane/envoy/service/ext_proc/v3"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

const authzFilter = "envoy.filters.http.ext_authz"

func (m *Engine) nextCheck(host, decision string, now time.Time) (time.Duration, <-chan struct{}) {
	r, ok, _ := m.lookup(host)
	if !ok || decision != r.epoch {
		return 0, nil
	}
	return r.Until.Sub(now) - 500*time.Millisecond, r.withdrawn
}

// Process holds a monitoring RPC for the lifetime of each HTTP stream.
// Returning a gRPC error resets an already upgraded connection. Graceful EOF
// would allow Envoy to keep forwarding after the route was withdrawn.
func (m *Engine) Process(s ep.ExternalProcessor_ProcessServer) error {
	return Monitor(s, m.nextCheck)
}

// Monitor binds the stream to the exact authorization decision, checking
// the current policy again on deadline or withdrawal.
func Monitor(s ep.ExternalProcessor_ProcessServer, nextCheck func(string, string, time.Time) (time.Duration, <-chan struct{})) error {
	req, err := s.Recv()
	if err != nil {
		return err
	}
	fields := req.GetMetadataContext().GetFilterMetadata()[authzFilter].GetFields()
	// A local ext_authz denial (including the SSO redirect) bypasses
	// request processing. Accept only a marked, complete local response.
	// No local denial may establish a cookie or open a stream.
	if fields["denied"].GetBoolValue() && len(fields) == 1 && req.GetResponseHeaders().GetEndOfStream() {
		return s.Send(&ep.ProcessingResponse{Response: &ep.ProcessingResponse_ResponseHeaders{
			ResponseHeaders: &ep.HeadersResponse{Response: &ep.CommonResponse{HeaderMutation: &ep.HeaderMutation{RemoveHeaders: []string{"set-cookie"}}}},
		}})
	}
	host, decision := fields["host"].GetStringValue(), fields["decision"].GetStringValue()
	// Only the OAuth2 Proxy routes may set reserved cookies. Any other value,
	// including a missing one, filters the response (OSG-SVCX-13).
	application := fields[ResponseFilterKey].GetStringValue() != "platform"
	delay, withdrawn := nextCheck(host, decision, time.Now())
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
	failed := make(chan error, 1)
	go func() {
		for {
			next, err := s.Recv()
			if err != nil {
				if !errors.Is(err, io.EOF) {
					failed <- err
				}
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
		case <-withdrawn:
			return status.Error(codes.PermissionDenied, "application access withdrawn")
		case err := <-failed:
			return err
		case next := <-received:
			// The forwarding allowlist exposes only Set-Cookie from
			// response trailers. Never honor a cookie in trailers,
			// including on the OAuth2 Proxy routes.
			if next.GetResponseTrailers() != nil {
				if err := s.Send(&ep.ProcessingResponse{Response: &ep.ProcessingResponse_ResponseTrailers{
					ResponseTrailers: &ep.TrailersResponse{HeaderMutation: &ep.HeaderMutation{RemoveHeaders: []string{"set-cookie"}}},
				}}); err != nil {
					return err
				}
				continue
			}
			response := next.GetResponseHeaders()
			if response == nil {
				return status.Error(codes.InvalidArgument, "unexpected processing request")
			}
			if err := s.Send(&ep.ProcessingResponse{Response: &ep.ProcessingResponse_ResponseHeaders{ResponseHeaders: filterSetCookies(response, application)}}); err != nil {
				return err
			}
		case <-tick.C:
			delay, withdrawn = nextCheck(host, decision, time.Now())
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
		// Envoy ext_proc reads the wrapped append flag, ignoring append_action.
		// Without it each survivor overwrites the previous Set-Cookie field.
		mutation.SetHeaders = append(mutation.SetHeaders, &core.HeaderValueOption{
			Header: &core.HeaderValue{Key: "set-cookie", RawValue: []byte(v)},
			Append: wrapperspb.Bool(true), //nolint:staticcheck // Required by Envoy ext_proc.
		})
	}
	return &ep.HeadersResponse{Response: &ep.CommonResponse{HeaderMutation: mutation}}
}
