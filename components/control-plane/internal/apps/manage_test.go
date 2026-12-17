package apps

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	kt "k8s.io/client-go/testing"
)

// Verifies: OSG-SVCX-28.01, OSG-SVCX-28.03
func TestProxyCleanupWaitsForEvents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		g := testGateway()
		disabled := false
		k := fake.NewSimpleClientset()
		d := newCluster(t)
		c := &controller{manageSlots: make(chan struct{}, 1), kube: k, disabled: map[string]bool{g.Name: true}, records: map[string]routingRecord{g.Name: {desired: &disabled}}}
		events := c.events(g.Name)
		c.manageSlots <- struct{}{}
		go c.manage(ctx, d, nil, Config{}, g, nil)
		synctest.Wait()
		if len(k.Actions())+len(d.Actions()) != 0 {
			t.Fatal("reconciled without a free worker slot")
		}
		<-c.manageSlots
		synctest.Wait()
		if len(c.manageSlots) != 0 {
			t.Fatal("idle gateway retained a worker slot")
		}
		if len(k.Actions()) == 0 || len(d.Actions()) == 0 {
			t.Fatal("missing initial cleanup")
		}
		k.ClearActions()
		d.ClearActions()
		time.Sleep(2 * time.Minute)
		if len(k.Actions())+len(d.Actions()) != 0 {
			t.Fatal("idle gateway kept polling")
		}
		events.manage <- struct{}{}
		synctest.Wait()
		if len(k.Actions()) == 0 {
			t.Fatal("event did not trigger revocation check")
		}
		k.ClearActions()
		events.drift <- struct{}{}
		synctest.Wait()
		if len(k.Actions()) == 0 {
			t.Fatal("missed drift repair")
		}
		cancel()
		synctest.Wait()
	})
}

// Verifies: OSG-SVCX-28.02, OSG-SVCX-28.03
func TestProvisionerReusesOnlyConfirmedRevision(t *testing.T) {
	ns := testGateway().Namespace
	k := newCluster(t)
	p := &provisioner{Interface: k}
	rv := "1"
	k.PrependReactor("patch", "networkpolicies", func(a kt.Action) (bool, runtime.Object, error) {
		// Simulate a server-defaulted object with a stable resource version.
		o := &unstructured.Unstructured{}
		o.SetName("hypershell-services")
		o.SetNamespace(ns)
		o.SetLabels(map[string]string{labelManagedBy: appManagedBy})
		o.SetResourceVersion(rv)
		return true, o, nil
	})
	k.PrependReactor("get", "networkpolicies", func(a kt.Action) (bool, runtime.Object, error) {
		o := &unstructured.Unstructured{}
		o.SetLabels(map[string]string{labelManagedBy: appManagedBy})
		o.SetResourceVersion(rv)
		return true, o, nil
	})
	check := func(want int) {
		t.Helper()
		k.ClearActions()
		if err := isolateSupervisor(t.Context(), p, ns); err != nil {
			t.Fatal(err)
		}
		if got := len(k.writes()); got != want {
			t.Fatalf("writes %d, want %d", got, want)
		}
	}
	check(1)
	check(0)
	rv = "2"
	check(1)
	check(0)
}

// Verifies: OSG-SVCX-28.02
func TestUnchangedProxySecretSkipsPatch(t *testing.T) {
	g := testGateway()
	data := map[string][]byte{"cookie": []byte("example")}
	k := fake.NewSimpleClientset(&core.Secret{ObjectMeta: meta.ObjectMeta{Name: proxy, Namespace: g.GatewayNamespace, Labels: map[string]string{"app.kubernetes.io/managed-by": "hypershell-services"}}, Data: data})
	if err := writeSecret(t.Context(), k, g.GatewayNamespace, proxy, data); err != nil {
		t.Fatal(err)
	}
	if actions := k.Actions(); len(actions) != 1 || actions[0].GetVerb() != "get" {
		t.Fatal("unchanged secret was rewritten")
	}
}
