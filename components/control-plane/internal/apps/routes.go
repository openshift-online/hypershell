package apps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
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
)

// EnvoyState is what the generated Envoy configuration of the application
// Gateway is confirmed to contain.
type EnvoyState struct {
	// Client is true when the port 443 filter chain for *.<Domain> enforces
	// TLS 1.3 with X25519MLKEM768 and carries the fail-closed authorization
	// filter.
	Client bool
	// Upstreams lists the upstream clusters that enforce TLS 1.3 with
	// X25519MLKEM768.
	Upstreams map[string]bool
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
	cfg     Config
	d       dynamic.Interface
	confirm EnvoyConfirmer
	// authzCA is the trust root of the controller's authorization listener;
	// empty means the authorization control cannot be provided.
	authzCA string
	// readiness publishes each cluster evaluation to the gateway reconciler
	// (OSG-SVXT-02 precondition 3); nil publishes nothing.
	readiness *Readiness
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

func (in *ingress) apply(ctx context.Context, gvr schema.GroupVersionResource, o *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	if in.cfg.SystemNamespace == "" {
		return nil, errors.New("missing application controller namespace")
	}
	labels := o.GetLabels()
	labels[labelController] = in.cfg.SystemNamespace
	o.SetLabels(labels)
	current, err := in.d.Resource(gvr).Namespace(o.GetNamespace()).Get(ctx, o.GetName(), meta.GetOptions{})
	if err == nil {
		if !in.owns(current) {
			return nil, fmt.Errorf("refusing to adopt %s %s/%s", gvr.Resource, o.GetNamespace(), o.GetName())
		}
		o.SetResourceVersion(current.GetResourceVersion())
	} else if !apierrors.IsNotFound(err) {
		return nil, err
	}
	body, err := json.Marshal(o.Object)
	if err != nil {
		return nil, err
	}
	force := true
	return in.d.Resource(gvr).Namespace(o.GetNamespace()).Patch(ctx, o.GetName(), types.ApplyPatchType, body, meta.PatchOptions{FieldManager: appManagedBy, Force: &force})
}

func (in *ingress) owns(o *unstructured.Unstructured) bool {
	l := o.GetLabels()
	return in.cfg.SystemNamespace != "" && l[labelManagedBy] == appManagedBy && l[labelAppIngress] == "true" && l[labelController] == in.cfg.SystemNamespace
}

// remove deletes one owned object and confirms it is gone. An object that
// this controller does not own is never deleted (OSG-SVCX-18).
func (in *ingress) remove(ctx context.Context, gvr schema.GroupVersionResource, ns, name string) error {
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

// ensureCluster applies and confirms the cluster-level controls: the trust
// root of the authorization listener, the client TLS enforcement and the
// authorization filter. It returns the reason code of a missing control.
func (in *ingress) ensureCluster(ctx context.Context) (string, error) {
	if in.authzCA == "" || in.cfg.SystemNamespace == "" {
		return ReasonAuthorizationUnavailable, nil
	}
	if _, err := in.apply(ctx, gvrSecret, buildAuthzCASecret(in.cfg, in.authzCA)); err != nil {
		return ReasonControlsFailed, err
	}
	if _, err := in.apply(ctx, gvrEnvoyFilter, buildClusterEnvoyFilter(in.cfg)); err != nil {
		return ReasonControlsFailed, err
	}
	if in.confirm == nil {
		return ReasonClientTLSUnconfirmed, nil
	}
	state, err := in.confirm.Confirm(ctx, in.cfg)
	if err != nil || !state.Client {
		return ReasonClientTLSUnconfirmed, err
	}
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
	res := gatewayResult{Served: map[string]bool{}, Withheld: map[string]string{}}
	var errs []error
	want := map[string]bool{}
	for _, s := range services {
		want[hostLabel(s.Host)] = true
	}
	// Withdraw services that are gone: route first, then controls.
	selector := labelAppIngress + "=true," + labelAppGateway + "=" + g.GatewayNamespace
	detached, err := in.detachRoutes(ctx, selector, want)
	if err != nil {
		errs = append(errs, err)
	}
	for _, r := range detached {
		if err := in.removeServiceControls(ctx, r.GetNamespace(), r.GetName()); err != nil {
			errs = append(errs, err)
		}
	}
	if err == nil {
		// Backends whose route was already detached in an earlier pass.
		for _, gvr := range []schema.GroupVersionResource{gvrService, gvrBackendTLS, gvrEndpointSlice} {
			items, lerr := in.listOwned(ctx, gvr, g.GatewayNamespace, selector)
			if lerr != nil {
				errs = append(errs, lerr)
				continue
			}
			for _, o := range items {
				if host := o.GetLabels()[labelAppHost]; host != "" && !want[host] {
					if _, rerr := in.d.Resource(gvrHTTPRoute).Namespace(o.GetNamespace()).Get(ctx, o.GetName(), meta.GetOptions{}); apierrors.IsNotFound(rerr) {
						if derr := in.remove(ctx, gvr, o.GetNamespace(), o.GetName()); derr != nil {
							errs = append(errs, derr)
						}
					}
				}
			}
		}
	}
	if len(services) == 0 {
		if err == nil && len(errs) == 0 {
			errs = append(errs, in.removeGatewayControls(ctx, g))
		}
		return res, errors.Join(errs...)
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
	if _, err := in.apply(ctx, gvrNetworkPolicy, buildNetworkPolicy(in.cfg, g)); err != nil {
		withholdAll(ReasonNetworkPolicyFailed)
		return res, errors.Join(append(errs, err)...)
	}
	trust, err := in.d.Resource(gvrSecret).Namespace(g.GatewayNamespace).Get(ctx, listener, meta.GetOptions{})
	var ca []byte
	if err == nil {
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
	if _, err := in.apply(ctx, gvrConfigMap, buildCAConfigMap(g, string(ca))); err != nil {
		withholdAll(ReasonTrustMaterialMissing)
		return res, errors.Join(append(errs, err)...)
	}
	proxyPolicy, err := in.apply(ctx, gvrBackendTLS, buildProxyBackendTLSPolicy(g))
	if err != nil {
		withholdAll(ReasonBackendTLSRejected)
		return res, errors.Join(append(errs, err)...)
	}
	// Per-service backends and policies.
	policies := map[string]*unstructured.Unstructured{}
	for _, s := range services {
		var serr error
		for _, step := range []struct {
			gvr schema.GroupVersionResource
			obj *unstructured.Unstructured
		}{{gvrService, buildService(g, s)}, {gvrEndpointSlice, buildEndpointSlice(g, s)}, {gvrBackendTLS, buildBackendTLSPolicy(g, s)}} {
			applied, err := in.apply(ctx, step.gvr, step.obj)
			if err != nil {
				serr = err
				break
			}
			if step.gvr == gvrBackendTLS {
				policies[s.Host] = applied
			}
		}
		if serr != nil {
			res.Withheld[s.Host] = ReasonBackendApplyFailed
			errs = append(errs, fmt.Errorf("service %s: %w", hostLabel(s.Host), serr))
		}
	}
	if _, err := in.apply(ctx, gvrEnvoyFilter, buildGatewayEnvoyFilter(in.cfg, g, services)); err != nil {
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
		case !state.Client:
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
		route, err := in.apply(ctx, gvrHTTPRoute, buildHTTPRoute(in.cfg, g, s))
		if err != nil {
			res.Withheld[s.Host] = ReasonRouteNotAccepted
			errs = append(errs, fmt.Errorf("attach route %s: %w", hostLabel(s.Host), err))
			continue
		}
		if !in.routeAccepted(ctx, route) {
			res.Withheld[s.Host] = ReasonRouteNotAccepted
			continue
		}
		if !in.policyAccepted(ctx, proxyPolicy, true) || !in.policyAccepted(ctx, policies[s.Host], true) {
			res.Withheld[s.Host] = ReasonBackendTLSRejected
			continue
		}
		res.Served[s.Host] = true
	}
	return res, errors.Join(errs...)
}

// removeGatewayControls removes the per-gateway controls once the gateway
// has no attached route.
func (in *ingress) removeGatewayControls(ctx context.Context, g Gateway) error {
	var errs []error
	for _, item := range []struct {
		gvr      schema.GroupVersionResource
		ns, name string
	}{
		{gvrEnvoyFilter, in.cfg.GatewayNamespace, gatewayFilterName(g.GatewayNamespace)},
		{gvrBackendTLS, g.GatewayNamespace, proxyPolicyName},
		{gvrConfigMap, g.GatewayNamespace, appCAConfigMap},
		{gvrNetworkPolicy, g.Namespace, appNetworkPolicy},
	} {
		if err := in.remove(ctx, item.gvr, item.ns, item.name); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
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
	for _, r := range routes {
		gw := r.GetLabels()[labelAppGateway]
		if live[gw] {
			continue
		}
		if err := in.remove(ctx, gvrHTTPRoute, r.GetNamespace(), r.GetName()); err != nil {
			blocked[gw] = true
			errs = append(errs, err)
		}
	}
	for _, gvr := range []schema.GroupVersionResource{gvrEnvoyFilter, gvrBackendTLS, gvrEndpointSlice, gvrService, gvrConfigMap, gvrNetworkPolicy} {
		items, err := in.listOwned(ctx, gvr, "", labelAppIngress+"=true")
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, o := range items {
			gw, ok := o.GetLabels()[labelAppGateway]
			if !ok || live[gw] || blocked[gw] {
				continue
			}
			if err := in.remove(ctx, gvr, o.GetNamespace(), o.GetName()); err != nil {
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
	}{{gvrEnvoyFilter, clusterFilterName(in.cfg)}, {gvrSecret, authzCASecret(in.cfg)}} {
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
		if in.isApplicationGateway(ref) && a["controllerName"] == "openshift.io/gateway-controller/v1" {
			return accepted
		}
		if ref["kind"] == "Service" && ref["group"] == "" && ref["name"] == target["name"] && (ref["namespace"] == nil || ref["namespace"] == p.GetNamespace()) && a["controllerName"] == "istio.io/mesh-controller" {
			serviceAccepted = accepted
		}
	}
	return !requireGateway && serviceAccepted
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

// parseEnvoyDump finds the enforcement in a generated Envoy configuration
// dump. Field names are compared without case and underscores so that both
// the proto and the JSON spellings match.
func parseEnvoyDump(raw []byte, domain string) (EnvoyState, error) {
	var root any
	if err := json.Unmarshal(raw, &root); err != nil {
		return EnvoyState{}, err
	}
	state := EnvoyState{Upstreams: map[string]bool{}}
	walk(root, func(m map[string]any) {
		if fcm, ok := field(m, "filterchainmatch").(map[string]any); ok {
			names, _ := field(fcm, "servernames").([]any)
			for _, n := range names {
				if n == "*."+domain && containsTLSParams(m) && containsExtAuthz(m) {
					state.Client = true
				}
			}
		}
		if name, ok := field(m, "name").(string); ok && strings.HasPrefix(name, "outbound|") && field(m, "transportsocket") != nil && containsTLSParams(m) {
			state.Upstreams[name] = true
		}
	})
	return state, nil
}

func normalize(k string) string { return strings.ToLower(strings.ReplaceAll(k, "_", "")) }

func field(m map[string]any, key string) any {
	for k, v := range m {
		if normalize(k) == key {
			return v
		}
	}
	return nil
}

func walk(v any, fn func(map[string]any)) {
	switch t := v.(type) {
	case map[string]any:
		fn(t)
		for _, c := range t {
			walk(c, fn)
		}
	case []any:
		for _, c := range t {
			walk(c, fn)
		}
	}
}

func containsTLSParams(v any) bool {
	found := false
	walk(v, func(m map[string]any) {
		p, ok := field(m, "tlsparams").(map[string]any)
		if !ok {
			return
		}
		curves, _ := field(p, "ecdhcurves").([]any)
		if field(p, "tlsminimumprotocolversion") == tlsVersion13 && len(curves) == 1 && curves[0] == hybridGroup {
			found = true
		}
	})
	return found
}

func containsExtAuthz(v any) bool {
	found := false
	walk(v, func(m map[string]any) {
		t, _ := field(m, "@type").(string)
		if strings.HasSuffix(t, "envoy.extensions.filters.http.ext_authz.v3.ExtAuthz") && field(m, "failuremodeallow") != true {
			found = true
		}
	})
	return found
}
