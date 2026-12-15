package psaidentity

// PLAT-PSA-29 registry pull secret tests on a real Kubernetes API server
// (envtest): the field selectors of the metadata-only Secret list, and an
// account whose ServiceAccount holds the OpenShift registry pull secret.

import (
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/metadata"
)

// envMetadataClient returns a metadata client of the shared envtest API server.
func envMetadataClient(t *testing.T) metadata.Interface {
	t.Helper()
	md, err := metadata.NewForConfig(envtestConfig(t))
	if err != nil {
		t.Fatalf("build metadata client for envtest: %v", err)
	}
	return md
}

// createPullSecret creates the Secret that the
// OpenShift service-account controller creates for an account ServiceAccount.
// secretType selects the type of the Secret.
func (h *envHarness) createPullSecret(serviceAccount, name string, secretType corev1.SecretType) {
	h.t.Helper()
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: h.ns,
			Annotations: map[string]string{PullSecretServiceAccountAnnotation: serviceAccount}},
		Type: secretType,
	}
	switch secretType {
	case corev1.SecretTypeDockercfg:
		secret.Data = map[string][]byte{corev1.DockerConfigKey: []byte(`{}`)}
	case corev1.SecretTypeServiceAccountToken:
		secret.Annotations[corev1.ServiceAccountNameKey] = serviceAccount
	}
	if _, err := h.kube.CoreV1().Secrets(h.ns).Create(h.ctx, secret, metav1.CreateOptions{}); err != nil {
		h.t.Fatalf("create Secret %s/%s: %v", h.ns, name, err)
	}
}

// createOpenShiftSA creates the account ServiceAccount of accountID as the
// OpenShift service-account controller leaves it: the labels and
// automountServiceAccountToken of the control plane, and the annotation and
// the two entries that name the registry pull secret.
func (h *envHarness) createOpenShiftSA(accountID, pullSecret string) *corev1.ServiceAccount {
	h.t.Helper()
	f := false
	sa, err := h.kube.CoreV1().ServiceAccounts(h.ns).Create(h.ctx, &corev1.ServiceAccount{
		ObjectMeta: metav1.ObjectMeta{Name: ServiceAccountName(accountID),
			Labels:      map[string]string{ManagedByLabel: ManagedByValue, AccountIDLabel: accountID},
			Annotations: map[string]string{PullSecretRefAnnotation: pullSecret}},
		AutomountServiceAccountToken: &f,
		Secrets:                      []corev1.ObjectReference{{Name: pullSecret}},
		ImagePullSecrets:             []corev1.LocalObjectReference{{Name: pullSecret}},
	}, metav1.CreateOptions{})
	if err != nil {
		h.t.Fatalf("create ServiceAccount %s/%s: %v", h.ns, ServiceAccountName(accountID), err)
	}
	return sa
}

// The metadata-only list with the metadata.name and type field selectors finds
// the kubernetes.io/dockercfg Secret, and does not find a
// kubernetes.io/service-account-token Secret whose name has the same form.
// Verifies: PLAT-PSA-29.23, PLAT-PSA-29.25
func TestEnvPullSecretFieldSelectors(t *testing.T) {
	h := newEnvHarness(t, true)
	h.identity.ServiceAccounts.Metadata = envMetadataClient(t)
	const pullID, tokenID = "Pull01Example", "Token01Example"
	pullName := ServiceAccountName(pullID) + pullSecretInfix + "abcde"
	tokenName := ServiceAccountName(tokenID) + pullSecretInfix + "fghij"
	h.createPullSecret(ServiceAccountName(pullID), pullName, corev1.SecretTypeDockercfg)
	h.createPullSecret(ServiceAccountName(tokenID), tokenName, corev1.SecretTypeServiceAccountToken)
	pullSA := h.createOpenShiftSA(pullID, pullName)
	tokenSA := h.createOpenShiftSA(tokenID, tokenName)

	problems, err := h.identity.ServiceAccounts.Check(h.ctx, pullSA, pullID)
	if err != nil || len(problems) != 0 {
		t.Fatalf("Check of the dockercfg Secret = %v, %v; want a match", problems, err)
	}
	problems, err = h.identity.ServiceAccounts.Check(h.ctx, tokenSA, tokenID)
	if err != nil || len(problems) != 1 || !strings.Contains(problems[0], `no Secret "`+tokenName+`" of type kubernetes.io/dockercfg exists`) {
		t.Fatalf("Check of the token Secret = %v, %v; want the missing dockercfg Secret", problems, err)
	}
}

// An account whose ServiceAccount holds the verified registry pull secret
// becomes Ready, and the reconciler does not write the ServiceAccount.
// Verifies: PLAT-PSA-29.23
func TestEnvOpenShiftServiceAccountReady(t *testing.T) {
	h := newEnvHarness(t, true, account(testID, 1))
	h.identity.ServiceAccounts.Metadata = envMetadataClient(t)
	pullName := ServiceAccountName(testID) + pullSecretInfix + "q9w8e"
	h.createPullSecret(ServiceAccountName(testID), pullName, corev1.SecretTypeDockercfg)
	created := h.createOpenShiftSA(testID, pullName)
	h.run()
	envWaitReason(t, h.api, testID, ReasonReady)
	envWaitPasses(t, h.kc, 2)
	if got := h.mustSA(created.Name); got.ResourceVersion != created.ResourceVersion {
		t.Errorf("ServiceAccount resourceVersion %s, want %s: the reconciler wrote the matching ServiceAccount",
			got.ResourceVersion, created.ResourceVersion)
	}
}
