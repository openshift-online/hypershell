package reconciler

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"sigs.k8s.io/kustomize/kyaml/filesys"
)

// Tests of the verification pass of the RepositoryReconciler
// (control-plane.spec.md CTRL-CORE-06, "Verification reads", "Pull request
// search", "Forge rate limits", "Verification requests", and "Tests"). They use
// a fake forge and a fake API server whose response to each report is the
// outcome the test names.

const (
	forgeID123 = "123"
	commitC1   = "1111111111111111111111111111111111111111"
	commitC2   = "2222222222222222222222222222222222222222"
	prHead42   = "4242424242424242424242424242424242424242"
)

// ---- fake forge ----

// fakeForge serves the reads of RepositoryForge from maps and records each read
// in order. Like the GitHub forge it sends no read of a class in backoff, and a
// read named in rateLimit answers with a rate limit that starts the backoff.
type fakeForge struct {
	mu sync.Mutex

	byID   map[string]forgeRepository
	byPath map[string]forgeRepository
	// idStatus answers a read by ID with this HTTP status (404, 451, 500).
	idStatus map[string]int
	// commitStatus, when set, answers every default-branch commit read with
	// this HTTP status.
	commitStatus int
	// branches maps "<id>/<branch>" to the head commit; nextBranch, when set,
	// is the commit the branch reaches after the first read.
	branches map[string]string
	// files maps "<id>@<sha>" to the registration file; tooLarge lists those
	// above 64 KiB.
	files    map[string][]byte
	tooLarge map[string]bool
	// trees maps "<id>@<sha>" to the `.hypershell` root.
	trees map[string]filesys.FileSystem

	search    map[string][]int64 // full_name -> results
	searchErr error
	prs       map[int64]forgePullRequest
	prFiles   map[int64][]forgePullRequestFile

	// rateLimit names reads ("repository", "commit", "file", "subtree",
	// "search", "pull") that answer with a rate limit of their class, with
	// X-RateLimit-Reset at resetAt.
	rateLimit map[string]bool
	resetAt   time.Time
	limits    *ForgeRateLimits

	calls []string
}

func newFakeForge(limits *ForgeRateLimits) *fakeForge {
	return &fakeForge{
		byID:      map[string]forgeRepository{},
		byPath:    map[string]forgeRepository{},
		idStatus:  map[string]int{},
		branches:  map[string]string{},
		files:     map[string][]byte{},
		tooLarge:  map[string]bool{},
		trees:     map[string]filesys.FileSystem{},
		search:    map[string][]int64{},
		prs:       map[int64]forgePullRequest{},
		prFiles:   map[int64][]forgePullRequestFile{},
		rateLimit: map[string]bool{},
		limits:    limits,
	}
}

// read records one read and answers a backoff or a configured rate limit.
func (f *fakeForge) read(ctx context.Context, kind, call string) error {
	class := rateLimitClassCore
	if kind == "search" {
		class = rateLimitClassSearch
	}
	if until, blocked := f.limits.blocked(class); blocked {
		return &forgeError{Class: class, RateLimited: true, Until: until, msg: "no request sent during the backoff"}
	}
	f.mu.Lock()
	f.calls = append(f.calls, call)
	limited := f.rateLimit[kind]
	f.mu.Unlock()
	if !limited {
		return nil
	}
	resp := &http.Response{StatusCode: http.StatusForbidden, Header: http.Header{}}
	resp.Header.Set("X-RateLimit-Resource", class)
	resp.Header.Set("X-RateLimit-Remaining", "0")
	resp.Header.Set("X-RateLimit-Reset", fmt.Sprint(f.resetAt.Unix()))
	_, _, until := f.limits.observe(ctx, class, resp)
	return &forgeError{Status: http.StatusForbidden, Class: class, RateLimited: true, Until: until, msg: "rate limited"}
}

func (f *fakeForge) callLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func (f *fakeForge) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = nil
}

func (f *fakeForge) RepositoryByID(ctx context.Context, forgeID, _ string) (forgeRepository, error) {
	if err := f.read(ctx, "repository", "GET /repositories/"+forgeID); err != nil {
		return forgeRepository{}, err
	}
	if s := f.idStatus[forgeID]; s != 0 {
		return forgeRepository{}, &forgeError{Status: s, msg: fmt.Sprintf("status %d", s)}
	}
	r, ok := f.byID[forgeID]
	if !ok {
		return forgeRepository{}, &forgeError{Status: http.StatusNotFound, msg: "not found"}
	}
	return r, nil
}

func (f *fakeForge) RepositoryByPath(ctx context.Context, owner, name, _ string) (forgeRepository, error) {
	if err := f.read(ctx, "repository", "GET /repos/"+owner+"/"+name); err != nil {
		return forgeRepository{}, err
	}
	r, ok := f.byPath[owner+"/"+name]
	if !ok {
		return forgeRepository{}, &forgeError{Status: http.StatusNotFound, msg: "not found"}
	}
	return r, nil
}

func (f *fakeForge) BranchCommit(ctx context.Context, forgeID, branch, _ string) (string, error) {
	if err := f.read(ctx, "commit", "GET /repositories/"+forgeID+"/commits/"+branch); err != nil {
		return "", err
	}
	if f.commitStatus != 0 {
		return "", &forgeError{Status: f.commitStatus, msg: fmt.Sprintf("status %d", f.commitStatus)}
	}
	sha, ok := f.branches[forgeID+"/"+branch]
	if !ok {
		return "", &forgeError{Status: http.StatusNotFound, msg: "no branch"}
	}
	return sha, nil
}

func (f *fakeForge) RegistrationFile(ctx context.Context, forgeID, sha, _ string, _ bool) ([]byte, error) {
	if err := f.read(ctx, "file", "GET /repositories/"+forgeID+"/contents/"+registrationFilePath+"?ref="+sha); err != nil {
		return nil, err
	}
	key := forgeID + "@" + sha
	if f.tooLarge[key] {
		return nil, errRegistrationFileTooLarge
	}
	file, ok := f.files[key]
	if !ok {
		return nil, nil
	}
	return file, nil
}

func (f *fakeForge) SubtreeAt(ctx context.Context, forgeID, sha, _ string) (filesys.FileSystem, string, error) {
	if err := f.read(ctx, "subtree", "GET /repositories/"+forgeID+"/git/trees/"+sha); err != nil {
		return nil, "", err
	}
	tree, ok := f.trees[forgeID+"@"+sha]
	if !ok {
		return nil, "", fmt.Errorf("no .hypershell root at %s", sha)
	}
	return tree, "/", nil
}

func (f *fakeForge) SearchPullRequests(ctx context.Context, challengeID, fullName, _ string) ([]int64, error) {
	if err := f.read(ctx, "search", fmt.Sprintf("GET /search/issues?q=%q is:pr is:open repo:%s", challengeID, fullName)); err != nil {
		return nil, err
	}
	if f.searchErr != nil {
		return nil, f.searchErr
	}
	return f.search[fullName], nil
}

func (f *fakeForge) PullRequest(ctx context.Context, forgeID string, number int64, _ string) (forgePullRequest, bool, error) {
	if err := f.read(ctx, "pull", fmt.Sprintf("GET /repositories/%s/pulls/%d", forgeID, number)); err != nil {
		return forgePullRequest{}, false, err
	}
	pr, ok := f.prs[number]
	return pr, ok, nil
}

func (f *fakeForge) PullRequestFiles(ctx context.Context, forgeID string, number int64, _ string) ([]forgePullRequestFile, error) {
	if err := f.read(ctx, "pull", fmt.Sprintf("GET /repositories/%s/pulls/%d/files", forgeID, number)); err != nil {
		return nil, err
	}
	return f.prFiles[number], nil
}

// ---- fake API server ----

// outcome is the Repository that the fake API server returns for a report: it
// starts from the Repository the reconciler holds and applies the fields the
// test names.
type outcome func(held *pb.Repository, req *pb.ReportRepositoryObservationRequest) (*pb.Repository, error)

// keepState answers each report with the held Repository, at the reported
// commit when it is Verified, and records the reported forge identity.
func keepState(held *pb.Repository, req *pb.ReportRepositoryObservationRequest) (*pb.Repository, error) {
	out := withReportedIdentity(held, req)
	if out.GetVerificationState() == verificationStateVerified && req.GetCommitSha() != "" {
		out.VerifiedCommitSha = req.GetCommitSha()
	}
	return out, nil
}

// withReportedIdentity is the held Repository with the reported forge identity.
func withReportedIdentity(held *pb.Repository, req *pb.ReportRepositoryObservationRequest) *pb.Repository {
	out := proto.Clone(held).(*pb.Repository)
	if req.GetResult() == pb.RepositoryObservationResult_REPOSITORY_OBSERVATION_RESULT_FOUND {
		out.ForgeRepositoryId = req.GetForgeRepositoryId()
		out.ForgeOwnerId = req.GetForgeOwnerId()
		out.ForgeFullName = req.GetForgeFullName()
		out.ForgeDefaultBranch = req.GetForgeDefaultBranch()
	}
	return out
}

// answer returns an outcome that sets the state, import_source, and
// import_allowed of the response (and the verified commit when Verified).
func answer(state, source string, allowed bool) outcome {
	return func(held *pb.Repository, req *pb.ReportRepositoryObservationRequest) (*pb.Repository, error) {
		out := withReportedIdentity(held, req)
		out.VerificationState = state
		out.ImportSource = source
		out.ImportAllowed = allowed
		if state == verificationStateVerified {
			out.VerifiedCommitSha = req.GetCommitSha()
		}
		return out, nil
	}
}

func refuse(code codes.Code) outcome {
	return func(*pb.Repository, *pb.ReportRepositoryObservationRequest) (*pb.Repository, error) {
		return nil, status.Error(code, "refused")
	}
}

// reportingRepoClient is a fakeRepoClient that also serves
// ReportRepositoryObservation from per-Repository outcomes.
type reportingRepoClient struct {
	fakeRepoClient
	mu       sync.Mutex
	held     map[string]*pb.Repository
	outcomes map[string]outcome
	reports  []*pb.ReportRepositoryObservationRequest
	order    *[]string
}

func (c *reportingRepoClient) ReportRepositoryObservation(ctx context.Context, in *pb.ReportRepositoryObservationRequest, _ ...grpc.CallOption) (*pb.ReportRepositoryObservationResponse, error) {
	c.mu.Lock()
	c.reports = append(c.reports, in)
	held := c.held[in.GetId()]
	fn := c.outcomes[in.GetId()]
	if c.order != nil {
		*c.order = append(*c.order, "report")
	}
	c.mu.Unlock()
	if fn == nil {
		fn = keepState
	}
	out, err := fn(held, in)
	if err != nil {
		return nil, err
	}
	return &pb.ReportRepositoryObservationResponse{Repository: out}, nil
}

func (c *reportingRepoClient) reportsFor(id string) []*pb.ReportRepositoryObservationRequest {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []*pb.ReportRepositoryObservationRequest
	for _, r := range c.reports {
		if r.GetId() == id {
			out = append(out, r)
		}
	}
	return out
}

// ---- recording writer and fetcher ----

// commitWriter is a fakeImportWriter that records the import commit of each
// upsert.
type commitWriter struct {
	*fakeImportWriter
	commits []string
	order   *[]string
}

func (w *commitWriter) UpsertAll(ctx context.Context, repoID string, desired []RenderedResource, cache *citrustPassCache) []error {
	for range desired {
		w.commits = append(w.commits, importCommitFrom(ctx))
	}
	return w.fakeImportWriter.UpsertAll(ctx, repoID, desired, cache)
}

// orderedFetcher is the legacy fetcher; it records each read in order.
type orderedFetcher struct {
	fakeFetcher
	order *[]string
	err   error
}

func (f *orderedFetcher) Fetch(ctx context.Context, repo *pb.Repository, token string) (filesys.FileSystem, string, error) {
	if f.order != nil {
		*f.order = append(*f.order, "legacy import")
	}
	if f.err != nil {
		f.calls = append(f.calls, token)
		return nil, "", f.err
	}
	return f.fakeFetcher.Fetch(ctx, repo, token)
}

// ---- harness ----

type verifyHarness struct {
	t       *testing.T
	now     time.Time
	limits  *ForgeRateLimits
	forge   *fakeForge
	api     *reportingRepoClient
	fetcher *orderedFetcher
	writer  *commitWriter
	r       *RepositoryReconciler
	order   []string
}

func newVerifyHarness(t *testing.T) *verifyHarness {
	t.Helper()
	h := &verifyHarness{t: t, now: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}
	clock := func() time.Time { return h.now }
	h.limits = NewForgeRateLimits(clock)
	h.forge = newFakeForge(h.limits)
	h.forge.resetAt = h.now.Add(20 * time.Minute)
	h.api = &reportingRepoClient{held: map[string]*pb.Repository{}, outcomes: map[string]outcome{}, order: &h.order}
	h.fetcher = &orderedFetcher{fakeFetcher: fakeFetcher{fsys: gatewayFS(t, "legacy-gw"), root: "/"}, order: &h.order}
	h.writer = &commitWriter{fakeImportWriter: newFakeImportWriter(), order: &h.order}
	h.r = NewRepositoryReconciler(h.api, &fakeResolver{}, h.fetcher, h.writer, 0).
		WithVerification(h.forge, h.limits).withClock(clock)
	return h
}

// gatewayFS is a `.hypershell` root that declares one SandboxTemplate.
func gatewayFS(t *testing.T, name string) filesys.FileSystem {
	return inMemFS(t, map[string]string{
		"/kustomization.yaml": "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - r.yaml\n",
		"/r.yaml":             "apiVersion: hypershell.redhat.io/v1\nkind: SandboxTemplate\nmetadata:\n  name: " + name + "\nspec:\n  image: img:v1\n",
	})
}

// publicRepo registers the public repository 123 (acme/app) with default
// branch main at commit, a registration file, and a `.hypershell` root.
func (h *verifyHarness) publicRepo(commit string) {
	h.forge.byID[forgeID123] = forgeRepository{Public: true, ID: forgeID123, OwnerID: "77", FullName: "acme/app", DefaultBranch: "main"}
	h.forge.byPath["acme/app"] = h.forge.byID[forgeID123]
	h.moveBranch(commit, "verified-gw")
}

// moveBranch moves main of 123 to commit, with a registration file and a
// `.hypershell` root that declares name.
func (h *verifyHarness) moveBranch(commit, name string) {
	h.forge.branches[forgeID123+"/main"] = commit
	h.forge.files[forgeID123+"@"+commit] = []byte("entries:\n- instance_url: https://hs.example.com\n")
	h.forge.trees[forgeID123+"@"+commit] = gatewayFS(h.t, name)
}

// registration returns a Repository of acme/app with the forge identity 123.
func (h *verifyHarness) registration(id, state, source string, allowed bool) *pb.Repository {
	rp := &pb.Repository{
		Metadata:           &pb.ObjectReference{Id: id},
		Name:               "repo-" + id,
		Url:                "https://github.com/acme/app",
		DefaultBranch:      proto.String("main"),
		ImportPath:         proto.String(".hypershell"),
		InstanceUrl:        "https://hs.example.com",
		ChallengeId:        "hsreg-" + id,
		VerificationState:  state,
		ImportSource:       source,
		ImportAllowed:      allowed,
		ForgeRepositoryId:  forgeID123,
		ForgeOwnerId:       "77",
		ForgeFullName:      "acme/app",
		ForgeDefaultBranch: "main",
	}
	if state == verificationStateVerified {
		rp.VerifiedCommitSha = commitC1
	}
	h.api.held[id] = rp
	return rp
}

func (h *verifyHarness) pass(rp *pb.Repository, opts passOptions) {
	h.t.Helper()
	h.api.held[rp.GetMetadata().GetId()] = rp
	if err := h.r.reconcileRepository(context.Background(), rp, opts); err != nil {
		h.t.Fatalf("reconcileRepository: %v", err)
	}
}

func (h *verifyHarness) upserted() []string {
	var names []string
	for _, u := range h.writer.upserts {
		names = append(names, u.Name)
	}
	return names
}

func (h *verifyHarness) treeReads() []string {
	var out []string
	for _, c := range h.forge.callLog() {
		if strings.Contains(c, "/git/trees/") {
			out = append(out, c)
		}
	}
	return out
}

func (h *verifyHarness) searches() int {
	n := 0
	for _, c := range h.forge.callLog() {
		if strings.HasPrefix(c, "GET /search/") {
			n++
		}
	}
	return n
}

// ---- the table test ----

// One verification pass for each state and each import_source checks the
// forge reads, the report fields, and the import decision. The fake API server
// keeps the state and import_source, and allows the import for verified_commit
// and legacy.
// Verifies: CTRL-CORE-06.14, CTRL-CORE-06.19, CTRL-CORE-06.16
func TestVerificationPass_StateAndImportSourceTable(t *testing.T) {
	states := []string{verificationStatePending, verificationStateVerified, verificationStateUnverified,
		verificationStateSuperseded, verificationStateExpired}
	sources := []string{importSourceVerifiedCommit, importSourceLegacy, "none"}
	for _, state := range states {
		for _, source := range sources {
			t.Run(state+"/"+source, func(t *testing.T) {
				h := newVerifyHarness(t)
				h.publicRepo(commitC2)
				rp := h.registration("r1", state, source, source != "none")
				h.pass(rp, passOptions{force: true, verify: true})

				closed := state == verificationStateSuperseded || state == verificationStateExpired
				reports := h.api.reportsFor("r1")
				if closed {
					if calls := h.forge.callLog(); len(calls) != 0 {
						t.Fatalf("forge reads = %v, want none for a closed registration", calls)
					}
					if len(reports) != 0 || len(h.fetcher.calls) != 0 || len(h.writer.upserts) != 0 {
						t.Fatalf("reports %d, legacy reads %d, upserts %v, want none", len(reports), len(h.fetcher.calls), h.upserted())
					}
					return
				}

				// The reads address the repository by its ID and read one commit.
				for _, c := range h.forge.callLog() {
					if strings.Contains(c, "/repos/") {
						t.Errorf("read %q by path, want every read by repository ID", c)
					}
					if strings.Contains(c, "ref=") && !strings.HasSuffix(c, "ref="+commitC2) {
						t.Errorf("read %q, want the registration file at the default-branch commit only", c)
					}
				}
				if len(reports) != 1 {
					t.Fatalf("reports = %d, want 1", len(reports))
				}
				got := reports[0]
				if got.GetResult() != pb.RepositoryObservationResult_REPOSITORY_OBSERVATION_RESULT_FOUND ||
					got.GetCommitSha() != commitC2 || got.GetForgeRepositoryId() != forgeID123 ||
					got.GetForgeOwnerId() != "77" || got.GetForgeFullName() != "acme/app" ||
					got.GetForgeDefaultBranch() != "main" || len(got.GetRegistrationFile()) == 0 {
					t.Errorf("report = %v, want FOUND at %s with the forge identity and the file", got, commitC2)
				}
				wantSearch := pb.RepositoryPullRequestSearch_REPOSITORY_PULL_REQUEST_SEARCH_DONE
				if state == verificationStateVerified {
					wantSearch = pb.RepositoryPullRequestSearch_REPOSITORY_PULL_REQUEST_SEARCH_SKIPPED
				}
				if got.GetPullRequestSearch() != wantSearch {
					t.Errorf("pull_request_search = %v, want %v", got.GetPullRequestSearch(), wantSearch)
				}
				if (h.searches() == 0) == (state != verificationStateVerified) {
					t.Errorf("search reads = %d for %s", h.searches(), state)
				}

				switch {
				case source == importSourceVerifiedCommit && state == verificationStateVerified:
					if trees := h.treeReads(); len(trees) != 1 || !strings.HasSuffix(trees[0], "/repositories/123/git/trees/"+commitC2) {
						t.Errorf("tree reads = %v, want the .hypershell root of 123 at %s", trees, commitC2)
					}
					if !slices.Equal(h.upserted(), []string{"verified-gw"}) || !slices.Equal(h.writer.commits, []string{commitC2}) {
						t.Errorf("upserts %v at %v, want verified-gw at %s", h.upserted(), h.writer.commits, commitC2)
					}
					if len(h.fetcher.calls) != 0 {
						t.Errorf("legacy reads = %d, want none for verified_commit", len(h.fetcher.calls))
					}
				case source == importSourceLegacy:
					if len(h.fetcher.calls) != 1 || !slices.Equal(h.upserted(), []string{"legacy-gw"}) {
						t.Errorf("legacy reads %d, upserts %v, want the legacy subtree imported", len(h.fetcher.calls), h.upserted())
					}
					if len(h.treeReads()) != 0 {
						t.Errorf("tree reads = %v, want none for legacy", h.treeReads())
					}
				default:
					// verified_commit while not Verified, and none: nothing imported.
					if len(h.writer.upserts) != 0 || len(h.writer.deletes) != 0 {
						t.Errorf("upserts %v deletes %v, want no write", h.upserted(), h.writer.deletes)
					}
				}
			})
		}
	}
}

// ---- cases of the "Tests" list ----

// A squatter's Pending registration of the same repository does not block the
// real one: each is read and reported, the squatter imports nothing, and the
// real registration imports at its verified commit.
// Verifies: PLAT-DATA-38.03
func TestVerificationPass_SquatterDoesNotBlockRealRegistration(t *testing.T) {
	h := newVerifyHarness(t)
	h.publicRepo(commitC2)
	squatter := h.registration("squat", verificationStatePending, "none", false)
	real := h.registration("real", verificationStateVerified, importSourceVerifiedCommit, true)
	h.pass(squatter, passOptions{force: true, verify: true})
	h.pass(real, passOptions{force: true, verify: true})

	if len(h.api.reportsFor("squat")) != 1 || len(h.api.reportsFor("real")) != 1 {
		t.Fatalf("reports squat %d real %d, want one each", len(h.api.reportsFor("squat")), len(h.api.reportsFor("real")))
	}
	if len(h.writer.owned["squat"]) != 0 {
		t.Errorf("squatter owns %v, want nothing", h.writer.owned["squat"])
	}
	if _, ok := h.writer.owned["real"][ResourceRef{Kind: "SandboxTemplate", Name: "verified-gw"}]; !ok {
		t.Errorf("real owns %v, want verified-gw", h.writer.owned["real"])
	}
}

// The control plane does not match the entries of a registration file: a file
// for another instance, and an entry with the wrong repository_id, are sent
// as read, and the import follows the API server's answer (Unverified, so
// nothing is imported).
// Verifies: PLAT-DATA-39.01, PLAT-DATA-39.02
func TestVerificationPass_FileIsReportedUnmatched(t *testing.T) {
	for name, file := range map[string]string{
		"another instance":    "entries:\n- instance_url: https://other.example.com\n  repository_id: r1\n",
		"wrong repository_id": "entries:\n- instance_url: https://hs.example.com\n  repository_id: someone-else\n",
	} {
		t.Run(name, func(t *testing.T) {
			h := newVerifyHarness(t)
			h.publicRepo(commitC2)
			h.forge.files[forgeID123+"@"+commitC2] = []byte(file)
			rp := h.registration("r1", verificationStatePending, "none", false)
			h.api.outcomes["r1"] = answer(verificationStateUnverified, "none", false)
			h.pass(rp, passOptions{force: true, verify: true})

			reports := h.api.reportsFor("r1")
			if len(reports) != 1 || string(reports[0].GetRegistrationFile()) != file {
				t.Fatalf("reports = %v, want the file sent byte for byte", reports)
			}
			if len(h.writer.upserts) != 0 || len(h.treeReads()) != 0 {
				t.Errorf("upserts %v tree reads %v, want none", h.upserted(), h.treeReads())
			}
		})
	}
}

// A file on a branch other than the forge default branch is never read: the
// pass reads the file at the default-branch commit only, where it is absent.
// Verifies: PLAT-DATA-40.01
func TestVerificationPass_FileOnOtherBranchIsNotRead(t *testing.T) {
	h := newVerifyHarness(t)
	h.publicRepo(commitC1)
	delete(h.forge.files, forgeID123+"@"+commitC1)
	h.forge.branches[forgeID123+"/feature"] = commitC2
	h.forge.files[forgeID123+"@"+commitC2] = []byte("entries: []\n")
	rp := h.registration("r1", verificationStatePending, "none", false)
	h.pass(rp, passOptions{force: true, verify: true})

	reports := h.api.reportsFor("r1")
	if len(reports) != 1 || reports[0].GetCommitSha() != commitC1 || reports[0].RegistrationFile != nil {
		t.Fatalf("report = %v, want commit %s with no registration file", reports, commitC1)
	}
	for _, c := range h.forge.callLog() {
		if strings.Contains(c, "feature") || strings.Contains(c, commitC2) {
			t.Errorf("read %q, want no read of another branch", c)
		}
	}
}

// A registration file above 64 KiB is sent as present and empty, never
// truncated, so the API server reports InvalidRegistrationFile.
// Verifies: CTRL-CORE-06.28
func TestVerificationPass_OversizedFileIsSentEmpty(t *testing.T) {
	h := newVerifyHarness(t)
	h.publicRepo(commitC1)
	h.forge.tooLarge[forgeID123+"@"+commitC1] = true
	rp := h.registration("r1", verificationStatePending, "none", false)
	h.pass(rp, passOptions{force: true, verify: true})

	reports := h.api.reportsFor("r1")
	if len(reports) != 1 || reports[0].RegistrationFile == nil || len(reports[0].RegistrationFile) != 0 {
		t.Fatalf("report = %v, want a present, empty registration_file", reports)
	}
}

// A removed proof stops the import at that commit: C2 removes the entry and
// adds a resource, the response shows Unverified with import_allowed false,
// and nothing is imported from C2 and nothing that C1 imported is pruned. A
// later status event imports nothing while Unverified.
// Verifies: CTRL-CORE-06.15
func TestVerificationPass_RemovedProofStopsImport(t *testing.T) {
	h := newVerifyHarness(t)
	h.publicRepo(commitC1)
	rp := h.registration("r1", verificationStateVerified, importSourceVerifiedCommit, true)
	h.pass(rp, passOptions{force: true, verify: true})
	if !slices.Equal(h.upserted(), []string{"verified-gw"}) {
		t.Fatalf("first pass upserts = %v, want verified-gw at C1", h.upserted())
	}

	// C2 removes the entry and changes `.hypershell` in the same commit.
	h.moveBranch(commitC2, "added-at-c2")
	delete(h.forge.files, forgeID123+"@"+commitC2)
	h.api.outcomes["r1"] = answer(verificationStateUnverified, importSourceVerifiedCommit, false)
	h.forge.reset()
	h.writer.upserts = nil
	h.pass(rp, passOptions{verify: true})

	if len(h.writer.upserts) != 0 || len(h.writer.deletes) != 0 {
		t.Fatalf("upserts %v deletes %v, want no write after the proof was removed", h.upserted(), h.writer.deletes)
	}
	if _, ok := h.writer.owned["r1"][ResourceRef{Kind: "SandboxTemplate", Name: "verified-gw"}]; !ok {
		t.Error("the resource imported at C1 was pruned")
	}
	for _, c := range h.treeReads() {
		if strings.Contains(c, commitC2) {
			t.Errorf("read %q, want no import read at C2", c)
		}
	}

	// A later status event of the Unverified Repository imports nothing.
	unverified := proto.Clone(rp).(*pb.Repository)
	unverified.VerificationState = verificationStateUnverified
	unverified.ImportAllowed = false
	unverified.Status = proto.String("changed")
	if err := h.r.Handle(context.Background(), watcher.Event[*pb.Repository]{Type: watcher.EventUpdated, Resource: unverified}); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if len(h.writer.upserts) != 0 || len(h.writer.deletes) != 0 {
		t.Errorf("status event wrote upserts %v deletes %v, want none", h.upserted(), h.writer.deletes)
	}
}

// The response that keeps the Repository Verified at an earlier commit does
// not allow the import of the reported commit.
// Verifies: CTRL-CORE-06.14
func TestVerificationPass_ImportsOnlyTheVerifiedReportedCommit(t *testing.T) {
	h := newVerifyHarness(t)
	h.publicRepo(commitC2)
	rp := h.registration("r1", verificationStateVerified, importSourceVerifiedCommit, true)
	h.api.outcomes["r1"] = func(held *pb.Repository, req *pb.ReportRepositoryObservationRequest) (*pb.Repository, error) {
		out, _ := keepState(held, req)
		out.VerifiedCommitSha = commitC1
		return out, nil
	}
	h.pass(rp, passOptions{force: true, verify: true})
	if len(h.writer.upserts) != 0 || len(h.treeReads()) != 0 {
		t.Fatalf("upserts %v tree reads %v, want no import of an unverified commit", h.upserted(), h.treeReads())
	}
}

// A fork pull request that adds the registration file is reported as a
// candidate, read through the base repository's ID, and does not verify: the
// API server keeps the Repository Pending, and nothing is imported.
// Verifies: PLAT-DATA-40.02, CTRL-CORE-06.16
func TestVerificationPass_ForkPullRequestIsACandidate(t *testing.T) {
	h := newVerifyHarness(t)
	h.publicRepo(commitC1)
	delete(h.forge.files, forgeID123+"@"+commitC1)
	h.forge.search["acme/app"] = []int64{42}
	h.forge.prs[42] = forgePullRequest{Number: 42, State: "open", Title: "Register hsreg-r1", Author: "forker", HeadSHA: prHead42, BaseRepoID: forgeID123}
	h.forge.prFiles[42] = []forgePullRequestFile{{Filename: registrationFilePath, Status: "added"}}
	h.forge.files[forgeID123+"@"+prHead42] = []byte("entries:\n- repository_id: r1\n")
	rp := h.registration("r1", verificationStatePending, "none", false)
	h.pass(rp, passOptions{force: true, verify: true})

	reports := h.api.reportsFor("r1")
	if len(reports) != 1 {
		t.Fatalf("reports = %d, want 1", len(reports))
	}
	got := reports[0]
	if got.GetPullRequestSearch() != pb.RepositoryPullRequestSearch_REPOSITORY_PULL_REQUEST_SEARCH_DONE || len(got.GetPullRequestCandidates()) != 1 {
		t.Fatalf("search %v candidates %v, want DONE with #42", got.GetPullRequestSearch(), got.GetPullRequestCandidates())
	}
	c := got.GetPullRequestCandidates()[0]
	if c.GetNumber() != 42 || c.GetTitle() != "Register hsreg-r1" || c.GetAuthor() != "forker" ||
		c.GetHeadCommitSha() != prHead42 || string(c.GetRegistrationFile()) != "entries:\n- repository_id: r1\n" {
		t.Errorf("candidate = %v, want #42 with its head commit and file", c)
	}
	wantCalls := []string{
		`GET /search/issues?q="hsreg-r1" is:pr is:open repo:acme/app`,
		"GET /repositories/123/pulls/42",
		"GET /repositories/123/pulls/42/files",
		"GET /repositories/123/contents/" + registrationFilePath + "?ref=" + prHead42,
	}
	for _, w := range wantCalls {
		if !slices.Contains(h.forge.callLog(), w) {
			t.Errorf("reads %v, want %q", h.forge.callLog(), w)
		}
	}
	if got.GetRegistrationFile() != nil {
		t.Error("the default branch has no file, want none reported")
	}
	if len(h.writer.upserts) != 0 {
		t.Errorf("upserts = %v, want none before the pull request is merged", h.upserted())
	}
}

// A decoy pull request is not reported: #50 mentions the challenge but changes
// only README.md, #7 adds the file but is closed, and #9 is a pull request of
// another repository. No registration file of them is read.
// Verifies: CTRL-CORE-06.25
func TestVerificationPass_DecoyPullRequestIsNotReported(t *testing.T) {
	h := newVerifyHarness(t)
	h.publicRepo(commitC1)
	h.forge.search["acme/app"] = []int64{50, 7, 9}
	h.forge.prs[50] = forgePullRequest{Number: 50, State: "open", Title: "hsreg-r1", HeadSHA: commitC2, BaseRepoID: forgeID123}
	h.forge.prFiles[50] = []forgePullRequestFile{{Filename: "README.md", Status: "modified"}}
	h.forge.prs[7] = forgePullRequest{Number: 7, State: "closed", HeadSHA: commitC2, BaseRepoID: forgeID123}
	h.forge.prFiles[7] = []forgePullRequestFile{{Filename: registrationFilePath, Status: "added"}}
	h.forge.prs[9] = forgePullRequest{Number: 9, State: "open", HeadSHA: commitC2, BaseRepoID: "555"}
	h.forge.prFiles[9] = []forgePullRequestFile{{Filename: registrationFilePath, Status: "added"}}
	rp := h.registration("r1", verificationStatePending, "none", false)
	h.pass(rp, passOptions{force: true, verify: true})

	got := h.api.reportsFor("r1")[0]
	if got.GetPullRequestSearch() != pb.RepositoryPullRequestSearch_REPOSITORY_PULL_REQUEST_SEARCH_DONE || len(got.GetPullRequestCandidates()) != 0 {
		t.Fatalf("search %v candidates %v, want DONE with none", got.GetPullRequestSearch(), got.GetPullRequestCandidates())
	}
	for _, c := range h.forge.callLog() {
		if strings.Contains(c, "ref="+commitC2) || strings.Contains(c, "pulls/7/files") || strings.Contains(c, "pulls/9/files") {
			t.Errorf("read %q, want no file read of a decoy", c)
		}
	}
}

// A forge rate limit leads to a backoff: the core 403 of R1 sends a READ_FAILED
// report of the repository read, the drift pass of R2 and its verification
// request 5 minutes later send no core read, and the request is answered by a
// READ_FAILED report with failed_read NONE. When the backoff ends the postponed
// passes run with the verification request's fresh search. A search-only rate
// limit still reports the commit with SKIPPED.
// Verifies: CTRL-CORE-06.24
func TestVerificationPass_RateLimitBackoff(t *testing.T) {
	h := newVerifyHarness(t)
	h.publicRepo(commitC1)
	r1 := h.registration("r1", verificationStatePending, "none", false)
	r2 := h.registration("r2", verificationStateVerified, importSourceVerifiedCommit, true)
	h.writer.owned["r2"] = map[ResourceRef]RenderedResource{{Kind: "SandboxTemplate", Name: "kept"}: {Kind: "SandboxTemplate", Name: "kept"}}

	h.forge.rateLimit["repository"] = true
	h.pass(r1, passOptions{verify: true})
	h.forge.rateLimit["repository"] = false
	if reports := h.api.reportsFor("r1"); len(reports) != 1 {
		t.Fatalf("reports = %v, want one READ_FAILED report of R1", reports)
	}
	wantReadFailed(t, h.api.reportsFor("r1")[0], pb.RepositoryReadFailure_REPOSITORY_READ_FAILURE_RATE_LIMITED, pb.RepositoryFailedRead_REPOSITORY_FAILED_READ_REPOSITORY)
	if until, blocked := h.limits.blocked(rateLimitClassCore); !blocked || !until.Equal(h.forge.resetAt.Truncate(time.Second)) {
		t.Fatalf("core backoff until %v (%v), want %v", until, blocked, h.forge.resetAt)
	}

	readsBefore := len(h.forge.callLog())
	h.pass(r2, passOptions{verify: true})
	h.now = h.now.Add(5 * time.Minute)
	requested := proto.Clone(r2).(*pb.Repository)
	requested.VerificationRequestedAt = timestamppb.New(h.now)
	h.api.held["r2"] = requested
	if err := h.r.Handle(context.Background(), watcher.Event[*pb.Repository]{Type: watcher.EventUpdated, Resource: requested}); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if n := len(h.forge.callLog()); n != readsBefore {
		t.Fatalf("reads %d (was %d), want no core read during the backoff", n, readsBefore)
	}
	r2reports := h.api.reportsFor("r2")
	if len(r2reports) == 0 {
		t.Fatal("no report of R2, want the verification request answered during the backoff")
	}
	answered := r2reports[len(r2reports)-1]
	wantReadFailed(t, answered, pb.RepositoryReadFailure_REPOSITORY_READ_FAILURE_RATE_LIMITED, pb.RepositoryFailedRead_REPOSITORY_FAILED_READ_NONE)
	if !answered.GetVerificationRequestedAt().AsTime().Equal(h.now) {
		t.Errorf("verification_requested_at = %v, want the request %v", answered.GetVerificationRequestedAt(), h.now)
	}
	reportsInBackoff := len(h.api.reports)
	if len(h.writer.upserts) != 0 || len(h.writer.deletes) != 0 {
		t.Fatalf("writes during the backoff: upserts %v deletes %v", h.upserted(), h.writer.deletes)
	}
	h.r.mu.Lock()
	postponed := len(h.r.postponed)
	r2pass := h.r.postponed["r2"]
	h.r.mu.Unlock()
	if postponed != 2 || !r2pass.opts.verify || !r2pass.opts.freshSearch || requestedAt(r2pass.repo) == "" {
		t.Fatalf("postponed = %d, r2 = %+v, want one pass each, r2 a verification request", postponed, r2pass.opts)
	}

	// The backoff has not ended: nothing runs.
	h.r.runPostponed(context.Background())
	if len(h.api.reports) != reportsInBackoff {
		t.Fatalf("reports = %d before the backoff ended, want %d", len(h.api.reports), reportsInBackoff)
	}

	h.now = h.forge.resetAt.Add(time.Second)
	r2Before := len(r2reports)
	h.r.runPostponed(context.Background())
	if len(h.api.reportsFor("r1")) != 2 || len(h.api.reportsFor("r2")) != r2Before+1 {
		t.Fatalf("reports r1 %d r2 %d, want the postponed passes to report once each", len(h.api.reportsFor("r1")), len(h.api.reportsFor("r2")))
	}
	for _, id := range []string{"r1", "r2"} {
		reports := h.api.reportsFor(id)
		if got := reports[len(reports)-1]; got.GetResult() != pb.RepositoryObservationResult_REPOSITORY_OBSERVATION_RESULT_FOUND {
			t.Errorf("%s: postponed report result %v, want FOUND", id, got.GetResult())
		}
	}
	if !slices.Contains(h.upserted(), "verified-gw") {
		t.Errorf("upserts = %v, want R2 imported at the reported commit", h.upserted())
	}

	// Only the search API is rate limited: the commit is reported with SKIPPED.
	h.forge.rateLimit["search"] = true
	h.now = h.now.Add(11 * time.Minute)
	h.pass(r1, passOptions{verify: true})
	last := h.api.reportsFor("r1")
	got := last[len(last)-1]
	if got.GetCommitSha() != commitC1 || got.GetPullRequestSearch() != pb.RepositoryPullRequestSearch_REPOSITORY_PULL_REQUEST_SEARCH_SKIPPED {
		t.Errorf("report = %v, want the commit with SKIPPED", got)
	}
}

// A core rate limit of a pull request read after the commit was read still
// reports the commit with SKIPPED, and the core backoff stops the import read
// of the same pass; the import runs when the backoff ends.
// Verifies: CTRL-CORE-06.24
func TestVerificationPass_PullRequestRateLimitStopsImportRead(t *testing.T) {
	h := newVerifyHarness(t)
	h.publicRepo(commitC2)
	h.forge.search["acme/app"] = []int64{42}
	h.forge.rateLimit["pull"] = true
	rp := h.registration("r1", verificationStatePending, importSourceVerifiedCommit, true)
	h.api.outcomes["r1"] = answer(verificationStateVerified, importSourceVerifiedCommit, true)
	h.pass(rp, passOptions{verify: true})

	reports := h.api.reportsFor("r1")
	if len(reports) != 1 || reports[0].GetCommitSha() != commitC2 ||
		reports[0].GetPullRequestSearch() != pb.RepositoryPullRequestSearch_REPOSITORY_PULL_REQUEST_SEARCH_SKIPPED {
		t.Fatalf("reports = %v, want the commit with SKIPPED", reports)
	}
	if len(h.treeReads()) != 0 || len(h.writer.upserts) != 0 {
		t.Fatalf("tree reads %v upserts %v, want no import read during the core backoff", h.treeReads(), h.upserted())
	}
	h.forge.rateLimit["pull"] = false
	h.now = h.forge.resetAt.Add(time.Second)
	h.r.runPostponed(context.Background())
	if !slices.Equal(h.writer.commits, []string{commitC2}) || len(h.api.reportsFor("r1")) != 1 {
		t.Errorf("commits %v reports %d, want the import of C2 with no second report", h.writer.commits, len(h.api.reportsFor("r1")))
	}
}

// A forge outage (a 5xx) of the default-branch commit read sends one
// READ_FAILED report with SERVER_ERROR and SKIPPED, imports nothing, and
// changes no imported resource.
// Verifies: CTRL-CORE-06.18
func TestVerificationPass_ForgeOutageSendsReadFailedReport(t *testing.T) {
	h := newVerifyHarness(t)
	h.publicRepo(commitC2)
	h.forge.commitStatus = http.StatusBadGateway
	rp := h.registration("r1", verificationStateVerified, importSourceVerifiedCommit, true)
	h.pass(rp, passOptions{verify: true})
	reports := h.api.reportsFor("r1")
	if len(reports) != 1 {
		t.Fatalf("reports = %v, want one READ_FAILED report", reports)
	}
	wantReadFailed(t, reports[0], pb.RepositoryReadFailure_REPOSITORY_READ_FAILURE_SERVER_ERROR, pb.RepositoryFailedRead_REPOSITORY_FAILED_READ_DEFAULT_BRANCH_COMMIT)
	if reports[0].GetVerificationRequestedAt() != nil {
		t.Errorf("verification_requested_at = %v on a drift pass, want none", reports[0].GetVerificationRequestedAt())
	}
	if len(h.writer.upserts) != 0 || len(h.writer.deletes) != 0 || len(h.treeReads()) != 0 {
		t.Fatalf("upserts %v deletes %v tree reads %v, want none", h.upserted(), h.writer.deletes, h.treeReads())
	}
}

// wantReadFailed checks that req is a READ_FAILED report with failure and read,
// and with the pull request search SKIPPED.
func wantReadFailed(t *testing.T, req *pb.ReportRepositoryObservationRequest, failure pb.RepositoryReadFailure, read pb.RepositoryFailedRead) {
	t.Helper()
	if req.GetResult() != pb.RepositoryObservationResult_REPOSITORY_OBSERVATION_RESULT_READ_FAILED ||
		req.GetReadFailure() != failure || req.GetFailedRead() != read ||
		req.GetPullRequestSearch() != pb.RepositoryPullRequestSearch_REPOSITORY_PULL_REQUEST_SEARCH_SKIPPED {
		t.Fatalf("report = result %v read_failure %v failed_read %v search %v, want READ_FAILED %v %v SKIPPED",
			req.GetResult(), req.GetReadFailure(), req.GetFailedRead(), req.GetPullRequestSearch(), failure, read)
	}
}

// A deleted repository whose name a new repository took does not verify: the
// read by ID gets 404, NOT_FOUND is reported, and the path and the search are
// never read.
// Verifies: CTRL-CORE-06.26
func TestVerificationPass_ReusedNameDoesNotVerify(t *testing.T) {
	h := newVerifyHarness(t)
	h.forge.byPath["acme/app"] = forgeRepository{Public: true, ID: "555", OwnerID: "77", FullName: "acme/app", DefaultBranch: "main"}
	h.forge.branches["555/main"] = commitC2
	h.forge.files["555@"+commitC2] = []byte("entries:\n- repository_id: r1\n")
	rp := h.registration("r1", verificationStatePending, "none", false)
	h.pass(rp, passOptions{force: true, verify: true})

	if calls := h.forge.callLog(); !slices.Equal(calls, []string{"GET /repositories/123"}) {
		t.Fatalf("reads = %v, want only GET /repositories/123", calls)
	}
	reports := h.api.reportsFor("r1")
	if len(reports) != 1 || reports[0].GetResult() != pb.RepositoryObservationResult_REPOSITORY_OBSERVATION_RESULT_NOT_FOUND ||
		reports[0].GetForgeRepositoryId() != "" || reports[0].GetCommitSha() != "" ||
		reports[0].GetPullRequestSearch() != pb.RepositoryPullRequestSearch_REPOSITORY_PULL_REQUEST_SEARCH_SKIPPED {
		t.Fatalf("reports = %v, want NOT_FOUND with no forge fields and SKIPPED", reports)
	}
}

// A transfer is reported with the new owner and gives Unverified (no import);
// a rename keeps Verified and imports the root at the reported commit by ID.
// Verifies: PLAT-DATA-40.03, PLAT-DATA-40.04
func TestVerificationPass_TransferAndRename(t *testing.T) {
	t.Run("transfer", func(t *testing.T) {
		h := newVerifyHarness(t)
		h.publicRepo(commitC2)
		h.forge.trees[forgeID123+"@"+commitC1] = gatewayFS(t, "verified-gw")
		h.forge.byID[forgeID123] = forgeRepository{Public: true, ID: forgeID123, OwnerID: "88", FullName: "newco/app", DefaultBranch: "main"}
		rp := h.registration("r1", verificationStateVerified, importSourceVerifiedCommit, true)
		h.api.outcomes["r1"] = answer(verificationStateUnverified, importSourceVerifiedCommit, false)
		h.pass(rp, passOptions{verify: true})
		got := h.api.reportsFor("r1")[0]
		if got.GetForgeOwnerId() != "88" || got.GetForgeFullName() != "newco/app" {
			t.Errorf("report = %v, want the new owner and name", got)
		}
		// The PlatformServiceAccount reports read the last verified commit C1,
		// never the reported C2, and nothing is written.
		if len(h.writer.upserts) != 0 || len(h.writer.deletes) != 0 || slices.ContainsFunc(h.treeReads(), func(c string) bool { return strings.Contains(c, commitC2) }) {
			t.Errorf("upserts %v deletes %v tree reads %v, want no write and no read at C2 after a transfer", h.upserted(), h.writer.deletes, h.treeReads())
		}
	})
	t.Run("rename", func(t *testing.T) {
		h := newVerifyHarness(t)
		h.publicRepo(commitC2)
		h.forge.byID[forgeID123] = forgeRepository{Public: true, ID: forgeID123, OwnerID: "77", FullName: "acme/renamed", DefaultBranch: "main"}
		rp := h.registration("r1", verificationStateVerified, importSourceVerifiedCommit, true)
		h.pass(rp, passOptions{verify: true})
		if got := h.api.reportsFor("r1")[0]; got.GetForgeFullName() != "acme/renamed" || got.GetForgeRepositoryId() != forgeID123 {
			t.Errorf("report = %v, want the new name at the same ID", got)
		}
		if trees := h.treeReads(); len(trees) != 1 || !strings.Contains(trees[0], "/repositories/123/") {
			t.Errorf("tree reads = %v, want the root read by ID", trees)
		}
		if !slices.Equal(h.writer.commits, []string{commitC2}) {
			t.Errorf("import commits = %v, want %s", h.writer.commits, commitC2)
		}
	})
}

// A registration with no forge identity is read by its path and reports the
// identity; the next pass reads by ID. A registration on an unsupported host,
// and one with no instance_url, gets no verification read.
// Verifies: CTRL-CORE-06.21, CTRL-CORE-06.22
func TestVerificationPass_PathReadAndNoVerification(t *testing.T) {
	h := newVerifyHarness(t)
	h.publicRepo(commitC1)
	rp := h.registration("r1", verificationStatePending, importSourceLegacy, true)
	rp.ForgeRepositoryId, rp.ForgeOwnerId, rp.ForgeFullName, rp.ForgeDefaultBranch = "", "", "", ""
	h.pass(rp, passOptions{force: true, verify: true})
	if calls := h.forge.callLog(); len(calls) == 0 || calls[0] != "GET /repos/acme/app" {
		t.Fatalf("reads = %v, want the path read first", calls)
	}
	got := h.api.reportsFor("r1")[0]
	if got.GetForgeRepositoryId() != forgeID123 || got.GetForgeOwnerId() != "77" || got.GetForgeFullName() != "acme/app" ||
		got.GetPullRequestSearch() != pb.RepositoryPullRequestSearch_REPOSITORY_PULL_REQUEST_SEARCH_SKIPPED {
		t.Fatalf("report = %v, want the forge identity and SKIPPED (no identity was recorded)", got)
	}
	h.forge.reset()
	recorded := h.registration("r1", verificationStatePending, importSourceLegacy, true)
	h.pass(recorded, passOptions{verify: true})
	if calls := h.forge.callLog(); len(calls) == 0 || calls[0] != "GET /repositories/123" {
		t.Fatalf("reads = %v, want the read by ID once the identity is recorded", calls)
	}

	for name, mutate := range map[string]func(*pb.Repository){
		"host not supported": func(r *pb.Repository) { r.VerificationReason = verificationReasonHostNotSupported },
		"no instance_url":    func(r *pb.Repository) { r.InstanceUrl = "" },
	} {
		t.Run(name, func(t *testing.T) {
			h := newVerifyHarness(t)
			h.publicRepo(commitC1)
			rp := h.registration("r2", verificationStatePending, importSourceLegacy, true)
			mutate(rp)
			h.pass(rp, passOptions{force: true, verify: true})
			if calls := h.forge.callLog(); len(calls) != 0 || len(h.api.reports) != 0 {
				t.Fatalf("reads %v reports %d, want no verification read and no report", calls, len(h.api.reports))
			}
			if !slices.Equal(h.upserted(), []string{"legacy-gw"}) {
				t.Errorf("upserts = %v, want the legacy import as before verification", h.upserted())
			}
		})
	}
}

// The import follows import_source in both verification modes: a created
// Pending registration is reported from the watch event; in enforce it
// imports nothing while Pending and imports the reported commit once Verified;
// in observe the legacy import runs first, whatever the response shows. With
// no forge reader (the forge settings unset and verification not wired) the
// legacy import runs as before verification.
// Verifies: CTRL-CORE-06.09, CTRL-CORE-06.22, CTRL-CORE-06.23
func TestVerificationPass_BothModes(t *testing.T) {
	t.Run("enforce pending", func(t *testing.T) {
		h := newVerifyHarness(t)
		h.publicRepo(commitC1)
		rp := h.registration("r1", verificationStatePending, "none", false)
		if err := h.r.Handle(context.Background(), watcher.Event[*pb.Repository]{Type: watcher.EventCreated, Resource: rp}); err != nil {
			t.Fatalf("Handle: %v", err)
		}
		if len(h.api.reportsFor("r1")) != 1 || len(h.writer.upserts) != 0 {
			t.Fatalf("reports %d upserts %v, want a report and no import", len(h.api.reportsFor("r1")), h.upserted())
		}
	})
	t.Run("enforce verified by the report", func(t *testing.T) {
		h := newVerifyHarness(t)
		h.publicRepo(commitC1)
		rp := h.registration("r1", verificationStatePending, "none", false)
		h.api.outcomes["r1"] = answer(verificationStateVerified, importSourceVerifiedCommit, true)
		if err := h.r.Handle(context.Background(), watcher.Event[*pb.Repository]{Type: watcher.EventCreated, Resource: rp}); err != nil {
			t.Fatalf("Handle: %v", err)
		}
		if !slices.Equal(h.writer.commits, []string{commitC1}) || len(h.fetcher.calls) != 0 {
			t.Fatalf("import commits %v legacy reads %d, want the root at %s in the same pass", h.writer.commits, len(h.fetcher.calls), commitC1)
		}
	})
	t.Run("observe legacy first", func(t *testing.T) {
		for _, refusal := range []outcome{answer(verificationStatePending, importSourceLegacy, true), refuse(codes.Unavailable), refuse(codes.FailedPrecondition)} {
			h := newVerifyHarness(t)
			h.publicRepo(commitC1)
			rp := h.registration("r1", verificationStatePending, importSourceLegacy, true)
			h.api.outcomes["r1"] = refusal
			if err := h.r.Handle(context.Background(), watcher.Event[*pb.Repository]{Type: watcher.EventCreated, Resource: rp}); err != nil {
				t.Fatalf("Handle: %v", err)
			}
			if len(h.order) < 2 || h.order[0] != "legacy import" || h.order[1] != "report" {
				t.Fatalf("order = %v, want the legacy import before the report", h.order)
			}
			if !slices.Equal(h.upserted(), []string{"legacy-gw"}) {
				t.Errorf("upserts = %v, want the legacy subtree", h.upserted())
			}
		}
	})
	t.Run("no forge reader", func(t *testing.T) {
		writer := newFakeImportWriter()
		fetcher := &fakeFetcher{fsys: gatewayFS(t, "legacy-gw"), root: "/"}
		r := NewRepositoryReconciler(&fakeRepoClient{}, &fakeResolver{}, fetcher, writer, 0)
		h := newVerifyHarness(t)
		rp := h.registration("r1", verificationStatePending, importSourceLegacy, true)
		if err := r.reconcileRepository(context.Background(), rp, passOptions{force: true, verify: true}); err != nil {
			t.Fatalf("reconcileRepository: %v", err)
		}
		if len(fetcher.calls) != 1 || len(writer.upserts) != 1 {
			t.Fatalf("legacy reads %d upserts %d, want the import as before verification", len(fetcher.calls), len(writer.upserts))
		}
	})
}

// A verification request causes an immediate pass: it reads one default-branch
// commit, sends one report, searches again although a search result is
// cached, skips the conditional fetch, and imports the commit that the report
// verified; the update event of that state change makes no second
// verification read.
// Verifies: CTRL-CORE-06.17, CTRL-CORE-06.27
func TestVerificationPass_VerificationRequest(t *testing.T) {
	h := newVerifyHarness(t)
	h.publicRepo(commitC1)
	rp := h.registration("r1", verificationStatePending, "none", false)
	h.pass(rp, passOptions{verify: true})
	if h.searches() != 1 {
		t.Fatalf("searches = %d, want 1", h.searches())
	}

	h.now = h.now.Add(time.Minute)
	requested := proto.Clone(rp).(*pb.Repository)
	requested.VerificationRequestedAt = timestamppb.New(h.now)
	h.api.outcomes["r1"] = answer(verificationStateVerified, importSourceVerifiedCommit, true)
	h.api.held["r1"] = requested
	h.forge.reset()
	start := time.Now()
	if err := h.r.Handle(context.Background(), watcher.Event[*pb.Repository]{Type: watcher.EventUpdated, Resource: requested}); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("the pass took %v, want it within 10 seconds", elapsed)
	}
	commitReads := 0
	for _, c := range h.forge.callLog() {
		if strings.Contains(c, "/commits/") {
			commitReads++
		}
	}
	if commitReads != 1 || len(h.api.reportsFor("r1")) != 2 || h.searches() != 1 {
		t.Fatalf("commit reads %d reports %d searches %d, want 1, 2, and a fresh search", commitReads, len(h.api.reportsFor("r1")), h.searches())
	}
	if !slices.Equal(h.writer.commits, []string{commitC1}) {
		t.Fatalf("import commits = %v, want %s", h.writer.commits, commitC1)
	}

	// The update event of the state change makes no second verification read.
	verified, _ := answer(verificationStateVerified, importSourceVerifiedCommit, true)(requested, &pb.ReportRepositoryObservationRequest{
		Result: pb.RepositoryObservationResult_REPOSITORY_OBSERVATION_RESULT_FOUND, CommitSha: commitC1,
		ForgeRepositoryId: forgeID123, ForgeOwnerId: "77", ForgeFullName: "acme/app", ForgeDefaultBranch: "main"})
	h.forge.reset()
	if err := h.r.Handle(context.Background(), watcher.Event[*pb.Repository]{Type: watcher.EventUpdated, Resource: verified}); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if calls := h.forge.callLog(); len(calls) != 0 || len(h.api.reportsFor("r1")) != 2 {
		t.Errorf("reads %v reports %d, want no second verification read", calls, len(h.api.reportsFor("r1")))
	}
}

// A verification request made while a pass runs is not served by that pass,
// even though the report response already carries it: its update event starts
// a verification pass with a fresh search.
// Verifies: CTRL-CORE-06.27
func TestVerificationPass_RequestDuringPassIsServed(t *testing.T) {
	h := newVerifyHarness(t)
	h.publicRepo(commitC1)
	rp := h.registration("r1", verificationStatePending, "none", false)
	h.pass(rp, passOptions{verify: true})

	// The request lands between the forge read and the report of a drift pass.
	h.now = h.now.Add(time.Minute)
	requested := proto.Clone(rp).(*pb.Repository)
	requested.VerificationRequestedAt = timestamppb.New(h.now)
	h.api.held["r1"] = requested
	if err := h.r.reconcileRepository(context.Background(), rp, passOptions{verify: true}); err != nil {
		t.Fatalf("reconcileRepository: %v", err)
	}
	reports := h.api.reportsFor("r1")
	if len(reports) != 2 {
		t.Fatalf("reports = %d, want 2", len(reports))
	}

	h.forge.reset()
	if err := h.r.Handle(context.Background(), watcher.Event[*pb.Repository]{Type: watcher.EventUpdated, Resource: requested}); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if len(h.api.reportsFor("r1")) != 3 || h.searches() != 1 {
		t.Fatalf("reports %d searches %d, want a third report with a fresh search", len(h.api.reportsFor("r1")), h.searches())
	}
}

// The candidates of the last search are kept for 10 minutes: a second pass in
// that time sends them with DONE and no search read; after 10 minutes it
// searches again. A Verified Repository makes no search.
// Verifies: CTRL-CORE-06.16
func TestVerificationPass_PullRequestSearchCache(t *testing.T) {
	h := newVerifyHarness(t)
	h.publicRepo(commitC1)
	h.forge.search["acme/app"] = []int64{42}
	h.forge.prs[42] = forgePullRequest{Number: 42, State: "open", Title: "hsreg-r1", Author: "a", HeadSHA: prHead42, BaseRepoID: forgeID123}
	h.forge.prFiles[42] = []forgePullRequestFile{{Filename: registrationFilePath, Status: "modified"}}
	h.forge.files[forgeID123+"@"+prHead42] = []byte("entries: []\n")
	rp := h.registration("r1", verificationStatePending, "none", false)

	h.pass(rp, passOptions{verify: true})
	h.now = h.now.Add(9 * time.Minute)
	h.pass(rp, passOptions{verify: true})
	if h.searches() != 1 {
		t.Fatalf("searches = %d, want the second pass to use the cache", h.searches())
	}
	reports := h.api.reportsFor("r1")
	if len(reports) != 2 || len(reports[1].GetPullRequestCandidates()) != 1 ||
		reports[1].GetPullRequestSearch() != pb.RepositoryPullRequestSearch_REPOSITORY_PULL_REQUEST_SEARCH_DONE {
		t.Fatalf("second report = %v, want the cached candidate with DONE", reports[len(reports)-1])
	}
	h.now = h.now.Add(2 * time.Minute)
	h.pass(rp, passOptions{verify: true})
	if h.searches() != 2 {
		t.Fatalf("searches = %d, want a new search after 10 minutes", h.searches())
	}

	// A verification request during a search backoff sends the cached
	// candidates instead of SKIPPED, for the search that starts the backoff
	// and for a pass inside it, which sends no search.
	h.forge.rateLimit["search"] = true
	for i := 0; i < 2; i++ {
		h.pass(rp, passOptions{verify: true, freshSearch: true})
		last := h.api.reportsFor("r1")
		got := last[len(last)-1]
		if got.GetPullRequestSearch() != pb.RepositoryPullRequestSearch_REPOSITORY_PULL_REQUEST_SEARCH_DONE || len(got.GetPullRequestCandidates()) != 1 {
			t.Fatalf("pass %d in a search backoff: report %v, want the cached candidate with DONE", i+1, got)
		}
	}
	if h.searches() != 3 {
		t.Fatalf("searches = %d, want no search during the backoff", h.searches())
	}
	h.forge.rateLimit["search"] = false

	r2 := h.registration("r2", verificationStateVerified, importSourceVerifiedCommit, true)
	before := h.searches()
	h.pass(r2, passOptions{verify: true})
	if h.searches() != before {
		t.Errorf("a Verified Repository searched")
	}
}

// A status event of a Verified Repository makes no verification read, and its
// conditional fetch at verified_commit_sha skips an unchanged commit.
// Verifies: CTRL-CORE-06.13, CTRL-CORE-06.10
func TestVerificationPass_StatusEventIsConditional(t *testing.T) {
	h := newVerifyHarness(t)
	h.publicRepo(commitC1)
	rp := h.registration("r1", verificationStateVerified, importSourceVerifiedCommit, true)
	h.pass(rp, passOptions{force: true, verify: true})
	if !slices.Equal(h.writer.commits, []string{commitC1}) {
		t.Fatalf("import commits = %v, want %s", h.writer.commits, commitC1)
	}
	h.forge.reset()
	changed := proto.Clone(rp).(*pb.Repository)
	changed.Status = proto.String("PlatformServiceAccount/x: refused: y")
	if err := h.r.Handle(context.Background(), watcher.Event[*pb.Repository]{Type: watcher.EventUpdated, Resource: changed}); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if calls := h.forge.callLog(); len(calls) != 0 || len(h.api.reportsFor("r1")) != 1 || len(h.writer.commits) != 1 {
		t.Fatalf("reads %v reports %d imports %d, want no read and no write", calls, len(h.api.reportsFor("r1")), len(h.writer.commits))
	}

	// The drift re-check reports the unchanged commit and skips the import read.
	h.pass(changed, passOptions{verify: true})
	if len(h.treeReads()) != 0 || len(h.writer.commits) != 1 {
		t.Errorf("tree reads %v imports %d, want the unchanged commit skipped", h.treeReads(), len(h.writer.commits))
	}
}

// A Verified repository that the forge no longer finds by its ID becomes
// Unverified with RepositoryNotFound and keeps its verified_commit_sha. The
// refused import reads no content by the deleted ID, on the pass of the report
// and on later passes, so a drift check does not fail on each run, and nothing
// is written or pruned.
func TestVerificationPass_DeletedRepositoryReadsNoContent(t *testing.T) {
	for _, reason := range []string{verificationReasonNotFound, verificationReasonNotPublic} {
		t.Run(reason, func(t *testing.T) {
			h := newVerifyHarness(t)
			h.forge.trees[forgeID123+"@"+commitC1] = gatewayFS(t, "verified-gw")
			rp := h.registration("r1", verificationStateVerified, importSourceVerifiedCommit, true)
			h.writer.owned["r1"] = map[ResourceRef]RenderedResource{{Kind: "SandboxTemplate", Name: "kept"}: {Kind: "SandboxTemplate", Name: "kept"}}
			h.api.outcomes["r1"] = func(held *pb.Repository, _ *pb.ReportRepositoryObservationRequest) (*pb.Repository, error) {
				out := proto.Clone(held).(*pb.Repository)
				out.VerificationState = verificationStateUnverified
				out.VerificationReason = reason
				out.ImportAllowed = false
				return out, nil
			}
			h.pass(rp, passOptions{verify: true})
			if reports := h.api.reportsFor("r1"); len(reports) != 1 ||
				reports[0].GetResult() != pb.RepositoryObservationResult_REPOSITORY_OBSERVATION_RESULT_NOT_FOUND {
				t.Fatalf("reports = %v, want one NOT_FOUND", reports)
			}

			held := proto.Clone(rp).(*pb.Repository)
			held.VerificationState = verificationStateUnverified
			held.VerificationReason = reason
			held.ImportAllowed = false
			h.pass(held, passOptions{force: true})

			if trees := h.treeReads(); len(trees) != 0 {
				t.Errorf("tree reads = %v, want no content read for an unreadable repository", trees)
			}
			if len(h.writer.upserts) != 0 || len(h.writer.deletes) != 0 {
				t.Errorf("upserts %v deletes %v, want no write and no prune", h.upserted(), h.writer.deletes)
			}
		})
	}
}

// A postponed pass of a Repository deleted after the pass was taken from the
// postponed list makes no forge read and no report, and adds no state back.
func TestVerificationPass_PostponedPassAfterDelete(t *testing.T) {
	h := newVerifyHarness(t)
	h.publicRepo(commitC1)
	r1 := h.registration("r1", verificationStatePending, "none", false)
	h.forge.rateLimit["commit"] = true
	h.pass(r1, passOptions{verify: true})
	h.forge.rateLimit["commit"] = false

	h.r.mu.Lock()
	p, ok := h.r.postponed["r1"]
	h.r.mu.Unlock()
	if !ok {
		t.Fatal("the rate-limited pass was not postponed")
	}
	if err := h.r.Handle(context.Background(), watcher.Event[*pb.Repository]{Type: watcher.EventDeleted, Resource: r1}); err != nil {
		t.Fatalf("Handle delete: %v", err)
	}
	h.now = h.forge.resetAt.Add(time.Second)
	readsBefore := len(h.forge.callLog())
	reportsBefore := len(h.api.reports)
	if err := h.r.runPostponedPass(context.Background(), p); err != nil {
		t.Fatalf("runPostponedPass: %v", err)
	}
	if n := len(h.forge.callLog()); n != readsBefore || len(h.api.reports) != reportsBefore {
		t.Fatalf("reads %d (was %d), reports %d (was %d), want no read and no report after the delete", n, readsBefore, len(h.api.reports), reportsBefore)
	}
	h.r.mu.Lock()
	_, seen := h.r.lastSeen["r1"]
	h.r.mu.Unlock()
	if seen {
		t.Error("the postponed pass added the deleted Repository back")
	}
}

// A legacy import does not wait for verification: when the API server refuses
// the report with Unavailable or FailedPrecondition, the legacy subtree is
// still imported, and when the forge cannot be read the pass sends a
// READ_FAILED report and still imports the legacy subtree.
// Verifies: CTRL-CORE-06.20
func TestVerificationPass_LegacyImportDoesNotWaitForVerification(t *testing.T) {
	for _, code := range []codes.Code{codes.Unavailable, codes.FailedPrecondition} {
		t.Run(code.String(), func(t *testing.T) {
			h := newVerifyHarness(t)
			h.publicRepo(commitC1)
			rp := h.registration("r1", verificationStatePending, importSourceLegacy, true)
			h.api.outcomes["r1"] = refuse(code)
			h.pass(rp, passOptions{verify: true})
			if len(h.api.reportsFor("r1")) != 1 {
				t.Fatalf("reports = %d, want the refused report", len(h.api.reportsFor("r1")))
			}
			if !slices.Contains(h.upserted(), "legacy-gw") {
				t.Errorf("upserts = %v, want the legacy import", h.upserted())
			}
		})
	}

	h := newVerifyHarness(t)
	h.publicRepo(commitC1)
	h.forge.idStatus[forgeID123] = http.StatusBadGateway
	rp := h.registration("r1", verificationStatePending, importSourceLegacy, true)
	h.pass(rp, passOptions{verify: true})
	reports := h.api.reportsFor("r1")
	if len(reports) != 1 {
		t.Fatalf("reports = %v, want one READ_FAILED report", reports)
	}
	wantReadFailed(t, reports[0], pb.RepositoryReadFailure_REPOSITORY_READ_FAILURE_SERVER_ERROR, pb.RepositoryFailedRead_REPOSITORY_FAILED_READ_REPOSITORY)
	if !slices.Contains(h.upserted(), "legacy-gw") {
		t.Errorf("upserts = %v, want the legacy import", h.upserted())
	}
}
