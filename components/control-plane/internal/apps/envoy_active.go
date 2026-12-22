package apps

import (
	"context"
	"io"
	"net/url"

	"github.com/openshift-online/hypershell/components/control-plane/internal/appsverifier"
	"k8s.io/client-go/rest"
)

// The legacy stream remains authoritative during shadow qualification.
func legacyEnvoy(ctx context.Context, config *rest.Config, endpoint *url.URL, scope appsverifier.EnvoyScope) (appsverifier.EnvoyEvidence, error) {
	conn, done, err := dialPortForward(ctx, config, endpoint)
	if err != nil {
		return appsverifier.EnvoyEvidence{}, err
	}
	defer done()
	return appsverifier.InspectStreams(ctx, scope, func(n int) (io.ReadWriteCloser, error) {
		return forwardStream(conn, 15000, n)
	})
}

func nested(obj any, keys ...string) any {
	for _, key := range keys {
		m, _ := obj.(map[string]any)
		obj = m[key]
	}
	return obj
}
func entries(obj any, keys ...string) []any {
	list, _ := nested(obj, keys...).([]any)
	return list
}
func only(obj any, keys ...string) any {
	list := entries(obj, keys...)
	if len(list) != 1 {
		return nil
	}
	return list[0]
}
