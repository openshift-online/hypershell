package apps

import (
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/types"
	clienttesting "k8s.io/client-go/testing"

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

// Verifies: OSG-SVCX-05.03
func TestReaderReenableAfterRevocation(t *testing.T) {
	k := fake.NewSimpleClientset()
	ctx := t.Context()
	const ns = "openshell-0123456789abcdef"
	for _, value := range []string{"first", "", "", "second", "second"} {
		var err error
		if value == "" {
			err = revokeReader(ctx, k, ns)
		} else {
			err = reconcileReader(ctx, k, ns, []byte("test-ca"), value)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	got, err := k.CoreV1().Secrets(ns).Get(ctx, "hypershell-service-reader", meta.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if string(got.Data["ca.crt"]) != "test-ca" || string(got.Data["grants.json"]) != "second" {
		t.Fatal("reader did not recover")
	}
	patches := 0
	for _, a := range k.Actions() {
		if a.GetVerb() == "patch" {
			patches++
			if a.(clienttesting.PatchAction).GetPatchType() != types.MergePatchType {
				t.Fatal("mixing apply with merge causes field ownership conflict")
			}
		}
	}
	if patches != 2 {
		t.Fatalf("got %d writes after creation, want revocation and restoration", patches)
	}
}

// Verifies: OSG-SVCX-05.03
func TestReenableWaitsForDiscovery(t *testing.T) {
	c := controller{exposure: map[string][2]string{"g": {"enabled", ""}}, connected: map[string]bool{}}
	if state, reason, ok := c.observation("g"); !ok || state != "enabling" || reason != ReasonRoutesPending {
		t.Fatal("reported enabled before discovery connected")
	}
	c.connected["g"] = true
	if state, _, ok := c.observation("g"); !ok || state != "enabled" {
		t.Fatal("live discovery did not restore enabled state")
	}
}

// Verifies: OSG-SVCX-05.03
func TestSettingTransitionObservation(t *testing.T) {
	for state, want := range map[string]bool{"enabled": true, "enabling": true, "disabled": false, "disabling": false} {
		stale := !want
		if matchesSetting(&stale, state) || !matchesSetting(&want, state) || !matchesSetting(nil, state) {
			t.Errorf("wrong generation acknowledgement for %s", state)
		}
	}
}

// Verifies: OSG-SVCX-05.03
func TestReenableWaitsForLazyProxy(t *testing.T) {
	now := time.Now()
	c := controller{connected: map[string]bool{"g": true}, views: map[string][]route{"g": {{Host: "a", Until: now.Add(time.Minute)}, {Host: "b", Until: now.Add(time.Minute)}}}}
	if c.discoveryReadyLocked("g", now) {
		t.Fatal("ready before the proxy exists")
	}
	c.served = map[string]bool{"a": true}
	c.servedBy = map[string]string{"a": "other"}
	if c.discoveryReadyLocked("g", now) {
		t.Fatal("another gateway satisfied readiness")
	}
	c.servedBy["a"] = "g"
	if !c.discoveryReadyLocked("g", now) {
		t.Fatal("withheld sibling hid an active route")
	}
	delete(c.served, "a")
	if !c.discoveryReadyLocked("g", now.Add(time.Hour)) {
		t.Fatal("expired demand prevented idle readiness")
	}
}
