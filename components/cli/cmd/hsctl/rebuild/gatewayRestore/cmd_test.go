package gatewayRestore

import (
	"strings"
	"testing"
)

func TestRequestBody(t *testing.T) {
	cases := []struct {
		sandboxes []string
		all       bool
		want      string
		err       string
	}{
		{sandboxes: []string{"dev/agent-1"}, want: `{"sandboxes":["dev/agent-1"]}`},
		{sandboxes: []string{"dev/agent-1", "ci/runner"}, want: `{"sandboxes":["dev/agent-1","ci/runner"]}`},
		{all: true, want: `{"all":true}`},
		{err: "--all"},
		{sandboxes: []string{"dev/a"}, all: true, err: "not both"},
		{sandboxes: []string{"agent-1"}, err: "WORKSPACE/NAME"},
		{sandboxes: []string{"dev/a/b"}, err: "WORKSPACE/NAME"},
	}
	for _, c := range cases {
		got, err := RequestBody(c.sandboxes, c.all)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("RequestBody(%v, %v) error = %v, want one containing %q", c.sandboxes, c.all, err, c.err)
			}
			continue
		}
		if err != nil || string(got) != c.want {
			t.Errorf("RequestBody(%v, %v) = %s, %v; want %s", c.sandboxes, c.all, got, err, c.want)
		}
	}
	if p := Path("rs-1"); p != "/api/hypershell/v1/gateway_restores/rs-1/rebuild_sandboxes" {
		t.Errorf("Path = %s", p)
	}
}
