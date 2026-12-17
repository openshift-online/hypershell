package apps

import (
	"context"
	"strings"
	"testing"
)

// Verifies: OSG-SVCX-07
// A route whose names the API would reject is dropped at discovery, so one
// malformed service never makes the API refuse the gateway's whole inventory.
func TestReportableNamesMatchTheAPIBounds(t *testing.T) {
	for _, tc := range []struct {
		name  string
		names []string
		want  bool
	}{
		{"plain names", []string{"default", "example", "web-demo"}, true},
		{"empty service name", []string{"default", "example", ""}, true},
		{"longest accepted name", []string{strings.Repeat("a", 253)}, true},
		{"name over the bound", []string{"default", strings.Repeat("a", 254), "web"}, false},
		{"control character", []string{"default", "example", "web\ndemo"}, false},
		{"invalid UTF-8", []string{"default", "\xff", "web"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := reportableNames(tc.names...); got != tc.want {
				t.Fatalf("reportableNames(%q) = %v, want %v", tc.names, got, tc.want)
			}
		})
	}
}

// Verifies: OSG-SVCX-07
// A dropped route is logged at most once per gateway per interval, so a
// malformed declaration is visible to operators without flooding the log.
func TestUnreportableRouteLogIsRateLimitedPerGateway(t *testing.T) {
	c := &controller{}
	ctx := context.Background()
	c.logUnreportable(ctx, "gw-a", "default", strings.Repeat("s", 300))
	first := c.unreportableLogged["gw-a"]
	if first.IsZero() {
		t.Fatal("first drop on gw-a was not logged")
	}
	c.logUnreportable(ctx, "gw-a", "default", "example")
	if got := c.unreportableLogged["gw-a"]; !got.Equal(first) {
		t.Fatalf("second drop within the interval logged again at %v", got)
	}
	c.logUnreportable(ctx, "gw-b", "default", "example")
	if c.unreportableLogged["gw-b"].IsZero() {
		t.Fatal("drop on a different gateway was suppressed")
	}
	c.unreportableLogged["gw-a"] = first.Add(-unreportableLogInterval)
	c.logUnreportable(ctx, "gw-a", "default", "example")
	if got := c.unreportableLogged["gw-a"]; !got.After(first) {
		t.Fatal("drop after the interval was not logged")
	}
}

func TestLogSafeNameQuotesAndTruncates(t *testing.T) {
	if got := logSafeName("web\ndemo"); got != `"web\ndemo"` {
		t.Fatalf("logSafeName quoted = %s", got)
	}
	if got := logSafeName(strings.Repeat("a", 300)); len(got) != 66 {
		t.Fatalf("logSafeName length = %d, want 66", len(got))
	}
}
