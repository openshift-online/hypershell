package reconciler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/keycloak"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	exRealm     = "hypershell"
	exIdpAlias  = "github-actions"
	exRMUUID    = "realm-management-uuid"
	exPermID    = "idp-te-perm"
	exFedUUID   = "ci-federation-uuid"
	exE2EUUID   = "hypershell-e2e-uuid"
	exOtherUUID = "other-uuid"
)

// fakeExchangeKeycloak is an httptest fake of the Keycloak admin API reads of
// the broker-only exchange check (PLAT-CITR-21). It serves the federation
// client, the identity provider's token-exchange permission, the client
// policies attached to it, and the clients they name. It records every
// request so a test can assert that the check never writes.
type fakeExchangeKeycloak struct {
	mu sync.Mutex

	federationExists bool
	federationPublic bool
	// policyClients maps a client policy id to the client UUIDs it names; each
	// is attached to the identity provider's token-exchange permission.
	policyClients map[string][]string
	// failPath, when set, makes any request whose path contains it answer 500.
	failPath string

	requests []string
}

func newFakeExchangeKeycloak(t *testing.T) (*httptest.Server, *fakeExchangeKeycloak) {
	t.Helper()
	f := &fakeExchangeKeycloak{
		federationExists: true,
		policyClients:    map[string][]string{"fed-policy": {exFedUUID}},
	}
	clientIDs := map[string]string{exFedUUID: "ci-federation", exE2EUUID: "hypershell-e2e", exOtherUUID: "other-ci", exRMUUID: "realm-management"}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		path := r.URL.Path
		f.requests = append(f.requests, r.Method+" "+path)
		w.Header().Set("Content-Type", "application/json")
		if path == "/realms/"+exRealm+"/protocol/openid-connect/token" {
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "fake-token", "expires_in": 300})
			return
		}
		if f.failPath != "" && strings.Contains(path, f.failPath) {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "the check must only read", http.StatusMethodNotAllowed)
			return
		}
		admin := "/admin/realms/" + exRealm
		rs := admin + "/clients/" + exRMUUID + "/authz/resource-server"
		switch {
		case path == admin+"/clients":
			var out []map[string]any
			switch r.URL.Query().Get("clientId") {
			case "ci-federation":
				if f.federationExists {
					out = append(out, map[string]any{"id": exFedUUID, "clientId": "ci-federation", "enabled": true, "publicClient": f.federationPublic})
				}
			case "realm-management":
				out = append(out, map[string]any{"id": exRMUUID, "clientId": "realm-management", "enabled": true})
			}
			_ = json.NewEncoder(w).Encode(out)
		case path == admin+"/identity-provider/instances/"+exIdpAlias+"/management/permissions":
			_ = json.NewEncoder(w).Encode(map[string]any{"enabled": true, "scopePermissions": map[string]string{"token-exchange": exPermID}})
		case path == rs+"/policy/"+exPermID+"/associatedPolicies":
			var out []map[string]any
			for id := range f.policyClients {
				out = append(out, map[string]any{"id": id, "name": id, "type": "client"})
			}
			_ = json.NewEncoder(w).Encode(out)
		case strings.HasPrefix(path, rs+"/policy/client/"):
			id := strings.TrimPrefix(path, rs+"/policy/client/")
			_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "clients": f.policyClients[id]})
		case strings.HasPrefix(path, admin+"/clients/"):
			uuid := strings.TrimPrefix(path, admin+"/clients/")
			clientID, ok := clientIDs[uuid]
			if !ok || (uuid == exFedUUID && !f.federationExists) {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": uuid, "clientId": clientID})
		default:
			http.Error(w, "unexpected "+path, http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return server, f
}

func (f *fakeExchangeKeycloak) writes() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, r := range f.requests {
		if !strings.HasPrefix(r, http.MethodGet+" ") && !strings.Contains(r, "/protocol/openid-connect/token") {
			out = append(out, r)
		}
	}
	return out
}

func brokerCheckReconciler(server *httptest.Server, svc pb.CIProviderServiceClient) *CIProviderReconciler {
	kc := keycloak.NewClient(server.URL, exRealm, "admin", "secret")
	return &CIProviderReconciler{
		keycloakClient:     kc,
		ciProviderSvc:      svc,
		exchangeReader:     kc,
		tokenExchangeMode:  keycloak.TokenExchangeModeFGAPv1,
		federationClientID: defaultCIFederationClientID,
	}
}

func githubActionsProvider(conditions ...*pb.CIProviderCondition) *pb.CIProvider {
	alias := exIdpAlias
	return &pb.CIProvider{
		Metadata:       &pb.ObjectReference{Id: "prov-1"},
		Forge:          "github",
		Issuer:         "https://token.actions.githubusercontent.com",
		IdpAlias:       exIdpAlias,
		StatusIdpAlias: &alias,
		Conditions:     conditions,
	}
}

func reconcileBrokerCheck(t *testing.T, r *CIProviderReconciler, provider *pb.CIProvider) {
	t.Helper()
	if err := r.Handle(t.Context(), watcher.Event[*pb.CIProvider]{Type: watcher.EventUpdated, ResourceID: "prov-1", Resource: provider}); err != nil {
		t.Fatalf("Handle: %v", err)
	}
}

func writtenCondition(t *testing.T, svc *recordingCIProviderSvc) *pb.CIProviderCondition {
	t.Helper()
	if len(svc.updates) != 1 {
		t.Fatalf("UpdateCIProvider calls = %d, want 1", len(svc.updates))
	}
	req := svc.updates[0]
	if req.JwksUrl != nil {
		t.Errorf("the check must not write spec: jwks_url = %q", req.GetJwksUrl())
	}
	if req.StatusIdpAlias != nil {
		t.Errorf("the check must not change status.idp_alias, got %q", req.GetStatusIdpAlias())
	}
	if len(req.GetConditions()) != 1 || req.GetConditions()[0].GetType() != conditionBrokerOnlyExchange {
		t.Fatalf("conditions = %v, want one BrokerOnlyExchange", req.GetConditions())
	}
	return req.GetConditions()[0]
}

func assertCondition(t *testing.T, got *pb.CIProviderCondition, status, reason string, messageHas ...string) {
	t.Helper()
	if got.GetStatus() != status || got.GetReason() != reason {
		t.Fatalf("condition = %s/%s (%q), want %s/%s", got.GetStatus(), got.GetReason(), got.GetMessage(), status, reason)
	}
	for _, s := range messageHas {
		if !strings.Contains(got.GetMessage(), s) {
			t.Errorf("message %q does not contain %q", got.GetMessage(), s)
		}
	}
}

// Only the confidential federation client is named: True/Restricted.
// Verifies: PLAT-CITR-21.01
func TestBrokerOnlyExchange_Restricted(t *testing.T) {
	server, fake := newFakeExchangeKeycloak(t)
	svc := &recordingCIProviderSvc{}
	reconcileBrokerCheck(t, brokerCheckReconciler(server, svc), githubActionsProvider())
	assertCondition(t, writtenCondition(t, svc), "True", "Restricted", "ci-federation")
	if w := fake.writes(); len(w) != 0 {
		t.Fatalf("the check wrote to Keycloak: %v", w)
	}
}

// A confidential extra requester: False/ExtraRequester naming the client.
// Verifies: PLAT-CITR-21.02
func TestBrokerOnlyExchange_ExtraRequester(t *testing.T) {
	server, fake := newFakeExchangeKeycloak(t)
	fake.policyClients["e2e-policy"] = []string{exE2EUUID}
	fake.policyClients["other-policy"] = []string{exOtherUUID}
	svc := &recordingCIProviderSvc{}
	reconcileBrokerCheck(t, brokerCheckReconciler(server, svc), githubActionsProvider())
	assertCondition(t, writtenCondition(t, svc), "False", "ExtraRequester", "hypershell-e2e", "other-ci")
	if w := fake.writes(); len(w) != 0 {
		t.Fatalf("the check removed or changed a permission: %v", w)
	}
}

// The federation client is public and hypershell-e2e can also exchange: the
// reason is PublicRequester and the message names hypershell-e2e. The
// CIProvider stays Ready: status.idp_alias is not touched.
// Verifies: PLAT-CITR-21.03, PLAT-CITT-01.01
func TestBrokerOnlyExchange_PublicRequesterFirst(t *testing.T) {
	server, fake := newFakeExchangeKeycloak(t)
	fake.federationPublic = true
	fake.policyClients["e2e-policy"] = []string{exE2EUUID}
	svc := &recordingCIProviderSvc{}
	reconcileBrokerCheck(t, brokerCheckReconciler(server, svc), githubActionsProvider())
	assertCondition(t, writtenCondition(t, svc), "False", "PublicRequester", "is public", "hypershell-e2e")
}

// The federation client is not named, or does not exist: MissingRequester.
// Verifies: PLAT-CITR-21
func TestBrokerOnlyExchange_MissingRequester(t *testing.T) {
	t.Run("not named on the permission", func(t *testing.T) {
		server, fake := newFakeExchangeKeycloak(t)
		fake.policyClients = map[string][]string{}
		svc := &recordingCIProviderSvc{}
		reconcileBrokerCheck(t, brokerCheckReconciler(server, svc), githubActionsProvider())
		assertCondition(t, writtenCondition(t, svc), "False", "MissingRequester", "cannot exchange")
	})
	t.Run("does not exist in the realm", func(t *testing.T) {
		server, fake := newFakeExchangeKeycloak(t)
		fake.federationExists = false
		fake.policyClients = map[string][]string{}
		svc := &recordingCIProviderSvc{}
		reconcileBrokerCheck(t, brokerCheckReconciler(server, svc), githubActionsProvider())
		assertCondition(t, writtenCondition(t, svc), "False", "MissingRequester", "does not exist")
	})
}

// A failed read is Unknown/CheckFailed naming the read, never False, and makes
// no Keycloak write. The reconcile does not fail.
// Verifies: PLAT-CITR-21, STD-RCON-08
func TestBrokerOnlyExchange_ReadFailureIsUnknown(t *testing.T) {
	cases := []struct {
		name     string
		failPath string
		want     string
	}{
		{name: "token-exchange permission", failPath: "/management/permissions", want: "token-exchange permission of identity provider"},
		{name: "attached policies", failPath: "/associatedPolicies", want: "policies of the token-exchange permission"},
		{name: "federation client", failPath: "/clients", want: "federation client"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server, fake := newFakeExchangeKeycloak(t)
			fake.failPath = tc.failPath
			svc := &recordingCIProviderSvc{}
			reconcileBrokerCheck(t, brokerCheckReconciler(server, svc), githubActionsProvider())
			got := writtenCondition(t, svc)
			assertCondition(t, got, "Unknown", "CheckFailed", tc.want)
			if strings.Contains(got.GetMessage(), "boom") {
				t.Errorf("message leaks the Keycloak response body: %q", got.GetMessage())
			}
			if w := fake.writes(); len(w) != 0 {
				t.Fatalf("the check changed Keycloak: %v", w)
			}
		})
	}
}

// An empty status.idp_alias is Unknown/CheckFailed and reads nothing.
// Verifies: PLAT-CITR-21
func TestBrokerOnlyExchange_EmptyAliasIsUnknown(t *testing.T) {
	server, fake := newFakeExchangeKeycloak(t)
	kc := keycloak.NewClient(server.URL, exRealm, "admin", "secret")
	got, _ := brokerOnlyExchangeCondition(t.Context(), kc, keycloak.TokenExchangeModeFGAPv1, defaultCIFederationClientID, "")
	assertCondition(t, got, "Unknown", "CheckFailed", "identity provider alias is not resolved")
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.requests) != 0 {
		t.Fatalf("an empty alias must read nothing, got %v", fake.requests)
	}
}

// The condition is written only when status, reason, or message changed.
// Verifies: PLAT-CITR-21, STD-RCON-02.01
func TestBrokerOnlyExchange_NoWriteWhenUnchanged(t *testing.T) {
	server, _ := newFakeExchangeKeycloak(t)
	svc := &recordingCIProviderSvc{}
	r := brokerCheckReconciler(server, svc)
	reconcileBrokerCheck(t, r, githubActionsProvider())
	first := writtenCondition(t, svc)

	svc.updates = nil
	reconcileBrokerCheck(t, r, githubActionsProvider(first))
	if len(svc.updates) != 0 {
		t.Fatalf("UpdateCIProvider calls = %d for an unchanged condition, want 0", len(svc.updates))
	}

	stale := &pb.CIProviderCondition{Type: first.GetType(), Status: first.GetStatus(), Reason: first.GetReason(), Message: "old message"}
	reconcileBrokerCheck(t, r, githubActionsProvider(stale))
	if len(svc.updates) != 1 {
		t.Fatalf("UpdateCIProvider calls = %d for a changed message, want 1", len(svc.updates))
	}
}

type recordingBrokerProbe struct {
	facts   []BrokerOnlyExchangeFact
	removed []string
}

func (p *recordingBrokerProbe) BrokerOnlyExchange(_ context.Context, fact BrokerOnlyExchangeFact) {
	p.facts = append(p.facts, fact)
}

func (p *recordingBrokerProbe) BrokerOnlyExchangeRemoved(_ context.Context, provider string) {
	p.removed = append(p.removed, provider)
}

// Each check publishes one fact with the provider name, the status, the
// reason, and the extra client IDs; a deleted provider is removed.
// Verifies: PLAT-CITR-21.06
func TestBrokerOnlyExchange_PublishesFact(t *testing.T) {
	server, fake := newFakeExchangeKeycloak(t)
	svc := &recordingCIProviderSvc{}
	r := brokerCheckReconciler(server, svc)
	probe := &recordingBrokerProbe{}
	r.SetBrokerOnlyExchangeProbe(probe)

	provider := githubActionsProvider()
	provider.Name = "github-actions"
	reconcileBrokerCheck(t, r, provider)
	fake.policyClients["e2e-policy"] = []string{exE2EUUID}
	reconcileBrokerCheck(t, r, provider)

	want := []BrokerOnlyExchangeFact{
		{Provider: "github-actions", Status: "True", Reason: "Restricted"},
		{Provider: "github-actions", Status: "False", Reason: "ExtraRequester", ExtraClientIDs: []string{"hypershell-e2e"}},
	}
	if !reflect.DeepEqual(probe.facts, want) {
		t.Fatalf("facts = %+v, want %+v", probe.facts, want)
	}

	// Production delete events carry only the ID (the API server sends no
	// payload for a delete), so the series is removed by ID.
	if err := r.Handle(t.Context(), watcher.Event[*pb.CIProvider]{Type: watcher.EventDeleted, ResourceID: "prov-1"}); err != nil {
		t.Fatalf("Handle delete: %v", err)
	}
	if !reflect.DeepEqual(probe.removed, []string{"github-actions"}) {
		t.Fatalf("removed = %v", probe.removed)
	}
}

// A stale upsert of a deleted provider, whose status write answers NotFound,
// publishes no fact, so the series removed by the delete is not added again;
// a series the ID still has is removed. Any other write error keeps the fact
// and fails the reconcile.
// Verifies: PLAT-CITR-21.06, PLAT-CITR-21.07
func TestBrokerOnlyExchange_StaleUpsertOfDeletedProvider(t *testing.T) {
	server, _ := newFakeExchangeKeycloak(t)
	svc := &recordingCIProviderSvc{}
	r := brokerCheckReconciler(server, svc)
	probe := &recordingBrokerProbe{}
	r.SetBrokerOnlyExchangeProbe(probe)
	provider := githubActionsProvider()
	provider.Name = "github-actions"

	reconcileBrokerCheck(t, r, provider)
	if len(probe.facts) != 1 {
		t.Fatalf("facts = %+v, want one", probe.facts)
	}
	current := writtenCondition(t, svc)
	if err := r.Handle(t.Context(), watcher.Event[*pb.CIProvider]{Type: watcher.EventDeleted, ResourceID: "prov-1"}); err != nil {
		t.Fatalf("Handle delete: %v", err)
	}

	// A stale upsert of the converged provider needs no status write, so no
	// API call can answer NotFound: it still publishes no fact.
	converged := githubActionsProvider(current)
	converged.Name = "github-actions"
	reconcileBrokerCheck(t, r, converged)
	if len(svc.updates) != 1 {
		t.Fatalf("UpdateCIProvider calls = %d for a converged provider, want the first only", len(svc.updates))
	}
	if len(probe.facts) != 1 {
		t.Fatalf("facts = %+v after a stale converged upsert, want the first only", probe.facts)
	}

	// The stale upsert after the delete: no fact, no second removal, no retry.
	svc.err = status.Error(codes.NotFound, "not found")
	reconcileBrokerCheck(t, r, provider)
	if len(probe.facts) != 1 {
		t.Fatalf("facts = %+v after a stale upsert, want the first only", probe.facts)
	}
	if !reflect.DeepEqual(probe.removed, []string{"github-actions"}) {
		t.Fatalf("removed = %v, want one removal", probe.removed)
	}

	// A tracked series of an ID whose status write answers NotFound is removed.
	r2 := brokerCheckReconciler(server, &recordingCIProviderSvc{})
	probe2 := &recordingBrokerProbe{}
	r2.SetBrokerOnlyExchangeProbe(probe2)
	reconcileBrokerCheck(t, r2, provider)
	r2.ciProviderSvc = &recordingCIProviderSvc{err: status.Error(codes.NotFound, "not found")}
	reconcileBrokerCheck(t, r2, provider)
	if len(probe2.facts) != 1 || !reflect.DeepEqual(probe2.removed, []string{"github-actions"}) {
		t.Fatalf("facts = %+v, removed = %v, want one fact and its removal", probe2.facts, probe2.removed)
	}

	// Another write error: the fact is published and the reconcile fails.
	r3 := brokerCheckReconciler(server, &recordingCIProviderSvc{err: status.Error(codes.Unavailable, "down")})
	probe3 := &recordingBrokerProbe{}
	r3.SetBrokerOnlyExchangeProbe(probe3)
	if err := r3.Handle(t.Context(), watcher.Event[*pb.CIProvider]{Type: watcher.EventUpdated, ResourceID: "prov-1", Resource: provider}); err == nil {
		t.Fatal("Handle succeeded with an unavailable API server, want an error")
	}
	if len(probe3.facts) != 1 || len(probe3.removed) != 0 {
		t.Fatalf("facts = %+v, removed = %v, want one fact and no removal", probe3.facts, probe3.removed)
	}
}

// The deleted-ID set is capped; the oldest ID is forgotten first.
func TestBrokerOnlyExchange_DeletedIDsAreCapped(t *testing.T) {
	r := &CIProviderReconciler{}
	for i := range maxDeletedIDs + 1 {
		r.markDeletedLocked(fmt.Sprintf("prov-%d", i))
	}
	r.markDeletedLocked("prov-1") // already known: no change
	if len(r.deletedIDs) != maxDeletedIDs || len(r.deletedOrder) != maxDeletedIDs {
		t.Fatalf("remembered %d IDs (%d in order), want %d", len(r.deletedIDs), len(r.deletedOrder), maxDeletedIDs)
	}
	if _, ok := r.deletedIDs["prov-0"]; ok {
		t.Fatal("the oldest deleted ID was kept")
	}
	if _, ok := r.deletedIDs[fmt.Sprintf("prov-%d", maxDeletedIDs)]; !ok {
		t.Fatal("the newest deleted ID was dropped")
	}
}

// The observer logs one ci.broker_only_exchange record naming the extra
// clients and sets the gauge to 0 when the check does not pass.
// Verifies: PLAT-CITR-21.06
func TestBrokerOnlyExchangeObserver(t *testing.T) {
	var buf bytes.Buffer
	gauge := map[string]bool{}
	o := BrokerOnlyExchangeObserver{
		Logger: slog.New(slog.NewJSONHandler(&buf, nil)),
		Record: func(provider string, restricted bool) { gauge[provider] = restricted },
		Remove: func(provider string) { delete(gauge, provider) },
	}
	o.BrokerOnlyExchange(t.Context(), BrokerOnlyExchangeFact{Provider: "github-actions", Status: "False", Reason: "ExtraRequester", ExtraClientIDs: []string{"hypershell-e2e"}})
	if restricted, ok := gauge["github-actions"]; !ok || restricted {
		t.Fatalf("gauge = %v, want github-actions=false", gauge)
	}
	var rec map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rec); err != nil {
		t.Fatalf("log record: %v (%q)", err, buf.String())
	}
	if rec["event"] != "ci.broker_only_exchange" || rec["provider"] != "github-actions" || rec["reason"] != "ExtraRequester" {
		t.Fatalf("record = %v", rec)
	}
	if !strings.Contains(buf.String(), "hypershell-e2e") {
		t.Fatalf("record does not name the extra client: %s", buf.String())
	}
	o.BrokerOnlyExchangeRemoved(t.Context(), "github-actions")
	if len(gauge) != 0 {
		t.Fatalf("gauge after remove = %v", gauge)
	}
}
