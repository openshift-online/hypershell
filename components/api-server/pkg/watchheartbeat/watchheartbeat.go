// Package watchheartbeat sends server heartbeat frames on the gRPC watch
// streams (specs/platform/watch-stream-heartbeats.spec.md, CTRL-WHB).
//
// A client asks for heartbeats with the request metadata entry
// x-hypershell-watch-heartbeat: 1 (CTRL-WHB-02). On such a stream the API server
// sends a heartbeat frame when it has sent no frame for one jittered heartbeat
// period (CTRL-WHB-03). The frame is sent from the stream's own loop and costs
// no database, event broker, or scope work (CTRL-WHB-04). The interval comes
// from HYPERSHELL_WATCH_HEARTBEAT_INTERVAL (CTRL-WHB-05).
package watchheartbeat

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"math/big"
	"strings"
	"sync/atomic"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

const (
	// MetadataKey is the request metadata entry a client sends to ask for
	// heartbeat frames (CTRL-WHB-02). gRPC metadata keys are lower case.
	MetadataKey = "x-hypershell-watch-heartbeat"
	// MetadataValue is the only value of MetadataKey that opts in.
	MetadataValue = "1"

	// EnvInterval names the heartbeat interval setting (CTRL-WHB-05).
	EnvInterval = "HYPERSHELL_WATCH_HEARTBEAT_INTERVAL"
	// DefaultInterval is the heartbeat interval when EnvInterval is not set.
	DefaultInterval = 2 * time.Minute

	// jitterFraction is the largest share of the interval a period moves in
	// either direction, so streams opened together do not beat together.
	jitterFraction = 0.10
)

// interval holds the configured heartbeat interval in nanoseconds. Zero turns
// heartbeats off. It starts at DefaultInterval so a server that never calls
// Configure (for example an integration test) still sends heartbeats.
var interval atomic.Int64

func init() {
	interval.Store(int64(DefaultInterval))
}

// Configure reads EnvInterval through getenv and installs the interval. An
// unset value keeps DefaultInterval. A negative value, or a value that is not a
// Go duration, is an error that names the setting and the rejected value, so
// the server does not start with an interval it did not ask for (CTRL-WHB-05).
func Configure(getenv func(string) string) error {
	d, source, err := parseInterval(getenv(EnvInterval))
	if err != nil {
		return err
	}
	interval.Store(int64(d))
	slog.Info("Watch stream heartbeat interval", "interval", d.String(), "enabled", d > 0, "source", source)
	return nil
}

func parseInterval(raw string) (time.Duration, string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DefaultInterval, "default", nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, "", fmt.Errorf("%s must be a Go duration that is 0 or positive, such as 2m, got %q", EnvInterval, raw)
	}
	if d < 0 {
		return 0, "", fmt.Errorf("%s must be 0 or positive, got %q", EnvInterval, raw)
	}
	return d, EnvInterval, nil
}

// Interval returns the heartbeat interval in use. Zero means heartbeats are off.
func Interval() time.Duration {
	return time.Duration(interval.Load())
}

// SetIntervalForTest installs d as the heartbeat interval and returns a
// function that restores the previous one.
func SetIntervalForTest(d time.Duration) func() {
	previous := interval.Swap(int64(d))
	return func() { interval.Store(previous) }
}

// Requested reports whether the incoming metadata of a stream asks for
// heartbeat frames: MetadataKey must carry exactly the value MetadataValue.
// The entry has no other effect on the stream (CTRL-WHB-02).
func Requested(ctx context.Context) bool {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return false
	}
	values := md.Get(MetadataKey)
	return len(values) == 1 && values[0] == MetadataValue
}

// Stream wraps a server watch stream. Every frame sent through Send restarts
// the heartbeat timer, so a stream that sends events more often than the
// interval carries no heartbeat (CTRL-WHB-03). It satisfies
// grpc.ServerStreamingServer[T], so a handler can replace its stream with it and
// send replay and live events exactly as before.
//
// A Stream is used by one goroutine: the handler's stream loop. gRPC does not
// allow concurrent Send calls on one stream either.
type Stream[T any] struct {
	grpc.ServerStreamingServer[T]

	interval  time.Duration
	timer     *time.Timer
	heartbeat func() *T
}

// Wrap returns stream with heartbeat support. newHeartbeat builds the stream's
// heartbeat frame: its own response message with type EVENT_TYPE_HEARTBEAT, an
// empty resource_id, and no resource (CTRL-WHB-01). Heartbeats are on only when
// the client asked for them and the interval is positive; otherwise C returns a
// nil channel, which never fires in a select. The timer starts now, when the
// stream opens. The caller must call Stop when the stream ends.
func Wrap[T any](stream grpc.ServerStreamingServer[T], newHeartbeat func() *T) *Stream[T] {
	s := &Stream[T]{ServerStreamingServer: stream, heartbeat: newHeartbeat}
	if d := Interval(); d > 0 && Requested(stream.Context()) {
		s.interval = d
		s.timer = time.NewTimer(jittered(d))
	}
	return s
}

// Enabled reports whether the stream sends heartbeat frames.
func (s *Stream[T]) Enabled() bool { return s.timer != nil }

// C returns the channel that fires when a heartbeat is due. It is nil when
// heartbeats are off.
func (s *Stream[T]) C() <-chan time.Time {
	if s.timer == nil {
		return nil
	}
	return s.timer.C
}

// Send sends m on the stream and, when the send succeeds, restarts the
// heartbeat timer.
func (s *Stream[T]) Send(m *T) error {
	if err := s.ServerStreamingServer.Send(m); err != nil {
		return err
	}
	s.restart()
	return nil
}

// SendHeartbeat sends one heartbeat frame. It does no resource work. A failed
// send returns the error so the handler ends the stream, as it does for a
// failed event send (CTRL-WHB-03).
func (s *Stream[T]) SendHeartbeat() error {
	if err := s.Send(s.heartbeat()); err != nil {
		return fmt.Errorf("send watch heartbeat: %w", err)
	}
	return nil
}

// Stop releases the heartbeat timer.
func (s *Stream[T]) Stop() {
	if s.timer != nil {
		s.timer.Stop()
	}
}

// restart arms the timer for a new jittered period. Since Go 1.23, Reset also
// discards a tick that fired and was not yet received, so a heartbeat is never
// sent right after an event.
func (s *Stream[T]) restart() {
	if s.timer != nil {
		s.timer.Reset(jittered(s.interval))
	}
}

// jittered returns d moved by a random amount of up to jitterFraction of d in
// either direction, chosen again for each period. It uses crypto/rand, the only
// random source the repository allows (SEC-STD-05).
func jittered(d time.Duration) time.Duration {
	spread := int64(float64(d) * jitterFraction)
	if spread <= 0 {
		return d
	}
	n, err := rand.Int(rand.Reader, big.NewInt(2*spread+1))
	if err != nil {
		// crypto/rand does not fail on supported platforms. Without a random
		// value the period is simply not jittered; the heartbeat still goes out.
		return d
	}
	return d + time.Duration(n.Int64()-spread)
}
