package apps

import (
	"context"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Bind retained inspections to the exact resources seen during successful
// verification. Resource versions are opaque. A status change can force a
// fresh verification, which is preferable to accepting a replaced control.
type controlVersions string

func (v *controlVersions) record(o *unstructured.Unstructured) {
	*v += controlVersions(string(o.GetUID()) + "\x00" + o.GetResourceVersion() + "\x00")
}

func (v *controlVersions) apply(ctx context.Context, in *ingress, gvr schema.GroupVersionResource, o *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	applied, err := in.apply(ctx, gvr, o)
	if err == nil {
		v.record(applied)
	}
	return applied, err
}

type routeProof struct {
	controls, backend, route controlVersions
	generation, ip           string
}

func (p routeProof) matches(old routeProof, route *unstructured.Unstructured) bool {
	if route == nil || route.GetDeletionTimestamp() != nil || p.generation == "" {
		return false
	}
	p.route.record(route)
	return p == old
}
