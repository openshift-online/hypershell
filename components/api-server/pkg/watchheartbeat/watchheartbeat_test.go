package watchheartbeat

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

// frame stands in for a watch response message.
type frame struct {
	heartbeat bool
	id        string
}

// fakeStream records sent frames. Only Context and Send are used.
type fakeStream struct {
	grpc.ServerStream
	ctx     context.Context
	mu      sync.Mutex
	frames  []frame
	sendErr error
}

func (f *fakeStream) Context() context.Context { return f.ctx }

func (f *fakeStream) Send(m *frame) error {
	if f.sendErr != nil {
		return f.sendErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.frames = append(f.frames, *m)
	return nil
}

func (f *fakeStream) sent() []frame {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]frame(nil), f.frames...)
}

func optedIn() context.Context {
	return metadata.NewIncomingContext(context.Background(), metadata.Pairs(MetadataKey, MetadataValue))
}

func newHeartbeatFrame() *frame { return &frame{heartbeat: true} }

// runLoop mirrors the Watch* handler loop: one select over the events channel
// and the heartbeat channel, sending from the same goroutine. It returns when
// ctx ends or a send fails.
func runLoop(ctx context.Context, hb *Stream[frame], events <-chan string) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case id := <-events:
			if err := hb.Send(&frame{id: id}); err != nil {
				return err
			}
		case <-hb.C():
			if err := hb.SendHeartbeat(); err != nil {
				return err
			}
		}
	}
}

func TestParseInterval(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    time.Duration
		wantErr bool
	}{
		// Verifies: CTRL-WHB-05.01
		{name: "unset keeps the default", raw: "", want: 2 * time.Minute},
		{name: "blank keeps the default", raw: "  ", want: 2 * time.Minute},
		{name: "positive value", raw: "90s", want: 90 * time.Second},
		// Verifies: CTRL-WHB-05.02
		{name: "zero turns heartbeats off", raw: "0", want: 0},
		{name: "zero with unit turns heartbeats off", raw: "0s", want: 0},
		// Verifies: CTRL-WHB-05.03
		{name: "negative value", raw: "-30s", wantErr: true},
		{name: "not a duration", raw: "often", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _, err := parseInterval(tt.raw)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("parseInterval(%q) = %v, want an error", tt.raw, got)
				}
				if !strings.Contains(err.Error(), EnvInterval) || !strings.Contains(err.Error(), tt.raw) {
					t.Fatalf("error %q must name %s and the rejected value %q", err, EnvInterval, tt.raw)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseInterval(%q): %v", tt.raw, err)
			}
			if got != tt.want {
				t.Fatalf("parseInterval(%q) = %v, want %v", tt.raw, got, tt.want)
			}
		})
	}
}

// Verifies: CTRL-WHB-05.01, CTRL-WHB-05.03
func TestConfigure(t *testing.T) {
	restore := SetIntervalForTest(time.Second)
	defer restore()

	if err := Configure(func(string) string { return "" }); err != nil {
		t.Fatalf("Configure with no value: %v", err)
	}
	if got := Interval(); got != DefaultInterval {
		t.Fatalf("Interval() = %v after Configure with no value, want %v", got, DefaultInterval)
	}

	if err := Configure(func(name string) string {
		if name == EnvInterval {
			return "45s"
		}
		return ""
	}); err != nil {
		t.Fatalf("Configure 45s: %v", err)
	}
	if got := Interval(); got != 45*time.Second {
		t.Fatalf("Interval() = %v, want 45s", got)
	}

	if err := Configure(func(string) string { return "-1m" }); err == nil {
		t.Fatal("Configure must reject a negative interval")
	}
	if got := Interval(); got != 45*time.Second {
		t.Fatalf("a rejected value must not change the interval, got %v", got)
	}
}

func TestRequested(t *testing.T) {
	tests := []struct {
		name string
		ctx  context.Context
		want bool
	}{
		{name: "no metadata", ctx: context.Background(), want: false},
		{name: "other metadata only", ctx: metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer x")), want: false},
		{name: "opt-in", ctx: optedIn(), want: true},
		{name: "other value", ctx: metadata.NewIncomingContext(context.Background(), metadata.Pairs(MetadataKey, "true")), want: false},
		{name: "empty value", ctx: metadata.NewIncomingContext(context.Background(), metadata.Pairs(MetadataKey, "")), want: false},
		{name: "repeated entry", ctx: metadata.NewIncomingContext(context.Background(), metadata.Pairs(MetadataKey, "1", MetadataKey, "0")), want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Requested(tt.ctx); got != tt.want {
				t.Fatalf("Requested() = %v, want %v", got, tt.want)
			}
		})
	}
}

// Verifies: CTRL-WHB-02.02, CTRL-WHB-05.02
func TestWrapDisabled(t *testing.T) {
	t.Run("stream without the opt-in", func(t *testing.T) {
		defer SetIntervalForTest(time.Millisecond)()
		hb := Wrap[frame](&fakeStream{ctx: context.Background()}, newHeartbeatFrame)
		defer hb.Stop()
		if hb.Enabled() || hb.C() != nil {
			t.Fatal("a stream without the opt-in must not send heartbeats")
		}
	})
	t.Run("interval zero", func(t *testing.T) {
		defer SetIntervalForTest(0)()
		hb := Wrap[frame](&fakeStream{ctx: optedIn()}, newHeartbeatFrame)
		defer hb.Stop()
		if hb.Enabled() || hb.C() != nil {
			t.Fatal("interval 0 must turn heartbeats off on an opted-in stream")
		}
	})
}

// A stream without the opt-in sends only resource events, even when quiet for
// many intervals.
// Verifies: CTRL-WHB-02.02
func TestStreamWithoutOptInSendsNoHeartbeats(t *testing.T) {
	defer SetIntervalForTest(5 * time.Millisecond)()
	fs := &fakeStream{ctx: context.Background()}
	hb := Wrap[frame](fs, newHeartbeatFrame)
	defer hb.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	events := make(chan string, 1)
	events <- "e1"
	if err := runLoop(ctx, hb, events); err != nil {
		t.Fatalf("loop: %v", err)
	}
	got := fs.sent()
	if len(got) != 1 || got[0].heartbeat || got[0].id != "e1" {
		t.Fatalf("frames = %+v, want only the resource event e1", got)
	}
}

// Verifies: CTRL-WHB-02.01, CTRL-WHB-03.01, CTRL-WHB-01.01
func TestQuietStreamReceivesHeartbeats(t *testing.T) {
	const interval = 20 * time.Millisecond
	defer SetIntervalForTest(interval)()
	fs := &fakeStream{ctx: optedIn()}
	hb := Wrap[frame](fs, newHeartbeatFrame)
	defer hb.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 20*interval)
	defer cancel()
	if err := runLoop(ctx, hb, nil); err != nil {
		t.Fatalf("loop: %v", err)
	}
	got := fs.sent()
	// About 20 periods of 18ms to 22ms; allow generously for scheduler delay.
	if len(got) < 4 {
		t.Fatalf("got %d heartbeat frames in 20 intervals, want several", len(got))
	}
	for i, f := range got {
		if !f.heartbeat || f.id != "" {
			t.Fatalf("frame %d = %+v, want a heartbeat frame with no resource id", i, f)
		}
	}
}

// Every jittered period stays within 10% of the interval.
// Verifies: CTRL-WHB-03.01
func TestJitterBounds(t *testing.T) {
	const d = 2 * time.Minute
	low, high := d-d/10, d+d/10
	seen := map[time.Duration]bool{}
	for range 10000 {
		got := jittered(d)
		if got < low || got > high {
			t.Fatalf("jittered(%v) = %v, want within [%v, %v]", d, got, low, high)
		}
		seen[got] = true
	}
	if len(seen) < 100 {
		t.Fatalf("jittered returned only %d distinct periods; periods must vary", len(seen))
	}
}

// Events sent more often than the interval keep the stream free of heartbeats
// and arrive in order.
// Verifies: CTRL-WHB-03.02
func TestEventsRestartTheHeartbeatTimer(t *testing.T) {
	// The events span two intervals, so without the restart a heartbeat would
	// be due. Each gap is 15ms against a shortest period of 270ms, which leaves
	// a wide margin for scheduler delay on a loaded CI runner.
	const interval = 300 * time.Millisecond
	defer SetIntervalForTest(interval)()
	fs := &fakeStream{ctx: optedIn()}
	hb := Wrap[frame](fs, newHeartbeatFrame)
	defer hb.Stop()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := make(chan string)
	done := make(chan error, 1)
	go func() { done <- runLoop(ctx, hb, events) }()

	var want []string
	for i := range 40 {
		want = append(want, fmt.Sprintf("e%d", i+1))
	}
	for _, id := range want {
		time.Sleep(interval / 20)
		events <- id
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("loop: %v", err)
	}
	got := fs.sent()
	if len(got) != len(want) {
		t.Fatalf("frames = %+v, want exactly the %d events and no heartbeat", got, len(want))
	}
	for i, f := range got {
		if f.heartbeat || f.id != want[i] {
			t.Fatalf("frame %d = %+v, want event %s", i, f, want[i])
		}
	}
}

// A quiet period between two events carries heartbeats, and the events keep
// their order.
// Verifies: CTRL-WHB-03.03
func TestHeartbeatsBetweenEventsKeepOrder(t *testing.T) {
	const interval = 15 * time.Millisecond
	defer SetIntervalForTest(interval)()
	fs := &fakeStream{ctx: optedIn()}
	hb := Wrap[frame](fs, newHeartbeatFrame)
	defer hb.Stop()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := make(chan string)
	done := make(chan error, 1)
	go func() { done <- runLoop(ctx, hb, events) }()

	events <- "E1"
	time.Sleep(5 * interval)
	events <- "E2"
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("loop: %v", err)
	}
	got := fs.sent()
	if len(got) < 3 || got[0].id != "E1" || got[len(got)-1].id != "E2" {
		t.Fatalf("frames = %+v, want E1, heartbeats, then E2", got)
	}
	for _, f := range got[1 : len(got)-1] {
		if !f.heartbeat {
			t.Fatalf("frames = %+v, want only heartbeats between E1 and E2", got)
		}
	}
}

// Replay sends through the wrapper count as frames too: a replay that runs
// longer than the interval sends no heartbeat in between.
// Verifies: CTRL-WHB-03
func TestReplaySendsRestartTheTimer(t *testing.T) {
	// The replay spans two intervals; each gap is 40ms against a shortest
	// period of 180ms.
	const interval = 200 * time.Millisecond
	defer SetIntervalForTest(interval)()
	fs := &fakeStream{ctx: optedIn()}
	hb := Wrap[frame](fs, newHeartbeatFrame)
	defer hb.Stop()

	var stream grpc.ServerStreamingServer[frame] = hb
	for i := range 10 {
		id := fmt.Sprintf("r%d", i+1)
		time.Sleep(interval / 5)
		if err := stream.Send(&frame{id: id}); err != nil {
			t.Fatalf("replay send: %v", err)
		}
	}
	select {
	case <-hb.C():
		t.Fatal("the timer fired although each replay send restarted it")
	default:
	}
}

// Verifies: CTRL-WHB-03.04
func TestFailedHeartbeatSendEndsTheStream(t *testing.T) {
	defer SetIntervalForTest(5 * time.Millisecond)()
	sendErr := errors.New("transport is closing")
	fs := &fakeStream{ctx: optedIn(), sendErr: sendErr}
	hb := Wrap[frame](fs, newHeartbeatFrame)
	defer hb.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := runLoop(ctx, hb, nil)
	if !errors.Is(err, sendErr) {
		t.Fatalf("loop error = %v, want the heartbeat send error", err)
	}
	if ctx.Err() != nil {
		t.Fatal("the loop must end on the failed heartbeat send, not on the test deadline")
	}
}

// blockingStream blocks the first event send until release is closed, like a
// stream loop stuck on a slow client.
type blockingStream struct {
	fakeStream
	release chan struct{}
	once    sync.Once
}

func (b *blockingStream) Send(m *frame) error {
	if !m.heartbeat {
		b.once.Do(func() { <-b.release })
	}
	return b.fakeStream.Send(m)
}

// While the stream loop is blocked, the heartbeat timer fires but no heartbeat
// goes out, because heartbeats are sent from that same loop; the client sees
// silence. After the blocked send completes, the timer restarts.
// Verifies: CTRL-WHB-04.02
func TestBlockedLoopSendsNoHeartbeats(t *testing.T) {
	t.Cleanup(SetIntervalForTest(20 * time.Millisecond))
	stream := &blockingStream{fakeStream: fakeStream{ctx: optedIn()}, release: make(chan struct{})}
	hb := Wrap[frame](stream, newHeartbeatFrame)
	defer hb.Stop()
	ctx, cancel := context.WithCancel(context.Background())
	events := make(chan string, 1)
	done := make(chan error, 1)
	go func() { done <- runLoop(ctx, hb, events) }()

	events <- "e1"
	// Ten heartbeat intervals pass while the loop is blocked on e1.
	time.Sleep(200 * time.Millisecond)
	if got := stream.sent(); len(got) != 0 {
		t.Fatalf("frames sent while the loop was blocked = %v, want none", got)
	}
	close(stream.release)
	deadline := time.Now().Add(5 * time.Second)
	for len(stream.sent()) < 2 {
		if time.Now().After(deadline) {
			t.Fatal("no heartbeat after the loop was released")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	got := stream.sent()
	if got[0].id != "e1" || got[0].heartbeat || !got[1].heartbeat {
		t.Fatalf("frames = %v, want e1 first and then heartbeats", got)
	}
}
