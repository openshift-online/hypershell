package apps

import (
	"errors"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	k8stesting "k8s.io/client-go/testing"
)

// A route that the application Gateway rejects is detached; a route without
// a decision yet stays attached until the Gateway reports one.
// Verifies: OSG-SVCX-25
func TestRejectedRouteIsDetached(t *testing.T) {
	g := testGateway()
	s := testService(g, "web", "10.0.0.2")
	name := serviceObjectName(s.Host)
	for _, reject := range []bool{true, false} {
		k := newCluster(t, trustSecret(g))
		k.acceptRoutes, k.rejectRoutes = false, reject
		in := &ingress{cfg: testConfig(), d: k, confirm: confirmedFor(g, s), authz: testAuthz("ca")}
		res, err := in.reconcileGateway(t.Context(), g, []appService{s}, true)
		if err != nil {
			t.Fatalf("reject=%v: %v", reject, err)
		}
		if res.Served[s.Host] || res.Withheld[s.Host] != ReasonRouteNotAccepted {
			t.Fatalf("reject=%v: served %v withheld %v", reject, res.Served, res.Withheld)
		}
		_, err = k.Resource(gvrHTTPRoute).Namespace(g.GatewayNamespace).Get(t.Context(), name, meta.GetOptions{})
		if reject != apierrors.IsNotFound(err) {
			t.Fatalf("reject=%v: route present=%v: %v", reject, err == nil, k.writes())
		}
	}
}

// A failed backend policy removal stops the removal of the controls after
// it, including the trust root the policy uses.
// Verifies: OSG-SVCX-25
func TestGatewayControlRemovalStopsAtFirstFailure(t *testing.T) {
	g := testGateway()
	s := testService(g, "web", "10.0.0.2")
	k := newCluster(t, trustSecret(g))
	in := &ingress{cfg: testConfig(), d: k, confirm: confirmedFor(g, s), authz: testAuthz("ca")}
	if _, err := in.reconcileGateway(t.Context(), g, []appService{s}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := in.detachRoutes(t.Context(), labelAppIngress+"=true", nil); err != nil {
		t.Fatal(err)
	}
	k.PrependReactor("delete", "backendtlspolicies", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("injected delete failure")
	})
	if err := in.removeGatewayControls(t.Context(), g, false); err == nil {
		t.Fatal("failed backend policy removal reported success")
	}
	for _, item := range []struct {
		gvr      schema.GroupVersionResource
		ns, name string
	}{{gvrConfigMap, g.GatewayNamespace, appCAConfigMap}, {gvrNetworkPolicy, g.Namespace, appNetworkPolicy}} {
		if _, err := k.Resource(item.gvr).Namespace(item.ns).Get(t.Context(), item.name, meta.GetOptions{}); err != nil {
			t.Fatalf("%s %s removed after a failed backend policy removal: %v", item.gvr.Resource, item.name, err)
		}
	}
}

// An object created by another writer between the read and the write is
// never adopted: the create fails and no forced apply follows.
// Verifies: OSG-SVCX-18
func TestApplyNeverAdoptsARacingObject(t *testing.T) {
	g := testGateway()
	k := newCluster(t)
	k.PrependReactor("create", "configmaps", func(action k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewAlreadyExists(schema.GroupResource{Resource: "configmaps"}, appCAConfigMap)
	})
	in := &ingress{cfg: testConfig(), d: k}
	if _, err := in.apply(t.Context(), gvrConfigMap, buildCAConfigMap(g, "ca")); !apierrors.IsAlreadyExists(err) {
		t.Fatalf("racing create: %v", err)
	}
	if indexOf(k.writes(), "apply configmaps/"+appCAConfigMap) >= 0 {
		t.Fatalf("forced apply after a failed create: %v", k.writes())
	}
}
