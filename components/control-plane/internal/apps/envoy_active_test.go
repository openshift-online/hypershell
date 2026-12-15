package apps

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"
)

// Verifies: OSG-SVCX-25.02, OSG-SVCX-25.03
func TestReadActiveResources(t *testing.T) {
	for _, tc := range []struct{ name, resource, status, body, want string }{
		{"listener", "dynamic_listeners", "200 OK", `{"configs":[{"warming_state":{"listener":{"name":"pending"}},"active_state":{"listener":{"name":"live"}}},{"draining_state":{"listener":{"name":"old"}}}]}`, `{"name":"live"}`},
		{"cluster", "dynamic_active_clusters", "200 OK", `{"configs":[{"cluster":{"name":"active"}}]}`, `{"name":"active"}`},
		{"warming", "dynamic_listeners", "200 OK", `{"configs":[{"warming_state":{"listener":{"name":"pending"}}}]}`, ""},
		{"unauthorized", "dynamic_active_clusters", "401 Unauthorized", "sensitive error", ""},
		{"invalid", "dynamic_listeners", "200 OK", "sensitive error", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var request bytes.Buffer
			response := fmt.Sprintf("HTTP/1.1 %s\r\nContent-Length: %d\r\n\r\n%s", tc.status, len(tc.body), tc.body)
			stream := struct {
				io.Reader
				io.Writer
			}{strings.NewReader(response), &request}
			got, err := readActiveResources(t.Context(), stream, tc.resource)
			if !strings.HasPrefix(request.String(), "GET /config_dump?resource="+tc.resource+" HTTP/1.1\r\n") {
				t.Fatal("unexpected resource request")
			}
			if tc.want == "" {
				if err == nil || strings.Contains(err.Error(), "sensitive") || len(got) != 0 {
					t.Fatal("invalid response accepted or disclosed")
				}
				return
			}
			if err != nil || len(got) != 1 || string(got[0]) != tc.want {
				t.Fatalf("got %s, %v", got, err)
			}
		})
	}
}
