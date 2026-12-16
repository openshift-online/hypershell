package helm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const deployedManifest = `---
# Source: openshell/templates/serviceaccount.yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: openshell-gateway
---
# Source: openshell/templates/deployment.yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: openshell-gateway
  annotations:
    checksum/gateway-config: abc
spec:
  replicas: 1
  template:
    spec:
      containers:
        - name: openshell-gateway
          image: quay.io/openshell/gateway@sha256:aaaa
`

// The rendered manifests are compared object by object after decoding, so
// only a real difference in a rendered object counts.
// Verifies: OSG-SVCX-03
func TestManifestDifferencesComparesRenderedObjects(t *testing.T) {
	reordered := `# Source: openshell/templates/deployment.yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  annotations: {checksum/gateway-config: abc}
  name: openshell-gateway
spec:
  template:
    spec:
      containers:
      - image: "quay.io/openshell/gateway@sha256:aaaa"
        name: openshell-gateway
  replicas: 1
---
---
# Source: openshell/templates/empty.yaml
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: openshell-gateway
`
	for _, tc := range []struct {
		name    string
		other   string
		want    []string
		wantErr bool
	}{
		{name: "identical", other: deployedManifest},
		{name: "reordered documents, keys, comments and empty documents", other: reordered},
		{name: "changed template field", other: strings.Replace(deployedManifest, "replicas: 1", "replicas: 2", 1), want: []string{"apps/v1/Deployment//openshell-gateway"}},
		{name: "changed annotation", other: strings.Replace(deployedManifest, "abc", "def", 1), want: []string{"apps/v1/Deployment//openshell-gateway"}},
		{name: "extra object", other: deployedManifest + "---\napiVersion: v1\nkind: Secret\nmetadata:\n  name: kek\n  namespace: ns\n", want: []string{"v1/Secret/ns/kek"}},
		{name: "missing object", other: deployedManifest[:strings.Index(deployedManifest, "---\n# Source: openshell/templates/deployment.yaml")], want: []string{"apps/v1/Deployment//openshell-gateway"}},
		{name: "duplicate object", other: deployedManifest + "---\napiVersion: v1\nkind: ServiceAccount\nmetadata:\n  name: openshell-gateway\n", wantErr: true},
		{name: "object without a name", other: deployedManifest + "---\napiVersion: v1\nkind: ConfigMap\n", wantErr: true},
		{name: "invalid YAML", other: "kind: [", wantErr: true},
	} {
		got, err := ManifestDifferences(deployedManifest, tc.other)
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: error %v, want error %v", tc.name, err, tc.wantErr)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: differences %v, want %v", tc.name, got, tc.want)
		}
	}
}

func baseChart() ChartContent {
	return ChartContent{
		Metadata:  map[string]interface{}{"apiVersion": "v2", "name": "openshell", "version": "0.1.10+hs", "appVersion": "v0.1.10"},
		Templates: []ChartFile{{Name: "templates/deployment.yaml", Data: []byte("kind: Deployment\n")}, {Name: "templates/_helpers.tpl", Data: []byte("{{- define \"x\" }}{{ end }}")}},
		Values:    map[string]interface{}{"server": map[string]interface{}{"replicas": float64(1)}},
		Schema:    []byte(`{"type":"object"}`),
		Files:     []ChartFile{{Name: "README.md", Data: []byte("readme")}},
	}
}

// A HyperShell chart patch on the same OpenShell tag keeps the chart version,
// so the chart content itself is compared.
// Verifies: OSG-SVCX-03
func TestChartDifferencesComparesChartContent(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*ChartContent)
		want   []string
	}{
		{name: "identical"},
		{name: "templates reordered", mutate: func(c *ChartContent) {
			c.Templates[0], c.Templates[1] = c.Templates[1], c.Templates[0]
		}},
		{name: "template patched", mutate: func(c *ChartContent) { c.Templates[1].Data = []byte("{{- define \"x\" }}patched{{ end }}") }, want: []string{"templates/templates/_helpers.tpl"}},
		{name: "template added", mutate: func(c *ChartContent) {
			c.Templates = append(c.Templates, ChartFile{Name: "templates/new.yaml"})
		}, want: []string{"templates/templates/new.yaml"}},
		{name: "template removed", mutate: func(c *ChartContent) { c.Templates = c.Templates[:1] }, want: []string{"templates/templates/_helpers.tpl"}},
		{name: "template duplicated", mutate: func(c *ChartContent) { c.Templates = append(c.Templates, c.Templates[0]) }, want: []string{"templates/templates/deployment.yaml"}},
		{name: "default value", mutate: func(c *ChartContent) {
			c.Values = map[string]interface{}{"server": map[string]interface{}{"replicas": float64(2)}}
		}, want: []string{"values"}},
		{name: "schema", mutate: func(c *ChartContent) { c.Schema = nil }, want: []string{"schema"}},
		{name: "file", mutate: func(c *ChartContent) { c.Files[0].Data = []byte("other") }, want: []string{"files/README.md"}},
		{name: "metadata", mutate: func(c *ChartContent) { c.Metadata["appVersion"] = "v0.1.11" }, want: []string{"metadata"}},
		{name: "lock", mutate: func(c *ChartContent) { c.Lock = map[string]interface{}{"digest": "x"} }, want: []string{"lock"}},
	} {
		a, b := baseChart(), baseChart()
		if tc.mutate != nil {
			tc.mutate(&b)
		}
		if got := ChartDifferences(a, b); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: differences %v, want %v", tc.name, got, tc.want)
		}
	}
	// Helm records no subchart content, so a chart with dependencies is
	// never proven equal.
	a, b := baseChart(), baseChart()
	deps := []interface{}{map[string]interface{}{"name": "sub", "version": "1.0.0"}}
	a.Metadata["dependencies"], b.Metadata["dependencies"] = deps, deps
	if got := ChartDifferences(a, b); !reflect.DeepEqual(got, []string{"dependencies"}) {
		t.Errorf("chart with dependencies: differences %v, want [dependencies]", got)
	}
}

// releaseJSON is a release as helm status and helm upgrade print it with
// --output json: template and file data are base64, as Helm encodes []byte.
func releaseJSON(t *testing.T, revision int, chart ChartContent, config interface{}, manifest string) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]interface{}{
		"name": ReleaseName, "namespace": "ns", "version": revision,
		"info":   map[string]interface{}{"status": "deployed"},
		"chart":  chart,
		"config": config, "manifest": manifest,
		"hooks": []interface{}{map[string]interface{}{"name": "certgen", "manifest": "kind: Job"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// fakeBundleHelm writes a helm stand-in that serves revision 6 through helm
// status, a dry-run upgrade through helm upgrade, and logs every call and
// the values file the upgrade received.
func fakeBundleHelm(t *testing.T, statusRevision int) (*ShellClient, string) {
	t.Helper()
	dir := t.TempDir()
	write := func(name string, b []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("status.json", releaseJSON(t, statusRevision, baseChart(), nil, deployedManifest))
	write("upgrade.json", releaseJSON(t, 7, baseChart(), map[string]interface{}{"server": map[string]interface{}{"replicas": 1}}, deployedManifest))
	script := "#!/bin/sh\n" +
		"echo \"$*\" >> " + dir + "/calls\n" +
		"case \"$*\" in\n" +
		"  \"status \"*\"--revision 6\"*) cat " + dir + "/status.json ;;\n" +
		"  \"status \"*) echo 'Error: release: not found' >&2; exit 1 ;;\n" +
		"  \"upgrade \"*) prev=''; for a in \"$@\"; do if [ \"$prev\" = --values ]; then cp \"$a\" " + dir + "/values.yaml; fi; prev=$a; done; cat " + dir + "/upgrade.json ;;\n" +
		"  *) echo \"unexpected $*\" >&2; exit 1 ;;\n" +
		"esac\n"
	bin := filepath.Join(dir, "helm")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return &ShellClient{HelmBinary: bin, ChartPath: "/charts/openshell.tgz"}, dir
}

// The deployed bundle is read for an exact revision, and the controller
// chart is rendered as a server-side dry-run upgrade with exactly the given
// values and no routing decision applied.
// Verifies: OSG-SVCX-03
func TestShellClientReadsAndRendersReleaseBundles(t *testing.T) {
	c, dir := fakeBundleHelm(t, 6)
	b, err := c.ReleaseBundle(t.Context(), "ns", 6)
	if err != nil {
		t.Fatal(err)
	}
	if b.Revision != 6 || b.Manifest != deployedManifest || len(b.Config) != 0 || len(ChartDifferences(b.Chart, baseChart())) != 0 {
		t.Fatalf("bundle %+v", b)
	}
	if _, err := c.ReleaseBundle(t.Context(), "ns", 5); err == nil {
		t.Fatal("a missing revision must be an error")
	}
	if _, err := c.ReleaseBundle(t.Context(), "ns", 0); err == nil {
		t.Fatal("revision 0 is not an exact revision")
	}

	c.RequireServiceRoutingDecisions()
	values := map[string]interface{}{"server": map[string]interface{}{"replicas": 1, "drivers": map[string]interface{}{"kubernetes": map[string]interface{}{"workspaceMode": "managed"}}}}
	r, err := c.RenderUpgrade(t.Context(), "ns", values)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if r.Revision != 7 || r.Manifest != deployedManifest || len(ChartDifferences(r.Chart, baseChart())) != 0 {
		t.Fatalf("rendered %+v", r)
	}
	if _, ok := lookupNested(values, GatewayServiceRoutingPath...); ok {
		t.Fatal("render applied a routing decision to the values")
	}
	log, err := os.ReadFile(filepath.Join(dir, "calls"))
	if err != nil {
		t.Fatal(err)
	}
	var upgrade string
	for _, line := range strings.Split(strings.TrimSpace(string(log)), "\n") {
		if strings.HasPrefix(line, "upgrade ") {
			upgrade = line
		}
	}
	for _, want := range []string{"upgrade openshell-gateway /charts/openshell.tgz", "--namespace ns", "--reset-values", "--dry-run=server", "--output json"} {
		if !strings.Contains(upgrade, want) {
			t.Fatalf("upgrade call %q lacks %q", upgrade, want)
		}
	}
	file, err := os.ReadFile(filepath.Join(dir, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(file), "openshell.gateway") {
		t.Fatalf("rendered values carry a routing decision:\n%s", file)
	}

	// A status read that returns another revision is not that revision.
	c, _ = fakeBundleHelm(t, 5)
	if _, err := c.ReleaseBundle(t.Context(), "ns", 6); err == nil {
		t.Fatal("a bundle of another revision must be an error")
	}
}

// Verifies: OSG-SVCX-03
func TestParseReleaseBundleRequiresAChart(t *testing.T) {
	if _, err := parseReleaseBundle([]byte(`{"version":3,"manifest":"x"}`)); err == nil {
		t.Fatal("a release without a chart must be an error")
	}
	if _, err := parseReleaseBundle([]byte(`not json`)); err == nil {
		t.Fatal("invalid JSON must be an error")
	}
}
