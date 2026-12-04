// Package agentjob runs the gateway backup agent (GTW-BKP-06) from the
// controller: one ServiceAccount, NetworkPolicy, run Secret, optional KEK
// Secret copy, and Job per operation, all deleted when the Job ends.
package agentjob

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/util/retry"

	"github.com/openshift-online/hypershell/components/control-plane/internal/backup"
	"github.com/openshift-online/hypershell/components/control-plane/internal/backup/agent"
)

// Object names and mount paths.
const (
	Name             = "openshell-gateway-backup"
	RunSecretName    = "openshell-gateway-backup-run"
	KEKSecretName    = "hypershell-backup-agent-kek"
	ObjectURLKey     = "object-url"
	AgentBinary      = "/usr/local/bin/hypershell-backup-agent"
	AppLabelKey      = "app.kubernetes.io/name"
	AppLabelValue    = "hypershell-backup-agent"
	ManagedByLabel   = "app.kubernetes.io/managed-by"
	ManagedByValue   = "hypershell-control-plane"
	VaultTokenDir    = "/var/run/secrets/vault"
	IAMTokenDir      = "/var/run/secrets/iam"
	VaultCADir       = "/etc/hypershell/vault-ca"
	RunSecretDir     = "/etc/hypershell/backup-run"
	KEKDir           = "/etc/hypershell/backup-agent-kek"
	TerminationLog   = "/dev/termination-log"
	BackoffLimit     = int32(2)
	ActiveDeadline   = int64(600)
	TokenExpiry      = int64(600)
	defaultPoll      = 3 * time.Second
	defaultTimeout   = 11 * time.Minute
	cleanupTimeout   = 30 * time.Second
	containerName    = "agent"
	vaultTokenVolume = "vault-token"
	iamTokenVolume   = "iam-token"
)

// Runner creates and watches backup agent Jobs.
type Runner struct {
	Kube             kubernetes.Interface
	Image            string
	Config           *backup.Config
	VaultAddress     string
	VaultAuthMount   string
	VaultCAConfigMap string
	VaultCAKey       string
	PollInterval     time.Duration
	Timeout          time.Duration
}

// Request is one agent operation.
type Request struct {
	Mode      string
	Namespace string
	GatewayID string
	RecordID  string
	ClusterID string
	// ObjectURL is the pre-signed URL for exactly one key and method.
	ObjectURL string
	// Binding is the provider-secrets item's context; its AAD binds the
	// ciphertext and the wrapped data key (GTW-BKP-07).
	Binding backup.ItemBinding
	// Expect is required in restore mode.
	Expect *backup.AgentExpectation
}

func labels() map[string]string {
	return map[string]string{AppLabelKey: AppLabelValue, ManagedByLabel: ManagedByValue}
}

func (r *Runner) validate(req Request) error {
	var errs []error
	if r.Kube == nil || r.Config == nil {
		errs = append(errs, errors.New("agent runner is not configured"))
	}
	if r.Image == "" {
		errs = append(errs, errors.New("agent image is required"))
	}
	if req.Mode != backup.AgentModeBackup && req.Mode != backup.AgentModeRestore {
		errs = append(errs, fmt.Errorf("unknown agent mode %q", req.Mode))
	}
	if req.Namespace == "" || req.ObjectURL == "" {
		errs = append(errs, errors.New("namespace and object URL are required"))
	}
	if err := req.Binding.Validate(); err != nil {
		errs = append(errs, err)
	} else if req.Binding.GatewayID != req.GatewayID {
		errs = append(errs, errors.New("the item binding names another gateway"))
	}
	if req.Mode == backup.AgentModeRestore && req.Expect == nil {
		errs = append(errs, errors.New("restore mode needs the manifest expectation"))
	}
	if r.Config != nil && r.Config.KEKProvider != backup.KEKProviderSecret && r.Config.KEKProvider != backup.KEKProviderKeyProtect {
		errs = append(errs, fmt.Errorf("unknown KEK provider %q", r.Config.KEKProvider))
	}
	return errors.Join(errs...)
}

// VaultEgress parses the in-cluster Vault service address
// (https://<svc>.<namespace>.svc[...]:<port>) into its namespace and port.
func VaultEgress(address string) (string, int32, error) {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" {
		return "", 0, fmt.Errorf("vault address %q is not a URL", address)
	}
	labels := strings.Split(u.Hostname(), ".")
	if len(labels) < 3 || labels[2] != "svc" || net.ParseIP(u.Hostname()) != nil {
		return "", 0, fmt.Errorf("vault address %q is not an in-cluster service address", address)
	}
	port := 443
	if u.Scheme == "http" {
		port = 80
	}
	if p := u.Port(); p != "" {
		port, err = strconv.Atoi(p)
		if err != nil {
			return "", 0, fmt.Errorf("vault address %q has an invalid port", address)
		}
	}
	return labels[1], int32(port), nil
}

// ClusterDNSPeers are the cluster DNS pods the agent may query: the OpenShift
// DNS operator's daemonset in openshift-dns (which listens on 5353 behind the
// 53 service port) and CoreDNS in kube-system on Kubernetes and Kind. A
// NetworkPolicy matches the pod port after service translation, so both
// ports are allowed.
func ClusterDNSPeers() []networkingv1.NetworkPolicyPeer {
	peer := func(namespace, labelKey, labelValue string) networkingv1.NetworkPolicyPeer {
		return networkingv1.NetworkPolicyPeer{
			NamespaceSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"kubernetes.io/metadata.name": namespace}},
			PodSelector:       &metav1.LabelSelector{MatchLabels: map[string]string{labelKey: labelValue}},
		}
	}
	return []networkingv1.NetworkPolicyPeer{
		peer("openshift-dns", "dns.operator.openshift.io/daemonset-dns", "default"),
		peer("kube-system", "k8s-app", "kube-dns"),
	}
}

// BuildNetworkPolicy lets the agent pod reach only the cluster DNS pods, the
// Vault service, and the configured egress CIDRs, and accept no ingress.
func BuildNetworkPolicy(namespace, vaultNamespace string, vaultPort int32, cidrs []string) *networkingv1.NetworkPolicy {
	udp, tcp := corev1.ProtocolUDP, corev1.ProtocolTCP
	dns, openshiftDNS := intstr.FromInt32(53), intstr.FromInt32(5353)
	vp := intstr.FromInt32(vaultPort)
	egress := []networkingv1.NetworkPolicyEgressRule{
		{
			To: ClusterDNSPeers(),
			Ports: []networkingv1.NetworkPolicyPort{
				{Protocol: &udp, Port: &dns}, {Protocol: &tcp, Port: &dns},
				{Protocol: &udp, Port: &openshiftDNS}, {Protocol: &tcp, Port: &openshiftDNS},
			},
		},
		{
			To: []networkingv1.NetworkPolicyPeer{{NamespaceSelector: &metav1.LabelSelector{
				MatchLabels: map[string]string{"kubernetes.io/metadata.name": vaultNamespace},
			}}},
			Ports: []networkingv1.NetworkPolicyPort{{Protocol: &tcp, Port: &vp}},
		},
	}
	if len(cidrs) > 0 {
		var peers []networkingv1.NetworkPolicyPeer
		for _, c := range cidrs {
			peers = append(peers, networkingv1.NetworkPolicyPeer{IPBlock: &networkingv1.IPBlock{CIDR: c}})
		}
		egress = append(egress, networkingv1.NetworkPolicyEgressRule{To: peers})
	}
	return &networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: Name, Namespace: namespace, Labels: labels()},
		Spec: networkingv1.NetworkPolicySpec{
			PodSelector: metav1.LabelSelector{MatchLabels: map[string]string{AppLabelKey: AppLabelValue}},
			PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress, networkingv1.PolicyTypeEgress},
			Egress:      egress,
		},
	}
}

func projectedToken(name, audience, path string) corev1.Volume {
	exp := TokenExpiry
	mode := int32(0o440)
	return corev1.Volume{Name: name, VolumeSource: corev1.VolumeSource{Projected: &corev1.ProjectedVolumeSource{
		DefaultMode: &mode,
		Sources: []corev1.VolumeProjection{{ServiceAccountToken: &corev1.ServiceAccountTokenProjection{
			Audience: audience, ExpirationSeconds: &exp, Path: path,
		}}},
	}}}
}

// BuildJob returns the agent Job for req.
func BuildJob(req Request, r *Runner) *batchv1.Job {
	t, f := true, false
	backoff, deadline := BackoffLimit, ActiveDeadline
	mode := int32(0o440)
	keyprotect := r.Config.KEKProvider == backup.KEKProviderKeyProtect
	authMount := r.VaultAuthMount
	if authMount == "" {
		authMount = agent.DefaultVaultAuthMount
	}
	caKey := r.VaultCAKey
	if caKey == "" {
		caKey = "ca.crt"
	}
	env := []corev1.EnvVar{
		{Name: agent.EnvMode, Value: req.Mode},
		{Name: agent.EnvNamespace, Value: req.Namespace},
		{Name: agent.EnvGatewayID, Value: req.GatewayID},
		{Name: agent.EnvRecordID, Value: req.RecordID},
		{Name: agent.EnvClusterID, Value: req.ClusterID},
		{Name: agent.EnvFormatVersion, Value: strconv.Itoa(req.Binding.FormatVersion)},
		{Name: agent.EnvBackupID, Value: req.Binding.BackupID},
		{Name: agent.EnvItem, Value: req.Binding.Item},
		{Name: agent.EnvVaultAddress, Value: r.VaultAddress},
		{Name: agent.EnvVaultCAFile, Value: filepath.Join(VaultCADir, caKey)},
		{Name: agent.EnvVaultAuthMount, Value: authMount},
		{Name: agent.EnvVaultRole, Value: agent.DefaultVaultRole},
		{Name: agent.EnvVaultTokenFile, Value: filepath.Join(VaultTokenDir, "token")},
		{Name: agent.EnvObjectURLFile, Value: filepath.Join(RunSecretDir, ObjectURLKey)},
		{Name: agent.EnvKEKProvider, Value: r.Config.KEKProvider},
		{Name: agent.EnvTerminationLog, Value: TerminationLog},
	}
	if req.Expect != nil {
		env = append(env,
			corev1.EnvVar{Name: agent.EnvExpectCiphertextSize, Value: strconv.FormatInt(req.Expect.CiphertextSize, 10)},
			corev1.EnvVar{Name: agent.EnvExpectCiphertextSHA256, Value: req.Expect.CiphertextSHA256},
			corev1.EnvVar{Name: agent.EnvExpectSHA256, Value: req.Expect.SHA256},
			corev1.EnvVar{Name: agent.EnvExpectEntryCount, Value: strconv.FormatInt(req.Expect.EntryCount, 10)},
			corev1.EnvVar{Name: agent.EnvWrappedKey, Value: req.Expect.WrappedKey},
		)
	}
	volumes := []corev1.Volume{
		projectedToken(vaultTokenVolume, "vault", "token"),
		{Name: "vault-ca", VolumeSource: corev1.VolumeSource{ConfigMap: &corev1.ConfigMapVolumeSource{
			LocalObjectReference: corev1.LocalObjectReference{Name: r.VaultCAConfigMap}, DefaultMode: &mode,
		}}},
		{Name: "run", VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: RunSecretName, DefaultMode: &mode}}},
	}
	mounts := []corev1.VolumeMount{
		{Name: vaultTokenVolume, MountPath: VaultTokenDir, ReadOnly: true},
		{Name: "vault-ca", MountPath: VaultCADir, ReadOnly: true},
		{Name: "run", MountPath: RunSecretDir, ReadOnly: true},
	}
	if keyprotect {
		volumes = append(volumes, projectedToken(iamTokenVolume, "iam", "token"))
		mounts = append(mounts, corev1.VolumeMount{Name: iamTokenVolume, MountPath: IAMTokenDir, ReadOnly: true})
		env = append(env,
			corev1.EnvVar{Name: agent.EnvKeyProtectURL, Value: r.Config.KeyProtectURL},
			corev1.EnvVar{Name: agent.EnvKeyProtectInstanceID, Value: r.Config.KeyProtectInstanceID},
			corev1.EnvVar{Name: agent.EnvKeyProtectKeyID, Value: r.Config.AgentKeyProtectKeyID},
			corev1.EnvVar{Name: agent.EnvIAMTokenURL, Value: r.Config.IAMTokenURL},
			corev1.EnvVar{Name: agent.EnvProfileID, Value: r.Config.AgentProfileID},
			corev1.EnvVar{Name: agent.EnvIAMTokenFile, Value: filepath.Join(IAMTokenDir, "token")},
		)
	} else {
		volumes = append(volumes, corev1.Volume{Name: "kek", VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: KEKSecretName, DefaultMode: &mode}}})
		mounts = append(mounts, corev1.VolumeMount{Name: "kek", MountPath: KEKDir, ReadOnly: true})
		env = append(env, corev1.EnvVar{Name: agent.EnvKEKFile, Value: filepath.Join(KEKDir, backup.KEKFileName)})
	}
	podLabels := labels()
	return &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: Name, Namespace: req.Namespace, Labels: labels()},
		Spec: batchv1.JobSpec{
			BackoffLimit:          &backoff,
			ActiveDeadlineSeconds: &deadline,
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: podLabels},
				Spec: corev1.PodSpec{
					RestartPolicy:                corev1.RestartPolicyNever,
					ServiceAccountName:           Name,
					AutomountServiceAccountToken: &f,
					SecurityContext: &corev1.PodSecurityContext{
						RunAsNonRoot:   &t,
						SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
					},
					Containers: []corev1.Container{{
						Name:                     containerName,
						Image:                    r.Image,
						Command:                  []string{AgentBinary},
						Env:                      env,
						VolumeMounts:             mounts,
						TerminationMessagePath:   TerminationLog,
						TerminationMessagePolicy: corev1.TerminationMessageReadFile,
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("50m"), corev1.ResourceMemory: resource.MustParse("64Mi")},
							Limits:   corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("500m"), corev1.ResourceMemory: resource.MustParse("256Mi")},
						},
						SecurityContext: &corev1.SecurityContext{
							AllowPrivilegeEscalation: &f,
							ReadOnlyRootFilesystem:   &t,
							RunAsNonRoot:             &t,
							Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
							SeccompProfile:           &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
						},
					}},
					Volumes: volumes,
				},
			},
		},
	}
}

// Run executes one agent operation and returns its report. Every object it
// creates is deleted before it returns; a cleanup failure is part of the error.
func (r *Runner) Run(ctx context.Context, req Request) (report *backup.AgentReport, err error) {
	if err := r.validate(req); err != nil {
		return nil, err
	}
	vaultNS, vaultPort, err := VaultEgress(r.VaultAddress)
	if err != nil {
		return nil, err
	}
	keyprotect := r.Config.KEKProvider == backup.KEKProviderKeyProtect
	defer func() {
		cctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
		defer cancel()
		if cErr := r.cleanup(cctx, req.Namespace, !keyprotect); cErr != nil {
			err = errors.Join(err, fmt.Errorf("clean up backup agent in %s: %w", req.Namespace, cErr))
		}
	}()

	if err := r.applyServiceAccount(ctx, req.Namespace); err != nil {
		return nil, err
	}
	if err := r.applyNetworkPolicy(ctx, BuildNetworkPolicy(req.Namespace, vaultNS, vaultPort, r.Config.AgentEgressCIDRs)); err != nil {
		return nil, err
	}
	if err := r.applySecret(ctx, req.Namespace, RunSecretName, map[string][]byte{ObjectURLKey: []byte(req.ObjectURL)}); err != nil {
		return nil, err
	}
	if !keyprotect {
		key, kerr := backup.ReadKEKFile(filepath.Join(r.Config.AgentKEKDir, backup.KEKFileName))
		if kerr != nil {
			return nil, fmt.Errorf("read agent KEK: %w", kerr)
		}
		encoded := []byte(base64.StdEncoding.EncodeToString(key))
		backup.Zero(key)
		serr := r.applySecret(ctx, req.Namespace, KEKSecretName, map[string][]byte{backup.KEKFileName: encoded})
		backup.Zero(encoded)
		if serr != nil {
			return nil, serr
		}
	}
	if err := r.deleteJobAndWait(ctx, req.Namespace); err != nil {
		return nil, err
	}
	if _, err := r.Kube.BatchV1().Jobs(req.Namespace).Create(ctx, BuildJob(req, r), metav1.CreateOptions{}); err != nil {
		return nil, fmt.Errorf("create backup agent job in %s: %w", req.Namespace, err)
	}
	succeeded, err := r.waitForJob(ctx, req.Namespace)
	if err != nil {
		return nil, err
	}
	report, msgErr := r.readReport(ctx, req.Namespace)
	if !succeeded {
		if report != nil && report.FailedCheck != "" {
			return report, fmt.Errorf("backup agent %s failed at check %q: %s", req.Mode, report.FailedCheck, report.Error)
		}
		return report, errors.Join(fmt.Errorf("backup agent %s job failed", req.Mode), msgErr)
	}
	if msgErr != nil {
		return nil, msgErr
	}
	if report.FailedCheck != "" {
		return report, fmt.Errorf("backup agent %s failed at check %q: %s", req.Mode, report.FailedCheck, report.Error)
	}
	return report, nil
}

func (r *Runner) applyServiceAccount(ctx context.Context, ns string) error {
	f := false
	client := r.Kube.CoreV1().ServiceAccounts(ns)
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		existing, err := client.Get(ctx, Name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			_, err = client.Create(ctx, &corev1.ServiceAccount{
				ObjectMeta:                   metav1.ObjectMeta{Name: Name, Namespace: ns, Labels: labels()},
				AutomountServiceAccountToken: &f,
			}, metav1.CreateOptions{})
			if err != nil {
				return fmt.Errorf("create service account %s/%s: %w", ns, Name, err)
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("get service account %s/%s: %w", ns, Name, err)
		}
		existing.Labels = mergeLabels(existing.Labels)
		existing.AutomountServiceAccountToken = &f
		_, err = client.Update(ctx, existing, metav1.UpdateOptions{})
		return err
	})
}

func (r *Runner) applyNetworkPolicy(ctx context.Context, desired *networkingv1.NetworkPolicy) error {
	client := r.Kube.NetworkingV1().NetworkPolicies(desired.Namespace)
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		existing, err := client.Get(ctx, desired.Name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			if _, err := client.Create(ctx, desired, metav1.CreateOptions{}); err != nil {
				return fmt.Errorf("create network policy %s/%s: %w", desired.Namespace, desired.Name, err)
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("get network policy %s/%s: %w", desired.Namespace, desired.Name, err)
		}
		existing.Labels = mergeLabels(existing.Labels)
		existing.Spec = desired.Spec
		_, err = client.Update(ctx, existing, metav1.UpdateOptions{})
		return err
	})
}

func (r *Runner) applySecret(ctx context.Context, ns, name string, data map[string][]byte) error {
	client := r.Kube.CoreV1().Secrets(ns)
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		existing, err := client.Get(ctx, name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			if _, err := client.Create(ctx, &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns, Labels: labels()},
				Type:       corev1.SecretTypeOpaque,
				Data:       data,
			}, metav1.CreateOptions{}); err != nil {
				return fmt.Errorf("create secret %s/%s: %w", ns, name, err)
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("get secret %s/%s: %w", ns, name, err)
		}
		existing.Labels = mergeLabels(existing.Labels)
		existing.Data = data
		_, err = client.Update(ctx, existing, metav1.UpdateOptions{})
		return err
	})
}

func mergeLabels(existing map[string]string) map[string]string {
	if existing == nil {
		existing = map[string]string{}
	}
	for k, v := range labels() {
		existing[k] = v
	}
	return existing
}

func (r *Runner) poll() time.Duration {
	if r.PollInterval > 0 {
		return r.PollInterval
	}
	return defaultPoll
}

func (r *Runner) deleteJobAndWait(ctx context.Context, ns string) error {
	jobs := r.Kube.BatchV1().Jobs(ns)
	fg := metav1.DeletePropagationForeground
	if err := jobs.Delete(ctx, Name, metav1.DeleteOptions{PropagationPolicy: &fg}); err != nil {
		if apierrors.IsNotFound(err) {
			return nil
		}
		return fmt.Errorf("delete leftover backup agent job in %s: %w", ns, err)
	}
	deadline := time.Now().Add(2 * time.Minute)
	for {
		_, err := jobs.Get(ctx, Name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("wait for leftover backup agent job in %s: %w", ns, err)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("leftover backup agent job in %s was not deleted in time", ns)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(r.poll()):
		}
	}
}

func (r *Runner) waitForJob(ctx context.Context, ns string) (bool, error) {
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	deadline := time.Now().Add(timeout)
	for {
		job, err := r.Kube.BatchV1().Jobs(ns).Get(ctx, Name, metav1.GetOptions{})
		if err != nil {
			return false, fmt.Errorf("read backup agent job in %s: %w", ns, err)
		}
		for _, c := range job.Status.Conditions {
			if c.Status != corev1.ConditionTrue {
				continue
			}
			switch c.Type {
			case batchv1.JobComplete:
				return true, nil
			case batchv1.JobFailed:
				return false, nil
			}
		}
		if time.Now().After(deadline) {
			return false, fmt.Errorf("backup agent job in %s did not finish within %s", ns, timeout)
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(r.poll()):
		}
	}
}

func (r *Runner) readReport(ctx context.Context, ns string) (*backup.AgentReport, error) {
	pods, err := r.Kube.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{LabelSelector: "job-name=" + Name})
	if err != nil {
		return nil, fmt.Errorf("list backup agent pods in %s: %w", ns, err)
	}
	var latest *corev1.ContainerStateTerminated
	for i := range pods.Items {
		for _, cs := range pods.Items[i].Status.ContainerStatuses {
			term := cs.State.Terminated
			if term == nil || strings.TrimSpace(term.Message) == "" {
				continue
			}
			if latest == nil || term.FinishedAt.After(latest.FinishedAt.Time) {
				latest = term
			}
		}
	}
	if latest == nil {
		return nil, fmt.Errorf("backup agent in %s left no termination message", ns)
	}
	var report backup.AgentReport
	if err := json.Unmarshal([]byte(latest.Message), &report); err != nil {
		return nil, fmt.Errorf("backup agent in %s wrote an unreadable termination message", ns)
	}
	return &report, nil
}

func (r *Runner) cleanup(ctx context.Context, ns string, kekCopied bool) error {
	var errs []error
	bg := metav1.DeletePropagationBackground
	ignore := func(what string, err error) {
		if err != nil && !apierrors.IsNotFound(err) {
			errs = append(errs, fmt.Errorf("delete %s: %w", what, err))
		}
	}
	ignore("job", r.Kube.BatchV1().Jobs(ns).Delete(ctx, Name, metav1.DeleteOptions{PropagationPolicy: &bg}))
	ignore("network policy", r.Kube.NetworkingV1().NetworkPolicies(ns).Delete(ctx, Name, metav1.DeleteOptions{}))
	ignore("run secret", r.Kube.CoreV1().Secrets(ns).Delete(ctx, RunSecretName, metav1.DeleteOptions{}))
	if kekCopied {
		ignore("agent KEK secret", r.Kube.CoreV1().Secrets(ns).Delete(ctx, KEKSecretName, metav1.DeleteOptions{}))
	}
	ignore("service account", r.Kube.CoreV1().ServiceAccounts(ns).Delete(ctx, Name, metav1.DeleteOptions{}))
	return errors.Join(errs...)
}
