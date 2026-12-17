package requiredenvironment

import (
	"bytes"
	"testing"
)

// An API value with control or bidirectional characters is quoted, so the
// line cannot rewrite the terminal; a trust without a name is named by its ID.
// Verifies: PLAT-CITR-26
func TestWriteCITrustQuotesUnsafeNames(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{`{"id":"t1","name":"app-ci","subject":{"environment":"prod"}}`, "CI trust app-ci requires environment \"prod\"\n"},
		{`{"id":"t1","subject":{"environment":"prod"}}`, "CI trust t1 requires environment \"prod\"\n"},
		{`{"id":"t1","name":"a\u001b[2J\u202e","subject":{"environment":"p\u001b"}}`, "CI trust \"a\\x1b[2J\\u202e\" requires environment \"p\\x1b\"\n"},
		{`{"id":"t1","name":"app-ci","subject":{}}`, ""},
	} {
		var out bytes.Buffer
		if err := WriteCITrust(&out, []byte(tc.body)); err != nil {
			t.Fatalf("WriteCITrust(%s): %v", tc.body, err)
		}
		if out.String() != tc.want {
			t.Errorf("WriteCITrust(%s) = %q, want %q", tc.body, out.String(), tc.want)
		}
	}
	if err := WriteCITrust(&bytes.Buffer{}, []byte("not json")); err == nil {
		t.Error("WriteCITrust accepted a body that is not JSON")
	}
}
