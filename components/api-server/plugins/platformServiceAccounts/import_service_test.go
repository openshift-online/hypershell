package platformServiceAccounts

import (
	"strings"
	"testing"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func ptr[T any](v T) *T { return &v }

func importFixture() (*importRepository, map[string]string, importDeclaration) {
	repo := &importRepository{ID: "r1", URL: "https://github.com/acme/app", Provider: "github"}
	forges := map[string]string{"cp-gh": "github", "cp-gl": "gitlab"}
	decl := importDeclaration{
		Name: "fullsend-hosted", Owners: []string{"user-a"},
		FederatedCredentials: []FederatedCredential{{Name: "main", CIProviderID: "cp-gh", SubjectRepository: ptr("acme/app")}},
	}
	return repo, forges, decl
}

func reasonOf(t *testing.T, err error) (codes.Code, string) {
	t.Helper()
	st := status.Convert(err)
	for _, detail := range st.Details() {
		if info, ok := detail.(*errdetails.ErrorInfo); ok {
			if info.GetDomain() != ImportErrorDomain {
				t.Fatalf("domain = %q", info.GetDomain())
			}
			return st.Code(), info.GetReason()
		}
	}
	return st.Code(), ""
}

// Verifies: PLAT-PSA-28.01
func TestCheckDeclaration_AcceptsSelfTrustingAccount(t *testing.T) {
	repo, forges, decl := importFixture()
	decl.FederatedCredentials[0].SubjectRepository = ptr("ACME/App")
	if problem := checkDeclaration(true, &decl, repo, true, forges); problem != nil {
		t.Fatalf("checkDeclaration = %v, want nil", problem)
	}
}

// Each refusal carries its gRPC code and ErrorInfo reason, in the order of
// the PLAT-PSA-28 table, and names the account and the failing item.
// Verifies: PLAT-PSA-28.02
func TestCheckDeclaration_OrderAndReasons(t *testing.T) {
	tests := []struct {
		name    string
		create  bool
		blocked bool
		mutate  func(*importDeclaration)
		code    codes.Code
		reason  string
		mention string
	}{
		{"foreign repository", true, false, func(d *importDeclaration) { d.FederatedCredentials[0].SubjectRepository = ptr("acme/other") }, codes.PermissionDenied, ReasonForeignRepository, `"main"`},
		{"forge differs from the repository provider", true, false, func(d *importDeclaration) {
			d.FederatedCredentials[0] = FederatedCredential{Name: "gl", CIProviderID: "cp-gl", SubjectProjectPath: ptr("acme/app")}
		}, codes.PermissionDenied, ReasonForeignRepository, `"gl"`},
		{"repository not verified wins over a manifest break", true, true, func(d *importDeclaration) { d.Owners = nil }, codes.FailedPrecondition, ReasonRepositoryNotVerified, `"fullsend-hosted"`},
		{"name missing on create", true, false, func(d *importDeclaration) { d.Name = " " }, codes.InvalidArgument, ReasonInvalidManifest, "name"},
		{"no owners", true, false, func(d *importDeclaration) { d.Owners = nil }, codes.InvalidArgument, ReasonInvalidManifest, "owners"},
		{"duplicate owners ignore case", false, false, func(d *importDeclaration) { d.Owners = []string{"Dana", "dana"} }, codes.InvalidArgument, ReasonInvalidManifest, `"dana"`},
		{"too many owners", true, false, func(d *importDeclaration) {
			d.Owners = nil
			for i := 0; i < MaxOwners+1; i++ {
				d.Owners = append(d.Owners, "user-"+string(rune('a'+i)))
			}
		}, codes.InvalidArgument, ReasonInvalidManifest, "owners"},
		{"manifest break wins over content", true, false, func(d *importDeclaration) { d.Owners = nil; d.CostCenter = ptr("bad value") }, codes.InvalidArgument, ReasonInvalidManifest, "owners"},
		{"cost center format", true, false, func(d *importDeclaration) { d.CostCenter = ptr("bad value") }, codes.InvalidArgument, ReasonInvalidContent, "cost_center"},
		{"no credentials", true, false, func(d *importDeclaration) { d.FederatedCredentials = nil }, codes.InvalidArgument, ReasonInvalidContent, "federated_credentials"},
		{"credential name format", true, false, func(d *importDeclaration) { d.FederatedCredentials[0].Name = "Main-" }, codes.InvalidArgument, ReasonInvalidContent, `"Main-"`},
		{"duplicate credential name", true, false, func(d *importDeclaration) {
			d.FederatedCredentials = append(d.FederatedCredentials, d.FederatedCredentials[0])
		}, codes.InvalidArgument, ReasonInvalidContent, `"main"`},
		{"unknown provider", true, false, func(d *importDeclaration) { d.FederatedCredentials[0].CIProviderID = "missing" }, codes.InvalidArgument, ReasonInvalidContent, `"main"`},
		{"subject key the forge does not define", true, false, func(d *importDeclaration) { d.FederatedCredentials[0].SubjectProjectPath = ptr("acme/app") }, codes.InvalidArgument, "field_not_supported_by_provider", "project_path"},
		{"subject lacks the required key", true, false, func(d *importDeclaration) { d.FederatedCredentials[0].SubjectRepository = nil }, codes.InvalidArgument, ReasonInvalidContent, "repository"},
		{"content break wins over foreign repository", true, false, func(d *importDeclaration) {
			d.FederatedCredentials[0].SubjectRepository = ptr("acme/other")
			d.CostCenter = ptr("bad value")
		}, codes.InvalidArgument, ReasonInvalidContent, "cost_center"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, forges, decl := importFixture()
			tt.mutate(&decl)
			problem := checkDeclaration(tt.create, &decl, repo, !tt.blocked, forges)
			if problem == nil {
				t.Fatal("checkDeclaration = nil, want a refusal")
			}
			code, reason := reasonOf(t, problem)
			if code != tt.code || reason != tt.reason {
				t.Fatalf("refusal = %s %q (%s), want %s %q", code, reason, problem.message, tt.code, tt.reason)
			}
			if !strings.Contains(problem.message, tt.mention) {
				t.Fatalf("message %q does not name %s", problem.message, tt.mention)
			}
		})
	}
}

// Optional declared fields that are empty clear the stored value.
func TestCheckDeclaration_EmptyOptionalClears(t *testing.T) {
	repo, forges, decl := importFixture()
	decl.Description, decl.CostCenter = ptr(""), ptr("")
	if problem := checkDeclaration(false, &decl, repo, true, forges); problem != nil {
		t.Fatalf("checkDeclaration = %v", problem)
	}
	if decl.Description != nil || decl.CostCenter != nil {
		t.Fatalf("empty optional fields were kept: %v %v", decl.Description, decl.CostCenter)
	}
}

// An update equal to the stored state writes nothing.
// Verifies: PLAT-PSA-28
func TestDeclarationEqual(t *testing.T) {
	_, _, decl := importFixture()
	current := &PlatformServiceAccount{
		Owners:               []Owner{{Username: "User-A"}},
		FederatedCredentials: []FederatedCredential{{Name: "main", CIProviderID: "cp-gh", SubjectRepository: ptr("acme/app")}},
	}
	owners := []resolvedOwner{{username: "user-a"}}
	if !declarationEqual(current, decl, owners) {
		t.Fatal("equal declaration reported as changed")
	}
	decl.Description = ptr("new")
	if declarationEqual(current, decl, owners) {
		t.Fatal("changed description reported as equal")
	}
	decl.Description = nil
	decl.FederatedCredentials[0].SubjectRef = ptr("refs/heads/main")
	if declarationEqual(current, decl, owners) {
		t.Fatal("changed credential reported as equal")
	}
}

// A refusal without a reason carries no ErrorInfo.
func TestImportError_NoReason(t *testing.T) {
	code, reason := reasonOf(t, importUnavailable("the identity directory is not available"))
	if code != codes.Unavailable || reason != "" {
		t.Fatalf("got %s %q", code, reason)
	}
}
