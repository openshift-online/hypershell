package watchframe

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/watchheartbeat"
	"google.golang.org/grpc/metadata"
)

// OptIn adds the heartbeat entry and keeps the metadata that was already there.
// Verifies: CTRL-WHB-06.01
func TestOptInKeepsOtherMetadata(t *testing.T) {
	ctx := metadata.AppendToOutgoingContext(context.Background(), "x-other", "kept")
	md, _ := metadata.FromOutgoingContext(OptIn(ctx))
	if got := md.Get(watchheartbeat.MetadataKey); !slices.Equal(got, []string{watchheartbeat.MetadataValue}) {
		t.Fatalf("%s = %v, want [%s]", watchheartbeat.MetadataKey, got, watchheartbeat.MetadataValue)
	}
	if got := md.Get("x-other"); !slices.Equal(got, []string{"kept"}) {
		t.Fatalf("x-other = %v, want [kept]", got)
	}
}

// Verifies: CTRL-WHB-07.01, CTRL-WHB-08.01, CTRL-WHB-08.02
func TestClassify(t *testing.T) {
	cases := map[pb.EventType]Class{
		pb.EventType_EVENT_TYPE_CREATED:     Resource,
		pb.EventType_EVENT_TYPE_UPDATED:     Resource,
		pb.EventType_EVENT_TYPE_DELETED:     Resource,
		pb.EventType_EVENT_TYPE_HEARTBEAT:   Heartbeat,
		pb.EventType_EVENT_TYPE_UNSPECIFIED: Unknown,
		pb.EventType(9):                     Unknown,
	}
	for in, want := range cases {
		if got := Classify(in); got != want {
			t.Errorf("Classify(%v) = %v, want %v", in, got, want)
		}
	}
}

// Admit lets resource frames through, logs a heartbeat at DEBUG only, and logs
// an unknown frame at WARN with the kind, the numeric type, and the resource id.
// Verifies: CTRL-WHB-07.01, CTRL-WHB-08.01
func TestAdmit(t *testing.T) {
	cases := []struct {
		name      string
		in        pb.EventType
		want      bool
		wantLevel string
		wantParts []string
	}{
		{"created", pb.EventType_EVENT_TYPE_CREATED, true, "", nil},
		{"updated", pb.EventType_EVENT_TYPE_UPDATED, true, "", nil},
		{"deleted", pb.EventType_EVENT_TYPE_DELETED, true, "", nil},
		{"heartbeat", pb.EventType_EVENT_TYPE_HEARTBEAT, false, "level=DEBUG", []string{"kind=Gateway"}},
		{"unspecified", pb.EventType_EVENT_TYPE_UNSPECIFIED, false, "level=WARN", []string{"kind=Gateway", "type=0", "resource_id=id-1"}},
		{"unknown", pb.EventType(9), false, "level=WARN", []string{"kind=Gateway", "type=9", "resource_id=id-1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
			if got := Admit(context.Background(), logger, "Gateway", tc.in, "id-1"); got != tc.want {
				t.Fatalf("Admit(%v) = %v, want %v", tc.in, got, tc.want)
			}
			out := strings.TrimSpace(buf.String())
			if tc.wantLevel == "" {
				if out != "" {
					t.Fatalf("a resource frame logged %q", out)
				}
				return
			}
			if strings.Count(out, "\n") != 0 || !strings.Contains(out, tc.wantLevel) {
				t.Fatalf("log = %q, want one %s record", out, tc.wantLevel)
			}
			for _, part := range tc.wantParts {
				if !strings.Contains(out, part) {
					t.Fatalf("log = %q, want it to contain %q", out, part)
				}
			}
		})
	}
}

// A nil logger falls back to the default logger instead of failing.
func TestAdmitNilLogger(t *testing.T) {
	if Admit(context.Background(), nil, "Gateway", pb.EventType(9), "id-1") {
		t.Fatal("an unknown frame was admitted")
	}
}
