package serviceaccountprovisioner

import (
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/provisioner/v1"
)

// Verifies: GTW-BKP-11.01
// RestoreServiceAccountClients reaches the provisioner with the backed-up
// secret and, for an expired account, disabled; both reach the provider.
func TestProvisionForwardsRestoredSecretAndDisabled(t *testing.T) {
	provider := &fakeProvider{configured: true, secret: "restored-secret"}
	server := NewServer(provider)
	_, err := server.Provision(t.Context(), &pb.ProvisionRequest{
		Spec:         &pb.ServiceAccountSpec{ClientId: "client-id", GatewayId: "gateway-id", Role: "openshell-user"},
		ClientSecret: "restored-secret",
		Disabled:     true,
	})
	if err != nil {
		t.Fatalf("Provision() error = %v", err)
	}
	if provider.lastSpec.ClientSecret != "restored-secret" || !provider.lastSpec.Disabled {
		t.Fatal("restore fields were not forwarded to the provider")
	}
}
