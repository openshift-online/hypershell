package reconciler

import (
	"context"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// An import write that the API server refuses because the Repository was
// deleted while the pass ran ends the pass: no error (so no retry and no
// import-failure log), no status write, and no recorded revision.
// Verifies: CTRL-CORE-06.34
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
// Verifies: CTRL-CORE-06.34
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
// Verifies: CTRL-CORE-06.34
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
// Verifies: CTRL-CORE-06.34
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
