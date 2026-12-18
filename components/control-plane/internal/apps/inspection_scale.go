package apps

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	core "k8s.io/api/core/v1"
	discovery "k8s.io/api/discovery/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
)

// A new Pod can appear before its proxy is ready. Never take this path
// for an old, draining, restarted or previously ready proxy. Kubernetes
// object timestamps have second precision.
func startingReplica(p *core.Pod, since time.Time) bool {
	if p.UID == "" || p.DeletionTimestamp != nil || p.CreationTimestamp.IsZero() ||
		p.CreationTimestamp.Time.Before(since.Truncate(time.Second)) ||
		p.Spec.HostNetwork || (p.Status.Phase != "" && p.Status.Phase != core.PodPending && p.Status.Phase != core.PodRunning) {
		return false
	}
	var unready time.Time
	for _, cond := range p.Status.Conditions {
		if cond.Type == core.PodReady {
			if cond.Status != core.ConditionFalse {
				return false
			}
			unready = cond.LastTransitionTime.Time
		}
	}
	for _, s := range p.Status.ContainerStatuses {
		if s.Name != "istio-proxy" {
			continue
		}
		if s.Ready || s.RestartCount != 0 || s.LastTerminationState.Terminated != nil || s.State.Terminated != nil {
			return false
		}
		if s.State.Running != nil {
			// The current non-ready condition must predate the initial
			// container start. A later transition could be a readiness loss.
			return !unready.IsZero() && !unready.After(s.State.Running.StartedAt.Time)
		}
		return s.State.Waiting != nil && s.ContainerID == ""
	}
	return p.Status.Phase == "" || p.Status.Phase == core.PodPending
}

// This is a positive observation of a managed endpoint, not permission to
// omit it. The initial Pod list can predate a readiness transition.
var errStarterPublished = errors.New("starting replica became a serving endpoint")

// Confirm that no Service in the dedicated application namespace can
// route to the new replicas. A missing conditions.ready is interpreted as
// ready in Kubernetes. A serving or terminating endpoint also fails closed.
func (i *activeConfirmer) verifyStarting(ctx context.Context, cfg Config, starting []*core.Pod, ready []*core.Pod) error {
	svcs, err := i.kube.CoreV1().Services(cfg.GatewayNamespace).List(ctx, meta.ListOptions{})
	if err != nil {
		return fmt.Errorf("list application gateway Services: %w", err)
	}
	endpoints, err := i.kube.DiscoveryV1().EndpointSlices(cfg.GatewayNamespace).List(ctx, meta.ListOptions{})
	if err != nil {
		return fmt.Errorf("list application gateway EndpointSlices: %w", err)
	}
	var transition error
	for _, pod := range starting {
		if err := verifyUnpublished(pod, ready, cfg.GatewayName, svcs.Items, endpoints.Items); errors.Is(err, errStarterPublished) {
			transition = err
		} else if err != nil {
			return err
		}
	}
	return transition
}

func verifyUnpublished(pod *core.Pod, ready []*core.Pod, gateway string, services []core.Service, slicesToCheck []discovery.EndpointSlice) error {
	candidates := map[string]bool{}
	for _, svc := range services {
		if len(svc.Spec.Selector) == 0 || !labels.SelectorFromSet(svc.Spec.Selector).Matches(labels.Set(pod.Labels)) {
			continue
		}
		if svc.Spec.PublishNotReadyAddresses || svc.DeletionTimestamp != nil {
			return errors.New("application Service could publish starting replicas")
		}
		if svc.Spec.Selector[labelGatewayName] == gateway && svc.Labels[labelGatewayName] == gateway {
			candidates[svc.Name] = true
		}
	}
	matched, published := false, false
	for _, slice := range slicesToCheck {
		gatewaySlice := candidates[slice.Labels[discovery.LabelServiceName]] && slice.DeletionTimestamp == nil && slice.Labels[discovery.LabelManagedBy] == "endpointslice-controller.k8s.io"
		for _, ep := range slice.Endpoints {
			c := ep.Conditions
			if endpointMatches(ep, pod) {
				if ref := ep.TargetRef; gatewaySlice && ref != nil && ref.Kind == "Pod" && ref.Namespace == pod.Namespace && ref.Name == pod.Name && ref.UID == pod.UID &&
					pod.Status.PodIP != "" && slices.Contains(ep.Addresses, pod.Status.PodIP) &&
					c.Ready != nil && *c.Ready && c.Serving != nil && *c.Serving && c.Terminating != nil && !*c.Terminating {
					published = true
					continue
				}

				if c.Ready == nil || *c.Ready || c.Serving == nil || *c.Serving || c.Terminating == nil || *c.Terminating {
					return errors.New("cannot exclude application replica from traffic")
				}
				continue
			}
			if !gatewaySlice || c.Ready == nil || !*c.Ready || c.Serving == nil || !*c.Serving || c.Terminating == nil || *c.Terminating {
				continue
			}
			if ref := ep.TargetRef; ref != nil && ref.Kind == "Pod" && slices.ContainsFunc(ready, func(p *core.Pod) bool { return p.UID == ref.UID && p.Name == ref.Name && p.Namespace == ref.Namespace }) {
				matched = true
			}
		}
	}
	if !matched {
		return errors.New("no confirmed serving application Service")
	}
	if published {
		return errStarterPublished
	}
	return nil
}

func endpointMatches(e discovery.Endpoint, p *core.Pod) bool {
	if ref := e.TargetRef; ref != nil && (ref.UID == p.UID || ref.Name == p.Name) {
		return true
	}
	for _, ip := range p.Status.PodIPs {
		if slices.Contains(e.Addresses, ip.IP) {
			return true
		}
	}
	return p.Status.PodIP != "" && slices.Contains(e.Addresses, p.Status.PodIP)
}

// completeScaleUp resolves a publication that overtook the initial Pod
// read. Allow one re-list, only for the very same fleet. All newcomers
// must now be ready and all original proxy identities must still match.
// Never reuse a failed inspection or dismiss a draining replica.
func (i *activeConfirmer) completeScaleUp(ctx context.Context, cfg Config, initial []core.Pod) ([]*core.Pod, error) {
	pods, err := i.kube.CoreV1().Pods(cfg.GatewayNamespace).List(ctx, meta.ListOptions{LabelSelector: labelGatewayName + "=" + cfg.GatewayName})
	if err != nil {
		return nil, err
	}
	byName := make(map[string]*core.Pod, len(initial))
	for n := range initial {
		byName[initial[n].Name] = &initial[n]
	}
	changed := errors.New("application replicas changed during scale-up")
	if len(pods.Items) != len(initial) {
		return nil, changed
	}
	var promoted []*core.Pod
	for n := range pods.Items {
		p := &pods.Items[n]
		old := byName[p.Name]
		id := replica(p)
		if id == "" || old == nil || p.UID != old.UID || p.Status.PodIP != old.Status.PodIP || p.Spec.HostNetwork {
			return nil, changed
		}
		delete(byName, p.Name)
		if previous := replica(old); previous != "" {
			if previous != id {
				return nil, changed
			}
			continue
		}
		if p.Status.Phase != core.PodRunning {
			return nil, changed
		}
		for _, s := range p.Status.ContainerStatuses {
			if s.Name == "istio-proxy" && (s.RestartCount != 0 || s.LastTerminationState.Terminated != nil || s.State.Terminated != nil) {
				return nil, changed
			}
		}
		for _, s := range old.Status.ContainerStatuses {
			if s.Name == "istio-proxy" && s.ContainerID != "" && id != string(old.UID)+"/"+s.ContainerID {
				return nil, changed
			}
		}
		promoted = append(promoted, p)
	}
	return promoted, nil
}
