package reconciler

import (
	"context"
	"errors"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/exposure"
	"github.com/openshift-online/hypershell/components/control-plane/internal/gateway"
	"google.golang.org/grpc"
	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes"
	k8sfake "k8s.io/client-go/kubernetes/fake"
)

// fakeExposure is a stub Gateway Exposure port for driving the health
// reconciler's route-readiness decision logic.
type fakeExposure struct {
	readiness exposure.Readiness
	err       error
}

func (f fakeExposure) ResolveAddress(context.Context, exposure.Request) (string, error) {
	return "", nil
}

func (f fakeExposure) ObserveReadiness(context.Context, exposure.Request) (exposure.Readiness, error) {
	return f.readiness, f.err
}

func newHealthRec(exp exposure.Port, now func() time.Time, timeout time.Duration) *GatewayHealthReconciler {
	return &GatewayHealthReconciler{
		exposure:                exp,
		routeReadyTimeout:       timeout,
		deploymentReadyTimeout:  timeout,
		now:                     now,
		routeNotReadySince:      make(map[string]time.Time),
		deploymentNotReadySince: make(map[string]time.Time),
	}
}

func fixedClock(t time.Time) func() time.Time {
	return func() time.Time { return t }
}

func routedGateway(id, namespace string) *pb.Gateway {
	route := `{"host":"gw.example.com"}`
	return &pb.Gateway{
		Metadata:  &pb.ObjectReference{Id: id},
		Namespace: namespace,
		Route:     &route,
	}
}

// Verifies: OSG-CON-09.01
func TestSyncConsoleAddressUsesSelectedHTTPRouteExposure(t *testing.T) {
	t.Setenv("GATEWAY_API_BASE_DOMAIN", "apps.example.com")
	t.Setenv("GATEWAY_API_GATEWAY_NAME", "openshell-grpc-gateway")
	const namespace = "openshell-abc"

	for _, tc := range []struct {
		name        string
		accepted    bool
		current     string
		wantReady   bool
		wantAddress string
	}{
		{
			name:        "accepted HTTPRoute publishes the address",
			accepted:    true,
			wantReady:   true,
			wantAddress: "https://console-openshell-abc.apps.example.com",
		},
		{
			name:        "rejected HTTPRoute clears the address",
			current:     "https://console-openshell-abc.apps.example.com",
			wantAddress: "",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			replicas := int32(1)
			clientset := k8sfake.NewSimpleClientset(&appsv1.Deployment{
				ObjectMeta: metav1.ObjectMeta{Name: gateway.ConsoleDeploymentName, Namespace: namespace},
				Spec:       appsv1.DeploymentSpec{Replicas: &replicas},
				Status:     appsv1.DeploymentStatus{ReadyReplicas: replicas},
			})

			status := "False"
			reason := "NoMatchingListenerHostname"
			if tc.accepted {
				status = "True"
				reason = "Accepted"
			}
			route := &unstructured.Unstructured{Object: map[string]interface{}{
				"apiVersion": "gateway.networking.k8s.io/v1",
				"kind":       "HTTPRoute",
				"metadata": map[string]interface{}{
					"name":      gateway.ConsoleDeploymentName,
					"namespace": namespace,
				},
				"spec": map[string]interface{}{
					// The exposure must serve the derived console host for the address
					// to be published (see TestSyncConsoleAddressDedicatedRouteMismatchRetractsAddress below).
					"hostnames": []interface{}{"console-" + namespace + ".apps.example.com"},
					"parentRefs": []interface{}{
						map[string]interface{}{
							"name":        "openshell-grpc-gateway",
							"namespace":   "openshift-ingress",
							"sectionName": "https",
						},
					},
				},
				"status": map[string]interface{}{
					"parents": []interface{}{
						map[string]interface{}{
							"controllerName": "gateway.example/controller",
							"conditions": []interface{}{
								map[string]interface{}{"type": "Accepted", "status": status, "reason": reason},
								map[string]interface{}{"type": "ResolvedRefs", "status": "True", "reason": "ResolvedRefs"},
							},
						},
					},
				},
			}}
			httpRouteGVR := schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "httproutes"}
			dynamicClient := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(
				runtime.NewScheme(),
				map[schema.GroupVersionResource]string{httpRouteGVR: "HTTPRouteList"},
				route,
			)

			var gotAddress string
			updates := 0
			client := &fakeGatewayClient{updateFn: func(_ context.Context, request *pb.UpdateGatewayRequest, _ ...grpc.CallOption) (*pb.UpdateGatewayResponse, error) {
				updates++
				if request.ConsoleAddress == nil {
					t.Fatal("console address update is nil")
				}
				gotAddress = *request.ConsoleAddress
				return &pb.UpdateGatewayResponse{}, nil
			}}
			gw := routedGateway("gw-1", namespace)
			gw.ConsoleAddress = &tc.current

			ready := syncConsoleAddress(context.Background(), clientset, dynamicClient, client, "gw-1", gw)
			if ready != tc.wantReady {
				t.Fatalf("ready = %v, want %v", ready, tc.wantReady)
			}
			if gotAddress != tc.wantAddress {
				t.Fatalf("console address = %q, want %q", gotAddress, tc.wantAddress)
			}
			if updates != 1 {
				t.Fatalf("address updates = %d, want 1", updates)
			}
		})
	}
}

func TestSyncConsoleAddressClearsAddressWithoutBaseDomain(t *testing.T) {
	t.Setenv("GATEWAY_API_BASE_DOMAIN", "")
	current := "https://console-openshell-abc.apps.example.com"
	gw := routedGateway("gw-1", "openshell-abc")
	gw.ConsoleAddress = &current

	var gotAddress string
	client := &fakeGatewayClient{updateFn: func(_ context.Context, request *pb.UpdateGatewayRequest, _ ...grpc.CallOption) (*pb.UpdateGatewayResponse, error) {
		if request.ConsoleAddress == nil {
			t.Fatal("console address update is nil")
		}
		gotAddress = *request.ConsoleAddress
		return &pb.UpdateGatewayResponse{}, nil
	}}

	ready := syncConsoleAddress(
		context.Background(),
		k8sfake.NewSimpleClientset(),
		nil,
		client,
		"gw-1",
		gw,
	)
	if ready {
		t.Fatal("ready = true, want false without a base domain")
	}
	if gotAddress != "" {
		t.Fatalf("console address = %q, want empty", gotAddress)
	}
}

// consoleRouteConfig is the single resolver every console path keys on. The
// dedicated-route opt-in must survive the parse, or the console-address
// publisher and the console self-heal drift onto the shared ingress while the
// published address keeps pointing at the dedicated host.
func TestConsoleRouteConfig(t *testing.T) {
	t.Run("dedicated-route opt-in is preserved", func(t *testing.T) {
		route := `{"certificate":{}}`
		gw := &pb.Gateway{Metadata: &pb.ObjectReference{Id: "gw-1"}, Namespace: "openshell-abc", Route: &route}
		cfg := consoleRouteConfig(gw)
		if cfg.Certificate == nil {
			t.Fatal("expected the dedicated-certificate opt-in to be preserved")
		}
	})

	t.Run("absent route resolves without the opt-in", func(t *testing.T) {
		gw := &pb.Gateway{Metadata: &pb.ObjectReference{Id: "gw-1"}, Namespace: "openshell-abc"}
		cfg := consoleRouteConfig(gw)
		if cfg.Certificate != nil {
			t.Error("expected no dedicated-certificate opt-in")
		}
	})

	t.Run("invalid route is treated as not opted in", func(t *testing.T) {
		route := `{"host":`
		gw := &pb.Gateway{Metadata: &pb.ObjectReference{Id: "gw-1"}, Namespace: "openshell-abc", Route: &route}
		cfg := consoleRouteConfig(gw)
		if cfg.Certificate != nil {
			t.Error("expected an invalid route to resolve without the opt-in")
		}
	})
}

// A dedicated-route gateway whose console exposure serves the SHARED host is
// not servable, whatever the exposure's own readiness says: the dedicated
// console host the route opt-in derives resolves to a Gateway with no listener
// for it (through the shared wildcard DNS), so the URL would present a
// name-mismatched certificate. syncConsoleAddress must retract the published
// address instead of advertising it, which is also what drives the console
// self-heal that converges the exposure onto the dedicated host.
// Verifies: OSG-CON-09.02
func TestSyncConsoleAddressDedicatedRouteMismatchRetractsAddress(t *testing.T) {
	t.Setenv("GATEWAY_API_BASE_DOMAIN", "apps.example.com")
	t.Setenv("GATEWAY_API_GATEWAY_NAME", "openshell-grpc-gateway")
	const namespace = "openshell-abc"

	replicas := int32(1)
	clientset := k8sfake.NewSimpleClientset(&appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: gateway.ConsoleDeploymentName, Namespace: namespace},
		Spec:       appsv1.DeploymentSpec{Replicas: &replicas},
		Status:     appsv1.DeploymentStatus{ReadyReplicas: replicas},
	})

	// A fully accepted console HTTPRoute -- on the SHARED host and the shared
	// Gateway, the shape a pre-dedicated provisioning (or a self-heal that
	// dropped the route config) leaves behind.
	consoleRoute := &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "gateway.networking.k8s.io/v1",
		"kind":       "HTTPRoute",
		"metadata": map[string]interface{}{
			"name":      gateway.ConsoleDeploymentName,
			"namespace": namespace,
		},
		"spec": map[string]interface{}{
			"hostnames": []interface{}{"console-" + namespace + ".apps.example.com"},
			"parentRefs": []interface{}{
				map[string]interface{}{
					"name":        "openshell-grpc-gateway",
					"namespace":   "openshift-ingress",
					"sectionName": "https",
				},
			},
		},
		"status": map[string]interface{}{
			"parents": []interface{}{
				map[string]interface{}{
					"controllerName": "gateway.example/controller",
					"conditions": []interface{}{
						map[string]interface{}{"type": "Accepted", "status": "True", "reason": "Accepted"},
						map[string]interface{}{"type": "ResolvedRefs", "status": "True", "reason": "ResolvedRefs"},
					},
				},
			},
		},
	}}
	httpRouteGVR := schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "httproutes"}
	dynamicClient := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(
		runtime.NewScheme(),
		map[schema.GroupVersionResource]string{httpRouteGVR: "HTTPRouteList"},
		consoleRoute,
	)

	var gotAddress string
	client := &fakeGatewayClient{updateFn: func(_ context.Context, request *pb.UpdateGatewayRequest, _ ...grpc.CallOption) (*pb.UpdateGatewayResponse, error) {
		if request.ConsoleAddress == nil {
			t.Fatal("console address update is nil")
		}
		gotAddress = *request.ConsoleAddress
		return &pb.UpdateGatewayResponse{}, nil
	}}

	route := `{"certificate":{}}`
	gw := &pb.Gateway{
		Metadata:       &pb.ObjectReference{Id: "gw-1"},
		Namespace:      namespace,
		Route:          &route,
		ConsoleAddress: strPtr("https://console-" + namespace + ".gw-" + namespace + ".apps.example.com"),
	}

	ready := syncConsoleAddress(context.Background(), clientset, dynamicClient, client, "gw-1", gw)
	if ready {
		t.Fatal("ready = true, want false when the exposure serves the shared host of a dedicated-route gateway")
	}
	if gotAddress != "" {
		t.Fatalf("console address = %q, want it retracted", gotAddress)
	}
}

func TestObservedGatewayHealthUpdate_PreservesKeycloakMarkersWhenHealthy(t *testing.T) {
	markers := map[string]string{
		"missing client":   gatewayKeycloakClientMissingStatus,
		"invalid identity": gatewayKeycloakClientInvalidStatus,
	}
	for name, marker := range markers {
		t.Run(name, func(t *testing.T) {
			// Verifies: OSG-KCLK-02.03, OSG-KCLK-02.04
			t.Run("already Running emits no update", func(t *testing.T) {
				update := observedGatewayHealthUpdate(
					"gw-1",
					"Running",
					marker,
					"Running",
					"Healthy",
				)
				if update != nil {
					t.Fatalf("observedGatewayHealthUpdate() = %#v, want nil so status remains visible", update)
				}
			})

			// Verifies: OSG-KCLK-02.03, OSG-KCLK-02.04
			t.Run("phase promotion omits status", func(t *testing.T) {
				update := observedGatewayHealthUpdate(
					"gw-1",
					"Provisioning",
					marker,
					"Running",
					"Healthy",
				)
				if update == nil {
					t.Fatal("observedGatewayHealthUpdate() = nil, want phase-only promotion")
					return
				}
				if update.Phase == nil || update.GetPhase() != "Running" {
					t.Fatalf("phase = %v, want Running", update.Phase)
				}
				if update.Status != nil {
					t.Fatalf("status = %q, want omitted to preserve Keycloak marker", update.GetStatus())
				}
			})
		})
	}

}

func cond(status pb.ProvisioningConditionStatus) *pb.ProvisioningCondition {
	return &pb.ProvisioningCondition{Type: "x", ConditionStatus: status}
}

func TestAllConditionsComplete(t *testing.T) {
	complete := pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_COMPLETE
	inProgress := pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_IN_PROGRESS
	tests := []struct {
		name  string
		conds []*pb.ProvisioningCondition
		want  bool
	}{
		{"empty is not complete", nil, false},
		{"all complete", []*pb.ProvisioningCondition{cond(complete), cond(complete)}, true},
		{"one unfinished", []*pb.ProvisioningCondition{cond(complete), cond(inProgress)}, false},
		{"pending bootstrap marker is not the health loop's to finish", []*pb.ProvisioningCondition{
			cond(complete),
			{Type: gateway.ConditionDefaultWorkspaceBootstrapReady, ConditionStatus: pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_PENDING},
		}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := allConditionsComplete(tc.conds); got != tc.want {
				t.Errorf("allConditionsComplete = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCompletedConditions_PreservesSetAndMarksComplete(t *testing.T) {
	in := []*pb.ProvisioningCondition{
		{Type: gateway.ConditionEnvironmentReady, ConditionStatus: pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_COMPLETE},
		{Type: gateway.ConditionGatewayDeployed, ConditionStatus: pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_IN_PROGRESS, Message: "applying"},
		{Type: gateway.ConditionGatewayHealthy, ConditionStatus: pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_PENDING},
	}
	out := completedConditions(in)
	if len(out) != len(in) {
		t.Fatalf("len = %d, want %d (condition set must be preserved)", len(out), len(in))
	}
	for i, c := range out {
		if c.GetType() != in[i].GetType() {
			t.Errorf("condition[%d] type = %q, want %q (order/set preserved)", i, c.GetType(), in[i].GetType())
		}
		if c.GetConditionStatus() != pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_COMPLETE {
			t.Errorf("condition[%d] status = %v, want Complete", i, c.GetConditionStatus())
		}
		if c.GetMessage() != "" {
			t.Errorf("condition[%d] message = %q, want cleared", i, c.GetMessage())
		}
	}
	if !allConditionsComplete(out) {
		t.Error("completedConditions output must satisfy allConditionsComplete")
	}
}

// Verifies: OSG-HLTH-03.09
func TestCompletedConditions_LeavesBootstrapMarker(t *testing.T) {
	in := []*pb.ProvisioningCondition{
		{Type: gateway.ConditionGatewayDeployed, ConditionStatus: pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_COMPLETE},
		{Type: gateway.ConditionDefaultWorkspaceBootstrapReady, ConditionStatus: pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_PENDING},
		{Type: gateway.ConditionGatewayHealthy, ConditionStatus: pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_IN_PROGRESS},
	}
	out := completedConditions(in)
	if got := out[1].GetConditionStatus(); got != pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_PENDING {
		t.Errorf("bootstrap marker status = %v, want Pending: only the provisioning path publishes it", got)
	}
	if got := out[2].GetConditionStatus(); got != pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_COMPLETE {
		t.Errorf("GatewayHealthy status = %v, want Complete", got)
	}
}

// Verifies: OSG-HLTH-03.09
func TestReconcileGatewayHealth_PromotionLeavesBootstrapMarkerPending(t *testing.T) {
	const namespace = "openshell-bootstrap-marker"
	clientset := k8sfake.NewSimpleClientset(
		healthGatewayDeployment(namespace, 1, 2, 2, 1, 1, 1),
	)
	h := newSettledHealthRec(clientset, "gw-1")

	var update *pb.UpdateGatewayRequest
	client := &fakeGatewayClient{updateFn: func(_ context.Context, in *pb.UpdateGatewayRequest, _ ...grpc.CallOption) (*pb.UpdateGatewayResponse, error) {
		update = in
		return &pb.UpdateGatewayResponse{}, nil
	}}

	gw := settledGateway("gw-1", namespace, "Provisioning", "")
	observed := int64(1)
	gw.Generation = 1
	gw.ObservedGeneration = &observed
	gw.ProvisioningConditions = []*pb.ProvisioningCondition{
		{Type: gateway.ConditionGatewayDeployed, ConditionStatus: pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_COMPLETE},
		{Type: gateway.ConditionDefaultWorkspaceBootstrapReady, ConditionStatus: pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_PENDING},
		{Type: gateway.ConditionGatewayHealthy, ConditionStatus: pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_IN_PROGRESS},
	}
	h.reconcileGatewayHealth(context.Background(), client, gw)

	if update == nil || update.GetPhase() != "Running" {
		t.Fatalf("update = %v, want a promotion to Running", update)
	}
	statuses := map[string]pb.ProvisioningConditionStatus{}
	for _, c := range update.GetProvisioningConditions() {
		statuses[c.GetType()] = c.GetConditionStatus()
	}
	if statuses[gateway.ConditionGatewayHealthy] != pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_COMPLETE {
		t.Errorf("GatewayHealthy = %v, want Complete", statuses[gateway.ConditionGatewayHealthy])
	}
	if statuses[gateway.ConditionDefaultWorkspaceBootstrapReady] != pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_PENDING {
		t.Errorf("DefaultWorkspaceBootstrapReady = %v, want Pending until the bootstrap admin exists",
			statuses[gateway.ConditionDefaultWorkspaceBootstrapReady])
	}
}

// Verifies: OSG-HLTH-01.02
func TestEvaluateRouteReadiness_ReadyBecomesRunning(t *testing.T) {
	h := newHealthRec(fakeExposure{readiness: exposure.Readiness{Ready: true}}, fixedClock(time.Unix(0, 0)), 10*time.Minute)
	for _, phase := range []string{"Provisioning", "Degraded"} {
		gotPhase, gotStatus := h.evaluateRouteReadiness(context.Background(), "id", "ns", "grpcs://ns.example.com:443", phase)
		if gotPhase != "Running" || gotStatus != "Healthy" {
			t.Fatalf("from %s: got (%q,%q), want (Running,Healthy)", phase, gotPhase, gotStatus)
		}
	}
}

// Verifies: OSG-HLTH-01.01
func TestEvaluateRouteReadiness_ProvisioningWithinGraceStaysProvisioning(t *testing.T) {
	h := newHealthRec(
		fakeExposure{readiness: exposure.Readiness{Ready: false, Reason: "gateway not programmed: Pending"}},
		fixedClock(time.Unix(1000, 0)),
		10*time.Minute,
	)
	gotPhase, gotStatus := h.evaluateRouteReadiness(context.Background(), "id", "ns", "grpcs://ns.example.com:443", "Provisioning")
	if gotPhase != "Provisioning" {
		t.Fatalf("got phase %q, want Provisioning", gotPhase)
	}
	if gotStatus != "gateway not programmed: Pending" {
		t.Fatalf("got status %q, want the exposure reason", gotStatus)
	}
}

// Verifies: OSG-HLTH-01.04
func TestEvaluateRouteReadiness_ProvisioningBeyondGraceBecomesDegraded(t *testing.T) {
	base := time.Unix(1000, 0)
	cur := base
	h := newHealthRec(
		fakeExposure{readiness: exposure.Readiness{Ready: false, Reason: "gateway not programmed: Pending"}},
		func() time.Time { return cur },
		10*time.Minute,
	)

	// First observation starts the grace window.
	if gotPhase, _ := h.evaluateRouteReadiness(context.Background(), "id", "ns", "grpcs://ns.example.com:443", "Provisioning"); gotPhase != "Provisioning" {
		t.Fatalf("first tick: got %q, want Provisioning", gotPhase)
	}

	// Advance past the grace window; the gateway must move to Degraded.
	cur = base.Add(11 * time.Minute)
	gotPhase, gotStatus := h.evaluateRouteReadiness(context.Background(), "id", "ns", "grpcs://ns.example.com:443", "Provisioning")
	if gotPhase != "Degraded" {
		t.Fatalf("after grace: got %q, want Degraded", gotPhase)
	}
	if !strings.Contains(gotStatus, "route not ready after") {
		t.Fatalf("status %q should record the grace-window expiry", gotStatus)
	}
}

// Verifies: OSG-HLTH-02.02
func TestEvaluateRouteReadiness_RunningLosesReadinessBecomesDegraded(t *testing.T) {
	h := newHealthRec(
		fakeExposure{readiness: exposure.Readiness{Ready: false, Reason: "gateway has no assigned address"}},
		fixedClock(time.Unix(0, 0)),
		10*time.Minute,
	)
	// A Running gateway that loses readiness is Degraded immediately, with no
	// grace window.
	gotPhase, gotStatus := h.evaluateRouteReadiness(context.Background(), "id", "ns", "grpcs://ns.example.com:443", "Running")
	if gotPhase != "Degraded" {
		t.Fatalf("got %q, want Degraded", gotPhase)
	}
	if gotStatus != "gateway has no assigned address" {
		t.Fatalf("got status %q, want the exposure reason", gotStatus)
	}
}

func TestEvaluateRouteReadiness_DegradedStaysDegraded(t *testing.T) {
	h := newHealthRec(
		fakeExposure{readiness: exposure.Readiness{Ready: false, Reason: "gateway not programmed: Pending"}},
		fixedClock(time.Unix(0, 0)),
		10*time.Minute,
	)
	if gotPhase, _ := h.evaluateRouteReadiness(context.Background(), "id", "ns", "grpcs://ns.example.com:443", "Degraded"); gotPhase != "Degraded" {
		t.Fatalf("got %q, want Degraded", gotPhase)
	}
}

func TestEvaluateRouteReadiness_ObserveErrorLeavesPhaseUntouched(t *testing.T) {
	h := newHealthRec(
		fakeExposure{err: context.DeadlineExceeded},
		fixedClock(time.Unix(0, 0)),
		10*time.Minute,
	)
	gotPhase, gotStatus := h.evaluateRouteReadiness(context.Background(), "id", "ns", "grpcs://ns.example.com:443", "Provisioning")
	if gotPhase != "" || gotStatus != "" {
		t.Fatalf("on observe error got (%q,%q), want empty (leave untouched)", gotPhase, gotStatus)
	}
}

// capturingExposure records the last Request it observed readiness for, so a
// test can assert what the health reconciler forwarded to the port.
type capturingExposure struct {
	readiness exposure.Readiness
	lastReq   exposure.Request
}

func (c *capturingExposure) ResolveAddress(context.Context, exposure.Request) (string, error) {
	return "", nil
}

func (c *capturingExposure) ObserveReadiness(_ context.Context, req exposure.Request) (exposure.Readiness, error) {
	c.lastReq = req
	return c.readiness, nil
}

// The health reconciler forwards the Gateway's already-persisted routeAddress
// to the exposure port on every observation, so the port can gate readiness on
// it having been published.
//
// Verifies: OSG-HLTH-01.09
func TestEvaluateRouteReadiness_ForwardsRouteAddress(t *testing.T) {
	exp := &capturingExposure{readiness: exposure.Readiness{Ready: false, Reason: "route address not yet published"}}
	h := newHealthRec(exp, fixedClock(time.Unix(0, 0)), 10*time.Minute)

	h.evaluateRouteReadiness(context.Background(), "id", "ns", "", "Provisioning")
	if exp.lastReq.RouteAddress != "" {
		t.Fatalf("RouteAddress = %q, want empty", exp.lastReq.RouteAddress)
	}

	h.evaluateRouteReadiness(context.Background(), "id", "ns", "grpcs://ns.example.com:443", "Provisioning")
	if want := "grpcs://ns.example.com:443"; exp.lastReq.RouteAddress != want {
		t.Fatalf("RouteAddress = %q, want %q", exp.lastReq.RouteAddress, want)
	}
	if exp.lastReq.Namespace != "ns" {
		t.Fatalf("Namespace = %q, want %q", exp.lastReq.Namespace, "ns")
	}
}

// healthGatewayDeployment builds a gateway Deployment fixture with the given spec
// and observed status, so the reconcile-level health-loop tests can drive
// ObserveGatewayRollout end to end.
func healthGatewayDeployment(namespace string, replicas, generation, observedGeneration, updated, total, available int32) *appsv1.Deployment {
	r := replicas
	deploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:       gateway.GatewayDeploymentName,
			Namespace:  namespace,
			Generation: int64(generation),
		},
		Spec: appsv1.DeploymentSpec{Replicas: &r},
		Status: appsv1.DeploymentStatus{
			ObservedGeneration: int64(observedGeneration),
			UpdatedReplicas:    updated,
			Replicas:           total,
			AvailableReplicas:  available,
		},
	}
	return deploy
}

// newSettledHealthRec builds a health reconciler for the reconcileGatewayHealth
// path: the given clientset backs ObserveGatewayRollout and the exposure port
// reports the route Ready, so the phase is decided by the Deployment rollout.
func newSettledHealthRec(clientset kubernetes.Interface, gatewayID string) *GatewayHealthReconciler {
	now := fixedClock(time.Unix(2000, 0))
	h := &GatewayHealthReconciler{
		clientset:               clientset,
		now:                     now,
		deploymentReadyTimeout:  defaultDeploymentReadyTimeout,
		routeNotReadySince:      make(map[string]time.Time),
		deploymentNotReadySince: make(map[string]time.Time),
		exposure:                fakeExposure{readiness: exposure.Readiness{Ready: true}},
		// Default gateways now resolve to the vault driver; treat Vault as reachable
		// here so settled-health tests exercise readiness/release logic, not Vault.
		// Vault-degradation behavior is covered by TestReconcileGatewayHealth_VaultUnreachable.
		vaultReachable: func(context.Context, kubernetes.Interface) error { return nil },
	}
	return h
}

// settledGateway builds a Gateway with no route document, which every gateway
// resolves as routed.
func settledGateway(id, namespace, phase, status string) *pb.Gateway {
	return &pb.Gateway{
		Metadata:  &pb.ObjectReference{Id: id},
		Namespace: namespace,
		Phase:     &phase,
		Status:    &status,
	}
}

// A new revision rolling out is owned by the provisioning path: the health loop
// must leave the phase untouched and must not report the gateway ready. See
// openshell-gateway-health.spec.md.
func TestReconcileGatewayHealth_RollingOutDefers(t *testing.T) {
	const namespace = "openshell-roll"
	// Spec observed (gen==observed) but the updated replica is not yet rolled out
	// while an old replica still serves: a roll in progress.
	clientset := k8sfake.NewSimpleClientset(
		healthGatewayDeployment(namespace, 1, 2, 2, 0, 1, 1),
	)
	h := newSettledHealthRec(clientset, "gw-1")

	var updates []*pb.UpdateGatewayRequest
	client := &fakeGatewayClient{updateFn: func(_ context.Context, in *pb.UpdateGatewayRequest, _ ...grpc.CallOption) (*pb.UpdateGatewayResponse, error) {
		updates = append(updates, in)
		return &pb.UpdateGatewayResponse{}, nil
	}}

	gw := settledGateway("gw-1", namespace, "Provisioning", "")
	ns, ready := h.reconcileGatewayHealth(context.Background(), client, gw)
	if ns != namespace {
		t.Errorf("namespace = %q, want %q", ns, namespace)
	}
	if ready {
		t.Error("ready = true, want false during a rollout")
	}
	for _, u := range updates {
		if u.Phase != nil {
			t.Errorf("phase updated to %q during a rollout; the provisioning path owns this transition", u.GetPhase())
		}
	}
}

type fakeGatewayClient struct {
	pb.GatewayServiceClient
	listFn   func(ctx context.Context, in *pb.ListGatewaysRequest, opts ...grpc.CallOption) (*pb.ListGatewaysResponse, error)
	updateFn func(ctx context.Context, in *pb.UpdateGatewayRequest, opts ...grpc.CallOption) (*pb.UpdateGatewayResponse, error)
}

func (f *fakeGatewayClient) ListGateways(ctx context.Context, in *pb.ListGatewaysRequest, opts ...grpc.CallOption) (*pb.ListGatewaysResponse, error) {
	if f.listFn != nil {
		return f.listFn(ctx, in, opts...)
	}
	return &pb.ListGatewaysResponse{}, nil
}

func (f *fakeGatewayClient) UpdateGateway(ctx context.Context, in *pb.UpdateGatewayRequest, opts ...grpc.CallOption) (*pb.UpdateGatewayResponse, error) {
	if f.updateFn != nil {
		return f.updateFn(ctx, in, opts...)
	}
	return &pb.UpdateGatewayResponse{}, nil
}

// Verifies: OSG-HLTH-04.05
func TestRunGatewayWorkersDoesNotBlockOtherGateways(t *testing.T) {
	slowStarted := make(chan struct{})
	releaseSlow := make(chan struct{})
	processed := make(chan string, 3)
	finished := make(chan struct{})

	gateways := []*pb.Gateway{
		{Metadata: &pb.ObjectReference{Id: "slow"}},
		{Metadata: &pb.ObjectReference{Id: "fast"}},
		{Metadata: &pb.ObjectReference{Id: "fast"}},
	}
	go func() {
		runGatewayWorkers(context.Background(), gateways, func(gatewayRecord *pb.Gateway) {
			gatewayID := gatewayRecord.GetMetadata().GetId()
			if gatewayID == "slow" {
				close(slowStarted)
				<-releaseSlow
			}
			processed <- gatewayID
		})
		close(finished)
	}()

	select {
	case <-slowStarted:
	case <-time.After(time.Second):
		t.Fatal("slow gateway did not start")
	}
	select {
	case gatewayID := <-processed:
		if gatewayID != "fast" {
			t.Fatalf("first completed gateway = %q, want fast", gatewayID)
		}
	case <-time.After(time.Second):
		t.Fatal("fast gateway was blocked by slow gateway")
	}

	close(releaseSlow)
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("gateway workers did not finish")
	}

	if gatewayID := <-processed; gatewayID != "slow" {
		t.Fatalf("second completed gateway = %q, want slow", gatewayID)
	}
	select {
	case gatewayID := <-processed:
		t.Fatalf("duplicate gateway was processed: %q", gatewayID)
	default:
	}
}

// Verifies: OSG-HLTH-04.05
func TestRunGatewayWorkersBoundsConcurrency(t *testing.T) {
	gateways := make([]*pb.Gateway, gatewayHealthWorkerCount+2)
	for i := range gateways {
		gateways[i] = &pb.Gateway{Metadata: &pb.ObjectReference{Id: string(rune('a' + i))}}
	}

	started := make(chan struct{}, len(gateways))
	release := make(chan struct{})
	finished := make(chan struct{})
	var active atomic.Int32
	var maximum atomic.Int32
	go func() {
		runGatewayWorkers(context.Background(), gateways, func(*pb.Gateway) {
			current := active.Add(1)
			for {
				previous := maximum.Load()
				if current <= previous || maximum.CompareAndSwap(previous, current) {
					break
				}
			}
			started <- struct{}{}
			<-release
			active.Add(-1)
		})
		close(finished)
	}()

	for range gatewayHealthWorkerCount {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("expected worker did not start")
		}
	}
	select {
	case <-started:
		t.Fatalf("more than %d workers ran at the same time", gatewayHealthWorkerCount)
	case <-time.After(50 * time.Millisecond):
	}

	close(release)
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("gateway workers did not finish")
	}
	if got := maximum.Load(); got != gatewayHealthWorkerCount {
		t.Fatalf("maximum workers = %d, want %d", got, gatewayHealthWorkerCount)
	}
}

func TestListAllGateways_Pagination(t *testing.T) {
	// 1200 gateways distributed across 3 pages (500, 500, 200) at the shared
	// helper's gatewayListPageSize.
	total := 1200
	allGWs := make([]*pb.Gateway, total)
	for i := 0; i < total; i++ {
		allGWs[i] = &pb.Gateway{
			Metadata: &pb.ObjectReference{Id: strings.Repeat("a", 10) + string(rune(i))},
			Name:     "gw-" + strings.Repeat("x", 5),
		}
	}

	var requestedPages []int32
	client := &fakeGatewayClient{
		listFn: func(ctx context.Context, in *pb.ListGatewaysRequest, opts ...grpc.CallOption) (*pb.ListGatewaysResponse, error) {
			requestedPages = append(requestedPages, in.Page)
			pageSize := int(in.Size)
			start := (int(in.Page) - 1) * pageSize
			if start >= total {
				return &pb.ListGatewaysResponse{
					Metadata: &pb.ListMeta{Page: in.Page, Size: in.Size, Total: int32(total)},
				}, nil
			}
			end := start + pageSize
			if end > total {
				end = total
			}
			return &pb.ListGatewaysResponse{
				Items:    allGWs[start:end],
				Metadata: &pb.ListMeta{Page: in.Page, Size: in.Size, Total: int32(total)},
			}, nil
		},
	}

	got, err := listAllGateways(context.Background(), client, "mc1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(got) != total {
		t.Fatalf("got %d gateways, want %d", len(got), total)
	}
	for i, gw := range got {
		if gw.GetMetadata().GetId() != allGWs[i].GetMetadata().GetId() {
			t.Fatalf("gateway[%d] = %q, want %q",
				i, gw.GetMetadata().GetId(), allGWs[i].GetMetadata().GetId())
		}
	}

	expectedPages := []int32{1, 2, 3}
	if len(requestedPages) != len(expectedPages) {
		t.Fatalf("got requested pages %v, want %v", requestedPages, expectedPages)
	}
	for i, p := range expectedPages {
		if requestedPages[i] != p {
			t.Errorf("page[%d] = %d, want %d", i, requestedPages[i], p)
		}
	}
}

func TestListAllGateways_SinglePage(t *testing.T) {
	total := 5
	items := make([]*pb.Gateway, total)
	for i := 0; i < total; i++ {
		items[i] = &pb.Gateway{
			Metadata: &pb.ObjectReference{Id: "id"},
		}
	}

	var callCount int
	client := &fakeGatewayClient{
		listFn: func(ctx context.Context, in *pb.ListGatewaysRequest, opts ...grpc.CallOption) (*pb.ListGatewaysResponse, error) {
			callCount++
			return &pb.ListGatewaysResponse{
				Items:    items,
				Metadata: &pb.ListMeta{Page: 1, Size: in.Size, Total: int32(total)},
			}, nil
		},
	}

	got, err := listAllGateways(context.Background(), client, "mc1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != total {
		t.Fatalf("got %d gateways, want %d", len(got), total)
	}
	if callCount != 1 {
		t.Fatalf("expected 1 call, got %d", callCount)
	}
}

func TestListAllGateways_ClusterIDFilter(t *testing.T) {
	// The clusterID must be sent as the request's cluster_id so the api-server
	// scopes the listing server-side (the pull-model boundary). There is no
	// unfiltered mode: an empty clusterID is refused before any RPC.
	t.Run("scoped", func(t *testing.T) {
		var gotClusterID *string
		client := &fakeGatewayClient{
			listFn: func(ctx context.Context, in *pb.ListGatewaysRequest, opts ...grpc.CallOption) (*pb.ListGatewaysResponse, error) {
				gotClusterID = in.ClusterId
				return &pb.ListGatewaysResponse{Metadata: &pb.ListMeta{Total: 0}}, nil
			},
		}
		if _, err := listAllGateways(context.Background(), client, "2abc"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if gotClusterID == nil || *gotClusterID != "2abc" {
			t.Fatalf("cluster_id = %v, want %q", gotClusterID, "2abc")
		}
	})
	t.Run("empty is refused", func(t *testing.T) {
		called := false
		client := &fakeGatewayClient{
			listFn: func(ctx context.Context, in *pb.ListGatewaysRequest, opts ...grpc.CallOption) (*pb.ListGatewaysResponse, error) {
				called = true
				return &pb.ListGatewaysResponse{Metadata: &pb.ListMeta{Total: 0}}, nil
			},
		}
		_, err := listAllGateways(context.Background(), client, "")
		if !errors.Is(err, watcher.ErrMissingClusterID) {
			t.Fatalf("err = %v, want ErrMissingClusterID", err)
		}
		if called {
			t.Fatal("ListGateways must not be called without a cluster id")
		}
	})
}

func TestListAllGateways_Empty(t *testing.T) {
	var callCount int
	client := &fakeGatewayClient{
		listFn: func(ctx context.Context, in *pb.ListGatewaysRequest, opts ...grpc.CallOption) (*pb.ListGatewaysResponse, error) {
			callCount++
			return &pb.ListGatewaysResponse{
				Items:    nil,
				Metadata: &pb.ListMeta{Page: 1, Size: in.Size, Total: 0},
			}, nil
		},
	}

	got, err := listAllGateways(context.Background(), client, "mc1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("got %d gateways, want 0", len(got))
	}
	if callCount != 1 {
		t.Fatalf("expected 1 call, got %d", callCount)
	}
}

// A first-time provisioning whose pod is pending or still starting (Deployment
// applied and observed, updated replica created but not yet available, no roll in
// progress) must stay Provisioning within the deployment-readiness grace window
// rather than flap to Degraded before the gateway was ever Running.
// Verifies: OSG-HLTH-01.06
func TestReconcileGatewayHealth_ProvisioningPodNotYetAvailableStaysProvisioning(t *testing.T) {
	const namespace = "openshell-new"
	clientset := k8sfake.NewSimpleClientset(
		healthGatewayDeployment(namespace, 1, 1, 1, 1, 1, 0),
	)
	h := newSettledHealthRec(clientset, "gw-1")

	var updates []*pb.UpdateGatewayRequest
	client := &fakeGatewayClient{updateFn: func(_ context.Context, in *pb.UpdateGatewayRequest, _ ...grpc.CallOption) (*pb.UpdateGatewayResponse, error) {
		updates = append(updates, in)
		return &pb.UpdateGatewayResponse{}, nil
	}}

	gw := settledGateway("gw-1", namespace, "Provisioning", "")
	if _, ready := h.reconcileGatewayHealth(context.Background(), client, gw); ready {
		t.Error("ready = true, want false while the pod is not available")
	}
	for _, u := range updates {
		if u.GetPhase() == "Degraded" {
			t.Fatalf("phase updated to Degraded (status %q) within the grace window; want Provisioning", u.GetStatus())
		}
	}
}

// A Running gateway whose current revision loses availability is a steady-state
// degradation: the health loop moves it to Degraded immediately, without waiting
// for the provisioning grace window.
func TestReconcileGatewayHealth_RunningPodUnavailableBecomesDegraded(t *testing.T) {
	const namespace = "openshell-running"
	clientset := k8sfake.NewSimpleClientset(
		healthGatewayDeployment(namespace, 1, 1, 1, 1, 1, 0),
	)
	h := newSettledHealthRec(clientset, "gw-1")

	var gotPhase string
	client := &fakeGatewayClient{updateFn: func(_ context.Context, in *pb.UpdateGatewayRequest, _ ...grpc.CallOption) (*pb.UpdateGatewayResponse, error) {
		if in.Phase != nil {
			gotPhase = in.GetPhase()
		}
		return &pb.UpdateGatewayResponse{}, nil
	}}

	gw := settledGateway("gw-1", namespace, "Running", "Healthy")
	h.reconcileGatewayHealth(context.Background(), client, gw)
	if gotPhase != "Degraded" {
		t.Fatalf("got phase %q, want Degraded", gotPhase)
	}
}

func TestEvaluateDeploymentReadiness_ProvisioningWithinGraceStaysProvisioning(t *testing.T) {
	h := newHealthRec(nil, fixedClock(time.Unix(1000, 0)), 10*time.Minute)
	gotPhase, gotStatus := h.evaluateDeploymentReadiness("gw-1", "Provisioning", "0/1 updated replicas available")
	if gotPhase != "Provisioning" {
		t.Fatalf("got %q, want Provisioning", gotPhase)
	}
	if gotStatus != "0/1 updated replicas available" {
		t.Errorf("status = %q, want the observed reason", gotStatus)
	}
}

// Verifies: OSG-HLTH-01.06
func TestEvaluateDeploymentReadiness_ProvisioningBeyondGraceBecomesDegraded(t *testing.T) {
	cur := time.Unix(1000, 0)
	h := newHealthRec(nil, func() time.Time { return cur }, 10*time.Minute)

	if gotPhase, _ := h.evaluateDeploymentReadiness("gw-1", "Provisioning", "0/1 updated replicas available"); gotPhase != "Provisioning" {
		t.Fatalf("within grace: got %q, want Provisioning", gotPhase)
	}

	// Advance past the grace window; the gateway must move to Degraded.
	cur = cur.Add(11 * time.Minute)
	gotPhase, gotStatus := h.evaluateDeploymentReadiness("gw-1", "Provisioning", "0/1 updated replicas available")
	if gotPhase != "Degraded" {
		t.Fatalf("after grace: got %q, want Degraded", gotPhase)
	}
	if !strings.Contains(gotStatus, "deployment not ready after 10m0s") {
		t.Errorf("status = %q, want it to name the elapsed window", gotStatus)
	}
	if _, ok := h.deploymentNotReadySince["gw-1"]; ok {
		t.Error("timer not cleared after the gateway was moved to Degraded")
	}
}

// Verifies: OSG-HLTH-02.01
func TestEvaluateDeploymentReadiness_RunningOrDegradedIsDegradedImmediately(t *testing.T) {
	for _, phase := range []string{"Running", "Degraded"} {
		t.Run(phase, func(t *testing.T) {
			h := newHealthRec(nil, fixedClock(time.Unix(1000, 0)), 10*time.Minute)
			gotPhase, gotStatus := h.evaluateDeploymentReadiness("gw-1", phase, "0/1 updated replicas available")
			if gotPhase != "Degraded" {
				t.Fatalf("got %q, want Degraded", gotPhase)
			}
			if gotStatus != "0/1 updated replicas available" {
				t.Errorf("status = %q, want the observed reason", gotStatus)
			}
			if _, ok := h.deploymentNotReadySince["gw-1"]; ok {
				t.Error("timer recorded for a gateway that is not provisioning")
			}
		})
	}
}

func TestDeploymentReadyTimeout_Env(t *testing.T) {
	t.Setenv("GATEWAY_DEPLOYMENT_READY_TIMEOUT", "3m")
	if got := deploymentReadyTimeout(); got != 3*time.Minute {
		t.Errorf("got %s, want 3m", got)
	}
	t.Setenv("GATEWAY_DEPLOYMENT_READY_TIMEOUT", "bogus")
	if got := deploymentReadyTimeout(); got != defaultDeploymentReadyTimeout {
		t.Errorf("invalid value: got %s, want default %s", got, defaultDeploymentReadyTimeout)
	}
}

// TestReconcileGatewayHealth_VaultUnreachable covers CRED-REACH runtime behavior: a
// vault-backed gateway whose workload is fully ready but whose provider Vault is
// unreachable is moved to Degraded (recoverable), not Running.
func TestReconcileGatewayHealth_VaultUnreachable(t *testing.T) {
	const namespace = "openshell-vault-down"
	clientset := k8sfake.NewSimpleClientset(
		healthGatewayDeployment(namespace, 1, 2, 2, 1, 1, 1),
	)
	h := newSettledHealthRec(clientset, "gw-1")
	h.vaultReachable = func(context.Context, kubernetes.Interface) error {
		return errors.New("vault unreachable")
	}

	var update *pb.UpdateGatewayRequest
	client := &fakeGatewayClient{updateFn: func(_ context.Context, in *pb.UpdateGatewayRequest, _ ...grpc.CallOption) (*pb.UpdateGatewayResponse, error) {
		update = in
		return &pb.UpdateGatewayResponse{}, nil
	}}

	// Default credential_driver => vault-backed; workload is ready so it would be Running.
	gw := settledGateway("gw-1", namespace, "Running", "Healthy")
	h.reconcileGatewayHealth(context.Background(), client, gw)

	if update == nil {
		t.Fatal("expected a phase update, got none")
	}
	if update.GetPhase() != "Degraded" {
		t.Fatalf("phase = %q, want Degraded", update.GetPhase())
	}
	if !strings.Contains(update.GetStatus(), "Vault") {
		t.Errorf("status = %q, want it to name Vault", update.GetStatus())
	}
}

// TestReconcileGatewayHealth_VaultReachableStaysRunning is the companion: when the
// Vault is reachable, a ready vault-backed gateway stays Running.
func TestReconcileGatewayHealth_VaultReachableStaysRunning(t *testing.T) {
	const namespace = "openshell-vault-ok"
	clientset := k8sfake.NewSimpleClientset(
		healthGatewayDeployment(namespace, 1, 2, 2, 1, 1, 1),
	)
	h := newSettledHealthRec(clientset, "gw-1") // vaultReachable stub returns nil

	var update *pb.UpdateGatewayRequest
	client := &fakeGatewayClient{updateFn: func(_ context.Context, in *pb.UpdateGatewayRequest, _ ...grpc.CallOption) (*pb.UpdateGatewayResponse, error) {
		if in.Phase != nil || in.Status != nil {
			update = in
		}
		return &pb.UpdateGatewayResponse{}, nil
	}}

	gw := settledGateway("gw-1", namespace, "Running", "Healthy")
	if _, ready := h.reconcileGatewayHealth(context.Background(), client, gw); !ready {
		t.Fatal("ready = false, want true when Vault is reachable")
	}
	if update != nil && update.GetPhase() == "Degraded" {
		t.Fatalf("gateway degraded unexpectedly: %v", update)
	}
}

// Verifies: PLAT-DATA-33.03
func TestShouldCompleteConditions_SkipsPendingGeneration(t *testing.T) {
	pending := []*pb.ProvisioningCondition{{
		Type:            "GatewayDeployed",
		ConditionStatus: pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_PENDING,
	}}
	obs := func(v int64) *int64 { return &v }
	cases := []struct {
		name string
		gw   *pb.Gateway
		want bool
	}{
		{"applied generation is completed", &pb.Gateway{Generation: 3, ObservedGeneration: obs(3), ProvisioningConditions: pending}, true},
		{"pending generation keeps its step", &pb.Gateway{Generation: 3, ObservedGeneration: obs(2), ProvisioningConditions: pending}, false},
		{"no conditions", &pb.Gateway{Generation: 3, ObservedGeneration: obs(3)}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldCompleteConditions(tc.gw); got != tc.want {
				t.Errorf("shouldCompleteConditions = %v, want %v", got, tc.want)
			}
		})
	}
}
