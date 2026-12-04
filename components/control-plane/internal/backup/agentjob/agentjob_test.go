package agentjob

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/openshift-online/hypershell/components/control-plane/internal/backup"
	"github.com/openshift-online/hypershell/components/control-plane/internal/backup/agent"
)

const ns = "openshell-aaaa"

func runner(t *testing.T, provider string) (*Runner, *fake.Clientset) {
	t.Helper()
	dir := t.TempDir()
	key := make([]byte, backup.DataKeySize)
	if err := os.WriteFile(filepath.Join(dir, backup.KEKFileName), []byte(base64.StdEncoding.EncodeToString(key)), 0o600); err != nil {
		t.Fatal(err)
	}
	kube := fake.NewSimpleClientset()
	return &Runner{
		Kube:  kube,
		Image: "quay.io/hypershell/controller@sha256:abc",
		Config: &backup.Config{
			KEKProvider: provider, AgentKEKDir: dir, AgentEgressCIDRs: []string{"10.1.0.0/16", "166.9.0.0/16"},
			KeyProtectURL: "https://kp", KeyProtectInstanceID: "inst", AgentKeyProtectKeyID: "agent-key",
			IAMTokenURL: "https://iam", AgentProfileID: "profile-agent",
		},
		VaultAddress:     "https://openshell-gateway-vault.openshell-vault.svc:8200",
		VaultCAConfigMap: "openshell-gateway-vault-ca",
		VaultCAKey:       "ca.crt",
		PollInterval:     5 * time.Millisecond,
		Timeout:          5 * time.Second,
	}, kube
}

func request() Request {
	return Request{Mode: backup.AgentModeBackup, Namespace: ns, GatewayID: "gw1", RecordID: "b1", ClusterID: "c1",
		ObjectURL: "https://store/gateways/gw1/b1/items/provider-secrets.enc?X-Amz-Signature=sig",
		Binding:   backup.NewItemBinding("gw1", "b1", "provider-secrets")}
}

func envMap(c corev1.Container) map[string]string {
	m := map[string]string{}
	for _, e := range c.Env {
		m[e.Name] = e.Value
	}
	return m
}

func TestBuildJobRestrictedAndScoped(t *testing.T) {
	for _, provider := range []string{backup.KEKProviderSecret, backup.KEKProviderKeyProtect} {
		t.Run(provider, func(t *testing.T) {
			r, _ := runner(t, provider)
			job := BuildJob(request(), r)
			if *job.Spec.BackoffLimit != 2 || *job.Spec.ActiveDeadlineSeconds != 600 {
				t.Fatal("backoffLimit/activeDeadlineSeconds")
			}
			pod := job.Spec.Template.Spec
			if pod.ServiceAccountName != Name || pod.AutomountServiceAccountToken == nil || *pod.AutomountServiceAccountToken {
				t.Fatal("service account token must not be automounted")
			}
			if pod.RestartPolicy != corev1.RestartPolicyNever || !*pod.SecurityContext.RunAsNonRoot || pod.SecurityContext.SeccompProfile.Type != corev1.SeccompProfileTypeRuntimeDefault {
				t.Fatal("pod security context")
			}
			c := pod.Containers[0]
			sc := c.SecurityContext
			if *sc.AllowPrivilegeEscalation || !*sc.ReadOnlyRootFilesystem || !*sc.RunAsNonRoot || sc.Capabilities.Drop[0] != "ALL" || sc.SeccompProfile.Type != corev1.SeccompProfileTypeRuntimeDefault {
				t.Fatal("container security context")
			}
			if c.Resources.Limits.Memory().IsZero() || c.Command[0] != AgentBinary {
				t.Fatal("resources/command")
			}
			raw, _ := json.Marshal(job)
			if strings.Contains(string(raw), "X-Amz-Signature") {
				t.Fatal("pre-signed URL leaked into the Job spec")
			}
			audiences := map[string]bool{}
			for _, v := range pod.Volumes {
				if v.Projected != nil {
					for _, s := range v.Projected.Sources {
						audiences[s.ServiceAccountToken.Audience] = true
					}
				}
			}
			if !audiences["vault"] || audiences["iam"] != (provider == backup.KEKProviderKeyProtect) {
				t.Fatalf("projected token audiences %v", audiences)
			}
			env := envMap(c)
			if provider == backup.KEKProviderKeyProtect {
				if env[agent.EnvKeyProtectKeyID] != "agent-key" || env[agent.EnvProfileID] != "profile-agent" || env[agent.EnvKEKFile] != "" {
					t.Fatalf("keyprotect env %v", env)
				}
			} else if env[agent.EnvKEKFile] == "" {
				t.Fatal("secret mode needs the KEK file")
			}
			cfg, err := agent.ConfigFromEnv(func(k string) string { return env[k] })
			if err != nil {
				t.Fatalf("agent cannot parse the job env: %v", err)
			}
			if cfg.Mode != backup.AgentModeBackup || cfg.Namespace != ns {
				t.Fatal("env round trip")
			}
			if cfg.Binding != request().Binding {
				t.Fatalf("binding round trip = %+v, want %+v", cfg.Binding, request().Binding)
			}
		})
	}
}

func TestBuildNetworkPolicy(t *testing.T) {
	vns, port, err := VaultEgress("https://openshell-gateway-vault.openshell-vault.svc:8200")
	if err != nil || vns != "openshell-vault" || port != 8200 {
		t.Fatalf("%s %d %v", vns, port, err)
	}
	if _, _, err := VaultEgress("https://vault.example.com"); err == nil {
		t.Fatal("external host accepted")
	}
	np := BuildNetworkPolicy(ns, vns, port, []string{"10.1.0.0/16"})
	if len(np.Spec.Ingress) != 0 || len(np.Spec.PolicyTypes) != 2 || len(np.Spec.Egress) != 3 {
		t.Fatalf("policy %+v", np.Spec)
	}
	dnsRule := np.Spec.Egress[0]
	if dnsRule.Ports[0].Port.IntValue() != 53 || dnsRule.Ports[2].Port.IntValue() != 5353 || len(dnsRule.To) != 2 {
		t.Fatalf("dns rule %+v", dnsRule)
	}
	// DNS is allowed only to the cluster DNS pods, on OpenShift and on Kind.
	for i, want := range []struct{ ns, key, value string }{
		{"openshift-dns", "dns.operator.openshift.io/daemonset-dns", "default"},
		{"kube-system", "k8s-app", "kube-dns"},
	} {
		peer := dnsRule.To[i]
		if peer.NamespaceSelector == nil || peer.PodSelector == nil ||
			peer.NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"] != want.ns || peer.PodSelector.MatchLabels[want.key] != want.value {
			t.Fatalf("dns peer %d = %+v, want %s pods %s=%s", i, peer, want.ns, want.key, want.value)
		}
	}
	if np.Spec.Egress[1].To[0].NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"] != "openshell-vault" || np.Spec.Egress[1].Ports[0].Port.IntValue() != 8200 {
		t.Fatal("vault rule")
	}
	if np.Spec.Egress[2].To[0].IPBlock.CIDR != "10.1.0.0/16" {
		t.Fatal("cidr rule")
	}
	if np.Spec.PodSelector.MatchLabels[AppLabelKey] != AppLabelValue {
		t.Fatal("selector")
	}
}

// completeJob simulates the Job controller: once the Job exists, it creates a
// pod with the agent's termination message and marks the Job finished.
func completeJob(t *testing.T, kube *fake.Clientset, report backup.AgentReport, condition batchv1.JobConditionType, seen chan<- map[string]bool) {
	go func() {
		ctx := context.Background()
		for i := 0; i < 1000; i++ {
			job, err := kube.BatchV1().Jobs(ns).Get(ctx, Name, metav1.GetOptions{})
			if err != nil {
				time.Sleep(2 * time.Millisecond)
				continue
			}
			present := map[string]bool{}
			_, err = kube.CoreV1().Secrets(ns).Get(ctx, KEKSecretName, metav1.GetOptions{})
			present["kek"] = err == nil
			_, err = kube.CoreV1().Secrets(ns).Get(ctx, RunSecretName, metav1.GetOptions{})
			present["run"] = err == nil
			_, err = kube.CoreV1().ServiceAccounts(ns).Get(ctx, Name, metav1.GetOptions{})
			present["sa"] = err == nil
			_, err = kube.NetworkingV1().NetworkPolicies(ns).Get(ctx, Name, metav1.GetOptions{})
			present["np"] = err == nil
			seen <- present
			msg, _ := json.Marshal(report)
			_, _ = kube.CoreV1().Pods(ns).Create(ctx, &corev1.Pod{
				ObjectMeta: metav1.ObjectMeta{Name: "agent-x", Namespace: ns, Labels: map[string]string{"job-name": Name}},
				Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{
					State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Message: string(msg), FinishedAt: metav1.Now()}},
				}}},
			}, metav1.CreateOptions{})
			job.Status.Conditions = []batchv1.JobCondition{{Type: condition, Status: corev1.ConditionTrue}}
			_, _ = kube.BatchV1().Jobs(ns).UpdateStatus(ctx, job, metav1.UpdateOptions{})
			return
		}
		t.Error("job was never created")
	}()
}

func assertCleanedUp(t *testing.T, kube *fake.Clientset) {
	t.Helper()
	ctx := context.Background()
	checks := map[string]error{}
	_, checks["job"] = kube.BatchV1().Jobs(ns).Get(ctx, Name, metav1.GetOptions{})
	_, checks["sa"] = kube.CoreV1().ServiceAccounts(ns).Get(ctx, Name, metav1.GetOptions{})
	_, checks["np"] = kube.NetworkingV1().NetworkPolicies(ns).Get(ctx, Name, metav1.GetOptions{})
	_, checks["run"] = kube.CoreV1().Secrets(ns).Get(ctx, RunSecretName, metav1.GetOptions{})
	_, checks["kek"] = kube.CoreV1().Secrets(ns).Get(ctx, KEKSecretName, metav1.GetOptions{})
	for what, err := range checks {
		if !apierrors.IsNotFound(err) {
			t.Errorf("%s not deleted after the run: %v", what, err)
		}
	}
}

func TestRunLifecycleSecretMode(t *testing.T) {
	r, kube := runner(t, backup.KEKProviderSecret)
	seen := make(chan map[string]bool, 1)
	want := backup.AgentReport{Mode: backup.AgentModeBackup, EntryCount: 3, CiphertextSize: 99, CiphertextSHA256: "ab", WrappedKey: "w"}
	completeJob(t, kube, want, batchv1.JobComplete, seen)
	got, err := r.Run(context.Background(), request())
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got.EntryCount != 3 || got.WrappedKey != "w" {
		t.Fatalf("report %+v", got)
	}
	present := <-seen
	if !present["kek"] || !present["run"] || !present["sa"] || !present["np"] {
		t.Fatalf("objects missing while the job ran: %v", present)
	}
	assertCleanedUp(t, kube)
}

func TestRunKeyProtectDoesNotCopyKEK(t *testing.T) {
	r, kube := runner(t, backup.KEKProviderKeyProtect)
	seen := make(chan map[string]bool, 1)
	completeJob(t, kube, backup.AgentReport{Mode: backup.AgentModeBackup}, batchv1.JobComplete, seen)
	if _, err := r.Run(context.Background(), request()); err != nil {
		t.Fatal(err)
	}
	if (<-seen)["kek"] {
		t.Fatal("KEK copied in keyprotect mode")
	}
	assertCleanedUp(t, kube)
}

func TestRunReportsFailedCheck(t *testing.T) {
	r, kube := runner(t, backup.KEKProviderSecret)
	seen := make(chan map[string]bool, 1)
	completeJob(t, kube, backup.AgentReport{Mode: backup.AgentModeRestore, FailedCheck: "ciphertext sha256", Error: "integrity check failed"}, batchv1.JobFailed, seen)
	req := request()
	req.Mode = backup.AgentModeRestore
	req.Expect = &backup.AgentExpectation{CiphertextSize: 1, CiphertextSHA256: "a", SHA256: "b", EntryCount: 1, WrappedKey: "w"}
	got, err := r.Run(context.Background(), req)
	if err == nil || !strings.Contains(err.Error(), "ciphertext sha256") || got == nil || got.FailedCheck == "" {
		t.Fatalf("expected failed check, got %+v %v", got, err)
	}
	assertCleanedUp(t, kube)
}

func TestRunValidates(t *testing.T) {
	r, _ := runner(t, backup.KEKProviderSecret)
	req := request()
	req.Mode = backup.AgentModeRestore
	if _, err := r.Run(context.Background(), req); err == nil {
		t.Fatal("restore without expectation accepted")
	}
}
