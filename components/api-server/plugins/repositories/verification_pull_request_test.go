package repositories

// Tests of the pull request of a registration (PLAT-DATA-40, "Pull request")
// and of the shared registration guidance golden cases (PLAT-DATA-45).

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
)

// vfCandidate is a pull request candidate of a report.
func vfCandidate(number int64, title, author string, file []byte) PullRequestCandidate {
	return PullRequestCandidate{Number: number, Title: title, Author: author, RegistrationFile: file}
}

// vfWithCandidates returns o with pull_requests_read true and the candidates.
func vfWithCandidates(o *Observation, candidates ...PullRequestCandidate) *Observation {
	o.PullRequestsRead = true
	o.PullRequests = candidates
	return o
}

// vfShownPullRequest returns the pull_request of the REST representation of
// id, or nil when it is null or absent.
func (f *vfFixture) vfShownPullRequest(t *testing.T, id string) *openapi.RepositoryPullRequest {
	t.Helper()
	shown := vfRepresentation(t, f.do(t, "get", "user-a", id, ""))
	pr, ok := shown.GetPullRequestOk()
	if !ok {
		return nil
	}
	return pr
}

// A fork pull request whose registration file matches is shown with its
// number, the URL built from forge_full_name, its title, and its author, and
// does not verify; after the merge, a matching report verifies and clears it.
// Verifies: PLAT-DATA-40.02
func TestVerificationForkPullRequestShownNotVerified(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")
	prFile := vfFile(vfEntry(vfInstance, "123", r1.Challenge, "maint-1"))

	o := vfWithCandidates(vfFound("123", "456", "acme/app", vfShaC1, nil),
		vfCandidate(42, "Register HyperShell", "octo-dev", prFile))
	got, err := f.svc.ReportObservation(context.Background(), r1.ID, o)
	if err != nil {
		t.Fatalf("report with the pull request: %v", err)
	}
	if got.VerificationState != repoverify.StatePending || got.VerificationReason != repoverify.ReasonRegistrationFileMissing {
		t.Fatalf("state/reason = %s/%s, want Pending/RegistrationFileMissing", got.VerificationState, got.VerificationReason)
	}
	pr := f.vfShownPullRequest(t, r1.ID)
	if pr == nil || pr.GetNumber() != 42 || pr.GetUrl() != "https://github.com/acme/app/pull/42" ||
		pr.GetTitle() != "Register HyperShell" || pr.GetAuthor() != "octo-dev" {
		t.Fatalf("pull_request = %+v, want #42 acme/app with title and author", pr)
	}
	// The gRPC representation shows the same pull request.
	gpr := repositoryToProto(f.dao.stored(r1.ID), view{}).GetPullRequest()
	if gpr.GetNumber() != 42 || gpr.GetUrl() != "https://github.com/acme/app/pull/42" ||
		gpr.GetTitle() != "Register HyperShell" || gpr.GetAuthor() != "octo-dev" {
		t.Fatalf("gRPC pull_request = %+v, want #42 acme/app with title and author", gpr)
	}
	if stored := f.dao.stored(r1.ID); stored.PullRequestUrl != nil {
		t.Fatal("pull_request_url is written; it must stay NULL")
	}

	merged := vfWithCandidates(vfFound("123", "456", "acme/app", vfShaC2, prFile),
		vfCandidate(42, "Register HyperShell", "octo-dev", prFile))
	if _, err := f.svc.ReportObservation(context.Background(), r1.ID, merged); err != nil {
		t.Fatalf("report after the merge: %v", err)
	}
	after := vfRepresentation(t, f.do(t, "get", "user-a", r1.ID, ""))
	if after.GetVerificationState() != repoverify.StateVerified {
		t.Fatalf("state after the merge = %s, want Verified", after.GetVerificationState())
	}
	if pr, ok := after.GetPullRequestOk(); ok && pr != nil {
		t.Fatal("pull_request is not null after the registration verified")
	}
	stored := f.dao.stored(r1.ID)
	if stored.PullRequestNumber != nil || stored.PullRequestTitle != nil || stored.PullRequestAuthor != nil || stored.PullRequestUrl != nil {
		t.Fatal("the stored pull_request is not cleared")
	}
}

// A pull request whose file has an entry with another repository_id, and one
// whose file has a matching entry but an unknown field or another instance,
// are not shown.
// Verifies: PLAT-DATA-40.09
func TestVerificationDecoyPullRequestNotShown(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")
	entry := vfEntry(vfInstance, "123", r1.Challenge, "maint-1")
	wrongID := vfFile(vfEntry(vfInstance, "777", r1.Challenge, "maint-1"))
	otherInstance := vfFile(vfEntry("https://other.example.com", "123", r1.Challenge, "maint-1"))
	unknownField := []byte("apiVersion: hypershell.redhat.io/v1\nkind: RepositoryRegistration\nspec:\n  note: decoy\n  registrations:\n" + entry)
	if _, err := repoverify.ParseRegistrationFile(unknownField); err == nil {
		t.Fatal("the file with spec.note must be invalid")
	}

	o := vfWithCandidates(vfFound("123", "456", "acme/app", vfShaC1, nil),
		vfCandidate(8, "Register "+repoverify.ChallengeID(r1.ID), "decoy", wrongID),
		vfCandidate(9, "Register", "decoy", unknownField),
		vfCandidate(10, "Register", "decoy", otherInstance))
	got, err := f.svc.ReportObservation(context.Background(), r1.ID, o)
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if got.PullRequestNumber != nil {
		t.Fatalf("stored pull_request #%d, want none", *got.PullRequestNumber)
	}
	if pr := f.vfShownPullRequest(t, r1.ID); pr != nil {
		t.Fatalf("pull_request = %+v, want null", pr)
	}

	// The same entry in a valid file qualifies, so the decoys failed only
	// for the repository_id, the unknown field, and the other instance.
	control := vfWithCandidates(vfFound("123", "456", "acme/app", vfShaC1, nil), vfCandidate(9, "Register", "maint", vfFile(entry)))
	if got, err := f.svc.ReportObservation(context.Background(), r1.ID, control); err != nil || got.PullRequestNumber == nil || *got.PullRequestNumber != 9 {
		t.Fatalf("control report = %v, want pull_request #9", err)
	}
}

// The URL is built from the forge_full_name of the report, the title is cut
// to 256 characters and kept as the plain text that the forge returned, and a
// report that makes the registration Verified clears the pull request.
// Verifies: PLAT-DATA-40.10
func TestVerificationPullRequestLinkFromRecordedRepository(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	// R1 was registered as acme/old; the forge now reports acme/app for the
	// same recorded ids.
	r1 := f.vfPending(t, "https://github.com/acme/old", "user-a", "123", "456")
	prFile := vfFile(vfEntry(vfInstance, "123", r1.Challenge, "maint-1"))
	title := `<a href="https://evil.example">` + "\x1b[31mRegister\x1b[0m "
	for utf8.RuneCountInString(title) < 300 {
		title += "é"
	}
	if utf8.RuneCountInString(title) != 300 || len(title) > MaxPullRequestTitleBytes {
		t.Fatalf("test title has %d characters and %d bytes", utf8.RuneCountInString(title), len(title))
	}
	want := string([]rune(title)[:256])

	report := vfWithCandidates(vfFound("123", "456", "acme/app", vfShaC1, nil), vfCandidate(42, title, "octo-dev", prFile))
	if _, err := f.svc.ReportObservation(context.Background(), r1.ID, report); err != nil {
		t.Fatalf("report: %v", err)
	}
	pr := f.vfShownPullRequest(t, r1.ID)
	if pr == nil || pr.GetUrl() != "https://github.com/acme/app/pull/42" {
		t.Fatalf("pull_request = %+v, want the url https://github.com/acme/app/pull/42", pr)
	}
	if pr.GetTitle() != want || !strings.HasPrefix(pr.GetTitle(), `<a href="https://evil.example">`+"\x1b[31m") {
		t.Fatalf("title = %q, want the first 256 characters as plain text", pr.GetTitle())
	}

	verified := vfWithCandidates(vfFound("123", "456", "acme/app", vfShaC2, prFile), vfCandidate(42, title, "octo-dev", prFile))
	got, err := f.svc.ReportObservation(context.Background(), r1.ID, verified)
	if err != nil {
		t.Fatalf("verifying report: %v", err)
	}
	if got.VerificationState != repoverify.StateVerified || got.PullRequestNumber != nil || got.PullRequestTitle != nil {
		t.Fatalf("state = %s with a stored pull request, want Verified with none", got.VerificationState)
	}
	if pr := f.vfShownPullRequest(t, r1.ID); pr != nil {
		t.Fatalf("pull_request = %+v, want null in Verified", pr)
	}
}

// The first qualifying candidate in report order is shown, and a later report
// that did not complete the detection keeps it.
// Verifies: PLAT-DATA-40.11
func TestVerificationFirstQualifyingPullRequestShown(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfVerified(t, "https://github.com/acme/app", "user-a", "123", "456", "maint-1")
	outdated := vfFile(vfEntry(vfInstance, "123", vfChallenge(t), "maint-1"))
	matching := vfFile(vfEntry(vfInstance, "123", r1.Challenge, "maint-1"))

	o := vfWithCandidates(vfFound("123", "456", "acme/app", vfShaC1, outdated),
		vfCandidate(12, "Old entry", "someone", outdated),
		vfCandidate(10, "New entry", "maint-1", matching))
	got, err := f.svc.ReportObservation(context.Background(), r1.ID, o)
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if got.VerificationState != repoverify.StateUnverified || got.VerificationReason != repoverify.ReasonRegistrationEntryMismatch {
		t.Fatalf("state/reason = %s/%s, want Unverified/RegistrationEntryMismatch", got.VerificationState, got.VerificationReason)
	}
	if pr := f.vfShownPullRequest(t, r1.ID); pr == nil || pr.GetNumber() != 10 {
		t.Fatalf("pull_request = %+v, want #10", pr)
	}

	writes := f.dao.writeCount()
	unread := vfFound("123", "456", "acme/app", vfShaC1, outdated)
	got, err = f.svc.ReportObservation(context.Background(), r1.ID, unread)
	if err != nil {
		t.Fatalf("report without the detection: %v", err)
	}
	if got.PullRequestNumber == nil || *got.PullRequestNumber != 10 || got.PullRequestTitle == nil || *got.PullRequestTitle != "New entry" {
		t.Fatal("a report with pull_requests_read false did not keep pull request #10")
	}
	if f.dao.writeCount() != writes {
		t.Fatal("an unchanged report with pull_requests_read false wrote")
	}
	if pr := f.vfShownPullRequest(t, r1.ID); pr == nil || pr.GetNumber() != 10 {
		t.Fatalf("pull_request = %+v, want #10", pr)
	}

	// A completed detection with no qualifying candidate clears it.
	cleared := vfWithCandidates(vfFound("123", "456", "acme/app", vfShaC1, outdated), vfCandidate(12, "Old entry", "someone", outdated))
	if got, err := f.svc.ReportObservation(context.Background(), r1.ID, cleared); err != nil || got.PullRequestNumber != nil {
		t.Fatalf("report with no qualifying candidate = %v, want pull_request cleared", err)
	}
}

// A report with no result FOUND clears the pull request, also when the
// detection did not complete.
func TestVerificationPullRequestClearedWithoutFound(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")
	prFile := vfFile(vfEntry(vfInstance, "123", r1.Challenge, "maint-1"))
	o := vfWithCandidates(vfFound("123", "456", "acme/app", vfShaC1, nil), vfCandidate(42, "Register", "octo-dev", prFile))
	if got, err := f.svc.ReportObservation(context.Background(), r1.ID, o); err != nil || got.PullRequestNumber == nil {
		t.Fatalf("report = %v, want pull_request #42", err)
	}
	got, err := f.svc.ReportObservation(context.Background(), r1.ID, &Observation{Result: ResultNotPublic})
	if err != nil {
		t.Fatalf("NOT_PUBLIC report: %v", err)
	}
	if got.PullRequestNumber != nil || got.PullRequestTitle != nil || got.PullRequestAuthor != nil {
		t.Fatal("a NOT_PUBLIC report kept the pull request")
	}
}

// A pull request is not shown without forge_full_name, from which its URL
// is built.
func TestVerificationPullRequestNeedsForgeFullName(t *testing.T) {
	n, title, author := int64(42), "Register", "octo-dev"
	r := &Repository{VerificationState: repoverify.StatePending, PullRequestNumber: &n, PullRequestTitle: &title, PullRequestAuthor: &author}
	if _, ok := pullRequestOf(r, view{}); ok {
		t.Fatal("a pull request is shown with no forge_full_name")
	}
	if repositoryToProto(r, view{}).GetPullRequest() != nil {
		t.Fatal("the gRPC representation shows a pull request with no forge_full_name")
	}
	rest := PresentRepository(r, view{}, false)
	if pr, ok := rest.GetPullRequestOk(); ok && pr != nil {
		t.Fatal("the REST representation shows a pull request with no forge_full_name")
	}
	r.ForgeFullName = "acme/app"
	if p, ok := pullRequestOf(r, view{}); !ok || p.url != "https://github.com/acme/app/pull/42" {
		t.Fatalf("pull request = %+v, want the url https://github.com/acme/app/pull/42", p)
	}
	r.ForgeFullName = "Acme-Org/my_app.v2"
	if p, ok := pullRequestOf(r, view{}); !ok || p.url != "https://github.com/Acme-Org/my_app.v2/pull/42" {
		t.Fatalf("pull request = %+v, want the url https://github.com/Acme-Org/my_app.v2/pull/42", p)
	}
}

// A forge_full_name that could leave the repository path is never put into
// a pull request link.
func TestVerificationPullRequestLinkNeedsOwnerAndName(t *testing.T) {
	n := int64(42)
	for _, name := range []string{
		"acme/..", "acme/.", "acme/app/../../evil/repo", "acme/app?x=1", "acme/app#frag",
		"acme/app%2F..", `acme\app`, "acme/app x", "/app", "acme/", "acme",
	} {
		r := &Repository{VerificationState: repoverify.StatePending, PullRequestNumber: &n, ForgeFullName: name}
		if p, ok := pullRequestOf(r, view{}); ok {
			t.Errorf("forge_full_name %q gives the pull request link %q, want none", name, p.url)
		}
	}
}

// A report that breaks the candidate limits is InvalidArgument, writes
// nothing, and never quotes a candidate's registration file.
func TestVerificationPullRequestCandidateLimits(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")
	secret := "secret-file-" + r1.Challenge
	file := []byte(secret)
	big := append([]byte(secret), make([]byte, MaxRegistrationFileBytes)...)

	six := make([]PullRequestCandidate, MaxPullRequestCandidates+1)
	for i := range six {
		six[i] = vfCandidate(int64(i+1), "t", "a", file)
	}
	refused := map[string][]PullRequestCandidate{
		"more than 5 candidates": six,
		"number 0":               {vfCandidate(0, "t", "a", file)},
		"negative number":        {vfCandidate(-1, "t", "a", file)},
		"title over 1024 bytes":  {vfCandidate(1, strings.Repeat("t", MaxPullRequestTitleBytes+1), "a", file)},
		"author over 255 bytes":  {vfCandidate(1, "t", strings.Repeat("a", MaxPullRequestAuthorBytes+1), file)},
		"file over 64 KiB":       {vfCandidate(1, "t", "a", big)},
	}
	for name, candidates := range refused {
		t.Run(name, func(t *testing.T) {
			o := vfWithCandidates(vfFound("123", "456", "acme/app", vfShaC1, nil), candidates...)
			_, err := f.svc.ReportObservation(context.Background(), r1.ID, o)
			if status.Code(err) != codes.InvalidArgument {
				t.Fatalf("report = %s, want InvalidArgument", status.Code(err))
			}
			if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), r1.Challenge) {
				t.Fatal("the error quotes a candidate's registration file")
			}
			if f.dao.writeCount() != 0 {
				t.Fatal("a refused report wrote")
			}
		})
	}

	// The limits themselves are accepted.
	five := make([]PullRequestCandidate, MaxPullRequestCandidates)
	for i := range five {
		five[i] = vfCandidate(int64(i+1), strings.Repeat("t", MaxPullRequestTitleBytes), strings.Repeat("a", MaxPullRequestAuthorBytes),
			make([]byte, MaxRegistrationFileBytes))
	}
	o := vfWithCandidates(vfFound("123", "456", "acme/app", vfShaC1, nil), five...)
	if _, err := f.svc.ReportObservation(context.Background(), r1.ID, o); err != nil {
		t.Fatalf("a report at the limits = %v, want accepted", err)
	}
}

// The gRPC handler passes the candidates and pull_requests_read to the
// service in report order.
func TestReportRepositoryObservationPassesCandidates(t *testing.T) {
	svc := &stubRepositoryService{ret: sampleRepository()}
	h := &repositoryGRPCHandler{service: svc}
	_, _ = h.ReportRepositoryObservation(context.Background(), &pb.ReportRepositoryObservationRequest{
		Id:               "repo-1",
		Result:           pb.RepositoryObservationResult_REPOSITORY_OBSERVATION_RESULT_FOUND,
		PullRequestsRead: true,
		PullRequests: []*pb.RepositoryPullRequestCandidate{
			{Number: 12, Title: "first", Author: "a", RegistrationFile: []byte("one")},
			{Number: 10, Title: "second", Author: "b", RegistrationFile: []byte("two")},
		},
	})
	o := svc.observation
	if o == nil || !o.PullRequestsRead || len(o.PullRequests) != 2 {
		t.Fatalf("observation = %+v, want pull_requests_read and 2 candidates", o)
	}
	if o.PullRequests[0].Number != 12 || o.PullRequests[0].Title != "first" || o.PullRequests[0].Author != "a" ||
		string(o.PullRequests[0].RegistrationFile) != "one" || o.PullRequests[1].Number != 10 {
		t.Fatalf("candidates = %+v, want #12 then #10 with their fields", o.PullRequests)
	}
}

// A pull request title or author with a NUL character or invalid UTF-8 is
// stored as text that PostgreSQL accepts, so it cannot fail the report.
// Verifies: PLAT-DATA-40
func TestStorableText(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"Register app", "Register app"},
		{"a\x00b", "ab"},
		{"a\xffb", "a\uFFFDb"},
		{"\x00\x00", ""},
		{"é", "é"},
	} {
		if got := storableText(c.in); got != c.want {
			t.Errorf("storableText(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestTruncateRunes(t *testing.T) {
	for _, c := range []struct {
		in   string
		n    int
		want string
	}{
		{"abc", 5, "abc"},
		{"abc", 3, "abc"},
		{"abcd", 3, "abc"},
		{"ééé", 2, "éé"},
		{"a\xffb", 2, "a\xff"},
		{"", 3, ""},
	} {
		if got := truncateRunes(c.in, c.n); got != c.want {
			t.Errorf("truncateRunes(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
}

// goldenCase is the part of a registration guidance golden case that the API
// server tests read.
type goldenCase struct {
	Name       string `json:"name"`
	Repository struct {
		InstanceURL       string   `json:"instance_url"`
		ForgeRepositoryID string   `json:"forge_repository_id"`
		Challenge         string   `json:"challenge"`
		Registrant        string   `json:"registrant"`
		Owners            []string `json:"owners"`
	} `json:"repository"`
	Username string `json:"username"`
	Expected struct {
		Kind        string `json:"kind"`
		FileContent string `json:"file_content"`
	} `json:"expected"`
}

// goldenCasesPath finds tests/fixtures/registration-guidance/golden.json by
// walking up from the package directory to the repository root.
func goldenCasesPath(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("working directory: %v", err)
	}
	for {
		p := filepath.Join(dir, "tests", "fixtures", "registration-guidance", "golden.json")
		if _, err := os.Stat(p); err == nil {
			return p
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("tests/fixtures/registration-guidance/golden.json not found above the package directory")
		}
		dir = parent
	}
}

// The file content of each golden case with file guidance is a valid
// registration file with an entry that matches the case's Repository, and the
// entry lists the owners of "Owners of the entry".
// Verifies: PLAT-DATA-45.07
func TestRegistrationGuidanceGoldenFileContentVerifies(t *testing.T) {
	raw, err := os.ReadFile(goldenCasesPath(t))
	if err != nil {
		t.Fatalf("read the golden cases: %v", err)
	}
	var golden struct {
		Cases []goldenCase `json:"cases"`
	}
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatalf("decode the golden cases: %v", err)
	}
	checked := 0
	for _, c := range golden.Cases {
		if c.Expected.Kind != "add_file" && c.Expected.Kind != "change_file" {
			continue
		}
		checked++
		t.Run(c.Name, func(t *testing.T) {
			file, err := repoverify.ParseRegistrationFile([]byte(c.Expected.FileContent))
			if err != nil {
				t.Fatalf("file content is not a valid registration file: %v", err)
			}
			r := c.Repository
			entry, ok := file.MatchEntry(r.InstanceURL, r.ForgeRepositoryID, r.Challenge)
			if !ok {
				t.Fatal("file content has no entry that matches the case's Repository")
			}
			want := r.Owners
			if len(want) == 0 && r.Registrant != "" {
				want = []string{r.Registrant}
			} else if len(want) == 0 {
				want = []string{c.Username}
			}
			if !slices.Equal(entry.Owners, want) {
				t.Fatalf("entry owners = %q, want %q", entry.Owners, want)
			}
		})
	}
	if checked == 0 {
		t.Fatal("no golden case has file guidance")
	}
}

// A report whose detection did not complete keeps the stored pull request,
// but a title or author without a number (left by an older API server that
// cleared only the number during a rolling update) is cleared.
func TestSetPullRequestKeepNeedsNumber(t *testing.T) {
	title, author := "Register", "octo-dev"
	current := &Repository{PullRequestTitle: &title, PullRequestAuthor: &author}
	next := &Repository{PullRequestTitle: &title, PullRequestAuthor: &author}
	setPullRequest(current, next, &Observation{Result: ResultFound}, decision{}, vfInstance)
	if next.PullRequestNumber != nil || next.PullRequestTitle != nil || next.PullRequestAuthor != nil {
		t.Fatal("kept a pull request title or author without a number")
	}
	number := int64(42)
	current.PullRequestNumber = &number
	next = &Repository{}
	setPullRequest(current, next, &Observation{Result: ResultFound}, decision{}, vfInstance)
	if next.PullRequestNumber == nil || *next.PullRequestNumber != 42 || next.PullRequestTitle == nil || *next.PullRequestTitle != title {
		t.Fatal("did not keep the stored pull request when pull_requests_read is false")
	}
}
