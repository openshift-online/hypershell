package apps

import (
	"testing"

	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

// Verifies: OSG-SVCX-05.01
func TestRevokeReader(t *testing.T) {
	k := fake.NewSimpleClientset()
	ctx := t.Context()
	const ns = "openshell-0123456789abcdef"
	if err := revokeReader(ctx, k, ns); err != nil {
		t.Fatal(err)
	}
	grants := k.CoreV1().Secrets(ns)
	grant, err := grants.Create(ctx, &core.Secret{ObjectMeta: meta.ObjectMeta{Name: "hypershell-service-reader", ResourceVersion: "1"}, Data: map[string][]byte{"ca.crt": []byte("untouched"), "grants.json": []byte("prior")}}, meta.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if revokeReader(ctx, k, ns) == nil {
		t.Fatal("accepted unowned reader")
	}
	grant.Labels = map[string]string{"app.kubernetes.io/managed-by": "hypershell-services"}
	if _, err := grants.Update(ctx, grant, meta.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := revokeReader(ctx, k, ns); err != nil {
			t.Fatal(err)
		}
	}
	got, err := grants.Get(ctx, grant.Name, meta.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if string(got.Data["ca.crt"]) != "untouched" || string(got.Data["grants.json"]) != `{"readers":[]}` {
		t.Fatal("incorrect grant revocation")
	}
	patches := 0
	for _, a := range k.Actions() {
		if a.GetVerb() == "patch" {
			patches++
		}
	}
	if patches != 1 {
		t.Fatalf("got %d writes, want one", patches)
	}
}
