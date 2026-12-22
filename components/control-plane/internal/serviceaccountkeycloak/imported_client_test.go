package serviceaccountkeycloak

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
)

const (
	importedTestAccountID = "35GtY7Example"
	importedTestClientID  = "hs-psa-35GtY7Example"
	importedTestSubject   = "system:serviceaccount:hypershell-psa:hs-psa-35gty7example"
	importedCreatorRoleID = "creator-role-id"
)

type importedFakeClient struct {
	rep      kcClient
	defaults []string // scope IDs
	optional []string // scope IDs
	userID   string
}

type importedFakeScope struct {
	rep         kcClientScope
	mappers     map[string]kcScopeMapper
	realmRoles  []kcRole
	clientRoles map[string][]kcRole // client UUID -> roles
}

// importedKeycloak is a fake Keycloak admin API with several clients and
// client scopes, for the imported-account client lifecycle.
type importedKeycloak struct {
	t      *testing.T
	server *httptest.Server

	mu     sync.Mutex
	nextID int
	// idpRefusal, when set, is the 400 Bad Request body of every client create
	// and update, like a realm without the kubernetes identity provider.
	idpRefusal string
	// updateRefusal, when set, is the 400 Bad Request body of every client
	// update only, like a Keycloak that accepts the create and refuses a later
	// write of the same representation.
	updateRefusal  string
	idpRequests    int
	searchAllowed  bool
	clients        map[string]*importedFakeClient
	scopes         map[string]*importedFakeScope
	userRealmRoles map[string][]kcRole
	writes         []string
	// requests records every admin request, reads included, in order.
	requests       []string
	secretRequests int
	clientGrants   int
	failMatch      func(method, path string) bool
	searchQueries  []string
	// relinkScopeID, when set, is a realm client scope that Keycloak links as
	// a default client scope each time it accepts a write of the client
	// representation with serviceAccountsEnabled true, like the built-in
	// service_account scope (PLAT-PSA-29.22).
	relinkScopeID string
	// relinkRemovals is the number of removals of the relinkScopeID link after
	// which Keycloak links the scope again at once.
	relinkRemovals int
}

func newImportedKeycloak(t *testing.T) *importedKeycloak {
	t.Helper()
	f := &importedKeycloak{
		t: t, searchAllowed: true,
		clients: map[string]*importedFakeClient{}, scopes: map[string]*importedFakeScope{},
		userRealmRoles: map[string][]kcRole{},
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.serveHTTP))
	t.Cleanup(f.server.Close)
	return f
}

func (f *importedKeycloak) client() *Client {
	return NewClient(f.server.URL, "realm", "provisioner", "admin-secret")
}

func (f *importedKeycloak) spec() ImportedClientSpec {
	return ImportedClientSpec{
		AccountID: importedTestAccountID, DisplayName: "fullsend-hosted", Subject: importedTestSubject,
		Enabled: true, ExpectedIssuer: f.server.URL + "/realms/realm",
	}
}

func (f *importedKeycloak) id(prefix string) string {
	f.nextID++
	return fmt.Sprintf("%s-%d", prefix, f.nextID)
}

func (f *importedKeycloak) scopeByName(name string) *importedFakeScope {
	for _, scope := range f.scopes {
		if scope.rep.Name == name {
			return scope
		}
	}
	return nil
}

func (f *importedKeycloak) clientByClientID(clientID string) *importedFakeClient {
	for _, client := range f.clients {
		if client.rep.ClientID == clientID {
			return client
		}
	}
	return nil
}

// addClient stores a client directly, without a recorded write.
func (f *importedKeycloak) addClient(rep kcClient, optional ...string) *importedFakeClient {
	f.mu.Lock()
	defer f.mu.Unlock()
	rep.ID = f.id("client")
	client := &importedFakeClient{rep: rep, userID: f.id("user"), optional: optional}
	f.clients[rep.ID] = client
	return client
}

func (f *importedKeycloak) resetWrites() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes = nil
}

func (f *importedKeycloak) writeLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.writes)
}

// assertDefaultScopeRemovedBeforeReadBack checks that, after the last write
// of the client representation, the control plane removes the default client
// scope link before it reads the client back (PLAT-PSA-29, Default client
// scopes). The read-back can remove a link once more, so a removal in the
// read-back alone does not show that the convergence ran after the last write.
func (f *importedKeycloak) assertDefaultScopeRemovedBeforeReadBack(t *testing.T, clientUUID string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	clientPath := "/admin/realms/realm/clients/" + clientUUID
	removal := "DELETE " + clientPath + "/default-client-scopes/" + f.relinkScopeID
	last := -1
	for i, request := range f.requests {
		if request == "PUT "+clientPath {
			last = i
		}
	}
	if last < 0 {
		t.Fatalf("no write of the client representation in %v", f.requests)
	}
	for _, request := range f.requests[last+1:] {
		switch request {
		case removal:
			return
		case "GET " + clientPath:
			t.Fatalf("the client was read back before the default client scope was removed after the last write: %v", f.requests[last:])
		}
	}
	t.Fatalf("no default client scope removal after the last write: %v", f.requests[last:])
}

func (f *importedKeycloak) scopeNames(ids []string) []string {
	names := []string{}
	for _, id := range ids {
		if scope, ok := f.scopes[id]; ok {
			names = append(names, scope.rep.Name)
		} else {
			names = append(names, id)
		}
	}
	slices.Sort(names)
	return names
}

func (f *importedKeycloak) scopeList(ids []string) []kcClientScope {
	out := []kcClientScope{}
	for _, id := range ids {
		if scope, ok := f.scopes[id]; ok {
			out = append(out, kcClientScope{ID: id, Name: scope.rep.Name})
		}
	}
	return out
}

func (f *importedKeycloak) write(w http.ResponseWriter, value any) {
	if err := json.NewEncoder(w).Encode(value); err != nil {
		f.t.Errorf("encode response: %v", err)
	}
}

func (f *importedKeycloak) decode(r *http.Request, target any) {
	if err := json.NewDecoder(r.Body).Decode(target); err != nil {
		f.t.Errorf("decode %s %s: %v", r.Method, r.URL.Path, err)
	}
}

func (f *importedKeycloak) serveHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/realms/realm/protocol/openid-connect/token" {
		body, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(body))
		if form.Get("client_id") == "provisioner" {
			f.write(w, map[string]any{"access_token": "admin-token", "expires_in": 300})
			return
		}
		f.clientGrants++
		http.Error(w, `{"error":"invalid_client"}`, http.StatusUnauthorized)
		return
	}
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)
	if r.Method != http.MethodGet {
		f.writes = append(f.writes, r.Method+" "+r.URL.Path)
	}
	path := strings.TrimPrefix(r.URL.Path, "/admin/realms/realm")
	if f.failMatch != nil && f.failMatch(r.Method, path) {
		http.Error(w, "injected failure", http.StatusInternalServerError)
		return
	}
	if strings.HasSuffix(path, "/client-secret") {
		f.secretRequests++
		f.write(w, map[string]string{"value": "stored-secret"})
		return
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	notFound := func() { http.Error(w, "not found", http.StatusNotFound) }
	switch {
	case parts[0] == "identity-provider":
		// The control plane needs no identity-provider role (PLAT-PSA-29).
		f.idpRequests++
		f.t.Errorf("request to an identity-provider endpoint: %s %s", r.Method, r.URL.Path)
		http.Error(w, `{"error":"HTTP 403 Forbidden"}`, http.StatusForbidden)
	case parts[0] == "client-scopes":
		f.serveScopes(w, r, parts)
	case parts[0] == "clients":
		f.serveClients(w, r, parts)
	case parts[0] == "users" && len(parts) == 4 && parts[2] == "role-mappings" && parts[3] == "realm":
		subject := parts[1]
		switch r.Method {
		case http.MethodGet:
			f.write(w, append([]kcRole{}, f.userRealmRoles[subject]...))
		case http.MethodPost:
			var roles []kcRole
			f.decode(r, &roles)
			f.userRealmRoles[subject] = append(f.userRealmRoles[subject], roles...)
			w.WriteHeader(http.StatusNoContent)
		case http.MethodDelete:
			var roles []kcRole
			f.decode(r, &roles)
			f.userRealmRoles[subject] = slices.DeleteFunc(f.userRealmRoles[subject], func(role kcRole) bool {
				return slices.ContainsFunc(roles, func(remove kcRole) bool { return remove.Name == role.Name })
			})
			w.WriteHeader(http.StatusNoContent)
		}
	default:
		f.t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
		notFound()
	}
}

func (f *importedKeycloak) serveScopes(w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) == 1 {
		switch r.Method {
		case http.MethodGet:
			out := []kcClientScope{}
			for _, scope := range f.scopes {
				out = append(out, scope.rep)
			}
			f.write(w, out)
		case http.MethodPost:
			var rep kcClientScope
			f.decode(r, &rep)
			if f.scopeByName(rep.Name) != nil {
				w.WriteHeader(http.StatusConflict)
				return
			}
			rep.ID = f.id("scope")
			f.scopes[rep.ID] = &importedFakeScope{rep: rep, mappers: map[string]kcScopeMapper{}, clientRoles: map[string][]kcRole{}}
			w.WriteHeader(http.StatusCreated)
		}
		return
	}
	scope, ok := f.scopes[parts[1]]
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	rest := strings.Join(parts[2:], "/")
	switch {
	case rest == "" && r.Method == http.MethodPut:
		var rep kcClientScope
		f.decode(r, &rep)
		scope.rep = rep
		w.WriteHeader(http.StatusNoContent)
	case rest == "protocol-mappers/models" && r.Method == http.MethodGet:
		out := []kcScopeMapper{}
		for _, mapper := range scope.mappers {
			out = append(out, mapper)
		}
		f.write(w, out)
	case rest == "protocol-mappers/models" && r.Method == http.MethodPost:
		var mapper kcScopeMapper
		f.decode(r, &mapper)
		mapper.ID = f.id("mapper")
		scope.mappers[mapper.ID] = mapper
		w.WriteHeader(http.StatusCreated)
	case strings.HasPrefix(rest, "protocol-mappers/models/"):
		id := parts[len(parts)-1]
		if r.Method == http.MethodDelete {
			delete(scope.mappers, id)
		} else {
			var mapper kcScopeMapper
			f.decode(r, &mapper)
			scope.mappers[id] = mapper
		}
		w.WriteHeader(http.StatusNoContent)
	case rest == "scope-mappings" && r.Method == http.MethodGet:
		clientMappings := map[string]any{}
		for clientUUID, roles := range scope.clientRoles {
			if len(roles) > 0 {
				clientMappings[clientUUID] = map[string]any{"id": clientUUID, "mappings": roles}
			}
		}
		f.write(w, map[string]any{"realmMappings": scope.realmRoles, "clientMappings": clientMappings})
	case rest == "scope-mappings/realm/available" && r.Method == http.MethodGet:
		f.write(w, []kcRole{{ID: importedCreatorRoleID, Name: PlatformServiceAccountRole}, {ID: "admin-role-id", Name: platformAdminRole}})
	case rest == "scope-mappings/realm":
		var roles []kcRole
		f.decode(r, &roles)
		if r.Method == http.MethodPost {
			scope.realmRoles = append(scope.realmRoles, roles...)
		} else {
			scope.realmRoles = slices.DeleteFunc(scope.realmRoles, func(role kcRole) bool {
				return slices.ContainsFunc(roles, func(remove kcRole) bool { return remove.Name == role.Name })
			})
		}
		w.WriteHeader(http.StatusNoContent)
	case len(parts) == 5 && parts[2] == "scope-mappings" && parts[3] == "clients" && r.Method == http.MethodDelete:
		delete(scope.clientRoles, parts[4])
		w.WriteHeader(http.StatusNoContent)
	default:
		f.t.Errorf("unexpected scope request %s %s", r.Method, r.URL.Path)
		http.Error(w, "not found", http.StatusNotFound)
	}
}

func (f *importedKeycloak) serveClients(w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) == 1 {
		switch r.Method {
		case http.MethodGet:
			query := r.URL.Query()
			if clientID := query.Get("clientId"); clientID != "" {
				out := []kcClient{}
				if client := f.clientByClientID(clientID); client != nil {
					out = append(out, client.rep)
				}
				f.write(w, out)
				return
			}
			out := []kcClient{}
			if q := query.Get("q"); q != "" {
				f.searchQueries = append(f.searchQueries, q)
				if !f.searchAllowed {
					http.Error(w, `{"error":"Attribute not allowed for search"}`, http.StatusBadRequest)
					return
				}
				key, value, _ := strings.Cut(q, ":")
				for _, client := range f.clients {
					if client.rep.Attributes[key] == value {
						out = append(out, client.rep)
					}
				}
			} else {
				for _, client := range f.clients {
					out = append(out, client.rep)
				}
			}
			slices.SortFunc(out, func(a, b kcClient) int { return strings.Compare(a.ID, b.ID) })
			f.write(w, out)
		case http.MethodPost:
			var rep kcClient
			f.decode(r, &rep)
			if f.idpRefusal != "" {
				http.Error(w, f.idpRefusal, http.StatusBadRequest)
				return
			}
			if f.clientByClientID(rep.ClientID) != nil {
				w.WriteHeader(http.StatusConflict)
				return
			}
			rep.ID = f.id("client")
			rep.DefaultClientScopes, rep.OptionalClientScopes = nil, nil
			f.clients[rep.ID] = &importedFakeClient{rep: rep, userID: f.id("user")}
			f.relinkOnWrite(f.clients[rep.ID])
			// Keycloak gives a new service-account user the default realm roles.
			f.userRealmRoles[f.clients[rep.ID].userID] = []kcRole{{ID: "default-role-id", Name: "default-roles-realm"}}
			w.Header().Set("Location", f.server.URL+"/admin/realms/realm/clients/"+rep.ID)
			w.WriteHeader(http.StatusCreated)
		}
		return
	}
	client, ok := f.clients[parts[1]]
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	rest := strings.Join(parts[2:], "/")
	switch {
	case rest == "" && r.Method == http.MethodGet:
		f.write(w, client.rep)
	case rest == "" && r.Method == http.MethodPut:
		var raw map[string]any
		f.decode(r, &raw)
		if f.idpRefusal != "" {
			http.Error(w, f.idpRefusal, http.StatusBadRequest)
			return
		}
		if f.updateRefusal != "" {
			http.Error(w, f.updateRefusal, http.StatusBadRequest)
			return
		}
		encoded, _ := json.Marshal(raw)
		var rep kcClient
		if err := json.Unmarshal(encoded, &rep); err != nil {
			f.t.Errorf("decode client update: %v", err)
		}
		rep.ID = client.rep.ID
		client.rep = rep
		f.relinkOnWrite(client)
		w.WriteHeader(http.StatusNoContent)
	case rest == "" && r.Method == http.MethodDelete:
		delete(f.clients, client.rep.ID)
		w.WriteHeader(http.StatusNoContent)
	case rest == "service-account-user":
		f.write(w, map[string]string{"id": client.userID, "username": "service-account-" + strings.ToLower(client.rep.ClientID)})
	case rest == "default-client-scopes" && r.Method == http.MethodGet:
		f.write(w, f.scopeList(client.defaults))
	case rest == "optional-client-scopes" && r.Method == http.MethodGet:
		f.write(w, f.scopeList(client.optional))
	case len(parts) == 4 && parts[2] == "default-client-scopes" && r.Method == http.MethodDelete:
		client.defaults = slices.DeleteFunc(client.defaults, func(id string) bool { return id == parts[3] })
		if parts[3] == f.relinkScopeID && f.relinkRemovals > 0 {
			f.relinkRemovals--
			client.defaults = append(client.defaults, parts[3])
		}
		w.WriteHeader(http.StatusNoContent)
	case len(parts) == 4 && parts[2] == "optional-client-scopes" && r.Method == http.MethodPut:
		if !slices.Contains(client.optional, parts[3]) {
			client.optional = append(client.optional, parts[3])
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		f.t.Errorf("unexpected client request %s %s", r.Method, r.URL.Path)
		http.Error(w, "not found", http.StatusNotFound)
	}
}

// relinkOnWrite links relinkScopeID as a default client scope of a client
// with service accounts enabled, as Keycloak does with its built-in
// service_account scope on every accepted write of the representation.
func (f *importedKeycloak) relinkOnWrite(client *importedFakeClient) {
	if f.relinkScopeID == "" || !client.rep.ServiceAccountsEnabled || slices.Contains(client.defaults, f.relinkScopeID) {
		return
	}
	client.defaults = append(client.defaults, f.relinkScopeID)
}

// addBuiltInScopes adds Keycloak's built-in realm client scopes service_account,
// basic, and organization, and makes Keycloak link service_account on each
// client write. relinkRemovals is the number of removals after which Keycloak
// links it again.
func (f *importedKeycloak) addBuiltInScopes(relinkRemovals int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, name := range []string{builtInServiceAccountScope, "basic", "organization"} {
		f.scopes[name] = &importedFakeScope{
			rep:     kcClientScope{ID: name, Name: name, Protocol: "openid-connect"},
			mappers: map[string]kcScopeMapper{}, clientRoles: map[string][]kcRole{},
		}
	}
	f.relinkScopeID = builtInServiceAccountScope
	f.relinkRemovals = relinkRemovals
}

func assertImportedClientConfiguration(t *testing.T, f *importedKeycloak, client *importedFakeClient, enabled bool) {
	t.Helper()
	// The spec of the fake leaves AccessTokenLifespanSeconds zero, so the
	// client gets the default of PLAT-PSA-29.
	assertImportedClientConfigurationWithLifespan(t, f, client, enabled, "175")
}

func assertImportedClientConfigurationWithLifespan(t *testing.T, f *importedKeycloak, client *importedFakeClient, enabled bool, lifespan string) {
	t.Helper()
	rep := client.rep
	if rep.ClientID != importedTestClientID || rep.ClientAuthenticatorType != FederatedJWTAuthenticator || rep.Enabled != enabled {
		t.Errorf("client = clientId %q authenticator %q enabled %v", rep.ClientID, rep.ClientAuthenticatorType, rep.Enabled)
	}
	if rep.PublicClient || !rep.ServiceAccountsEnabled || rep.StandardFlowEnabled || rep.ImplicitFlowEnabled ||
		rep.DirectAccessGrantsEnabled || rep.FullScopeAllowed {
		t.Errorf("client flags = %#v", rep)
	}
	want := map[string]string{
		jwtCredentialIssuerAttribute: "kubernetes", jwtCredentialSubAttribute: importedTestSubject,
		ImportedOriginAttribute: "imported", platformManagedAttribute: "true",
		platformServiceAccountIDAttribute: importedTestAccountID, accessTokenLifespanAttribute: lifespan,
	}
	for key, value := range want {
		if rep.Attributes[key] != value {
			t.Errorf("attribute %s = %q, want %q", key, rep.Attributes[key], value)
		}
	}
	if len(client.defaults) != 0 {
		t.Errorf("default client scopes = %v, want none", f.scopeNames(client.defaults))
	}
	for _, name := range []string{ManagementScopeName, TelemetryScopeName} {
		if !slices.Contains(f.scopeNames(client.optional), name) {
			t.Errorf("optional client scopes = %v, want %s", f.scopeNames(client.optional), name)
		}
	}
}

// Verifies: PLAT-PSA-29.01
func TestConvergeImportedClientCreatesFederatedClientWithoutSecret(t *testing.T) {
	f := newImportedKeycloak(t)
	result, err := f.client().ConvergeImportedClient(t.Context(), f.spec())
	if err != nil {
		t.Fatalf("ConvergeImportedClient() error = %v", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	client := f.clientByClientID(importedTestClientID)
	if client == nil {
		t.Fatal("client was not created")
	}
	assertImportedClientConfiguration(t, f, client, true)
	if !result.Created || !result.Changed || result.ClientUUID != client.rep.ID || result.ClientID != importedTestClientID ||
		result.ServiceAccountUserID != client.userID || result.Username == "" {
		t.Errorf("result = %#v", result)
	}
	if f.secretRequests != 0 || f.clientGrants != 0 {
		t.Errorf("secret requests = %d, client grants = %d; want none", f.secretRequests, f.clientGrants)
	}
	if roles := f.userRealmRoles[client.userID]; len(roles) != 1 || roles[0].Name != PlatformServiceAccountRole {
		t.Errorf("service-account realm roles = %v, want only %s", roles, PlatformServiceAccountRole)
	}
	telemetry := f.scopeByName(TelemetryScopeName)
	if telemetry == nil || telemetry.rep.Attributes[scopeInTokenAttribute] != "true" || telemetry.rep.Attributes[scopeOnConsentAttribute] != "false" {
		t.Fatalf("telemetry scope = %#v", telemetry)
	}
	if len(telemetry.mappers) != 2 || len(telemetry.realmRoles) != 0 {
		t.Errorf("telemetry scope mappers = %v, realm roles = %v", telemetry.mappers, telemetry.realmRoles)
	}
	for _, mapper := range telemetry.mappers {
		switch mapper.ProtocolMapper {
		case "oidc-audience-mapper":
			if mapper.Config["included.custom.audience"] != TelemetryAudience || mapper.Config["access.token.claim"] != "true" {
				t.Errorf("telemetry audience mapper = %#v", mapper)
			}
		case "oidc-sub-mapper":
		default:
			t.Errorf("unexpected telemetry mapper %#v", mapper)
		}
	}
}

func TestConvergeImportedClientCreatesDisabledClient(t *testing.T) {
	f := newImportedKeycloak(t)
	spec := f.spec()
	spec.Enabled = false
	if _, err := f.client().ConvergeImportedClient(t.Context(), spec); err != nil {
		t.Fatalf("ConvergeImportedClient() error = %v", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	assertImportedClientConfiguration(t, f, f.clientByClientID(importedTestClientID), false)
}

// Verifies: PLAT-PSA-29.16
func TestConvergeImportedClientRepairsDriftAndSecondPassWritesNothing(t *testing.T) {
	f := newImportedKeycloak(t)
	client := f.client()
	spec := f.spec()
	spec.Enabled = false
	if _, err := client.ConvergeImportedClient(t.Context(), spec); err != nil {
		t.Fatalf("first ConvergeImportedClient() error = %v", err)
	}
	f.mu.Lock()
	created := f.clientByClientID(importedTestClientID)
	uuid := created.rep.ID
	created.rep.ClientAuthenticatorType = "client-secret"
	created.rep.Attributes[accessTokenLifespanAttribute] = "3600"
	delete(created.rep.Attributes, jwtCredentialSubAttribute)
	created.rep.Attributes["unrelated"] = "kept"
	created.rep.DirectAccessGrantsEnabled = true
	// Drift in the scope links: a default scope, a lost optional link, and a
	// gateway scope that the role-binding reconciler owns.
	f.scopes["gw-scope"] = &importedFakeScope{rep: kcClientScope{ID: "gw-scope", Name: "hs-gw-fs-123"}}
	f.scopes["profile"] = &importedFakeScope{rep: kcClientScope{ID: "profile", Name: "profile"}}
	telemetryID := f.scopeByName(TelemetryScopeName).rep.ID
	created.optional = slices.DeleteFunc(created.optional, func(id string) bool { return id == telemetryID })
	created.optional = append(created.optional, "gw-scope")
	created.defaults = []string{"profile"}
	f.mu.Unlock()
	f.resetWrites()

	result, err := client.ConvergeImportedClient(t.Context(), spec)
	if err != nil {
		t.Fatalf("repair ConvergeImportedClient() error = %v", err)
	}
	if result.Created || !result.Changed || result.ClientUUID != uuid {
		t.Errorf("repair result = %#v", result)
	}
	f.mu.Lock()
	repaired := f.clientByClientID(importedTestClientID)
	assertImportedClientConfiguration(t, f, repaired, false)
	if repaired.rep.Attributes["unrelated"] != "kept" {
		t.Error("repair dropped an attribute that HyperShell does not own")
	}
	if !slices.Contains(repaired.optional, "gw-scope") {
		t.Error("repair removed the gateway scope link")
	}
	if f.secretRequests != 0 || f.clientGrants != 0 {
		t.Errorf("secret requests = %d, client grants = %d; want none", f.secretRequests, f.clientGrants)
	}
	f.mu.Unlock()

	f.resetWrites()
	result, err = client.ConvergeImportedClient(t.Context(), spec)
	if err != nil {
		t.Fatalf("second ConvergeImportedClient() error = %v", err)
	}
	if result.Changed || result.Created {
		t.Errorf("second result = %#v, want no change", result)
	}
	if writes := f.writeLog(); len(writes) != 0 {
		t.Errorf("second pass wrote %v", writes)
	}
}

func TestConvergeImportedClientRefusesClientOfTheOtherOrigin(t *testing.T) {
	f := newImportedKeycloak(t)
	f.addClient(kcClient{
		ClientID: importedTestClientID, Enabled: true, ClientAuthenticatorType: "client-secret",
		Attributes: map[string]string{platformManagedAttribute: "true", platformServiceAccountIDAttribute: importedTestAccountID},
	})
	_, err := f.client().ConvergeImportedClient(t.Context(), f.spec())
	if !errors.Is(err, ErrOriginMismatch) {
		t.Fatalf("ConvergeImportedClient() error = %v, want ErrOriginMismatch", err)
	}
	if writes := f.writeLog(); len(writes) != 0 {
		t.Errorf("origin mismatch wrote %v", writes)
	}
}

// A client create that Keycloak refuses with an error that names the
// kubernetes identity provider or jwt.credential.issuer is
// ErrIdentityProviderMissing and leaves no client. The identity provider is
// never read.
// Verifies: PLAT-PSA-29.15
func TestConvergeImportedClientRefusedForTheKubernetesIdentityProvider(t *testing.T) {
	for _, body := range []string{
		`{"error":"invalid_input","error_description":"Identity provider 'kubernetes' not found"}`,
		`{"errorMessage":"Invalid value of jwt.credential.issuer"}`,
		`{"error":"unknown identityProvider kubernetes"}`,
	} {
		t.Run(body, func(t *testing.T) {
			f := newImportedKeycloak(t)
			f.idpRefusal = body
			_, err := f.client().ConvergeImportedClient(t.Context(), f.spec())
			if !errors.Is(err, ErrIdentityProviderMissing) {
				t.Fatalf("ConvergeImportedClient() error = %v, want ErrIdentityProviderMissing", err)
			}
			if errors.Is(err, ErrImportedClientWrite) {
				t.Fatalf("ConvergeImportedClient() error = %v; a refusal is a known outcome, not a pending write", err)
			}
			if !strings.Contains(err.Error(), `"kubernetes"`) {
				t.Errorf("error %q does not name the alias kubernetes", err)
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.clients) != 0 {
				t.Errorf("a refused create left clients %v", f.clients)
			}
			if f.idpRequests != 0 {
				t.Errorf("identity-provider requests = %d, want 0", f.idpRequests)
			}
		})
	}
}

// An existing client whose update Keycloak refuses with the identity-provider
// error is ErrIdentityProviderMissing, and the client stays.
// Verifies: PLAT-PSA-29.15
func TestConvergeImportedClientUpdateRefusedForTheKubernetesIdentityProvider(t *testing.T) {
	f := newImportedKeycloak(t)
	if _, err := f.client().ConvergeImportedClient(t.Context(), f.spec()); err != nil {
		t.Fatalf("first ConvergeImportedClient() error = %v", err)
	}
	disabled := f.spec()
	disabled.Enabled = false
	f.idpRefusal = `{"error":"invalid_input","error_description":"jwt.credential.issuer: identity provider kubernetes does not exist"}`
	_, err := f.client().ConvergeImportedClient(t.Context(), disabled)
	if !errors.Is(err, ErrIdentityProviderMissing) {
		t.Fatalf("ConvergeImportedClient() error = %v, want ErrIdentityProviderMissing", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.clientByClientID(importedTestClientID) == nil {
		t.Fatal("a refused update of an existing client deleted it")
	}
}

// A create that Keycloak accepts and whose final enable write it refuses with
// the identity-provider error is also ErrIdentityProviderMissing, and the
// partial client is deleted.
// Verifies: PLAT-PSA-29.15
func TestConvergeImportedClientEnableRefusedForTheKubernetesIdentityProvider(t *testing.T) {
	f := newImportedKeycloak(t)
	f.updateRefusal = `{"errorMessage":"Invalid value of jwt.credential.issuer"}`
	_, err := f.client().ConvergeImportedClient(t.Context(), f.spec())
	if !errors.Is(err, ErrIdentityProviderMissing) {
		t.Fatalf("ConvergeImportedClient() error = %v, want ErrIdentityProviderMissing", err)
	}
	if errors.Is(err, ErrImportedClientWrite) {
		t.Fatalf("ConvergeImportedClient() error = %v; a refusal is a known outcome, not a pending write", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.clients) != 0 {
		t.Errorf("a refused enable left clients %v", f.clients)
	}
	if f.idpRequests != 0 {
		t.Errorf("identity-provider requests = %d, want 0", f.idpRequests)
	}
}

// Any other refused client write is not the identity-provider outcome: it
// carries ErrImportedClientWrite (KeycloakClientPending in the reconciler).
// Verifies: PLAT-PSA-29.15
func TestConvergeImportedClientOtherRefusalIsAPendingWrite(t *testing.T) {
	for _, body := range []string{
		`{"error":"invalid_input","error_description":"Invalid redirect uri"}`,
		`{"errorMessage":"Client kubernetes-dashboard already uses that name"}`,
	} {
		t.Run(body, func(t *testing.T) {
			f := newImportedKeycloak(t)
			f.idpRefusal = body
			_, err := f.client().ConvergeImportedClient(t.Context(), f.spec())
			if errors.Is(err, ErrIdentityProviderMissing) {
				t.Fatalf("ConvergeImportedClient() error = %v; another refusal is not ErrIdentityProviderMissing", err)
			}
			if !errors.Is(err, ErrImportedClientWrite) {
				t.Fatalf("ConvergeImportedClient() error = %v, want ErrImportedClientWrite", err)
			}
		})
	}
}

func TestIdentityProviderRefusal(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   bool
	}{
		{http.StatusBadRequest, `{"error":"Identity Provider kubernetes not found"}`, true},
		{http.StatusBadRequest, `{"error":"identity-provider kubernetes missing"}`, true},
		{http.StatusBadRequest, `{"errorMessage":"invalid jwt.credential.issuer"}`, true},
		{http.StatusBadRequest, `{"error":"identity provider not found"}`, false},
		{http.StatusBadRequest, `{"error":"kubernetes"}`, false},
		{http.StatusBadRequest, `{"error":"kubernetes idp"}`, false},
		{http.StatusConflict, `{"error":"jwt.credential.issuer"}`, false},
		{http.StatusInternalServerError, `{"error":"identity provider kubernetes"}`, false},
	}
	for _, tc := range cases {
		if got := identityProviderRefusal(tc.status, []byte(tc.body)); got != tc.want {
			t.Errorf("identityProviderRefusal(%d, %s) = %v, want %v", tc.status, tc.body, got, tc.want)
		}
	}
}

// No path of the Keycloak port that the identity reconciler and the provisioner
// use makes a request to an identity-provider endpoint, so the administrator
// client needs no identity-provider role.
// Verifies: PLAT-PSA-29.21
func TestImportedIdentityPortMakesNoIdentityProviderRequest(t *testing.T) {
	f := newImportedKeycloak(t)
	c := f.client()
	ctx := t.Context()
	if err := c.EnsureTelemetryScope(ctx); err != nil {
		t.Fatalf("EnsureTelemetryScope() error = %v", err)
	}
	result, err := c.ConvergeImportedClient(ctx, f.spec())
	if err != nil {
		t.Fatalf("ConvergeImportedClient() create error = %v", err)
	}
	if _, err := c.ConvergeImportedClient(ctx, f.spec()); err != nil {
		t.Fatalf("ConvergeImportedClient() no-op error = %v", err)
	}
	disabled := f.spec()
	disabled.Enabled = false
	if _, err := c.ConvergeImportedClient(ctx, disabled); err != nil {
		t.Fatalf("ConvergeImportedClient() update error = %v", err)
	}
	if _, err := c.ListImportedClients(ctx); err != nil {
		t.Fatalf("ListImportedClients() error = %v", err)
	}
	if _, _, err := c.IsImportedClient(ctx, result.ClientUUID, importedTestAccountID); err != nil {
		t.Fatalf("IsImportedClient() error = %v", err)
	}
	if err := c.DeleteImportedClient(ctx, importedTestAccountID); err != nil {
		t.Fatalf("DeleteImportedClient() error = %v", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.idpRequests != 0 {
		t.Fatalf("identity-provider requests = %d, want 0", f.idpRequests)
	}
}

// Verifies: PLAT-PSA-03.02
func TestConvergeImportedClientDeletesTheClientItCreatedOnFailure(t *testing.T) {
	f := newImportedKeycloak(t)
	f.failMatch = func(method, path string) bool {
		return method == http.MethodPut && strings.Contains(path, "/optional-client-scopes/")
	}
	_, err := f.client().ConvergeImportedClient(t.Context(), f.spec())
	if err == nil {
		t.Fatal("ConvergeImportedClient() error = nil, want the injected failure")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.clients) != 0 {
		t.Fatalf("the created client remained after the failure: %v", err)
	}
	if f.scopeByName(ManagementScopeName) == nil || f.scopeByName(TelemetryScopeName) == nil {
		t.Error("cleanup deleted a shared scope")
	}
}

func TestConvergeImportedClientKeepsExistingClientOnFailure(t *testing.T) {
	f := newImportedKeycloak(t)
	client := f.client()
	if _, err := client.ConvergeImportedClient(t.Context(), f.spec()); err != nil {
		t.Fatalf("ConvergeImportedClient() error = %v", err)
	}
	f.mu.Lock()
	f.clientByClientID(importedTestClientID).optional = nil
	f.failMatch = func(method, path string) bool {
		return method == http.MethodPut && strings.Contains(path, "/optional-client-scopes/")
	}
	f.mu.Unlock()
	if _, err := client.ConvergeImportedClient(t.Context(), f.spec()); err == nil {
		t.Fatal("ConvergeImportedClient() error = nil, want the injected failure")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.clientByClientID(importedTestClientID) == nil {
		t.Error("an existing client was deleted after a failed repair")
	}
}

// Verifies: PLAT-PSA-29.04
func TestEnsureTelemetryScopeRemovesRoleMapperAndRoleScopeMappings(t *testing.T) {
	f := newImportedKeycloak(t)
	client := f.client()
	if err := client.EnsureTelemetryScope(t.Context()); err != nil {
		t.Fatalf("EnsureTelemetryScope() error = %v", err)
	}
	f.mu.Lock()
	scope := f.scopeByName(TelemetryScopeName)
	scope.mappers["injected"] = kcScopeMapper{ID: "injected", Name: "realm-roles", Protocol: "openid-connect", ProtocolMapper: "oidc-usermodel-realm-role-mapper"}
	scope.realmRoles = []kcRole{{ID: "admin-role-id", Name: platformAdminRole}}
	scope.clientRoles["gateway-uuid"] = []kcRole{{ID: "gw-role", Name: RoleAdmin}}
	f.mu.Unlock()

	if err := client.EnsureTelemetryScope(t.Context()); err != nil {
		t.Fatalf("EnsureTelemetryScope() error = %v", err)
	}
	f.mu.Lock()
	if len(scope.mappers) != 2 {
		t.Errorf("telemetry scope mappers = %v, want the audience and subject mappers", scope.mappers)
	}
	if _, ok := scope.mappers["injected"]; ok {
		t.Error("injected realm-role mapper remains")
	}
	if len(scope.realmRoles) != 0 || len(scope.clientRoles) != 0 {
		t.Errorf("telemetry scope role mappings realm=%v client=%v, want none", scope.realmRoles, scope.clientRoles)
	}
	f.mu.Unlock()

	f.resetWrites()
	if err := client.EnsureTelemetryScope(t.Context()); err != nil {
		t.Fatalf("EnsureTelemetryScope() error = %v", err)
	}
	if writes := f.writeLog(); len(writes) != 0 {
		t.Errorf("converged telemetry scope got writes %v", writes)
	}
}

// Verifies: PLAT-PSA-29.06
func TestDeleteImportedClientConfirmsAbsenceAndKeepsSharedScopes(t *testing.T) {
	f := newImportedKeycloak(t)
	client := f.client()
	if _, err := client.ConvergeImportedClient(t.Context(), f.spec()); err != nil {
		t.Fatalf("ConvergeImportedClient() error = %v", err)
	}
	f.mu.Lock()
	f.scopes["gw-scope"] = &importedFakeScope{rep: kcClientScope{ID: "gw-scope", Name: "hs-gw-fs-123"}}
	f.mu.Unlock()

	if err := client.DeleteImportedClient(t.Context(), importedTestAccountID); err != nil {
		t.Fatalf("DeleteImportedClient() error = %v", err)
	}
	f.mu.Lock()
	if f.clientByClientID(importedTestClientID) != nil {
		t.Error("client still exists")
	}
	for _, name := range []string{ManagementScopeName, TelemetryScopeName, "hs-gw-fs-123"} {
		if f.scopeByName(name) == nil {
			t.Errorf("shared scope %s was deleted", name)
		}
	}
	f.mu.Unlock()
	f.resetWrites()
	if err := client.DeleteImportedClient(t.Context(), importedTestAccountID); err != nil {
		t.Fatalf("second DeleteImportedClient() error = %v", err)
	}
	if writes := f.writeLog(); len(writes) != 0 {
		t.Errorf("second delete wrote %v", writes)
	}
}

func TestDeleteImportedClientRefusesClientOfTheOtherOrigin(t *testing.T) {
	f := newImportedKeycloak(t)
	f.addClient(kcClient{
		ClientID:   importedTestClientID,
		Attributes: map[string]string{platformManagedAttribute: "true", platformServiceAccountIDAttribute: importedTestAccountID},
	})
	if err := f.client().DeleteImportedClient(t.Context(), importedTestAccountID); !errors.Is(err, ErrOriginMismatch) {
		t.Fatalf("DeleteImportedClient() error = %v, want ErrOriginMismatch", err)
	}
	if len(f.clients) != 1 || len(f.writeLog()) != 0 {
		t.Error("the REST-created client was changed")
	}
}

func importedClientRep(accountID string) kcClient {
	return kcClient{
		ClientID: PlatformServiceAccountClientIDPrefix + accountID, Enabled: true, ClientAuthenticatorType: FederatedJWTAuthenticator,
		Attributes: map[string]string{
			platformManagedAttribute: "true", platformServiceAccountIDAttribute: accountID,
			ImportedOriginAttribute: ImportedOriginValue,
		},
	}
}

func TestListImportedClientsFiltersByOrigin(t *testing.T) {
	for _, searchAllowed := range []bool{true, false} {
		t.Run(fmt.Sprintf("search allowed %v", searchAllowed), func(t *testing.T) {
			f := newImportedKeycloak(t)
			f.searchAllowed = searchAllowed
			imported := f.addClient(importedClientRep("acme"))
			f.addClient(kcClient{ClientID: "hs-psa-rest", Attributes: map[string]string{platformManagedAttribute: "true", platformServiceAccountIDAttribute: "rest"}})
			f.addClient(kcClient{ClientID: "hypershell-frontend"})
			other := importedClientRep("other")
			other.Attributes[ImportedOriginAttribute] = "rest"
			f.addClient(other)

			got, err := f.client().ListImportedClients(t.Context())
			if err != nil {
				t.Fatalf("ListImportedClients() error = %v", err)
			}
			want := []ImportedClient{{UUID: imported.rep.ID, ClientID: "hs-psa-acme", AccountID: "acme", Enabled: true}}
			if !slices.Equal(got, want) {
				t.Errorf("ListImportedClients() = %#v, want %#v", got, want)
			}
			if len(f.searchQueries) == 0 || f.searchQueries[0] != ImportedOriginAttribute+":"+ImportedOriginValue {
				t.Errorf("search queries = %v", f.searchQueries)
			}
		})
	}
}

func TestIsImportedClient(t *testing.T) {
	f := newImportedKeycloak(t)
	imported := f.addClient(importedClientRep("acme"))
	rest := f.addClient(kcClient{ClientID: "hs-psa-rest", Attributes: map[string]string{platformManagedAttribute: "true"}})
	client := f.client()
	for _, test := range []struct {
		name, uuid, account   string
		wantImported, wantHit bool
	}{
		{name: "imported by UUID", uuid: imported.rep.ID, account: "acme", wantImported: true, wantHit: true},
		{name: "imported by client ID", account: "acme", wantImported: true, wantHit: true},
		{name: "REST-created", account: "rest", wantHit: true},
		{name: "REST-created by UUID", uuid: rest.rep.ID, account: "rest", wantHit: true},
		{name: "absent", account: "missing"},
		// A UUID of another client falls back to the client ID of the account.
		{name: "UUID of another account", uuid: imported.rep.ID, account: "rest", wantHit: true},
		// A stale UUID (the client was recreated out of band and the new UUID is
		// not reported yet) still finds the live client by its client ID.
		{name: "stale UUID of a recreated client", uuid: "0b5c3f6e-0000-4000-8000-000000000000", account: "acme", wantImported: true, wantHit: true},
		{name: "stale UUID and no client", uuid: "0b5c3f6e-0000-4000-8000-000000000000", account: "missing"},
	} {
		isImported, found, err := client.IsImportedClient(t.Context(), test.uuid, test.account)
		if err != nil || isImported != test.wantImported || found != test.wantHit {
			t.Errorf("%s: IsImportedClient() = %v, %v, %v; want %v, %v", test.name, isImported, found, err, test.wantImported, test.wantHit)
		}
	}
}

func TestRegenerateSecretRefusesImportedClient(t *testing.T) {
	f := newImportedKeycloak(t)
	imported := f.addClient(importedClientRep(importedTestAccountID))
	_, err := f.client().RegeneratePlatformServiceAccountSecret(t.Context(), imported.rep.ID, importedTestAccountID)
	if !errors.Is(err, ErrImportedNoSecret) {
		t.Fatalf("RegeneratePlatformServiceAccountSecret() error = %v, want ErrImportedNoSecret", err)
	}
	if f.secretRequests != 0 || len(f.writeLog()) != 0 {
		t.Errorf("secret requests = %d, writes = %v; want none", f.secretRequests, f.writeLog())
	}
}

func TestProvisionPlatformServiceAccountRefusesImportedClient(t *testing.T) {
	f := newImportedKeycloak(t)
	imported := f.addClient(importedClientRep(importedTestAccountID))
	before := imported.rep
	_, err := f.client().ProvisionPlatformServiceAccount(t.Context(), PlatformServiceAccountSpec{
		ClientID: importedTestClientID, ServiceAccountID: importedTestAccountID,
		ExpectedIssuer: f.server.URL + "/realms/realm",
	})
	if !errors.Is(err, ErrOriginMismatch) {
		t.Fatalf("ProvisionPlatformServiceAccount() error = %v, want ErrOriginMismatch", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.secretRequests != 0 || f.clients[before.ID] == nil || f.clients[before.ID].rep.ClientAuthenticatorType != FederatedJWTAuthenticator {
		t.Error("the imported client was changed or got a secret request")
	}
	for _, write := range f.writes {
		if strings.Contains(write, "/clients/"+before.ID) {
			t.Errorf("imported client got write %s", write)
		}
	}
}

func TestSetPlatformServiceAccountEnabledChangesOnlyEnabledOfImportedClient(t *testing.T) {
	f := newImportedKeycloak(t)
	client := f.client()
	if _, err := client.ConvergeImportedClient(t.Context(), f.spec()); err != nil {
		t.Fatalf("ConvergeImportedClient() error = %v", err)
	}
	f.mu.Lock()
	uuid := f.clientByClientID(importedTestClientID).rep.ID
	f.mu.Unlock()
	if err := client.SetPlatformServiceAccountEnabled(t.Context(), uuid, importedTestAccountID, false); err != nil {
		t.Fatalf("SetPlatformServiceAccountEnabled() error = %v", err)
	}
	f.mu.Lock()
	assertImportedClientConfiguration(t, f, f.clients[uuid], false)
	f.mu.Unlock()
}

// A failure after a write attempt carries ErrImportedClientWrite; a failure of
// a read before any write does not.
// Verifies: PLAT-PSA-29.16
func TestConvergeImportedClientMarksWriteFailures(t *testing.T) {
	f := newImportedKeycloak(t)
	f.failMatch = func(method, path string) bool {
		return method == http.MethodPut && strings.Contains(path, "/optional-client-scopes/")
	}
	_, err := f.client().ConvergeImportedClient(t.Context(), f.spec())
	if !errors.Is(err, ErrImportedClientWrite) {
		t.Fatalf("ConvergeImportedClient() error = %v, want ErrImportedClientWrite", err)
	}

	f = newImportedKeycloak(t)
	f.failMatch = func(method, path string) bool {
		return method == http.MethodGet && path == "/clients"
	}
	_, err = f.client().ConvergeImportedClient(t.Context(), f.spec())
	if err == nil || errors.Is(err, ErrImportedClientWrite) {
		t.Fatalf("ConvergeImportedClient() error = %v, want a read failure without ErrImportedClientWrite", err)
	}
}

// Keycloak links its built-in service_account scope as a default client scope
// on each accepted write of a client representation with service accounts
// enabled, including the write that enables a new client. The provision, a
// SetEnabled, and a later pass leave the client with no default client scope,
// and the realm client scope stays.
// Verifies: PLAT-PSA-29.22
func TestConvergeImportedClientRemovesDefaultScopeLinkedOnTheLastWrite(t *testing.T) {
	f := newImportedKeycloak(t)
	f.addBuiltInScopes(0)
	client := f.client()
	result, err := client.ConvergeImportedClient(t.Context(), f.spec())
	if err != nil {
		t.Fatalf("ConvergeImportedClient() error = %v", err)
	}
	f.mu.Lock()
	created := f.clientByClientID(importedTestClientID)
	if created == nil || created.rep.ID != result.ClientUUID {
		f.mu.Unlock()
		t.Fatalf("client was not created: result %#v", result)
	}
	assertImportedClientConfiguration(t, f, created, true)
	for _, name := range []string{builtInServiceAccountScope, "basic", "organization"} {
		if f.scopeByName(name) == nil {
			t.Errorf("realm client scope %s was deleted", name)
		}
	}
	f.mu.Unlock()
	f.assertDefaultScopeRemovedBeforeReadBack(t, result.ClientUUID)

	// An owner disables and enables the account: each enabled-state write
	// links service_account again, and SetEnabled removes the link.
	for _, enabled := range []bool{false, true} {
		if err := client.SetPlatformServiceAccountEnabled(t.Context(), result.ClientUUID, importedTestAccountID, enabled); err != nil {
			t.Fatalf("SetPlatformServiceAccountEnabled(%v) error = %v", enabled, err)
		}
		f.mu.Lock()
		assertImportedClientConfiguration(t, f, f.clients[result.ClientUUID], enabled)
		f.mu.Unlock()
	}

	// The next pass finds the client converged and writes nothing, so the
	// link that Keycloak adds on a write cannot make the pass loop.
	f.resetWrites()
	pass, err := client.ConvergeImportedClient(t.Context(), f.spec())
	if err != nil {
		t.Fatalf("pass ConvergeImportedClient() error = %v", err)
	}
	if pass.Changed || pass.Created {
		t.Errorf("pass result = %#v, want no change", pass)
	}
	if writes := f.writeLog(); len(writes) != 0 {
		t.Errorf("pass wrote %v", writes)
	}
}

// A pass that repairs the client representation removes the default client
// scope that Keycloak links on that write.
// Verifies: PLAT-PSA-29.22
func TestConvergeImportedClientPassRemovesDefaultScopeLinkedOnRepair(t *testing.T) {
	f := newImportedKeycloak(t)
	f.addBuiltInScopes(0)
	client := f.client()
	result, err := client.ConvergeImportedClient(t.Context(), f.spec())
	if err != nil {
		t.Fatalf("ConvergeImportedClient() error = %v", err)
	}
	f.mu.Lock()
	f.clients[result.ClientUUID].rep.DirectAccessGrantsEnabled = true
	f.mu.Unlock()
	pass, err := client.ConvergeImportedClient(t.Context(), f.spec())
	if err != nil {
		t.Fatalf("repair ConvergeImportedClient() error = %v", err)
	}
	if !pass.Changed {
		t.Errorf("repair result = %#v, want a change", pass)
	}
	f.assertDefaultScopeRemovedBeforeReadBack(t, result.ClientUUID)
	f.mu.Lock()
	defer f.mu.Unlock()
	assertImportedClientConfiguration(t, f, f.clients[result.ClientUUID], true)
}

// When the read-back still finds a default client scope, the control plane
// removes the default client scopes once more and reads the client back again.
// Verifies: PLAT-PSA-29.22
func TestConvergeImportedClientRemovesARemainingDefaultScopeOnceMore(t *testing.T) {
	f := newImportedKeycloak(t)
	// Keycloak links service_account again after the first two removals: the
	// first read-back finds it, and the second removal in the read-back holds.
	f.addBuiltInScopes(2)
	if _, err := f.client().ConvergeImportedClient(t.Context(), f.spec()); err != nil {
		t.Fatalf("ConvergeImportedClient() error = %v", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.relinkRemovals != 0 {
		t.Fatalf("relink removals left = %d; the test did not reach the second read-back", f.relinkRemovals)
	}
	assertImportedClientConfiguration(t, f, f.clientByClientID(importedTestClientID), true)
}

// A default client scope that remains after the second read-back fails the
// provision with an error that names the scope, and the provision deletes
// the client that it created.
// Verifies: PLAT-PSA-29.22, PLAT-PSA-03.02
func TestConvergeImportedClientFailsNamingADefaultScopeThatRemains(t *testing.T) {
	f := newImportedKeycloak(t)
	f.addBuiltInScopes(1 << 20)
	_, err := f.client().ConvergeImportedClient(t.Context(), f.spec())
	if err == nil {
		t.Fatal("ConvergeImportedClient() error = nil, want the remaining default scope")
	}
	if !strings.Contains(err.Error(), `still has default client scope "service_account"`) {
		t.Errorf("ConvergeImportedClient() error = %q, want it to name the scope", err)
	}
	if !errors.Is(err, ErrImportedClientWrite) {
		t.Errorf("ConvergeImportedClient() error = %v, want ErrImportedClientWrite (KeycloakClientPending)", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.clients) != 0 {
		t.Errorf("the created client remained after the failure: %v", f.clients)
	}
	if f.scopeByName(builtInServiceAccountScope) == nil {
		t.Error("the failure deleted the realm client scope service_account")
	}
}

// A SetEnabled whose write leaves a default client scope after the second
// read-back fails with an error that names the scope, and keeps the client.
// Verifies: PLAT-PSA-29.22
func TestSetPlatformServiceAccountEnabledFailsNamingADefaultScopeThatRemains(t *testing.T) {
	f := newImportedKeycloak(t)
	f.addBuiltInScopes(0)
	client := f.client()
	result, err := client.ConvergeImportedClient(t.Context(), f.spec())
	if err != nil {
		t.Fatalf("ConvergeImportedClient() error = %v", err)
	}
	f.mu.Lock()
	f.relinkRemovals = 1 << 20
	f.mu.Unlock()
	err = client.SetPlatformServiceAccountEnabled(t.Context(), result.ClientUUID, importedTestAccountID, false)
	if err == nil || !strings.Contains(err.Error(), `still has default client scope "service_account"`) {
		t.Fatalf("SetPlatformServiceAccountEnabled() error = %v, want it to name the scope", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	remaining, ok := f.clients[result.ClientUUID]
	if !ok {
		t.Fatal("SetEnabled deleted the client")
	}
	if remaining.rep.Enabled {
		t.Error("SetEnabled did not write the enabled state")
	}
}

// SetEnabled removes the default client scope that its write links, and then
// reads the links back with at most one more removal. Keycloak links
// service_account again after the first removal here, so SetEnabled succeeds
// only when it removes the link both after the write and in the read-back.
// Verifies: PLAT-PSA-29.22
func TestSetPlatformServiceAccountEnabledRemovesTheLinkThenReadsBack(t *testing.T) {
	f := newImportedKeycloak(t)
	f.addBuiltInScopes(0)
	client := f.client()
	result, err := client.ConvergeImportedClient(t.Context(), f.spec())
	if err != nil {
		t.Fatalf("ConvergeImportedClient() error = %v", err)
	}
	f.mu.Lock()
	f.relinkRemovals = 1
	f.mu.Unlock()
	if err := client.SetPlatformServiceAccountEnabled(t.Context(), result.ClientUUID, importedTestAccountID, false); err != nil {
		t.Fatalf("SetPlatformServiceAccountEnabled() error = %v", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.relinkRemovals != 0 {
		t.Fatalf("relink removals left = %d; the test did not relink after the first removal", f.relinkRemovals)
	}
	assertImportedClientConfiguration(t, f, f.clients[result.ClientUUID], false)
}

func TestRemainingDefaultScopesErrorNamesEachScope(t *testing.T) {
	cases := []struct {
		scopes []kcClientScope
		want   string
	}{
		{[]kcClientScope{{ID: "1", Name: "service_account"}}, `still has default client scope "service_account"`},
		{[]kcClientScope{{ID: "1", Name: "service_account"}, {ID: "2", Name: "basic"}}, `still has default client scopes "service_account", "basic"`},
		{[]kcClientScope{{ID: "scope-id"}}, `still has default client scope "scope-id"`},
	}
	for _, tc := range cases {
		err := remainingDefaultScopesError(tc.scopes)
		var remain *DefaultScopesRemainError
		if !errors.As(err, &remain) {
			t.Errorf("remainingDefaultScopesError(%v) = %T, want *DefaultScopesRemainError", tc.scopes, err)
		}
		if got := err.Error(); !strings.HasSuffix(got, tc.want) {
			t.Errorf("remainingDefaultScopesError(%v) = %q, want suffix %q", tc.scopes, got, tc.want)
		}
	}
}
