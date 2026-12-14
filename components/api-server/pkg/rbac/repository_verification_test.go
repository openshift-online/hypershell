package rbac

import (
	"net/http"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
)

const reportRepositoryObservationMethod = "/hypershell.v1.RepositoryService/ReportRepositoryObservation"

// The import reconciler of the Pending Repository R1, whose import_allowed is
// false, is refused every create and update of an importable Kind with
// FailedPrecondition "repository_not_verified..."; a delete stays authorized.
// Verifies: SEC-RBAC-09.11
func TestAuthorizeControlPlaneGRPC_ImportGateRefusesNotAllowedRepository(t *testing.T) {
	imports := fakeImportResolver{
		known:      map[string]bool{"R1": true},
		notAllowed: map[string]bool{"R1": true},
	}
	for _, method := range []string{
		"/hypershell.v1.SandboxTemplateService/CreateSandboxTemplate",
		"/hypershell.v1.SandboxTemplateService/UpdateSandboxTemplate",
		"/hypershell.v1.GatewayService/CreateGateway",
	} {
		t.Run(method, func(t *testing.T) {
			err := authorizeControlPlaneGRPC(importCtx("R1"), "cluster-1", method, nil, nil, imports)
			st, _ := status.FromError(err)
			if st.Code() != codes.FailedPrecondition {
				t.Fatalf("code = %s, want FailedPrecondition", st.Code())
			}
			if !strings.HasPrefix(st.Message(), "repository_not_verified") {
				t.Fatalf("message = %q, want prefix repository_not_verified", st.Message())
			}
		})
	}

	t.Run("DeleteSandboxTemplate is authorized", func(t *testing.T) {
		err := authorizeControlPlaneGRPC(importCtx("R1"), "cluster-1",
			"/hypershell.v1.SandboxTemplateService/DeleteSandboxTemplate", nil, nil, imports)
		if err != nil {
			t.Fatalf("DeleteSandboxTemplate = %v, want authorized", err)
		}
	})

	t.Run("the same writes pass once import is allowed", func(t *testing.T) {
		allowed := fakeImportResolver{known: map[string]bool{"R1": true}}
		err := authorizeControlPlaneGRPC(importCtx("R1"), "cluster-1",
			"/hypershell.v1.SandboxTemplateService/CreateSandboxTemplate", nil, nil, allowed)
		if err != nil {
			t.Fatalf("CreateSandboxTemplate with import allowed = %v, want authorized", err)
		}
	})
}

// Only the control plane that reconciles R1 may report an observation for R1:
// a platform:admin user and a control plane carrying the import metadata of
// R2 both get PermissionDenied before any handler runs.
// Verifies: PLAT-DATA-40.07
func TestReportRepositoryObservationOnlyByTheReconcilingControlPlane(t *testing.T) {
	req := &pb.ReportRepositoryObservationRequest{Id: "R1"}
	imports := fakeImportResolver{known: map[string]bool{"R1": true, "R2": true}}

	if got := status.Code(authorizeUserGRPC(reportRepositoryObservationMethod, req, []BindingSummary{adminBinding})); got != codes.PermissionDenied {
		t.Fatalf("platform:admin user = %s, want PermissionDenied", got)
	}
	if got := status.Code(authorizeControlPlaneGRPC(importCtx("R2"), "cluster-1", reportRepositoryObservationMethod, req, nil, imports)); got != codes.PermissionDenied {
		t.Fatalf("control plane with R2 metadata = %s, want PermissionDenied", got)
	}
	if got := status.Code(authorizeControlPlaneGRPC(importCtx("R1"), "cluster-1", reportRepositoryObservationMethod, req, nil, imports)); got != codes.OK {
		t.Fatalf("control plane with R1 metadata = %s, want OK", got)
	}
}

// The middleware gate of the ext repositories routes: a caller with no role
// (an owner without gateway:creator) is refused a PATCH and a verification
// request, while a delete passes the gate for the handler to decide.
// Verifies: PLAT-DATA-41.04, SEC-RBAC-19.06
func TestRepositoryGateOwnerWithoutRole(t *testing.T) {
	resource, id := extractResourceInfoFromPath("/api/hypershell/ext/repositories/R1/verify")
	if resource != "repositories" || id != "R1" {
		t.Fatalf("verify path resolves to %q/%q, want repositories/R1", resource, id)
	}
	if isAuthorized(http.MethodGet, "repositories", "R1", "", nil, nil, true) {
		t.Fatal("GET by a caller with no role passed the gate")
	}
	if isAuthorized(http.MethodPatch, "repositories", "R1", "", nil, nil, true) {
		t.Fatal("PATCH by a caller with no role passed the gate")
	}
	if isAuthorized(http.MethodPost, resource, id, "", nil, nil, true) {
		t.Fatal("verification request by a caller with no role passed the gate")
	}
	if !isAuthorized(http.MethodDelete, "repositories", "R1", "", nil, nil, true) {
		t.Fatal("DELETE by a caller with no role was refused by the gate; the handler decides it")
	}
	if !isAuthorized(http.MethodPatch, "repositories", "R1", "", []BindingSummary{creatorBinding}, nil, true) {
		t.Fatal("PATCH by a gateway:creator was refused by the gate")
	}
}

// The middleware gate refuses a Repository create and list by a caller with
// no role (no realm default role), and passes them for a gateway:creator and
// a platform:admin.
// Verifies: SEC-RBAC-19.07, PLAT-DATA-41.11
func TestRepositoryGateCreateNeedsCreator(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodGet} {
		if isAuthorized(method, "repositories", "", "", nil, nil, true) {
			t.Fatalf("%s /repositories by a caller with no role passed the gate", method)
		}
		for _, b := range []BindingSummary{creatorBinding, adminBinding} {
			if !isAuthorized(method, "repositories", "", "", []BindingSummary{b}, nil, true) {
				t.Fatalf("%s /repositories by %s was refused by the gate", method, b.RoleName)
			}
		}
	}
}
