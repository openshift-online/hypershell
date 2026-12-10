package authz_test

import (
	"context"
	"io"
	"testing"
	"time"

	. "github.com/onsi/gomega"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/test"
)

// testWatchProbe bounds the first receive of an authorized watch, which has
// no event to deliver.
const testWatchProbe = 2 * time.Second

// identityCalls makes every call of PlatformServiceAccountIdentityService
// and returns their status codes. The watch code is the code of its first
// receive, so an authorized watch reports DeadlineExceeded or OK.
func identityCalls(client pb.PlatformServiceAccountIdentityServiceClient) []codes.Code {
	ctx := context.Background()
	_, listErr := client.ListImportedPlatformServiceAccounts(ctx, &pb.ListImportedPlatformServiceAccountsRequest{})
	_, reportErr := client.ReportPlatformServiceAccountIdentity(ctx, &pb.ReportPlatformServiceAccountIdentityRequest{
		Id:        "missing-account",
		Condition: &pb.PlatformServiceAccountCondition{Type: "IdentityReady", Status: "True", Reason: "Reconciled", ObservedGeneration: 1},
	})
	watchCtx, cancel := context.WithTimeout(ctx, testWatchProbe)
	defer cancel()
	watchCode := codes.OK
	stream, err := client.WatchImportedPlatformServiceAccounts(watchCtx, &pb.WatchImportedPlatformServiceAccountsRequest{})
	if err != nil {
		watchCode = status.Code(err)
	} else if _, err := stream.Recv(); err != nil && err != io.EOF {
		watchCode = status.Code(err)
	}
	return []codes.Code{status.Code(listErr), status.Code(reportErr), watchCode}
}

// Only a registered control-plane identity may call the identity reconciler
// service of imported accounts; a user, a platform:admin included, gets
// PermissionDenied on every method.
// Verifies: PLAT-PSA-29, SEC-RBAC-09
func TestPlatformServiceAccountIdentityServiceIsControlPlaneOnly(t *testing.T) {
	RegisterTestingT(t)
	h, client := test.RegisterIntegration(t)

	admin := newPrincipal(t, h, "psa-identity-admin-"+short(), realmRoles("platform:admin", "gateway:creator"))
	user := newPrincipal(t, h, "psa-identity-user-"+short(), realmRoles("gateway:creator"))
	for _, caller := range []principal{admin, user} {
		for i, code := range identityCalls(pb.NewPlatformServiceAccountIdentityServiceClient(caller.conn)) {
			Expect(code).To(Equal(codes.PermissionDenied), "%s call %d", caller.name, i)
		}
	}

	spoke := registerSpoke(t, h, client)
	codesOf := identityCalls(pb.NewPlatformServiceAccountIdentityServiceClient(spoke.conn))
	Expect(codesOf[0]).To(Equal(codes.OK), "list by a registered control plane")
	Expect(codesOf[1]).To(Equal(codes.NotFound), "report of a missing account by a registered control plane")
	Expect(codesOf[2]).To(BeElementOf(codes.OK, codes.DeadlineExceeded), "watch by a registered control plane")
}
