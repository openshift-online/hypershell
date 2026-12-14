package keycloak

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	scopeTestGatewayClientID = "GwClient1"
	scopeTestGatewayUUID     = "gateway-uuid"
	scopeTestAccountClientID = "hs-psa-AbC123"
	scopeTestAccountUUID     = "account-client-uuid"
	scopeTestAccountUser     = "service-account-hs-psa-abc123"
	scopeTestAccountUserUUID = "account-user-uuid"
	scopeTestScopeUUID       = "scope-uuid"
)

// scopeFake is a small Keycloak admin API holding one gateway client, one
// platform service-account client and at most one gateway scope.
type scopeFake struct {
	t *testing.T
	// scope is nil until the client creates it.
	scope       *clientScope
	mappers     []protocolMapper
	scopeRoles  scopeRoleMappings
	linked      bool
	scopeDelete int
	// accountUserUUID is the user the account client reports as its own.
	accountUserUUID string
}

func newScopeFake(t *testing.T) (*Client, *scopeFake) {
	t.Helper()
	fake := &scopeFake{t: t, accountUserUUID: scopeTestAccountUserUUID}
	server := httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(server.Close)
	return NewClient(server.URL, testRealm, testAdminClientID, testAdminSecret), fake
}

func (f *scopeFake) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	admin := "/admin/realms/" + testRealm
	path := strings.TrimPrefix(r.URL.Path, admin)
	scopeBase := "/client-scopes/" + scopeTestScopeUUID
	write := func(value any) { _ = json.NewEncoder(w).Encode(value) }
	switch {
	case strings.HasSuffix(r.URL.Path, "/protocol/openid-connect/token"):
		writeTokenResponse(f.t, w, "fake-token")
	case path == "/clients" && r.URL.Query().Get("search") == "true":
		// A substring search returns near matches too.
		write([]keycloakClient{
			{ID: "other-uuid", ClientID: scopeTestAccountClientID + "x"},
			{ID: scopeTestAccountUUID, ClientID: scopeTestAccountClientID},
		})
	case path == "/clients":
		if r.URL.Query().Get("clientId") == scopeTestGatewayClientID {
			write([]keycloakClient{{ID: scopeTestGatewayUUID, ClientID: scopeTestGatewayClientID}})
			return
		}
		write([]keycloakClient{})
	case path == "/clients/"+scopeTestAccountUUID+"/service-account-user":
		write(keycloakUser{ID: f.accountUserUUID, Username: scopeTestAccountUser})
	case path == "/users":
		if r.URL.Query().Get("username") == scopeTestAccountUser {
			write([]keycloakUser{{ID: scopeTestAccountUserUUID, Username: scopeTestAccountUser}})
			return
		}
		write([]keycloakUser{})
	case strings.HasPrefix(path, "/clients/"+scopeTestGatewayUUID+"/roles/"):
		name := strings.TrimPrefix(path, "/clients/"+scopeTestGatewayUUID+"/roles/")
		write(keycloakRole{ID: "role-" + name, Name: name})
	case path == "/client-scopes" && r.Method == http.MethodGet:
		if f.scope == nil {
			write([]clientScope{})
			return
		}
		write([]clientScope{*f.scope})
	case path == "/client-scopes" && r.Method == http.MethodPost:
		var created clientScope
		_ = json.NewDecoder(r.Body).Decode(&created)
		created.ID = scopeTestScopeUUID
		f.scope = &created
		w.WriteHeader(http.StatusCreated)
	case path == scopeBase && r.Method == http.MethodPut:
		var updated clientScope
		_ = json.NewDecoder(r.Body).Decode(&updated)
		f.scope = &updated
		w.WriteHeader(http.StatusNoContent)
	case path == scopeBase && r.Method == http.MethodDelete:
		f.scope = nil
		f.scopeDelete++
		w.WriteHeader(http.StatusNoContent)
	case path == scopeBase+"/protocol-mappers/models" && r.Method == http.MethodGet:
		write(f.mappers)
	case path == scopeBase+"/protocol-mappers/models" && r.Method == http.MethodPost:
		var mapper protocolMapper
		_ = json.NewDecoder(r.Body).Decode(&mapper)
		mapper.ID = "mapper-" + mapper.Name
		f.mappers = append(f.mappers, mapper)
		w.WriteHeader(http.StatusCreated)
	case path == scopeBase+"/scope-mappings" && r.Method == http.MethodGet:
		write(f.scopeRoles)
	case path == scopeBase+"/scope-mappings/realm" && r.Method == http.MethodDelete:
		f.scopeRoles.RealmMappings = nil
		w.WriteHeader(http.StatusNoContent)
	case strings.HasPrefix(path, scopeBase+"/scope-mappings/clients/"):
		clientUUID := strings.TrimPrefix(path, scopeBase+"/scope-mappings/clients/")
		var roles []keycloakRole
		_ = json.NewDecoder(r.Body).Decode(&roles)
		f.changeScopeRoles(r.Method, clientUUID, roles)
		w.WriteHeader(http.StatusNoContent)
	case path == "/clients/"+scopeTestAccountUUID+"/optional-client-scopes/"+scopeTestScopeUUID:
		f.linked = r.Method == http.MethodPut
		w.WriteHeader(http.StatusNoContent)
	default:
		f.t.Errorf("unexpected Keycloak request: %s %s", r.Method, r.URL.String())
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *scopeFake) changeScopeRoles(method, clientUUID string, roles []keycloakRole) {
	if f.scopeRoles.ClientMappings == nil {
		f.scopeRoles.ClientMappings = map[string]struct {
			ID       string         `json:"id"`
			Mappings []keycloakRole `json:"mappings"`
		}{}
	}
	entry := f.scopeRoles.ClientMappings[clientUUID]
	entry.ID = clientUUID
	if method == http.MethodPost {
		entry.Mappings = append(entry.Mappings, roles...)
	} else {
		kept := entry.Mappings[:0]
		for _, current := range entry.Mappings {
			removed := false
			for _, role := range roles {
				removed = removed || role.Name == current.Name
			}
			if !removed {
				kept = append(kept, current)
			}
		}
		entry.Mappings = kept
	}
	if len(entry.Mappings) == 0 {
		delete(f.scopeRoles.ClientMappings, clientUUID)
		return
	}
	f.scopeRoles.ClientMappings[clientUUID] = entry
}

func (f *scopeFake) roleNames(clientUUID string) []string {
	var names []string
	for _, role := range f.scopeRoles.ClientMappings[clientUUID].Mappings {
		names = append(names, role.Name)
	}
	return names
}

func TestLinkGatewayScopeCreatesScopeAndLinksAccount(t *testing.T) {
	client, fake := newScopeFake(t)

	if err := client.LinkGatewayScope(t.Context(), scopeTestGatewayClientID, scopeTestAccountUser); err != nil {
		t.Fatalf("LinkGatewayScope: %v", err)
	}

	if fake.scope == nil || fake.scope.Name != "hs-gw-"+scopeTestGatewayClientID {
		t.Fatalf("scope = %+v, want hs-gw-%s", fake.scope, scopeTestGatewayClientID)
	}
	if fake.scope.Attributes[gatewayScopeManagedAttribute] != "true" {
		t.Errorf("scope is not marked as managed: %v", fake.scope.Attributes)
	}
	if got, want := len(fake.mappers), len(desiredGatewayProtocolMappers(scopeTestGatewayClientID)); got != want {
		t.Errorf("scope has %d mappers, want %d", got, want)
	}
	if got := fake.roleNames(scopeTestGatewayUUID); !equalStrings(got, gatewayScopeRoles) {
		t.Errorf("scope roles = %v, want %v", got, gatewayScopeRoles)
	}
	if !fake.linked {
		t.Error("scope was not linked to the account client")
	}

	// A second run finds everything in place and changes nothing.
	mappersBefore := len(fake.mappers)
	if err := client.LinkGatewayScope(t.Context(), scopeTestGatewayClientID, scopeTestAccountUser); err != nil {
		t.Fatalf("second LinkGatewayScope: %v", err)
	}
	if len(fake.mappers) != mappersBefore || len(fake.roleNames(scopeTestGatewayUUID)) != len(gatewayScopeRoles) {
		t.Errorf("second run changed the scope: %d mappers, roles %v", len(fake.mappers), fake.roleNames(scopeTestGatewayUUID))
	}
}

func TestLinkGatewayScopeRemovesRolesOfOtherClients(t *testing.T) {
	client, fake := newScopeFake(t)
	scope := desiredGatewayScope(scopeTestGatewayClientID)
	scope.ID = scopeTestScopeUUID
	fake.scope = &scope
	fake.scopeRoles.RealmMappings = []keycloakRole{{ID: "realm-role", Name: "gateway:creator"}}
	fake.changeScopeRoles(http.MethodPost, "other-gateway-uuid", []keycloakRole{{ID: "x", Name: "openshell-admin"}})

	if err := client.LinkGatewayScope(t.Context(), scopeTestGatewayClientID, scopeTestAccountUser); err != nil {
		t.Fatalf("LinkGatewayScope: %v", err)
	}

	if len(fake.scopeRoles.RealmMappings) != 0 {
		t.Errorf("realm roles left on the scope: %v", fake.scopeRoles.RealmMappings)
	}
	if got := fake.roleNames("other-gateway-uuid"); len(got) != 0 {
		t.Errorf("roles of another gateway left on the scope: %v", got)
	}
}

func TestLinkGatewayScopeRefusesForeignScope(t *testing.T) {
	client, fake := newScopeFake(t)
	fake.scope = &clientScope{ID: scopeTestScopeUUID, Name: GatewayScopeName(scopeTestGatewayClientID), Protocol: "openid-connect"}

	err := client.LinkGatewayScope(t.Context(), scopeTestGatewayClientID, scopeTestAccountUser)
	if err == nil || !strings.Contains(err.Error(), "not managed by HyperShell") {
		t.Fatalf("error = %v, want a refusal to adopt the scope", err)
	}
	if fake.linked {
		t.Error("a scope HyperShell does not manage was linked")
	}
}

func TestLinkGatewayScopeRefusesClientOfAnotherUser(t *testing.T) {
	client, fake := newScopeFake(t)
	fake.accountUserUUID = "someone-else"

	err := client.LinkGatewayScope(t.Context(), scopeTestGatewayClientID, scopeTestAccountUser)
	var notFound *ClientNotFoundError
	if !errors.As(err, &notFound) {
		t.Fatalf("error = %v, want ClientNotFoundError", err)
	}
	if fake.linked {
		t.Error("scope was linked to a client the user does not own")
	}
}

func TestLinkGatewayScopeRefusesOrdinaryUser(t *testing.T) {
	client, _ := newScopeFake(t)
	// The fake fails the test on any request: the name alone decides.
	_, err := client.platformServiceAccountClientUUID(t.Context(), "alice")
	if err == nil || !strings.Contains(err.Error(), "not a platform service account") {
		t.Fatalf("error = %v, want a refusal", err)
	}
}

func TestUnlinkGatewayScope(t *testing.T) {
	client, fake := newScopeFake(t)

	// No scope yet: nothing to unlink, and no error.
	if err := client.UnlinkGatewayScope(t.Context(), scopeTestGatewayClientID, scopeTestAccountUser); err != nil {
		t.Fatalf("UnlinkGatewayScope without a scope: %v", err)
	}

	if err := client.LinkGatewayScope(t.Context(), scopeTestGatewayClientID, scopeTestAccountUser); err != nil {
		t.Fatalf("LinkGatewayScope: %v", err)
	}
	if err := client.UnlinkGatewayScope(t.Context(), scopeTestGatewayClientID, scopeTestAccountUser); err != nil {
		t.Fatalf("UnlinkGatewayScope: %v", err)
	}
	if fake.linked {
		t.Error("scope is still linked after unlink")
	}
	if fake.scope == nil {
		t.Error("unlink deleted the scope; other accounts may still use it")
	}
}

func TestDeleteGatewayScope(t *testing.T) {
	client, fake := newScopeFake(t)

	if err := client.DeleteGatewayScope(t.Context(), scopeTestGatewayClientID); err != nil {
		t.Fatalf("DeleteGatewayScope without a scope: %v", err)
	}

	fake.scope = &clientScope{ID: scopeTestScopeUUID, Name: GatewayScopeName(scopeTestGatewayClientID)}
	if err := client.DeleteGatewayScope(t.Context(), scopeTestGatewayClientID); err == nil {
		t.Fatal("deleted a scope HyperShell does not manage")
	}

	scope := desiredGatewayScope(scopeTestGatewayClientID)
	scope.ID = scopeTestScopeUUID
	fake.scope = &scope
	if err := client.DeleteGatewayScope(t.Context(), scopeTestGatewayClientID); err != nil {
		t.Fatalf("DeleteGatewayScope: %v", err)
	}
	if fake.scope != nil || fake.scopeDelete != 1 {
		t.Errorf("scope = %+v after delete, deletes = %d", fake.scope, fake.scopeDelete)
	}
}
