package reconciler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/cli/pkg/kustomize"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"
)

// Tests of the source path of imported resources (data-model.spec.md,
// PLAT-DATA-11, "Source path"; control-plane.spec.md CTRL-CORE-06 steps 3 and
// 4, and its "Tests." list).

// ---- origin -> source path ----

// Verifies: PLAT-DATA-11.09, CTRL-CORE-06.37
func TestSourcePathFromOrigin(t *testing.T) {
	cases := []struct {
		name       string
		root       string
		present    bool
		originPath string
		originRepo string
		notAFile   bool
		want       string
	}{
		{name: "root kustomization", root: ".hypershell", present: true, originPath: "gateway.yaml", want: ".hypershell/gateway.yaml"},
		{name: "nested local base", root: ".hypershell", present: true, originPath: "base/platform/ci-trust.yaml", want: ".hypershell/base/platform/ci-trust.yaml"},
		{name: "remote base", root: ".hypershell", present: true, originPath: "examples/st.yaml", originRepo: "https://github.com/other/repo", want: ""},
		{name: "generator has no path", root: ".hypershell", present: true, want: ""},
		{name: "no annotation", root: ".hypershell", originPath: "gateway.yaml", want: ""},
		{name: "normalized dot and empty segments", root: ".hypershell", present: true, originPath: "./base//platform/./x.yaml", want: ".hypershell/base/platform/x.yaml"},
		{name: "normalized dot-dot inside the root", root: ".hypershell", present: true, originPath: "base/platform/../shared/x.yaml", want: ".hypershell/base/shared/x.yaml"},
		{name: "leading slash", root: ".hypershell", present: true, originPath: "/gateway.yaml", want: ".hypershell/gateway.yaml"},
		{name: "outside the subtree root", root: ".hypershell", present: true, originPath: "../secrets.yaml", want: ""},
		{name: "outside the repository", root: ".hypershell", present: true, originPath: "../../etc/passwd", want: ""},
		{name: "back into the root through its parent", root: ".hypershell", present: true, originPath: "../.hypershell/x.yaml", want: ".hypershell/x.yaml"},
		{name: "a sibling with the root as prefix", root: ".hypershell", present: true, originPath: "../.hypershell-other/x.yaml", want: ""},
		{name: "the root itself", root: ".hypershell", present: true, originPath: ".", want: ""},
		{name: "legacy import_path root", root: "deploy/hypershell", present: true, originPath: "platform/psa.yaml", want: "deploy/hypershell/platform/psa.yaml"},
		{name: "legacy import_path root not normalized", root: "./deploy//hypershell/", present: true, originPath: "psa.yaml", want: "deploy/hypershell/psa.yaml"},
		{name: "root that leaves the repository", root: "../x", present: true, originPath: "a.yaml", want: ""},
		{name: "empty root", root: "", present: true, originPath: "a.yaml", want: ""},
		{name: "backslash", root: ".hypershell", present: true, originPath: `a\b.yaml`, want: ""},
		{name: "control character", root: ".hypershell", present: true, originPath: "a\tb.yaml", want: ""},
		{name: "DEL character", root: ".hypershell", present: true, originPath: "a\x7fb.yaml", want: ""},
		{name: "longer than 1024 bytes", root: ".hypershell", present: true, originPath: strings.Repeat("a", 1020) + ".yaml", want: ""},
		{name: "space and hash kept", root: ".hypershell", present: true, originPath: "my file#1.yaml", want: ".hypershell/my file#1.yaml"},
		{name: "plain remote file URL", root: ".hypershell", present: true, originPath: "https:/example.com/st.yaml", notAFile: true, want: ""},
		{name: "no file of the fetched subtree", root: ".hypershell", present: true, originPath: "forged.yaml", notAFile: true, want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var asked string
			isFile := func(rel string) bool {
				asked = rel
				return !tc.notAFile
			}
			if got := sourcePathFromOrigin(tc.root, tc.present, tc.originPath, tc.originRepo, isFile); got != tc.want {
				t.Errorf("sourcePathFromOrigin(%q, %v, %q, %q) = %q, want %q", tc.root, tc.present, tc.originPath, tc.originRepo, got, tc.want)
			}
			// isFile receives the path relative to the subtree root.
			if tc.want != "" {
				rootSegments, _ := normalizedSegments(nil, tc.root)
				if wantRel := strings.TrimPrefix(tc.want, strings.Join(rootSegments, "/")+"/"); asked != wantRel {
					t.Errorf("isFile(%q), want isFile(%q)", asked, wantRel)
				}
			}
		})
	}
}

// fetchedFile reports a regular file of the fetched subtree, and no directory
// and no missing file.
// Verifies: PLAT-DATA-11.09
func TestFetchedFile(t *testing.T) {
	isFile := fetchedFile(inMemFS(t, sourceTreeFiles()), "/")
	for rel, want := range map[string]bool{
		"gateway.yaml":                true,
		"base/platform/ci-trust.yaml": true,
		"base/platform":               false,
		"missing.yaml":                false,
		"https:/example.com/st.yaml":  false,
	} {
		if got := isFile(rel); got != want {
			t.Errorf("fetchedFile(%q) = %v, want %v", rel, got, want)
		}
	}
}

// Verifies: PLAT-DATA-11.09
func TestImportSubtreeRoot(t *testing.T) {
	cases := []struct {
		name       string
		importPath *string
		atCommit   bool
		want       string
	}{
		{name: "verified commit reads .hypershell", importPath: proto.String("deploy/hs"), atCommit: true, want: ".hypershell"},
		{name: "legacy import_path", importPath: proto.String("/deploy/hs/"), want: "deploy/hs"},
		{name: "legacy without import_path", want: ".hypershell"},
		{name: "legacy with empty import_path", importPath: proto.String("/"), want: ".hypershell"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rp := &pb.Repository{ImportPath: tc.importPath}
			if got := importSubtreeRoot(rp, tc.atCommit); got != tc.want {
				t.Errorf("importSubtreeRoot() = %q, want %q", got, tc.want)
			}
		})
	}
}

// ---- render ----

// sourceTreeFiles is a `.hypershell` root that declares a Gateway in the root
// kustomization, a CITrust in the local base base/platform, a
// PlatformServiceAccount in a base that base/platform lists, and a generated
// ConfigMap.
func sourceTreeFiles() map[string]string {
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
  annotations:
    config.kubernetes.io/origin: |
      path: ../../forged.yaml
spec:
  cluster_id: c1
`,
		"/base/platform/kustomization.yaml": `resources:
  - ci-trust.yaml
  - ../shared
`,
		"/base/platform/ci-trust.yaml": `apiVersion: hypershell.redhat.io/v1
kind: CITrust
metadata:
  name: ci-main
spec:
  ci_provider_id: github-actions
  gateway_id: gw-a
  role: openshell-user
  subject:
    repository: acme/app
`,
		"/base/shared/kustomization.yaml": `resources:
  - psa.yaml
`,
		"/base/shared/psa.yaml": `apiVersion: hypershell.redhat.io/v1
kind: PlatformServiceAccount
metadata:
  name: fullsend-hosted
  annotations:
    team: core
spec:
  owners: [maint-1]
`,
	}
}

// The render finds the file of each object, from the root kustomization and
// from nested local bases, and an annotation that a manifest declares does not
// replace the one kustomize sets.
// Verifies: PLAT-DATA-11.09, CTRL-CORE-06.37
func TestRenderImportables_SourcePaths(t *testing.T) {
	cases := []struct {
		name string
		root string
		want map[string]string
	}{
		{name: "verified commit", root: ".hypershell", want: map[string]string{
			"Gateway/gw-a":                           ".hypershell/gateway.yaml",
			"CITrust/ci-main":                        ".hypershell/base/platform/ci-trust.yaml",
			"PlatformServiceAccount/fullsend-hosted": ".hypershell/base/shared/psa.yaml",
		}},
		{name: "legacy import_path", root: "deploy/hs", want: map[string]string{
			"Gateway/gw-a":                           "deploy/hs/gateway.yaml",
			"CITrust/ci-main":                        "deploy/hs/base/platform/ci-trust.yaml",
			"PlatformServiceAccount/fullsend-hosted": "deploy/hs/base/shared/psa.yaml",
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := renderImportables(inMemFS(t, sourceTreeFiles()), "/", tc.root)
			if err != nil {
				t.Fatalf("renderImportables() error = %v", err)
			}
			paths := map[string]string{}
			for _, r := range got {
				paths[r.Kind+"/"+r.Name] = r.SourcePath
			}
			if !reflect.DeepEqual(paths, tc.want) {
				t.Errorf("source paths = %v, want %v", paths, tc.want)
			}
		})
	}
}

// An object that kustomize loads from a plain remote file URL has an origin
// `path` (the URL with `//` collapsed) and no `repo`. It names no file of the
// fetched subtree, so its source path is empty and the UI uses the import root.
// Verifies: PLAT-DATA-11.09, CTRL-CORE-06.37
func TestRenderImportables_RemoteFileURLHasNoSourcePath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`apiVersion: hypershell.redhat.io/v1
kind: SandboxTemplate
metadata:
  name: st-remote
spec:
  image: quay.io/example/sandbox:1
`))
	}))
	defer srv.Close()

	files := sourceTreeFiles()
	files["/kustomization.yaml"] = `apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - gateway.yaml
  - ` + srv.URL + `/st.yaml
`
	got, err := renderImportables(inMemFS(t, files), "/", defaultImportPath)
	if err != nil {
		t.Fatalf("renderImportables() error = %v", err)
	}
	paths := map[string]string{}
	for _, r := range got {
		paths[r.Kind+"/"+r.Name] = r.SourcePath
	}
	want := map[string]string{
		"Gateway/gw-a":              ".hypershell/gateway.yaml",
		"SandboxTemplate/st-remote": "",
	}
	if !reflect.DeepEqual(paths, want) {
		t.Errorf("source paths = %v, want %v", paths, want)
	}
}

// The render removes the origin annotation from every object, also from one
// whose manifest declares it, and the remaining content is the content of a
// render without the option. The option changes no file of the fetched subtree.
// Verifies: PLAT-DATA-11.09, CTRL-CORE-06.37
func TestRenderImportables_RemovesOriginAnnotation(t *testing.T) {
	files := sourceTreeFiles()
	fSys := inMemFS(t, files)
	got, err := renderImportables(fSys, "/", defaultImportPath)
	if err != nil {
		t.Fatalf("renderImportables() error = %v", err)
	}

	plain, err := kustomize.Build(inMemFS(t, files), "/")
	if err != nil {
		t.Fatalf("kustomize.Build() error = %v", err)
	}
	want := map[string]map[string]interface{}{}
	for _, res := range plain.Resources() {
		doc, err := res.Map()
		if err != nil {
			t.Fatal(err)
		}
		want[res.GetKind()+"/"+res.GetName()] = doc
	}

	for _, r := range got {
		key := r.Kind + "/" + r.Name
		doc := r.Doc
		if doc == nil {
			// The ext Kinds keep only the spec; compare it with the spec of the
			// default render.
			if !reflect.DeepEqual(r.Spec, want[key]["spec"]) {
				t.Errorf("%s spec = %v, want %v", key, r.Spec, want[key]["spec"])
			}
			continue
		}
		if strings.Contains(fmt.Sprint(doc), kustomize.OriginAnnotationKey) {
			t.Errorf("%s still carries %s: %v", key, kustomize.OriginAnnotationKey, doc)
		}
		if !reflect.DeepEqual(doc, want[key]) {
			t.Errorf("%s document = %v, want the default render %v", key, doc, want[key])
		}
	}

	for path, contents := range files {
		data, err := fSys.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != contents {
			t.Errorf("the render changed %s:\n%s", path, data)
		}
	}
}

// ---- writer: every ext Kind ----

type spSandboxTemplates struct {
	pb.SandboxTemplateServiceClient
	owned   []*pb.SandboxTemplate
	created []*pb.CreateSandboxTemplateRequest
	updated []*pb.UpdateSandboxTemplateRequest
}

func (f *spSandboxTemplates) ListSandboxTemplates(context.Context, *pb.ListSandboxTemplatesRequest, ...grpc.CallOption) (*pb.ListSandboxTemplatesResponse, error) {
	return &pb.ListSandboxTemplatesResponse{Items: f.owned}, nil
}

func (f *spSandboxTemplates) CreateSandboxTemplate(_ context.Context, in *pb.CreateSandboxTemplateRequest, _ ...grpc.CallOption) (*pb.CreateSandboxTemplateResponse, error) {
	f.created = append(f.created, in)
	return &pb.CreateSandboxTemplateResponse{}, nil
}

func (f *spSandboxTemplates) UpdateSandboxTemplate(_ context.Context, in *pb.UpdateSandboxTemplateRequest, _ ...grpc.CallOption) (*pb.UpdateSandboxTemplateResponse, error) {
	f.updated = append(f.updated, in)
	return &pb.UpdateSandboxTemplateResponse{}, nil
}

type spProviderSpecs struct {
	pb.ProviderSpecServiceClient
	owned   []*pb.ProviderSpec
	created []*pb.CreateProviderSpecRequest
	updated []*pb.UpdateProviderSpecRequest
}

func (f *spProviderSpecs) ListProviderSpecs(context.Context, *pb.ListProviderSpecsRequest, ...grpc.CallOption) (*pb.ListProviderSpecsResponse, error) {
	return &pb.ListProviderSpecsResponse{Items: f.owned}, nil
}

func (f *spProviderSpecs) CreateProviderSpec(_ context.Context, in *pb.CreateProviderSpecRequest, _ ...grpc.CallOption) (*pb.CreateProviderSpecResponse, error) {
	f.created = append(f.created, in)
	return &pb.CreateProviderSpecResponse{}, nil
}

func (f *spProviderSpecs) UpdateProviderSpec(_ context.Context, in *pb.UpdateProviderSpecRequest, _ ...grpc.CallOption) (*pb.UpdateProviderSpecResponse, error) {
	f.updated = append(f.updated, in)
	return &pb.UpdateProviderSpecResponse{}, nil
}

type spProviderBindings struct {
	pb.ProviderBindingServiceClient
	owned   []*pb.ProviderBinding
	created []*pb.CreateProviderBindingRequest
	updated []*pb.UpdateProviderBindingRequest
}

func (f *spProviderBindings) ListProviderBindings(context.Context, *pb.ListProviderBindingsRequest, ...grpc.CallOption) (*pb.ListProviderBindingsResponse, error) {
	return &pb.ListProviderBindingsResponse{Items: f.owned}, nil
}

func (f *spProviderBindings) CreateProviderBinding(_ context.Context, in *pb.CreateProviderBindingRequest, _ ...grpc.CallOption) (*pb.CreateProviderBindingResponse, error) {
	f.created = append(f.created, in)
	return &pb.CreateProviderBindingResponse{}, nil
}

func (f *spProviderBindings) UpdateProviderBinding(_ context.Context, in *pb.UpdateProviderBindingRequest, _ ...grpc.CallOption) (*pb.UpdateProviderBindingResponse, error) {
	f.updated = append(f.updated, in)
	return &pb.UpdateProviderBindingResponse{}, nil
}

type spSecretSources struct {
	pb.SecretSourceServiceClient
	owned   []*pb.SecretSource
	created []*pb.CreateSecretSourceRequest
	updated []*pb.UpdateSecretSourceRequest
}

func (f *spSecretSources) ListSecretSources(context.Context, *pb.ListSecretSourcesRequest, ...grpc.CallOption) (*pb.ListSecretSourcesResponse, error) {
	return &pb.ListSecretSourcesResponse{Items: f.owned}, nil
}

func (f *spSecretSources) CreateSecretSource(_ context.Context, in *pb.CreateSecretSourceRequest, _ ...grpc.CallOption) (*pb.CreateSecretSourceResponse, error) {
	f.created = append(f.created, in)
	return &pb.CreateSecretSourceResponse{}, nil
}

func (f *spSecretSources) UpdateSecretSource(_ context.Context, in *pb.UpdateSecretSourceRequest, _ ...grpc.CallOption) (*pb.UpdateSecretSourceResponse, error) {
	f.updated = append(f.updated, in)
	return &pb.UpdateSecretSourceResponse{}, nil
}

type spInferenceRoutes struct {
	pb.InferenceRouteServiceClient
	owned   []*pb.InferenceRoute
	created []*pb.CreateInferenceRouteRequest
	deleted []string
}

func (f *spInferenceRoutes) ListInferenceRoutes(context.Context, *pb.ListInferenceRoutesRequest, ...grpc.CallOption) (*pb.ListInferenceRoutesResponse, error) {
	return &pb.ListInferenceRoutesResponse{Items: f.owned}, nil
}

func (f *spInferenceRoutes) CreateInferenceRoute(_ context.Context, in *pb.CreateInferenceRouteRequest, _ ...grpc.CallOption) (*pb.CreateInferenceRouteResponse, error) {
	f.created = append(f.created, in)
	return &pb.CreateInferenceRouteResponse{}, nil
}

func (f *spInferenceRoutes) DeleteInferenceRoute(_ context.Context, in *pb.DeleteInferenceRouteRequest, _ ...grpc.CallOption) (*pb.DeleteInferenceRouteResponse, error) {
	f.deleted = append(f.deleted, in.GetId())
	return &pb.DeleteInferenceRouteResponse{}, nil
}

// sourceWrites is what one upsert sent: the source_path of each create and
// update (with the sentinel "<unset>" for an absent field), and the ids that it
// deleted.
type sourceWrites struct {
	creates []string
	updates []string
	deletes []string
}

func sentPath(p *string) string {
	if p == nil {
		return "<unset>"
	}
	return *p
}

// sourcePathKindCase builds a writer whose store holds one resource of the
// Kind with the declared content and the stored source path (none when
// existing is false), and reads back what the upsert sent.
type sourcePathKindCase struct {
	kind  string
	res   RenderedResource
	setup func(existing bool, stored *string) (*grpcImportWriter, func() sourceWrites)
}

func sourcePathKindCases() []sourcePathKindCase {
	const repoID = "repo-1"
	rid := repoID
	meta := func(id string) *pb.ObjectReference { return &pb.ObjectReference{Id: id} }
	return []sourcePathKindCase{
		{
			kind: "SandboxTemplate",
			res:  RenderedResource{Kind: "SandboxTemplate", Name: "st-a", Spec: map[string]interface{}{"image": "img:v1"}},
			setup: func(existing bool, stored *string) (*grpcImportWriter, func() sourceWrites) {
				f := &spSandboxTemplates{}
				if existing {
					f.owned = []*pb.SandboxTemplate{{Metadata: meta("st-1"), Name: "st-a", Image: "img:v1", RepositoryId: &rid, SourcePath: stored}}
				}
				return &grpcImportWriter{sandboxTemplates: f, pageSize: 100}, func() (w sourceWrites) {
					for _, c := range f.created {
						w.creates = append(w.creates, sentPath(c.SourcePath))
					}
					for _, u := range f.updated {
						w.updates = append(w.updates, sentPath(u.SourcePath))
					}
					return w
				}
			},
		},
		{
			kind: "ProviderSpec",
			res:  RenderedResource{Kind: "ProviderSpec", Name: "ps-a", Spec: map[string]interface{}{"category": "llm", "capability": "chat"}},
			setup: func(existing bool, stored *string) (*grpcImportWriter, func() sourceWrites) {
				f := &spProviderSpecs{}
				if existing {
					f.owned = []*pb.ProviderSpec{{Metadata: meta("ps-1"), Name: "ps-a", Category: "llm", Capability: proto.String("chat"), RepositoryId: &rid, SourcePath: stored}}
				}
				return &grpcImportWriter{providerSpecs: f, pageSize: 100}, func() (w sourceWrites) {
					for _, c := range f.created {
						w.creates = append(w.creates, sentPath(c.SourcePath))
					}
					for _, u := range f.updated {
						w.updates = append(w.updates, sentPath(u.SourcePath))
					}
					return w
				}
			},
		},
		{
			kind: "ProviderBinding",
			res:  RenderedResource{Kind: "ProviderBinding", Name: "pb-a", Spec: map[string]interface{}{"workspace_id": "ws-1", "provider_spec_id": "ps-1", "refresh_strategy": "manual"}},
			setup: func(existing bool, stored *string) (*grpcImportWriter, func() sourceWrites) {
				f := &spProviderBindings{}
				if existing {
					f.owned = []*pb.ProviderBinding{{Metadata: meta("pb-1"), Name: "pb-a", WorkspaceId: "ws-1", ProviderSpecId: "ps-1", RefreshStrategy: proto.String("manual"), RepositoryId: &rid, SourcePath: stored}}
				}
				return &grpcImportWriter{providerBindings: f, pageSize: 100}, func() (w sourceWrites) {
					for _, c := range f.created {
						w.creates = append(w.creates, sentPath(c.SourcePath))
					}
					for _, u := range f.updated {
						w.updates = append(w.updates, sentPath(u.SourcePath))
					}
					return w
				}
			},
		},
		{
			kind: "SecretSource",
			res:  RenderedResource{Kind: "SecretSource", Name: "ss-a", Spec: map[string]interface{}{"purpose": "llm", "backend": "vault", "path": "kv/a"}},
			setup: func(existing bool, stored *string) (*grpcImportWriter, func() sourceWrites) {
				f := &spSecretSources{}
				if existing {
					f.owned = []*pb.SecretSource{{Metadata: meta("ss-1"), Name: "ss-a", Purpose: "llm", Backend: "vault", Path: "kv/a", RepositoryId: &rid, SourcePath: stored}}
				}
				return &grpcImportWriter{secretSources: f, pageSize: 100}, func() (w sourceWrites) {
					for _, c := range f.created {
						w.creates = append(w.creates, sentPath(c.SourcePath))
					}
					for _, u := range f.updated {
						w.updates = append(w.updates, sentPath(u.SourcePath))
					}
					return w
				}
			},
		},
		{
			kind: "InferenceRoute",
			res:  RenderedResource{Kind: "InferenceRoute", Name: "ws-1|pb-1|gpt", Spec: map[string]interface{}{"workspace_id": "ws-1", "provider_binding_id": "pb-1", "model": "gpt"}},
			setup: func(existing bool, stored *string) (*grpcImportWriter, func() sourceWrites) {
				f := &spInferenceRoutes{}
				if existing {
					f.owned = []*pb.InferenceRoute{{Metadata: meta("ir-1"), WorkspaceId: "ws-1", ProviderBindingId: "pb-1", Model: "gpt", RepositoryId: &rid, SourcePath: stored}}
				}
				return &grpcImportWriter{inferenceRoutes: f, pageSize: 100}, func() (w sourceWrites) {
					for _, c := range f.created {
						w.creates = append(w.creates, sentPath(c.SourcePath))
					}
					w.deletes = f.deleted
					return w
				}
			},
		},
		{
			kind: "Gateway",
			res:  RenderedResource{Kind: "Gateway", Name: "gw-a", Spec: map[string]interface{}{"cluster_id": "c1"}},
			setup: func(existing bool, stored *string) (*grpcImportWriter, func() sourceWrites) {
				f := &importFakeGatewayClient{}
				if existing {
					gw := importGw("gw-1", "gw-a", repoID, "c1")
					gw.SourcePath = stored
					f.owned = []*pb.Gateway{gw}
				}
				return &grpcImportWriter{gateways: f, pageSize: 100}, func() (w sourceWrites) {
					for _, c := range f.created {
						w.creates = append(w.creates, sentPath(c.SourcePath))
					}
					for _, u := range f.updated {
						// A Gateway update of the import carries the source path and
						// no other field.
						if !proto.Equal(u, &pb.UpdateGatewayRequest{Id: "gw-1", SourcePath: u.SourcePath}) {
							w.updates = append(w.updates, "<other fields>")
							continue
						}
						w.updates = append(w.updates, sentPath(u.SourcePath))
					}
					return w
				}
			},
		},
		{
			kind: "AgentRuntime",
			res:  RenderedResource{Kind: "AgentRuntime", Name: "ar-a", Spec: map[string]interface{}{"gateway_id": "gw-1", "sandbox_template_id": "st-1"}},
			setup: func(existing bool, stored *string) (*grpcImportWriter, func() sourceWrites) {
				f := &fakeAgentRuntimeClient{}
				if existing {
					f.owned = []*pb.AgentRuntime{{Metadata: meta("ar-1"), Name: "ar-a", GatewayId: "gw-1", SandboxTemplateId: "st-1", RepositoryId: &rid, SourcePath: stored}}
				}
				return &grpcImportWriter{agentRuntimes: f, pageSize: 100}, func() (w sourceWrites) {
					for _, c := range f.created {
						w.creates = append(w.creates, sentPath(c.SourcePath))
					}
					for _, u := range f.updated {
						w.updates = append(w.updates, sentPath(u.SourcePath))
					}
					return w
				}
			},
		},
		{
			kind: "CITrust",
			res:  RenderedResource{Kind: "CITrust", Name: "ci-main", Spec: citrustSpec()},
			setup: func(existing bool, stored *string) (*grpcImportWriter, func() sourceWrites) {
				gwc := &importFakeGatewayClient{owned: []*pb.Gateway{importGw("gw-id", "agents-gateway", repoID, "c1")}}
				cpc := &fakeCIProviderClient{items: []*pb.CIProvider{ciProvider("cip-1", "github-actions")}}
				ctc := &fakeCITrustClient{}
				if existing {
					ct := importCITrust("ct-1", "ci-main", repoID)
					ct.CiProviderId, ct.GatewayId, ct.Role = "cip-1", "gw-id", "openshell-user"
					ct.SubjectRepository, ct.SubjectRefProtected = proto.String("acme/repo"), proto.Bool(true)
					ct.SourcePath = stored
					ctc.owned = []*pb.CITrust{ct}
				}
				return &grpcImportWriter{gateways: gwc, ciProviders: cpc, ciTrusts: ctc, pageSize: 100}, func() (w sourceWrites) {
					for _, c := range ctc.created {
						w.creates = append(w.creates, sentPath(c.SourcePath))
					}
					for _, u := range ctc.updated {
						w.updates = append(w.updates, sentPath(u.SourcePath))
					}
					return w
				}
			},
		},
	}
}

// Every import create and update of each ext Kind carries the source path; a
// resource whose content and source path did not change gets no write; a
// resource whose declaring file moved is updated also when its content did not
// change (an InferenceRoute, which has no update, keeps the path of its
// create and gets no write); and an empty
// source path equals an unset stored one.
// Verifies: PLAT-DATA-11.09, CTRL-CORE-06.37
func TestImportWriter_SourcePathEveryKind(t *testing.T) {
	const newPath = ".hypershell/platform/main.yaml"
	scenarios := []struct {
		name     string
		existing bool
		stored   *string
		computed string
		want     sourceWrites
		// wantImmutable is the result for an InferenceRoute, which has no
		// update: only a create carries the path.
		wantImmutable sourceWrites
	}{
		{name: "create carries the path", computed: newPath,
			want: sourceWrites{creates: []string{newPath}}, wantImmutable: sourceWrites{creates: []string{newPath}}},
		{name: "create without a file carries an empty path", computed: "",
			want: sourceWrites{creates: []string{""}}, wantImmutable: sourceWrites{creates: []string{""}}},
		{name: "same content and path makes no write", existing: true, stored: proto.String(newPath), computed: newPath},
		{name: "unset stored path equals an empty one", existing: true, computed: ""},
		{name: "moved file updates", existing: true, stored: proto.String(".hypershell/base/main.yaml"), computed: newPath,
			want: sourceWrites{updates: []string{newPath}}},
		{name: "first import write since the field was added", existing: true, computed: newPath,
			want: sourceWrites{updates: []string{newPath}}},
		{name: "path removed clears it", existing: true, stored: proto.String(newPath), computed: "",
			want: sourceWrites{updates: []string{""}}},
	}
	for _, kc := range sourcePathKindCases() {
		for _, sc := range scenarios {
			t.Run(kc.kind+"/"+sc.name, func(t *testing.T) {
				w, writes := kc.setup(sc.existing, sc.stored)
				res := kc.res
				res.SourcePath = sc.computed
				if err := w.Upsert(context.Background(), "repo-1", res); err != nil {
					t.Fatalf("Upsert() error = %v", err)
				}
				want := sc.want
				if kc.kind == "InferenceRoute" {
					want = sc.wantImmutable
				}
				if got := writes(); !reflect.DeepEqual(got, want) {
					t.Errorf("writes = %+v, want %+v", got, want)
				}
			})
		}
	}
}

// ---- PlatformServiceAccount ----

// A PlatformServiceAccount create carries its source path, a pass over the same
// content makes no write, and a pass after the file moved updates only its
// source path (PLAT-DATA-11.09).
// Verifies: PLAT-DATA-11.09
func TestPSAImport_SourcePath(t *testing.T) {
	h := newPSAHarness(t, psaManifest("fullsend-hosted", "maint-1"))
	h.fetcher.fsys = inMemFS(t, map[string]string{
		"/kustomization.yaml":                         "resources:\n  - base/platform\n",
		"/base/platform/kustomization.yaml":           "resources:\n  - fullsend-hosted-psa.yaml\n",
		"/base/platform/fullsend-hosted-psa.yaml":     psaManifest("fullsend-hosted", "maint-1"),
		"/base/platform/unrelated/kustomization.yaml": "resources: []\n",
	})
	h.pass()
	if want := []string{"fullsend-hosted=.hypershell/base/platform/fullsend-hosted-psa.yaml"}; !slices.Equal(h.writer.sourcePaths, want) {
		t.Fatalf("writes = %v, want %v", h.writer.sourcePaths, want)
	}

	h.fetcher.revision = "sha-2"
	h.pass()
	if len(h.writer.sourcePaths) != 1 || len(h.writer.updates) != 0 {
		t.Fatalf("a pass over the same content wrote: %v", h.writer.sourcePaths)
	}

	h.fetcher.fsys = inMemFS(t, map[string]string{
		"/kustomization.yaml":            "resources:\n  - platform/fullsend-hosted.yaml\n",
		"/platform/fullsend-hosted.yaml": psaManifest("fullsend-hosted", "maint-1"),
	})
	h.fetcher.revision = "sha-3"
	h.pass()
	if want := []string{"fullsend-hosted"}; !slices.Equal(h.writer.updates, want) {
		t.Fatalf("updates = %v, want %v", h.writer.updates, want)
	}
	if got := h.writer.sourcePaths[len(h.writer.sourcePaths)-1]; got != "fullsend-hosted=.hypershell/platform/fullsend-hosted.yaml" {
		t.Errorf("update = %q, want the new source path", got)
	}
}

// ---- CTRL-CORE-06.37 ----

// reflectingCITrustClient stores each CITrust create and update the way the
// API server does, and records the source path and the import commit of each
// write.
type reflectingCITrustClient struct {
	*fakeCITrustClient
	repoID string
	writes []string
}

func importCommitOf(ctx context.Context) string {
	md, _ := metadata.FromOutgoingContext(ctx)
	if v := md.Get(importCommitMetadataKey); len(v) > 0 {
		return v[0]
	}
	return ""
}

func (f *reflectingCITrustClient) CreateCITrust(ctx context.Context, in *pb.CreateCITrustRequest, opts ...grpc.CallOption) (*pb.CreateCITrustResponse, error) {
	f.writes = append(f.writes, fmt.Sprintf("create %s %s @%s", in.GetName(), in.GetSourcePath(), importCommitOf(ctx)))
	rid := f.repoID
	f.owned = append(f.owned, &pb.CITrust{
		Metadata: &pb.ObjectReference{Id: "ct-" + in.GetName()}, Name: in.GetName(), RepositoryId: &rid,
		CiProviderId: in.GetCiProviderId(), GatewayId: in.GetGatewayId(), Role: in.GetRole(),
		SubjectRepository: in.SubjectRepository, SubjectProjectPath: in.SubjectProjectPath, SubjectRef: in.SubjectRef,
		SubjectEnvironment: in.SubjectEnvironment, SubjectRefProtected: in.SubjectRefProtected,
		SubjectWorkflowRef: in.SubjectWorkflowRef, SubjectEvents: in.SubjectEvents, SourcePath: in.SourcePath,
	})
	return f.fakeCITrustClient.CreateCITrust(ctx, in, opts...)
}

func (f *reflectingCITrustClient) UpdateCITrust(ctx context.Context, in *pb.UpdateCITrustRequest, opts ...grpc.CallOption) (*pb.UpdateCITrustResponse, error) {
	for _, ct := range f.owned {
		if ct.GetMetadata().GetId() != in.GetId() {
			continue
		}
		f.writes = append(f.writes, fmt.Sprintf("update %s %s @%s", ct.GetName(), in.GetSourcePath(), importCommitOf(ctx)))
		ct.Role = in.GetRole()
		ct.SubjectRepository, ct.SubjectProjectPath, ct.SubjectRef = in.SubjectRepository, in.SubjectProjectPath, in.SubjectRef
		ct.SubjectEnvironment, ct.SubjectRefProtected, ct.SubjectWorkflowRef = in.SubjectEnvironment, in.SubjectRefProtected, in.SubjectWorkflowRef
		ct.SubjectEvents, ct.SourcePath = in.SubjectEvents, in.SourcePath
	}
	return f.fakeCITrustClient.UpdateCITrust(ctx, in, opts...)
}

// emptyPSAClient serves an empty PlatformServiceAccount list.
type emptyPSAClient struct {
	pb.PlatformServiceAccountServiceClient
}

func (emptyPSAClient) ListPlatformServiceAccounts(context.Context, *pb.ListPlatformServiceAccountsRequest, ...grpc.CallOption) (*pb.ListPlatformServiceAccountsResponse, error) {
	return &pb.ListPlatformServiceAccountsResponse{}, nil
}

const (
	scenarioGateway = `apiVersion: hypershell.redhat.io/v1
kind: Gateway
metadata:
  name: gw-a
spec:
  cluster_id: c1
`
	scenarioCITrust = `apiVersion: hypershell.redhat.io/v1
kind: CITrust
metadata:
  name: ci-main
spec:
  ci_provider_id: github-actions
  gateway_id: gw-a
  role: openshell-user
  subject:
    repository: acme/app
`
)

// The import records the file of each resource, makes no write on a second
// pass over the same commit, and after a commit that only moves one file it
// updates only that resource, with its new path and the new commit.
// Verifies: CTRL-CORE-06.37
func TestImport_RecordsTheFileOfEachResource(t *testing.T) {
	h := newVerifyHarness(t)
	h.publicRepo(commitC1)
	h.forge.trees[forgeID123+"@"+commitC1] = inMemFS(t, map[string]string{
		"/kustomization.yaml":               "resources:\n  - gateway.yaml\n  - base/platform\n",
		"/gateway.yaml":                     scenarioGateway,
		"/base/platform/kustomization.yaml": "resources:\n  - ci-trust.yaml\n",
		"/base/platform/ci-trust.yaml":      scenarioCITrust,
	})

	gwc := &importFakeGatewayClient{createRepoID: "r1"}
	ctc := &reflectingCITrustClient{fakeCITrustClient: &fakeCITrustClient{}, repoID: "r1"}
	w := fullOwnedWriter(gwc, &fakeCIProviderClient{items: []*pb.CIProvider{ciProvider("cip-1", "github-actions")}}, nil)
	w.ciTrusts = ctc
	w.psas = emptyPSAClient{}
	clock := func() time.Time { return h.now }
	h.r = NewRepositoryReconciler(h.api, &fakeResolver{}, h.fetcher, w, 0).WithVerification(h.forge, h.limits).withClock(clock)

	rp := h.registration("r1", verificationStateVerified, importSourceVerifiedCommit, true)
	h.pass(rp, passOptions{force: true, verify: true})

	if len(gwc.created) != 1 || gwc.created[0].GetSourcePath() != ".hypershell/gateway.yaml" {
		t.Fatalf("gateway creates = %+v, want one with source_path .hypershell/gateway.yaml", gwc.created)
	}
	if want := []string{"create ci-main .hypershell/base/platform/ci-trust.yaml @" + commitC1}; !slices.Equal(ctc.writes, want) {
		t.Fatalf("CITrust writes = %v, want %v", ctc.writes, want)
	}
	for _, req := range []proto.Message{gwc.created[0], ctc.created[0]} {
		if strings.Contains(fmt.Sprint(req), kustomize.OriginAnnotationKey) {
			t.Errorf("request carries %s: %v", kustomize.OriginAnnotationKey, req)
		}
	}

	// A second pass over C1, which reads and renders again, makes no write.
	h.pass(rp, passOptions{force: true, verify: true})
	if len(gwc.created) != 1 || len(gwc.updated) != 0 || len(ctc.writes) != 1 {
		t.Fatalf("second pass over C1 wrote: gateway creates %d updates %d, CITrust writes %v", len(gwc.created), len(gwc.updated), ctc.writes)
	}

	// C2 only moves base/platform/ci-trust.yaml to ci-trusts/main.yaml.
	h.moveBranch(commitC2, "unused")
	h.forge.trees[forgeID123+"@"+commitC2] = inMemFS(t, map[string]string{
		"/kustomization.yaml":           "resources:\n  - gateway.yaml\n  - ci-trusts\n",
		"/gateway.yaml":                 scenarioGateway,
		"/ci-trusts/kustomization.yaml": "resources:\n  - main.yaml\n",
		"/ci-trusts/main.yaml":          scenarioCITrust,
	})
	h.pass(rp, passOptions{force: true, verify: true})
	want := []string{
		"create ci-main .hypershell/base/platform/ci-trust.yaml @" + commitC1,
		"update ci-main .hypershell/ci-trusts/main.yaml @" + commitC2,
	}
	if !slices.Equal(ctc.writes, want) {
		t.Fatalf("CITrust writes = %v, want %v", ctc.writes, want)
	}
	if len(gwc.created) != 1 || len(gwc.updated) != 0 {
		t.Errorf("C2 wrote the Gateway: creates %d updates %+v", len(gwc.created), gwc.updated)
	}
}
