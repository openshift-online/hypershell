package psaidentity

// Shared envtest control plane for the PLAT-PSA-29 tests that need the real
// Kubernetes API: server-side apply, field managers, UID preconditions, and
// the Lease API. The fake clientset does not implement these semantics.
//
// The tests need the kube-apiserver and etcd binaries of setup-envtest:
//
//	go run sigs.k8s.io/controller-runtime/tools/setup-envtest@v0.24.1 use 1.36.x --bin-dir /tmp/envtest -p path
//
// and KUBEBUILDER_ASSETS set to the printed directory (the test-control-plane
// job of .github/workflows/unit-tests.yml does both). Without the binaries the
// envtest tests skip, unless HYPERSHELL_REQUIRE_ENVTEST=1 is set, as in CI,
// where they fail.

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-logr/logr"
	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	ctrllog "sigs.k8s.io/controller-runtime/pkg/log"
)

const (
	// envRequireVar makes a missing envtest control plane a failure.
	envRequireVar = "HYPERSHELL_REQUIRE_ENVTEST"
	// envResync is the full-pass interval of the reconcilers under test.
	envResync = 100 * time.Millisecond
	// envWait bounds every wait for an observable state.
	envWait = 30 * time.Second
)

var (
	envOnce   sync.Once
	envEnv    *envtest.Environment
	envConfig *rest.Config
	envErr    error
)

func TestMain(m *testing.M) {
	// envtest logs through controller-runtime; without a logger it prints a
	// warning with a stack trace after 30 seconds.
	ctrllog.SetLogger(logr.Discard())
	code := m.Run()
	if envEnv != nil && envConfig != nil {
		// A failed stop leaves the processes behind but is not a test
		// failure; report it so that a leak is visible.
		if err := envEnv.Stop(); err != nil {
			fmt.Fprintf(os.Stderr, "stop envtest control plane: %v\n", err)
		}
	}
	os.Exit(code)
}

// envAssetsDir is the directory in which envtest looks for its binaries.
func envAssetsDir() string {
	if dir := os.Getenv("KUBEBUILDER_ASSETS"); dir != "" {
		return dir
	}
	return "/usr/local/kubebuilder/bin"
}

// envMissingBinaries names the envtest binaries that cannot be found.
func envMissingBinaries() []string {
	var missing []string
	for _, b := range []struct{ name, override string }{
		{"kube-apiserver", "TEST_ASSET_KUBE_APISERVER"},
		{"etcd", "TEST_ASSET_ETCD"},
	} {
		path := os.Getenv(b.override)
		if path == "" {
			path = filepath.Join(envAssetsDir(), b.name)
		}
		if info, err := os.Stat(path); err != nil || info.IsDir() {
			missing = append(missing, path)
		}
	}
	return missing
}

// envtestConfig returns the rest.Config of the shared envtest API server. It
// starts the server on first use. When the server is not available the test
// skips, or fails when HYPERSHELL_REQUIRE_ENVTEST=1.
func envtestConfig(t *testing.T) *rest.Config {
	t.Helper()
	envOnce.Do(func() {
		if missing := envMissingBinaries(); len(missing) > 0 {
			envErr = fmt.Errorf("envtest binaries not found: %s; install them with "+
				"`go run sigs.k8s.io/controller-runtime/tools/setup-envtest@v0.24.1 use 1.36.x --bin-dir /tmp/envtest -p path` "+
				"and set KUBEBUILDER_ASSETS to the printed directory", strings.Join(missing, ", "))
			return
		}
		envEnv = &envtest.Environment{}
		envConfig, envErr = envEnv.Start()
		if envErr != nil {
			envErr = fmt.Errorf("start envtest control plane from %s: %w", envAssetsDir(), envErr)
		}
	})
	if envErr != nil {
		if os.Getenv(envRequireVar) == "1" {
			t.Fatalf("%s=1 but the envtest control plane is not available: %v", envRequireVar, envErr)
		}
		t.Skipf("skipping real Kubernetes API test: %v (set %s=1 to fail instead)", envErr, envRequireVar)
	}
	return rest.CopyConfig(envConfig)
}

// envClientset returns a real clientset of the shared envtest API server.
func envClientset(t *testing.T) *kubernetes.Clientset {
	t.Helper()
	kube, err := kubernetes.NewForConfig(envtestConfig(t))
	if err != nil {
		t.Fatalf("build clientset for envtest: %v", err)
	}
	return kube
}

// envCreateNamespace creates a uniquely named namespace for one test. envtest
// runs no namespace controller, so the namespaces are not deleted; the names
// never repeat.
func envCreateNamespace(t *testing.T, kube kubernetes.Interface, prefix string) string {
	t.Helper()
	ns, err := kube.CoreV1().Namespaces().Create(context.Background(),
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{GenerateName: prefix}}, metav1.CreateOptions{})
	if err != nil {
		t.Fatalf("create namespace: %v", err)
	}
	return ns.Name
}

func envDiscardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// envEventually polls cond until it holds or envWait passes.
func envEventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(envWait)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %s waiting for %s", envWait, what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// envCondition returns the IdentityReady condition stored on the fake API
// server, or nil.
func envCondition(api *fakeAPI, id string) *pb.PlatformServiceAccountCondition {
	for _, c := range api.get(id).GetConditions() {
		if c.GetType() == ConditionType {
			return c
		}
	}
	return nil
}

// envWaitReason waits until the IdentityReady condition of id has reason.
func envWaitReason(t *testing.T, api *fakeAPI, id, reason string) *pb.PlatformServiceAccountCondition {
	t.Helper()
	var last *pb.PlatformServiceAccountCondition
	deadline := time.Now().Add(envWait)
	for {
		last = envCondition(api, id)
		if last.GetReason() == reason {
			return last
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %s waiting for IdentityReady reason %s of %s; last condition %+v", envWait, reason, id, last)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func envCountCalls(calls []string, prefix string) int {
	n := 0
	for _, c := range calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

// envWaitPasses waits until the reconciler that uses kc ran n more full
// passes. Each full pass lists the imported clients once.
func envWaitPasses(t *testing.T, kc *fakeKeycloak, n int) {
	t.Helper()
	start := envCountCalls(kc.Calls(), "list")
	envEventually(t, fmt.Sprintf("%d full passes", n), func() bool {
		return envCountCalls(kc.Calls(), "list") >= start+n
	})
}
