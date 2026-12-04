package gatewayBackups_test

import (
	"flag"
	"log/slog"
	"os"
	"runtime"
	"testing"

	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/test"

	_ "github.com/openshift-online/hypershell/components/api-server/plugins/gatewayBackups"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/gatewayRestores"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/managedClusters"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/roles"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/serviceAccounts"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/users"
	_ "github.com/openshift-online/rh-trex-ai/components/api-server/plugins/events"
	_ "github.com/openshift-online/rh-trex-ai/components/api-server/plugins/generic"
)

func TestMain(m *testing.M) {
	flag.Parse()
	// These tests exercise plugin behavior over the real HTTP, gRPC, and
	// database stack; authorization is covered in test/authz.
	rbac.SetEnforcementForTest(false)
	slog.Info("Starting gatewayBackups integration test", "go_version", runtime.Version())
	helper := test.NewHelper(&testing.T{})
	exitCode := m.Run()
	helper.Teardown()
	os.Exit(exitCode)
}
