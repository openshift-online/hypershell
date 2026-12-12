package keycloak

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testRealm           = "test-realm"
	testAdminClientID   = "admin-cli"
	testAdminSecret     = "admin-secret"
	testConsoleClientID = "my-console"
	testGatewayClientID = "my-gateway"
	testRedirectURI     = "https://console.example.com/callback"
	testWebOrigin       = "https://console.example.com"
	testFakeUUID        = "aaaabbbb-cccc-dddd-eeee-ffffffffffff"
	testGatewayUUID     = "11112222-3333-4444-5555-666677778888"
	testFakeSecret      = "test-secret"
)

// capturedMapper holds request bodies sent to the protocol-mappers endpoint.
type capturedMapper struct {
	Name   string                 `json:"name"`
	Config map[string]interface{} `json:"config"`
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestClientConcurrentTokenSnapshots(t *testing.T) {
	client := NewClient("https://keycloak.example.com", testRealm, testAdminClientID, testAdminSecret)
	client.token = "token-short"
	client.tokenExpiry = time.Now().Add(time.Hour)
	client.httpClient = &http.Client{
		Transport: roundTripperFunc(func(request *http.Request) (*http.Response, error) {
			if authorization := request.Header.Get("Authorization"); !strings.HasPrefix(authorization, "Bearer token-") {
				return nil, fmt.Errorf("unexpected authorization header %q", authorization)
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(`{}`)),
				Request:    request,
			}, nil
		}),
	}

	const (
		requestWorkers    = 8
		requestsPerWorker = 1000
		tokenWrites       = 10000
	)
	start := make(chan struct{})
	errors := make(chan error, requestWorkers)
	var workers sync.WaitGroup
	workers.Add(requestWorkers + 1)

	go func() {
		defer workers.Done()
		<-start
		for index := range tokenWrites {
			client.mu.Lock()
			if index%2 == 0 {
				client.token = "token-short"
			} else {
				client.token = "token-with-a-longer-value"
			}
			client.tokenExpiry = time.Now().Add(time.Hour)
			client.mu.Unlock()
			runtime.Gosched()
		}
	}()

	for range requestWorkers {
		go func() {
			defer workers.Done()
			<-start
			for range requestsPerWorker {
				if _, err := client.doRequest(t.Context(), http.MethodGet, "/admin/realms/test", nil); err != nil {
					errors <- err
					return
				}
			}
		}()
	}

	close(start)
	workers.Wait()
	close(errors)
	for err := range errors {
		t.Errorf("concurrent request: %v", err)
	}
}

func TestGatewayClientSyncedChecksManagedState(t *testing.T) {
	missingUserRole := false
	driftedMapper := false
	mux := http.NewServeMux()
	mux.HandleFunc(fmt.Sprintf("/admin/realms/%s/clients", testRealm), func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]keycloakClient{{
			ID:                        testGatewayUUID,
			ClientID:                  testGatewayClientID,
			Enabled:                   true,
			PublicClient:              true,
			StandardFlowEnabled:       true,
			DirectAccessGrantsEnabled: true,
			Attributes: map[string]string{
				"pkce.code.challenge.method":      "S256",
				deviceAuthorizationGrantAttribute: "true",
			},
		}})
	})
	mux.HandleFunc(fmt.Sprintf("/admin/realms/%s/clients/%s/roles", testRealm, testGatewayUUID), func(w http.ResponseWriter, _ *http.Request) {
		roles := []keycloakRole{{Name: "openshell-admin"}}
		if !missingUserRole {
			roles = append(roles, keycloakRole{Name: "openshell-user"})
		}
		_ = json.NewEncoder(w).Encode(roles)
	})
	mux.HandleFunc(fmt.Sprintf("/admin/realms/%s/clients/%s/protocol-mappers/models", testRealm, testGatewayUUID), func(w http.ResponseWriter, _ *http.Request) {
		mappers := desiredGatewayProtocolMappers(testGatewayClientID)
		if driftedMapper {
			mappers[2].Config["claim.name"] = "wrong.roles"
		}
		_ = json.NewEncoder(w).Encode(mappers)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	client := NewClient(server.URL, testRealm, testAdminClientID, testAdminSecret)
	client.token = "test-token"
	client.tokenExpiry = time.Now().Add(time.Hour)

	synced, err := client.GatewayClientSynced(t.Context(), testGatewayClientID)
	if err != nil || !synced {
		t.Fatalf("GatewayClientSynced() = %v, %v; want true, nil", synced, err)
	}
	missingUserRole = true
	synced, err = client.GatewayClientSynced(t.Context(), testGatewayClientID)
	if err != nil {
		t.Fatalf("GatewayClientSynced() drift error = %v", err)
	}
	if synced {
		t.Fatal("GatewayClientSynced() = true with a missing managed role")
	}
	missingUserRole = false
	driftedMapper = true
	synced, err = client.GatewayClientSynced(t.Context(), testGatewayClientID)
	if err != nil {
		t.Fatalf("GatewayClientSynced() mapper drift error = %v", err)
	}
	if synced {
		t.Fatal("GatewayClientSynced() = true with same-name mapper configuration drift")
	}
}

// fakeKeycloak records the mappers and scope-mapping grants the client sends.
type fakeKeycloak struct {
	mappers     []capturedMapper
	scopeMapped []keycloakRole // roles POSTed to the console client's scope-mappings
}

func newFakeKeycloak(t *testing.T) (*httptest.Server, *fakeKeycloak) {
	t.Helper()
	var mu sync.Mutex
	state := &fakeKeycloak{}

	mux := http.NewServeMux()

	// Token endpoint
	tokenPath := fmt.Sprintf("/realms/%s/protocol/openid-connect/token", testRealm)
	mux.HandleFunc(tokenPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"access_token": "fake-token",
			"expires_in":   300,
		})
	})

	// Create client endpoint -- returns 201 with Location header
	clientsPath := fmt.Sprintf("/admin/realms/%s/clients", testRealm)
	mux.HandleFunc(clientsPath, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			w.Header().Set("Location", fmt.Sprintf("/admin/realms/%s/clients/%s", testRealm, testFakeUUID))
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			// getClientUUID resolves the gateway client (for scope mappings);
			// every other clientId (e.g. the console client during delete
			// flows) resolves to an empty list.
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Query().Get("clientId") == testGatewayClientID {
				_ = json.NewEncoder(w).Encode([]keycloakClient{
					{ID: testGatewayUUID, ClientID: testGatewayClientID},
				})
				return
			}
			_ = json.NewEncoder(w).Encode([]keycloakClient{})
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	// Gateway client roles endpoint -- source roles for the scope-mapping grant.
	rolesPath := fmt.Sprintf("/admin/realms/%s/clients/%s/roles", testRealm, testGatewayUUID)
	mux.HandleFunc(rolesPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]keycloakRole{
			{ID: "role-admin-uuid", Name: "openshell-admin"},
			{ID: "role-user-uuid", Name: "openshell-user"},
		})
	})

	// Console client scope-mappings endpoint -- grants the gateway roles into
	// the console client's scope so fullScopeAllowed=false does not strip them.
	scopePath := fmt.Sprintf("/admin/realms/%s/clients/%s/scope-mappings/clients/%s", testRealm, testFakeUUID, testGatewayUUID)
	mux.HandleFunc(scopePath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		body, _ := io.ReadAll(r.Body)
		var roles []keycloakRole
		if err := json.Unmarshal(body, &roles); err == nil {
			mu.Lock()
			state.scopeMapped = append(state.scopeMapped, roles...)
			mu.Unlock()
		}
		w.WriteHeader(http.StatusNoContent)
	})

	// Protocol mappers endpoint
	mappersPath := fmt.Sprintf("/admin/realms/%s/clients/%s/protocol-mappers/models", testRealm, testFakeUUID)
	mux.HandleFunc(mappersPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		body, _ := io.ReadAll(r.Body)
		var m capturedMapper
		if err := json.Unmarshal(body, &m); err == nil {
			mu.Lock()
			state.mappers = append(state.mappers, m)
			mu.Unlock()
		}
		w.WriteHeader(http.StatusCreated)
	})

	// Client secret endpoint
	secretPath := fmt.Sprintf("/admin/realms/%s/clients/%s/client-secret", testRealm, testFakeUUID)
	mux.HandleFunc(secretPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"value": testFakeSecret})
	})

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, state
}

func TestProvisionConsoleClient_HappyPath(t *testing.T) {
	srv, captured := newFakeKeycloak(t)

	kc := NewClient(srv.URL, testRealm, testAdminClientID, testAdminSecret)

	uuid, secret, err := kc.ProvisionConsoleClient(
		t.Context(),
		testConsoleClientID,
		testGatewayClientID,
		testRedirectURI,
		testWebOrigin,
	)
	if err != nil {
		t.Fatalf("ProvisionConsoleClient: unexpected error: %v", err)
	}
	if uuid != testFakeUUID {
		t.Errorf("uuid: got %q, want %q", uuid, testFakeUUID)
	}
	if secret != testFakeSecret {
		t.Errorf("secret: got %q, want %q", secret, testFakeSecret)
	}

	// The console client must be granted scope for the gateway client's roles,
	// or Keycloak (fullScopeAllowed=false) strips hypershell.roles from the token
	// and the gateway denies every request.
	gotScope := make(map[string]bool)
	for _, role := range captured.scopeMapped {
		gotScope[role.Name] = true
	}
	for _, want := range []string{"openshell-admin", "openshell-user"} {
		if !gotScope[want] {
			t.Errorf("expected scope mapping to grant gateway role %q, got %v", want, captured.scopeMapped)
		}
	}

	// Verify that both audience and client-roles mappers use the GATEWAY client id.
	mappers := captured.mappers
	if len(mappers) != 3 {
		t.Fatalf("expected 3 protocol mappers, got %d", len(mappers))
	}

	for _, m := range mappers {
		switch m.Name {
		case "audience":
			aud, _ := m.Config["included.client.audience"].(string)
			if aud != testGatewayClientID {
				t.Errorf("audience mapper: included.client.audience = %q, want %q", aud, testGatewayClientID)
			}
			if strings.Contains(aud, testConsoleClientID) {
				t.Errorf("audience mapper must NOT reference console client, got %q", aud)
			}
		case "client-roles":
			clientRef, _ := m.Config["usermodel.clientRoleMapping.clientId"].(string)
			if clientRef != testGatewayClientID {
				t.Errorf("client-roles mapper: usermodel.clientRoleMapping.clientId = %q, want %q", clientRef, testGatewayClientID)
			}
			if strings.Contains(clientRef, testConsoleClientID) {
				t.Errorf("client-roles mapper must NOT reference console client, got %q", clientRef)
			}
		case "sub":
			// nothing extra to assert
		default:
			t.Errorf("unexpected mapper name: %q", m.Name)
		}
	}
}

// EnsureConsoleClientConfig must reconcile an existing console client's drifted
// configuration on every pass: reset fullScopeAllowed to false, rewrite the
// redirect URIs / web origins to the desired console host, upsert the protocol
// mappers (create the ones missing, update the ones present), and re-grant the
// gateway-client scope mappings.
func TestEnsureConsoleClientConfig_ReconcilesDrift(t *testing.T) {
	const consoleUUID = testFakeUUID
	var mu sync.Mutex
	var putRep map[string]interface{}
	createdMappers := map[string]bool{}
	updatedMappers := map[string]bool{}
	var scopeGranted []keycloakRole

	mux := http.NewServeMux()
	mux.HandleFunc(fmt.Sprintf("/realms/%s/protocol/openid-connect/token", testRealm), func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"access_token": "fake-token", "expires_in": 300})
	})

	// Client-list lookups: resolve the console and gateway clients by clientId.
	mux.HandleFunc(fmt.Sprintf("/admin/realms/%s/clients", testRealm), func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("clientId") {
		case testConsoleClientID:
			_ = json.NewEncoder(w).Encode([]keycloakClient{{ID: consoleUUID, ClientID: testConsoleClientID}})
		case testGatewayClientID:
			_ = json.NewEncoder(w).Encode([]keycloakClient{{ID: testGatewayUUID, ClientID: testGatewayClientID}})
		default:
			_ = json.NewEncoder(w).Encode([]keycloakClient{})
		}
	})

	// Everything under /clients/ (single-client rep, mappers, scope-mappings, roles).
	prefix := fmt.Sprintf("/admin/realms/%s/clients/", testRealm)
	mux.HandleFunc(prefix, func(w http.ResponseWriter, r *http.Request) {
		sub := strings.TrimPrefix(r.URL.Path, prefix)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case sub == consoleUUID && r.Method == http.MethodGet:
			// The current (drifted) representation: fullScopeAllowed true and a
			// stale redirect URI that must be corrected.
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"id":               consoleUUID,
				"clientId":         testConsoleClientID,
				"fullScopeAllowed": true,
				"redirectUris":     []string{"https://old-host.example.com/oauth2/callback"},
				"webOrigins":       []string{"https://old-host.example.com"},
			})
		case sub == consoleUUID && r.Method == http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			_ = json.Unmarshal(body, &putRep)
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case sub == consoleUUID+"/protocol-mappers/models" && r.Method == http.MethodGet:
			// Only the audience mapper exists; client-roles and sub are missing.
			_ = json.NewEncoder(w).Encode([]map[string]interface{}{
				{"id": "audience-id", "name": "audience"},
			})
		case sub == consoleUUID+"/protocol-mappers/models" && r.Method == http.MethodPost:
			body, _ := io.ReadAll(r.Body)
			var m capturedMapper
			_ = json.Unmarshal(body, &m)
			mu.Lock()
			createdMappers[m.Name] = true
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
		case strings.HasPrefix(sub, consoleUUID+"/protocol-mappers/models/") && r.Method == http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			var m capturedMapper
			_ = json.Unmarshal(body, &m)
			mu.Lock()
			updatedMappers[m.Name] = true
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case sub == testGatewayUUID+"/roles" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode([]keycloakRole{
				{ID: "role-user-uuid", Name: "openshell-user"},
			})
		case sub == consoleUUID+"/scope-mappings/clients/"+testGatewayUUID && r.Method == http.MethodPost:
			body, _ := io.ReadAll(r.Body)
			var roles []keycloakRole
			_ = json.Unmarshal(body, &roles)
			mu.Lock()
			scopeGranted = append(scopeGranted, roles...)
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusNotFound)
		}
	})

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	kc := NewClient(srv.URL, testRealm, testAdminClientID, testAdminSecret)
	if err := kc.EnsureConsoleClientConfig(t.Context(), testConsoleClientID, testGatewayClientID, testRedirectURI, testWebOrigin); err != nil {
		t.Fatalf("EnsureConsoleClientConfig: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()

	if putRep == nil {
		t.Fatal("expected the console client representation to be PUT")
	}
	if fsa, _ := putRep["fullScopeAllowed"].(bool); fsa {
		t.Error("fullScopeAllowed must be reset to false")
	}
	if uris, _ := putRep["redirectUris"].([]interface{}); len(uris) != 1 || uris[0] != testRedirectURI {
		t.Errorf("redirectUris = %v, want [%q]", putRep["redirectUris"], testRedirectURI)
	}
	if origins, _ := putRep["webOrigins"].([]interface{}); len(origins) != 1 || origins[0] != testWebOrigin {
		t.Errorf("webOrigins = %v, want [%q]", putRep["webOrigins"], testWebOrigin)
	}

	if !updatedMappers["audience"] {
		t.Error("expected the existing audience mapper to be updated in place")
	}
	for _, name := range []string{"client-roles", "sub"} {
		if !createdMappers[name] {
			t.Errorf("expected missing mapper %q to be created", name)
		}
	}

	if len(scopeGranted) != 1 || scopeGranted[0].Name != "openshell-user" {
		t.Errorf("expected the gateway role to be granted into the console scope, got %v", scopeGranted)
	}
}

// TestListRealmUsersNeverOverFetchesPastEnd pins the fix for the empty directory
// projection (GTW-ACC-09): ListRealmUsers must cap the final page to the users
// that remain. Requesting rows past the end hangs a federated Keycloak, which
// failed the whole refresh and left console user lookup finding nobody.
func TestListRealmUsersNeverOverFetchesPastEnd(t *testing.T) {
	const total = 250 // not a multiple of the 100 page size: forces a partial final page

	users := make([]keycloakUser, total)
	for i := range users {
		users[i] = keycloakUser{ID: fmt.Sprintf("id-%d", i), Username: fmt.Sprintf("user%d", i)}
	}

	mux := http.NewServeMux()
	mux.HandleFunc(fmt.Sprintf("/realms/%s/protocol/openid-connect/token", testRealm), func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "t", "expires_in": 300})
	})
	mux.HandleFunc(fmt.Sprintf("/admin/realms/%s/users/count", testRealm), func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, "%d", total)
	})
	mux.HandleFunc(fmt.Sprintf("/admin/realms/%s/users", testRealm), func(w http.ResponseWriter, r *http.Request) {
		first, _ := strconv.Atoi(r.URL.Query().Get("first"))
		pageMax, _ := strconv.Atoi(r.URL.Query().Get("max"))
		// Model the real failure: a federated realm hangs (504) when asked for
		// rows past the end, instead of returning a short page.
		if first+pageMax > total {
			t.Errorf("over-fetch past end: first=%d max=%d total=%d", first, pageMax, total)
			http.Error(w, "gateway timeout", http.StatusGatewayTimeout)
			return
		}
		_ = json.NewEncoder(w).Encode(users[first : first+pageMax])
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	kc := NewClient(srv.URL, testRealm, testAdminClientID, testAdminSecret)
	got, err := kc.ListRealmUsers(t.Context())
	if err != nil {
		t.Fatalf("ListRealmUsers: %v", err)
	}
	if len(got) != total {
		t.Fatalf("got %d users, want %d", len(got), total)
	}
}

func TestListRealmUsers_CountFailureStopsPaging(t *testing.T) {
	for _, tt := range []struct {
		name    string
		status  int
		body    string
		wantErr string
	}{
		{name: "unavailable", status: http.StatusGatewayTimeout, body: "gateway timeout", wantErr: "returned 504"},
		{name: "malformed", status: http.StatusOK, body: "invalid", wantErr: "parse realm user count"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case fmt.Sprintf("/realms/%s/protocol/openid-connect/token", testRealm):
					writeTokenResponse(t, w, "token")
				case fmt.Sprintf("/admin/realms/%s/users/count", testRealm):
					w.WriteHeader(tt.status)
					if _, err := io.WriteString(w, tt.body); err != nil {
						t.Errorf("write count response: %v", err)
					}
				default:
					t.Errorf("unexpected request after count failure: %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()

			client := NewClient(server.URL, testRealm, testAdminClientID, testAdminSecret)
			users, err := client.ListRealmUsers(t.Context())
			if err == nil || !strings.HasPrefix(err.Error(), "count realm users:") || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("ListRealmUsers error = %v, want count failure containing %q", err, tt.wantErr)
			}
			if users != nil {
				t.Fatalf("ListRealmUsers returned %d users on count failure, want nil", len(users))
			}
		})
	}
}

func TestDeleteConsoleClient_NotFound(t *testing.T) {
	srv, _ := newFakeKeycloak(t)
	kc := NewClient(srv.URL, testRealm, testAdminClientID, testAdminSecret)

	// The fake server returns an empty client list, so delete should be a no-op.
	if err := kc.DeleteConsoleClient(t.Context(), testConsoleClientID); err != nil {
		t.Fatalf("DeleteConsoleClient: unexpected error: %v", err)
	}
}

func TestRemoveClientRole_MissingUserIsNoOp(t *testing.T) {
	mux := http.NewServeMux()

	tokenPath := fmt.Sprintf("/realms/%s/protocol/openid-connect/token", testRealm)
	mux.HandleFunc(tokenPath, func(w http.ResponseWriter, r *http.Request) {
		writeTokenResponse(t, w, "fake-token")
	})

	// Gateway client resolves to its UUID.
	clientsPath := fmt.Sprintf("/admin/realms/%s/clients", testRealm)
	mux.HandleFunc(clientsPath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]keycloakClient{
			{ID: testGatewayUUID, ClientID: testGatewayClientID},
		})
	})

	// The role exists on the gateway client.
	rolePath := fmt.Sprintf("/admin/realms/%s/clients/%s/roles/openshell-user", testRealm, testGatewayUUID)
	mux.HandleFunc(rolePath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(keycloakRole{ID: "role-user-uuid", Name: "openshell-user"})
	})

	// The user is absent: getUserUUID returns a UserNotFoundError.
	usersPath := fmt.Sprintf("/admin/realms/%s/users", testRealm)
	mux.HandleFunc(usersPath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]keycloakUser{})
	})

	// Removing a role must never issue the DELETE when the user is absent.
	mappingPath := fmt.Sprintf("/admin/realms/%s/users/", testRealm)
	mux.HandleFunc(mappingPath, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected role-mapping request for a missing user: %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	})

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	kc := NewClient(srv.URL, testRealm, testAdminClientID, testAdminSecret)

	// An absent user holds no roles, so removal is a terminal no-op, not a
	// retryable provisioning race (contrast AssignClientRole, where a missing
	// user is retryable -- issue #664).
	if err := kc.RemoveClientRole(t.Context(), testGatewayClientID, "ghost", "openshell-user"); err != nil {
		t.Fatalf("RemoveClientRole: expected no-op for missing user, got error: %v", err)
	}
}

const (
	deviceTestTokenPath   = "/realms/test-realm/protocol/openid-connect/token"
	deviceTestClientsPath = "/admin/realms/test-realm/clients"
	deviceTestClientPath  = "/admin/realms/test-realm/clients/client-uuid"
)

func writeTokenResponse(t *testing.T, w http.ResponseWriter, accessToken string) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]any{
		"access_token": accessToken,
		"expires_in":   300,
	}); err != nil {
		t.Errorf("encode token response: %v", err)
	}
}

func TestCreateClientEnablesDeviceAuthorizationGrant(t *testing.T) {
	t.Parallel()

	accessToken := t.Name()
	clientCredential := t.Name()
	var received struct {
		ClientID   string            `json:"clientId"`
		Attributes map[string]string `json:"attributes"`
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case deviceTestTokenPath:
			writeTokenResponse(t, w, accessToken)
		case deviceTestClientsPath:
			wantAuthorization := "Bearer " + accessToken
			if got := r.Header.Get("Authorization"); got != wantAuthorization {
				t.Errorf("Authorization header = %q, want %q", got, wantAuthorization)
			}
			if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
				t.Errorf("decode client payload: %v", err)
				http.Error(w, "invalid payload", http.StatusBadRequest)
				return
			}
			w.Header().Set("Location", deviceTestClientPath)
			w.WriteHeader(http.StatusCreated)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewClient(server.URL, testRealm, testAdminClientID, clientCredential)
	uuid, err := client.createClient(t.Context(), "gateway-id")
	if err != nil {
		t.Fatalf("createClient() error = %v", err)
	}
	if uuid != "client-uuid" {
		t.Fatalf("createClient() UUID = %q, want client-uuid", uuid)
	}
	if received.ClientID != "gateway-id" {
		t.Errorf("clientId = %q, want gateway-id", received.ClientID)
	}
	if got := received.Attributes[deviceAuthorizationGrantAttribute]; got != "true" {
		t.Errorf("device authorization grant attribute = %q, want true", got)
	}
	if got := received.Attributes["pkce.code.challenge.method"]; got != "S256" {
		t.Errorf("PKCE challenge method = %q, want S256", got)
	}
}

// Verifies: OSG-KCLK-02.02
func TestEnsureDeviceAuthorizationGrantUpdatesExistingClient(t *testing.T) {
	t.Parallel()

	accessToken := t.Name()
	clientCredential := t.Name()
	updated := make(chan map[string]json.RawMessage, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == deviceTestTokenPath:
			writeTokenResponse(t, w, accessToken)
		case r.URL.Path == deviceTestClientPath && r.Method == http.MethodGet:
			w.Header().Set("Content-Type", "application/json")
			if _, err := w.Write([]byte(`{
				"id":"client-uuid",
				"clientId":"gateway-id",
				"standardFlowEnabled":true,
				"attributes":{"pkce.code.challenge.method":"S256"}
			}`)); err != nil {
				t.Errorf("write existing client response: %v", err)
			}
		case r.URL.Path == deviceTestClientPath && r.Method == http.MethodPut:
			var representation map[string]json.RawMessage
			if err := json.NewDecoder(r.Body).Decode(&representation); err != nil {
				t.Errorf("decode updated client: %v", err)
				http.Error(w, "invalid payload", http.StatusBadRequest)
				return
			}
			updated <- representation
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewClient(server.URL, testRealm, testAdminClientID, clientCredential)
	if err := client.EnsureDeviceAuthorizationGrant(t.Context(), "client-uuid"); err != nil {
		t.Fatalf("EnsureDeviceAuthorizationGrant() error = %v", err)
	}

	var representation map[string]json.RawMessage
	select {
	case representation = <-updated:
	default:
		t.Fatal("EnsureDeviceAuthorizationGrant() did not update the existing client")
	}

	var attributes map[string]string
	if err := json.Unmarshal(representation["attributes"], &attributes); err != nil {
		t.Fatalf("decode updated attributes: %v", err)
	}
	if got := attributes[deviceAuthorizationGrantAttribute]; got != "true" {
		t.Errorf("device authorization grant attribute = %q, want true", got)
	}
	if got := attributes["pkce.code.challenge.method"]; got != "S256" {
		t.Errorf("PKCE challenge method = %q, want S256", got)
	}

	var standardFlowEnabled bool
	if err := json.Unmarshal(representation["standardFlowEnabled"], &standardFlowEnabled); err != nil {
		t.Fatalf("decode standardFlowEnabled: %v", err)
	}
	if !standardFlowEnabled {
		t.Error("standardFlowEnabled was not preserved")
	}
}

// Verifies: OSG-KCLK-02.02
func TestEnsureDeviceAuthorizationGrantSkipsEnabledClient(t *testing.T) {
	t.Parallel()

	accessToken := t.Name()
	clientCredential := t.Name()
	updated := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == deviceTestTokenPath:
			writeTokenResponse(t, w, accessToken)
		case r.URL.Path == deviceTestClientPath && r.Method == http.MethodGet:
			w.Header().Set("Content-Type", "application/json")
			if _, err := w.Write([]byte(`{
				"id":"client-uuid",
				"clientId":"gateway-id",
				"attributes":{"oauth2.device.authorization.grant.enabled":"true"}
			}`)); err != nil {
				t.Errorf("write enabled client response: %v", err)
			}
		case r.URL.Path == deviceTestClientPath && r.Method == http.MethodPut:
			updated <- struct{}{}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewClient(server.URL, testRealm, testAdminClientID, clientCredential)
	if err := client.EnsureDeviceAuthorizationGrant(t.Context(), "client-uuid"); err != nil {
		t.Fatalf("EnsureDeviceAuthorizationGrant() error = %v", err)
	}

	select {
	case <-updated:
		t.Fatal("EnsureDeviceAuthorizationGrant() updated an already-enabled client")
	default:
	}
}

const (
	teTestE2EUUID       = "e2e-client-uuid"
	teTestRealmMgmtUUID = "realm-management-uuid"
	teTestFrontendUUID  = "frontend-client-uuid"
	teTestTargetUUID    = "target-client-uuid"
	teTestPolicyUUID    = "e2e-policy-uuid"
	teTestTargetPerm    = "target-te-perm-uuid"
	teTestFrontendPerm  = "frontend-te-perm-uuid"
)

type tokenExchangeFake struct {
	mu sync.Mutex

	e2ePresent     bool
	e2eEnabled     bool
	policyExists   bool
	alreadyGranted map[string]bool
	createdPolicy  bool
	enabledClients []string
	attachedPerms  []string
	lookedUp       []string
}

func newTokenExchangeServer(t *testing.T, fake *tokenExchangeFake) *httptest.Server {
	t.Helper()
	clientsPath := fmt.Sprintf("/admin/realms/%s/clients", testRealm)
	policySearchPath := fmt.Sprintf("/admin/realms/%s/clients/%s/authz/resource-server/policy/search", testRealm, teTestRealmMgmtUUID)
	policyCreatePath := fmt.Sprintf("/admin/realms/%s/clients/%s/authz/resource-server/policy/client", testRealm, teTestRealmMgmtUUID)

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == deviceTestTokenPath:
			writeTokenResponse(t, w, t.Name())
		case r.URL.Path == clientsPath && r.Method == http.MethodGet:
			clientID := r.URL.Query().Get("clientId")
			fake.mu.Lock()
			fake.lookedUp = append(fake.lookedUp, clientID)
			e2ePresent := fake.e2ePresent
			e2eEnabled := fake.e2eEnabled
			fake.mu.Unlock()

			w.Header().Set("Content-Type", "application/json")
			switch clientID {
			case e2eClientID:
				if !e2ePresent {
					_ = json.NewEncoder(w).Encode([]keycloakClient{})
					return
				}
				_ = json.NewEncoder(w).Encode([]keycloakClient{{
					ID:       teTestE2EUUID,
					ClientID: e2eClientID,
					Enabled:  e2eEnabled,
				}})
			case realmManagementClientID:
				_ = json.NewEncoder(w).Encode([]keycloakClient{{ID: teTestRealmMgmtUUID, ClientID: realmManagementClientID}})
			case frontendClientID:
				_ = json.NewEncoder(w).Encode([]keycloakClient{{ID: teTestFrontendUUID, ClientID: frontendClientID}})
			default:
				_ = json.NewEncoder(w).Encode([]keycloakClient{})
			}
		case strings.HasSuffix(r.URL.Path, "/management/permissions") && r.Method == http.MethodPut:
			targetUUID := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, clientsPath+"/"), "/management/permissions")
			permID := teTestTargetPerm
			if targetUUID == teTestFrontendUUID {
				permID = teTestFrontendPerm
			}
			fake.mu.Lock()
			fake.enabledClients = append(fake.enabledClients, targetUUID)
			fake.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(managementPermissions{
				Enabled:          true,
				Resource:         "client-resource-" + targetUUID,
				ScopePermissions: map[string]string{tokenExchangeScope: permID},
			})
		case r.URL.Path == policySearchPath && r.Method == http.MethodGet:
			fake.mu.Lock()
			exists := fake.policyExists
			fake.mu.Unlock()
			if !exists {
				// Real Keycloak returns 404 (not 204) from policy search-by-name
				// when no policy of that name exists yet.
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusNotFound)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "HTTP 404 Not Found"})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(authzPolicy{ID: teTestPolicyUUID, Name: e2eTokenExchangePolicyName})
		case r.URL.Path == policyCreatePath && r.Method == http.MethodPost:
			var payload struct {
				Name    string   `json:"name"`
				Clients []string `json:"clients"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode policy create: %v", err)
				http.Error(w, "invalid payload", http.StatusBadRequest)
				return
			}
			if payload.Name != e2eTokenExchangePolicyName {
				t.Errorf("policy name = %q, want %q", payload.Name, e2eTokenExchangePolicyName)
			}
			if len(payload.Clients) != 1 || payload.Clients[0] != teTestE2EUUID {
				t.Errorf("policy clients = %v, want [%s]", payload.Clients, teTestE2EUUID)
			}
			fake.mu.Lock()
			fake.createdPolicy = true
			fake.policyExists = true
			fake.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(authzPolicy{ID: teTestPolicyUUID, Name: e2eTokenExchangePolicyName})
		case strings.HasSuffix(r.URL.Path, "/associatedPolicies") && r.Method == http.MethodGet:
			permID := strings.TrimSuffix(r.URL.Path[strings.LastIndex(r.URL.Path[:len(r.URL.Path)-len("/associatedPolicies")], "/")+1:], "/associatedPolicies")
			w.Header().Set("Content-Type", "application/json")
			fake.mu.Lock()
			granted := fake.alreadyGranted[permID]
			fake.mu.Unlock()
			if granted {
				_ = json.NewEncoder(w).Encode([]authzPolicy{{ID: teTestPolicyUUID, Name: e2eTokenExchangePolicyName}})
				return
			}
			_ = json.NewEncoder(w).Encode([]authzPolicy{})
		case strings.Contains(r.URL.Path, "/permission/scope/") && r.Method == http.MethodGet:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":               strings.TrimPrefix(r.URL.Path, fmt.Sprintf("/admin/realms/%s/clients/%s/authz/resource-server/permission/scope/", testRealm, teTestRealmMgmtUUID)),
				"name":             "token-exchange.permission.client",
				"type":             "scope",
				"logic":            "POSITIVE",
				"decisionStrategy": "UNANIMOUS",
			})
		case strings.Contains(r.URL.Path, "/permission/scope/") && r.Method == http.MethodPut:
			var representation struct {
				Policies []string `json:"policies"`
			}
			if err := json.NewDecoder(r.Body).Decode(&representation); err != nil {
				t.Errorf("decode permission update: %v", err)
				http.Error(w, "invalid payload", http.StatusBadRequest)
				return
			}
			if len(representation.Policies) == 0 {
				t.Error("permission update omitted policies")
			}
			found := false
			for _, id := range representation.Policies {
				if id == teTestPolicyUUID {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("permission policies = %v, want to include %s", representation.Policies, teTestPolicyUUID)
			}
			permID := strings.TrimPrefix(r.URL.Path, fmt.Sprintf("/admin/realms/%s/clients/%s/authz/resource-server/permission/scope/", testRealm, teTestRealmMgmtUUID))
			fake.mu.Lock()
			fake.attachedPerms = append(fake.attachedPerms, permID)
			fake.mu.Unlock()
			w.WriteHeader(http.StatusCreated)
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestEnsureE2ETokenExchangeGrantsGatewayAndFrontend(t *testing.T) {
	t.Parallel()

	fake := &tokenExchangeFake{e2ePresent: true, e2eEnabled: true}
	server := newTokenExchangeServer(t, fake)
	defer server.Close()

	client := NewClient(server.URL, testRealm, testAdminClientID, t.Name())
	if err := client.EnsureE2ETokenExchange(t.Context(), teTestTargetUUID); err != nil {
		t.Fatalf("EnsureE2ETokenExchange() error = %v", err)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()
	if !fake.createdPolicy {
		t.Error("did not create the hypershell-e2e token-exchange client policy")
	}
	if got, want := fake.enabledClients, []string{teTestTargetUUID, teTestFrontendUUID}; !equalStrings(got, want) {
		t.Errorf("enabled management permissions on %v, want %v", got, want)
	}
	if got, want := fake.attachedPerms, []string{teTestTargetPerm, teTestFrontendPerm}; !equalStrings(got, want) {
		t.Errorf("attached token-exchange policy on %v, want %v", got, want)
	}
}

func TestEnsureE2ETokenExchangeSkipsMissingE2EClient(t *testing.T) {
	t.Parallel()

	fake := &tokenExchangeFake{}
	server := newTokenExchangeServer(t, fake)
	defer server.Close()

	client := NewClient(server.URL, testRealm, testAdminClientID, t.Name())
	if err := client.EnsureE2ETokenExchange(t.Context(), teTestTargetUUID); err != nil {
		t.Fatalf("EnsureE2ETokenExchange() error = %v", err)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.createdPolicy || len(fake.enabledClients) > 0 || len(fake.attachedPerms) > 0 {
		t.Errorf("granted token-exchange without hypershell-e2e (enabled=%v attached=%v createdPolicy=%v)",
			fake.enabledClients, fake.attachedPerms, fake.createdPolicy)
	}
}

func TestEnsureE2ETokenExchangeSkipsDisabledE2EClient(t *testing.T) {
	t.Parallel()

	fake := &tokenExchangeFake{e2ePresent: true, e2eEnabled: false}
	server := newTokenExchangeServer(t, fake)
	defer server.Close()

	client := NewClient(server.URL, testRealm, testAdminClientID, t.Name())
	if err := client.EnsureE2ETokenExchange(t.Context(), teTestTargetUUID); err != nil {
		t.Fatalf("EnsureE2ETokenExchange() error = %v", err)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.createdPolicy || len(fake.enabledClients) > 0 || len(fake.attachedPerms) > 0 {
		t.Errorf("granted token-exchange for a disabled hypershell-e2e client (enabled=%v attached=%v createdPolicy=%v)",
			fake.enabledClients, fake.attachedPerms, fake.createdPolicy)
	}
}

func TestEnsureE2ETokenExchangeSkipsAlreadyGrantedPermission(t *testing.T) {
	t.Parallel()

	fake := &tokenExchangeFake{
		e2ePresent:   true,
		e2eEnabled:   true,
		policyExists: true,
		alreadyGranted: map[string]bool{
			teTestTargetPerm:   true,
			teTestFrontendPerm: true,
		},
	}
	server := newTokenExchangeServer(t, fake)
	defer server.Close()

	client := NewClient(server.URL, testRealm, testAdminClientID, t.Name())
	if err := client.EnsureE2ETokenExchange(t.Context(), teTestTargetUUID); err != nil {
		t.Fatalf("EnsureE2ETokenExchange() error = %v", err)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.createdPolicy {
		t.Error("recreated an existing token-exchange client policy")
	}
	if len(fake.attachedPerms) != 0 {
		t.Errorf("re-attached already granted permissions %v", fake.attachedPerms)
	}
	if got, want := fake.enabledClients, []string{teTestTargetUUID, teTestFrontendUUID}; !equalStrings(got, want) {
		t.Errorf("enabled management permissions on %v, want %v", got, want)
	}
}

func equalStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestListRealmUsers_PagesAndMapsNames(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(fmt.Sprintf("/realms/%s/protocol/openid-connect/token", testRealm), func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"access_token": "fake-token", "expires_in": 300})
	})
	mux.HandleFunc(fmt.Sprintf("/admin/realms/%s/users/count", testRealm), func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("2"))
	})
	mux.HandleFunc(fmt.Sprintf("/admin/realms/%s/users", testRealm), func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// First page returns users; any later page is empty, ending the loop.
		if r.URL.Query().Get("first") != "0" {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		_ = json.NewEncoder(w).Encode([]keycloakUser{
			{ID: "sub-dana", Username: "dana", Email: "dana@x", FirstName: "Dana", LastName: "Scully"},
			{ID: "sub-dale", Username: "dale"},
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	users, err := NewClient(srv.URL, testRealm, testAdminClientID, testAdminSecret).ListRealmUsers(t.Context())
	if err != nil {
		t.Fatalf("ListRealmUsers: %v", err)
	}
	if len(users) != 2 {
		t.Fatalf("got %d users, want 2", len(users))
	}
	if users[0].Name != "Dana Scully" || users[0].Subject != "sub-dana" || users[0].Email != "dana@x" {
		t.Errorf("user[0] = %+v, want name=Dana Scully subject=sub-dana", users[0])
	}
	if users[1].Name != "dale" { // no first/last -> fall back to username
		t.Errorf("user[1].Name = %q, want fallback to username dale", users[1].Name)
	}
}

// changingRealm is a fake Keycloak users endpoint whose realm can change
// between the reads of one ListRealmUsers call (GTW-ACC-09 snapshot
// consistency). onRequest runs before each count or page request is served,
// with the 1-based request number, and may mutate users.
type changingRealm struct {
	mu        sync.Mutex
	users     []keycloakUser
	requests  int
	onRequest func(n int, users []keycloakUser) []keycloakUser
	// extraCount adds users the count includes but the listing leaves out
	// (Keycloak service-account users).
	extraCount int
	// served records the admin request URIs, without the token request.
	served []string
}

func (r *changingRealm) server(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc(fmt.Sprintf("/realms/%s/protocol/openid-connect/token", testRealm), func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "t", "expires_in": 300})
	})
	mux.HandleFunc(fmt.Sprintf("/admin/realms/%s/users/count", testRealm), func(w http.ResponseWriter, req *http.Request) {
		users := r.next(req)
		_, _ = fmt.Fprintf(w, "%d", len(users)+r.extraCount)
	})
	mux.HandleFunc(fmt.Sprintf("/admin/realms/%s/users", testRealm), func(w http.ResponseWriter, req *http.Request) {
		users := r.next(req)
		first, _ := strconv.Atoi(req.URL.Query().Get("first"))
		pageMax, _ := strconv.Atoi(req.URL.Query().Get("max"))
		if first > len(users) {
			first = len(users)
		}
		end := first + pageMax
		if end > len(users) {
			end = len(users)
		}
		_ = json.NewEncoder(w).Encode(users[first:end])
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// next records req, applies onRequest for it, and returns the realm users to serve.
func (r *changingRealm) next(req *http.Request) []keycloakUser {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.requests++
	r.served = append(r.served, req.URL.RequestURI())
	if r.onRequest != nil {
		r.users = r.onRequest(r.requests, r.users)
	}
	return append([]keycloakUser(nil), r.users...)
}

func numberedRealmUsers(n int) []keycloakUser {
	users := make([]keycloakUser, n)
	for i := range users {
		users[i] = keycloakUser{ID: fmt.Sprintf("sub-%03d", i), Username: fmt.Sprintf("user%03d", i)}
	}
	return users
}

// TestListRealmUsers_RealmChangeBetweenPagesIsInconsistent covers
// GTW-ACC-09.03: a user deleted before the read offset between two page reads
// shifts the later page, so offset paging alone would skip an existing user.
// Page 2 no longer begins with the last user of page 1, and the listing is
// reported inconsistent rather than published without that user.
func TestListRealmUsers_RealmChangeBetweenPagesIsInconsistent(t *testing.T) {
	realm := &changingRealm{
		users: numberedRealmUsers(150),
		onRequest: func(n int, users []keycloakUser) []keycloakUser {
			if n == 3 { // after count (1) and page 1 (2), before page 2
				return users[1:]
			}
			return users
		},
	}
	got, err := NewClient(realm.server(t).URL, testRealm, testAdminClientID, testAdminSecret).ListRealmUsers(t.Context())
	if !errors.Is(err, ErrInconsistentListing) {
		t.Fatalf("ListRealmUsers error = %v, want ErrInconsistentListing", err)
	}
	if got != nil {
		t.Fatalf("ListRealmUsers returned %d users with an inconsistent listing, want nil", len(got))
	}
}

// TestListRealmUsers_CreateAndDeleteWithSameCountIsInconsistent covers the
// case counts alone cannot detect: one user is deleted before the read offset
// and another created after it, so the count is unchanged but offset paging
// alone would skip an existing user. Page 2 no longer begins with the last
// user of page 1, and the listing is reported inconsistent.
func TestListRealmUsers_CreateAndDeleteWithSameCountIsInconsistent(t *testing.T) {
	realm := &changingRealm{
		users: numberedRealmUsers(150),
		onRequest: func(n int, users []keycloakUser) []keycloakUser {
			if n == 3 {
				next := append([]keycloakUser(nil), users[1:]...)
				return append(next, keycloakUser{ID: "sub-zz", Username: "zz-new"})
			}
			return users
		},
	}
	_, err := NewClient(realm.server(t).URL, testRealm, testAdminClientID, testAdminSecret).ListRealmUsers(t.Context())
	if !errors.Is(err, ErrInconsistentListing) {
		t.Fatalf("ListRealmUsers error = %v, want ErrInconsistentListing", err)
	}
}

// TestListRealmUsers_DuplicateUserIsInconsistent covers a listing that would
// hold a user twice although the anchor and the count still match: between the
// page reads user050 (already read on page 1) is renamed so it sorts last, a
// new user sorted first keeps the anchor in place, and user149 is deleted.
// Page 2 then lists user050 again.
func TestListRealmUsers_DuplicateUserIsInconsistent(t *testing.T) {
	realm := &changingRealm{
		users: numberedRealmUsers(150),
		onRequest: func(n int, users []keycloakUser) []keycloakUser {
			if n == 3 { // after count (1) and page 1 (2), before page 2
				renamed := users[50]
				renamed.Username = "zzz-renamed"
				next := append([]keycloakUser{{ID: "sub-aa", Username: "aa-new"}}, users[:50]...)
				next = append(next, users[51:149]...)
				return append(next, renamed)
			}
			return users
		},
	}
	_, err := NewClient(realm.server(t).URL, testRealm, testAdminClientID, testAdminSecret).ListRealmUsers(t.Context())
	if !errors.Is(err, ErrInconsistentListing) {
		t.Fatalf("ListRealmUsers error = %v, want ErrInconsistentListing", err)
	}
	if !strings.Contains(err.Error(), "listed twice") {
		t.Fatalf("ListRealmUsers error = %v, want the duplicate named", err)
	}
}

// TestListRealmUsers_StableShortListingIsAccepted covers a realm whose count
// includes users the listing leaves out (Keycloak service-account users): the
// listings are shorter than the count by the same amount while the realm is
// stable, and the listing is published rather than rejected on every refresh.
func TestListRealmUsers_StableShortListingIsAccepted(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(fmt.Sprintf("/realms/%s/protocol/openid-connect/token", testRealm), func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "t", "expires_in": 300})
	})
	mux.HandleFunc(fmt.Sprintf("/admin/realms/%s/users/count", testRealm), func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("3"))
	})
	mux.HandleFunc(fmt.Sprintf("/admin/realms/%s/users", testRealm), func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]keycloakUser{{ID: "sub-dana", Username: "dana"}, {ID: "sub-dale", Username: "dale"}})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	got, err := NewClient(srv.URL, testRealm, testAdminClientID, testAdminSecret).ListRealmUsers(t.Context())
	if err != nil {
		t.Fatalf("ListRealmUsers: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d users, want 2", len(got))
	}
}

// TestListRealmUsers_GrowthAfterTheCountIsInconsistent covers a realm that
// grows between the count and the page reads. A user created after the anchor
// pushes an existing user past the count, so the listing reaches the count
// without that user. The count read after the listing has changed, and the
// listing is rejected instead of published without the pushed-out user. This
// holds for a single-page realm and for the last page of a multi-page realm.
func TestListRealmUsers_GrowthAfterTheCountIsInconsistent(t *testing.T) {
	for _, tc := range []struct {
		name   string
		users  int
		before int // the request before which the user is created
	}{
		{name: "single page", users: 3, before: 2},
		{name: "last of several pages", users: 150, before: 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			realm := &changingRealm{
				users: numberedRealmUsers(tc.users),
				onRequest: func(n int, users []keycloakUser) []keycloakUser {
					if n == tc.before {
						return append(append([]keycloakUser(nil), users[:len(users)-1]...), keycloakUser{ID: "sub-new", Username: "user000a"}, users[len(users)-1])
					}
					return users
				},
			}
			_, err := NewClient(realm.server(t).URL, testRealm, testAdminClientID, testAdminSecret).ListRealmUsers(t.Context())
			if !errors.Is(err, ErrInconsistentListing) {
				t.Fatalf("ListRealmUsers error = %v, want ErrInconsistentListing", err)
			}
			if !strings.Contains(err.Error(), "count went from") {
				t.Fatalf("ListRealmUsers error = %v, want the count change named", err)
			}
		})
	}
}

// TestListRealmUsers_ShortLivedUserKeepsTheCount pins the known limit that the
// directory's confirming read covers: a user created after the count and
// deleted before the second count takes the place of an existing user who
// sorts last. The counts agree and the listing is returned without user002,
// but it holds the short-lived user, so it differs from any listing that the
// directory could confirm it with.
func TestListRealmUsers_ShortLivedUserKeepsTheCount(t *testing.T) {
	realm := &changingRealm{
		users: numberedRealmUsers(3),
		onRequest: func(n int, users []keycloakUser) []keycloakUser {
			switch n {
			case 2: // after the count, before the page
				return append([]keycloakUser{users[0], {ID: "sub-short", Username: "user000a"}}, users[1:]...)
			case 3: // after the page, before the second count
				return append([]keycloakUser{users[0]}, users[2:]...)
			}
			return users
		},
	}
	got, err := NewClient(realm.server(t).URL, testRealm, testAdminClientID, testAdminSecret).ListRealmUsers(t.Context())
	if err != nil {
		t.Fatalf("ListRealmUsers: %v", err)
	}
	var names []string
	for _, u := range got {
		names = append(names, u.Username)
	}
	if strings.Join(names, ",") != "user000,user000a,user001" {
		t.Fatalf("listing = %v, want the short-lived user in place of user002", names)
	}
}

// TestListRealmUsers_DeleteAfterTheAnchorIsConsistent covers a realm change
// that cannot hide an existing user: a user that sorts after page 1 is deleted
// between the page reads. The anchor still matches, the last page comes back
// short (the end of the realm), every other user is listed exactly once, and
// the listing is published on the first read without a second count.
func TestListRealmUsers_DeleteAfterTheAnchorIsConsistent(t *testing.T) {
	realm := &changingRealm{
		users: numberedRealmUsers(150),
		onRequest: func(n int, users []keycloakUser) []keycloakUser {
			if n == 3 {
				return append(append([]keycloakUser(nil), users[:120]...), users[121:]...)
			}
			return users
		},
	}
	got, err := NewClient(realm.server(t).URL, testRealm, testAdminClientID, testAdminSecret).ListRealmUsers(t.Context())
	if err != nil {
		t.Fatalf("ListRealmUsers: %v", err)
	}
	if len(got) != 149 {
		t.Fatalf("got %d users, want 149", len(got))
	}
	for _, u := range got {
		if u.Username == "user120" {
			t.Fatal("the deleted user was listed")
		}
	}
}

// TestListRealmUsers_ReadsTheCountAndTheListingOnce measures the Keycloak
// admin requests of one refresh of a stable realm (GTW-ACC-09.06): one count,
// one request per page, and a second count only when the listing reached the
// count. Pages never reach past the count (the anchor is the one extra user a
// page after the first reads) and ask for the brief representation.
func TestListRealmUsers_ReadsTheCountAndTheListingOnce(t *testing.T) {
	path := fmt.Sprintf("/admin/realms/%s/users", testRealm)
	for _, tc := range []struct {
		name  string
		users int
		count int // the realm user count, when it differs from users
		want  []string
	}{
		{name: "single page", users: 3, want: []string{
			path + "/count",
			path + "?briefRepresentation=true&first=0&max=3",
			path + "/count",
		}},
		{name: "count includes users the listing leaves out", users: 3, count: 5, want: []string{
			path + "/count",
			path + "?briefRepresentation=true&first=0&max=5",
		}},
		{name: "several pages", users: 250, want: []string{
			path + "/count",
			path + "?briefRepresentation=true&first=0&max=100",
			path + "?briefRepresentation=true&first=99&max=101",
			path + "?briefRepresentation=true&first=199&max=51",
			path + "/count",
		}},
		{name: "exact pages", users: 200, want: []string{
			path + "/count",
			path + "?briefRepresentation=true&first=0&max=100",
			path + "?briefRepresentation=true&first=99&max=101",
			path + "/count",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			realm := &changingRealm{users: numberedRealmUsers(tc.users), extraCount: max(tc.count-tc.users, 0)}
			got, err := NewClient(realm.server(t).URL, testRealm, testAdminClientID, testAdminSecret).ListRealmUsers(t.Context())
			if err != nil {
				t.Fatalf("ListRealmUsers: %v", err)
			}
			if len(got) != tc.users {
				t.Fatalf("got %d users, want %d", len(got), tc.users)
			}
			if strings.Join(realm.served, "\n") != strings.Join(tc.want, "\n") {
				t.Fatalf("admin requests = %q, want %q", realm.served, tc.want)
			}
		})
	}
}

// TestListRealmUsers_ShortListingAcrossPagesIsAccepted covers a multi-page
// realm whose count includes users the listing leaves out (Keycloak
// service-account users): the listing ends with a short page before the count
// and is published.
func TestListRealmUsers_ShortListingAcrossPagesIsAccepted(t *testing.T) {
	users := numberedRealmUsers(150)
	mux := http.NewServeMux()
	mux.HandleFunc(fmt.Sprintf("/realms/%s/protocol/openid-connect/token", testRealm), func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "t", "expires_in": 300})
	})
	mux.HandleFunc(fmt.Sprintf("/admin/realms/%s/users/count", testRealm), func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("160"))
	})
	mux.HandleFunc(fmt.Sprintf("/admin/realms/%s/users", testRealm), func(w http.ResponseWriter, req *http.Request) {
		first, _ := strconv.Atoi(req.URL.Query().Get("first"))
		pageMax, _ := strconv.Atoi(req.URL.Query().Get("max"))
		end := min(first+pageMax, len(users))
		_ = json.NewEncoder(w).Encode(users[min(first, len(users)):end])
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	got, err := NewClient(srv.URL, testRealm, testAdminClientID, testAdminSecret).ListRealmUsers(t.Context())
	if err != nil {
		t.Fatalf("ListRealmUsers: %v", err)
	}
	if len(got) != 150 {
		t.Fatalf("got %d users, want 150", len(got))
	}
}

// TestListRealmUsers_ChangeBeforeTheReadsIsConsistent covers GTW-ACC-09.03 on
// the success path: a realm change that completes before the refresh reads
// the realm, or after it, does not make the listing inconsistent, and every
// user is listed exactly once.
func TestListRealmUsers_ChangeBeforeTheReadsIsConsistent(t *testing.T) {
	realm := &changingRealm{users: numberedRealmUsers(250)}
	client := NewClient(realm.server(t).URL, testRealm, testAdminClientID, testAdminSecret)
	if _, err := client.ListRealmUsers(t.Context()); err != nil {
		t.Fatalf("first ListRealmUsers: %v", err)
	}
	realm.mu.Lock()
	realm.users = append(realm.users[5:], keycloakUser{ID: "sub-zz", Username: "zz-new"})
	realm.mu.Unlock()
	got, err := client.ListRealmUsers(t.Context())
	if err != nil {
		t.Fatalf("second ListRealmUsers: %v", err)
	}
	if len(got) != 246 {
		t.Fatalf("got %d users, want 246", len(got))
	}
	seen := map[string]bool{}
	for _, u := range got {
		if seen[u.Subject] {
			t.Fatalf("user %s listed twice", u.Username)
		}
		seen[u.Subject] = true
	}
}
