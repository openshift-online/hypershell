package repositories

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
)

// vfListIDs returns the ids of a RepositoryList response.
func vfListIDs(t *testing.T, raw []byte) map[string]bool {
	t.Helper()
	var list struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatalf("list response is not a RepositoryList: %v", err)
	}
	out := map[string]bool{}
	for _, item := range list.Items {
		out[item.ID] = true
	}
	return out
}

// A Pending registration is hidden from another gateway:creator: not in the
// list, and a get returns the 404 body of an unknown id. A platform:admin
// lists and gets it.
// Verifies: PLAT-DATA-41.07
func TestVisibilityHiddenFromOtherUsers(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid())
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")

	list := f.do(t, "list", "user-b", "", "")
	if list.Code != http.StatusOK {
		t.Fatalf("list by user-b = %d, want 200", list.Code)
	}
	if vfListIDs(t, list.Body.Bytes())[r1.ID] {
		t.Fatal("the list response to user-b contains R1")
	}

	hidden := f.do(t, "get", "user-b", r1.ID, "")
	if hidden.Code != http.StatusNotFound {
		t.Fatalf("get of R1 by user-b = %d, want 404", hidden.Code)
	}
	const unknownID = "00000000000000000000000000"
	unknown := f.do(t, "get", "user-b", unknownID, "")
	if unknown.Code != http.StatusNotFound {
		t.Fatalf("get of an unknown id = %d, want 404", unknown.Code)
	}
	// The bodies differ only in the id that the caller sent.
	if got, want := strings.ReplaceAll(hidden.Body.String(), r1.ID, "<id>"), strings.ReplaceAll(unknown.Body.String(), unknownID, "<id>"); got != want {
		t.Fatalf("hidden 404 body = %s, want the unknown-id body %s", got, want)
	}
	for _, leak := range []string{"user-a", r1.Url, r1.Challenge} {
		if strings.Contains(hidden.Body.String(), leak) {
			t.Fatalf("the 404 body carries %q", leak)
		}
	}

	if rec := f.do(t, "get", "user-p", r1.ID, ""); rec.Code != http.StatusOK {
		t.Fatalf("get of R1 by the platform:admin = %d, want 200", rec.Code)
	}
	if rec := f.do(t, "list", "user-p", "", ""); !vfListIDs(t, rec.Body.Bytes())[r1.ID] {
		t.Fatal("the list response to the platform:admin does not contain R1")
	}
}

// The registrant, who is not an owner, and an owner both list and get a
// Verified registration, and neither lists a registration it does not own.
// (The gateway:creator gate of list and get is in pkg/rbac.)
// Verifies: PLAT-DATA-41.08
func TestVisibilityOwnersAndRegistrant(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("user-c", "maint-1"))
	r1 := f.vfVerified(t, "https://github.com/acme/app", "user-a", "123", "456", "user-c", "maint-1")
	other := f.vfVerified(t, "https://github.com/acme/other", "user-x", "124", "456", "maint-2")

	for _, user := range []string{"user-a", "user-c"} {
		if rec := f.do(t, "get", user, r1.ID, ""); rec.Code != http.StatusOK {
			t.Fatalf("get of R1 by %s = %d, want 200", user, rec.Code)
		}
		ids := vfListIDs(t, f.do(t, "list", user, "", "").Body.Bytes())
		if !ids[r1.ID] {
			t.Fatalf("the list response to %s does not contain R1", user)
		}
		if ids[other.ID] {
			t.Fatalf("the list response to %s contains a registration it does not own", user)
		}
	}
}

// An owner is matched by the exact username: bob does not see a
// registration owned by bobby.
// Verifies: PLAT-DATA-41.09
func TestVisibilityExactOwnerMatch(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("bobby"))
	r1 := f.vfVerified(t, "https://github.com/acme/app", "alice", "123", "456", "bobby")

	if vfListIDs(t, f.do(t, "list", "bob", "", "").Body.Bytes())[r1.ID] {
		t.Fatal("the list response to bob contains R1")
	}
	if rec := f.do(t, "get", "bob", r1.ID, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("get of R1 by bob = %d, want 404", rec.Code)
	}
	if rec := f.do(t, "get", "bobby", r1.ID, ""); rec.Code != http.StatusOK {
		t.Fatalf("get of R1 by bobby = %d, want 200", rec.Code)
	}
}

// A registration with no registrant and no owners is visible only to a
// platform:admin.
// Verifies: PLAT-DATA-41.07
func TestVisibilityNoRegistrantNoOwners(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid())
	r1 := f.vfPending(t, "https://github.com/acme/app", "", "123", "456")

	for _, user := range []string{"user-a", "user-c"} {
		if rec := f.do(t, "get", user, r1.ID, ""); rec.Code != http.StatusNotFound {
			t.Fatalf("get by %s = %d, want 404", user, rec.Code)
		}
	}
	if rec := f.do(t, "get", "user-p", r1.ID, ""); rec.Code != http.StatusOK {
		t.Fatalf("get by the platform:admin = %d, want 200", rec.Code)
	}
}

// The search of a caller without platform:admin is combined with the
// visibility restriction in the query, so it cannot widen it; a caller with
// nothing visible gets an empty list; a platform:admin search is unchanged.
// Verifies: PLAT-DATA-41.10, SEC-RBAC-10
func TestVisibilitySearchIsRestricted(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid())
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")
	f.vfPending(t, "https://github.com/acme/other", "user-x", "124", "456")

	rec := f.do(t, "list", "user-a", "", "search=name+like+%27a-%25%27+or+name+like+%27%25%27")
	if rec.Code != http.StatusOK {
		t.Fatalf("list by user-a = %d, want 200", rec.Code)
	}
	ids := vfListIDs(t, rec.Body.Bytes())
	if len(ids) != 1 || !ids[r1.ID] {
		t.Fatalf("the list response to user-a = %v, want only R1", ids)
	}
	want := "(name like 'a-%' or name like '%') and id in ('" + r1.ID + "')"
	if got := f.searches[len(f.searches)-1]; got != want {
		t.Fatalf("search sent to the list service = %q, want %q", got, want)
	}

	rec = f.do(t, "list", "user-c", "", "")
	if rec.Code != http.StatusOK || len(vfListIDs(t, rec.Body.Bytes())) != 0 {
		t.Fatalf("list by user-c = %d %s, want 200 and no items", rec.Code, rec.Body.String())
	}
	if got := f.searches[len(f.searches)-1]; got != "id in ('')" {
		t.Fatalf("search for a caller with nothing visible = %q", got)
	}

	if rec := f.do(t, "list", "user-p", "", "search=name+like+%27acme%25%27"); rec.Code != http.StatusOK {
		t.Fatalf("list by the platform:admin = %d, want 200", rec.Code)
	}
	if got := f.searches[len(f.searches)-1]; got != "name like 'acme%'" {
		t.Fatalf("platform:admin search = %q, want it unchanged", got)
	}
}

// A search that would close the parentheses of the restriction early, or
// that names a column that is not searchable, is refused on its own with 400
// and reaches no query.
// Verifies: PLAT-DATA-41.10, SEC-RBAC-10
func TestVisibilitySearchValidatedAlone(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid())
	f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")

	for _, search := range []string{
		"search=name+%3D+%27x%27)+or+(name+like+%27%25%27",
		"search=owners+like+%27%25user-b%25%27",
		"search=challenge+like+%27hsrc_%25%27",
	} {
		before := len(f.searches)
		rec := f.do(t, "list", "user-b", "", search)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("list with %s = %d, want 400", search, rec.Code)
		}
		if len(f.searches) != before {
			t.Fatalf("list with %s reached the list service", search)
		}
	}
}

// With authentication off the handler has no access resolver, and every
// caller sees every registration (SEC-RBAC-14).
// Verifies: PLAT-DATA-41.07
func TestVisibilityAuthOff(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid())
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")
	f.handler = NewRepositoryHandler(f.svc, vfGeneric{dao: f.dao, searches: &f.searches}, nil)

	if rec := f.do(t, "get", "", r1.ID, ""); rec.Code != http.StatusOK {
		t.Fatalf("get with auth off = %d, want 200", rec.Code)
	}
	if !vfListIDs(t, f.do(t, "list", "", "", "").Body.Bytes())[r1.ID] {
		t.Fatal("the list with auth off does not contain R1")
	}
}
