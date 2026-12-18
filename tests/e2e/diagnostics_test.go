package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/openshift-online/hypershell/tests/e2e/driver"
	"github.com/openshift-online/hypershell/tests/e2e/harness"
)

type diagnosticDriver struct {
	driver.E2EInfraDriver
	instance string
}

func (d diagnosticDriver) PlatformNamespace() string { return d.instance }

// Verifies: E2E-CORE-47
func TestManagedNamespaceDiagnosticsIsolateInstallations(t *testing.T) {
	const instance = "hypershell-ci-pr-100"
	namespace := func(name, owner, managedBy, managed string) *corev1.Namespace {
		return &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name, Labels: map[string]string{
			"hypershell.redhat.io/instance": owner,
			"app.kubernetes.io/managed-by":  managedBy,
			"hypershell.redhat.io/managed":  managed,
		}}}
	}
	const manager = "hypershell-control-plane"
	kube := fake.NewSimpleClientset(
		namespace("correct", instance, manager, "true"),
		namespace("other-pr", "hypershell-ci-pr-101", manager, "true"),
		namespace("unowned", "", manager, "true"),
		namespace("different-manager", instance, "someone-else", "true"),
		namespace("not-managed", instance, manager, "false"),
	)
	s := &E2ESuite{clients: &harness.Clients{Kube: kube}, driver: diagnosticDriver{instance: instance}}
	d := &failureDiagnostics{suite: s}
	if got := d.managedNamespaces(t.Context(), io.Discard); len(got) != 1 || got[0] != "correct" {
		t.Fatalf("managed namespaces = %q", got)
	}
	kube.ClearActions()
	for _, instance := range []string{"", "invalid,selector"} {
		s.driver = diagnosticDriver{instance: instance}
		if got := d.managedNamespaces(t.Context(), io.Discard); len(got) != 0 || len(kube.Actions()) != 0 {
			t.Fatalf("invalid instance %q triggered a namespace scan", instance)
		}
	}
}

func TestGitHubActionsDiagnosticGroup(t *testing.T) {
	t.Setenv("GITHUB_ACTIONS", "true")
	var out bytes.Buffer
	end := githubActionsLogGroup(&out, "E2E failure diagnostics")
	d := &failureDiagnostics{actionsOutput: &out}
	d.logf("DIAG actionable evidence")
	end()
	if got, want := out.String(), "::group::E2E failure diagnostics\nDIAG actionable evidence\n::endgroup::\n"; got != want {
		t.Fatalf("GitHub Actions log group = %q, want %q", got, want)
	}

	t.Setenv("GITHUB_ACTIONS", "false")
	out.Reset()
	githubActionsLogGroup(&out, "ignored")()
	if out.Len() != 0 {
		t.Fatalf("non-Actions diagnostics emitted workflow commands: %q", out.String())
	}
}

func TestFailureDiagnosticsUsesOwnStructuredStep(t *testing.T) {
	t.Setenv("GITHUB_ACTIONS", "false")
	var out bytes.Buffer
	reporter := harness.NewReporter(&out, harness.ReporterIdentity{RunID: "diagnostics-step"})
	s := &E2ESuite{
		logger:   harness.NewLogger(t.Logf, harness.ReporterSink(reporter)).WithStep("cleanup", nil),
		reporter: reporter,
	}
	s.SetT(t)

	s.collectFailureDiagnostics()

	var events []struct {
		Event  string `json:"event"`
		StepID string `json:"stepId"`
		Name   string `json:"name"`
	}
	for _, line := range bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n")) {
		var event struct {
			Event  string `json:"event"`
			StepID string `json:"stepId"`
			Name   string `json:"name"`
		}
		if err := json.Unmarshal(line, &event); err != nil {
			t.Fatalf("decode event %q: %v", line, err)
		}
		events = append(events, event)
	}
	if len(events) != 3 {
		t.Fatalf("events = %+v, want diagnostics start/log/finish", events)
	}
	for _, event := range events {
		if event.StepID != "diagnostics" {
			t.Errorf("event %+v is attributed to cleanup, want diagnostics", event)
		}
	}
	if events[0].Event != "step_started" || events[0].Name != "failure-diagnostics" || events[2].Event != "step_finished" {
		t.Fatalf("diagnostics lifecycle = %+v", events)
	}
}

// TestFailureDiagnostics is the workflow fallback for failures that happen
// after TestE2E succeeds (for example the live tracing assertion). The normal
// suite path collects automatically from TearDownSuite; this opt-in entry point
// keeps the fallback implementation in the tests instead of in Actions YAML.
func TestFailureDiagnostics(t *testing.T) {
	if os.Getenv("E2E_COLLECT_DIAGNOSTICS") != "1" {
		t.Skip("set E2E_COLLECT_DIAGNOSTICS=1 to collect diagnostics without running the suite")
	}
	clients, err := harness.NewClients()
	if err != nil {
		t.Logf("DIAG build Kubernetes clients: %v", err)
		return
	}
	d, err := driver.Resolve(t.Context(), clients, os.Getenv("E2E_INFRA_DRIVER"))
	if err != nil {
		t.Logf("DIAG resolve infrastructure driver: %v", err)
	}
	s := newE2ESuite(d, clients)
	s.runID = "workflow-failure"
	s.logger = harness.NewLogger(t.Logf)
	s.SetT(t)
	s.collectFailureDiagnostics()
}

func TestDiagnosticSectionRedactsArtifacts(t *testing.T) {
	s := &E2ESuite{logger: harness.NewLogger(t.Logf)}
	s.SetT(t)
	dir := filepath.Join(t.TempDir(), "run")
	d := &failureDiagnostics{suite: s, dir: dir}

	d.section(context.Background(), "secret-bearing section", "section.txt", func(_ context.Context, w io.Writer) {
		_, _ = w.Write([]byte("Authorization: Bearer secret-token\n-----BEGIN PRIVATE KEY-----\nprivate-data\n-----END PRIVATE KEY-----\n"))
	})

	data, err := os.ReadFile(filepath.Join(dir, "section.txt"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, secret := range []string{"secret-token", "private-data"} {
		if strings.Contains(text, secret) {
			t.Errorf("diagnostic artifact leaks %q: %s", secret, text)
		}
	}
	if !strings.Contains(text, "[REDACTED PRIVATE KEY]") {
		t.Fatalf("diagnostic artifact lost redaction marker: %s", text)
	}
	info, err := os.Stat(filepath.Join(dir, "section.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("diagnostic artifact mode = %o, want 600", got)
	}
}

func TestWriteAllPodsIncludesReadinessAndFailureState(t *testing.T) {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "api-1", Namespace: "hypershell-system"},
		Spec:       corev1.PodSpec{NodeName: "worker-a", Containers: []corev1.Container{{Name: "api"}}},
		Status: corev1.PodStatus{
			Phase:             corev1.PodFailed,
			Reason:            "CrashLoop",
			Message:           "container exited",
			ContainerStatuses: []corev1.ContainerStatus{{Name: "api", Ready: false, RestartCount: 3}},
		},
	}
	s := &E2ESuite{clients: &harness.Clients{Kube: fake.NewSimpleClientset(pod)}}
	d := &failureDiagnostics{suite: s}
	var out strings.Builder
	d.writeAllPods(context.Background(), &out)
	for _, want := range []string{"hypershell-system/api-1", "phase=Failed", "ready=0/1", "restarts=3", `reason="CrashLoop"`} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("pod diagnostics %q do not contain %q", out.String(), want)
		}
	}
}

func TestPodDescriptionIncludesPreviousTermination(t *testing.T) {
	pod := &corev1.Pod{Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{
		Name: "controller", RestartCount: 1,
		LastTerminationState: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{
			ExitCode: 137, Reason: "OOMKilled",
		}},
	}}}}
	var out strings.Builder
	writePodDescription(&out, pod)
	if !strings.Contains(out.String(), `previous termination reason="OOMKilled" exit=137`) {
		t.Fatalf("pod description omitted previous termination: %s", out.String())
	}
}

func TestDiagnosticPathComponentIsFilesystemSafe(t *testing.T) {
	if got := diagnosticPathComponent("123/ibm:us-south"); got != "123_ibm_us-south" {
		t.Fatalf("diagnosticPathComponent = %q", got)
	}
	if got := diagnosticPathComponent(""); got != "setup-failure" {
		t.Fatalf("empty diagnosticPathComponent = %q", got)
	}
}

func TestPreviousTerminationDoesNotExposeWorkloadOutput(t *testing.T) {
	last := &corev1.ContainerStateTerminated{
		ExitCode: 137, Signal: 9, Reason: "OOMKilled", Message: "private output", ContainerID: "private container",
		StartedAt: metav1.NewTime(time.Unix(1, 0)), FinishedAt: metav1.NewTime(time.Unix(22, 0)),
	}
	pod := &corev1.Pod{Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{
		{Name: "controller", RestartCount: 3, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}, LastTerminationState: corev1.ContainerState{Terminated: last}},
		{Name: "sibling", Ready: true},
	}}}
	var out strings.Builder
	writePodDescription(&out, pod)
	if strings.Contains(out.String(), "private") {
		t.Fatal("previous termination included workload data")
	}
	if strings.Count(out.String(), "previous termination") != 1 || !strings.Contains(out.String(), `previous termination reason="OOMKilled" exit=137 signal=9 started=1970-01-01T00:00:01Z finished=1970-01-01T00:00:22Z`) {
		t.Fatal("missing safe previous termination details")
	}
}
