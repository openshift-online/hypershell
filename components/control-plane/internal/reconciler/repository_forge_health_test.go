package reconciler

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	rejectedToken = "tok-rejected-0000"
	acceptedToken = "tok-accepted-1111"
)

// recordingObserver records the facts of failed forge reads.
type recordingObserver struct {
	mu    sync.Mutex
	facts []string // "<kind> <reason>"
}

func (o *recordingObserver) ForgeReadFailed(_ context.Context, kind, reason string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.facts = append(o.facts, kind+" "+reason)
}

func (o *recordingObserver) count(reason string) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := 0
	for _, f := range o.facts {
		if strings.HasSuffix(f, " "+reason) {
			n++
		}
	}
	return n
}

// captureLogs sends the default logger to a buffer for the test.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prior := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prior) })
	return &buf
}

// httpHarness is a RepositoryReconciler that reads the forge through the real
// GitHub forge and the real subtree fetcher, against an httptest server.
type httpHarness struct {
	now      time.Time
	srv      *forgeServer
	limits   *ForgeRateLimits
	forge    *GitHubForge
	observer *recordingObserver
	api      *reportingRepoClient
	writer   *commitWriter
	r        *RepositoryReconciler
}

func newHTTPHarness(t *testing.T, token string, handler func(w http.ResponseWriter, r *http.Request)) *httpHarness {
	t.Helper()
	h := &httpHarness{now: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), observer: &recordingObserver{}}
	clock := func() time.Time { return h.now }
	srv, base := newForgeServer(t, handler)
	h.srv = srv
	h.limits = NewForgeRateLimits(clock).WithReadObserver(h.observer)
	h.forge = NewGitHubForge(nil, base, h.limits)
	fetcher := NewGitHubSubtreeFetcher(nil, base).WithRateLimits(h.limits)
	h.api = &reportingRepoClient{held: map[string]*pb.Repository{}, outcomes: map[string]outcome{}}
	h.writer = &commitWriter{fakeImportWriter: newFakeImportWriter()}
	h.r = NewRepositoryReconciler(h.api, &fakeResolver{token: token}, fetcher, h.writer, 0).
		WithVerification(h.forge, h.limits).withClock(clock)
	return h
}

func (h *httpHarness) pass(t *testing.T, rp *pb.Repository, opts passOptions) {
	t.Helper()
	h.api.held[rp.GetMetadata().GetId()] = rp
	if err := h.r.reconcileRepository(context.Background(), rp, opts); err != nil {
		t.Fatalf("reconcileRepository: %v", err)
	}
}

// requests returns "<auth> <uri>" for each request the forge received, where
// auth is "token" or "anonymous".
func (h *httpHarness) requests() []string {
	h.srv.mu.Lock()
	defer h.srv.mu.Unlock()
	var out []string
	for _, r := range h.srv.requests {
		auth := "anonymous"
		if r.Header.Get("Authorization") != "" {
			auth = "token"
		}
		out = append(out, auth+" "+r.URL.RequestURI())
	}
	return out
}

// pendingRepo is the Pending legacy Repository R of acme/app (forge ID 123)
// whose last report found no registration file.
func pendingRepo(id string) *pb.Repository {
	return &pb.Repository{
		Metadata:           &pb.ObjectReference{Id: id},
		Name:               "repo-" + id,
		Url:                "https://github.com/acme/app",
		DefaultBranch:      proto.String("main"),
		ImportPath:         proto.String(".hypershell"),
		InstanceUrl:        "https://hs.example.com",
		ChallengeId:        "hsreg-" + id,
		VerificationState:  verificationStatePending,
		VerificationReason: "RegistrationFileMissing",
		ImportSource:       importSourceLegacy,
		ImportAllowed:      true,
		ForgeRepositoryId:  forgeID123,
		ForgeOwnerId:       "77",
		ForgeFullName:      "acme/app",
		ForgeDefaultBranch: "main",
	}
}

// publicForge answers the reads of the public repository 123 (acme/app) at
// commitC1 with a matching registration entry and a `.hypershell` root.
func publicForge(w http.ResponseWriter, r *http.Request) {
	switch p := r.URL.Path; {
	case p == "/repositories/123":
		_, _ = fmt.Fprint(w, `{"id":123,"owner":{"id":77},"full_name":"acme/app","default_branch":"main","private":false,"visibility":"public"}`)
	case p == "/repositories/123/commits/main" || p == "/repos/acme/app/commits/main":
		_, _ = fmt.Fprint(w, commitC1)
	case p == "/repositories/123/contents/"+registrationFilePath:
		_, _ = fmt.Fprint(w, "entries:\n- instance_url: https://hs.example.com\n  repository_id: r1\n")
	case p == "/search/issues":
		_, _ = fmt.Fprint(w, `{"items":[]}`)
	case strings.Contains(p, "/git/trees/"):
		_ = json.NewEncoder(w).Encode(gitTreeResponse{Tree: []gitTreeEntry{
			{Path: ".hypershell/kustomization.yaml", Type: "blob", SHA: "sha-kust"},
			{Path: ".hypershell/t.yaml", Type: "blob", SHA: "sha-tmpl"},
		}})
	case strings.HasSuffix(p, "/git/blobs/sha-kust"):
		writeBlob(w, "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - t.yaml\n")
	case strings.HasSuffix(p, "/git/blobs/sha-tmpl"):
		writeBlob(w, "apiVersion: hypershell.redhat.io/v1\nkind: SandboxTemplate\nmetadata:\n  name: public-gw\nspec:\n  image: img:v1\n")
	default:
		http.NotFound(w, r)
	}
}

func writeBlob(w http.ResponseWriter, content string) {
	_ = json.NewEncoder(w).Encode(gitBlobResponse{Content: base64.StdEncoding.EncodeToString([]byte(content)), Encoding: "base64"})
}

// rejectToken answers every read that sends a credential other than
// acceptedToken with 401 Bad credentials, and serves the others with next.
func rejectToken(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if auth := r.Header.Get("Authorization"); auth != "" && auth != "Bearer "+acceptedToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = fmt.Fprint(w, `{"message":"Bad credentials"}`)
			return
		}
		next(w, r)
	}
}

// A rejected platform credential does not stop the verification of a public
// repository: each read that gets 401 is sent once more with no Authorization
// header, the commit is reported with the registration file, and the pull
// request search and the legacy import also read anonymously. A rate-limit 403
// starts a backoff and causes no anonymous retry.
// Verifies: CTRL-CORE-06.29
func TestRejectedCredential_PublicRepositoryVerifiesAnonymously(t *testing.T) {
	h := newHTTPHarness(t, rejectedToken, rejectToken(publicForge))
	h.api.outcomes["r1"] = answer(verificationStateVerified, importSourceLegacy, true)
	h.pass(t, pendingRepo("r1"), passOptions{force: true, verify: true})

	reqs := h.requests()
	if len(reqs) == 0 {
		t.Fatal("no forge read")
	}
	for i, r := range reqs {
		if !strings.HasPrefix(r, "token ") {
			continue
		}
		if i+1 >= len(reqs) || reqs[i+1] != "anonymous "+strings.TrimPrefix(r, "token ") {
			t.Errorf("read %q got 401 and was not sent again anonymously next: %v", r, reqs)
		}
	}
	for _, want := range []string{"/repositories/123/commits/main", "/search/issues", "/git/trees/"} {
		found := false
		for _, r := range reqs {
			if strings.HasPrefix(r, "anonymous ") && strings.Contains(r, want) {
				found = true
			}
		}
		if !found {
			t.Errorf("no anonymous read of %s: %v", want, reqs)
		}
	}

	reports := h.api.reportsFor("r1")
	if len(reports) != 1 {
		t.Fatalf("reports = %v, want one", reports)
	}
	got := reports[0]
	if got.GetResult() != pb.RepositoryObservationResult_REPOSITORY_OBSERVATION_RESULT_FOUND ||
		got.GetCommitSha() != commitC1 || got.GetRegistrationFile() == nil ||
		got.GetPullRequestSearch() != pb.RepositoryPullRequestSearch_REPOSITORY_PULL_REQUEST_SEARCH_DONE {
		t.Fatalf("report = %v, want the commit with the registration file and the search DONE", got)
	}
	if upserts := h.writer.upserts; len(upserts) != 1 || upserts[0].Name != "public-gw" {
		t.Errorf("upserts = %v, want the legacy import read anonymously", upserts)
	}

	// A rate-limit 403 starts a backoff and is not retried anonymously.
	reset := h.now.Add(20 * time.Minute)
	limited := newHTTPHarness(t, rejectedToken, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Resource", "core")
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", fmt.Sprint(reset.Unix()))
		w.WriteHeader(http.StatusForbidden)
	})
	ctx := withForgeReadScope(context.Background(), forgeReadKindVerification, true, platformTokenSource)
	if _, err := limited.forge.BranchCommit(ctx, forgeID123, "main", rejectedToken); !isCoreRateLimited(err) {
		t.Fatalf("err = %v, want a core rate limit", err)
	}
	if reqs := limited.requests(); len(reqs) != 1 {
		t.Fatalf("requests = %v, want one and no anonymous retry", reqs)
	}
	if limited.limits.credentialIsRejected(rejectedToken) {
		t.Error("a rate limit counted as a rejected credential")
	}
	if _, blocked := limited.limits.blocked(rateLimitClassCore); !blocked {
		t.Error("the rate limit started no backoff")
	}
}

// A failed read answers a verification request: the request event leads to one
// READ_FAILED report with SERVER_ERROR and the verification_requested_at of the
// request, and nothing is imported at a new verified commit.
// Verifies: CTRL-CORE-06.30, CTRL-CORE-06.18
func TestFailedRead_AnswersVerificationRequest(t *testing.T) {
	h := newVerifyHarness(t)
	h.publicRepo(commitC2)
	rp := h.registration("r1", verificationStatePending, importSourceVerifiedCommit, false)
	rp.VerificationReason = "RegistrationFileMissing"
	if err := h.r.Handle(context.Background(), watcher.Event[*pb.Repository]{Type: watcher.EventCreated, Resource: rp}); err != nil {
		t.Fatalf("Handle create: %v", err)
	}
	before := len(h.api.reportsFor("r1"))

	h.forge.idStatus[forgeID123] = http.StatusBadGateway
	requested := proto.Clone(rp).(*pb.Repository)
	requestedAt := time.Date(2026, 12, 1, 20, 53, 27, 0, time.UTC)
	requested.VerificationRequestedAt = timestamppb.New(requestedAt)
	h.api.held["r1"] = requested
	if err := h.r.Handle(context.Background(), watcher.Event[*pb.Repository]{Type: watcher.EventUpdated, Resource: requested}); err != nil {
		t.Fatalf("Handle request: %v", err)
	}
	reports := h.api.reportsFor("r1")
	if len(reports) != before+1 {
		t.Fatalf("reports = %d (was %d), want one report for the request", len(reports), before)
	}
	got := reports[len(reports)-1]
	wantReadFailed(t, got, pb.RepositoryReadFailure_REPOSITORY_READ_FAILURE_SERVER_ERROR, pb.RepositoryFailedRead_REPOSITORY_FAILED_READ_REPOSITORY)
	if !got.GetVerificationRequestedAt().AsTime().Equal(requestedAt) {
		t.Errorf("verification_requested_at = %v, want %v", got.GetVerificationRequestedAt(), requestedAt)
	}
	if len(h.writer.upserts) != 0 || len(h.treeReads()) != 0 {
		t.Errorf("upserts %v tree reads %v, want no import", h.upserted(), h.treeReads())
	}
}

// The first pass of a Repository that holds an unanswered verification request
// (sent before a restart of the control plane, or before the upgrade that added
// verification_request_answered_at) answers it: its report carries the
// verification_requested_at. An answered request is not answered again, and a
// Repository with no request sends none.
// Verifies: CTRL-CORE-06.34
func TestFirstPass_AnswersAnUnansweredRequest(t *testing.T) {
	requestedAt := time.Date(2026, 12, 14, 20, 53, 27, 0, time.UTC)
	cases := []struct {
		name      string
		event     watcher.EventType
		requested *timestamppb.Timestamp
		answered  *timestamppb.Timestamp
		want      bool
	}{
		{"created, never answered", watcher.EventCreated, timestamppb.New(requestedAt), nil, true},
		{"first update after a restart", watcher.EventUpdated, timestamppb.New(requestedAt), nil, true},
		{"answer older than the request", watcher.EventCreated, timestamppb.New(requestedAt), timestamppb.New(requestedAt.Add(-time.Microsecond)), true},
		{"already answered", watcher.EventCreated, timestamppb.New(requestedAt), timestamppb.New(requestedAt), false},
		{"no request", watcher.EventCreated, nil, nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newVerifyHarness(t)
			h.publicRepo(commitC1)
			rp := h.registration("r1", verificationStatePending, "none", false)
			rp.VerificationRequestedAt = tc.requested
			rp.VerificationRequestAnsweredAt = tc.answered
			h.api.held["r1"] = rp
			if err := h.r.Handle(context.Background(), watcher.Event[*pb.Repository]{Type: tc.event, Resource: rp}); err != nil {
				t.Fatalf("Handle: %v", err)
			}
			reports := h.api.reportsFor("r1")
			if len(reports) != 1 {
				t.Fatalf("reports = %d, want 1", len(reports))
			}
			got := reports[0].GetVerificationRequestedAt()
			if !tc.want {
				if got != nil {
					t.Errorf("verification_requested_at = %v, want none", got.AsTime())
				}
				return
			}
			if got == nil || !got.AsTime().Equal(requestedAt) {
				t.Errorf("verification_requested_at = %v, want %v", got, requestedAt)
			}
		})
	}
}

// A rate limit is not a credential failure: a 429 with a working credential
// gives RATE_LIMITED, a rejected credential whose anonymous retry is rate
// limited gives CREDENTIAL_REJECTED, and a pass that starts in the backoff while
// the credential still counts as rejected reports CREDENTIAL_REJECTED with
// failed_read NONE.
// Verifies: CTRL-CORE-06.31
func TestRateLimitIsNotCredentialFailure(t *testing.T) {
	// verified_commit registrations, so the verification read is the first
	// read of each pass.
	pending := func(id string) *pb.Repository {
		rp := pendingRepo(id)
		rp.ImportSource = importSourceVerifiedCommit
		rp.ImportAllowed = false
		return rp
	}
	r1 := newHTTPHarness(t, acceptedToken, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "600")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	r1.pass(t, pending("r1"), passOptions{force: true, verify: true})
	reports := r1.api.reportsFor("r1")
	if len(reports) != 1 {
		t.Fatalf("R1 reports = %v, want one", reports)
	}
	wantReadFailed(t, reports[0], pb.RepositoryReadFailure_REPOSITORY_READ_FAILURE_RATE_LIMITED, pb.RepositoryFailedRead_REPOSITORY_FAILED_READ_REPOSITORY)

	reset := time.Date(2026, 12, 1, 10, 20, 0, 0, time.UTC)
	r2 := newHTTPHarness(t, rejectedToken, rejectToken(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Resource", "core")
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", fmt.Sprint(reset.Unix()))
		w.WriteHeader(http.StatusForbidden)
	}))
	r2.pass(t, pending("r2"), passOptions{force: true, verify: true})
	reports = r2.api.reportsFor("r2")
	if len(reports) != 1 {
		t.Fatalf("R2 reports = %v, want one", reports)
	}
	wantReadFailed(t, reports[0], pb.RepositoryReadFailure_REPOSITORY_READ_FAILURE_CREDENTIAL_REJECTED, pb.RepositoryFailedRead_REPOSITORY_FAILED_READ_REPOSITORY)

	readsBefore := len(r2.requests())
	r2.pass(t, pending("r2"), passOptions{force: true, verify: true})
	if n := len(r2.requests()); n != readsBefore {
		t.Fatalf("requests %d (was %d), want no read during the backoff", n, readsBefore)
	}
	reports = r2.api.reportsFor("r2")
	if len(reports) != 2 {
		t.Fatalf("R2 reports = %d, want a second report from the pass in the backoff", len(reports))
	}
	wantReadFailed(t, reports[1], pb.RepositoryReadFailure_REPOSITORY_READ_FAILURE_CREDENTIAL_REJECTED, pb.RepositoryFailedRead_REPOSITORY_FAILED_READ_NONE)
}

// A rejected credential is counted once per read, also when the anonymous
// retry succeeds, and logged once each 10 minutes with the name of the setting
// and no token. A credential that the forge accepts counts no failure.
// Verifies: CTRL-CORE-06.32
func TestRejectedCredential_CountedAndLoggedOnce(t *testing.T) {
	logs := captureLogs(t)
	h := newHTTPHarness(t, rejectedToken, rejectToken(publicForge))
	ctx := withForgeReadScope(context.Background(), forgeReadKindVerification, true, platformTokenSource)
	for i := 0; i < 30; i++ {
		if _, err := h.forge.BranchCommit(ctx, forgeID123, "main", rejectedToken); err != nil {
			t.Fatalf("read %d: %v", i, err)
		}
		h.now = h.now.Add(10 * time.Second)
	}
	if got := h.observer.count(forgeReadFailureCredentialRejected); got != 30 {
		t.Fatalf("credential_rejected facts = %d, want 30", got)
	}
	warns := 0
	for _, line := range strings.Split(logs.String(), "\n") {
		if strings.Contains(line, "level=WARN") && strings.Contains(line, "Forge credential rejected") {
			warns++
			if !strings.Contains(line, platformTokenSource) {
				t.Errorf("WARN line %q does not name %s", line, platformTokenSource)
			}
		}
	}
	if warns != 1 {
		t.Errorf("WARN lines = %d, want exactly one in 5 minutes", warns)
	}
	if out := logs.String(); strings.Contains(out, rejectedToken) || strings.Contains(out, "acme/app") || strings.Contains(out, "/repositories/") {
		t.Errorf("logs contain a token, a repository name, or a URL: %s", out)
	}
	for _, f := range h.observer.facts {
		if strings.Contains(f, rejectedToken) || strings.Contains(f, "123") || strings.Contains(f, "acme") {
			t.Errorf("fact %q contains a token or a repository", f)
		}
	}

	// 10 minutes after the first WARN, the next rejection logs again.
	h.now = h.now.Add(10 * time.Minute)
	if _, err := h.forge.BranchCommit(ctx, forgeID123, "main", rejectedToken); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(logs.String(), "Forge credential rejected"); n != 2 {
		t.Errorf("WARN lines after 10 minutes = %d, want 2", n)
	}

	// A token that the forge accepts is sent and counts no failure.
	before := len(h.observer.facts)
	readsBefore := len(h.requests())
	if _, err := h.forge.BranchCommit(ctx, forgeID123, "main", acceptedToken); err != nil {
		t.Fatal(err)
	}
	if reqs := h.requests()[readsBefore:]; len(reqs) != 1 || !strings.HasPrefix(reqs[0], "token ") {
		t.Errorf("requests = %v, want one read with the accepted token", reqs)
	}
	if len(h.observer.facts) != before {
		t.Errorf("facts = %v, want no failure with an accepted token", h.observer.facts[before:])
	}
}

// A read that a backoff stopped before it was sent is never counted, and a 5xx
// is counted once as server_error.
// Verifies: CTRL-CORE-06.32
func TestForgeReadHealth_CountsSentReadsOnly(t *testing.T) {
	status := http.StatusBadGateway
	h := newHTTPHarness(t, "", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) })
	ctx := withForgeReadScope(context.Background(), forgeReadKindVerification, true, platformTokenSource)
	if _, err := h.forge.BranchCommit(ctx, forgeID123, "main", ""); err == nil {
		t.Fatal("a 5xx read succeeded")
	}
	if got := h.observer.count(forgeReadFailureServerError); got != 1 {
		t.Fatalf("server_error facts = %d, want 1", got)
	}
	h.limits.mu.Lock()
	h.limits.classes = map[string]*rateLimitBackoff{rateLimitClassCore: {until: h.now.Add(time.Hour)}}
	h.limits.mu.Unlock()
	before := len(h.observer.facts)
	if _, err := h.forge.BranchCommit(ctx, forgeID123, "main", ""); !isCoreRateLimited(err) {
		t.Fatalf("err = %v, want the backoff", err)
	}
	if len(h.observer.facts) != before {
		t.Errorf("facts = %v, want no fact for a read the backoff stopped", h.observer.facts[before:])
	}
}

// classifyForgeError gives each cause of a failed read.
func TestClassifyForgeError(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&forgeError{Status: http.StatusForbidden, RateLimited: true}, forgeReadFailureRateLimited},
		{&forgeError{Status: http.StatusBadGateway}, forgeReadFailureServerError},
		{&forgeError{err: context.DeadlineExceeded, msg: "timeout"}, forgeReadFailureTimeout},
		{context.DeadlineExceeded, forgeReadFailureTimeout},
		{&forgeError{Status: http.StatusNotFound}, forgeReadFailureInvalidResponse},
		{errors.New("decode response: bad json"), forgeReadFailureInvalidResponse},
	} {
		if got := classifyForgeError(tc.err); got != tc.want {
			t.Errorf("classifyForgeError(%v) = %s, want %s", tc.err, got, tc.want)
		}
	}
}

// An update event that changes only the check fields causes no forge read, no
// import, and no report; a change of another field still leads to a pass.
// Verifies: CTRL-CORE-06.33
func TestCheckTimeEventCausesNoForgeRead(t *testing.T) {
	h := newVerifyHarness(t)
	h.publicRepo(commitC1)
	rp := h.registration("r1", verificationStateVerified, importSourceVerifiedCommit, true)
	if err := h.r.Handle(context.Background(), watcher.Event[*pb.Repository]{Type: watcher.EventCreated, Resource: rp}); err != nil {
		t.Fatalf("Handle create: %v", err)
	}
	reads, reports, upserts := len(h.forge.callLog()), len(h.api.reports), len(h.writer.upserts)
	if reads == 0 {
		t.Fatal("the create event made no forge read")
	}

	checked := proto.Clone(rp).(*pb.Repository)
	checked.LastCheckedAt = timestamppb.New(h.now)
	checked.LastCheckReason = "Observed"
	checked.LastCheckMessage = "The last check read the repository."
	checked.VerificationRequestAnsweredAt = timestamppb.New(h.now)
	checked.Metadata.UpdatedAt = timestamppb.New(h.now)
	h.api.held["r1"] = checked
	if err := h.r.Handle(context.Background(), watcher.Event[*pb.Repository]{Type: watcher.EventUpdated, Resource: checked}); err != nil {
		t.Fatalf("Handle update: %v", err)
	}
	if n := len(h.forge.callLog()); n != reads || len(h.api.reports) != reports || len(h.writer.upserts) != upserts {
		t.Fatalf("reads %d (was %d) reports %d (was %d) upserts %d (was %d), want none for a check-time event",
			n, reads, len(h.api.reports), reports, len(h.writer.upserts), upserts)
	}

	renamed := proto.Clone(checked).(*pb.Repository)
	renamed.ImportPath = proto.String("deploy")
	h.api.held["r1"] = renamed
	if err := h.r.Handle(context.Background(), watcher.Event[*pb.Repository]{Type: watcher.EventUpdated, Resource: renamed}); err != nil {
		t.Fatalf("Handle update: %v", err)
	}
	if n := len(h.forge.callLog()); n == reads {
		t.Error("a change of import_path made no forge read")
	}
}

// The platform token file is read at each pass: a rotated token takes effect
// with no restart, and an unreadable file gives no platform credential and one
// WARN line each 10 minutes that names the setting and contains no token.
// Verifies: CTRL-CORE-06.32
func TestCredentialResolver_ReReadsPlatformTokenFile(t *testing.T) {
	logs := captureLogs(t)
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte(rejectedToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	r := NewSecretStoreCredentialResolverWithGitHubApp(nil, nil, "", nil, "").WithPlatformTokenFile(path)
	r.now = func() time.Time { return now }
	repo := &pb.Repository{Metadata: &pb.ObjectReference{Id: "r1"}}
	if got, err := r.Resolve(context.Background(), repo); err != nil || got != rejectedToken {
		t.Fatalf("Resolve = %q, %v, want the file token", got, err)
	}
	if err := os.WriteFile(path, []byte(acceptedToken), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.Resolve(context.Background(), repo); got != acceptedToken {
		t.Fatalf("Resolve after rotation = %q, want the new token", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if got, err := r.Resolve(context.Background(), repo); err != nil || got != "" {
			t.Fatalf("Resolve with no file = %q, %v, want no credential", got, err)
		}
	}
	if n := strings.Count(logs.String(), "level=WARN"); n != 1 {
		t.Errorf("WARN lines = %d, want one", n)
	}
	if !strings.Contains(logs.String(), platformTokenSource) || strings.Contains(logs.String(), acceptedToken) {
		t.Errorf("logs = %s, want the setting named and no token", logs.String())
	}
	now = now.Add(10 * time.Minute)
	_, _ = r.Resolve(context.Background(), repo)
	if n := strings.Count(logs.String(), "level=WARN"); n != 2 {
		t.Errorf("WARN lines after 10 minutes = %d, want 2", n)
	}
}

// An import read whose response arrives without the fields that the read needs
// is a failed read: it is counted once as invalid_response with the kind
// import. An import error with no forge response is no failed read.
// Verifies: CTRL-CORE-06
func TestForgeReadHealth_CountsInvalidImportResponse(t *testing.T) {
	h := newHTTPHarness(t, "", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/commits/main"):
			// An empty head revision.
		default:
			_, _ = fmt.Fprint(w, `{not json`)
		}
	})
	ctx := context.Background()
	rp := pendingRepo("r1")
	fetcher := h.r.fetcher.(*GitHubSubtreeFetcher)
	if _, err := fetcher.HeadRevision(ctx, rp, ""); err == nil {
		t.Fatal("an empty head revision was accepted")
	} else {
		h.r.countImportReadFailure(ctx, err, "")
	}
	if _, _, err := fetcher.Fetch(ctx, rp, ""); err == nil {
		t.Fatal("a body that is not JSON was accepted")
	} else if got := classifyForgeError(err); got != forgeReadFailureInvalidResponse {
		t.Fatalf("classifyForgeError = %s, want %s", got, forgeReadFailureInvalidResponse)
	} else {
		h.r.countImportReadFailure(ctx, err, "")
	}
	h.r.countImportReadFailure(ctx, errors.New("no files found under import path"), "")
	want := []string{"import INVALID_RESPONSE", "import INVALID_RESPONSE"}
	if fmt.Sprint(h.observer.facts) != fmt.Sprint(want) {
		t.Errorf("facts = %v, want %v", h.observer.facts, want)
	}
}

// The state of a credential that the forge has not rejected for two hours is
// dropped, so replaced installation tokens do not accumulate.
func TestCredentialState_DropsStaleCredentials(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	limits := NewForgeRateLimits(func() time.Time { return now })
	scope := forgeReadScope{kind: forgeReadKindImport}
	limits.credentialRejected(context.Background(), "token-1", scope)
	now = now.Add(credentialStateTTL)
	limits.credentialRejected(context.Background(), "token-2", scope)
	if limits.credentialIsRejected("token-1") {
		t.Error("the state of a credential last rejected two hours ago was kept")
	}
	if !limits.credentialIsRejected("token-2") {
		t.Error("the state of the credential rejected now was dropped")
	}
	limits.health.mu.Lock()
	n := len(limits.health.credentials)
	limits.health.mu.Unlock()
	if n != 1 {
		t.Errorf("credential states = %d, want 1", n)
	}
}
