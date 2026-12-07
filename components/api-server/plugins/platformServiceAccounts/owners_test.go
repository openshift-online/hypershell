package platformServiceAccounts

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/openshift-online/hypershell/components/api-server/pkg/directory"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
)

// Verifies: PLAT-PSA-22.01, PLAT-PSA-22.02
func TestAddOwnerByUsernameCreatesTheUserAndIsIdempotent(t *testing.T) {
	f := newFixture()
	f.directory.users = []directory.User{{Username: "Dana", Name: "Dana Scully", Email: "dana@example.com", Subject: "sub-dana"}}
	account := f.create(t, "lee", "fleet-bot").Account

	owner, added, problem := f.service.AddOwnerByUsername(context.Background(), "root", account.ID, " dana ")
	if problem != nil || !added {
		t.Fatalf("AddOwnerByUsername() = %#v, %v, %#v", owner, added, problem)
	}
	if owner.Username != "dana" || owner.Name == nil || *owner.Name != "Dana Scully" || owner.Email == nil || *owner.Email != "dana@example.com" {
		t.Fatalf("owner = %#v, want the directory details of dana", owner)
	}
	again, added, problem := f.service.AddOwnerByUsername(context.Background(), "root", account.ID, "dana")
	if problem != nil || added || again.UserID != owner.UserID || !again.CreatedAt.Equal(owner.CreatedAt) {
		t.Fatalf("second AddOwnerByUsername() = %#v, %v, %#v, want the unchanged owner", again, added, problem)
	}
}

// Verifies: PLAT-PSA-22.03, PLAT-PSA-22.04
func TestAddOwnerByUsernameRejectsBeforeAnyWrite(t *testing.T) {
	f := newFixture()
	f.directory.users = []directory.User{{Username: "dana"}}
	account := f.create(t, "dana", "fleet-bot").Account
	other := f.create(t, "dana", "ci-bot").Account
	otherUsername := f.users.record(*other.UserID).Username
	upserts := f.users.upserts

	for _, username := range []string{otherUsername, strings.ToUpper(otherUsername), "service-account-hs-psa-unknown"} {
		_, _, problem := f.service.AddOwnerByUsername(context.Background(), "dana", account.ID, username)
		wantProblem(t, problem, http.StatusBadRequest, "invalid_request")
	}
	if f.directory.resolves != 0 {
		t.Fatalf("an account username was looked up in the directory %d times", f.directory.resolves)
	}
	_, _, problem := f.service.AddOwnerByUsername(context.Background(), "dana", account.ID, "ghost")
	wantProblem(t, problem, http.StatusNotFound, "user_not_found")
	_, _, problem = f.service.AddOwnerByUsername(context.Background(), "dana", account.ID, "  ")
	wantProblem(t, problem, http.StatusBadRequest, "invalid_request")
	if f.users.upserts != upserts {
		t.Fatalf("a rejected request wrote %d user records", f.users.upserts-upserts)
	}
	if owners, _ := f.dao.Owners(context.Background(), account.ID); len(owners) != 1 {
		t.Fatalf("owners = %#v, want only the creator", owners)
	}

	f.directory.err = errors.New("projection down")
	_, _, problem = f.service.AddOwnerByUsername(context.Background(), "dana", account.ID, "dana")
	wantProblem(t, problem, http.StatusServiceUnavailable, "directory_unavailable")
}

// Verifies: PLAT-PSA-21.02, PLAT-PSA-21.03, PLAT-PSA-21.04
func TestOwnerDirectorySearchUsesTheManageOwnersRule(t *testing.T) {
	f := newFixture()
	f.directory.users = []directory.User{{Username: "dana"}, {Username: "dale"}, {Username: "lee"}}
	account := f.create(t, "dana", "fleet-bot").Account

	for _, caller := range []string{"dana", "root"} {
		candidates, problem := f.service.SearchOwnerDirectory(context.Background(), caller, account.ID, "da")
		if problem != nil || len(candidates) != 2 {
			t.Fatalf("%s SearchOwnerDirectory() = %#v, %#v", caller, candidates, problem)
		}
	}
	_, problem := f.service.SearchOwnerDirectory(context.Background(), "lee", account.ID, "da")
	wantProblem(t, problem, http.StatusNotFound, "not_found")
	_, problem = f.service.SearchOwnerDirectory(context.Background(), *account.UserID, account.ID, "da")
	wantProblem(t, problem, http.StatusForbidden, "service_account_cannot_manage_itself")

	f.directory.err = directory.ErrUnavailable
	_, problem = f.service.SearchOwnerDirectory(context.Background(), "dana", account.ID, "da")
	wantProblem(t, problem, http.StatusServiceUnavailable, "directory_unavailable")
}

// Verifies: PLAT-PSA-20.02
func TestListLoadsTheOwnersOfAPageInOneRead(t *testing.T) {
	f := newFixture()
	first := f.create(t, "dana", "fleet-bot").Account
	f.create(t, "dana", "ci-bot")
	f.create(t, "dana", "deploy-bot")
	if _, problem := f.service.AddOwner(context.Background(), "dana", first.ID, "lee"); problem != nil {
		t.Fatalf("add owner: %v", problem)
	}
	f.dao.ownerQueries = 0
	items, _, problem := f.service.List(context.Background(), "dana", ListOptions{Page: 1, Size: 20})
	if problem != nil || len(items) != 3 {
		t.Fatalf("List() = %d items, %#v", len(items), problem)
	}
	if f.dao.ownerQueries != 1 {
		t.Fatalf("List() read owners %d times, want once for the page", f.dao.ownerQueries)
	}
	for _, item := range items {
		want := 1
		if item.ID == first.ID {
			want = 2
		}
		if len(item.Owners) != want {
			t.Fatalf("%s owners = %#v, want %d", item.Name, item.Owners, want)
		}
	}
}

// Verifies: PLAT-PSA-20.03, PLAT-PSA-20.04
func TestListAndGetResponsesCarryOwnerObjects(t *testing.T) {
	f := newFixture()
	account := f.create(t, "dana", "fleet-bot").Account
	handler := NewHandler(f.service)

	decode := func(recorder *httptest.ResponseRecorder) map[string]any {
		t.Helper()
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d, body %s", recorder.Code, recorder.Body.String())
		}
		var body map[string]any
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return body
	}
	request := httptest.NewRequest(http.MethodGet, "/platform_service_accounts", nil).WithContext(contextFor("root"))
	recorder := httptest.NewRecorder()
	handler.List(recorder, request)
	items := decode(recorder)["items"].([]any)
	owners := items[0].(map[string]any)["owners"].([]any)
	owner := owners[0].(map[string]any)
	for _, key := range []string{"user_id", "username", "name", "email", "created_at"} {
		if _, ok := owner[key]; !ok {
			t.Fatalf("owner object %v has no %q", owner, key)
		}
	}
	if owner["username"] != "dana" || owner["name"] != nil || owner["email"] != nil {
		t.Fatalf("owner object = %v, want dana with null name and email", owner)
	}

	request = mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/platform_service_accounts/"+account.ID, nil).WithContext(contextFor("dana")), map[string]string{"id": account.ID})
	recorder = httptest.NewRecorder()
	handler.Get(recorder, request)
	if got := decode(recorder)["owners"].([]any); len(got) != 1 {
		t.Fatalf("get owners = %v, want one owner", got)
	}
}

func TestAddOwnerByUsernameHandlerStatusAndBody(t *testing.T) {
	f := newFixture()
	f.directory.users = []directory.User{{Username: "lee"}}
	account := f.create(t, "dana", "fleet-bot").Account
	handler := NewHandler(f.service)
	post := func(body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/platform_service_accounts/"+account.ID+"/owners", strings.NewReader(body)).WithContext(contextFor("dana"))
		request = mux.SetURLVars(request, map[string]string{"id": account.ID})
		recorder := httptest.NewRecorder()
		handler.AddOwnerByUsername(recorder, request)
		return recorder
	}
	if recorder := post(`{"username":"lee"}`); recorder.Code != http.StatusCreated {
		t.Fatalf("first add status = %d, body %s", recorder.Code, recorder.Body.String())
	}
	if recorder := post(`{"username":"lee"}`); recorder.Code != http.StatusOK {
		t.Fatalf("second add status = %d, body %s", recorder.Code, recorder.Body.String())
	}
	for _, body := range []string{`{}`, `{"username":""}`, `{"username":"lee","user_id":"x"}`, `not json`} {
		if recorder := post(body); recorder.Code != http.StatusBadRequest {
			t.Fatalf("body %s status = %d, want 400", body, recorder.Code)
		}
	}
}

func contextFor(userID string) context.Context {
	return context.WithValue(context.Background(), rbac.ContextUserIDKey, userID)
}
