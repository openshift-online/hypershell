package platformServiceAccounts

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/openshift-online/hypershell/components/api-server/pkg/directory"
)

// importAccount turns a REST-created account of the fixture into an imported
// one, as the import write path would store it: a repository, no creator, no
// secret, and federated credentials (PLAT-PSA-23, PLAT-PSA-24).
func (f *fixture) importAccount(t *testing.T, owner, name, repositoryID string) *PlatformServiceAccount {
	t.Helper()
	account := f.create(t, owner, name).Account
	stored := f.dao.accounts[account.ID]
	stored.RepositoryID = &repositoryID
	stored.CreatedByUserID = nil
	stored.SecretGeneratedAt = nil
	repository, environment, workflowRef, ref := "openshift-online/hypershell", "fullsend", "openshift-online/hypershell/.github/workflows/fullsend.yml@refs/heads/main", "refs/heads/main"
	protected := true
	if f.dao.federated == nil {
		f.dao.federated = map[string][]FederatedCredential{}
	}
	f.dao.federated[account.ID] = []FederatedCredential{
		{ServiceAccountID: account.ID, Name: "fullsend-main", ProviderName: "github-actions", SubjectRepository: &repository, SubjectEnvironment: &environment, SubjectWorkflowRef: &workflowRef},
		{ServiceAccountID: account.ID, Name: "gitlab-main", ProviderName: "gitlab-cee", SubjectProjectPath: &repository, SubjectRef: &ref, SubjectRefProtected: &protected},
	}
	copied := *stored
	return &copied
}

func serve(handle http.HandlerFunc, method, body, userID string, vars map[string]string) *httptest.ResponseRecorder {
	var request *http.Request
	if body == "" {
		request = httptest.NewRequest(method, "/", nil)
	} else {
		request = httptest.NewRequest(method, "/", strings.NewReader(body))
	}
	request = mux.SetURLVars(request.WithContext(contextFor(userID)), vars)
	recorder := httptest.NewRecorder()
	handle(recorder, request)
	return recorder
}

func wantResponse(t *testing.T, recorder *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if recorder.Code != status || !strings.Contains(recorder.Body.String(), `"code":"`+code+`"`) {
		t.Fatalf("status = %d, body %s, want %d %s", recorder.Code, recorder.Body.String(), status, code)
	}
}

// Verifies: PLAT-PSA-24.01, PLAT-PSA-24.02
func TestRESTWriteNamingFederatedCredentialsIsRefusedBeforeAuthorization(t *testing.T) {
	f := newFixture()
	handler := NewHandler(f.service)
	account := f.create(t, "dana", "fleet-bot").Account
	imported := f.importAccount(t, "dana", "fullsend-hosted", "repo-1")
	before := len(f.provisioner.specs)
	for _, value := range []string{`null`, `[]`, `[{"name":"x","provider":"github-actions","subject":{"repository":"a/b"}}]`, `"anything"`} {
		body := `{"name":"other-bot","federated_credentials":` + value + `}`
		// Create: platform:admin, a creator, and a caller with no role all
		// get the same 403; a body that is otherwise invalid does too.
		for _, userID := range []string{"root", "dana", "nobody"} {
			wantResponse(t, serve(handler.Create, http.MethodPost, body, userID, nil), http.StatusForbidden, "federated_credentials_import_only")
		}
		wantResponse(t, serve(handler.Create, http.MethodPost, `{"name":"","role":"x","federated_credentials":`+value+`}`, "dana", nil), http.StatusForbidden, "federated_credentials_import_only")
		// PATCH: owners, platform:admin, a caller who cannot see the account,
		// and an unknown ID all get 403, never 404 or 409.
		for _, id := range []string{account.ID, imported.ID, "no-such-account"} {
			for _, userID := range []string{"dana", "root", "lee", "nobody"} {
				wantResponse(t, serve(handler.Update, http.MethodPatch, body, userID, map[string]string{"id": id}), http.StatusForbidden, "federated_credentials_import_only")
			}
		}
	}
	if len(f.provisioner.specs) != before {
		t.Fatalf("provisioning calls = %d, want %d: a refused request creates no Keycloak object", len(f.provisioner.specs), before)
	}
	if got := f.dao.accounts[account.ID].Name; got != "fleet-bot" {
		t.Fatalf("name = %q, want the account unchanged", got)
	}
	if exists, _ := f.dao.NameExists(context.Background(), "other-bot", ""); exists {
		t.Fatal("a refused create stored an account")
	}
	// A body without the key still reaches the normal path.
	if recorder := serve(handler.Update, http.MethodPatch, `{"description":"ok"}`, "dana", map[string]string{"id": account.ID}); recorder.Code != http.StatusOK {
		t.Fatalf("PATCH without federated_credentials status = %d, body %s", recorder.Code, recorder.Body.String())
	}
}

// Verifies: PLAT-PSA-23.03
func TestImportedAccountRefusesRESTChangesAfterAuthorization(t *testing.T) {
	f := newFixture()
	f.directory.users = []directory.User{{Username: "lee"}}
	handler := NewHandler(f.service)
	account := f.importAccount(t, "dana", "fullsend-hosted", "repo-1")
	vars := map[string]string{"id": account.ID}
	ownerVars := map[string]string{"id": account.ID, "user_id": "dana"}
	addVars := map[string]string{"id": account.ID, "user_id": "lee"}
	for _, userID := range []string{"dana", "root"} {
		wantResponse(t, serve(handler.Update, http.MethodPatch, `{"name":"renamed"}`, userID, vars), http.StatusConflict, "service_account_managed_by_repository")
		wantResponse(t, serve(handler.Delete, http.MethodDelete, "", userID, vars), http.StatusConflict, "service_account_managed_by_repository")
		wantResponse(t, serve(handler.AddOwner, http.MethodPut, "", userID, addVars), http.StatusConflict, "service_account_managed_by_repository")
		wantResponse(t, serve(handler.AddOwnerByUsername, http.MethodPost, `{"username":"lee"}`, userID, vars), http.StatusConflict, "service_account_managed_by_repository")
		wantResponse(t, serve(handler.RemoveOwner, http.MethodDelete, "", userID, ownerVars), http.StatusConflict, "service_account_managed_by_repository")
		wantResponse(t, serve(handler.RegenerateSecret, http.MethodPost, "", userID, vars), http.StatusConflict, "service_account_federation_only")
	}
	// Authorization comes first: a caller who cannot see the account gets
	// 404, and the account itself gets its usual 403.
	wantResponse(t, serve(handler.Update, http.MethodPatch, `{"name":"renamed"}`, "lee", vars), http.StatusNotFound, "not_found")
	wantResponse(t, serve(handler.RegenerateSecret, http.MethodPost, "", "lee", vars), http.StatusNotFound, "not_found")
	wantResponse(t, serve(handler.Delete, http.MethodDelete, "", *account.UserID, vars), http.StatusForbidden, "service_account_cannot_manage_itself")

	stored := f.dao.accounts[account.ID]
	if stored.Name != "fullsend-hosted" || stored.Status != StatusReady || f.dao.deleted[account.ID] {
		t.Fatalf("account = %#v, want it unchanged", stored)
	}
	if owners, _ := f.dao.Owners(context.Background(), account.ID); len(owners) != 1 || owners[0].UserID != "dana" {
		t.Fatalf("owners = %#v, want only dana", owners)
	}
	if f.provisioner.secrets != 1 || len(f.provisioner.deletedIDs) != 0 {
		t.Fatalf("provisioner secrets = %d, deletes = %v: regenerate and delete must not call Keycloak", f.provisioner.secrets, f.provisioner.deletedIDs)
	}
}

// Get, list, owners, gateways, disable, and enable stay available (PLAT-PSA-23).
func TestImportedAccountStaysReadableAndCanBeDisabled(t *testing.T) {
	f := newFixture()
	handler := NewHandler(f.service)
	account := f.importAccount(t, "dana", "fullsend-hosted", "repo-1")
	f.dao.repositoryURLs = map[string]string{"repo-1": "https://github.com/openshift-online/hypershell"}
	vars := map[string]string{"id": account.ID}
	for _, userID := range []string{"dana", "root"} {
		for name, handle := range map[string]http.HandlerFunc{"get": handler.Get, "list": handler.List, "owners": handler.ListOwners, "gateways": handler.ListGateways} {
			if recorder := serve(handle, http.MethodGet, "", userID, vars); recorder.Code != http.StatusOK {
				t.Fatalf("%s as %s status = %d, body %s", name, userID, recorder.Code, recorder.Body.String())
			}
		}
	}
	recorder := serve(handler.Disable, http.MethodPost, "", "dana", vars)
	if recorder.Code != http.StatusOK || f.provisioner.enabled[account.ID] {
		t.Fatalf("disable status = %d, body %s", recorder.Code, recorder.Body.String())
	}
	var disabled map[string]any
	_ = json.Unmarshal(recorder.Body.Bytes(), &disabled)
	if disabled["repository_id"] != "repo-1" || len(disabled["federated_credentials"].([]any)) != 2 {
		t.Fatalf("disable response = %v, want the imported representation", disabled)
	}
	if recorder := serve(handler.Enable, http.MethodPost, "", "root", vars); recorder.Code != http.StatusOK || !f.provisioner.enabled[account.ID] {
		t.Fatalf("enable status = %d, body %s", recorder.Code, recorder.Body.String())
	}
}

// Verifies: PLAT-PSA-23.01, PLAT-PSA-23.02
func TestRepresentationOfImportedAndRESTAccounts(t *testing.T) {
	f := newFixture()
	handler := NewHandler(f.service)
	rest := f.create(t, "dana", "fleet-bot").Account
	imported := f.importAccount(t, "dana", "fullsend-hosted", "repo-1")
	gone := f.importAccount(t, "dana", "orphan-bot", "repo-gone")
	f.dao.repositoryURLs = map[string]string{"repo-1": "https://github.com/openshift-online/hypershell"}
	get := func(id string) map[string]any {
		recorder := serve(handler.Get, http.MethodGet, "", "dana", map[string]string{"id": id})
		if recorder.Code != http.StatusOK {
			t.Fatalf("get status = %d, body %s", recorder.Code, recorder.Body.String())
		}
		var body map[string]any
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body
	}

	body := get(rest.ID)
	if credentials, ok := body["federated_credentials"].([]any); !ok || len(credentials) != 0 {
		t.Fatalf("REST federated_credentials = %#v, want []", body["federated_credentials"])
	}
	for _, key := range []string{"repository_id", "repository_url"} {
		if value, ok := body[key]; !ok || value != nil {
			t.Fatalf("REST %s = %#v (present %v), want null", key, value, ok)
		}
	}
	if body["created_by_user_id"] != "dana" || body["connection"] == nil {
		t.Fatalf("REST account = %v, want a creator and a connection", body)
	}

	body = get(imported.ID)
	if _, ok := body["connection"]; ok {
		t.Fatalf("imported account has a connection: %v", body)
	}
	if _, ok := body["credential"]; ok {
		t.Fatalf("imported account has a credential: %v", body)
	}
	if value, ok := body["created_by_user_id"]; !ok || value != nil {
		t.Fatalf("imported created_by_user_id = %#v, want null", value)
	}
	if body["repository_id"] != "repo-1" || body["repository_url"] != "https://github.com/openshift-online/hypershell" {
		t.Fatalf("imported repository = %v %v", body["repository_id"], body["repository_url"])
	}
	credentials := body["federated_credentials"].([]any)
	if len(credentials) != 2 {
		t.Fatalf("federated_credentials = %v", credentials)
	}
	first := credentials[0].(map[string]any)
	if first["name"] != "fullsend-main" || first["provider"] != "github-actions" {
		t.Fatalf("first credential = %v", first)
	}
	wantKeys := func(subject map[string]any, keys ...string) {
		t.Helper()
		if len(subject) != len(keys) {
			t.Fatalf("subject = %v, want only %v", subject, keys)
		}
		for _, key := range keys {
			if _, ok := subject[key]; !ok {
				t.Fatalf("subject = %v, want key %s", subject, key)
			}
		}
	}
	wantKeys(first["subject"].(map[string]any), "repository", "environment", "workflow_ref")
	second := credentials[1].(map[string]any)
	wantKeys(second["subject"].(map[string]any), "project_path", "ref", "ref_protected")
	if second["subject"].(map[string]any)["ref_protected"] != true {
		t.Fatalf("second subject = %v", second["subject"])
	}

	body = get(gone.ID)
	if value, ok := body["repository_url"]; !ok || value != nil || body["repository_id"] != "repo-gone" {
		t.Fatalf("deleted repository: repository_id %v, repository_url %#v, want the ID and null", body["repository_id"], value)
	}

	// A list page reads credentials and repository URLs once each, whatever
	// its size.
	f.dao.federationQueries = 0
	recorder := serve(handler.List, http.MethodGet, "", "dana", nil)
	var page struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &page); err != nil || len(page.Items) != 3 {
		t.Fatalf("list = %s (%v)", recorder.Body.String(), err)
	}
	if f.dao.federationQueries != 2 {
		t.Fatalf("federation queries for one page = %d, want 2", f.dao.federationQueries)
	}
	for _, item := range page.Items {
		if _, ok := item["federated_credentials"].([]any); !ok {
			t.Fatalf("list item %v has no federated_credentials array", item)
		}
	}

	// The create response is a REST account representation.
	recorder = serve(handler.Create, http.MethodPost, `{"name":"new-bot"}`, "dana", nil)
	var created map[string]any
	_ = json.Unmarshal(recorder.Body.Bytes(), &created)
	if credentials, ok := created["federated_credentials"].([]any); !ok || len(credentials) != 0 || created["repository_id"] != nil || created["credential"] == nil {
		t.Fatalf("create response = %v", created)
	}
}
