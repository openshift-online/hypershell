package reconciler

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"google.golang.org/grpc/codes"
)

// psaEventsManifest declares fullsend-hosted with the credential fullsend-main
// of provider, whose subject has the given extra lines (already indented).
func psaEventsManifest(provider, subjectLines string) string {
	return `apiVersion: hypershell.redhat.io/v1
kind: PlatformServiceAccount
metadata:
  name: fullsend-hosted
spec:
  owners: [user-a]
  federated_credentials:
    - name: fullsend-main
      provider: ` + provider + `
      subject:
` + subjectLines
}

const psaGitHubSubject = "        repository: openshift-online/hypershell\n"

// storeSorted mimics the API server, which stores every event list sorted
// (PLAT-DATA-25).
func storeSorted(account *pb.PlatformServiceAccount) {
	for _, c := range account.GetFederatedCredentials() {
		if c.GetSubjectEvents() != nil {
			names := append([]string(nil), c.GetSubjectEvents().GetNames()...)
			sort.Strings(names)
			c.SubjectEvents = &pb.CISubjectEvents{Names: names}
		}
	}
}

// Verifies: PLAT-PSA-24.06
func TestPSAImport_ListedEventsImported(t *testing.T) {
	h := newPSAHarness(t, psaEventsManifest("github-actions", psaGitHubSubject+
		"        environment: fullsend\n        events: [workflow_run, issues, push, schedule, workflow_dispatch]\n"))
	h.pass()

	account := h.writer.byName("fullsend-hosted")
	if account == nil {
		t.Fatalf("fullsend-hosted was not created; status = %q", h.repo.GetStatus())
	}
	creds := account.GetFederatedCredentials()
	if len(creds) != 1 {
		t.Fatalf("federated credentials = %+v, want one", creds)
	}
	if got := creds[0].GetSubjectEnvironment(); got != "fullsend" {
		t.Errorf("subject_environment = %q, want fullsend", got)
	}
	want := []string{"workflow_run", "issues", "push", "schedule", "workflow_dispatch"}
	if got := creds[0].GetSubjectEvents().GetNames(); !reflect.DeepEqual(got, want) {
		t.Errorf("subject_events sent = %v, want the declared list %v", got, want)
	}

	// The server stores the list sorted; a second pass over the same
	// declaration changes nothing.
	storeSorted(account)
	writes := h.writer.writes()
	if err := h.r.reconcileRepository(t.Context(), h.repo, passOptions{force: true}); err != nil {
		t.Fatalf("forced reconcile error = %v", err)
	}
	if h.writer.writes() != writes {
		t.Errorf("second pass wrote: creates=%v updates=%v", h.writer.creates, h.writer.updates)
	}
}

// A changed event list, and a removed one, update the account (PLAT-PSA-28:
// the import replaces the whole subject).
func TestPSAImport_ChangedOrRemovedEventsUpdate(t *testing.T) {
	h := newPSAHarness(t, psaEventsManifest("github-actions", psaGitHubSubject+"        events: [issues, push]\n"))
	h.pass()
	storeSorted(h.writer.byName("fullsend-hosted"))

	h.setDocs(psaEventsManifest("github-actions", psaGitHubSubject+"        events: [issues]\n"))
	if err := h.r.reconcileRepository(t.Context(), h.repo, passOptions{force: true}); err != nil {
		t.Fatalf("reconcile error = %v", err)
	}
	if len(h.writer.updates) != 1 {
		t.Fatalf("updates = %v, want one update for the changed list", h.writer.updates)
	}

	h.setDocs(psaEventsManifest("github-actions", psaGitHubSubject))
	if err := h.r.reconcileRepository(t.Context(), h.repo, passOptions{force: true}); err != nil {
		t.Fatalf("reconcile error = %v", err)
	}
	if len(h.writer.updates) != 2 {
		t.Fatalf("updates = %v, want a second update that removes the list", h.writer.updates)
	}
	if got := h.writer.byName("fullsend-hosted").GetFederatedCredentials()[0].SubjectEvents; got != nil {
		t.Errorf("subject_events = %v, want none after the manifest dropped events", got)
	}
}

// Verifies: PLAT-PSA-24.05
func TestPSAImport_PullRequestTargetRefused(t *testing.T) {
	h := newPSAHarness(t, psaEventsManifest("github-actions", psaGitHubSubject+"        events: [issues, push]\n"))
	h.pass()
	account := h.writer.byName("fullsend-hosted")
	if account == nil {
		t.Fatalf("fullsend-hosted was not created; status = %q", h.repo.GetStatus())
	}

	h.setDocs(psaEventsManifest("github-actions", psaGitHubSubject+"        events: [issues, pull_request_target]\n"))
	h.fetcher.revision = "sha-2" // a new commit, so the periodic pass reads the content
	h.pass()
	lines := h.statusLines()
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "PlatformServiceAccount/fullsend-hosted: event_not_allowed: ") ||
		!strings.Contains(lines[0], "fullsend-main") {
		t.Fatalf("status = %q, want one event_not_allowed line naming fullsend-main", h.repo.GetStatus())
	}
	if strings.Count(lines[0], "event_not_allowed") != 1 {
		t.Errorf("status line %q names the reason more than once", lines[0])
	}
	if len(h.writer.updates) != 0 {
		t.Errorf("updates = %v, want none", h.writer.updates)
	}
	if got := account.GetFederatedCredentials()[0].GetSubjectEvents().GetNames(); !reflect.DeepEqual(got, []string{"issues", "push"}) {
		t.Errorf("stored subject_events = %v, want [issues push] kept", got)
	}
}

// Refusal reason field_not_supported_by_provider.
// Verifies: PLAT-PSA-24
func TestPSAImport_KeyNotDefinedForForgeRefused(t *testing.T) {
	cases := []struct {
		name, manifest, want string
	}{
		{"events on gitlab", psaEventsManifest("gitlab-ci", "        project_path: openshift-online/hypershell\n        events: [push]\n"), "subject.events"},
		{"workflow_ref on gitlab", psaEventsManifest("gitlab-ci", "        project_path: openshift-online/hypershell\n        workflow_ref: x\n"), "subject.workflow_ref"},
		{"project_path on github", psaEventsManifest("github-actions", psaGitHubSubject+"        project_path: x/y\n"), "subject.project_path"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newPSAHarness(t, c.manifest)
			h.pass()
			if len(h.writer.creates) != 0 {
				t.Fatalf("creates = %v, want none", h.writer.creates)
			}
			lines := h.statusLines()
			if len(lines) != 1 || !strings.HasPrefix(lines[0], "PlatformServiceAccount/fullsend-hosted: field_not_supported_by_provider: ") ||
				!strings.Contains(lines[0], "fullsend-main") || !strings.Contains(lines[0], c.want) {
				t.Errorf("status = %q, want field_not_supported_by_provider naming fullsend-main and %s", h.repo.GetStatus(), c.want)
			}
		})
	}
}

// Malformed events values are invalid_content, not silently dropped.
func TestPSAImport_MalformedEventsInvalidContent(t *testing.T) {
	for name, lines := range map[string]string{
		"not a list":   "        events: push\n",
		"not a string": "        events: [push, 3]\n",
		"empty list":   "        events: []\n",
	} {
		t.Run(name, func(t *testing.T) {
			h := newPSAHarness(t, psaEventsManifest("github-actions", psaGitHubSubject+lines))
			h.pass()
			if len(h.writer.creates) != 0 {
				t.Fatalf("creates = %v, want none", h.writer.creates)
			}
			if !strings.Contains(h.repo.GetStatus(), "invalid_content: ") || !strings.Contains(h.repo.GetStatus(), "subject.events") {
				t.Errorf("status = %q, want invalid_content naming subject.events", h.repo.GetStatus())
			}
		})
	}
}

// When the API server refuses with a subject reason code, the status line
// uses that code, from either the ErrorInfo reason or the message prefix of an
// invalid_content refusal (PLAT-PSA-27 refusal 6, Reporting).
func TestPSAImport_APISubjectRefusalReason(t *testing.T) {
	cases := []struct {
		name, reason, message, want string
	}{
		{"errorinfo reason", "event_not_allowed", `event_not_allowed: platform service account "fullsend-hosted": credential "fullsend-main": subject.events: pull_request_target can never be listed`, "event_not_allowed"},
		{"message prefix", "invalid_content", `field_not_supported_by_provider: credential "fullsend-main": subject.events: is not defined for forge gitlab`, "field_not_supported_by_provider"},
		{"inner code", "invalid_content", `platform service account "fullsend-hosted": credential "fullsend-main": event_not_allowed: subject.events: pull_request_target can never be listed`, "event_not_allowed"},
		{"other content", "invalid_content", `platform service account "fullsend-hosted": cost_center: bad`, "invalid_content"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newPSAHarness(t, psaEventsManifest("github-actions", psaGitHubSubject))
			h.writer.createErr["fullsend-hosted"] = refusal(codes.InvalidArgument, c.reason, c.message)
			h.pass()
			lines := h.statusLines()
			if len(lines) != 1 || !strings.HasPrefix(lines[0], "PlatformServiceAccount/fullsend-hosted: "+c.want+": ") {
				t.Fatalf("status = %q, want one %s line", h.repo.GetStatus(), c.want)
			}
			if strings.Count(lines[0], c.want) != 1 {
				t.Errorf("status line %q names the reason more than once", lines[0])
			}
		})
	}
}
