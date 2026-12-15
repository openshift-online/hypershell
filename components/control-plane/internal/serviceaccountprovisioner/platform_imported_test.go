package serviceaccountprovisioner

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/provisioner/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/psaidentity"
	"github.com/openshift-online/hypershell/components/control-plane/internal/serviceaccountkeycloak"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
)

const importedNamespace = "hypershell-psa"

type fakeImportedKeycloak struct {
	calls       []string
	convergeErr error
	deleteErr   error
	imported    bool
	found       bool
	kube        *fake.Clientset
	saAtConv    bool
}

var _ serviceaccountkeycloak.ImportedIdentityKeycloak = (*fakeImportedKeycloak)(nil)

func (f *fakeImportedKeycloak) Configured() bool                           { return true }
func (f *fakeImportedKeycloak) EnsureTelemetryScope(context.Context) error { return nil }
func (f *fakeImportedKeycloak) ListImportedClients(context.Context) ([]serviceaccountkeycloak.ImportedClient, error) {
	return nil, nil
}
func (f *fakeImportedKeycloak) ConvergeImportedClient(ctx context.Context, spec serviceaccountkeycloak.ImportedClientSpec) (*serviceaccountkeycloak.ImportedClientResult, error) {
	f.calls = append(f.calls, "converge")
	if f.kube != nil {
		_, err := f.kube.CoreV1().ServiceAccounts(importedNamespace).Get(ctx, psaidentity.ServiceAccountName(spec.AccountID), metav1.GetOptions{})
		f.saAtConv = err == nil
	}
	if f.convergeErr != nil {
		return nil, f.convergeErr
	}
	if spec.Subject != psaidentity.Subject(importedNamespace, spec.AccountID) || !spec.Enabled {
		return nil, errors.New("unexpected spec")
	}
	return &serviceaccountkeycloak.ImportedClientResult{ClientUUID: "client-uuid", ClientID: "hs-psa-" + spec.AccountID,
		ServiceAccountUserID: "user-id", Username: "service-account-hs-psa-" + spec.AccountID, Created: true, Changed: true}, nil
}
func (f *fakeImportedKeycloak) DeleteImportedClient(context.Context, string) error {
	f.calls = append(f.calls, "delete-client")
	return f.deleteErr
}
func (f *fakeImportedKeycloak) IsImportedClient(context.Context, string, string) (bool, bool, error) {
	return f.imported, f.found, nil
}

func importedServer(t *testing.T, withNamespace bool, objects ...runtime.Object) (*PlatformServer, *fakePlatformProvider, *fakeImportedKeycloak, *fake.Clientset) {
	t.Helper()
	if withNamespace {
		objects = append(objects, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: importedNamespace}})
	}
	kube := fake.NewClientset(objects...)
	kc := &fakeImportedKeycloak{kube: kube}
	provider := &fakePlatformProvider{configured: true}
	identity := &psaidentity.Identity{ServiceAccounts: &psaidentity.ServiceAccounts{Kube: kube, Namespace: importedNamespace}, Keycloak: kc}
	return NewPlatformServer(provider, WithImportedIdentity(identity)), provider, kc, kube
}

func importedRequest() *pb.PlatformServiceAccountProvisionRequest {
	spec := platformSpec()
	spec.ServiceAccountId, spec.ClientId = "35GtY7Example", "hs-psa-35GtY7Example"
	return &pb.PlatformServiceAccountProvisionRequest{Spec: spec, Imported: true}
}

func kubeWrites(kube *fake.Clientset) int {
	n := 0
	for _, a := range kube.Actions() {
		switch a.GetVerb() {
		case "create", "update", "patch", "delete":
			n++
		}
	}
	return n
}

// Provisioner imported path: ServiceAccount, then client, no client secret.
// Verifies: PLAT-PSA-29.01
func TestImportedProvisionAppliesServiceAccountThenClient(t *testing.T) {
	server, provider, kc, kube := importedServer(t, true)
	response, err := server.Provision(t.Context(), importedRequest())
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if response.GetClientSecret() != "" || response.GetClientUuid() != "client-uuid" || response.GetSubject() != "user-id" ||
		response.GetUsername() != "service-account-hs-psa-35GtY7Example" || response.GetClientId() != "hs-psa-35GtY7Example" {
		t.Fatalf("response = %+v", response)
	}
	if !kc.saAtConv {
		t.Fatal("client converged before the ServiceAccount existed")
	}
	if provider.calls != 0 {
		t.Fatal("the REST-created provision path ran for an imported account")
	}
	sa, err := kube.CoreV1().ServiceAccounts(importedNamespace).Get(t.Context(), "hs-psa-35gty7example", metav1.GetOptions{})
	if err != nil || sa.Labels[psaidentity.AccountIDLabel] != "35GtY7Example" {
		t.Fatalf("ServiceAccount: %v %v", sa, err)
	}
}

// Namespace setting unset: FailedPrecondition naming the setting, and no
// Kubernetes or Keycloak call. Without the setting the server has no imported
// Keycloak port at all, so Delete and RegenerateSecret make no origin read
// either (#1294 Decision 25).
// Verifies: PLAT-PSA-29.17, PLAT-PSA-29.20
func TestImportedProvisionWithoutNamespaceSetting(t *testing.T) {
	provider := &fakePlatformProvider{configured: true}
	server := NewPlatformServer(provider)
	_, err := server.Provision(t.Context(), importedRequest())
	if status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), psaidentity.NamespaceSetting) {
		t.Fatalf("err = %v", err)
	}
	if provider.calls != 0 {
		t.Fatalf("Keycloak calls without the namespace setting: provider %d", provider.calls)
	}
	if server.imported != nil || server.identity != nil {
		t.Fatal("imported Keycloak port installed without the namespace setting")
	}
}

func TestImportedProvisionFailures(t *testing.T) {
	conflict := &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: "hs-psa-35gty7example", Namespace: importedNamespace,
		Labels: map[string]string{psaidentity.ManagedByLabel: psaidentity.ManagedByValue, psaidentity.AccountIDLabel: "35gty7example"}}}
	cases := []struct {
		name      string
		withNS    bool
		objects   []runtime.Object
		mutate    func(*fakeImportedKeycloak)
		code      codes.Code
		contains  string
		noConvert bool
	}{
		{"identity provider refused", true, nil, func(f *fakeImportedKeycloak) {
			f.convergeErr = fmt.Errorf("create client hs-psa-35GtY7Example: %w", serviceaccountkeycloak.ErrIdentityProviderMissing)
		}, codes.FailedPrecondition, `identity provider "kubernetes"`, false},
		{"namespace missing", false, nil, nil, codes.FailedPrecondition, importedNamespace, true},
		{"conflict", true, []runtime.Object{conflict}, nil, codes.FailedPrecondition, "hs-psa-35gty7example", true},
		{"origin mismatch", true, nil, func(f *fakeImportedKeycloak) { f.convergeErr = serviceaccountkeycloak.ErrOriginMismatch }, codes.FailedPrecondition, "origin", false},
		{"converge fails", true, nil, func(f *fakeImportedKeycloak) { f.convergeErr = errors.New("down") }, codes.Unavailable, "", false},
		// The provision error names the remaining scope (PLAT-PSA-29.22).
		{"default scope remains", true, nil, func(f *fakeImportedKeycloak) {
			f.convergeErr = errors.Join(serviceaccountkeycloak.ErrImportedClientWrite, fmt.Errorf("read back client hs-psa-35GtY7Example: %w",
				&serviceaccountkeycloak.DefaultScopesRemainError{Names: []string{"service_account"}}))
		}, codes.Unavailable, `still has default client scope "service_account"`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server, _, kc, kube := importedServer(t, tc.withNS, tc.objects...)
			if tc.mutate != nil {
				tc.mutate(kc)
			}
			_, err := server.Provision(t.Context(), importedRequest())
			if status.Code(err) != tc.code || !strings.Contains(err.Error(), tc.contains) {
				t.Fatalf("err = %v, want %v containing %q", err, tc.code, tc.contains)
			}
			for _, c := range kc.calls {
				if c == "converge" && tc.noConvert {
					t.Fatal("client converged after a failed earlier step")
				}
			}
			if tc.name == "conflict" {
				sa, _ := kube.CoreV1().ServiceAccounts(importedNamespace).Get(t.Context(), "hs-psa-35gty7example", metav1.GetOptions{})
				if sa.Labels[psaidentity.AccountIDLabel] != "35gty7example" {
					t.Fatal("conflicting ServiceAccount changed")
				}
			}
		})
	}
}

// A non-imported provision refused with ErrOriginMismatch is FailedPrecondition.
func TestRESTProvisionOriginMismatch(t *testing.T) {
	provider := &fakePlatformProvider{configured: true, err: serviceaccountkeycloak.ErrOriginMismatch}
	_, err := NewPlatformServer(provider).Provision(t.Context(), &pb.PlatformServiceAccountProvisionRequest{Spec: platformSpec()})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("err = %v", err)
	}
}

// RegenerateSecret for an imported client is refused with no write.
// The provider refuses the client of an imported account before any write; the
// server maps that to FailedPrecondition and makes no separate origin read.
func TestRegenerateSecretRefusedForImportedClient(t *testing.T) {
	server, provider, kc, _ := importedServer(t, true)
	kc.imported, kc.found = true, true
	provider.err = serviceaccountkeycloak.ErrImportedNoSecret
	_, err := server.RegenerateSecret(t.Context(), &pb.PlatformServiceAccountRegenerateSecretRequest{ClientUuid: "u", ServiceAccountId: "35GtY7Example"})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("err = %v", err)
	}
	if len(kc.calls) != 0 {
		t.Fatalf("imported Keycloak port calls = %v, want none", kc.calls)
	}
}

// Delete of an imported client deletes the client, then the ServiceAccount; a
// failed client delete keeps the ServiceAccount; a second Delete succeeds.
// Verifies: PLAT-PSA-29.06
func TestDeleteImportedClient(t *testing.T) {
	server, provider, kc, kube := importedServer(t, true)
	if _, err := server.Provision(t.Context(), importedRequest()); err != nil {
		t.Fatal(err)
	}
	kc.imported, kc.found = true, true
	kc.deleteErr = errors.New("down")
	request := &pb.PlatformServiceAccountDeleteRequest{ClientUuid: "client-uuid", ServiceAccountId: "35GtY7Example"}
	if _, err := server.Delete(t.Context(), request); status.Code(err) != codes.Unavailable {
		t.Fatalf("err = %v", err)
	}
	if _, err := kube.CoreV1().ServiceAccounts(importedNamespace).Get(t.Context(), "hs-psa-35gty7example", metav1.GetOptions{}); err != nil {
		t.Fatal("ServiceAccount deleted although the client delete failed")
	}
	kc.deleteErr = nil
	if _, err := server.Delete(t.Context(), request); err != nil {
		t.Fatal(err)
	}
	if _, err := kube.CoreV1().ServiceAccounts(importedNamespace).Get(t.Context(), "hs-psa-35gty7example", metav1.GetOptions{}); err == nil {
		t.Fatal("ServiceAccount remains after delete")
	}
	kc.imported, kc.found = false, false
	writes := kubeWrites(kube)
	if _, err := server.Delete(t.Context(), request); err != nil {
		t.Fatalf("second Delete: %v", err)
	}
	if kubeWrites(kube) != writes {
		t.Fatal("second Delete wrote")
	}
	if provider.calls != 1 {
		t.Fatalf("provider delete calls = %d, want 1 (the second Delete of an absent client)", provider.calls)
	}
}
