package psaidentity

import (
	"context"
	"slices"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

// The configured access token lifespan reaches the client spec of a pass and
// of a provision, which both run Identity.Ensure.
// Verifies: PLAT-PSA-29.28, PLAT-PSA-29.29
func TestEnsurePassesTheConfiguredAccessTokenLifespan(t *testing.T) {
	t.Run("pass", func(t *testing.T) {
		h := newHarness(t, true, nil, account(testID, 1))
		h.r.identity.AccessTokenLifespanSeconds = 170
		h.pass()
		if len(h.errs) != 0 {
			t.Fatalf("pass errors = %v", h.errs)
		}
		h.kc.mu.Lock()
		defer h.kc.mu.Unlock()
		if len(h.kc.lifespans) == 0 || slices.ContainsFunc(h.kc.lifespans, func(v int) bool { return v != 170 }) {
			t.Fatalf("converge lifespans = %v, want only 170", h.kc.lifespans)
		}
	})
	t.Run("provision", func(t *testing.T) {
		kube := fake.NewClientset(&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: testNamespace}})
		kc := newFakeKeycloak()
		identity := &Identity{
			ServiceAccounts: &ServiceAccounts{Kube: kube, Namespace: testNamespace}, Keycloak: kc,
			ExpectedIssuer: "https://sso.example/realms/hypershell", AccessTokenLifespanSeconds: 1,
		}
		if _, err := identity.Ensure(context.Background(), Account{ID: testID, Enabled: true, DetachedCleanup: true}); err != nil {
			t.Fatalf("Ensure: %v", err)
		}
		if !slices.Equal(kc.lifespans, []int{1}) {
			t.Fatalf("converge lifespans = %v, want [1]", kc.lifespans)
		}
	})
}
