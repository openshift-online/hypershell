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
	corev1apply "k8s.io/client-go/applyconfigurations/core/v1"
	"k8s.io/client-go/kubernetes"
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

// ServiceAccounts writes the account ServiceAccounts in one namespace. It
// writes nothing else in that namespace.
type ServiceAccounts struct {
	Kube      kubernetes.Interface
	Namespace string
}

// Matches reports whether sa has every value that PLAT-PSA-29 requires for the
// account.
func Matches(sa *corev1.ServiceAccount, accountID string) bool {
	if sa == nil || sa.Labels[ManagedByLabel] != ManagedByValue || sa.Labels[AccountIDLabel] != accountID {
		return false
	}
	if sa.AutomountServiceAccountToken == nil || *sa.AutomountServiceAccountToken {
		return false
	}
	return len(sa.Secrets) == 0 && len(sa.ImagePullSecrets) == 0
}

// Ensure applies the account ServiceAccount and returns once Kubernetes
// confirms that it exists and matches. changed is true when it wrote. It
// returns ErrNamespaceUnavailable, a *ConflictError, or a wrapped API error.
//
// Server-side apply with Force cannot remove a field that another field
// manager added, such as a secrets entry. Such a ServiceAccount stays not
// matching, so the account stays ServiceAccountPending and its client is not
// converged (fail closed) until an operator removes the field.
func (s *ServiceAccounts) Ensure(ctx context.Context, accountID string) (changed bool, err error) {
	name := ServiceAccountName(accountID)
	client := s.Kube.CoreV1().ServiceAccounts(s.Namespace)
	existing, err := client.Get(ctx, name, metav1.GetOptions{})
	switch {
	case err == nil:
		if other, ok := existing.Labels[AccountIDLabel]; ok && other != accountID {
			return false, &ConflictError{Namespace: s.Namespace, Name: name, OtherAccountID: other}
		}
		if Matches(existing, accountID) {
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
	if !Matches(applied, accountID) {
		return true, fmt.Errorf("ServiceAccount %s/%s does not match after apply", s.Namespace, name)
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
