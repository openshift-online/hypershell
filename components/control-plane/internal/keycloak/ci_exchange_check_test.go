package keycloak

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// newExchangeReadServer serves the reads of ReadCIExchangeRequesters. The
// identity provider's token-exchange permission carries a client policy naming
// ci-federation and an aggregate policy whose client policy names
// hypershell-e2e. The realm has two pages of clients for the v2 read. Any
// non-GET admin request fails the test.
func newExchangeReadServer(t *testing.T, permsEnabled bool) (*httptest.Server, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var requests []string
	admin := "/admin/realms/" + testRealm
	rs := admin + "/clients/rm-uuid/authz/resource-server"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path
		if strings.HasSuffix(path, "/protocol/openid-connect/token") {
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "t", "expires_in": 300})
			return
		}
		if r.Method != http.MethodGet {
			t.Errorf("unexpected write %s %s", r.Method, path)
			http.Error(w, "write", http.StatusMethodNotAllowed)
			return
		}
		switch {
		case path == admin+"/clients" && r.URL.Query().Get("clientId") == "ci-federation":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": "fed-uuid", "clientId": "ci-federation", "publicClient": true}})
		case path == admin+"/clients" && r.URL.Query().Get("clientId") == "realm-management":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": "rm-uuid", "clientId": "realm-management"}})
		case path == admin+"/clients":
			// v2 listing: a full first page, then a short second page.
			var out []map[string]any
			if r.URL.Query().Get("first") == "0" {
				for i := 0; i < clientsPageSize; i++ {
					out = append(out, map[string]any{"id": "x", "clientId": "plain"})
				}
				out[0] = map[string]any{"id": "fed-uuid", "clientId": "ci-federation", "attributes": map[string]string{standardTokenExchangeEnabledAttribute: "true"}}
			} else {
				out = append(out, map[string]any{"id": "gw", "clientId": "gateway-1", "attributes": map[string]string{standardTokenExchangeEnabledAttribute: "true"}})
			}
			_ = json.NewEncoder(w).Encode(out)
		case path == admin+"/identity-provider/instances/"+testIdpAlias+"/management/permissions":
			_ = json.NewEncoder(w).Encode(map[string]any{"enabled": permsEnabled, "scopePermissions": map[string]string{"token-exchange": "perm"}})
		case path == rs+"/policy/perm/associatedPolicies":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "p-fed", "name": "ci-federation-token-exchange", "type": "client"},
				{"id": "p-agg", "name": "aggregate", "type": "aggregate"},
				{"id": "p-role", "name": "role", "type": "role"},
			})
		case path == rs+"/policy/p-agg/associatedPolicies":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": "p-e2e", "name": "hypershell-e2e-token-exchange", "type": "client"}})
		case path == rs+"/policy/client/p-fed":
			_ = json.NewEncoder(w).Encode(map[string]any{"clients": []string{"fed-uuid"}})
		case path == rs+"/policy/client/p-e2e":
			_ = json.NewEncoder(w).Encode(map[string]any{"clients": []string{"e2e-uuid"}})
		case path == admin+"/clients/fed-uuid":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "fed-uuid", "clientId": "ci-federation"})
		case path == admin+"/clients/e2e-uuid":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "e2e-uuid", "clientId": "hypershell-e2e"})
		default:
			http.Error(w, "missing", http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return server, &requests
}

// fgap-v1 reads every client named by a client policy on the identity
// provider's token-exchange permission, following aggregate policies, and
// only reads.
// Verifies: PLAT-CITR-21
func TestReadCIExchangeRequesters_FGAPv1(t *testing.T) {
	server, _ := newExchangeReadServer(t, true)
	got, err := ciTestClient(server).ReadCIExchangeRequesters(t.Context(), TokenExchangeModeFGAPv1, testIdpAlias, testFederationID)
	if err != nil {
		t.Fatalf("ReadCIExchangeRequesters: %v", err)
	}
	want := CIExchangeRequesters{ClientIDs: []string{"ci-federation", "hypershell-e2e"}, FederationClientExists: true, FederationClientPublic: true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

// Without fine-grained authorization on the identity provider no client can
// exchange through fgap-v1.
// Verifies: PLAT-CITR-21
func TestReadCIExchangeRequesters_FGAPv1PermissionsDisabled(t *testing.T) {
	server, _ := newExchangeReadServer(t, false)
	got, err := ciTestClient(server).ReadCIExchangeRequesters(t.Context(), TokenExchangeModeFGAPv1, testIdpAlias, testFederationID)
	if err != nil {
		t.Fatalf("ReadCIExchangeRequesters: %v", err)
	}
	if len(got.ClientIDs) != 0 {
		t.Fatalf("ClientIDs = %v, want none", got.ClientIDs)
	}
}

// v2-attribute reads every client with the v2 attribute, across pages, and
// never calls the v1 permission API (PLAT-CITR-08).
// Verifies: PLAT-CITR-21, PLAT-CITR-08
func TestReadCIExchangeRequesters_V2Attribute(t *testing.T) {
	server, requests := newExchangeReadServer(t, true)
	got, err := ciTestClient(server).ReadCIExchangeRequesters(t.Context(), TokenExchangeModeV2Attribute, testIdpAlias, testFederationID)
	if err != nil {
		t.Fatalf("ReadCIExchangeRequesters: %v", err)
	}
	if want := []string{"ci-federation", "gateway-1"}; !reflect.DeepEqual(got.ClientIDs, want) {
		t.Fatalf("ClientIDs = %v, want %v", got.ClientIDs, want)
	}
	for _, r := range *requests {
		if strings.Contains(r, "/management/permissions") {
			t.Fatalf("v2-attribute mode called the v1 permission API: %s", r)
		}
	}
}

// A failed read is a *CIExchangeReadError naming the read, not an empty set.
// Verifies: PLAT-CITR-21, STD-RCON-08
func TestReadCIExchangeRequesters_FailedReadIsError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/protocol/openid-connect/token") {
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "t", "expires_in": 300})
			return
		}
		if strings.Contains(r.URL.Path, "/management/permissions") {
			http.Error(w, "not implemented", http.StatusNotImplemented)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{{"id": "fed-uuid", "clientId": "ci-federation"}})
	}))
	t.Cleanup(server.Close)
	_, err := ciTestClient(server).ReadCIExchangeRequesters(t.Context(), TokenExchangeModeFGAPv1, testIdpAlias, testFederationID)
	var readErr *CIExchangeReadError
	if !errors.As(err, &readErr) {
		t.Fatalf("err = %v, want *CIExchangeReadError", err)
	}
	if !strings.Contains(readErr.Read, "token-exchange permission of identity provider") {
		t.Fatalf("Read = %q", readErr.Read)
	}
}
