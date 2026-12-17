package apps

import (
	"context"
	"strings"
	"sync"
	"time"

	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

type supervisorReads struct {
	mu sync.Mutex
	// A nil value means a read is in flight with no one waiting for the next one.
	pending map[types.NamespacedName]*podRead
}

type podRead struct {
	done chan struct{}
	pod  *core.Pod
}

// Queue at most one additional read per pod while the API is busy. A request
// can only join a GET that has not yet started. Never cache an authorization
// decision or let one canceled request cancel another caller's verification.
func (c *controller) livePod(ctx context.Context, namespace, name string) *core.Pod {
	if ctx.Err() != nil {
		return nil
	}
	key := types.NamespacedName{Namespace: namespace, Name: name}
	read := c.queuePodRead(ctx, key)
	select {
	case <-ctx.Done():
		return nil
	case <-read.done:
		if ctx.Err() != nil {
			return nil
		}
		return read.pod
	}
}

// The read runs under the requesting caller's context without its
// cancellation: it keeps the caller's values, such as the trace, but a
// canceled request never cancels a read that other callers share.
func (c *controller) queuePodRead(ctx context.Context, key types.NamespacedName) *podRead {
	q := &c.podReads
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.pending == nil {
		q.pending = make(map[types.NamespacedName]*podRead)
	}
	read, running := q.pending[key]
	if read == nil {
		read = &podRead{done: make(chan struct{})}
		q.pending[key] = read
		if !running {
			go c.readPods(context.WithoutCancel(ctx), key)
		}
	}
	return read
}

func (c *controller) readPods(base context.Context, key types.NamespacedName) {
	q := &c.podReads
	// Collect simultaneous browser requests before the first GET.
	time.Sleep(5 * time.Millisecond)
	for {
		q.mu.Lock()
		read := q.pending[key]
		if read == nil {
			delete(q.pending, key)
			q.mu.Unlock()
			return
		}
		q.pending[key] = nil
		q.mu.Unlock()

		// Stay below the three-second Envoy authorization deadline.
		ctx, cancel := context.WithTimeout(base, 2*time.Second)
		pod, err := c.kube.CoreV1().Pods(key.Namespace).Get(ctx, key.Name, meta.GetOptions{})
		// Coalesce namespace verification with the pod read too. Never
		// share completed ownership decisions between browser requests.
		owner := workspaceOwner(key.Namespace)
		if err == nil {
			if owner == "" || c.liveWorkspace(ctx, Gateway{GatewayNamespace: owner, Namespace: key.Namespace, Workspace: strings.TrimPrefix(key.Namespace, owner+"-")}) {
				read.pod = pod
			}
		}
		cancel()
		close(read.done)
	}
}
