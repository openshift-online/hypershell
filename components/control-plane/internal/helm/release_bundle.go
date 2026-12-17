package helm

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"sigs.k8s.io/yaml"
)

// ReleaseBundle is a chart and the manifest Helm rendered from it: either
// what one deployed revision recorded (its Helm release record), or what an
// upgrade through the controller's chart would render (helm upgrade
// --dry-run=server). The configuration-only proof (OSG-SVCX-03) compares the
// two, so an upgrade never carries a chart other than the deployed one.
type ReleaseBundle struct {
	// Revision is the release revision the bundle belongs to; for a dry-run
	// render it is the revision the upgrade would create.
	Revision int
	// Chart is the full chart content Helm loaded.
	Chart ChartContent
	// Config are the user-supplied values the manifest was rendered with.
	Config map[string]interface{}
	// Manifest is the rendered manifest without hooks.
	Manifest string
}

// ChartContent is a chart as Helm records it in a release: metadata, lock,
// templates, default values, schema and the other chart files. Template and
// file data are the exact bytes of the chart archive.
type ChartContent struct {
	Metadata  map[string]interface{} `json:"metadata"`
	Lock      interface{}            `json:"lock"`
	Templates []ChartFile            `json:"templates"`
	Values    map[string]interface{} `json:"values"`
	Schema    []byte                 `json:"schema"`
	Files     []ChartFile            `json:"files"`
}

// ChartFile is one chart template or file.
type ChartFile struct {
	Name string `json:"name"`
	Data []byte `json:"data"`
}

// ReleaseSecretReader reads one Secret in namespace and returns its data.
// The controller wires it to its Kubernetes client.
type ReleaseSecretReader func(ctx context.Context, namespace, name string) (map[string][]byte, error)

// releaseSecretName is the Secret in which Helm's default storage driver
// records one revision of a release.
func releaseSecretName(revision int) string {
	return "sh.helm.release.v1." + ReleaseName + ".v" + strconv.Itoa(revision)
}

// ReleaseBundle reads the chart and manifest recorded in revision of the
// gateway release in namespace. revision must name an exact revision, so the
// bundle belongs to the release the proof inspects.
//
// The bundle is read from the release record Helm stores, not from helm
// status: helm status strips the chart from its output, so it cannot prove
// which chart the revision deployed.
func (c *ShellClient) ReleaseBundle(ctx context.Context, namespace string, revision int) (*ReleaseBundle, error) {
	if revision <= 0 {
		return nil, fmt.Errorf("read helm release %s in %s: revision %d is not an exact revision", ReleaseName, namespace, revision)
	}
	if c.ReleaseSecrets == nil {
		return nil, fmt.Errorf("read helm release %s revision %d in %s: no release record reader is configured", ReleaseName, revision, namespace)
	}
	data, err := c.ReleaseSecrets(ctx, namespace, releaseSecretName(revision))
	if err != nil {
		return nil, fmt.Errorf("read helm release %s revision %d in %s: %w", ReleaseName, revision, namespace, err)
	}
	raw, err := decodeReleaseRecord(data["release"])
	if err != nil {
		return nil, fmt.Errorf("decode helm release %s revision %d in %s: %w", ReleaseName, revision, namespace, err)
	}
	var id struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
	}
	if err := json.Unmarshal(raw, &id); err != nil {
		return nil, fmt.Errorf("decode helm release %s revision %d in %s: %w", ReleaseName, revision, namespace, err)
	}
	if id.Name != ReleaseName || id.Namespace != namespace {
		return nil, fmt.Errorf("helm release record %s in %s names release %s in %s", releaseSecretName(revision), namespace, id.Name, id.Namespace)
	}
	b, err := parseReleaseBundle(raw)
	if err != nil {
		return nil, fmt.Errorf("parse helm release %s revision %d in %s: %w", ReleaseName, revision, namespace, err)
	}
	if b.Revision != revision {
		return nil, fmt.Errorf("helm release %s in %s: read revision %d, want %d", ReleaseName, namespace, b.Revision, revision)
	}
	return b, nil
}

// maxReleaseRecord bounds a decompressed release record. Kubernetes limits
// the Secret to 1 MiB compressed; a gateway release is far smaller.
const maxReleaseRecord = 32 << 20

// decodeReleaseRecord decodes the release record of Helm's storage drivers:
// base64 text of the gzip-compressed release JSON (helm.sh/helm/v3
// pkg/storage/driver encodeRelease). An uncompressed record is accepted, as
// Helm's own decoder does.
func decodeReleaseRecord(record []byte) ([]byte, error) {
	if len(record) == 0 {
		return nil, fmt.Errorf("release record is empty")
	}
	b, err := base64.StdEncoding.DecodeString(string(record))
	if err != nil {
		return nil, fmt.Errorf("decode base64: %w", err)
	}
	if len(b) < 3 || !bytes.Equal(b[:3], []byte{0x1f, 0x8b, 0x08}) {
		return b, nil
	}
	r, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("open gzip: %w", err)
	}
	defer func() { _ = r.Close() }()
	out, err := io.ReadAll(io.LimitReader(r, maxReleaseRecord+1))
	if err != nil {
		return nil, fmt.Errorf("decompress: %w", err)
	}
	if len(out) > maxReleaseRecord {
		return nil, fmt.Errorf("release record exceeds %d bytes", maxReleaseRecord)
	}
	return out, nil
}

// RenderUpgrade renders an upgrade of the gateway release in namespace
// through the controller's chart with exactly values, without applying it
// (helm upgrade --dry-run=server). Server mode resolves lookup calls and API
// capabilities against the cluster, as the real upgrade does. No routing
// decision is applied: the render must use the values as given.
func (c *ShellClient) RenderUpgrade(ctx context.Context, namespace string, values map[string]interface{}) (*ReleaseBundle, error) {
	valuesFile, err := writeValuesFile(values)
	if err != nil {
		return nil, fmt.Errorf("write values file: %w", err)
	}
	defer func() { _ = os.Remove(valuesFile) }()
	out, found, err := c.helmJSON(ctx, "upgrade", ReleaseName, c.ChartPath,
		"--namespace", namespace,
		"--reset-values",
		"--dry-run=server",
		"--values", valuesFile,
		"--output", "json")
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("helm release %s in %s disappeared while an upgrade was rendered", ReleaseName, namespace)
	}
	b, err := parseReleaseBundle(out)
	if err != nil {
		return nil, fmt.Errorf("parse rendered upgrade of %s in %s: %w", ReleaseName, namespace, err)
	}
	return b, nil
}

// parseReleaseBundle decodes a Helm release as Helm records it and as helm
// upgrade prints it with --output json.
func parseReleaseBundle(out []byte) (*ReleaseBundle, error) {
	var rel struct {
		Version  int                    `json:"version"`
		Chart    *ChartContent          `json:"chart"`
		Config   map[string]interface{} `json:"config"`
		Manifest string                 `json:"manifest"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &rel); err != nil {
		return nil, fmt.Errorf("decode release: %w", err)
	}
	if rel.Chart == nil || rel.Chart.Metadata == nil {
		return nil, fmt.Errorf("release carries no chart")
	}
	if rel.Config == nil {
		rel.Config = map[string]interface{}{}
	}
	return &ReleaseBundle{Revision: rel.Version, Chart: *rel.Chart, Config: rel.Config, Manifest: rel.Manifest}, nil
}

// ChartDifferences lists what differs between two charts: metadata, lock,
// default values, schema, and each template or file by name. It is empty
// only when both charts have the same content. A chart that declares
// dependencies is never proven equal: Helm does not record subchart content
// in a release, so it cannot be compared.
func ChartDifferences(a, b ChartContent) []string {
	var out []string
	if !reflect.DeepEqual(normalizeJSON(a.Metadata), normalizeJSON(b.Metadata)) {
		out = append(out, "metadata")
	}
	for _, c := range []ChartContent{a, b} {
		if deps, _ := c.Metadata["dependencies"].([]interface{}); len(deps) > 0 {
			out = append(out, "dependencies")
			break
		}
	}
	if !reflect.DeepEqual(normalizeJSON(a.Lock), normalizeJSON(b.Lock)) {
		out = append(out, "lock")
	}
	if !reflect.DeepEqual(normalizeJSON(emptyAsNil(a.Values)), normalizeJSON(emptyAsNil(b.Values))) {
		out = append(out, "values")
	}
	if !bytes.Equal(a.Schema, b.Schema) {
		out = append(out, "schema")
	}
	out = append(out, fileDifferences("templates", a.Templates, b.Templates)...)
	out = append(out, fileDifferences("files", a.Files, b.Files)...)
	return out
}

func emptyAsNil(m map[string]interface{}) interface{} {
	if len(m) == 0 {
		return nil
	}
	return m
}

// normalizeJSON returns v decoded from its JSON encoding, so values decoded
// from different sources compare equal when their JSON is equal. A value
// that cannot be encoded is returned unchanged, which compares unequal to
// any decoded value.
func normalizeJSON(v interface{}) interface{} {
	raw, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out interface{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return v
	}
	return out
}

// fileDifferences lists the names, under kind, of files that exist in only
// one list, differ in content, or appear more than once in a list.
func fileDifferences(kind string, a, b []ChartFile) []string {
	index := func(files []ChartFile) (map[string][]byte, []string) {
		m := make(map[string][]byte, len(files))
		var dup []string
		for _, f := range files {
			if _, ok := m[f.Name]; ok {
				dup = append(dup, kind+"/"+f.Name)
			}
			m[f.Name] = f.Data
		}
		return m, dup
	}
	am, adup := index(a)
	bm, bdup := index(b)
	out := append(adup, bdup...)
	names := map[string]bool{}
	for n := range am {
		names[n] = true
	}
	for n := range bm {
		names[n] = true
	}
	for n := range names {
		ad, aok := am[n]
		bd, bok := bm[n]
		if aok != bok || !bytes.Equal(ad, bd) {
			out = append(out, kind+"/"+n)
		}
	}
	sort.Strings(out)
	return out
}

// ManifestDifferences compares two rendered Helm manifests object by
// object. Objects are keyed by apiVersion, kind, namespace and name, and
// compared after decoding, so document order, comments (including Helm's
// "# Source:" lines), separators and formatting do not matter. It returns
// the keys of objects that exist in only one manifest or differ. An error
// means a manifest could not be decoded; nothing is then proven.
func ManifestDifferences(a, b string) ([]string, error) {
	am, err := manifestObjects(a)
	if err != nil {
		return nil, fmt.Errorf("decode first manifest: %w", err)
	}
	bm, err := manifestObjects(b)
	if err != nil {
		return nil, fmt.Errorf("decode second manifest: %w", err)
	}
	keys := map[string]bool{}
	for k := range am {
		keys[k] = true
	}
	for k := range bm {
		keys[k] = true
	}
	var out []string
	for k := range keys {
		ao, aok := am[k]
		bo, bok := bm[k]
		if aok != bok || !reflect.DeepEqual(ao, bo) {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out, nil
}

// manifestObjects decodes every non-empty document of manifest, keyed by
// apiVersion/kind/namespace/name. A document without a kind or name, or a
// key that appears twice, is an error.
func manifestObjects(manifest string) (map[string]interface{}, error) {
	out := map[string]interface{}{}
	for i, doc := range splitYAMLDocuments(manifest) {
		var obj map[string]interface{}
		if err := yaml.Unmarshal([]byte(doc), &obj); err != nil {
			return nil, fmt.Errorf("document %d: %w", i+1, err)
		}
		if len(obj) == 0 {
			// Only comments or whitespace.
			continue
		}
		apiVersion, _ := obj["apiVersion"].(string)
		kind, _ := obj["kind"].(string)
		meta, _ := obj["metadata"].(map[string]interface{})
		name, _ := meta["name"].(string)
		namespace, _ := meta["namespace"].(string)
		if kind == "" || name == "" {
			return nil, fmt.Errorf("document %d has no kind or name", i+1)
		}
		key := apiVersion + "/" + kind + "/" + namespace + "/" + name
		if _, ok := out[key]; ok {
			return nil, fmt.Errorf("object %s appears twice", key)
		}
		out[key] = obj
	}
	return out, nil
}

// splitYAMLDocuments splits a multi-document YAML stream on "---" separator
// lines.
func splitYAMLDocuments(s string) []string {
	var docs []string
	var cur []string
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimRight(line, " \t\r")
		if trimmed == "---" || strings.HasPrefix(trimmed, "--- ") {
			docs = append(docs, strings.Join(cur, "\n"))
			cur = cur[:0]
			if rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "---")); rest != "" && !strings.HasPrefix(rest, "#") {
				cur = append(cur, rest)
			}
			continue
		}
		cur = append(cur, line)
	}
	return append(docs, strings.Join(cur, "\n"))
}
