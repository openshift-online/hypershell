package reconciler

import (
	"context"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// An import write that the API server refuses because the Repository was
// deleted while the pass ran ends the pass: no error (so no retry and no
// import-failure log), no status write, and no recorded revision.
// Verifies: CTRL-CORE-06.35
func TestReconcileRepository_DeletedDuringPassEndsPass(t *testing.T) {
	writer := newFakeImportWriter()
	writer.failKinds = map[string]error{"SandboxTemplate": status.Error(codes.PermissionDenied, "forbidden")}
	repos := &fakeRepoClient{getErr: status.Error(codes.NotFound, "not found")}
	fetcher := &fakeFetcher{fsys: twoResourceFS(t), root: "/"}
	r := newReconciler(repos, &fakeResolver{token: "t"}, fetcher, writer)

	rp := repo("r1")
	stale := "PlatformServiceAccount/old: invalid_manifest: stale"
	rp.Status = &stale
	if err := r.reconcileRepository(context.Background(), rp, passOptions{force: true}); err != nil {
		t.Fatalf("reconcile error = %v, want the pass to end with no error", err)
	}
	if repos.gets != 1 {
		t.Errorf("GetRepository calls = %d, want 1 (the refusal is confirmed by a read)", repos.gets)
	}
	if len(repos.statusWrites) != 0 {
		t.Errorf("status writes = %d, want 0", len(repos.statusWrites))
	}
	r.mu.Lock()
	_, recorded := r.lastRevision["r1"]
	r.mu.Unlock()
	if recorded {
		t.Error("the pass recorded a revision")
	}
}

// An import write that is Unavailable because the delete held the import lock,
// followed by a read that finds the Repository gone, ends the pass too.
// Verifies: CTRL-CORE-06.35
func TestReconcileRepository_LockedWriteThenDeletedEndsPass(t *testing.T) {
	writer := newFakeImportWriter()
	writer.failKinds = map[string]error{"SandboxTemplate": status.Error(codes.Unavailable, "locked by a delete in progress")}
	repos := &fakeRepoClient{getErr: status.Error(codes.NotFound, "not found")}
	r := newReconciler(repos, &fakeResolver{token: "t"}, &fakeFetcher{fsys: twoResourceFS(t), root: "/"}, writer)
	if err := r.reconcileRepository(context.Background(), repo("r1"), passOptions{force: true}); err != nil {
		t.Fatalf("reconcile error = %v, want the pass to end with no error", err)
	}
	if len(repos.statusWrites) != 0 {
		t.Errorf("status writes = %d, want 0", len(repos.statusWrites))
	}
}

// A PermissionDenied import write for a Repository that still exists is an
// import failure, reported as before.
// Verifies: CTRL-CORE-06.35
func TestReconcileRepository_RefusedWriteForLiveRepositoryFails(t *testing.T) {
	writer := newFakeImportWriter()
	writer.failKinds = map[string]error{"SandboxTemplate": status.Error(codes.PermissionDenied, "forbidden")}
	repos := &fakeRepoClient{}
	fetcher := &fakeFetcher{fsys: twoResourceFS(t), root: "/"}
	r := newReconciler(repos, &fakeResolver{token: "t"}, fetcher, writer)

	if err := r.reconcileRepository(context.Background(), repo("r1"), passOptions{force: true}); err == nil {
		t.Fatal("reconcile error = nil, want the refused write reported")
	}
	if repos.gets != 1 {
		t.Errorf("GetRepository calls = %d, want 1", repos.gets)
	}

	// A failed read is not taken for a delete either.
	repos.getErr = status.Error(codes.Unavailable, "unavailable")
	if err := r.reconcileRepository(context.Background(), repo("r1"), passOptions{force: true}); err == nil {
		t.Fatal("reconcile error = nil with a failed Repository read, want the refused write reported")
	}
}

// A pass whose writes all succeed reads no Repository.
func TestReconcileRepository_NoRefusalNoRepositoryRead(t *testing.T) {
	repos := &fakeRepoClient{}
	r := newReconciler(repos, &fakeResolver{token: "t"}, &fakeFetcher{fsys: twoResourceFS(t), root: "/"}, newFakeImportWriter())
	if err := r.reconcileRepository(context.Background(), repo("r1"), passOptions{force: true}); err != nil {
		t.Fatalf("reconcile error = %v", err)
	}
	if repos.gets != 0 {
		t.Errorf("GetRepository calls = %d, want 0", repos.gets)
	}
}

// After the delete event, and when the drift re-check no longer lists the
// Repository, the reconciler drops its state and makes no read and no write
// for it.
// Verifies: CTRL-CORE-06.35
func TestRepositoryReconciler_DeletedRepositoryGetsNoWrite(t *testing.T) {
	writer := newFakeImportWriter()
	fetcher := &fakeFetcher{fsys: twoResourceFS(t), root: "/"}
	r1, r2 := repo("r1"), repo("r2")
	repos := &fakeRepoClient{repos: []*pb.Repository{r1, r2}}
	r := newReconciler(repos, &fakeResolver{token: "t"}, fetcher, writer)

	r.reconcileOnce(context.Background())
	if !r.known("r1") || !r.known("r2") {
		t.Fatal("the first pass did not see both Repositories")
	}

	// The delete event of r1.
	reads, upserts, deletes := len(fetcher.calls), len(writer.upserts), len(writer.deletes)
	if err := r.Handle(context.Background(), watcher.Event[*pb.Repository]{Type: watcher.EventDeleted, ResourceID: "r1", Resource: r1}); err != nil {
		t.Fatalf("Handle(delete) error = %v", err)
	}
	if r.known("r1") {
		t.Error("the delete event kept the state of r1")
	}
	if len(fetcher.calls) != reads || len(writer.upserts) != upserts || len(writer.deletes) != deletes || len(repos.statusWrites) != 0 {
		t.Error("the delete event made a read or a write")
	}

	// r2 is deleted with no delete event seen: the drift re-check no longer
	// lists it and drops its state, with no pass for it.
	repos.repos = []*pb.Repository{}
	r.reconcileOnce(context.Background())
	if r.known("r2") {
		t.Error("the drift re-check kept the state of r2, which it no longer lists")
	}
	if len(fetcher.calls) != reads || len(writer.upserts) != upserts || len(writer.deletes) != deletes || len(repos.statusWrites) != 0 {
		t.Error("the drift re-check made a read or a write for a deleted Repository")
	}
}

// A legacy pass whose import write is refused because the Repository was
// deleted ends before the verification read: no forge read for the
// verification, no pull request search, and no report.
// Verifies: CTRL-CORE-06.35
func TestReconcileRepository_LegacyDeletedDuringImportSkipsVerification(t *testing.T) {
	h := newVerifyHarness(t)
	h.publicRepo(commitC1)
	rp := h.registration("r1", verificationStatePending, importSourceLegacy, true)
	h.writer.failKinds = map[string]error{"SandboxTemplate": status.Error(codes.PermissionDenied, "forbidden")}
	h.api.getErr = status.Error(codes.NotFound, "not found")

	if err := h.r.reconcileRepository(context.Background(), rp, passOptions{verify: true}); err != nil {
		t.Fatalf("reconcile error = %v, want the pass to end with no error", err)
	}
	if got := h.api.reportsFor("r1"); len(got) != 0 {
		t.Errorf("reports = %d, want none after the delete", len(got))
	}
	if calls := h.forge.callLog(); len(calls) != 0 {
		t.Errorf("forge calls = %v, want none after the delete", calls)
	}
	if len(h.api.statusWrites) != 0 {
		t.Errorf("status writes = %d, want 0", len(h.api.statusWrites))
	}
}

// A report that the API server refuses because the Repository was deleted
// while the verification read ran ends the pass with no error.
// Verifies: CTRL-CORE-06.35
func TestReconcileRepository_ReportRefusedForDeletedRepositoryEndsPass(t *testing.T) {
	h := newVerifyHarness(t)
	h.publicRepo(commitC1)
	rp := h.registration("r1", verificationStatePending, importSourceVerifiedCommit, true)
	h.api.outcomes["r1"] = refuse(codes.NotFound)
	h.api.getErr = status.Error(codes.NotFound, "not found")
	if err := h.r.reconcileRepository(context.Background(), rp, passOptions{verify: true}); err != nil {
		t.Fatalf("reconcile error = %v, want the pass to end with no error", err)
	}
	if len(h.writer.upserts) != 0 {
		t.Errorf("upserts = %v, want none", h.upserted())
	}

	// The same refusal for a Repository that still exists is reported.
	h2 := newVerifyHarness(t)
	h2.publicRepo(commitC1)
	rp2 := h2.registration("r1", verificationStatePending, importSourceVerifiedCommit, true)
	h2.api.outcomes["r1"] = refuse(codes.PermissionDenied)
	if err := h2.r.reconcileRepository(context.Background(), rp2, passOptions{verify: true}); err == nil {
		t.Fatal("reconcile error = nil for a live Repository, want the refused report")
	}
}

// A status write that fails because the delete committed after the import
// writes ends the pass with no error and records no revision.
// Verifies: CTRL-CORE-06.35
func TestReconcileRepository_StatusWriteAfterDeleteEndsPass(t *testing.T) {
	writer := newFakeImportWriter()
	repos := &fakeRepoClient{updateErr: status.Error(codes.NotFound, "not found"), getErr: status.Error(codes.NotFound, "not found")}
	r := newReconciler(repos, &fakeResolver{token: "t"}, &fakeFetcher{fsys: twoResourceFS(t), root: "/"}, writer)

	rp := repo("r1")
	stale := "PlatformServiceAccount/old: invalid_manifest: stale"
	rp.Status = &stale
	if err := r.reconcileRepository(context.Background(), rp, passOptions{force: true}); err != nil {
		t.Fatalf("reconcile error = %v, want the pass to end with no error", err)
	}
	if len(repos.statusWrites) != 1 {
		t.Fatalf("status writes = %d, want the one refused write", len(repos.statusWrites))
	}

	// A failed status write of a Repository that still exists is reported.
	repos.getErr = nil
	repos.updateErr = status.Error(codes.Internal, "boom")
	if err := r.reconcileRepository(context.Background(), rp, passOptions{force: true}); err == nil {
		t.Fatal("reconcile error = nil, want the failed status write reported")
	}
}

// A held Repository that one drift listing misses (a delete between two page
// reads moved it past a page boundary) keeps its state while a read still
// finds it.
// Verifies: CTRL-CORE-06.36
func TestRepositoryReconciler_DriftListMissKeepsLiveRepository(t *testing.T) {
	fetcher := &fakeFetcher{fsys: twoResourceFS(t), root: "/"}
	r1 := repo("r1")
	repos := &fakeRepoClient{repos: []*pb.Repository{r1}}
	r := newReconciler(repos, &fakeResolver{token: "t"}, fetcher, newFakeImportWriter())
	r.reconcileOnce(context.Background())
	if !r.known("r1") {
		t.Fatal("the first pass did not see r1")
	}

	// The list misses r1, and a read of r1 still finds it.
	missing := &missingListRepoClient{fakeRepoClient: repos}
	r.repos = missing
	r.reconcileOnce(context.Background())
	if !r.known("r1") {
		t.Error("the drift re-check dropped the state of r1, which still exists")
	}
	if repos.gets == 0 {
		t.Error("the drift re-check did not confirm the delete with a read")
	}
}

// missingListRepoClient lists no Repository and serves reads from the wrapped
// fake.
type missingListRepoClient struct {
	*fakeRepoClient
}

func (m *missingListRepoClient) ListRepositories(context.Context, *pb.ListRepositoriesRequest, ...grpc.CallOption) (*pb.ListRepositoriesResponse, error) {
	return &pb.ListRepositoriesResponse{}, nil
}
