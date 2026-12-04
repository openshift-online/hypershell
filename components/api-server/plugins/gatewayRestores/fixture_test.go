package gatewayRestores_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	. "github.com/onsi/gomega"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
	"github.com/openshift-online/hypershell/components/api-server/plugins/agentWorkspaces"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gatewayBackups"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gatewayRestores"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/hypershell/components/api-server/plugins/managedClusters"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	"github.com/openshift-online/hypershell/components/api-server/plugins/serviceAccounts"
	"github.com/openshift-online/hypershell/components/api-server/plugins/users"
	"github.com/openshift-online/hypershell/components/api-server/plugins/workspaceMemberships"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	"gorm.io/gorm"
)

var backupCapabilities = []string{"network/public", "provider/ibm", backupcontract.CapabilityGatewayBackup}

type bearer struct{ token string }

func (b bearer) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	return map[string]string{"authorization": "Bearer " + b.token}, nil
}
func (bearer) RequireTransportSecurity() bool { return false }

func envServices() *environments.Services { return &environments.Environment().Services }

func session() *gorm.DB {
	return environments.Environment().Database.SessionFactory.New(context.Background())
}

func short() string { return strings.ToLower(api.NewID())[:10] }

type cluster struct {
	id   string
	name string
}

func registerCluster(capabilities ...string) cluster {
	suffix := strings.ToLower(api.NewID())
	name := "mc-" + suffix
	c, _, svcErr := managedClusters.Service(envServices()).Register(context.Background(), name, capabilities, "cp-"+suffix, nil)
	Expect(svcErr).To(BeNil(), "register %s", name)
	return cluster{id: c.ID, name: name}
}

// restoreFixture is a gateway on cluster a with an owner binding, two service
// accounts (one expired), and a workspace membership of the live account; a
// Succeeded backup of it; and, when deleted is set, its finalized deletion.
type restoreFixture struct {
	a, b             cluster
	gatewayID        string
	namespace        string
	backupID         string
	ownerUserID      string
	bindingID        string
	accountID        string
	expiredAccountID string
	workspaceID      string
	membershipID     string
	otherMembership  string
	snapshot         *gatewayBackups.Snapshot
}

func newRestoreFixture(t *testing.T, deleted bool) *restoreFixture {
	t.Helper()
	ctx := context.Background()
	f := &restoreFixture{a: registerCluster(backupCapabilities...), b: registerCluster(backupCapabilities...)}

	placement := `{"selector":["provider/ibm","network/public"],"excludedSelector":["runtime/kata"]}`
	oidc := `{"issuer":"https://keycloak.example/realms/hypershell","client_id":"gw-client","audience":"gw-audience"}`
	name, mode, bundle, phase, healthy := "gw-"+short(), "managed", "bundle-1", "Running", "Healthy"
	image := "quay.io/example/gateway:1"
	gw := &gateways.Gateway{
		Name: name, ClusterId: f.a.id, Placement: &placement, Oidc: &oidc, WorkspaceMode: &mode,
		TargetBundle: &bundle, Phase: &phase, Status: &healthy, Image: &image,
	}
	created, err := gateways.NewGatewayDao(&environments.Environment().Database.SessionFactory).Create(ctx, gw)
	Expect(err).NotTo(HaveOccurred())
	f.gatewayID, f.namespace = created.ID, created.Namespace

	userID, svcErr := users.Service(envServices()).UpsertByUsername(ctx, "owner-"+short(), nil, nil)
	Expect(svcErr).NotTo(HaveOccurred())
	f.ownerUserID = userID
	Expect(roleBindings.Service(envServices()).CreateGatewayOwnerBinding(ctx, userID, f.gatewayID)).To(Succeed())
	bindings, svcErr := roleBindings.Service(envServices()).BindingsForGateway(ctx, f.gatewayID)
	Expect(svcErr).To(BeNil())
	Expect(bindings).To(HaveLen(1))
	f.bindingID = bindings[0].ID

	dao := serviceAccounts.NewServiceAccountDao(&environments.Environment().Database.SessionFactory)
	f.accountID = api.NewID()
	Expect(dao.Create(ctx, &serviceAccounts.OpenShellGatewayServiceAccount{
		Meta: api.Meta{ID: f.accountID}, GatewayID: f.gatewayID, Name: "ci", CredentialType: serviceAccounts.CredentialTypeClientSecret,
		Role: serviceAccounts.RoleUser, Status: serviceAccounts.StatusReady, CreatedByUserID: userID,
		KeycloakClientID: "hs-sa-" + f.gatewayID + "-" + f.accountID, KeycloakClientUUID: "old-uuid-1",
		Subject: "old-subject-1", ExpiresAt: time.Now().Add(30 * 24 * time.Hour),
	})).To(Succeed())
	f.expiredAccountID = api.NewID()
	Expect(dao.Create(ctx, &serviceAccounts.OpenShellGatewayServiceAccount{
		Meta: api.Meta{ID: f.expiredAccountID}, GatewayID: f.gatewayID, Name: "old", CredentialType: serviceAccounts.CredentialTypeClientSecret,
		Role: serviceAccounts.RoleUser, Status: serviceAccounts.StatusExpired, CreatedByUserID: userID,
		KeycloakClientID: "hs-sa-" + f.gatewayID + "-" + f.expiredAccountID, KeycloakClientUUID: "old-uuid-2",
		Subject: "old-subject-2", ExpiresAt: time.Now().Add(-time.Hour),
	})).To(Succeed())

	workspace := &agentWorkspaces.AgentWorkspace{AgentRuntimeId: "ar-" + short(), GatewayId: f.gatewayID, Name: "dev"}
	Expect(session().Create(workspace).Error).NotTo(HaveOccurred())
	f.workspaceID = workspace.ID
	membership := &workspaceMemberships.WorkspaceMembership{WorkspaceId: workspace.ID, Subject: "old-subject-1", Role: "member"}
	Expect(session().Create(membership).Error).NotTo(HaveOccurred())
	f.membershipID = membership.ID
	// The same subject in another gateway's workspace must not move.
	otherWorkspace := &agentWorkspaces.AgentWorkspace{AgentRuntimeId: "ar-" + short(), GatewayId: "gw-other-" + short(), Name: "dev"}
	Expect(session().Create(otherWorkspace).Error).NotTo(HaveOccurred())
	other := &workspaceMemberships.WorkspaceMembership{WorkspaceId: otherWorkspace.ID, Subject: "old-subject-1", Role: "member"}
	Expect(session().Create(other).Error).NotTo(HaveOccurred())
	f.otherMembership = other.ID

	backups := gatewayBackups.Service(envServices())
	backup, svcErr := backups.Create(ctx, f.gatewayID)
	Expect(svcErr).To(BeNil())
	f.backupID = backup.ID
	_, svcErr = backups.UpdateStatus(ctx, backup.ID, gatewayBackups.StatusUpdate{Phase: gatewayBackups.PhaseRunning})
	Expect(svcErr).To(BeNil())
	f.snapshot, svcErr = backups.Snapshot(ctx, backup.ID)
	Expect(svcErr).To(BeNil())
	_, svcErr = backups.UpdateStatus(ctx, backup.ID, gatewayBackups.StatusUpdate{Phase: gatewayBackups.PhaseSucceeded})
	Expect(svcErr).To(BeNil())

	if deleted {
		f.deleteGateway(true)
	}
	return f
}

func (f *restoreFixture) deleteGateway(finalize bool) {
	ctx := context.Background()
	svc := gateways.Service(envServices())
	Expect(svc.Delete(ctx, f.gatewayID)).To(BeNil())
	if finalize {
		Expect(svc.FinalizeDeletion(ctx, f.gatewayID)).To(BeNil())
	}
}

// restoreClient is a gRPC client of GatewayRestoreService. Authorization is off
// in this package, so any authenticated caller reaches the handlers.
func restoreClient(t *testing.T, h *test.Helper) pb.GatewayRestoreServiceClient {
	t.Helper()
	token := h.CreateJWTStringWithClaims(h.NewRandAccount(), nil)
	conn, err := grpc.NewClient(h.GRPCAddress(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithPerRPCCredentials(bearer{token: token}))
	Expect(err).NotTo(HaveOccurred())
	t.Cleanup(func() { _ = conn.Close() })
	return pb.NewGatewayRestoreServiceClient(conn)
}

// restorePath is the forward phase order the API server accepts.
var restorePath = []string{
	gatewayRestores.PhasePending, gatewayRestores.PhaseVerifying, gatewayRestores.PhaseRestoring,
	gatewayRestores.PhaseChecking, gatewayRestores.PhaseSucceeded,
}

// setPhase moves a restore to phase the way the control plane does: through
// each forward phase in order, or straight to Failed.
func setPhase(client pb.GatewayRestoreServiceClient, id, phase string) {
	ctx := context.Background()
	steps := []string{phase}
	if phase != gatewayRestores.PhaseFailed {
		current, err := client.GetGatewayRestore(ctx, &pb.GetGatewayRestoreRequest{Id: id})
		Expect(err).NotTo(HaveOccurred())
		from, to := slices.Index(restorePath, current.GetGatewayRestore().GetPhase()), slices.Index(restorePath, phase)
		if from >= 0 && to > from {
			steps = restorePath[from+1 : to+1]
		}
	}
	for _, step := range steps {
		_, err := client.UpdateGatewayRestoreStatus(ctx, &pb.UpdateGatewayRestoreStatusRequest{Id: id, Phase: step})
		Expect(err).NotTo(HaveOccurred(), "set restore %s to %s", id, step)
	}
}

func statusOf(resp *http.Response) int {
	if resp == nil {
		return 0
	}
	return resp.StatusCode
}

func strPtr(s string) *string { return &s }

func sandboxesJSON(entries ...string) string {
	parts := make([]string, 0, len(entries))
	for _, e := range entries {
		ws, rest, _ := strings.Cut(e, "/")
		name, state, _ := strings.Cut(rest, ":")
		parts = append(parts, fmt.Sprintf(`{"workspace":%q,"name":%q,"rebuild_state":%q}`, ws, name, state))
	}
	return "[" + strings.Join(parts, ",") + "]"
}
