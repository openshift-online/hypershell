package apps

import (
	"context"
	"fmt"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"

	"sync/atomic"
	"time"

	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic/dynamicinformer"
	"k8s.io/client-go/tools/cache"
)

// Each channel is a one-key work queue. Notifications coalesce while its
// consumer is busy; an event during a pass guarantees one subsequent pass.
type gatewayEvents struct {
	routes, manage, drift, supervisors chan struct{}
	// inventory wakes the change detector. refresh requires a full snapshot.
	inventory, refresh chan struct{}
	// Immutable after publication. A new pointer fences late batch replies.
	// Guarded by controller.mu.
	lease      *pb.ServiceLease
	generation int64
	// Start of the current run of empty discovery snapshots. A filtered
	// nonempty snapshot must never count as a confirmed withdrawal.
	emptySince time.Time
	// Observed resources or an attempted apply require a live cleanup pass.
	owned atomic.Bool
	// Protected by controller.mu. A matching generation
	// may keep detached controls, never authorize a route.
	backends map[string]string
}

func notify(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (c *controller) events(name string) *gatewayEvents {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending == nil {
		c.pending = map[string]*gatewayEvents{}
	}
	if c.pending[name] == nil {
		c.pending[name] = &gatewayEvents{
			routes: make(chan struct{}, 1), manage: make(chan struct{}, 1),
			drift: make(chan struct{}, 1), supervisors: make(chan struct{}, 1),
			inventory: make(chan struct{}, 1), refresh: make(chan struct{}, 1),
		}
	}
	return c.pending[name]
}

func (c *controller) inventoryChangedLocked(name string) {
	notify(c.edgeChanged)
	if ev := c.pending[name]; ev != nil {
		notify(ev.inventory)
	}
}

func (c *controller) signalLocked(name string) {
	notify(c.edgeChanged)
	if c.edgePods != nil && c.edgeNamespaces != nil {
		notify(c.edgePods.wake)
		notify(c.edgeNamespaces.wake)
	}
	if ev := c.pending[name]; ev != nil {
		notify(ev.manage)
		notify(ev.inventory)
		notify(ev.routes)
	}
}

func (c *controller) signalRoutes(name string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if ev := c.pending[name]; ev != nil {
		notify(ev.routes)
	}
}

func (c *controller) signalAllRoutes() {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, ev := range c.pending {
		notify(ev.routes)
	}
}

const driftInterval = 5 * time.Minute

// Spread the periodic audit over the fleet. No goroutine polls Kubernetes
// for an idle gateway. Failed watches are repaired by the live fleet sweep.
func (c *controller) drift(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(jitterDelay(driftInterval)):
		}
		c.mu.RLock()
		events := make([]*gatewayEvents, 0, len(c.pending))
		for _, e := range c.pending {
			events = append(events, e)
		}
		c.mu.RUnlock()
		for _, e := range events {
			notify(e.drift)
			notify(e.refresh)
			notify(e.routes)
			notify(e.supervisors)
			select {
			case <-ctx.Done():
				return
			case <-time.After(min(100*time.Millisecond, 30*time.Second/time.Duration(len(events)))):
			}
		}
	}
}

// Shared informers select the gateway to wake. Local authorization also
// retains a narrow projection of pod and namespace identity, fenced by
// periodic authoritative lists. Writes still require live ownership checks.
// There is no Secret watch.
func (c *controller) watchResources(ctx context.Context, in *ingress) error {
	const managed = labelManagedBy + "=" + appManagedBy
	for _, gvr := range []schema.GroupVersionResource{
		gvrHTTPRoute, gvrBackendTLS, gvrService, gvrEndpointSlice, gvrNetworkPolicy, gvrConfigMap, gvrRoleBinding, gvrDeployment,
		{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}, {Version: "v1", Resource: "namespaces"}, {Version: "v1", Resource: "pods"},
	} {
		selector := managed
		switch gvr.Resource {
		case "httproutes", "backendtlspolicies", "endpointslices", "configmaps", "rolebindings":
			selector += "," + labelController + "=" + in.cfg.SystemNamespace
		case "namespaces":
			selector = "openshell.ai/sandbox-workspace"
		case "pods":
			selector = "openshell.ai/boundary-role=supervisor"
		}
		inf := dynamicinformer.NewFilteredDynamicInformer(in.d, gvr, meta.NamespaceAll, 0, cache.Indexers{}, func(opts *meta.ListOptions) { opts.LabelSelector = selector }).Informer()
		edge := in.cfg.LocalAuthorization && (gvr.Resource == "pods" || gvr.Resource == "namespaces")
		if edge {
			if err := c.startEdgeWatch(ctx, gvr.Resource, selector, inf); err != nil {
				return err
			}
		}
		if err := inf.SetTransform(func(o any) (any, error) {
			obj, ok := o.(*unstructured.Unstructured)
			if !ok {
				return o, nil
			}
			m := &meta.PartialObjectMetadata{}
			m.Name = obj.GetName()
			m.Namespace = obj.GetNamespace()
			m.ResourceVersion = obj.GetResourceVersion()
			m.UID = obj.GetUID()
			labels := obj.GetLabels()
			m.Labels = map[string]string{labelController: labels[labelController], labelAppGateway: labels[labelAppGateway]}
			if edge {
				return projectEdgeIdentity(m, obj, gvr.Resource), nil
			}
			return m, nil
		}); err != nil {
			return fmt.Errorf("configure application %s metadata cache: %w", gvr.Resource, err)
		}
		handle := func(obj any) {
			if deleted, ok := obj.(cache.DeletedFinalStateUnknown); ok {
				obj = deleted.Obj
			}
			if m, ok := watchMetadata(obj); ok {
				c.observed(in, gvr, m)
			}
		}
		if _, err := inf.AddEventHandler(cache.ResourceEventHandlerFuncs{
			AddFunc: handle, DeleteFunc: handle, UpdateFunc: func(old, next any) {
				prev, ok := watchMetadata(old)
				cur, valid := watchMetadata(next)
				if ok && valid && prev.ResourceVersion == cur.ResourceVersion {
					return
				}
				if ok && valid && (prev.Labels[labelAppGateway] != cur.Labels[labelAppGateway] || prev.Labels[labelController] != cur.Labels[labelController]) {
					handle(old)
				}
				handle(next)
			},
		}); err != nil {
			return fmt.Errorf("register application %s watch: %w", gvr.Resource, err)
		}
		go inf.Run(ctx.Done())
	}
	return nil
}

func (c *controller) observed(in *ingress, gvr schema.GroupVersionResource, m *meta.PartialObjectMetadata) {
	// Pod metadata updates also cover a container restart under the same UID.
	// Recheck the listener without discarding a still-valid result on an
	// annotation-only change. Authorization checks the container ID against
	// the listener proof independently of this notification.
	if gvr.Resource == "pods" && m.UID != "" && c.verificationMode() == "enforce" && workspaceOwner(m.Namespace) != "" {
		c.mu.Lock()
		for _, check := range c.listenerChecks {
			if check.podUID == m.UID {
				check.at = time.Time{}
				if e := c.pending[check.gateway]; e != nil {
					notify(e.routes)
				}
			}
		}
		c.mu.Unlock()
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	name := m.Namespace
	if gvr.Resource == "namespaces" {
		name = m.Name
	}
	if owner := m.Labels[labelAppGateway]; owner != "" {
		if m.Labels[labelController] != in.cfg.SystemNamespace || (name != owner && workspaceOwner(name) != owner) {
			return
		}
		if e := c.pending[owner]; e != nil {
			if gvr == gvrRoleBinding {
				for _, role := range []string{ProbeGrantRole, EndpointGrantRole} {
					if m.Name == grantName(role, in.cfg.SystemNamespace) {
						in.recordGrant(m.Namespace+"/"+role, false, false)
					}
				}
			}
			e.owned.Store(true)
			notify(e.routes)
		}
		return
	}
	if parent := workspaceOwner(name); parent != "" {
		name = parent
	}
	if e := c.pending[name]; e != nil {
		switch gvr.Resource {
		case "pods":
			notify(e.supervisors)
		case "namespaces":
			notify(e.routes)
			notify(e.manage)
			notify(e.supervisors)
		default:
			notify(e.manage)
		}
	}
}

func (c *controller) controlObserved(name string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if e := c.pending[name]; e != nil {
		e.owned.Store(true)
		notify(e.routes)
	}
}

// A renewed lease moves the deadline in memory. Only actual expiry
// changes the index and wakes Kubernetes work.
func (c *controller) routeExpiry(name string) <-chan time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var earliest time.Time
	for _, r := range c.index {
		if r.Gateway.Name == name && (earliest.IsZero() || r.Until.Before(earliest)) {
			earliest = r.Until
		}
	}
	if earliest.IsZero() {
		return nil
	}
	return time.After(time.Until(earliest))
}

// Wake at the certificate deadline, even when the gateway has no updates.
func (c *controller) listenerDeadline(name string) <-chan time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var earliest time.Time
	for _, check := range c.listenerChecks {
		if check.gateway != name || check.running || check.at.IsZero() {
			continue
		}
		wait := listenerCertificateRetry
		if check.state.serves() {
			wait = listenerCertificateRecheck
		}
		at := check.at.Add(wait)
		if earliest.IsZero() || at.Before(earliest) {
			earliest = at
		}
	}
	if earliest.IsZero() {
		return nil
	}
	return time.After(max(time.Second, time.Until(earliest)))
}
