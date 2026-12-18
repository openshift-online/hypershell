package apps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"

	cpotel "github.com/openshift-online/hypershell/components/control-plane/internal/otel"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/util/retry"
)

// Per-service reasons a service is withheld while its gateway is served
// (OSG-SVCX-23 to OSG-SVCX-25).
const (
	ReasonAuthorizationPending = "authorization_pending"
	ReasonNetworkPolicyFailed  = "network_policy_unconfirmed"
	ReasonTrustMaterialMissing = "backend_trust_material_missing"
	ReasonBackendTLSRejected   = "backend_tls_not_accepted"
	ReasonUpstreamTLSMissing   = "upstream_tls_enforcement_unconfirmed"
	ReasonRouteNotAccepted     = "application_route_not_accepted"
	ReasonBackendApplyFailed   = "application_backend_unavailable"
	ReasonListenerCertificate  = "supervisor_listener_certificate_unverified"
)

// EnvoyState is what the generated Envoy configuration of the application
// Gateway is confirmed to contain.
type EnvoyState struct {
	// retained marks a transport outage. Only an unchanged, previously served route can rely on this result.
	retained bool
	// Client is true when the port 443 filter chain for *.<Domain> enforces
	// TLS 1.3 with X25519MLKEM768 and carries the fail-closed authorization
	// filter.
	Client bool
	// Upstreams lists the upstream clusters that enforce TLS 1.3 with
	// X25519MLKEM768.
	Upstreams map[string]bool
	// Routes is the union of application hosts still attached on any replica.
	Routes map[string]bool
}

// EnvoyConfirmer reads the Envoy configuration generated for the application
// Gateway (OSG-SVCX-22, OSG-SVCX-24).
type EnvoyConfirmer interface {
	Confirm(ctx context.Context, cfg Config) (EnvoyState, error)
}

// ingress reconciles the application Gateway objects. It serves a route only
// after every control for it is applied and confirmed, and detaches a route
// before it removes any control (OSG-SVCX-25).
type ingress struct {
	writes          writeMemo
	observedOwner   func(string)
	proofs          sync.Map // host to routeProof
	clusterControls string   // owned by clusterLoop
	retained        bool     // owned by clusterLoop
	cfg             Config
	d               dynamic.Interface
	confirm         EnvoyConfirmer
	// authz returns the authorization material published to the
	// application Gateway: the trust root of the controller's authorization
	// listener and Envoy's client certificate for it. nil, or an error,
	// means the authorization control cannot be provided.
	authz func() (authzPublication, error)
	// readiness publishes each cluster evaluation to the gateway reconciler
	// (OSG-SVXT-02 precondition 3); nil publishes nothing.
	readiness *Readiness
	// grants caches the last known state of the namespace-scoped grants,
	// so consecutive route events do not rewrite RoleBindings
	// (OSG-SVCX-27).
	grantMu sync.Mutex
	grants  map[string]grantState
}

// gatewayResult is the outcome of one gateway reconcile.
type gatewayResult struct {
	Served   map[string]bool
	Withheld map[string]string
}

func (r gatewayResult) reason() string {
	hosts := make([]string, 0, len(r.Withheld))
	for h := range r.Withheld {
		hosts = append(hosts, h)
	}
	sort.Strings(hosts)
	if len(hosts) == 0 {
		return ""
	}
	return r.Withheld[hosts[0]]
}

const filterFinalizer = "hypershell.io/routes-detached"

func (in *ingress) apply(ctx context.Context, gvr schema.GroupVersionResource, o *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	// Gateway status updates can race the first apply. Re-read ownership,
	// deletion and resourceVersion on every attempt before forcing fields.
	var result *unstructured.Unstructured
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		var err error
		result, err = in.applyOnce(ctx, gvr, o.DeepCopy())
		return err
	})
	return result, err
}

func (in *ingress) applyOnce(ctx context.Context, gvr schema.GroupVersionResource, o *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	if in.cfg.SystemNamespace == "" {
		return nil, errors.New("missing application controller namespace")
	}
	labels := o.GetLabels()
	labels[labelController] = in.cfg.SystemNamespace
	o.SetLabels(labels)
	if detachGuarded(gvr) {
		o.SetFinalizers([]string{filterFinalizer})
	}
	key := gvr.String() + "/" + o.GetNamespace() + "/" + o.GetName()
	desired, err := json.Marshal(o.Object)
	if err != nil {
		return nil, err
	}
	current, err := in.d.Resource(gvr).Namespace(o.GetNamespace()).Get(ctx, o.GetName(), meta.GetOptions{})
	if err == nil {
		if !in.owns(current) {
			return nil, fmt.Errorf("refusing to adopt %s %s/%s", gvr.Resource, o.GetNamespace(), o.GetName())
		}
		if current.GetDeletionTimestamp() != nil {
			// A deleted filter or backend policy first detaches every
			// route that depends on it; the finalizer is released only
			// after Envoy confirms the routes are gone.
			if detachGuarded(gvr) {
				if _, err := in.detachRoutes(ctx, dependentRoutes(current), nil); err != nil {
					return nil, err
				}
				if err := in.remove(ctx, gvr, o.GetNamespace(), o.GetName()); err != nil {
					return nil, err
				}
			}
			return nil, fmt.Errorf("waiting for deletion of %s %s", gvr.Resource, o.GetName())
		}
		if in.writes.unchanged(key, desired, current.GetResourceVersion()) {
			return current, nil
		}
		o.SetResourceVersion(current.GetResourceVersion())
	} else if apierrors.IsNotFound(err) {
		// Create, never a forced apply, an object that is absent: if another
		// writer created it since the read, the create fails and the next
		// pass refuses to adopt it. The forced apply below then moves the
		// ownership of every field to the apply manager, with the created
		// resourceVersion as precondition, so later applies can remove fields.
		created, err := in.d.Resource(gvr).Namespace(o.GetNamespace()).Create(ctx, o, meta.CreateOptions{FieldManager: appManagedBy})
		if err != nil {
			return nil, fmt.Errorf("create %s %s/%s: %w", gvr.Resource, o.GetNamespace(), o.GetName(), err)
		}
		o.SetResourceVersion(created.GetResourceVersion())
	} else {
		return nil, fmt.Errorf("read %s %s/%s: %w", gvr.Resource, o.GetNamespace(), o.GetName(), err)
	}
	body, err := json.Marshal(o.Object)
	if err != nil {
		return nil, err
	}
	force := true
	applied, err := in.d.Resource(gvr).Namespace(o.GetNamespace()).Patch(ctx, o.GetName(), types.ApplyPatchType, body, meta.PatchOptions{FieldManager: appManagedBy, Force: &force})
	if err == nil {
		in.writes.remember(key, desired, applied.GetResourceVersion())
	}
	return applied, err
}

func (in *ingress) owns(o *unstructured.Unstructured) bool {
	l := o.GetLabels()
	return in.cfg.SystemNamespace != "" && l[labelManagedBy] == appManagedBy && l[labelAppIngress] == "true" && l[labelController] == in.cfg.SystemNamespace
}

// remove deletes one owned object and confirms it is gone. An object that
// this controller does not own is never deleted (OSG-SVCX-18).
func (in *ingress) remove(ctx context.Context, gvr schema.GroupVersionResource, ns, name string) error {
	if gvr == gvrHTTPRoute {
		in.proofs.Delete(strings.TrimPrefix(name, "hsapp-") + "." + in.cfg.Domain)
	}
	r := in.d.Resource(gvr).Namespace(ns)
	o, err := r.Get(ctx, name, meta.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s %s/%s: %w", gvr.Resource, ns, name, err)
	}
	if !in.owns(o) {
		return fmt.Errorf("refusing to delete %s %s/%s: not owned by %s", gvr.Resource, ns, name, appManagedBy)
	}
	if detachGuarded(gvr) && slices.Contains(o.GetFinalizers(), filterFinalizer) {
		if err := in.routesDetached(ctx, gvr, o); err != nil {
			return err
		}
		o.SetFinalizers(slices.DeleteFunc(o.GetFinalizers(), func(s string) bool { return s == filterFinalizer }))
		if _, err := r.Update(ctx, o, meta.UpdateOptions{}); err != nil && !apierrors.IsNotFound(err) {
			return fmt.Errorf("release filter: %w", err)
		}
	}
	uid := o.GetUID()
	opts := meta.DeleteOptions{}
	if uid != "" {
		opts.Preconditions = &meta.Preconditions{UID: &uid}
	}
	if err := r.Delete(ctx, name, opts); err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("delete %s %s/%s: %w", gvr.Resource, ns, name, err)
	}
	if _, err := r.Get(ctx, name, meta.GetOptions{}); !apierrors.IsNotFound(err) {
		if err == nil {
			return fmt.Errorf("%s %s/%s still present after delete", gvr.Resource, ns, name)
		}
		return fmt.Errorf("confirm delete of %s %s/%s: %w", gvr.Resource, ns, name, err)
	}
	return nil
}

// detachGuarded reports whether objects of gvr carry the routes-detached
// finalizer: the EnvoyFilters that enforce upstream and client TLS, and the
// BackendTLSPolicies that verify each backend.
func detachGuarded(gvr schema.GroupVersionResource) bool {
	return gvr == gvrEnvoyFilter || gvr == gvrBackendTLS
}

// dependentRoutes selects the owned routes that depend on o: every route for
// a cluster-level filter, the gateway's routes for a gateway-level object and
// the one service's route for a per-service policy.
func dependentRoutes(o *unstructured.Unstructured) string {
	selector := labelAppIngress + "=true"
	if gw := o.GetLabels()[labelAppGateway]; gw != "" {
		selector += "," + labelAppGateway + "=" + gw
	}
	if host := o.GetLabels()[labelAppHost]; host != "" {
		selector += "," + labelAppHost + "=" + host
	}
	return selector
}

// A route deletion in the Kubernetes API can precede removal from Envoy.
// Retain the filter or backend policy through that interval, including after
// a controller restart. Without a confirmation it fails closed.
func (in *ingress) routesDetached(ctx context.Context, gvr schema.GroupVersionResource, o *unstructured.Unstructured) error {
	routes, err := in.listOwned(ctx, gvrHTTPRoute, "", dependentRoutes(o))
	if err != nil {
		return err
	}
	if len(routes) > 0 || in.confirm == nil || in.cfg.Domain == "" || in.cfg.GatewayName == "" {
		return errors.New("cannot confirm route withdrawal")
	}
	state, err := in.confirm.Confirm(ctx, in.cfg)
	if err != nil {
		return err
	}
	if state.retained {
		return errors.New("fresh inspection required for withdrawal")
	}
	if len(state.Routes) == 0 {
		return nil
	}
	depends, err := in.dependentHosts(ctx, gvr, o)
	if err != nil {
		return err
	}
	for host := range state.Routes {
		if depends(host) {
			return errors.New("application route still active on Envoy")
		}
	}
	return nil
}

// dependentHosts returns the test for an application host whose Envoy route
// depends on o. A gateway's proxy policy serves the sign-in paths of every
// host of the gateway: the hosts that still have backend objects or that its
// upstream filter covers.
func (in *ingress) dependentHosts(ctx context.Context, gvr schema.GroupVersionResource, o *unstructured.Unstructured) (func(string) bool, error) {
	gw := o.GetLabels()[labelAppGateway]
	if gw == "" {
		return func(string) bool { return true }, nil
	}
	if gvr == gvrEnvoyFilter {
		return func(host string) bool {
			return filterCovers(o, upstreamCluster(serviceObjectName(host), gw, supervisorPort))
		}, nil
	}
	if label := o.GetLabels()[labelAppHost]; label != "" {
		return func(host string) bool { return hostLabel(host) == label }, nil
	}
	labels := map[string]bool{}
	for _, kind := range []schema.GroupVersionResource{gvrService, gvrEndpointSlice, gvrBackendTLS} {
		items, err := in.listOwned(ctx, kind, gw, labelAppIngress+"=true,"+labelAppGateway+"="+gw)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			if label := item.GetLabels()[labelAppHost]; label != "" {
				labels[label] = true
			}
		}
	}
	filter, err := in.d.Resource(gvrEnvoyFilter).Namespace(in.cfg.GatewayNamespace).Get(ctx, gatewayFilterName(gw), meta.GetOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return nil, fmt.Errorf("read upstream filter of %s: %w", gw, err)
	}
	if err != nil {
		filter = nil
	}
	return func(host string) bool {
		return labels[hostLabel(host)] || (filter != nil && filterCovers(filter, upstreamCluster(serviceObjectName(host), gw, supervisorPort)))
	}, nil
}

func filterCovers(o *unstructured.Unstructured, cluster string) bool {
	for _, p := range entries(o.Object, "spec", "configPatches") {
		service, _ := nested(p, "match", "cluster", "service").(string)
		if cluster == fmt.Sprintf("outbound|%d||%s", supervisorPort, service) {
			return true
		}
	}
	return false
}

// ensureCluster applies and confirms the cluster-level controls: the trust
// root of the authorization listener, the client TLS enforcement and the
// authorization filter. It returns the reason code of a missing control.
func (in *ingress) ensureCluster(ctx context.Context) (string, error) {
	if in.authz == nil || in.cfg.SystemNamespace == "" {
		return ReasonAuthorizationUnavailable, nil
	}
	pub, err := in.authz()
	if err != nil {
		return ReasonAuthorizationUnavailable, fmt.Errorf("authorization material: %w", err)
	}
	if pub.CA == "" || len(pub.ClientCert) == 0 || len(pub.ClientKey) == 0 {
		return ReasonAuthorizationUnavailable, nil
	}
	var controls controlVersions
	if _, err := controls.apply(ctx, in, gvrSecret, buildAuthzCASecret(in.cfg, pub.CA)); err != nil {
		return ReasonControlsFailed, err
	}
	// The listener requires a client certificate; Envoy presents this one
	// through SDS (OSG-SVCX-24).
	client, err := buildAuthzClientSecret(in.cfg, pub.ClientCert, pub.ClientKey)
	if err != nil {
		return ReasonControlsFailed, err
	}
	if _, err := controls.apply(ctx, in, gvrSecret, client); err != nil {
		return ReasonControlsFailed, err
	}
	if _, err := controls.apply(ctx, in, gvrEnvoyFilter, buildClusterEnvoyFilter(in.cfg)); err != nil {
		return ReasonControlsFailed, err
	}
	if in.confirm == nil {
		return ReasonClientTLSUnconfirmed, nil
	}
	state, err := in.confirm.Confirm(ctx, in.cfg)
	if err != nil || !state.Client || (state.retained && in.clusterControls != string(controls)) {
		return ReasonClientTLSUnconfirmed, err
	}
	in.retained = state.retained
	in.clusterControls = string(controls)
	return "", nil
}

func (in *ingress) listOwned(ctx context.Context, gvr schema.GroupVersionResource, ns, selector string) ([]unstructured.Unstructured, error) {
	if in.cfg.SystemNamespace == "" {
		return nil, errors.New("missing application controller namespace")
	}
	if gvr == gvrEnvoyFilter {
		ns = in.cfg.GatewayNamespace
	}
	selector += "," + labelManagedBy + "=" + appManagedBy + "," + labelController + "=" + in.cfg.SystemNamespace
	list, err := in.d.Resource(gvr).Namespace(ns).List(ctx, meta.ListOptions{LabelSelector: selector})
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", gvr.Resource, err)
	}
	return list.Items, nil
}

// detachRoutes deletes every owned HTTPRoute that matches selector, except
// those for the hosts in keep, and confirms each is gone. It returns the
// hosts whose routes are confirmed detached.
func (in *ingress) detachRoutes(ctx context.Context, selector string, keep map[string]bool) ([]unstructured.Unstructured, error) {
	routes, err := in.listOwned(ctx, gvrHTTPRoute, "", selector)
	if err != nil {
		return nil, err
	}
	var detached []unstructured.Unstructured
	var errs []error
	for _, r := range routes {
		if keep[r.GetLabels()[labelAppHost]] {
			continue
		}
		if err := in.remove(ctx, gvrHTTPRoute, r.GetNamespace(), r.GetName()); err != nil {
			errs = append(errs, err)
			continue
		}
		detached = append(detached, r)
	}
	cpotel.ServiceEvent(ctx, "withdrawal", int64(len(detached)))
	return detached, errors.Join(errs...)
}

func (in *ingress) removeServiceControls(ctx context.Context, ns, name string) error {
	var errs []error
	for _, gvr := range []schema.GroupVersionResource{gvrBackendTLS, gvrEndpointSlice, gvrService} {
		if err := in.remove(ctx, gvr, ns, name); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// reconcileGateway serves the given verified services of one gateway. A
// service is attached only after the NetworkPolicy, trust material,
// BackendTLSPolicy, TLS enforcement and authorization are confirmed, and it
// is reported served only after the route is accepted. Failures are
// collected per service; one failing service never withholds another.
func (in *ingress) reconcileGateway(ctx context.Context, g Gateway, services []appService, authReady bool) (gatewayResult, error) {
	return in.reconcileGatewayGrant(ctx, g, services, authReady, false, nil, nil)
}

// reconcileGatewayGrant is reconcileGateway. holdEndpointGrant keeps the
// EndpointSlice grant when no service is served, because a listener check
// for a pending candidate still needs it: admission checks that parent
// permission when it binds the probe grant. Releasing it on each pass would
// delete and recreate the RoleBinding every few seconds while a candidate
// fails its check (OSG-SVCX-27.07).
func (in *ingress) reconcileGatewayGrant(ctx context.Context, g Gateway, services []appService, authReady, holdEndpointGrant bool, suspended []route, currentGate func() bool, probing ...route) (gatewayResult, error) {
	res := gatewayResult{Served: map[string]bool{}, Withheld: map[string]string{}}
	var errs []error
	want := map[string]bool{}
	for _, s := range services {
		want[hostLabel(s.Host)] = true
	}
	// Withdraw services that are gone: route first, then controls.
	selector := labelAppIngress + "=true," + labelAppGateway + "=" + g.GatewayNamespace
	if _, err := in.detachRoutes(ctx, selector, want); err != nil {
		return res, err
	}
	// Suspension never keeps an HTTPRoute. A brief loss of cluster proof or
	// a pending listener check does not retire a live candidate. Avoid one
	// full fleet inspection per finalizer and rebuilding identical controls.
	wantedWorkspaces := map[string]bool{}
	if a, ok := in.confirm.(*activeConfirmer); ok && a.mode != "" {
		for _, r := range probing {
			if r.Gateway.GatewayNamespace == g.GatewayNamespace {
				wantedWorkspaces[r.Gateway.Namespace] = true
			}
		}
	}
	for _, r := range suspended {
		want[hostLabel(r.Host)] = true
		wantedWorkspaces[r.Gateway.Namespace] = true
	}
	hasSuspendedSlice := false
	// Check both new withdrawals and ones interrupted after API deletion.
	// Keep the old backend policies and TLS patches until every replica drains.
	stale := map[string]bool{}
	for _, gvr := range []schema.GroupVersionResource{gvrService, gvrBackendTLS, gvrEndpointSlice} {
		items, err := in.listOwned(ctx, gvr, g.GatewayNamespace, selector)
		if err != nil {
			return res, err
		}
		for _, o := range items {
			host := o.GetLabels()[labelAppHost]
			if host != "" && !want[host] {
				stale[host] = true
			} else if gvr == gvrEndpointSlice && want[host] {
				hasSuspendedSlice = true
			}
		}
	}
	if len(stale) > 0 {
		if in.confirm == nil {
			return res, errors.New("route withdrawal not confirmed")
		}
		state, err := in.confirm.Confirm(ctx, in.cfg)
		if err != nil {
			return res, err
		}
		if state.retained {
			return res, errors.New("fresh inspection required for withdrawal")
		}
		for label := range stale {
			if state.Routes[label+"."+in.cfg.Domain] {
				return res, errors.New("withdrawn service still active on Envoy")
			}
		}
		// EndpointSlice deletes need the namespace-scoped grant
		// (OSG-SVCX-27).
		if err := in.ensureGrant(ctx, g, EndpointGrantRole); err != nil {
			return res, err
		}
		for label := range stale {
			host := label + "." + in.cfg.Domain
			if err := in.removeServiceControls(ctx, g.GatewayNamespace, serviceObjectName(host)); err != nil {
				return res, err
			}
		}
	}
	for _, s := range services {
		if scoped, ok := serviceWorkspace(g, s); ok {
			wantedWorkspaces[scoped.Namespace] = true
		}
	}
	if err := in.pruneWorkspaceObjects(ctx, g, gvrNetworkPolicy, appNetworkPolicy, wantedWorkspaces); err != nil {
		return res, err
	}
	if len(services) == 0 {
		if len(suspended) == 0 {
			if err := in.removeGatewayControls(ctx, g, len(probing) > 0); err != nil {
				return res, err
			}
		} else if hasSuspendedSlice {
			return res, nil
		}
		if holdEndpointGrant {
			return res, nil
		}
		return res, in.releaseEndpointGrant(ctx, g)
	}
	withholdAll := func(reason string) {
		for _, s := range services {
			res.Withheld[s.Host] = reason
			if werr := in.remove(ctx, gvrHTTPRoute, g.GatewayNamespace, serviceObjectName(s.Host)); werr != nil {
				errs = append(errs, werr)
			}
		}
	}
	if !authReady {
		withholdAll(ReasonAuthorizationPending)
		return res, errors.Join(errs...)
	}
	// Gateway-level controls.
	var controls controlVersions
	// Track policy proofs by workspace, so changing one workspace does
	// not invalidate the proof for an unrelated service.
	network := map[string]controlVersions{}
	for _, s := range services {
		scoped, ok := serviceWorkspace(g, s)
		if ok {
			if _, exists := network[scoped.Namespace]; exists {
				continue
			}
			var v controlVersions
			if _, err := v.apply(ctx, in, gvrNetworkPolicy, buildNetworkPolicy(in.cfg, scoped)); err == nil {
				network[scoped.Namespace] = v
				continue
			} else {
				errs = append(errs, err)
			}
		}
		res.Withheld[s.Host] = ReasonNetworkPolicyFailed
		if err := in.remove(ctx, gvrHTTPRoute, g.GatewayNamespace, serviceObjectName(s.Host)); err != nil {
			errs = append(errs, err)
		}
	}
	trust, err := in.d.Resource(gvrSecret).Namespace(g.GatewayNamespace).Get(ctx, listener, meta.GetOptions{})
	var ca []byte
	if err == nil {
		controls.record(trust)
		ca = secretBytes(trust, "ca.crt")
	}
	if len(ca) == 0 {
		withholdAll(ReasonTrustMaterialMissing)
		if err == nil {
			err = errors.New("application trust root has no ca.crt")
		}
		return res, errors.Join(append(errs, fmt.Errorf("read application trust root: %w", err))...)
	}
	// The CA is written before any policy and no policy is written after a
	// failed CA write (OSG-SVCX-23).
	if _, err := controls.apply(ctx, in, gvrConfigMap, buildCAConfigMap(g, string(ca))); err != nil {
		withholdAll(ReasonTrustMaterialMissing)
		return res, errors.Join(append(errs, err)...)
	}
	proxyPolicy, err := controls.apply(ctx, in, gvrBackendTLS, buildProxyBackendTLSPolicy(g))
	if err != nil {
		withholdAll(ReasonBackendTLSRejected)
		return res, errors.Join(append(errs, err)...)
	}
	// EndpointSlice writes need the namespace-scoped grant (OSG-SVCX-27).
	if err := in.ensureGrant(ctx, g, EndpointGrantRole); err != nil {
		withholdAll(ReasonBackendApplyFailed)
		return res, errors.Join(append(errs, err)...)
	}
	// Per-service backends and policies.
	backends := map[string]controlVersions{}
	policies := map[string]*unstructured.Unstructured{}
	for _, s := range services {
		if res.Withheld[s.Host] != "" {
			continue
		}
		scoped, _ := serviceWorkspace(g, s)
		backend := network[scoped.Namespace]
		var serr error
		for _, step := range []struct {
			gvr schema.GroupVersionResource
			obj *unstructured.Unstructured
		}{{gvrService, buildService(g, s)}, {gvrEndpointSlice, buildEndpointSlice(g, s)}, {gvrBackendTLS, buildBackendTLSPolicy(g, s)}} {
			applied, err := backend.apply(ctx, in, step.gvr, step.obj)
			if err != nil {
				serr = err
				break
			}
			if step.gvr == gvrBackendTLS {
				policies[s.Host] = applied
				backends[s.Host] = backend
			}
		}
		if serr != nil {
			if werr := in.remove(ctx, gvrHTTPRoute, g.GatewayNamespace, serviceObjectName(s.Host)); werr != nil {
				errs = append(errs, werr)
			}
			res.Withheld[s.Host] = ReasonBackendApplyFailed
			errs = append(errs, fmt.Errorf("service %s: %w", hostLabel(s.Host), serr))
		}
	}
	// Keep TLS enforcement for detached backends while verified siblings
	// resume. A suspended host never appears in the attachment loop below.
	protected := services
	for _, r := range suspended {
		protected = append(protected, appService{Host: r.Host})
	}
	if _, err := controls.apply(ctx, in, gvrEnvoyFilter, buildGatewayEnvoyFilter(in.cfg, g, protected)); err != nil {
		withholdAll(ReasonUpstreamTLSMissing)
		return res, errors.Join(append(errs, err)...)
	}
	var state EnvoyState
	if in.confirm != nil {
		state, err = in.confirm.Confirm(ctx, in.cfg)
		if err != nil {
			errs = append(errs, fmt.Errorf("confirm Envoy configuration: %w", err))
		}
	}
	proxyAccepted := in.policyAccepted(ctx, proxyPolicy, false)
	proxyUpstream := state.Upstreams[upstreamCluster(proxy, g.GatewayNamespace, 4443)]
	for _, s := range services {
		if res.Withheld[s.Host] != "" {
			continue
		}
		name := serviceObjectName(s.Host)
		reason := ""
		switch {
		case !proxyAccepted || !in.policyAccepted(ctx, policies[s.Host], false):
			reason = ReasonBackendTLSRejected
		case !state.Client || (currentGate != nil && !currentGate()):
			reason = ReasonClientTLSUnconfirmed
		case !proxyUpstream || !state.Upstreams[upstreamCluster(name, g.GatewayNamespace, supervisorPort)]:
			reason = ReasonUpstreamTLSMissing
		}
		if reason != "" {
			// A missing control withholds this service only, and its route
			// is detached until the control is confirmed again.
			res.Withheld[s.Host] = reason
			if err := in.remove(ctx, gvrHTTPRoute, g.GatewayNamespace, name); err != nil {
				errs = append(errs, err)
			}
			continue
		}
		proof := routeProof{controls: controls, backend: backends[s.Host], generation: s.Generation, ip: s.IP}
		var route *unstructured.Unstructured
		if state.retained {
			// A GET cannot recreate a withdrawn route or attach a new backend.
			route, err = in.d.Resource(gvrHTTPRoute).Namespace(g.GatewayNamespace).Get(ctx, name, meta.GetOptions{})
			old, known := in.proofs.Load(s.Host)
			if err != nil || !known || !proof.matches(old.(routeProof), route) || !state.Routes[s.Host] {
				res.Withheld[s.Host] = ReasonClientTLSUnconfirmed
				if e := in.remove(ctx, gvrHTTPRoute, g.GatewayNamespace, name); e != nil {
					errs = append(errs, e)
				}
				continue
			}
		} else {
			route, err = in.apply(ctx, gvrHTTPRoute, buildHTTPRoute(in.cfg, g, s))
		}
		if err != nil {
			res.Withheld[s.Host] = ReasonRouteNotAccepted
			errs = append(errs, fmt.Errorf("attach route %s: %w", hostLabel(s.Host), err))
			continue
		}
		// The application Gateway reports its decisions only after the
		// route is attached, so a route without a decision yet stays
		// attached and is reported withheld until the next pass. A route
		// that the Gateway rejects, or whose backend policy it rejects, is
		// detached: it must not stay attached without its controls.
		if !in.routeAccepted(ctx, route) {
			res.Withheld[s.Host] = ReasonRouteNotAccepted
			if in.routeRejected(ctx, route) {
				if err := in.remove(ctx, gvrHTTPRoute, g.GatewayNamespace, name); err != nil {
					errs = append(errs, fmt.Errorf("detach rejected route %s: %w", hostLabel(s.Host), err))
				}
			}
			continue
		}
		if !in.policyAccepted(ctx, proxyPolicy, true) || !in.policyAccepted(ctx, policies[s.Host], true) {
			res.Withheld[s.Host] = ReasonBackendTLSRejected
			if in.policyRejected(ctx, proxyPolicy) || in.policyRejected(ctx, policies[s.Host]) {
				if err := in.remove(ctx, gvrHTTPRoute, g.GatewayNamespace, name); err != nil {
					errs = append(errs, fmt.Errorf("detach route %s with a rejected backend policy: %w", hostLabel(s.Host), err))
				}
			}
			continue
		}
		if !state.retained {
			proof.route.record(route)
			in.proofs.Store(s.Host, proof)
		}
		res.Served[s.Host] = true
	}
	return res, errors.Join(errs...)
}

// removeGatewayControls removes the per-gateway controls once the gateway
// has no attached route. The order matters: the upstream filter and the
// backend policy go before the trust root they use, so the first failure
// stops the removal and the next pass retries it.
func (in *ingress) removeGatewayControls(ctx context.Context, g Gateway, probing bool) error {
	for _, item := range []struct {
		gvr      schema.GroupVersionResource
		ns, name string
	}{
		{gvrEnvoyFilter, in.cfg.GatewayNamespace, gatewayFilterName(g.GatewayNamespace)},
		{gvrBackendTLS, g.GatewayNamespace, proxyPolicyName},
		{gvrConfigMap, g.GatewayNamespace, appCAConfigMap},
	} {
		if a, ok := in.confirm.(*activeConfirmer); ok && a.mode != "" && probing && item.name == appCAConfigMap {
			continue
		}
		if err := in.remove(ctx, item.gvr, item.ns, item.name); err != nil {
			return err
		}
	}
	return nil
}

// cleanup withdraws every owned object of a gateway that is not in live,
// for example after a gateway was deleted while the controller was stopped.
// Routes are detached and confirmed before any control is removed, and no
// object is deleted on the basis of a failed list (OSG-SVCX-18).
func (in *ingress) cleanup(ctx context.Context, live map[string]bool) error {
	routes, err := in.listOwned(ctx, gvrHTTPRoute, "", labelAppIngress+"=true")
	if err != nil {
		return err
	}
	var errs []error
	blocked := map[string]bool{}
	blockAll := false
	for _, r := range routes {
		gw := r.GetLabels()[labelAppGateway]
		if live[gw] {
			if in.observedOwner != nil {
				in.observedOwner(gw)
			}
			continue
		}
		if err := in.remove(ctx, gvrHTTPRoute, r.GetNamespace(), r.GetName()); err != nil {
			blocked[gw] = true
			errs = append(errs, err)
		}
	}
	granted := map[string]bool{}
	// Grants go last: the EndpointSlice grant outlives the EndpointSlices
	// it lets the controller delete (OSG-SVCX-27).
	for _, gvr := range []schema.GroupVersionResource{gvrEnvoyFilter, gvrBackendTLS, gvrEndpointSlice, gvrService, gvrConfigMap, gvrNetworkPolicy, gvrRoleBinding} {
		items, err := in.listOwned(ctx, gvr, "", labelAppIngress+"=true")
		if err != nil {
			errs = append(errs, err)
			if gvr == gvrEndpointSlice {
				// Unknown EndpointSlices may still need the grant.
				blockAll = true
			}
			continue
		}
		for _, o := range items {
			gw, ok := o.GetLabels()[labelAppGateway]
			if live[gw] && in.observedOwner != nil {
				in.observedOwner(gw)
			}
			if !ok || live[gw] || blocked[gw] || (blockAll && gvr == gvrRoleBinding) {
				continue
			}
			if gvr == gvrEndpointSlice && !granted[gw] {
				g, ok := discoveryGateway(gw, "managed")
				if !ok {
					blocked[gw] = true
					errs = append(errs, fmt.Errorf("EndpointSlice %s/%s names no managed gateway", o.GetNamespace(), o.GetName()))
					continue
				}
				if err := in.ensureGrant(ctx, g, EndpointGrantRole); err != nil {
					blocked[gw] = true
					errs = append(errs, err)
					continue
				}
				granted[gw] = true
			}
			if err := in.remove(ctx, gvr, o.GetNamespace(), o.GetName()); err != nil {
				blocked[gw] = true
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// withdrawAll detaches every application route on the cluster and then
// removes every control, including the cluster-level ones. It runs while
// application ingress is not configured or a gate is unmet (OSG-SVCX-21).
func (in *ingress) withdrawAll(ctx context.Context) error {
	if in.d == nil || in.cfg.SystemNamespace == "" {
		return nil
	}
	if err := in.cleanup(ctx, map[string]bool{}); err != nil {
		return err
	}
	ns := in.cfg.GatewayNamespace
	if ns == "" {
		ns = defaultApplicationNamespace
	}
	var errs []error
	for _, item := range []struct {
		gvr  schema.GroupVersionResource
		name string
	}{{gvrEnvoyFilter, clusterFilterName(in.cfg)}, {gvrSecret, authzCASecret(in.cfg)}, {gvrSecret, authzClientSecret(in.cfg)}} {
		if err := in.remove(ctx, item.gvr, ns, item.name); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Before attachment Istio reports acceptance on the Service only. The
// active upstream must also be verified before attachment. Once the route
// is attached, require the application Gateway's own positive decision.
func (in *ingress) policyAccepted(ctx context.Context, p *unstructured.Unstructured, requireGateway bool) bool {
	if p == nil {
		return false
	}
	current, err := in.d.Resource(gvrBackendTLS).Namespace(p.GetNamespace()).Get(ctx, p.GetName(), meta.GetOptions{})
	if err != nil || current.GetUID() != p.GetUID() || current.GetGeneration() != p.GetGeneration() {
		return false
	}
	targets, _, _ := unstructured.NestedSlice(p.Object, "spec", "targetRefs")
	if len(targets) != 1 {
		return false
	}
	target, _ := targets[0].(map[string]any)
	if target["kind"] != "Service" || target["group"] != "" {
		return false
	}
	ancestors, _, _ := unstructured.NestedSlice(current.Object, "status", "ancestors")
	serviceAccepted := false
	for _, item := range ancestors {
		a, _ := item.(map[string]any)
		ref, _ := a["ancestorRef"].(map[string]any)
		conditions, _ := a["conditions"].([]any)
		accepted := currentCondition(conditions, "Accepted", p.GetGeneration()) && currentCondition(conditions, "ResolvedRefs", p.GetGeneration())
		// This controller omits namespace on BackendTLSPolicy ancestors
		// across namespaces. Require the fully qualified HTTPRoute parent
		// independently, plus the exact active backend trust and SNI.
		if ref != nil && ref["namespace"] == nil && ref["kind"] == "Gateway" {
			ref["namespace"] = in.cfg.GatewayNamespace
		}
		if in.isApplicationGateway(ref) && a["controllerName"] == "openshift.io/gateway-controller/v1" {
			return accepted
		}
		if ref["kind"] == "Service" && ref["group"] == "" && ref["name"] == target["name"] && (ref["namespace"] == nil || ref["namespace"] == p.GetNamespace()) && a["controllerName"] == "istio.io/mesh-controller" {
			serviceAccepted = accepted
		}
	}
	return !requireGateway && serviceAccepted
}

// policyRejected reports whether the application Gateway decided against the
// current generation of the backend policy.
func (in *ingress) policyRejected(ctx context.Context, p *unstructured.Unstructured) bool {
	if p == nil {
		return false
	}
	current, err := in.d.Resource(gvrBackendTLS).Namespace(p.GetNamespace()).Get(ctx, p.GetName(), meta.GetOptions{})
	if err != nil || current.GetUID() != p.GetUID() {
		return false
	}
	ancestors, _, _ := unstructured.NestedSlice(current.Object, "status", "ancestors")
	for _, item := range ancestors {
		a, _ := item.(map[string]any)
		ref, _ := a["ancestorRef"].(map[string]any)
		if ref != nil && ref["namespace"] == nil && ref["kind"] == "Gateway" {
			ref["namespace"] = in.cfg.GatewayNamespace
		}
		if !in.isApplicationGateway(ref) || a["controllerName"] != "openshift.io/gateway-controller/v1" {
			continue
		}
		conditions, _ := a["conditions"].([]any)
		if falseCondition(conditions, "Accepted", current.GetGeneration()) || falseCondition(conditions, "ResolvedRefs", current.GetGeneration()) {
			return true
		}
	}
	return false
}

// routeRejected reports whether the application Gateway decided against the
// current generation of the route.
func (in *ingress) routeRejected(ctx context.Context, r *unstructured.Unstructured) bool {
	current, err := in.d.Resource(gvrHTTPRoute).Namespace(r.GetNamespace()).Get(ctx, r.GetName(), meta.GetOptions{})
	if err != nil || current.GetUID() != r.GetUID() {
		return false
	}
	parents, _, _ := unstructured.NestedSlice(current.Object, "status", "parents")
	for _, item := range parents {
		p, _ := item.(map[string]any)
		if p["controllerName"] != "openshift.io/gateway-controller/v1" || !in.isApplicationGateway(p["parentRef"]) {
			continue
		}
		conditions, _ := p["conditions"].([]any)
		if falseCondition(conditions, "Accepted", current.GetGeneration()) || falseCondition(conditions, "ResolvedRefs", current.GetGeneration()) {
			return true
		}
	}
	return false
}

// falseCondition reports whether the condition of the given type is False
// for generation.
func falseCondition(conditions []any, kind string, generation int64) bool {
	for _, v := range conditions {
		c, _ := v.(map[string]any)
		if c["type"] == kind {
			observed, _ := c["observedGeneration"].(int64)
			return observed == generation && c["status"] == "False"
		}
	}
	return false
}

func currentCondition(conditions []any, kind string, generation int64) bool {
	for _, v := range conditions {
		c, _ := v.(map[string]any)
		if c["type"] == kind {
			observed, _ := c["observedGeneration"].(int64)
			return observed == generation && c["status"] == "True"
		}
	}
	return false
}

// routeAccepted reports whether the application Gateway accepted the route
// and resolved its backends.
func (in *ingress) routeAccepted(ctx context.Context, r *unstructured.Unstructured) bool {
	current, err := in.d.Resource(gvrHTTPRoute).Namespace(r.GetNamespace()).Get(ctx, r.GetName(), meta.GetOptions{})
	if err != nil || current.GetUID() != r.GetUID() || current.GetGeneration() != r.GetGeneration() {
		return false
	}
	parents, _, _ := unstructured.NestedSlice(current.Object, "status", "parents")
	for _, item := range parents {
		p, _ := item.(map[string]any)
		if p["controllerName"] != "openshift.io/gateway-controller/v1" || !in.isApplicationGateway(p["parentRef"]) {
			continue
		}
		conditions, _ := p["conditions"].([]any)
		if currentCondition(conditions, "Accepted", current.GetGeneration()) && currentCondition(conditions, "ResolvedRefs", current.GetGeneration()) {
			return true
		}
	}
	return false
}

func (in *ingress) isApplicationGateway(ref any) bool {
	m, _ := ref.(map[string]any)
	ns, _ := m["namespace"].(string)
	section, _ := m["sectionName"].(string)
	return (m["kind"] == nil || m["kind"] == "Gateway") && (m["group"] == nil || m["group"] == "gateway.networking.k8s.io") && m["name"] == in.cfg.GatewayName && ns == in.cfg.GatewayNamespace && (section == "" || section == in.cfg.ListenerName)
}

func (in *ingress) prepareProbeRoot(ctx context.Context, g Gateway) error {
	trust, err := in.d.Resource(gvrSecret).Namespace(g.GatewayNamespace).Get(ctx, listener, meta.GetOptions{})
	if err != nil {
		return fmt.Errorf("read application probe trust: %w", err)
	}
	ca := secretBytes(trust, "ca.crt")
	if len(ca) == 0 {
		return errors.New("missing application probe trust")
	}
	_, err = in.apply(ctx, gvrConfigMap, buildCAConfigMap(g, string(ca)))
	return err
}
