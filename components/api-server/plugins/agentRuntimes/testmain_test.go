package agentRuntimes_test

import (
	"flag"
	"log/slog"
	"os"
	"runtime"
	"testing"

	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/agentRuntimes"
	// The Repository row lock test (PLAT-DATA-46.11) needs the repositories table.
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/repositories"
	"github.com/openshift-online/hypershell/components/api-server/test"
)

func TestMain(m *testing.M) {
	flag.Parse()
	// Enforcement follows authentication (SEC-RBAC-14), and the test
	// environment authenticates with mocked JWT, so authorization would
	// be enforced by default. These tests exercise plugin behavior, not
	// authorization; test/authz and plugins/users run enforced.
	rbac.SetEnforcementForTest(false)
	slog.Info("Starting agentRuntimes integration test", "go_version", runtime.Version())
	helper := test.NewHelper(&testing.T{})
	exitCode := m.Run()
	helper.Teardown()
	os.Exit(exitCode)
}
