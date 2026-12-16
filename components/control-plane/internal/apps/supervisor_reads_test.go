package apps

import (
	"context"
	"errors"
	"testing"
	"time"

	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
	kt "k8s.io/client-go/testing"
)

func TestSupervisorReads(t *testing.T) {
	kube := fake.NewSimpleClientset()
	started, release := make(chan struct{}), make(chan struct{})
	calls := 0
	kube.PrependReactor("get", "pods", func(a kt.Action) (bool, runtime.Object, error) {
		calls++
		switch calls {
		case 1:
			close(started)
			select {
			case <-release:
			case <-time.After(5 * time.Second):
				return true, nil, errors.New("test timeout")
			}
			return true, &core.Pod{ObjectMeta: meta.ObjectMeta{UID: "old"}}, nil
		case 2:
			return true, &core.Pod{ObjectMeta: meta.ObjectMeta{UID: "new"}}, nil
		default:
			return true, nil, errors.New("unavailable")
		}
	})
	c := &controller{kube: kube}
	key := types.NamespacedName{Namespace: "openshell-blue-default", Name: "supervisor"}
	first := c.queuePodRead(t.Context(), key)
	<-started
	next := c.queuePodRead(t.Context(), key)
	for range 100 {
		if another := c.queuePodRead(t.Context(), key); another != next || another == first {
			t.Fatal("callers must share only the next read")
		}
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if c.livePod(canceled, key.Namespace, key.Name) != nil {
		t.Fatal("accepted canceled request")
	}
	close(release)
	<-first.done
	<-next.done
	if first.pod == nil || first.pod.UID != "old" || next.pod == nil || next.pod.UID != "new" {
		t.Fatal("reused stale pod")
	}
	if c.livePod(t.Context(), key.Namespace, key.Name) != nil {
		t.Fatal("used a previous pod on API failure")
	}
	if len(kube.Actions()) != 3 {
		t.Fatal("unexpected number of pod reads")
	}
}
