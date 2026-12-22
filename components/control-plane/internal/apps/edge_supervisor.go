package apps

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/resourceversion"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/cache"
)

// edgeIdentity contains only the results of the existing ownership checks.
// Do not retain pod specs, environment variables or annotations in this cache.
type edgeIdentity struct {
	*meta.PartialObjectMetadata
	owner         observedSupervisor
	ip, container string
	owned         bool
}

func watchMetadata(obj any) (*meta.PartialObjectMetadata, bool) {
	if e, ok := obj.(*edgeIdentity); ok {
		return e.PartialObjectMetadata, true
	}
	m, ok := obj.(*meta.PartialObjectMetadata)
	return m, ok
}

func projectEdgeIdentity(m *meta.PartialObjectMetadata, obj *unstructured.Unstructured, resource string) *edgeIdentity {
	e := &edgeIdentity{PartialObjectMetadata: m}
	ns := m.Namespace
	if resource == "namespaces" {
		ns = m.Name
	}
	parent := workspaceOwner(ns)
	if parent == "" {
		return e
	}
	g := Gateway{GatewayNamespace: parent, Namespace: ns, Workspace: strings.TrimPrefix(ns, parent+"-")}
	if resource == "namespaces" {
		var n core.Namespace
		e.owned = runtime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, &n) == nil && ownsWorkspace(g, &n)
		return e
	}
	var p core.Pod
	if runtime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, &p) == nil {
		e.owner, e.owned = identifySupervisor(&p, g)
		e.container = workload(&p, "supervisor").ContainerID
		e.ip = p.Status.PodIP
	}
	return e
}

// A watch can stall without disconnecting. Compare the shared store against
// a consistent, filtered LIST per resource, independent of traffic and fleet
// size. A bookmark or an event for a sibling must never renew stale evidence.
const edgeWatchTTL = 10 * time.Second

type edgeWatch struct {
	wake     chan struct{}
	store    cache.Store
	until    time.Time
	revision string
	versions map[string]string
	failures uint64
}

func (c *controller) startEdgeWatch(ctx context.Context, resource, selector string, inf cache.SharedIndexInformer) error {
	w := &edgeWatch{store: inf.GetStore(), wake: make(chan struct{}, 1)}
	if resource == "pods" {
		c.edgePods = w
	} else {
		c.edgeNamespaces = w
	}
	if err := inf.SetWatchErrorHandlerWithContext(func(context.Context, *cache.Reflector, error) {
		c.mu.Lock()
		w.until = time.Time{}
		w.failures++
		c.mu.Unlock()
	}); err != nil {
		return err
	}
	go func() {
		if !cache.WaitForCacheSync(ctx.Done(), inf.HasSynced) {
			return
		}
		defer func() {
			c.mu.Lock()
			w.until = time.Time{}
			c.mu.Unlock()
		}()
		for {
			c.mu.RLock()
			active := len(c.index) != 0
			c.mu.RUnlock()
			if !active {
				select {
				case <-ctx.Done():
					return
				case <-w.wake:
					continue
				}
			}
			c.refreshEdgeWatch(ctx, w, c.kube.CoreV1().RESTClient(), resource, selector)
			select {
			case <-ctx.Done():
				return
			case <-time.After(jitterDelay(7 * time.Second)):
			}
		}
	}()
	return nil
}

// Use only metadata for the freshness barrier. Never request full pod
// bodies or allow a paginated or older result to renew the store.
func (c *controller) refreshEdgeWatch(ctx context.Context, w *edgeWatch, client rest.Interface, resource, selector string) {
	c.mu.RLock()
	failures := w.failures
	c.mu.RUnlock()
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	raw, err := client.Get().Resource(resource).Param("labelSelector", selector).
		SetHeader("Accept", "application/json;as=PartialObjectMetadataList;g=meta.k8s.io;v=v1").
		DoRaw(ctx)
	var list meta.PartialObjectMetadataList
	if err != nil || json.Unmarshal(raw, &list) != nil || list.Kind != "PartialObjectMetadataList" || list.Continue != "" || list.ResourceVersion == "" {
		return // never extend an old deadline on failed reads
	}
	versions := make(map[string]string, len(list.Items))
	for i := range list.Items {
		obj := &list.Items[i]
		key, err := cache.MetaNamespaceKeyFunc(obj)
		if err != nil || obj.GetResourceVersion() == "" {
			return
		}
		versions[key] = obj.GetResourceVersion()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if failures == w.failures && ctx.Err() == nil {
		w.versions, w.revision, w.until = versions, list.GetResourceVersion(), start.Add(edgeWatchTTL)
	}
}

func (w *edgeWatch) identity(key string, now time.Time) *edgeIdentity {
	if w == nil || !now.Before(w.until) {
		return nil
	}
	obj, found, err := w.store.GetByKey(key)
	e, ok := obj.(*edgeIdentity)
	if err != nil || !found || !ok || !e.owned || e.ResourceVersion == "" {
		return nil
	}
	// A new event can supersede the LIST immediately. Lagging or missing
	// objects at the LIST revision cannot authorize, including missed deletes.
	if w.versions[key] != e.ResourceVersion {
		if cmp, err := resourceversion.CompareResourceVersion(e.ResourceVersion, w.revision); err != nil || cmp <= 0 {
			return nil
		}
	}
	return e
}

// Cap every downstream lease to the original audit deadline. A snapshot
// near expiry must not buy a second freshness window at the proxy.
func (c *controller) edgeSupervisorDeadlineLocked() time.Time {
	if c.edgePods == nil || c.edgeNamespaces == nil {
		return time.Time{}
	}
	if c.edgePods.until.Before(c.edgeNamespaces.until) {
		return c.edgePods.until
	}
	return c.edgeNamespaces.until
}

// Caller holds c.mu. Only managed gateways with enforced listener verification
// can issue local authorization. Match the exact prepared namespace, pod and
// running supervisor container that produced this route's listener proof.
func (c *controller) edgeSupervisorLocked(r route, now time.Time) bool {
	g := r.Gateway
	if !c.managed || !g.allWorkspaces || c.verificationMode() != "enforce" ||
		g.Name != g.GatewayNamespace || workspaceOwner(g.Namespace) != g.GatewayNamespace ||
		g.Namespace != g.GatewayNamespace+"-"+r.Workspace || g.Workspace != r.Workspace ||
		r.workspaceUID == "" || c.readyWorkspaces[g.Name][g.Namespace] != r.workspaceUID ||
		r.PodName == "" || r.IP == "" || r.Generation == "" || !now.Before(r.Until) {
		return false
	}
	ns := c.edgeNamespaces.identity(g.Namespace, now)
	if ns == nil || ns.UID != r.workspaceUID {
		return false
	}
	p := c.edgePods.identity(g.Namespace+"/"+r.PodName, now)
	if p == nil || p.ip != r.IP || !p.owner.listener || p.owner.id != r.SandboxID ||
		p.owner.name != r.Sandbox || p.owner.version != r.PodUID || p.container == "" {
		return false
	}
	proof := c.listenerChecks[c.listenerKey(r)]
	return proof != nil && proof.gateway == g.Name && proof.podUID == p.UID && proof.state.serves() &&
		proof.containerID == p.container && now.Before(proof.verifiedAt.Add(listenerCertificateOfflineMax))
}
