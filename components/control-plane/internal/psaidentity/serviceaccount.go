// Package psaidentity converges the per-account identity of imported
// PlatformServiceAccounts: one Kubernetes ServiceAccount on the hub cluster and
// one Keycloak service-account client that trusts only that ServiceAccount
// (specs/platform/platform-service-accounts.spec.md, PLAT-PSA-29).
package psaidentity

import (
	"context"
	"errors"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/runtime/schema"
	corev1apply "k8s.io/client-go/applyconfigurations/core/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/metadata"
)

const (
	// FieldManager is the server-side apply field manager of every
	// ServiceAccount write.
	FieldManager = "hypershell-control-plane"
	// ManagedByLabel and ManagedByValue select the observed ServiceAccounts.
	ManagedByLabel = "app.kubernetes.io/managed-by"
	ManagedByValue = "hypershell-control-plane"
	// AccountIDLabel carries the account ID in its stored letter case.
	AccountIDLabel = "hypershell.redhat.io/platform-service-account-id"
	// NamePrefix prefixes the lowercase account ID in the ServiceAccount name.
	NamePrefix = "hs-psa-"
	// LeaseName is the coordination.k8s.io/v1 Lease of the reconciler.
	LeaseName = "hypershell-platform-service-account-identity"
	// NamespaceSetting names the namespace setting in operator-facing errors.
	NamespaceSetting = "HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE"
)

// ManagedBySelector is the label selector of the observed ServiceAccounts.
var ManagedBySelector = ManagedByLabel + "=" + ManagedByValue

// ErrNamespaceUnavailable means Kubernetes reports that the namespace of the
// account ServiceAccounts does not exist (NotFound), or that the control plane
// has no rights in it (Forbidden). With only the namespace Role, a missing
// namespace also answers Forbidden, so the two cannot be told apart (#1294
// Decision 24 amendment, item 4).
var ErrNamespaceUnavailable = errors.New("the platform service-account namespace is missing, or the control plane has no rights in it")

// ConflictError means an object of the ServiceAccount name names another
// account ID. The control plane does not adopt or change it.
type ConflictError struct {
	Namespace, Name, OtherAccountID string
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("ServiceAccount %s/%s names another platform service account %q", e.Namespace, e.Name, e.OtherAccountID)
}

// ServiceAccountName is hs-psa-<account ID in lowercase ASCII>.
func ServiceAccountName(accountID string) string {
	return NamePrefix + strings.ToLower(accountID)
}

// Subject is the ServiceAccount subject that the client trusts
// (jwt.credential.sub).
func Subject(namespace, accountID string) string {
	return "system:serviceaccount:" + namespace + ":" + ServiceAccountName(accountID)
}

// OpenShift registry pull secret (PLAT-PSA-29, Account ServiceAccount match).
// The OpenShift service-account controller owns these names; the control
// plane writes none of them.
const (
	// PullSecretRefAnnotation is the ServiceAccount annotation in which the
	// OpenShift controller names the registry pull secret of the account.
	PullSecretRefAnnotation = "openshift.io/internal-registry-pull-secret-ref"
	// PullSecretServiceAccountAnnotation is the Secret annotation in which the
	// OpenShift controller names the ServiceAccount of a registry pull secret.
	PullSecretServiceAccountAnnotation = "openshift.io/internal-registry-auth-token.service-account"
	// pullSecretInfix separates the ServiceAccount name and the suffix in the
	// name of a registry pull secret.
	pullSecretInfix = "-dockercfg-"
)

// secretsResource is the resource of the metadata-only Secret list.
var secretsResource = schema.GroupVersionResource{Version: "v1", Resource: "secrets"}

// ServiceAccounts writes the account ServiceAccounts in one namespace. It
// writes nothing else in that namespace.
type ServiceAccounts struct {
	Kube kubernetes.Interface
	// Metadata lists Secret metadata for the check of an OpenShift registry
	// pull secret. It requests a PartialObjectMetadataList, so no Secret data
	// reaches the control plane. A nil Metadata fails that check closed.
	Metadata  metadata.Interface
	Namespace string
}

// MismatchError means the account ServiceAccount exists but does not match
// PLAT-PSA-29. Problems names each check that fails; no problem holds Secret
// data. The account is ServiceAccountPending (fail closed).
type MismatchError struct {
	Namespace, Name string
	Problems        []string
}

func (e *MismatchError) Error() string {
	return fmt.Sprintf("ServiceAccount %s/%s does not match: %s", e.Namespace, e.Name, strings.Join(e.Problems, "; "))
}

// pullSecret returns the name of the OpenShift registry pull secret that sa
// references, and the problems that its ServiceAccount fields alone show.
// An empty name with no problem is case 1 (no Secret reference). A non-empty
// name with no problem still needs the Secret check (case 2).
func pullSecret(sa *corev1.ServiceAccount) (string, []string) {
	if len(sa.Secrets) == 0 && len(sa.ImagePullSecrets) == 0 {
		return "", nil
	}
	if len(sa.Secrets) != 1 || len(sa.ImagePullSecrets) != 1 {
		return "", []string{fmt.Sprintf("fields secrets (%d entries) and imagePullSecrets (%d entries) must both be empty, "+
			"or each hold the one OpenShift registry pull secret", len(sa.Secrets), len(sa.ImagePullSecrets))}
	}
	// Each check runs, so that the message names every check that fails.
	var problems []string
	ref, pull := sa.Secrets[0], sa.ImagePullSecrets[0].Name
	if ref.Name != pull {
		problems = append(problems, fmt.Sprintf("the secrets entry %q and the imagePullSecrets entry %q name different Secrets", ref.Name, pull))
	}
	if ref.Namespace != "" && ref.Namespace != sa.Namespace {
		problems = append(problems, fmt.Sprintf("the secrets entry %q names another namespace", ref.Name))
	}
	if !isPullSecretName(sa.Name, pull) {
		problems = append(problems, fmt.Sprintf("Secret name %q is not of the form %s%s<suffix>", pull, sa.Name, pullSecretInfix))
	}
	switch value, ok := sa.Annotations[PullSecretRefAnnotation]; {
	case !ok:
		problems = append(problems, "annotation "+PullSecretRefAnnotation+" is missing")
	case value != pull:
		problems = append(problems, fmt.Sprintf("annotation %s does not name Secret %q", PullSecretRefAnnotation, pull))
	}
	if len(problems) > 0 {
		return "", problems
	}
	return pull, nil
}

// isPullSecretName reports whether name is <ServiceAccount name>-dockercfg-
// <suffix>, with a suffix of one or more lowercase ASCII letters or digits.
func isPullSecretName(serviceAccount, name string) bool {
	suffix, ok := strings.CutPrefix(name, serviceAccount+pullSecretInfix)
	if !ok || suffix == "" {
		return false
	}
	for _, c := range suffix {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// Check reports the problems that keep sa from matching PLAT-PSA-29 for the
// account; no problem means it matches. For an OpenShift registry pull secret
// it makes one metadata-only list of the named Secret with the field
// selectors metadata.name and type=kubernetes.io/dockercfg. It never reads
// Secret data. A Forbidden list is a problem (no match); another failed list
// returns an error wrapping ErrUnknown.
func (s *ServiceAccounts) Check(ctx context.Context, sa *corev1.ServiceAccount, accountID string) ([]string, error) {
	if sa == nil {
		return []string{"it does not exist"}, nil
	}
	var problems []string
	if sa.Labels[ManagedByLabel] != ManagedByValue {
		problems = append(problems, "label "+ManagedByLabel+" is not "+ManagedByValue)
	}
	if sa.Labels[AccountIDLabel] != accountID {
		problems = append(problems, fmt.Sprintf("label %s is not %q", AccountIDLabel, accountID))
	}
	if sa.AutomountServiceAccountToken == nil || *sa.AutomountServiceAccountToken {
		problems = append(problems, "automountServiceAccountToken is not false")
	}
	name, entryProblems := pullSecret(sa)
	problems = append(problems, entryProblems...)
	if len(problems) > 0 || name == "" {
		// Case 1, or a state that already fails: no Secret read.
		return problems, nil
	}
	return s.checkPullSecret(ctx, sa.Name, name)
}

// checkPullSecret checks the metadata of the registry pull secret name of the
// ServiceAccount serviceAccount.
func (s *ServiceAccounts) checkPullSecret(ctx context.Context, serviceAccount, name string) ([]string, error) {
	if s.Metadata == nil {
		return []string{fmt.Sprintf("the control plane has no metadata client to check Secret %q", name)}, nil
	}
	selector := fields.AndSelectors(
		fields.OneTermEqualSelector("metadata.name", name),
		fields.OneTermEqualSelector("type", string(corev1.SecretTypeDockercfg)),
	).String()
	// The metadata client asks for a PartialObjectMetadataList and decodes the
	// answer into PartialObjectMetadata, so no Secret data is kept. Its Accept
	// header ends with a plain application/json fallback: only a server that
	// cannot convert the list (not kube-apiserver for a built-in resource) would
	// send full objects, and the decode still drops their data.
	list, err := s.Metadata.Resource(secretsResource).Namespace(s.Namespace).List(ctx, metav1.ListOptions{FieldSelector: selector})
	switch {
	case apierrors.IsForbidden(err):
		return []string{fmt.Sprintf("the metadata-only list of Secret %q is forbidden", name)}, nil
	case err != nil:
		return nil, fmt.Errorf("list metadata of Secret %s/%s: %w", s.Namespace, name, errors.Join(ErrUnknown, err))
	}
	var secret *metav1.PartialObjectMetadata
	for i := range list.Items {
		if list.Items[i].Name == name && (list.Items[i].Namespace == "" || list.Items[i].Namespace == s.Namespace) {
			secret = &list.Items[i]
			break
		}
	}
	if secret == nil {
		return []string{fmt.Sprintf("no Secret %q of type %s exists", name, corev1.SecretTypeDockercfg)}, nil
	}
	switch value, ok := secret.Annotations[PullSecretServiceAccountAnnotation]; {
	case !ok:
		return []string{fmt.Sprintf("annotation %s of Secret %q is missing", PullSecretServiceAccountAnnotation, name)}, nil
	case value != serviceAccount:
		return []string{fmt.Sprintf("annotation %s of Secret %q does not name ServiceAccount %q",
			PullSecretServiceAccountAnnotation, name, serviceAccount)}, nil
	}
	return nil, nil
}

// Ensure applies the account ServiceAccount and returns once Kubernetes
// confirms that it exists and matches. changed is true when it wrote. It
// returns ErrNamespaceUnavailable, a *ConflictError, a *MismatchError, an
// error wrapping ErrUnknown, or a wrapped API error.
//
// The apply holds only the labels and automountServiceAccountToken. Server-side
// apply with Force cannot remove a field that another field manager added,
// such as a secrets entry. A ServiceAccount whose entries the match rule does
// not accept stays not matching, so the account stays ServiceAccountPending
// and its client is not converged (fail closed) until an operator removes the
// entry. On OpenShift the registry pull secret appears in steps; the retry with
// backoff makes the account match once the last step is done.
func (s *ServiceAccounts) Ensure(ctx context.Context, accountID string) (changed bool, err error) {
	name := ServiceAccountName(accountID)
	client := s.Kube.CoreV1().ServiceAccounts(s.Namespace)
	existing, err := client.Get(ctx, name, metav1.GetOptions{})
	switch {
	case err == nil:
		if other, ok := existing.Labels[AccountIDLabel]; ok && other != accountID {
			return false, &ConflictError{Namespace: s.Namespace, Name: name, OtherAccountID: other}
		}
		problems, checkErr := s.Check(ctx, existing, accountID)
		if checkErr != nil {
			return false, checkErr
		}
		if len(problems) == 0 {
			return false, nil
		}
	case apierrors.IsNotFound(err):
		if nsErr := s.namespaceExists(ctx); nsErr != nil {
			return false, nsErr
		}
	case apierrors.IsForbidden(err):
		return false, fmt.Errorf("read ServiceAccount %s/%s: %w", s.Namespace, name, errors.Join(ErrNamespaceUnavailable, err))
	default:
		return false, fmt.Errorf("read ServiceAccount %s/%s: %w", s.Namespace, name, errors.Join(ErrUnknown, err))
	}
	if err := ctx.Err(); err != nil {
		return false, fmt.Errorf("apply ServiceAccount %s/%s: %w", s.Namespace, name, err)
	}
	apply := corev1apply.ServiceAccount(name, s.Namespace).
		WithLabels(map[string]string{ManagedByLabel: ManagedByValue, AccountIDLabel: accountID}).
		WithAutomountServiceAccountToken(false)
	applied, err := client.Apply(ctx, apply, metav1.ApplyOptions{FieldManager: FieldManager, Force: true})
	if err != nil {
		if apierrors.IsNotFound(err) || apierrors.IsForbidden(err) {
			return false, fmt.Errorf("apply ServiceAccount %s/%s: %w", s.Namespace, name, errors.Join(ErrNamespaceUnavailable, err))
		}
		return false, fmt.Errorf("apply ServiceAccount %s/%s: %w", s.Namespace, name, err)
	}
	// Server-side apply cannot remove fields that another manager owns, such as
	// secrets added out of band. Report them as not matching yet.
	problems, err := s.Check(ctx, applied, accountID)
	if err != nil {
		return true, err
	}
	if len(problems) > 0 {
		return true, &MismatchError{Namespace: s.Namespace, Name: name, Problems: problems}
	}
	return true, nil
}

// namespaceExists distinguishes a missing namespace from a missing
// ServiceAccount. A Forbidden read of the namespace is not evidence that it is
// missing; the apply then reports NotFound or Forbidden, and both mean
// ErrNamespaceUnavailable.
func (s *ServiceAccounts) namespaceExists(ctx context.Context) error {
	_, err := s.Kube.CoreV1().Namespaces().Get(ctx, s.Namespace, metav1.GetOptions{})
	switch {
	case err == nil, apierrors.IsForbidden(err):
		return nil
	case apierrors.IsNotFound(err):
		return fmt.Errorf("namespace %s: %w", s.Namespace, ErrNamespaceUnavailable)
	default:
		return fmt.Errorf("read namespace %s: %w", s.Namespace, errors.Join(ErrUnknown, err))
	}
}

// Delete deletes the account ServiceAccount. An absent object is success. An
// object whose ID label names another account is not ours and stays.
func (s *ServiceAccounts) Delete(ctx context.Context, accountID string) error {
	name := ServiceAccountName(accountID)
	existing, err := s.Kube.CoreV1().ServiceAccounts(s.Namespace).Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read ServiceAccount %s/%s: %w", s.Namespace, name, err)
	}
	if other, ok := existing.Labels[AccountIDLabel]; ok && other != accountID {
		return nil
	}
	return s.DeleteObject(ctx, existing)
}

// DeleteObject deletes one observed ServiceAccount that carries the managed-by
// label, with a UID precondition so a recreated object stays.
func (s *ServiceAccounts) DeleteObject(ctx context.Context, sa *corev1.ServiceAccount) error {
	if sa.Labels[ManagedByLabel] != ManagedByValue {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("delete ServiceAccount %s/%s: %w", s.Namespace, sa.Name, err)
	}
	options := metav1.DeleteOptions{}
	if sa.UID != "" {
		uid := sa.UID
		options.Preconditions = &metav1.Preconditions{UID: &uid}
	}
	err := s.Kube.CoreV1().ServiceAccounts(s.Namespace).Delete(ctx, sa.Name, options)
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("delete ServiceAccount %s/%s: %w", s.Namespace, sa.Name, err)
	}
	return nil
}
