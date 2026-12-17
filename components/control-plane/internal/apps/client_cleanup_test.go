package apps

import (
	"context"
	"errors"
	"strings"
	"testing"

	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

type retryRemoval struct{ calls int }

func (r *retryRemoval) DeleteAppClient(_ context.Context, id, ns string) error {
	r.calls++
	if r.calls == 1 || id != "hypershell-services-"+ns {
		return errors.New("not removed")
	}
	return nil
}

// Verifies: OSG-SVCX-18.01
func TestClientDeletionResumesFromInventory(t *testing.T) {
	const ns = "openshell-0123456789abcdef"
	k := fake.NewSimpleClientset()
	ctx := t.Context()
	admin := &retryRemoval{}
	for range 2 {
		if err := trackClient(ctx, k, "spoke", ns); err != nil {
			t.Fatal(err)
		}
	}
	if err := cleanupClients(ctx, k, admin, "spoke", map[string]bool{ns: true}); err != nil || admin.calls != 0 {
		t.Fatal("attempted live deletion")
	}
	if err := cleanupClients(ctx, k, admin, "spoke", nil); err == nil || !strings.Contains(err.Error(), "not removed") {
		t.Fatalf("lost deletion failure cause: %v", err)
	}
	if _, err := k.CoreV1().ConfigMaps("spoke").Get(ctx, cleanupPrefix+ns, meta.GetOptions{}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := cleanupClients(ctx, k, admin, "spoke", nil); err != nil {
			t.Fatal(err)
		}
	}
	if admin.calls != 2 {
		t.Fatal("cleanup not idempotent")
	}
}
