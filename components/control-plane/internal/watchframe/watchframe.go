// Package watchframe holds the control plane's side of the watch stream
// heartbeat contract (specs/platform/watch-stream-heartbeats.spec.md, CTRL-WHB):
// every typed watch asks the API server for heartbeat frames (CTRL-WHB-06), a
// heartbeat counts only as stream liveness (CTRL-WHB-07), and a frame with an
// unknown event type is skipped with a warning instead of being dispatched as a
// create (CTRL-WHB-08).
package watchframe

import (
	"context"
	"log/slog"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/watchheartbeat"
	"google.golang.org/grpc/metadata"
)

// Class is the class of a received watch frame.
type Class int

const (
	// Resource is a created, updated, or deleted resource event.
	Resource Class = iota
	// Heartbeat is a liveness frame with no resource.
	Heartbeat
	// Unknown is any other event type, including EVENT_TYPE_UNSPECIFIED and
	// values this control plane does not know.
	Unknown
)

// OptIn returns ctx with the heartbeat opt-in metadata entry
// x-hypershell-watch-heartbeat: 1 added to its outgoing metadata (CTRL-WHB-02,
// CTRL-WHB-06). It appends, so other outgoing metadata stays as it is, and the
// per-RPC bearer token of the connection is still sent. An API server that does
// not know the entry ignores it.
func OptIn(ctx context.Context) context.Context {
	return metadata.AppendToOutgoingContext(ctx, watchheartbeat.MetadataKey, watchheartbeat.MetadataValue)
}

// Classify returns the class of a frame's event type.
func Classify(t pb.EventType) Class {
	switch t {
	case pb.EventType_EVENT_TYPE_CREATED, pb.EventType_EVENT_TYPE_UPDATED, pb.EventType_EVENT_TYPE_DELETED:
		return Resource
	case pb.EventType_EVENT_TYPE_HEARTBEAT:
		return Heartbeat
	default:
		return Unknown
	}
}

// Admit reports whether a received frame is a resource event that the consumer
// should dispatch. The caller resets its idle watchdog for every frame before it
// calls Admit, because any frame shows that the stream is alive.
//
//   - A heartbeat returns false and is logged at DEBUG (CTRL-WHB-07).
//   - An unknown event type returns false and is logged at WARN with the
//     watched kind, the numeric type, and the resource id (CTRL-WHB-08).
//
// A nil logger uses slog.Default().
func Admit(ctx context.Context, logger *slog.Logger, kind string, t pb.EventType, resourceID string) bool {
	if logger == nil {
		logger = slog.Default()
	}
	switch Classify(t) {
	case Resource:
		return true
	case Heartbeat:
		logger.DebugContext(ctx, "Watch stream heartbeat received", "kind", kind)
		return false
	default:
		logger.WarnContext(ctx, "Skipping watch frame with an unknown event type", "kind", kind, "type", int32(t), "resource_id", resourceID)
		return false
	}
}
