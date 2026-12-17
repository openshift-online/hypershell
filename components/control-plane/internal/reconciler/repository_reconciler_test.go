package reconciler

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"sigs.k8s.io/kustomize/kyaml/filesys"
)

// ---- fakes ----

type fakeRepoClient struct {
	pb.RepositoryServiceClient
	repos []*pb.Repository
	// statusWrites records every UpdateRepository request, and statusOwners the
	// import ownership metadata each one carried.
	statusWrites []*pb.UpdateRepositoryRequest
	statusOwners []string
	updateErr    error
	// getErr is the error of GetRepository; gets counts its calls.
	getErr error
	gets   int
}

func (f *fakeRepoClient) GetRepository(ctx context.Context, in *pb.GetRepositoryRequest, opts ...grpc.CallOption) (*pb.GetRepositoryResponse, error) {
	f.gets++
	if f.getErr != nil {
		return nil, f.getErr
	}
	// A fake with a set list serves only the Repositories in it; a fake with
	// no list (nil) finds every Repository.
	if f.repos != nil {
		for _, rp := range f.repos {
			if rp.GetMetadata().GetId() == in.GetId() {
				return &pb.GetRepositoryResponse{}, nil
			}
		}
		return nil, status.Error(codes.NotFound, "not found")
	}
	return &pb.GetRepositoryResponse{}, nil
}

func (f *fakeRepoClient) UpdateRepository(ctx context.Context, in *pb.UpdateRepositoryRequest, opts ...grpc.CallOption) (*pb.UpdateRepositoryResponse, error) {
	f.statusWrites = append(f.statusWrites, in)
	md, _ := metadata.FromOutgoingContext(ctx)
	f.statusOwners = append(f.statusOwners, md.Get(importRepositoryMetadataKey)...)
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	return &pb.UpdateRepositoryResponse{}, nil
}

func (f *fakeRepoClient) ListRepositories(ctx context.Context, in *pb.ListRepositoriesRequest, opts ...grpc.CallOption) (*pb.ListRepositoriesResponse, error) {
	if in.GetPage() > 1 {
		return &pb.ListRepositoriesResponse{}, nil
	}
	return &pb.ListRepositoriesResponse{Items: f.repos}, nil
}

type fakeFetcher struct {
	fsys  filesys.FileSystem
	root  string
	err   error
	calls []string // tokens seen
}

func (f *fakeFetcher) Fetch(ctx context.Context, repo *pb.Repository, token string) (filesys.FileSystem, string, error) {
	f.calls = append(f.calls, token)
	if f.err != nil {
		return nil, "", f.err
	}
	return f.fsys, f.root, nil
}

type fakeResolver struct {
	token string
	err   error
}

func (f *fakeResolver) Resolve(ctx context.Context, repo *pb.Repository) (string, error) {
	return f.token, f.err
}

// fakeImportWriter records writes and keeps a per-repository owned store so prune
// behaviour is observable across reconcile passes.
type fakeImportWriter struct {
	owned     map[string]map[ResourceRef]RenderedResource
	upserts   []RenderedResource
	deletes   []ResourceRef
	failKinds map[string]error
}

func newFakeImportWriter() *fakeImportWriter {
	return &fakeImportWriter{owned: map[string]map[ResourceRef]RenderedResource{}}
}

func (w *fakeImportWriter) UpsertAll(ctx context.Context, repoID string, desired []RenderedResource, _ *citrustPassCache) []error {
	var errs []error
	for _, res := range desired {
		if err := w.failKinds[res.Kind]; err != nil {
			errs = append(errs, fmt.Errorf("upsert %s/%s: %w", res.Kind, res.Name, err))
			continue
		}
		w.upserts = append(w.upserts, res)
		if w.owned[repoID] == nil {
			w.owned[repoID] = map[ResourceRef]RenderedResource{}
		}
		w.owned[repoID][ResourceRef{Kind: res.Kind, Name: res.Name}] = res
	}
	return errs
}

func (w *fakeImportWriter) ListOwned(ctx context.Context, repoID string, _ *citrustPassCache) ([]ResourceRef, error) {
	var refs []ResourceRef
	for ref := range w.owned[repoID] {
		refs = append(refs, ref)
	}
	// Return refs in dependency-ASCENDING (create/list) order, mirroring the production
	// grpcImportWriter.ListOwned (which appends Gateway before CITrust). This is the
	// adversarial order for prune: the reconciler MUST re-sort to reverse so a dependent
	// kind is deleted before the kind it references (FINDING 3).
	sort.Slice(refs, func(i, j int) bool {
		pi, pj := importKindPrecedence(refs[i].Kind), importKindPrecedence(refs[j].Kind)
		if pi != pj {
			return pi < pj
		}
		if refs[i].Kind != refs[j].Kind {
			return refs[i].Kind < refs[j].Kind
		}
		return refs[i].Name < refs[j].Name
	})
	return refs, nil
}

func (w *fakeImportWriter) Delete(ctx context.Context, repoID string, ref ResourceRef) error {
	w.deletes = append(w.deletes, ref)
	delete(w.owned[repoID], ResourceRef{Kind: ref.Kind, Name: ref.Name})
	return nil
}

// ---- helpers ----

func inMemFS(t *testing.T, files map[string]string) filesys.FileSystem {
	t.Helper()
	fSys := filesys.MakeFsInMemory()
	for path, contents := range files {
		if err := fSys.WriteFile(path, []byte(contents)); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	return fSys
}

func repo(id string) *pb.Repository {
	return &pb.Repository{Metadata: &pb.ObjectReference{Id: id}, Name: "repo-" + id, Url: "https://github.com/acme/" + id}
}

// ---- renderImportables: 7-kind filter, Repository/admin exclusion, identity ----

func TestRenderImportables_FilterAndIdentity(t *testing.T) {
	fSys := inMemFS(t, map[string]string{
		"/root/kustomization.yaml": `apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - resources.yaml
`,
		"/root/resources.yaml": `apiVersion: hypershell.redhat.io/v1
kind: SandboxTemplate
metadata:
  name: tmpl-1
spec:
  image: example.com/img:v1
---
apiVersion: hypershell.redhat.io/v1
kind: ProviderSpec
metadata:
  name: ps-1
spec:
  category: inference
---
apiVersion: hypershell.redhat.io/v1
kind: ProviderBinding
metadata:
  name: pb-1
spec:
  workspace_id: ws-1
  provider_spec_id: ps-1
---
apiVersion: hypershell.redhat.io/v1
kind: SecretSource
metadata:
  name: ss-1
spec:
  backend: vault
  path: secret/data/x
---
apiVersion: hypershell.redhat.io/v1
kind: InferenceRoute
metadata:
  name: ir-1
spec:
  workspace_id: ws-1
  provider_binding_id: pb-1
  model: gpt
---
apiVersion: hypershell.redhat.io/v1
kind: AgentRuntime
metadata:
  name: ar-1
spec:
  selector: []
---
apiVersion: hypershell.redhat.io/v1
kind: Gateway
metadata:
  name: gw-1
spec:
  cluster_id: c1
---
apiVersion: hypershell.redhat.io/v1
kind: CITrust
metadata:
  name: ct-1
spec:
  ci_provider_id: github-actions
  gateway_id: gw-1
  role: openshell-user
  subject:
    repository: acme/repo
    ref_protected: true
---
apiVersion: hypershell.redhat.io/v1
kind: Repository
metadata:
  name: nested-repo
spec:
  url: https://github.com/acme/nested
---
apiVersion: hypershell.redhat.io/v1
kind: ManagedCluster
metadata:
  name: mc-1
spec:
  provider: aws
---
apiVersion: hypershell.redhat.io/v1
kind: Role
metadata:
  name: role-1
---
apiVersion: hypershell.redhat.io/v1
kind: RoleBinding
metadata:
  name: rb-1
---
apiVersion: hypershell.redhat.io/v1
kind: PlatformServiceAccount
metadata:
  name: psa-1
spec:
  owners: [user-a]
`,
	})

	got, err := renderImportables(fSys, "/root", defaultImportPath)
	if err != nil {
		t.Fatalf("renderImportables() error = %v", err)
	}

	// Exactly the nine importable kinds, Repository + admin kinds excluded.
	want := map[string]string{
		"PlatformServiceAccount": "psa-1",
		"SandboxTemplate":        "tmpl-1",
		"ProviderSpec":           "ps-1",
		"ProviderBinding":        "pb-1",
		"SecretSource":           "ss-1",
		"InferenceRoute":         "ws-1|pb-1|gpt",
		"AgentRuntime":           "ar-1",
		"Gateway":                "gw-1",
		"CITrust":                "ct-1",
	}
	if len(got) != len(want) {
		t.Fatalf("renderImportables() returned %d resources, want %d: %+v", len(got), len(want), got)
	}
	for _, r := range got {
		if r.Kind == "Repository" || r.Kind == "ManagedCluster" || r.Kind == "Role" || r.Kind == "RoleBinding" {
			t.Errorf("non-importable kind %s leaked through the filter", r.Kind)
		}
		if want[r.Kind] != r.Name {
			t.Errorf("kind %s identity = %q, want %q", r.Kind, r.Name, want[r.Kind])
		}
	}
}

func TestRenderImportables_MissingName(t *testing.T) {
	fSys := inMemFS(t, map[string]string{
		"/root/kustomization.yaml": `apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - r.yaml
`,
		"/root/r.yaml": `apiVersion: hypershell.redhat.io/v1
kind: SandboxTemplate
spec:
  image: example.com/img:v1
`,
	})
	_, err := renderImportables(fSys, "/root", defaultImportPath)
	if err == nil {
		t.Fatal("renderImportables() expected error for missing metadata.name, got nil")
	}
}

// ---- reconcileRepository: upsert, prune, ownership scoping, credential ----

func newReconciler(repos *fakeRepoClient, resolver CredentialResolver, fetcher SubtreeFetcher, writer ImportWriter) *RepositoryReconciler {
	return NewRepositoryReconciler(repos, resolver, fetcher, writer, 0)
}

func twoResourceFS(t *testing.T) filesys.FileSystem {
	return inMemFS(t, map[string]string{
		"/kustomization.yaml": `apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - r.yaml
`,
		"/r.yaml": `apiVersion: hypershell.redhat.io/v1
kind: SandboxTemplate
metadata:
  name: keep
spec:
  image: img:v1
---
apiVersion: hypershell.redhat.io/v1
kind: ProviderSpec
metadata:
  name: drop-me
spec:
  category: inference
`,
	})
}

// Verifies: CTRL-CORE-06.02, CTRL-CORE-06.01
func TestReconcileRepository_UpsertThenPrune(t *testing.T) {
	writer := newFakeImportWriter()
	fetcher := &fakeFetcher{fsys: twoResourceFS(t), root: "/"}
	r := newReconciler(&fakeRepoClient{}, &fakeResolver{token: "t"}, fetcher, writer)

	rp := repo("abc")
	if err := r.reconcileRepository(context.Background(), rp, passOptions{}); err != nil {
		t.Fatalf("first reconcile error = %v", err)
	}
	if len(writer.upserts) != 2 {
		t.Fatalf("first pass upserts = %d, want 2", len(writer.upserts))
	}
	if len(writer.deletes) != 0 {
		t.Fatalf("first pass deletes = %d, want 0", len(writer.deletes))
	}

	// Second pass: repository now declares only "keep"; "drop-me" must be pruned.
	fetcher.fsys = inMemFS(t, map[string]string{
		"/kustomization.yaml": `apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - r.yaml
`,
		"/r.yaml": `apiVersion: hypershell.redhat.io/v1
kind: SandboxTemplate
metadata:
  name: keep
spec:
  image: img:v1
`,
	})
	writer.upserts = nil
	if err := r.reconcileRepository(context.Background(), rp, passOptions{}); err != nil {
		t.Fatalf("second reconcile error = %v", err)
	}
	if len(writer.deletes) != 1 || writer.deletes[0].Name != "drop-me" {
		t.Fatalf("second pass deletes = %+v, want one delete of drop-me", writer.deletes)
	}
	if _, stillOwned := writer.owned["abc"][ResourceRef{Kind: "ProviderSpec", Name: "drop-me"}]; stillOwned {
		t.Error("drop-me still owned after prune")
	}
}

// Prune runs in REVERSE dependency order: a CITrust (which references a Gateway by FK)
// is deleted BEFORE the Gateway it points at, so a pass never leaves a dangling CITrust
// against a soft-deleted Gateway (FINDING 3). Before the fix prune followed ListOwned
// order (Gateway before CITrust), deleting the Gateway first.
func TestReconcileRepository_PrunesCITrustBeforeGateway(t *testing.T) {
	writer := newFakeImportWriter()
	// The repository already owns a Gateway and a CITrust; the new manifest declares
	// neither, so both are pruned in one pass.
	writer.owned["abc"] = map[ResourceRef]RenderedResource{
		{Kind: "Gateway", Name: "gw"}: {Kind: "Gateway", Name: "gw"},
		{Kind: "CITrust", Name: "ct"}: {Kind: "CITrust", Name: "ct"},
	}
	fetcher := &fakeFetcher{fsys: inMemFS(t, map[string]string{
		"/kustomization.yaml": "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - r.yaml\n",
		"/r.yaml": `apiVersion: hypershell.redhat.io/v1
kind: SandboxTemplate
metadata:
  name: keep
spec:
  image: img:v1
`,
	}), root: "/"}
	r := newReconciler(&fakeRepoClient{}, &fakeResolver{token: "t"}, fetcher, writer)

	if err := r.reconcileRepository(context.Background(), repo("abc"), passOptions{}); err != nil {
		t.Fatalf("reconcile error = %v", err)
	}
	ctIdx, gwIdx := -1, -1
	for i, d := range writer.deletes {
		switch d.Kind {
		case "CITrust":
			ctIdx = i
		case "Gateway":
			gwIdx = i
		}
	}
	if ctIdx == -1 || gwIdx == -1 {
		t.Fatalf("deletes = %+v, want both CITrust and Gateway pruned", writer.deletes)
	}
	if ctIdx > gwIdx {
		t.Fatalf("CITrust pruned at index %d, Gateway at %d; want CITrust before Gateway (reverse dependency order)", ctIdx, gwIdx)
	}
}

func TestReconcileRepository_PruneScopedPerRepository(t *testing.T) {
	writer := newFakeImportWriter()
	// repoA owns a resource not present in repoB's import; reconciling repoB must
	// not prune repoA's resource.
	writer.owned["A"] = map[ResourceRef]RenderedResource{
		{Kind: "SandboxTemplate", Name: "a-only"}: {Kind: "SandboxTemplate", Name: "a-only"},
	}
	fetcher := &fakeFetcher{fsys: inMemFS(t, map[string]string{
		"/kustomization.yaml": "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - r.yaml\n",
		"/r.yaml": `apiVersion: hypershell.redhat.io/v1
kind: SandboxTemplate
metadata:
  name: b-only
spec:
  image: img:v1
`,
	}), root: "/"}
	r := newReconciler(&fakeRepoClient{}, &fakeResolver{token: "t"}, fetcher, writer)

	if err := r.reconcileRepository(context.Background(), repo("B"), passOptions{}); err != nil {
		t.Fatalf("reconcile error = %v", err)
	}
	if len(writer.deletes) != 0 {
		t.Fatalf("reconciling repository B pruned %+v; must not touch repository A", writer.deletes)
	}
	if _, ok := writer.owned["A"][ResourceRef{Kind: "SandboxTemplate", Name: "a-only"}]; !ok {
		t.Error("repository A resource was removed by reconciling repository B")
	}
}

func TestReconcileRepository_CredentialPassedToFetcher(t *testing.T) {
	writer := newFakeImportWriter()
	fetcher := &fakeFetcher{fsys: twoResourceFS(t), root: "/"}
	r := newReconciler(&fakeRepoClient{}, &fakeResolver{token: "secret-token"}, fetcher, writer)
	if err := r.reconcileRepository(context.Background(), repo("abc"), passOptions{}); err != nil {
		t.Fatalf("reconcile error = %v", err)
	}
	if len(fetcher.calls) != 1 || fetcher.calls[0] != "secret-token" {
		t.Fatalf("fetcher received tokens %v, want [secret-token]", fetcher.calls)
	}
}

// fakeConditionalFetcher implements ConditionalSubtreeFetcher so the conditional
// upstream fetch can be exercised. revision is the current branch head; fetchCount
// and revCount record how often each path ran so a test can assert the heavy read
// was skipped.
type fakeConditionalFetcher struct {
	fsys       filesys.FileSystem
	root       string
	revision   string
	revErr     error
	fetchErr   error
	fetchCount int
	revCount   int
}

func (f *fakeConditionalFetcher) Fetch(ctx context.Context, repo *pb.Repository, token string) (filesys.FileSystem, string, error) {
	f.fetchCount++
	if f.fetchErr != nil {
		return nil, "", f.fetchErr
	}
	return f.fsys, f.root, nil
}

func (f *fakeConditionalFetcher) HeadRevision(ctx context.Context, repo *pb.Repository, token string) (string, error) {
	f.revCount++
	return f.revision, f.revErr
}

// Verifies: CTRL-CORE-06.03, CTRL-CORE-06.10
func TestReconcileRepository_ConditionalSkipsUnchanged(t *testing.T) {
	writer := newFakeImportWriter()
	fetcher := &fakeConditionalFetcher{fsys: twoResourceFS(t), root: "/", revision: "sha-1"}
	r := newReconciler(&fakeRepoClient{}, &fakeResolver{token: "t"}, fetcher, writer)
	rp := repo("abc")

	// First periodic pass: no recorded revision yet, so it reads in full and records sha-1.
	if err := r.reconcileRepository(context.Background(), rp, passOptions{}); err != nil {
		t.Fatalf("first reconcile error = %v", err)
	}
	if fetcher.fetchCount != 1 {
		t.Fatalf("first pass fetchCount = %d, want 1", fetcher.fetchCount)
	}
	writer.upserts = nil

	// Second periodic pass at the same revision: skip the heavy read and make no write.
	if err := r.reconcileRepository(context.Background(), rp, passOptions{}); err != nil {
		t.Fatalf("second reconcile error = %v", err)
	}
	if fetcher.fetchCount != 1 {
		t.Errorf("second pass fetchCount = %d; an unchanged subtree must skip the heavy read", fetcher.fetchCount)
	}
	if len(writer.upserts) != 0 || len(writer.deletes) != 0 {
		t.Errorf("unchanged pass wrote: upserts=%+v deletes=%+v", writer.upserts, writer.deletes)
	}
}

// Verifies: CTRL-CORE-06.11
func TestReconcileRepository_ConditionalReadsOnChange(t *testing.T) {
	writer := newFakeImportWriter()
	fetcher := &fakeConditionalFetcher{fsys: twoResourceFS(t), root: "/", revision: "sha-1"}
	r := newReconciler(&fakeRepoClient{}, &fakeResolver{token: "t"}, fetcher, writer)
	rp := repo("abc")

	if err := r.reconcileRepository(context.Background(), rp, passOptions{}); err != nil {
		t.Fatalf("first reconcile error = %v", err)
	}
	// Upstream advances; the periodic drift re-check must read and reconcile again.
	fetcher.revision = "sha-2"
	if err := r.reconcileRepository(context.Background(), rp, passOptions{}); err != nil {
		t.Fatalf("second reconcile error = %v", err)
	}
	if fetcher.fetchCount != 2 {
		t.Errorf("changed-revision fetchCount = %d, want 2 (a new commit must trigger a full read)", fetcher.fetchCount)
	}
}

// Verifies: CTRL-CORE-06.09
func TestHandle_WatchEventForcesImport(t *testing.T) {
	writer := newFakeImportWriter()
	fetcher := &fakeConditionalFetcher{fsys: twoResourceFS(t), root: "/", revision: "sha-1"}
	r := newReconciler(&fakeRepoClient{}, &fakeResolver{token: "t"}, fetcher, writer)
	rp := repo("abc")

	// Seed the revision cache with a full pass.
	if err := r.reconcileRepository(context.Background(), rp, passOptions{}); err != nil {
		t.Fatalf("seed reconcile error = %v", err)
	}
	// A watch update at the SAME revision that changes the Repository's import_path
	// must still force a full re-import, because a field change can select a different
	// subtree at an unchanged branch head.
	changed := repo("abc")
	importPath := "deploy/.hypershell"
	changed.ImportPath = &importPath
	if err := r.Handle(context.Background(), watcher.Event[*pb.Repository]{Type: watcher.EventUpdated, Resource: changed}); err != nil {
		t.Fatalf("Handle error = %v", err)
	}
	if fetcher.fetchCount != 2 {
		t.Errorf("watch-event fetchCount = %d, want 2 (an event must force a full read regardless of revision)", fetcher.fetchCount)
	}
}

func TestHandle_DeleteForgetsRevision(t *testing.T) {
	writer := newFakeImportWriter()
	fetcher := &fakeConditionalFetcher{fsys: twoResourceFS(t), root: "/", revision: "sha-1"}
	r := newReconciler(&fakeRepoClient{}, &fakeResolver{token: "t"}, fetcher, writer)
	rp := repo("abc")

	if err := r.reconcileRepository(context.Background(), rp, passOptions{}); err != nil {
		t.Fatalf("seed reconcile error = %v", err)
	}
	// A delete event drops the cached revision and performs no read.
	if err := r.Handle(context.Background(), watcher.Event[*pb.Repository]{Type: watcher.EventDeleted, Resource: rp}); err != nil {
		t.Fatalf("Handle delete error = %v", err)
	}
	if r.revisionUnchanged("abc", "sha-1", contentKey(rp)) {
		t.Error("delete did not forget the cached revision")
	}
	// A later periodic pass at the same revision now reads in full again.
	if err := r.reconcileRepository(context.Background(), rp, passOptions{}); err != nil {
		t.Fatalf("post-delete reconcile error = %v", err)
	}
	if fetcher.fetchCount != 2 {
		t.Errorf("post-delete fetchCount = %d, want 2 (forgetting the revision must force a re-read)", fetcher.fetchCount)
	}
}

// errUpsertFailed is a sentinel used to confirm the reconciler collects (never
// swallows) a writer error for one resource while continuing the rest of the import.
var errUpsertFailed = errors.New("upsert failed")

func TestReconcileRepository_CollectsUpsertErrors(t *testing.T) {
	writer := newFakeImportWriter()
	// A writer error on one Kind must surface as a collected error, not abort the
	// import. All seven Kinds are writable now, so this tests generic error
	// collection rather than a not-writable classification.
	writer.failKinds = map[string]error{"Gateway": errUpsertFailed}
	fetcher := &fakeFetcher{fsys: inMemFS(t, map[string]string{
		"/kustomization.yaml": "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - r.yaml\n",
		"/r.yaml": `apiVersion: hypershell.redhat.io/v1
kind: Gateway
metadata:
  name: gw-1
spec:
  cluster_id: c1
---
apiVersion: hypershell.redhat.io/v1
kind: SandboxTemplate
metadata:
  name: tmpl-1
spec:
  image: img:v1
`,
	}), root: "/"}
	r := newReconciler(&fakeRepoClient{}, &fakeResolver{token: "t"}, fetcher, writer)
	err := r.reconcileRepository(context.Background(), repo("abc"), passOptions{})
	if err == nil {
		t.Fatal("expected a collected error for the failing upsert, got nil")
	}
	if !errors.Is(err, errUpsertFailed) {
		t.Errorf("error = %v, want it to wrap errUpsertFailed", err)
	}
	// The healthy resource was still upserted despite the failure on the other Kind.
	if _, ok := writer.owned["abc"][ResourceRef{Kind: "SandboxTemplate", Name: "tmpl-1"}]; !ok {
		t.Error("the healthy SandboxTemplate was not upserted; a single failure aborted the import")
	}
}

// TestReconcileRepository_AllExtKindsImport confirms every importable Kind other
// than PlatformServiceAccount, which has its own write path (see
// repository_psa_import_test.go), flows through the writer's upsert path (no
// not-writable branch) in a single import.
func TestReconcileRepository_AllExtKindsImport(t *testing.T) {
	writer := newFakeImportWriter()
	fetcher := &fakeFetcher{fsys: inMemFS(t, map[string]string{
		"/kustomization.yaml": "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - r.yaml\n",
		"/r.yaml": `apiVersion: hypershell.redhat.io/v1
kind: SandboxTemplate
metadata:
  name: tmpl-1
spec:
  image: img:v1
---
apiVersion: hypershell.redhat.io/v1
kind: ProviderSpec
metadata:
  name: ps-1
spec:
  category: inference
---
apiVersion: hypershell.redhat.io/v1
kind: ProviderBinding
metadata:
  name: pb-1
spec:
  workspace_id: ws-1
  provider_spec_id: ps-1
---
apiVersion: hypershell.redhat.io/v1
kind: SecretSource
metadata:
  name: ss-1
spec:
  backend: vault
  path: secret/data/x
---
apiVersion: hypershell.redhat.io/v1
kind: InferenceRoute
metadata:
  name: ir-1
spec:
  workspace_id: ws-1
  provider_binding_id: pb-1
  model: gpt
---
apiVersion: hypershell.redhat.io/v1
kind: AgentRuntime
metadata:
  name: ar-1
spec:
  gateway_id: gw-1
---
apiVersion: hypershell.redhat.io/v1
kind: Gateway
metadata:
  name: gw-1
spec:
  cluster_id: c1
---
apiVersion: hypershell.redhat.io/v1
kind: CITrust
metadata:
  name: ct-1
spec:
  ci_provider_id: github-actions
  gateway_id: gw-1
  role: openshell-user
  subject:
    repository: acme/repo
    ref_protected: true
`,
	}), root: "/"}
	r := newReconciler(&fakeRepoClient{}, &fakeResolver{token: "t"}, fetcher, writer)
	if err := r.reconcileRepository(context.Background(), repo("abc"), passOptions{}); err != nil {
		t.Fatalf("reconcile error = %v", err)
	}
	if len(writer.upserts) != 8 {
		t.Fatalf("upserts = %d, want 8 (all importable ext kinds)", len(writer.upserts))
	}
	for _, kind := range []string{"SandboxTemplate", "ProviderSpec", "ProviderBinding", "SecretSource", "InferenceRoute", "AgentRuntime", "Gateway", "CITrust"} {
		found := false
		for _, u := range writer.upserts {
			if u.Kind == kind {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("kind %s was not upserted; it hit a not-writable branch", kind)
		}
	}
}

func TestReconcileOnce_EnumeratesRepositories(t *testing.T) {
	writer := newFakeImportWriter()
	fetcher := &fakeFetcher{fsys: twoResourceFS(t), root: "/"}
	repos := &fakeRepoClient{repos: []*pb.Repository{repo("one"), repo("two")}}
	r := newReconciler(repos, &fakeResolver{token: "t"}, fetcher, writer)
	r.reconcileOnce(context.Background())
	if len(fetcher.calls) != 2 {
		t.Fatalf("fetched %d repositories, want 2", len(fetcher.calls))
	}
}

// ---- ownership metadata ----

func TestWithOwnership_AppendsImportBinding(t *testing.T) {
	ctx := withOwnership(context.Background(), "repo-123")
	md, ok := metadata.FromOutgoingContext(ctx)
	if !ok {
		t.Fatal("no outgoing metadata set")
	}
	got := md.Get(importRepositoryMetadataKey)
	if len(got) != 1 || got[0] != "repo-123" {
		t.Fatalf("metadata %q = %v, want [repo-123]", importRepositoryMetadataKey, got)
	}
	if importRepositoryMetadataKey != "x-hypershell-import-repository-id" {
		t.Fatalf("import metadata key drifted from the #585 wire contract: %q", importRepositoryMetadataKey)
	}
}

// ---- PLAT-PSA-27, "Import errors" ----

// captureLogs sends the default slog logger to a buffer for one test.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	prior := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prior) })
	return &logs
}

// Verifies: PLAT-PSA-27.17
func TestImportContent_FailedCreateReplacesEarlierReason(t *testing.T) {
	logs := captureLogs(t)
	h := newPSAHarness(t, psaManifest("fullsend-hosted", "jsell"))
	h.repo.Status = strPtrTest(`PlatformServiceAccount/fullsend-hosted: invalid_owner: owner "jsell-rh" does not exist in the identity directory`)
	h.writer.createErr["fullsend-hosted"] = status.Error(codes.Unavailable, "realm directory unavailable")

	err := h.passErr()
	if err == nil {
		t.Fatal("reconcile returned no error for a failed create")
	}
	want := "PlatformServiceAccount/fullsend-hosted: import_error: create failed (Unavailable): realm directory unavailable"
	if h.repo.GetStatus() != want {
		t.Errorf("status = %q, want %q", h.repo.GetStatus(), want)
	}
	if strings.Contains(h.repo.GetStatus(), "invalid_owner") {
		t.Error("the status kept the reason of the earlier pass")
	}
	if len(h.repos.statusWrites) != 1 || h.repos.statusWrites[0].SecretSourceId != nil || h.repos.statusWrites[0].DefaultBranch != nil {
		t.Errorf("status writes = %+v, want one status-only write", h.repos.statusWrites)
	}

	// Logged once, with the fields; the pass error does not repeat the line.
	var entries []string
	for _, line := range strings.Split(logs.String(), "\n") {
		if strings.Contains(line, "PlatformServiceAccount import error") {
			entries = append(entries, line)
		}
	}
	if len(entries) != 1 {
		t.Fatalf("import error log entries = %d, want 1:\n%s", len(entries), logs.String())
	}
	for _, field := range []string{"repository_id=r1", "name=fullsend-hosted", "operation=create", "code=Unavailable"} {
		if !strings.Contains(entries[0], field) {
			t.Errorf("log entry %q has no %s", entries[0], field)
		}
	}
	if strings.Contains(err.Error(), "realm directory unavailable") {
		t.Errorf("pass error %q repeats the logged import error", err)
	}
}

// Verifies: PLAT-PSA-27.19
func TestImportContent_SameImportErrorWrittenOnceAndRemoved(t *testing.T) {
	h := newPSAHarness(t, psaManifest("fullsend-hosted", "user-a"))
	h.writer.createErr["fullsend-hosted"] = status.Error(codes.Unavailable, "")
	if err := h.passErr(); err == nil {
		t.Fatal("reconcile returned no error for a failed create")
	}
	want := "PlatformServiceAccount/fullsend-hosted: import_error: create failed (Unavailable)"
	if h.repo.GetStatus() != want || len(h.repos.statusWrites) != 1 {
		t.Fatalf("status = %q after %d writes, want %q written once", h.repo.GetStatus(), len(h.repos.statusWrites), want)
	}

	// The same failure again: the content is read again (not a successful
	// import), and the unchanged status is not written again.
	if err := h.passErr(); err == nil {
		t.Fatal("reconcile returned no error for a failed create")
	}
	if len(h.repos.statusWrites) != 1 {
		t.Errorf("status writes = %d, want 1 for a repeated import error", len(h.repos.statusWrites))
	}
	if h.fetcher.fetchCount != 2 {
		t.Errorf("fetchCount = %d, want 2 (a pass with an import error is not a successful import)", h.fetcher.fetchCount)
	}

	// The API server is available again: the account is created and the
	// import_error line is removed.
	delete(h.writer.createErr, "fullsend-hosted")
	h.pass()
	if h.writer.byName("fullsend-hosted") == nil {
		t.Fatal("fullsend-hosted was not created after the failure went away")
	}
	if h.repo.GetStatus() != "" || len(h.repos.statusWrites) != 2 {
		t.Errorf("status = %q after %d writes, want the empty string written once more", h.repo.GetStatus(), len(h.repos.statusWrites))
	}
}
