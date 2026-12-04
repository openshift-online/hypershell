package gatewayRestores_test

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"runtime"
	"sync"
	"testing"

	"google.golang.org/grpc"

	provisionerpb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/provisioner/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/test"

	// The restore path touches these kinds' tables; linking the plugins registers
	// their migrations and services.
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/agentWorkspaces"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/gatewayBackups"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/gatewayRestores"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/managedClusters"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/roles"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/serviceAccounts"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/users"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/workspaceMemberships"
	_ "github.com/openshift-online/rh-trex-ai/components/api-server/plugins/events"
	_ "github.com/openshift-online/rh-trex-ai/components/api-server/plugins/generic"
)

// provisioner is the fake service-account provisioner the API server dials
// (HYPERSHELL_SERVICE_ACCOUNT_PROVISIONER_ADDR). It records every Provision
// request so the tests can check what the restore sent, and hands out
// predictable client UUIDs and subjects.
var provisioner = &fakeProvisioner{}

type provisionCall struct {
	ClientID     string
	ClientSecret string
	Disabled     bool
	GatewayID    string
}

type fakeProvisioner struct {
	provisionerpb.UnimplementedOpenShellGatewayServiceAccountProvisionerServiceServer
	mu       sync.Mutex
	calls    []provisionCall
	failNext map[string]bool
}

func (p *fakeProvisioner) Provision(_ context.Context, req *provisionerpb.ProvisionRequest) (*provisionerpb.ProvisionResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	spec := req.GetSpec()
	if p.failNext[spec.GetClientId()] {
		delete(p.failNext, spec.GetClientId())
		return nil, fmt.Errorf("keycloak refused client %s", spec.GetClientId())
	}
	p.calls = append(p.calls, provisionCall{
		ClientID: spec.GetClientId(), ClientSecret: req.GetClientSecret(), Disabled: req.GetDisabled(), GatewayID: spec.GetGatewayId(),
	})
	return &provisionerpb.ProvisionResponse{
		ClientUuid: "uuid-" + spec.GetServiceAccountId(),
		ClientId:   spec.GetClientId(),
		Subject:    "new-subject-" + spec.GetServiceAccountId(),
	}, nil
}

func (p *fakeProvisioner) Reconcile(context.Context, *provisionerpb.ReconcileRequest) (*provisionerpb.ReconcileResponse, error) {
	return &provisionerpb.ReconcileResponse{}, nil
}

func (p *fakeProvisioner) Disable(context.Context, *provisionerpb.DisableRequest) (*provisionerpb.DisableResponse, error) {
	return &provisionerpb.DisableResponse{}, nil
}

func (p *fakeProvisioner) Delete(context.Context, *provisionerpb.DeleteRequest) (*provisionerpb.DeleteResponse, error) {
	return &provisionerpb.DeleteResponse{}, nil
}

func (p *fakeProvisioner) DeleteManaged(context.Context, *provisionerpb.DeleteManagedRequest) (*provisionerpb.DeleteManagedResponse, error) {
	return &provisionerpb.DeleteManagedResponse{}, nil
}

func (p *fakeProvisioner) DeleteGateway(context.Context, *provisionerpb.DeleteGatewayRequest) (*provisionerpb.DeleteGatewayResponse, error) {
	return &provisionerpb.DeleteGatewayResponse{}, nil
}

func (p *fakeProvisioner) ListManaged(context.Context, *provisionerpb.ListManagedRequest) (*provisionerpb.ListManagedResponse, error) {
	return &provisionerpb.ListManagedResponse{}, nil
}

func (p *fakeProvisioner) callsFor(gatewayID string) []provisionCall {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []provisionCall
	for _, c := range p.calls {
		if c.GatewayID == gatewayID {
			out = append(out, c)
		}
	}
	return out
}

func (p *fakeProvisioner) failFor(clientID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failNext == nil {
		p.failNext = map[string]bool{}
	}
	p.failNext[clientID] = true
}

func TestMain(m *testing.M) {
	flag.Parse()
	// These tests exercise plugin behavior over the real HTTP, gRPC, and
	// database stack; authorization is covered in test/authz.
	rbac.SetEnforcementForTest(false)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		slog.Error("Unable to start the fake service-account provisioner", "error", err)
		os.Exit(1)
	}
	server := grpc.NewServer()
	provisionerpb.RegisterOpenShellGatewayServiceAccountProvisionerServiceServer(server, provisioner)
	go func() { _ = server.Serve(listener) }()
	_ = os.Setenv("HYPERSHELL_SERVICE_ACCOUNT_PROVISIONER_ADDR", listener.Addr().String())

	slog.Info("Starting gatewayRestores integration test", "go_version", runtime.Version())
	helper := test.NewHelper(&testing.T{})
	exitCode := m.Run()
	helper.Teardown()
	server.Stop()
	os.Exit(exitCode)
}
