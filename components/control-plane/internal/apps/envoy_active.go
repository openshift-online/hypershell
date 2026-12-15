package apps

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"

	v1 "k8s.io/api/core/v1"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/transport/spdy"
)

// activeEnvoyConfig reads only active listener and cluster configuration.
// The Kubernetes API authenticates the stream. No listening socket is
// opened on the controller and Envoy's admin port stays on pod loopback.
// Grant pods/portforward only in the dedicated application Gateway namespace.
func activeEnvoyConfig(ctx context.Context, config *rest.Config, endpoint *url.URL) ([]byte, error) {
	transport, upgrader, err := spdy.RoundTripperFor(config)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), nil)
	if err != nil {
		return nil, err
	}
	const protocol = "portforward.k8s.io"
	conn, negotiated, err := spdy.Negotiate(upgrader, &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, req, protocol)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	if negotiated != protocol {
		return nil, errors.New("unexpected Kubernetes streaming protocol")
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	configs := []json.RawMessage{}
	for n, resource := range []string{"dynamic_listeners", "dynamic_active_clusters"} {
		h := http.Header{}
		h.Set(v1.StreamType, v1.StreamTypeError)
		h.Set(v1.PortHeader, "15000")
		h.Set(v1.PortForwardRequestIDHeader, strconv.Itoa(n))
		errs, err := conn.CreateStream(h)
		if err != nil {
			return nil, err
		}
		_ = errs.Close()
		h.Set(v1.StreamType, v1.StreamTypeData)
		stream, err := conn.CreateStream(h)
		if err != nil {
			return nil, err
		}
		pieces, err := readActiveResources(ctx, stream, resource)
		_ = stream.Close()
		if err != nil {
			return nil, err
		}
		configs = append(configs, pieces...)
	}
	return json.Marshal(map[string]any{"configs": configs})
}

func readActiveResources(ctx context.Context, stream io.ReadWriter, resource string) ([]json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:15000/config_dump?resource="+resource, nil)
	if err != nil {
		return nil, err
	}
	req.Close = true
	if err = req.Write(stream); err != nil {
		return nil, err
	}
	r, err := http.ReadResponse(bufio.NewReader(stream), req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Body.Close() }()
	if r.StatusCode != http.StatusOK {
		return nil, errors.New("active Envoy configuration unavailable")
	}
	const limit = 16 << 20
	raw, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil || len(raw) > limit {
		return nil, errors.New("incomplete Envoy configuration")
	}
	var response struct {
		Configs []struct {
			ActiveState *struct {
				Listener json.RawMessage `json:"listener"`
			} `json:"active_state"`
			Cluster json.RawMessage `json:"cluster"`
		} `json:"configs"`
	}
	if json.Unmarshal(raw, &response) != nil {
		return nil, errors.New("invalid Envoy configuration")
	}
	var result []json.RawMessage
	for _, entry := range response.Configs {
		if resource == "dynamic_listeners" && entry.ActiveState != nil && len(entry.ActiveState.Listener) > 0 {
			result = append(result, entry.ActiveState.Listener)
		}
		if resource == "dynamic_active_clusters" && len(entry.Cluster) > 0 {
			result = append(result, entry.Cluster)
		}
	}
	if len(result) == 0 {
		return nil, errors.New("no active Envoy resources")
	}
	return result, nil
}
