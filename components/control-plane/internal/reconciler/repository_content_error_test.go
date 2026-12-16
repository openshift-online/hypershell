package reconciler

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
)

// ---- PLAT-PSA-27, "Import errors", "Content line" and "Refused import" ----

const (
	contentCommit1 = "4f2a9c1e8b7d6a5f4e3d2c1b0a9f8e7d6c5b4a39"
	contentCommit2 = "9b8c7d6e5f4a3b2c1d0e9f8a7b6c5d4e3f2a1b0c"
)

// contentHarness is a PSA harness of an allowed legacy import at contentCommit1.
func contentHarness(t *testing.T) *psaHarness {
	t.Helper()
	h := newPSAHarness(t, psaManifest("ci-bot", "user-a"))
	h.repo.ImportSource = importSourceLegacy
	h.repo.ImportAllowed = true
	h.repo.VerificationState = verificationStatePending
	h.fetcher.revision = contentCommit1
	return h
}

func contentLogEntries(logs string) []string {
	var entries []string
	for _, line := range strings.Split(logs, "\n") {
		if strings.Contains(line, "content import error") {
			entries = append(entries, line)
		}
	}
	return entries
}

// Verifies: PLAT-PSA-27.24, CTRL-CORE-06.38
func TestImportContent_FetchFailureWritesContentLineOnce(t *testing.T) {
	logs := captureLogs(t)
	h := contentHarness(t)
	h.repo.Status = strPtrTest(`PlatformServiceAccount/ci-bot: invalid_owner: spec.owners entry "ghost" is not a user`)
	h.writer.seed("r1", "old-bot", "ready")
	h.fetcher.fetchErr = errors.New(`no files found under import path ".hypershell" in acme/app@` + contentCommit1)

	err := h.passErr()
	if err == nil {
		t.Fatal("reconcile returned no error for a failed content read")
	}
	wantPrefix := "Repository: import_error: fetch failed at " + contentCommit1 + ": "
	got := h.repo.GetStatus()
	if !strings.HasPrefix(got, wantPrefix) || !strings.Contains(got, `no files found under import path ".hypershell"`) {
		t.Fatalf("status = %q, want one line starting %q that says no file is under .hypershell", got, wantPrefix)
	}
	if strings.Contains(got, "\n") || strings.Contains(got, "invalid_owner") {
		t.Errorf("status = %q, want the content line as the only line", got)
	}
	if len(h.repos.statusWrites) != 1 || h.repos.statusWrites[0].SecretSourceId != nil || h.repos.statusWrites[0].DefaultBranch != nil {
		t.Fatalf("status writes = %+v, want one status-only write", h.repos.statusWrites)
	}
	if len(h.repos.statusOwners) != 1 || h.repos.statusOwners[0] != "r1" {
		t.Errorf("status write ownership = %v, want the import binding of r1", h.repos.statusOwners)
	}
	if n := len(h.writer.creates) + len(h.writer.updates) + len(h.writer.deletes) + len(h.writer.disables) +
		len(h.writer.upserts) + len(h.writer.fakeImportWriter.deletes); n != 0 {
		t.Errorf("the pass made %d resource writes, want none", n)
	}

	// Logged once, with repository_id and the operation; the pass error does
	// not repeat the message.
	entries := contentLogEntries(logs.String())
	if len(entries) != 1 {
		t.Fatalf("content import error log entries = %d, want 1:\n%s", len(entries), logs.String())
	}
	for _, field := range []string{"repository_id=r1", "operation=fetch"} {
		if !strings.Contains(entries[0], field) {
			t.Errorf("log entry %q has no %s", entries[0], field)
		}
	}
	if strings.Contains(err.Error(), "no files found") {
		t.Errorf("pass error %q repeats the logged message", err)
	}

	// The same failure again: the content is read again, and the unchanged
	// value is not written again.
	if err := h.passErr(); err == nil {
		t.Fatal("reconcile returned no error for a repeated failed content read")
	}
	if len(h.repos.statusWrites) != 1 {
		t.Errorf("status writes = %d, want 1 for a repeated failure", len(h.repos.statusWrites))
	}
	if h.fetcher.fetchCount != 2 {
		t.Errorf("fetchCount = %d, want 2 (a failed read is not a successful import)", h.fetcher.fetchCount)
	}

	// A pass that a forge rate limit postpones reads no content and writes
	// nothing.
	h.fetcher.fetchErr = &forgeError{Class: rateLimitClassCore, RateLimited: true, msg: "rate limited"}
	h.repo.Status = strPtrTest("")
	if err := h.passErr(); err != nil {
		t.Fatalf("a postponed pass returned %v", err)
	}
	if len(h.repos.statusWrites) != 1 {
		t.Errorf("status writes = %d after a postponed pass, want no new write", len(h.repos.statusWrites))
	}
}

// Verifies: PLAT-PSA-27.25
func TestImportContent_RenderFailureWrittenOnceAndRemovedWithCause(t *testing.T) {
	h := contentHarness(t)
	h.fetcher.revision = contentCommit2
	h.fetcher.fsys = inMemFS(t, map[string]string{
		"/kustomization.yaml": "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - gateway.yaml\n",
	})

	if err := h.passErr(); err == nil {
		t.Fatal("reconcile returned no error for a failed render")
	}
	wantPrefix := "Repository: import_error: render failed at " + contentCommit2 + ": "
	if got := h.repo.GetStatus(); !strings.HasPrefix(got, wantPrefix) || !strings.Contains(got, "gateway.yaml") {
		t.Fatalf("status = %q, want one line starting %q that names gateway.yaml", got, wantPrefix)
	}
	if err := h.passErr(); err == nil {
		t.Fatal("reconcile returned no error for a repeated failed render")
	}
	if len(h.repos.statusWrites) != 1 {
		t.Errorf("status writes = %d, want 1 for a repeated failure", len(h.repos.statusWrites))
	}

	// A new commit adds the content: the declarations are imported and the
	// content line goes away.
	h.setDocs(psaManifest("ci-bot", "user-a"))
	h.fetcher.revision = contentCommit1
	h.pass()
	if h.writer.byName("ci-bot") == nil {
		t.Fatal("ci-bot was not imported after the content was fixed")
	}
	if h.repo.GetStatus() != "" || len(h.repos.statusWrites) != 2 {
		t.Errorf("status = %q after %d writes, want the empty string written once more", h.repo.GetStatus(), len(h.repos.statusWrites))
	}
}

// A declaration that the import cannot take is a render failure.
// Verifies: PLAT-PSA-27.25
func TestImportContent_UnnamedDeclarationIsRenderFailure(t *testing.T) {
	h := contentHarness(t)
	h.setDocs("apiVersion: hypershell.redhat.io/v1\nkind: PlatformServiceAccount\nmetadata:\n  labels:\n    a: b\nspec:\n  owners: [user-a]\n")
	if err := h.passErr(); err == nil {
		t.Fatal("reconcile returned no error for an unnamed declaration")
	}
	if got := h.repo.GetStatus(); !strings.HasPrefix(got, "Repository: import_error: render failed at "+contentCommit1+": ") {
		t.Errorf("status = %q, want a render content line", got)
	}
}

// The commit is left out when the pass does not know the commit that it read.
// Verifies: PLAT-PSA-27
func TestImportContent_ContentLineWithoutCommit(t *testing.T) {
	h := contentHarness(t)
	h.fetcher.revision = ""
	h.fetcher.revErr = errors.New("probe failed")
	h.fetcher.fetchErr = errors.New("tree truncated")
	if err := h.passErr(); err == nil {
		t.Fatal("reconcile returned no error for a failed content read")
	}
	if got, want := h.repo.GetStatus(), "Repository: import_error: fetch failed: tree truncated"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
}

// Verifies: PLAT-PSA-27.26
func TestImportContent_RefusedImportGetsNoContentLine(t *testing.T) {
	for _, tc := range []struct {
		name, state, prior string
	}{
		{name: "pending with no status", state: verificationStatePending, prior: ""},
		{name: "unverified with a report", state: verificationStateUnverified, prior: "PlatformServiceAccount/ci-bot: repository_not_verified: the Repository may not import"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := contentHarness(t)
			h.repo.ImportAllowed = false
			h.repo.VerificationState = tc.state
			h.repo.Status = strPtrTest(tc.prior)
			h.fetcher.fetchErr = errors.New(`no files found under import path ".hypershell"`)
			if err := h.passErr(); err == nil {
				t.Fatal("reconcile returned no error for a failed content read")
			}
			if len(h.repos.statusWrites) != 0 {
				t.Errorf("status writes = %+v, want none for a refused import", h.repos.statusWrites)
			}
			if h.repo.GetStatus() != tc.prior {
				t.Errorf("status = %q, want it unchanged %q", h.repo.GetStatus(), tc.prior)
			}
		})
	}
}

// Verifies: PLAT-PSA-27.27
func TestContentFailed_LineHoldsNoSecretAndIsBounded(t *testing.T) {
	repos := &fakeRepoClient{}
	r := newReconciler(repos, &fakeResolver{}, &fakeFetcher{}, newFakeImportWriter())
	rp := repo("r1")
	rp.ImportSource = importSourceLegacy
	rp.ImportAllowed = true
	cause := errors.New("accumulating resources from 'https://ci-user:s3cr3t@git.example.com/acme/base.git': failed " +
		strings.Repeat("word ", 200))

	if err := r.contentFailed(context.Background(), rp, contentOpRender, contentCommit1, cause); err == nil {
		t.Fatal("contentFailed returned no error")
	}
	if len(repos.statusWrites) != 1 {
		t.Fatalf("status writes = %d, want 1", len(repos.statusWrites))
	}
	line := repos.statusWrites[0].GetStatus()
	if strings.Contains(line, "s3cr3t") || strings.Contains(line, "ci-user") {
		t.Errorf("content line %q holds a credential", line)
	}
	prefix := "Repository: import_error: render failed at " + contentCommit1 + ": "
	if !strings.HasPrefix(line, prefix) {
		t.Fatalf("content line %q does not start with %q", line, prefix)
	}
	msg := strings.TrimPrefix(line, prefix)
	if utf8.RuneCountInString(msg) > importErrorMessageMax || !strings.HasSuffix(msg, "...") {
		t.Errorf("message has %d code points and ends %q, want at most %d ending with ...",
			utf8.RuneCountInString(msg), msg[len(msg)-3:], importErrorMessageMax)
	}
}

// A Repository deleted while the pass ran ends the pass with no retry.
// Verifies: CTRL-CORE-06.35
func TestContentFailed_DeletedRepositoryEndsPass(t *testing.T) {
	repos := &fakeRepoClient{repos: []*pb.Repository{}, updateErr: status.Error(codes.NotFound, "not found")}
	r := newReconciler(repos, &fakeResolver{}, &fakeFetcher{}, newFakeImportWriter())
	rp := repo("r1")
	rp.ImportSource = importSourceLegacy
	rp.ImportAllowed = true
	err := r.contentFailed(context.Background(), rp, contentOpFetch, contentCommit1, errors.New("no files"))
	if !errors.Is(err, errRepositoryDeleted) {
		t.Errorf("contentFailed = %v, want errRepositoryDeleted", err)
	}
}

// A content line goes away when its cause goes away at the commit of the last
// successful import: the failed pass drops the recorded revision, so a later
// periodic pass at that commit reads the content again and writes the value of
// that pass.
// Verifies: PLAT-PSA-27, CTRL-CORE-06.38
func TestImportContent_RecoveryAtImportedCommitReadsAgain(t *testing.T) {
	for _, tc := range []struct {
		name  string
		cause func(h *psaHarness)
		fix   func(h *psaHarness)
		line  string
	}{
		{
			name: "fetch failure during a forge outage",
			cause: func(h *psaHarness) {
				h.fetcher.revErr = errors.New("probe 502")
				h.fetcher.fetchErr = errors.New("fetch 502")
			},
			fix: func(h *psaHarness) {
				h.fetcher.revErr = nil
				h.fetcher.fetchErr = nil
			},
			line: "Repository: import_error: fetch failed: fetch 502",
		},
		{
			name: "render failure, then the branch is reset to the imported commit",
			cause: func(h *psaHarness) {
				h.fetcher.revision = contentCommit2
				h.fetcher.fsys = inMemFS(t, map[string]string{
					"/kustomization.yaml": "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - gateway.yaml\n",
				})
			},
			fix: func(h *psaHarness) {
				h.fetcher.revision = contentCommit1
				h.setDocs(psaManifest("ci-bot", "user-a"))
			},
			line: "Repository: import_error: render failed at " + contentCommit2 + ": ",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := contentHarness(t)
			h.pass()
			if h.repo.GetStatus() != "" {
				t.Fatalf("status = %q after the first import, want the empty string", h.repo.GetStatus())
			}

			tc.cause(h)
			if err := h.passErr(); err == nil {
				t.Fatal("reconcile returned no error for a failed content pass")
			}
			if got := h.repo.GetStatus(); !strings.HasPrefix(got, tc.line) {
				t.Fatalf("status = %q, want a content line starting %q", got, tc.line)
			}

			tc.fix(h)
			fetches := h.fetcher.fetchCount
			h.pass()
			if h.fetcher.fetchCount != fetches+1 {
				t.Errorf("fetchCount = %d, want %d: the pass at the imported commit must read the content again",
					h.fetcher.fetchCount, fetches+1)
			}
			if h.repo.GetStatus() != "" {
				t.Errorf("status = %q, want the content line replaced by the empty string", h.repo.GetStatus())
			}
		})
	}
}

// A PlatformServiceAccount import error of a forced pass at the recorded
// commit does not stay after its cause is gone: the next periodic pass at that
// commit reads again and replaces the import_error line.
// Verifies: PLAT-PSA-27
func TestImportContent_PSAImportErrorAtImportedCommitReadsAgain(t *testing.T) {
	h := contentHarness(t)
	h.pass()

	h.writer.listErr = status.Error(codes.Unavailable, "realm directory unavailable")
	if err := h.r.reconcileRepository(context.Background(), h.repo, passOptions{force: true}); err == nil {
		t.Fatal("reconcile returned no error for a failed account list")
	}
	h.repo.Status = h.repos.statusWrites[len(h.repos.statusWrites)-1].Status
	if !strings.HasPrefix(h.repo.GetStatus(), "PlatformServiceAccount: import_error: ") {
		t.Fatalf("status = %q, want the phase import_error line", h.repo.GetStatus())
	}

	h.writer.listErr = nil
	fetches := h.fetcher.fetchCount
	h.pass()
	if h.fetcher.fetchCount != fetches+1 {
		t.Errorf("fetchCount = %d, want %d: the pass at the recorded commit must read again", h.fetcher.fetchCount, fetches+1)
	}
	if h.repo.GetStatus() != "" {
		t.Errorf("status = %q, want the import_error line replaced by the empty string", h.repo.GetStatus())
	}
}
