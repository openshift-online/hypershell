package platformServiceAccounts

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
	"google.golang.org/grpc/codes"
)

func eventList(names ...string) *[]string {
	out := append([]string{}, names...)
	return &out
}

// A subject failure carries the reason PLAT-DATA-25 names for it, or
// invalid_content, and the credentials are checked in request order with the
// PLAT-DATA-25 order within a subject.
// Verifies: PLAT-PSA-28, PLAT-PSA-24.03, PLAT-PSA-24.05
func TestCheckDeclaration_SubjectReasons(t *testing.T) {
	gitlab := func(name string) FederatedCredential {
		return FederatedCredential{Name: name, CIProviderID: "cp-gl", SubjectProjectPath: ptr("acme/app")}
	}
	github := func(name string, list *[]string) FederatedCredential {
		return FederatedCredential{Name: name, CIProviderID: "cp-gh", SubjectRepository: ptr("acme/app"), SubjectEvents: list}
	}
	tests := []struct {
		name        string
		credentials []FederatedCredential
		reason      string
		mention     string
	}{
		{"gitlab credential with events", []FederatedCredential{func() FederatedCredential {
			c := gitlab("gl")
			c.SubjectEvents = eventList("push")
			return c
		}()}, cisubject.CodeFieldNotSupported, `"gl"`},
		{"gitlab credential with workflow_ref", []FederatedCredential{func() FederatedCredential {
			c := gitlab("gl")
			c.SubjectWorkflowRef = ptr("acme/app/.gitlab-ci.yml@refs/heads/main")
			return c
		}()}, cisubject.CodeFieldNotSupported, "workflow_ref"},
		{"key the forge lacks wins over pull_request_target", []FederatedCredential{func() FederatedCredential {
			c := gitlab("gl")
			c.SubjectEvents = eventList("pull_request_target")
			return c
		}()}, cisubject.CodeFieldNotSupported, "events"},
		{"github credential with pull_request_target", []FederatedCredential{github("fullsend-main", eventList("issues", "pull_request_target"))}, cisubject.CodeEventNotAllowed, `"fullsend-main"`},
		{"pull_request_target wins over a malformed name", []FederatedCredential{github("main", eventList("Bad", "pull_request_target"))}, cisubject.CodeEventNotAllowed, "pull_request_target"},
		{"empty event list", []FederatedCredential{github("main", eventList())}, ReasonInvalidContent, "events"},
		{"duplicate events", []FederatedCredential{github("main", eventList("push", "push"))}, ReasonInvalidContent, `"push"`},
		{"malformed event name", []FederatedCredential{github("main", eventList("Push"))}, ReasonInvalidContent, `"Push"`},
		{"too many events", []FederatedCredential{github("main", func() *[]string {
			list := make([]string, 0, cisubject.MaxEvents+1)
			for i := 0; i <= cisubject.MaxEvents; i++ {
				list = append(list, "event_"+string(rune('a'+i)))
			}
			return &list
		}())}, ReasonInvalidContent, "events"},
		{"first invalid credential is reported (invalid_content first)", []FederatedCredential{
			github("first", eventList()), github("second", eventList("pull_request_target")),
		}, ReasonInvalidContent, `"first"`},
		{"first invalid credential is reported (event_not_allowed first)", []FederatedCredential{
			github("first", eventList("pull_request_target")), func() FederatedCredential {
				c := gitlab("second")
				c.SubjectEvents = eventList("push")
				return c
			}(),
		}, cisubject.CodeEventNotAllowed, `"first"`},
		{"valid credential before the invalid one", []FederatedCredential{
			github("first", eventList("push")), github("second", eventList("push", "push")),
		}, ReasonInvalidContent, `"second"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, forges, decl := importFixture()
			decl.FederatedCredentials = tt.credentials
			problem := checkDeclaration(false, &decl, repo, true, forges)
			if problem == nil {
				t.Fatal("checkDeclaration = nil, want a refusal")
			}
			code, reason := reasonOf(t, problem)
			if code != codes.InvalidArgument || reason != tt.reason {
				t.Fatalf("refusal = %s %q (%s), want InvalidArgument %q", code, reason, problem.message, tt.reason)
			}
			if !strings.Contains(problem.message, tt.mention) || !strings.Contains(problem.message, `"fullsend-hosted"`) {
				t.Fatalf("message %q does not name the account and %s", problem.message, tt.mention)
			}
		})
	}
}

// A github credential with a valid event list and an environment passes.
// Verifies: PLAT-PSA-24.06
func TestCheckDeclaration_AcceptsEvents(t *testing.T) {
	repo, forges, decl := importFixture()
	decl.FederatedCredentials[0].SubjectEnvironment = ptr("fullsend")
	decl.FederatedCredentials[0].SubjectEvents = eventList("issues", "push", "schedule", "workflow_dispatch", "workflow_run")
	if problem := checkDeclaration(false, &decl, repo, true, forges); problem != nil {
		t.Fatalf("checkDeclaration = %v, want nil", problem)
	}
}

func TestSubjectReason(t *testing.T) {
	for _, tt := range []struct {
		err  error
		want string
	}{
		{&cisubject.ValidationError{Code: cisubject.CodeFieldNotSupported}, "field_not_supported_by_provider"},
		{&cisubject.ValidationError{Code: cisubject.CodeEventNotAllowed}, "event_not_allowed"},
		{&cisubject.ValidationError{Key: "events", Reason: "bad"}, ReasonInvalidContent},
	} {
		if got := subjectReason(tt.err); got != tt.want {
			t.Fatalf("subjectReason(%v) = %q, want %q", tt.err, got, tt.want)
		}
	}
}

// The declared events keep their presence and are stored sorted.
// Verifies: PLAT-PSA-24.06
func TestCredentialsFromProto_Events(t *testing.T) {
	repo := "acme/app"
	in := []*pb.PlatformServiceAccountFederatedCredential{
		{Name: "unset", CiProviderId: "cp-gh", SubjectRepository: &repo},
		{Name: "empty", CiProviderId: "cp-gh", SubjectRepository: &repo, SubjectEvents: &pb.CISubjectEvents{}},
		{Name: "listed", CiProviderId: "cp-gh", SubjectRepository: &repo, SubjectEnvironment: ptr("fullsend"),
			SubjectEvents: &pb.CISubjectEvents{Names: []string{"workflow_run", "issues", "push", "schedule", "workflow_dispatch"}}},
	}
	out := credentialsFromProto(in)
	if len(out) != 3 {
		t.Fatalf("credentials = %v", out)
	}
	if out[0].SubjectEvents != nil {
		t.Fatalf("unset events = %v, want nil", *out[0].SubjectEvents)
	}
	if out[1].SubjectEvents == nil || len(*out[1].SubjectEvents) != 0 {
		t.Fatalf("empty events = %v, want a set, empty list", out[1].SubjectEvents)
	}
	want := []string{"issues", "push", "schedule", "workflow_dispatch", "workflow_run"}
	if out[2].SubjectEvents == nil || !reflect.DeepEqual(*out[2].SubjectEvents, want) {
		t.Fatalf("listed events = %v, want %v", out[2].SubjectEvents, want)
	}
	if out[2].SubjectEnvironment == nil || *out[2].SubjectEnvironment != "fullsend" {
		t.Fatalf("environment = %v", out[2].SubjectEnvironment)
	}
	// The request message is not reordered.
	if in[2].GetSubjectEvents().GetNames()[0] != "workflow_run" {
		t.Fatalf("request events were changed: %v", in[2].GetSubjectEvents().GetNames())
	}
}

// The same events in another order change nothing; other lists, and an
// update that omits the list, are changes.
// Verifies: PLAT-PSA-24.06
func TestDeclarationEqual_Events(t *testing.T) {
	_, _, decl := importFixture()
	current := &PlatformServiceAccount{
		Owners: []Owner{{Username: "user-a"}},
		FederatedCredentials: []FederatedCredential{{Name: "main", CIProviderID: "cp-gh", SubjectRepository: ptr("acme/app"),
			SubjectEnvironment: ptr("fullsend"), SubjectEvents: eventList("issues", "push", "schedule", "workflow_dispatch", "workflow_run")}},
	}
	owners := []resolvedOwner{{username: "user-a"}}
	decl.FederatedCredentials[0].SubjectEnvironment = ptr("fullsend")
	for _, tt := range []struct {
		name  string
		list  *[]string
		equal bool
	}{
		{"same order", eventList("issues", "push", "schedule", "workflow_dispatch", "workflow_run"), true},
		{"another order", eventList("workflow_run", "issues", "push", "schedule", "workflow_dispatch"), true},
		{"one event fewer", eventList("issues", "push", "schedule", "workflow_dispatch"), false},
		{"another event", eventList("issues", "push", "schedule", "workflow_dispatch", "release"), false},
		{"omitted", nil, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			decl.FederatedCredentials[0].SubjectEvents = tt.list
			if got := declarationEqual(current, decl, owners); got != tt.equal {
				t.Fatalf("declarationEqual = %v, want %v", got, tt.equal)
			}
		})
	}
	current.FederatedCredentials[0].SubjectEvents = nil
	decl.FederatedCredentials[0].SubjectEvents = nil
	if !declarationEqual(current, decl, owners) {
		t.Fatal("both unset reported as changed")
	}
	decl.FederatedCredentials[0].SubjectEvents = eventList("push")
	if declarationEqual(current, decl, owners) {
		t.Fatal("a list added to an unset credential reported as equal")
	}
}

// The gRPC presenter carries the sorted events when set and no message when
// not set.
// Verifies: PLAT-PSA-24.06
func TestAccountToProto_Events(t *testing.T) {
	account := &PlatformServiceAccount{FederatedCredentials: []FederatedCredential{
		{Name: "listed", CIProviderID: "cp-gh", SubjectRepository: ptr("acme/app"), SubjectEnvironment: ptr("fullsend"),
			SubjectEvents: eventList("workflow_run", "issues", "push")},
		{Name: "unset", CIProviderID: "cp-gh", SubjectRepository: ptr("acme/app")},
	}}
	out := accountToProto(account).GetFederatedCredentials()
	if len(out) != 2 {
		t.Fatalf("credentials = %v", out)
	}
	if got := out[0].GetSubjectEvents().GetNames(); !reflect.DeepEqual(got, []string{"issues", "push", "workflow_run"}) {
		t.Fatalf("events = %v", got)
	}
	if out[0].GetSubjectEnvironment() != "fullsend" {
		t.Fatalf("environment = %q", out[0].GetSubjectEnvironment())
	}
	if out[1].SubjectEvents != nil {
		t.Fatalf("unset events = %v, want nil", out[1].SubjectEvents)
	}
}

// The REST representation shows subject.events, sorted, only when set.
// Verifies: PLAT-PSA-24.06
func TestPresentFederatedCredentials_Events(t *testing.T) {
	body, err := json.Marshal(presentFederatedCredentials([]FederatedCredential{
		{Name: "listed", ProviderName: "github-actions", SubjectRepository: ptr("acme/app"), SubjectEnvironment: ptr("fullsend"),
			SubjectEvents: eventList("workflow_run", "issues", "push", "schedule", "workflow_dispatch")},
		{Name: "unset", ProviderName: "github-actions", SubjectRepository: ptr("acme/app")},
	}))
	if err != nil {
		t.Fatal(err)
	}
	var got []struct {
		Subject map[string]any `json:"subject"`
	}
	if err := json.Unmarshal(body, &got); err != nil || len(got) != 2 {
		t.Fatalf("representation = %s (%v)", body, err)
	}
	want := []any{"issues", "push", "schedule", "workflow_dispatch", "workflow_run"}
	if !reflect.DeepEqual(got[0].Subject["events"], want) || got[0].Subject["environment"] != "fullsend" {
		t.Fatalf("listed subject = %v, want events %v and environment fullsend", got[0].Subject, want)
	}
	if _, ok := got[1].Subject["events"]; ok {
		t.Fatalf("unset subject = %v, want no events key", got[1].Subject)
	}
}
