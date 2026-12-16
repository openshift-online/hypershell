package helm

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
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

// releaseJSON is a release as Helm records it and as helm upgrade prints it
// with --output json: template and file data are base64, as Helm encodes
// []byte.
func releaseJSON(t *testing.T, name, namespace string, revision int, chart *ChartContent, config interface{}, manifest string) []byte {
	t.Helper()
	rel := map[string]interface{}{
		"name": name, "namespace": namespace, "version": revision,
		"info":   map[string]interface{}{"status": "deployed"},
		"config": config, "manifest": manifest,
		"hooks": []interface{}{map[string]interface{}{"name": "certgen", "manifest": "kind: Job"}},
	}
	if chart != nil {
		rel["chart"] = chart
	}
	b, err := json.Marshal(rel)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// releaseRecord encodes a release as Helm's Secret storage driver stores it
// in data.release: base64 text of the gzip-compressed release JSON.
func releaseRecord(t *testing.T, release []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(release); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return []byte(base64.StdEncoding.EncodeToString(buf.Bytes()))
}

// fakeReleaseSecrets serves release records keyed by namespace/name and
// logs every read.
func fakeReleaseSecrets(records map[string][]byte, reads *[]string) ReleaseSecretReader {
	return func(_ context.Context, namespace, name string) (map[string][]byte, error) {
		*reads = append(*reads, namespace+"/"+name)
		rec, ok := records[namespace+"/"+name]
		if !ok {
			return nil, fmt.Errorf("secrets %q not found", name)
		}
		return map[string][]byte{"release": rec}, nil
	}
}

// fakeBundleHelm writes a helm stand-in that serves a dry-run upgrade
// through helm upgrade and logs every call and the values file the upgrade
// received. helm status prints the release without its chart, as real Helm
// does, so a bundle read through it would fail.
func fakeBundleHelm(t *testing.T) (*ShellClient, string) {
	t.Helper()
	dir := t.TempDir()
	write := func(name string, b []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	chart := baseChart()
	write("status.json", releaseJSON(t, ReleaseName, "ns", 6, nil, nil, deployedManifest))
	write("upgrade.json", releaseJSON(t, ReleaseName, "ns", 7, &chart, map[string]interface{}{"server": map[string]interface{}{"replicas": 1}}, deployedManifest))
	script := "#!/bin/sh\n" +
		"echo \"$*\" >> " + dir + "/calls\n" +
		"case \"$*\" in\n" +
		"  \"status \"*) cat " + dir + "/status.json ;;\n" +
		"  \"upgrade \"*) prev=''; for a in \"$@\"; do if [ \"$prev\" = --values ]; then cp \"$a\" " + dir + "/values.yaml; fi; prev=$a; done; cat " + dir + "/upgrade.json ;;\n" +
		"  *) echo \"unexpected $*\" >&2; exit 1 ;;\n" +
		"esac\n"
	bin := filepath.Join(dir, "helm")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return &ShellClient{HelmBinary: bin, ChartPath: "/charts/openshell.tgz"}, dir
}

// The deployed bundle is read from the release record Helm stored for an
// exact revision, never from helm status, which strips the chart.
// Verifies: OSG-SVCX-03
func TestShellClientReadsDeployedBundlesFromReleaseRecords(t *testing.T) {
	chart := baseChart()
	other := baseChart()
	other.Metadata = map[string]interface{}{"apiVersion": "v2", "name": "other", "version": "1.0.0"}
	records := map[string][]byte{
		"ns/sh.helm.release.v1.openshell-gateway.v6":    releaseRecord(t, releaseJSON(t, ReleaseName, "ns", 6, &chart, nil, deployedManifest)),
		"ns/sh.helm.release.v1.openshell-gateway.v8":    releaseRecord(t, releaseJSON(t, ReleaseName, "ns", 9, &chart, nil, deployedManifest)),
		"ns/sh.helm.release.v1.openshell-gateway.v10":   releaseRecord(t, releaseJSON(t, "other", "ns", 10, &chart, nil, deployedManifest)),
		"ns/sh.helm.release.v1.openshell-gateway.v11":   releaseRecord(t, releaseJSON(t, ReleaseName, "elsewhere", 11, &chart, nil, deployedManifest)),
		"ns/sh.helm.release.v1.openshell-gateway.v12":   releaseRecord(t, releaseJSON(t, ReleaseName, "ns", 12, nil, nil, deployedManifest)),
		"ns/sh.helm.release.v1.openshell-gateway.v13":   []byte("not base64!"),
		"ns/sh.helm.release.v1.openshell-gateway.v14":   []byte(base64.StdEncoding.EncodeToString(releaseJSON(t, ReleaseName, "ns", 14, &other, nil, deployedManifest))),
		"ns/sh.helm.release.v1.openshell-gateway.v15":   []byte(base64.StdEncoding.EncodeToString([]byte{0x1f, 0x8b, 0x08, 0, 1, 2})),
		"other/sh.helm.release.v1.openshell-gateway.v6": releaseRecord(t, releaseJSON(t, ReleaseName, "other", 6, &other, nil, deployedManifest)),
	}
	var reads []string
	c, dir := fakeBundleHelm(t)
	c.ReleaseSecrets = fakeReleaseSecrets(records, &reads)

	b, err := c.ReleaseBundle(t.Context(), "ns", 6)
	if err != nil {
		t.Fatal(err)
	}
	if b.Revision != 6 || b.Manifest != deployedManifest || len(b.Config) != 0 || len(ChartDifferences(b.Chart, baseChart())) != 0 {
		t.Fatalf("bundle %+v", b)
	}
	if len(reads) != 1 || reads[0] != "ns/sh.helm.release.v1.openshell-gateway.v6" {
		t.Fatalf("reads %v", reads)
	}
	// An uncompressed record decodes as Helm's own decoder accepts it.
	b, err = c.ReleaseBundle(t.Context(), "ns", 14)
	if err != nil {
		t.Fatalf("uncompressed record: %v", err)
	}
	if len(ChartDifferences(b.Chart, other)) != 0 {
		t.Fatalf("uncompressed bundle chart %+v", b.Chart)
	}
	for _, tc := range []struct {
		name     string
		revision int
	}{
		{"missing revision", 5},
		{"revision 0 is not exact", 0},
		{"record of another revision", 8},
		{"record of another release", 10},
		{"record of another namespace", 11},
		{"record without a chart", 12},
		{"record that is not base64", 13},
		{"corrupt gzip", 15},
	} {
		if _, err := c.ReleaseBundle(t.Context(), "ns", tc.revision); err == nil {
			t.Errorf("%s: want an error", tc.name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "calls")); !os.IsNotExist(err) {
		t.Fatalf("bundle reads must not run helm: %v", err)
	}

	// Without a release record reader no bundle is read, so no
	// configuration-only change is proven.
	c.ReleaseSecrets = nil
	if _, err := c.ReleaseBundle(t.Context(), "ns", 6); err == nil {
		t.Fatal("a client without a release record reader must fail closed")
	}
}

// Helm's status output carries no chart, so it can never serve as a deployed
// bundle; the fake helm reproduces that.
// Verifies: OSG-SVCX-03
func TestHelmStatusOutputCannotProveTheChart(t *testing.T) {
	c, _ := fakeBundleHelm(t)
	out, _, err := c.helmJSON(t.Context(), "status", ReleaseName, "--namespace", "ns", "--revision", "6", "--output", "json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseReleaseBundle(out); err == nil {
		t.Fatal("helm status output must not parse as a release bundle")
	}
}

// The controller chart is rendered as a server-side dry-run upgrade with
// exactly the given values and no routing decision applied.
// Verifies: OSG-SVCX-03
func TestShellClientRendersUpgradeBundles(t *testing.T) {
	c, dir := fakeBundleHelm(t)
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
