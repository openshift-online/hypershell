package kustomize

import (
	"strings"
	"testing"

	"sigs.k8s.io/kustomize/kyaml/filesys"
)

// writeInMemory builds an in-memory filesystem from a map of path -> contents.
func writeInMemory(t *testing.T, files map[string]string) filesys.FileSystem {
	t.Helper()
	fSys := filesys.MakeFsInMemory()
	for path, contents := range files {
		if err := fSys.WriteFile(path, []byte(contents)); err != nil {
			t.Fatalf("writing %s to in-memory fs: %v", path, err)
		}
	}
	return fSys
}

func TestBuild_SingleResource(t *testing.T) {
	fSys := writeInMemory(t, map[string]string{
		"/root/kustomization.yaml": `apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - gateway.yaml
`,
		"/root/gateway.yaml": `apiVersion: hypershell.redhat.io/v1
kind: Gateway
metadata:
  name: test-gateway
spec:
  cluster_id: cluster-1
`,
	})

	resMap, err := Build(fSys, "/root")
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if got := len(resMap.Resources()); got != 1 {
		t.Fatalf("Build() rendered %d resources, want 1", got)
	}
	if got := resMap.Resources()[0].GetKind(); got != "Gateway" {
		t.Errorf("Build() kind = %q, want Gateway", got)
	}
	if got := resMap.Resources()[0].GetName(); got != "test-gateway" {
		t.Errorf("Build() name = %q, want test-gateway", got)
	}
}

func TestBuild_BasesAndOverlays(t *testing.T) {
	// An overlay that references a base and patches the base resource. Exercises
	// multi-directory rendering entirely in memory.
	fSys := writeInMemory(t, map[string]string{
		"/base/kustomization.yaml": `apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - gateway.yaml
  - template.yaml
`,
		"/base/gateway.yaml": `apiVersion: hypershell.redhat.io/v1
kind: Gateway
metadata:
  name: gateway-1
spec:
  cluster_id: base-cluster
`,
		"/base/template.yaml": `apiVersion: hypershell.redhat.io/v1
kind: SandboxTemplate
metadata:
  name: template-1
spec:
  image: example.com/gateway:v1
`,
		"/overlay/kustomization.yaml": `apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - ../base
commonLabels:
  env: prod
`,
	})

	resMap, err := Build(fSys, "/overlay")
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if got := len(resMap.Resources()); got != 2 {
		t.Fatalf("Build() rendered %d resources, want 2", got)
	}

	kinds := map[string]int{}
	for _, r := range resMap.Resources() {
		kinds[r.GetKind()]++
		labels := r.GetLabels()
		if labels["env"] != "prod" {
			t.Errorf("resource %s/%s missing overlay label env=prod, got %v", r.GetKind(), r.GetName(), labels)
		}
	}
	if kinds["Gateway"] != 1 || kinds["SandboxTemplate"] != 1 {
		t.Errorf("Build() kinds = %v, want 1 Gateway and 1 SandboxTemplate", kinds)
	}
}

func TestBuildYAML_RendersStream(t *testing.T) {
	fSys := writeInMemory(t, map[string]string{
		"/root/kustomization.yaml": `apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - resources.yaml
`,
		"/root/resources.yaml": `apiVersion: hypershell.redhat.io/v1
kind: Gateway
metadata:
  name: gateway-1
---
apiVersion: hypershell.redhat.io/v1
kind: SandboxTemplate
metadata:
  name: template-1
`,
	})

	out, err := BuildYAML(fSys, "/root")
	if err != nil {
		t.Fatalf("BuildYAML() error = %v", err)
	}
	text := string(out)
	if !strings.Contains(text, "kind: Gateway") || !strings.Contains(text, "kind: SandboxTemplate") {
		t.Errorf("BuildYAML() output missing expected kinds:\n%s", text)
	}
}

func TestBuild_MissingKustomization(t *testing.T) {
	fSys := filesys.MakeFsInMemory()
	_, err := Build(fSys, "/empty")
	if err == nil {
		t.Fatal("Build() expected error for missing kustomization, got nil")
	}
	if !strings.Contains(err.Error(), "kustomize build failed") {
		t.Errorf("Build() error = %v, want it wrapped with 'kustomize build failed'", err)
	}
}

func TestBuild_MissingReferencedResource(t *testing.T) {
	fSys := writeInMemory(t, map[string]string{
		"/root/kustomization.yaml": `apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - missing.yaml
`,
	})
	_, err := Build(fSys, "/root")
	if err == nil {
		t.Fatal("Build() expected error for missing referenced resource, got nil")
	}
	if !strings.Contains(err.Error(), "kustomize build failed") {
		t.Errorf("Build() error = %v, want it wrapped with 'kustomize build failed'", err)
	}
}

func TestBuild_NilFilesystem(t *testing.T) {
	_, err := Build(nil, "/root")
	if err == nil {
		t.Fatal("Build() expected error for nil filesystem, got nil")
	}
}

// originFiles is a kustomize root with an object in the root kustomization, an
// object in a nested local base, and a generated object.
func originFiles() map[string]string {
	return map[string]string{
		"/kustomization.yaml": `apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - gateway.yaml
  - base/platform
configMapGenerator:
  - name: generated
    literals:
      - key=value
`,
		"/gateway.yaml": `apiVersion: hypershell.redhat.io/v1
kind: Gateway
metadata:
  name: gw-a
`,
		"/base/platform/kustomization.yaml": `resources:
  - ci-trust.yaml
  - ../shared
`,
		"/base/platform/ci-trust.yaml": `apiVersion: hypershell.redhat.io/v1
kind: CITrust
metadata:
  name: ci-main
`,
		"/base/shared/kustomization.yaml": `resources:
  - template.yaml
`,
		"/base/shared/template.yaml": `apiVersion: hypershell.redhat.io/v1
kind: SandboxTemplate
metadata:
  name: st-a
  annotations:
    team: core
`,
	}
}

func TestBuild_OriginAnnotationsOffByDefault(t *testing.T) {
	resMap, err := Build(writeInMemory(t, originFiles()), "/")
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	for _, r := range resMap.Resources() {
		if _, ok := r.GetAnnotations()[OriginAnnotationKey]; ok {
			t.Errorf("%s/%s carries %s without the option", r.GetKind(), r.GetName(), OriginAnnotationKey)
		}
	}
}

func TestBuild_WithOriginAnnotations(t *testing.T) {
	files := originFiles()
	fSys := writeInMemory(t, files)
	resMap, err := Build(fSys, "/", WithOriginAnnotations())
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	want := map[string]string{
		"Gateway/gw-a":         "gateway.yaml",
		"CITrust/ci-main":      "base/platform/ci-trust.yaml",
		"SandboxTemplate/st-a": "base/shared/template.yaml",
	}
	for _, r := range resMap.Resources() {
		key := r.GetKind() + "/" + r.GetName()
		if _, ok := r.GetAnnotations()[OriginAnnotationKey]; !ok {
			t.Errorf("%s has no %s with the option", key, OriginAnnotationKey)
			continue
		}
		origin, err := r.GetOrigin()
		if err != nil {
			t.Fatalf("%s: GetOrigin() error = %v", key, err)
		}
		if r.GetKind() == "ConfigMap" {
			if origin.Path != "" || origin.Repo != "" || origin.ConfiguredIn == "" {
				t.Errorf("%s origin = %+v, want only configuredIn", key, origin)
			}
			continue
		}
		if origin.Path != want[key] || origin.Repo != "" {
			t.Errorf("%s origin = %+v, want path %q and no repo", key, origin, want[key])
		}
	}

	// The option changes no file of the filesystem.
	for path, contents := range files {
		got, err := fSys.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile(%s) error = %v", path, err)
		}
		if string(got) != contents {
			t.Errorf("%s changed by the build:\n%s", path, got)
		}
	}
}

func TestBuild_OriginAnnotationsRemovedRenderMatchesDefault(t *testing.T) {
	plain, err := Build(writeInMemory(t, originFiles()), "/")
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	annotated, err := Build(writeInMemory(t, originFiles()), "/", WithOriginAnnotations())
	if err != nil {
		t.Fatalf("Build(WithOriginAnnotations) error = %v", err)
	}
	if len(plain.Resources()) != len(annotated.Resources()) {
		t.Fatalf("rendered %d resources with the option, want %d", len(annotated.Resources()), len(plain.Resources()))
	}
	for i, r := range annotated.Resources() {
		if err := r.SetOrigin(nil); err != nil {
			t.Fatalf("SetOrigin(nil) error = %v", err)
		}
		got, err := r.AsYAML()
		if err != nil {
			t.Fatal(err)
		}
		want, err := plain.Resources()[i].AsYAML()
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Errorf("resource %d without the origin annotation differs from the default render:\ngot:\n%s\nwant:\n%s", i, got, want)
		}
	}
}

func TestBuild_WithOriginAnnotationsKeepsDeclaredBuildMetadata(t *testing.T) {
	files := originFiles()
	files["/kustomization.yaml"] = `resources: [gateway.yaml]
buildMetadata: [originAnnotations]
`
	resMap, err := Build(writeInMemory(t, files), "/", WithOriginAnnotations())
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	origin, err := resMap.Resources()[0].GetOrigin()
	if err != nil || origin == nil || origin.Path != "gateway.yaml" {
		t.Fatalf("origin = %+v, %v; want path gateway.yaml", origin, err)
	}
}

func TestWithOriginAnnotations_InvalidContentUnchanged(t *testing.T) {
	for _, in := range []string{"- a\n- b\n", "buildMetadata: managedByLabel\n", ": : :\n"} {
		if got := string(withOriginAnnotations([]byte(in))); got != in {
			t.Errorf("withOriginAnnotations(%q) = %q, want it unchanged", in, got)
		}
	}
}

func TestBuild_WithOriginAnnotationsNestedRoot(t *testing.T) {
	fSys := writeInMemory(t, map[string]string{
		"/repo/.hypershell/kustomization.yaml": "resources:\n  - gateways/gw.yaml\n",
		"/repo/.hypershell/gateways/gw.yaml": `apiVersion: hypershell.redhat.io/v1
kind: Gateway
metadata:
  name: gw-a
`,
	})
	resMap, err := Build(fSys, "/repo/.hypershell", WithOriginAnnotations())
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	origin, err := resMap.Resources()[0].GetOrigin()
	if err != nil || origin == nil || origin.Path != "gateways/gw.yaml" {
		t.Fatalf("origin = %+v, %v; want path gateways/gw.yaml", origin, err)
	}
}
