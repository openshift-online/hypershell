package serviceaccountkeycloak

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	jwt "github.com/golang-jwt/jwt/v4"
)

const (
	platformTestAccountID = "account-id"
	platformTestClientID  = "hs-psa-account-id"
	platformTestUUID      = "platform-uuid"
	platformTestSubject   = "platform-subject"
	platformTestScopeID   = "scope-uuid"

	platformTestProvisionerClientID = "provisioner"
	platformTestProvisionerUUID     = "provisioner-uuid"
	platformTestProvisionerSubject  = "provisioner-subject"
)

func TestProvisionPlatformServiceAccountCreatesLeastPrivilegeClientAndVerifiesToken(t *testing.T) {
	fake := newPlatformKeycloak(t)
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")

	result, err := client.ProvisionPlatformServiceAccount(t.Context(), fake.spec())
	if err != nil {
		t.Fatalf("ProvisionPlatformServiceAccount() error = %v", err)
	}
	want := ProvisionedPlatformServiceAccount{
		ClientUUID: platformTestUUID, ClientID: platformTestClientID, ClientSecret: "secret-1",
		Subject: platformTestSubject, Username: "service-account-" + platformTestClientID,
	}
	if *result != want {
		t.Fatalf("result = %#v, want %#v", *result, want)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()
	created := fake.createdPayload
	if created["clientId"] != platformTestClientID {
		t.Errorf("clientId = %v", created["clientId"])
	}
	if enabled, _ := created["enabled"].(bool); enabled {
		t.Error("client must be created disabled")
	}
	for _, field := range []string{"publicClient", "standardFlowEnabled", "implicitFlowEnabled", "directAccessGrantsEnabled", "authorizationServicesEnabled", "fullScopeAllowed"} {
		if value, _ := created[field].(bool); value {
			t.Errorf("%s must be false", field)
		}
	}
	if value, _ := created["serviceAccountsEnabled"].(bool); !value {
		t.Error("serviceAccountsEnabled must be true")
	}
	for _, field := range []string{"defaultClientScopes", "optionalClientScopes"} {
		if scopes, ok := created[field].([]any); !ok || len(scopes) != 0 {
			t.Errorf("%s = %#v, want empty", field, created[field])
		}
	}
	attrs, _ := created["attributes"].(map[string]any)
	wantAttrs := map[string]any{
		platformManagedAttribute: "true", platformServiceAccountIDAttribute: platformTestAccountID,
		creatorUserIDAttribute: "creator-id", accessTokenLifespanAttribute: "300",
		clientRefreshTokenAttribute: "false", deviceGrantAttribute: "false", cibaGrantAttribute: "false",
	}
	if !reflect.DeepEqual(attrs, wantAttrs) {
		t.Errorf("attributes = %#v, want %#v", attrs, wantAttrs)
	}
	if !fake.client.Enabled {
		t.Error("client was not enabled after provisioning")
	}
	if !slices.Equal(fake.client.OptionalClientScopes, []string{ManagementScopeName}) || len(fake.client.DefaultClientScopes) != 0 {
		t.Errorf("client scopes default=%v optional=%v", fake.client.DefaultClientScopes, fake.client.OptionalClientScopes)
	}
	if !slices.Equal(fake.userRealmRoles, []string{PlatformServiceAccountRole}) {
		t.Errorf("service-account user realm roles = %v", fake.userRealmRoles)
	}
	if !slices.Equal(fake.scopeRealmRoles, []string{PlatformServiceAccountRole}) {
		t.Errorf("management scope realm roles = %v", fake.scopeRealmRoles)
	}
	if fake.scope == nil || fake.scope.Attributes[scopeInTokenAttribute] != "true" {
		t.Fatalf("management scope = %#v", fake.scope)
	}
	audience := fake.scopeMappers["hypershell-api-audience"]
	if audience.ProtocolMapper != "oidc-audience-mapper" || audience.Config["included.custom.audience"] != "hypershell-api" ||
		audience.Config["access.token.claim"] != "true" {
		t.Errorf("audience mapper = %#v", audience)
	}
	if roles := fake.scopeMappers["realm-roles"]; roles.ProtocolMapper != "oidc-usermodel-realm-role-mapper" || roles.Config["claim.name"] != "groups" {
		t.Errorf("realm-role mapper = %#v", roles)
	}
	if !slices.Equal(fake.grantScopes, []string{ManagementScopeName, ""}) {
		t.Errorf("verification grants used scopes %q", fake.grantScopes)
	}
}

func TestPlatformClientIsInvisibleToGatewayServiceAccountOperations(t *testing.T) {
	fake := newPlatformKeycloak(t)
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
	if _, err := client.ProvisionPlatformServiceAccount(t.Context(), fake.spec()); err != nil {
		t.Fatalf("ProvisionPlatformServiceAccount() error = %v", err)
	}

	managed, err := client.ListManagedClients(t.Context(), "")
	if err != nil || len(managed) != 0 {
		t.Fatalf("ListManagedClients() = %v, %v; want no platform client", managed, err)
	}
	if err := client.DeleteServiceAccount(t.Context(), platformTestUUID, "", ""); !errors.Is(err, ErrNotManaged) {
		t.Fatalf("DeleteServiceAccount() error = %v, want ErrNotManaged", err)
	}
	if err := client.DisableServiceAccount(t.Context(), platformTestUUID, "", platformTestAccountID); !errors.Is(err, ErrNotManaged) {
		t.Fatalf("DisableServiceAccount() error = %v, want ErrNotManaged", err)
	}
	if fake.client == nil || !fake.client.Enabled {
		t.Fatal("gateway service-account operations changed the platform client")
	}
}

// Verifies: PLAT-PSA-03.02
func TestProvisionPlatformServiceAccountDeletesPartialClientWhenVerificationFails(t *testing.T) {
	fake := newPlatformKeycloak(t)
	fake.failGrant = true
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")

	result, err := client.ProvisionPlatformServiceAccount(t.Context(), fake.spec())
	if err == nil || result != nil {
		t.Fatalf("ProvisionPlatformServiceAccount() = %#v, %v; want a verification error and no secret", result, err)
	}
	for _, forbidden := range []string{"secret-1", "provider-sensitive-body", "access_token"} {
		if strings.Contains(err.Error(), forbidden) {
			t.Errorf("error leaked %q: %s", forbidden, err)
		}
	}
	if fake.client != nil || fake.deletes != 1 {
		t.Errorf("partial client was not deleted (deletes=%d)", fake.deletes)
	}
}

func TestProvisionPlatformServiceAccountDeletesPartialClientWhenConfigurationFails(t *testing.T) {
	fake := newPlatformKeycloak(t)
	fake.failPath = "/admin/realms/realm/users/" + platformTestSubject + "/role-mappings/realm"
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")

	if result, err := client.ProvisionPlatformServiceAccount(t.Context(), fake.spec()); err == nil || result != nil {
		t.Fatalf("ProvisionPlatformServiceAccount() = %#v, %v; want an error and no secret", result, err)
	}
	if fake.client != nil {
		t.Error("partial client was not deleted")
	}
	if len(fake.grantScopes) != 0 {
		t.Error("a token was requested for a client that was not fully configured")
	}
}

func TestProvisionPlatformServiceAccountRejectsBadTokens(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*platformKeycloak)
	}{
		{name: "platform admin role", mutate: func(f *platformKeycloak) { f.extraTokenRoles = []string{"platform:admin"} }},
		{name: "platform admin in realm_access", mutate: func(f *platformKeycloak) {
			f.extraClaims = map[string]any{"realm_access": map[string]any{"roles": []string{"platform:admin"}}}
		}},
		{name: "other realm role", mutate: func(f *platformKeycloak) { f.extraTokenRoles = []string{"gateway:cluster-targeting"} }},
		{name: "missing creator role", mutate: func(f *platformKeycloak) { f.dropTokenRoles = true }},
		{name: "extra audience", mutate: func(f *platformKeycloak) { f.extraAudience = "gateway-client" }},
		{name: "wrong subject", mutate: func(f *platformKeycloak) { f.tokenSubject = "someone-else" }},
		{name: "wrong lifetime", mutate: func(f *platformKeycloak) { f.tokenLifetime = 3600 }},
		{name: "audience without a scope", mutate: func(f *platformKeycloak) { f.unscopedAudience = ManagementAudience }},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newPlatformKeycloak(t)
			test.mutate(fake)
			client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
			if result, err := client.ProvisionPlatformServiceAccount(t.Context(), fake.spec()); err == nil || result != nil {
				t.Fatalf("ProvisionPlatformServiceAccount() = %#v, %v; want a verification error", result, err)
			}
			if fake.client != nil {
				t.Error("rejected client was not deleted")
			}
		})
	}
}

func TestProvisionPlatformServiceAccountRejectsWrongIssuer(t *testing.T) {
	fake := newPlatformKeycloak(t)
	spec := fake.spec()
	spec.ExpectedIssuer = "https://other.example/realms/realm"
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
	if _, err := client.ProvisionPlatformServiceAccount(t.Context(), spec); err == nil {
		t.Fatal("ProvisionPlatformServiceAccount() error = nil, want issuer mismatch")
	}
	if fake.client != nil {
		t.Error("rejected client was not deleted")
	}
}

func TestProvisionPlatformServiceAccountValidatesSpec(t *testing.T) {
	fake := newPlatformKeycloak(t)
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
	for name, mutate := range map[string]func(*PlatformServiceAccountSpec){
		"lifetime above 900":   func(s *PlatformServiceAccountSpec) { s.AccessTokenLifetimeSeconds = 901 },
		"client ID mismatch":   func(s *PlatformServiceAccountSpec) { s.ClientID = "hypershell-frontend" },
		"missing account ID":   func(s *PlatformServiceAccountSpec) { s.ServiceAccountID = "" },
		"missing issuer":       func(s *PlatformServiceAccountSpec) { s.ExpectedIssuer = "" },
		"negative lifetime":    func(s *PlatformServiceAccountSpec) { s.AccessTokenLifetimeSeconds = -1 },
		"gateway style prefix": func(s *PlatformServiceAccountSpec) { s.ClientID = "hs-sa-" + s.ServiceAccountID },
	} {
		spec := fake.spec()
		mutate(&spec)
		if _, err := client.ProvisionPlatformServiceAccount(t.Context(), spec); !errors.Is(err, ErrInvalidPlatformSpec) {
			t.Errorf("%s: error = %v, want ErrInvalidPlatformSpec", name, err)
		}
	}
	if len(fake.writes) != 0 {
		t.Errorf("invalid specifications caused Keycloak writes: %v", fake.writes)
	}
}

func TestProvisionPlatformServiceAccountUsesDefaultLifetime(t *testing.T) {
	fake := newPlatformKeycloak(t)
	spec := fake.spec()
	spec.AccessTokenLifetimeSeconds = 0
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
	if _, err := client.ProvisionPlatformServiceAccount(t.Context(), spec); err != nil {
		t.Fatalf("ProvisionPlatformServiceAccount() error = %v", err)
	}
	if got := fake.client.Attributes[accessTokenLifespanAttribute]; got != "300" {
		t.Fatalf("access token lifespan = %q, want 300", got)
	}
}

func TestProvisionPlatformServiceAccountFailsWithoutCreatorRealmRole(t *testing.T) {
	fake := newPlatformKeycloak(t)
	fake.realmRoles = map[string]string{"platform:admin": "admin-role-id"}
	fake.provisionerRealmRoles = []string{"platform:admin"}
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
	_, err := client.ProvisionPlatformServiceAccount(t.Context(), fake.spec())
	if err == nil || !strings.Contains(err.Error(), "realm role gateway:creator is neither offered for the management scope nor held by the provisioner client provisioner") {
		t.Fatalf("ProvisionPlatformServiceAccount() error = %v, want a missing realm role error", err)
	}
	if fake.createdPayload != nil {
		t.Error("client was created although the realm role is missing")
	}
}

// RHBK 26.6 offers the provisioner client no roles for the management scope.
// The role then comes from the provisioner's own service-account user, which
// holds gateway:creator.
func TestProvisionPlatformServiceAccountFindsCreatorRoleThroughTheProvisionerUser(t *testing.T) {
	fake := newPlatformKeycloak(t)
	fake.hideAvailableRoles = true
	fake.provisionerRealmRoles = []string{"default-roles-realm", PlatformServiceAccountRole}
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
	provisioned, err := client.ProvisionPlatformServiceAccount(t.Context(), fake.spec())
	if err != nil {
		t.Fatalf("ProvisionPlatformServiceAccount() error = %v", err)
	}
	if provisioned.ClientSecret == "" {
		t.Error("no client secret returned")
	}
	if !slices.Equal(fake.scopeRealmRoles, []string{PlatformServiceAccountRole}) {
		t.Errorf("management scope realm roles = %v, want only %s", fake.scopeRealmRoles, PlatformServiceAccountRole)
	}
	if !slices.Equal(fake.userRealmRoles, []string{PlatformServiceAccountRole}) {
		t.Errorf("service-account realm roles = %v, want only %s", fake.userRealmRoles, PlatformServiceAccountRole)
	}
}

func TestProvisionPlatformServiceAccountFailsWhenNeitherSourceHasTheCreatorRole(t *testing.T) {
	fake := newPlatformKeycloak(t)
	fake.hideAvailableRoles = true
	fake.provisionerRealmRoles = []string{"default-roles-realm"}
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
	_, err := client.ProvisionPlatformServiceAccount(t.Context(), fake.spec())
	if err == nil || !strings.Contains(err.Error(), "neither offered for the management scope nor held by the provisioner client") {
		t.Fatalf("ProvisionPlatformServiceAccount() error = %v, want a missing realm role error", err)
	}
	if fake.createdPayload != nil {
		t.Error("client was created although the realm role was not found")
	}
}

func TestProvisionPlatformServiceAccountFailsWhenTheProvisionerClientIsNotFound(t *testing.T) {
	fake := newPlatformKeycloak(t)
	fake.hideAvailableRoles = true
	fake.provisionerMissing = true
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
	_, err := client.ProvisionPlatformServiceAccount(t.Context(), fake.spec())
	if err == nil || !strings.Contains(err.Error(), "neither offered for the management scope nor held by the provisioner client") {
		t.Fatalf("ProvisionPlatformServiceAccount() error = %v, want a missing realm role error", err)
	}
	if fake.createdPayload != nil {
		t.Error("client was created although the realm role was not found")
	}
}

func TestProvisionPlatformServiceAccountReportsAFailedProvisionerRoleRead(t *testing.T) {
	fake := newPlatformKeycloak(t)
	fake.hideAvailableRoles = true
	fake.provisionerRolesStatus = http.StatusForbidden
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
	_, err := client.ProvisionPlatformServiceAccount(t.Context(), fake.spec())
	if err == nil || !strings.Contains(err.Error(), "list provisioner realm roles") {
		t.Fatalf("ProvisionPlatformServiceAccount() error = %v, want the provisioner role read error", err)
	}
	if fake.createdPayload != nil {
		t.Error("client was created although the role read failed")
	}
}

func TestManagementScopeIsCreatedOnceAndConvergedOnLaterProvisions(t *testing.T) {
	fake := newPlatformKeycloak(t)
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
	if _, err := client.ProvisionPlatformServiceAccount(t.Context(), fake.spec()); err != nil {
		t.Fatalf("first provision: %v", err)
	}
	if fake.scopeCreates != 1 {
		t.Fatalf("scope creates = %d, want 1", fake.scopeCreates)
	}

	// A second account on a converged scope writes nothing to the scope.
	fake.client = nil
	fake.writes = nil
	if _, err := client.ProvisionPlatformServiceAccount(t.Context(), fake.spec()); err != nil {
		t.Fatalf("second provision: %v", err)
	}
	for _, write := range fake.writes {
		if strings.Contains(write, "/client-scopes") {
			t.Errorf("converged scope was written: %s", write)
		}
	}

	// Drift: platform:admin mapped to the scope, a changed audience, an injected
	// mapper, and a lost token-scope attribute.
	fake.client = nil
	fake.scopeRealmRoles = append(fake.scopeRealmRoles, "platform:admin")
	fake.scopeClientRoles = map[string][]string{"gateway-uuid": {"openshell-admin"}}
	drifted := fake.scopeMappers["hypershell-api-audience"]
	drifted.Config = map[string]string{"included.custom.audience": "another-api", "access.token.claim": "true"}
	fake.scopeMappers["hypershell-api-audience"] = drifted
	fake.scopeMappers["injected"] = kcScopeMapper{ID: "injected-id", Name: "injected", Protocol: "openid-connect", ProtocolMapper: "oidc-hardcoded-claim-mapper"}
	fake.scope.Attributes[scopeInTokenAttribute] = "false"

	if _, err := client.ProvisionPlatformServiceAccount(t.Context(), fake.spec()); err != nil {
		t.Fatalf("third provision: %v", err)
	}
	if fake.scopeCreates != 1 {
		t.Errorf("scope creates = %d, want 1", fake.scopeCreates)
	}
	if !slices.Equal(fake.scopeRealmRoles, []string{PlatformServiceAccountRole}) || len(fake.scopeClientRoles["gateway-uuid"]) != 0 {
		t.Errorf("scope roles after convergence: realm=%v client=%v", fake.scopeRealmRoles, fake.scopeClientRoles)
	}
	if got := fake.scopeMappers["hypershell-api-audience"].Config["included.custom.audience"]; got != ManagementAudience {
		t.Errorf("audience after convergence = %q", got)
	}
	if _, ok := fake.scopeMappers["injected"]; ok || len(fake.scopeMappers) != len(managementScopeMappers()) {
		t.Errorf("mappers after convergence = %v", fake.scopeMappers)
	}
	if fake.scope.Attributes[scopeInTokenAttribute] != "true" {
		t.Error("include.in.token.scope was not restored")
	}
}

func TestProvisionPlatformServiceAccountAdoptsItsOwnLeftoverClient(t *testing.T) {
	fake := newPlatformKeycloak(t)
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
	first, err := client.ProvisionPlatformServiceAccount(t.Context(), fake.spec())
	if err != nil {
		t.Fatalf("first provision: %v", err)
	}
	second, err := client.ProvisionPlatformServiceAccount(t.Context(), fake.spec())
	if err != nil {
		t.Fatalf("second provision: %v", err)
	}
	if second.ClientUUID != first.ClientUUID || second.Subject != first.Subject {
		t.Errorf("adopted identity changed: %#v -> %#v", first, second)
	}
	if second.ClientSecret == first.ClientSecret {
		t.Error("adopted client kept a secret that may already have been delivered")
	}

	// A failed attempt on an adopted client disables it and keeps it.
	fake.failGrant = true
	if _, err := client.ProvisionPlatformServiceAccount(t.Context(), fake.spec()); err == nil {
		t.Fatal("third provision: error = nil, want verification failure")
	}
	if fake.client == nil || fake.client.Enabled {
		t.Errorf("adopted client after failure = %#v, want present and disabled", fake.client)
	}
}

func TestProvisionPlatformServiceAccountRefusesToAdoptAForeignClient(t *testing.T) {
	fake := newPlatformKeycloak(t)
	fake.client = &kcClient{ID: platformTestUUID, ClientID: platformTestClientID, Enabled: true, Attributes: map[string]string{}}
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
	if _, err := client.ProvisionPlatformServiceAccount(t.Context(), fake.spec()); !errors.Is(err, ErrNotManaged) {
		t.Fatalf("ProvisionPlatformServiceAccount() error = %v, want ErrNotManaged", err)
	}
	if fake.client == nil || !fake.client.Enabled || fake.deletes != 0 {
		t.Error("foreign client was modified")
	}
}

// Verifies: PLAT-PSA-04.01
func TestRegeneratePlatformServiceAccountSecretReplacesTheSecret(t *testing.T) {
	fake := newPlatformKeycloak(t)
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
	provisioned, err := client.ProvisionPlatformServiceAccount(t.Context(), fake.spec())
	if err != nil {
		t.Fatalf("ProvisionPlatformServiceAccount() error = %v", err)
	}
	rolesBefore := slices.Clone(fake.userRealmRoles)

	secret, err := client.RegeneratePlatformServiceAccountSecret(t.Context(), provisioned.ClientUUID, platformTestAccountID)
	if err != nil {
		t.Fatalf("RegeneratePlatformServiceAccountSecret() error = %v", err)
	}
	if secret == "" || secret == provisioned.ClientSecret {
		t.Fatalf("regenerated secret = %q, want a new value", secret)
	}
	if status := fake.grantStatus(t, provisioned.ClientSecret); status != http.StatusUnauthorized {
		t.Errorf("grant with the old secret returned %d, want 401", status)
	}
	if status := fake.grantStatus(t, secret); status != http.StatusOK {
		t.Errorf("grant with the new secret returned %d, want 200", status)
	}
	if !slices.Equal(fake.userRealmRoles, rolesBefore) || !fake.client.Enabled {
		t.Error("regeneration changed roles or the enabled state")
	}
}

func TestPlatformOperationsRejectClientsOfAnotherOwner(t *testing.T) {
	for name, existing := range map[string]*kcClient{
		"unmanaged client": {ID: platformTestUUID, ClientID: "hypershell-frontend", Enabled: true},
		"gateway service account": {ID: platformTestUUID, ClientID: "hs-sa-gateway-account-id", Enabled: true, Attributes: map[string]string{
			managedAttribute: "true", serviceAccountIDAttribute: platformTestAccountID,
		}},
		"another platform account": {ID: platformTestUUID, ClientID: "hs-psa-other", Enabled: true, Attributes: map[string]string{
			platformManagedAttribute: "true", platformServiceAccountIDAttribute: "other",
		}},
		"marker on a renamed client": {ID: platformTestUUID, ClientID: "hypershell-frontend", Enabled: true, Attributes: map[string]string{
			platformManagedAttribute: "true", platformServiceAccountIDAttribute: platformTestAccountID,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			fake := newPlatformKeycloak(t)
			fake.client = existing
			client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
			if _, err := client.RegeneratePlatformServiceAccountSecret(t.Context(), platformTestUUID, platformTestAccountID); !errors.Is(err, ErrNotManaged) {
				t.Errorf("Regenerate error = %v, want ErrNotManaged", err)
			}
			if err := client.SetPlatformServiceAccountEnabled(t.Context(), platformTestUUID, platformTestAccountID, false); !errors.Is(err, ErrNotManaged) {
				t.Errorf("SetEnabled error = %v, want ErrNotManaged", err)
			}
			if err := client.DeletePlatformServiceAccount(t.Context(), platformTestUUID, platformTestAccountID); !errors.Is(err, ErrNotManaged) {
				t.Errorf("Delete error = %v, want ErrNotManaged", err)
			}
			if len(fake.writes) != 0 {
				t.Errorf("foreign client was written: %v", fake.writes)
			}
		})
	}
}

// Verifies: PLAT-PSA-12.02
func TestSetPlatformServiceAccountEnabledIsIdempotentAndKeepsTheSecret(t *testing.T) {
	fake := newPlatformKeycloak(t)
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
	provisioned, err := client.ProvisionPlatformServiceAccount(t.Context(), fake.spec())
	if err != nil {
		t.Fatalf("ProvisionPlatformServiceAccount() error = %v", err)
	}

	for range 2 {
		if err := client.SetPlatformServiceAccountEnabled(t.Context(), provisioned.ClientUUID, platformTestAccountID, false); err != nil {
			t.Fatalf("disable: %v", err)
		}
	}
	if fake.client.Enabled {
		t.Fatal("client is still enabled")
	}
	if status := fake.grantStatus(t, provisioned.ClientSecret); status == http.StatusOK {
		t.Error("disabled client obtained a token")
	}
	if !slices.Equal(fake.userRealmRoles, []string{PlatformServiceAccountRole}) {
		t.Errorf("disable changed roles: %v", fake.userRealmRoles)
	}

	fake.writes = nil
	for range 2 {
		if err := client.SetPlatformServiceAccountEnabled(t.Context(), provisioned.ClientUUID, platformTestAccountID, true); err != nil {
			t.Fatalf("enable: %v", err)
		}
	}
	if len(fake.writes) != 1 {
		t.Errorf("two enable calls caused writes %v, want exactly one", fake.writes)
	}
	if status := fake.grantStatus(t, provisioned.ClientSecret); status != http.StatusOK {
		t.Errorf("grant with the unchanged secret returned %d after enable", status)
	}
}

func TestSetPlatformServiceAccountEnabledReportsAMissingClient(t *testing.T) {
	fake := newPlatformKeycloak(t)
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
	for _, uuid := range []string{"gone-uuid", ""} {
		if err := client.SetPlatformServiceAccountEnabled(t.Context(), uuid, platformTestAccountID, true); !errors.Is(err, ErrNotFound) {
			t.Errorf("uuid %q: error = %v, want ErrNotFound", uuid, err)
		}
	}
}

func TestDeletePlatformServiceAccountDisablesThenDeletes(t *testing.T) {
	fake := newPlatformKeycloak(t)
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
	provisioned, err := client.ProvisionPlatformServiceAccount(t.Context(), fake.spec())
	if err != nil {
		t.Fatalf("ProvisionPlatformServiceAccount() error = %v", err)
	}
	fake.writes = nil
	if err := client.DeletePlatformServiceAccount(t.Context(), provisioned.ClientUUID, platformTestAccountID); err != nil {
		t.Fatalf("DeletePlatformServiceAccount() error = %v", err)
	}
	clientPath := "/admin/realms/realm/clients/" + platformTestUUID
	if want := []string{"PUT " + clientPath, "DELETE " + clientPath}; !slices.Equal(fake.writes, want) {
		t.Errorf("writes = %v, want %v", fake.writes, want)
	}
	if fake.client != nil {
		t.Error("client still exists")
	}
	if fake.scope == nil {
		t.Error("the shared management scope must survive an account delete")
	}
}

func TestDeletePlatformServiceAccountTreatsAMissingClientAsSuccess(t *testing.T) {
	fake := newPlatformKeycloak(t)
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
	// By UUID, and by clientId when the UUID was never saved.
	for _, uuid := range []string{"gone-uuid", ""} {
		if err := client.DeletePlatformServiceAccount(t.Context(), uuid, platformTestAccountID); err != nil {
			t.Errorf("uuid %q: DeletePlatformServiceAccount() error = %v, want nil", uuid, err)
		}
	}
	if len(fake.writes) != 0 {
		t.Errorf("delete of a missing client wrote: %v", fake.writes)
	}
}

func TestPlatformOperationsResolveTheClientByClientIDWithoutAUUID(t *testing.T) {
	fake := newPlatformKeycloak(t)
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
	if _, err := client.ProvisionPlatformServiceAccount(t.Context(), fake.spec()); err != nil {
		t.Fatalf("ProvisionPlatformServiceAccount() error = %v", err)
	}

	if err := client.SetPlatformServiceAccountEnabled(t.Context(), "", platformTestAccountID, false); err != nil {
		t.Fatalf("SetPlatformServiceAccountEnabled() without UUID: %v", err)
	}
	if fake.client.Enabled {
		t.Fatal("client found by clientId was not disabled")
	}
	if err := client.DeletePlatformServiceAccount(t.Context(), "", platformTestAccountID); err != nil {
		t.Fatalf("DeletePlatformServiceAccount() without UUID: %v", err)
	}
	if fake.client != nil || fake.deletes != 1 {
		t.Fatal("client found by clientId was not deleted")
	}
}

func TestPlatformOperationsWithoutAUUIDStillCheckOwnership(t *testing.T) {
	fake := newPlatformKeycloak(t)
	// Same clientId, but not marked as a managed platform service account.
	fake.client = &kcClient{ID: platformTestUUID, ClientID: platformTestClientID, Enabled: true, Attributes: map[string]string{}}
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
	if err := client.DeletePlatformServiceAccount(t.Context(), "", platformTestAccountID); !errors.Is(err, ErrNotManaged) {
		t.Errorf("Delete error = %v, want ErrNotManaged", err)
	}
	if err := client.SetPlatformServiceAccountEnabled(t.Context(), "", platformTestAccountID, false); !errors.Is(err, ErrNotManaged) {
		t.Errorf("SetEnabled error = %v, want ErrNotManaged", err)
	}
	if len(fake.writes) != 0 || fake.client == nil {
		t.Errorf("unmanaged client was written: %v", fake.writes)
	}
}

// platformKeycloak is a small stateful Keycloak. Its token endpoint derives the
// audience and the roles from the scope, mapper, and role state the client under
// test wrote, so a missing link or mapper shows up as a verification failure.
type platformKeycloak struct {
	t      *testing.T
	server *httptest.Server
	mu     sync.Mutex

	realmRoles       map[string]string
	client           *kcClient
	createdPayload   map[string]any
	secret           string
	secretSeq        int
	userRealmRoles   []string
	scope            *kcClientScope
	scopeCreates     int
	scopeMappers     map[string]kcScopeMapper
	scopeRealmRoles  []string
	scopeClientRoles map[string][]string
	mapperSeq        int
	deletes          int
	writes           []string
	grantScopes      []string

	failGrant        bool
	failPath         string
	tokenLifetime    int64
	tokenSubject     string
	extraTokenRoles  []string
	dropTokenRoles   bool
	extraAudience    string
	unscopedAudience string
	extraClaims      map[string]any

	// hideAvailableRoles makes the available-roles list empty, like Keycloak
	// without the v1 fine-grained admin permissions (RHBK 26.6).
	hideAvailableRoles bool
	// provisionerRealmRoles are the direct realm roles of the provisioner
	// client's own service-account user.
	provisionerRealmRoles []string
	// provisionerMissing hides the provisioner client from a clientId lookup.
	provisionerMissing bool
	// provisionerRolesStatus, when set, is the status of the provisioner
	// user's realm role-mappings read.
	provisionerRolesStatus int
}

func newPlatformKeycloak(t *testing.T) *platformKeycloak {
	t.Helper()
	fake := &platformKeycloak{
		t:            t,
		realmRoles:   map[string]string{PlatformServiceAccountRole: "creator-role-id", "platform:admin": "admin-role-id", "default-roles-realm": "default-role-id"},
		scopeMappers: map[string]kcScopeMapper{},
		tokenSubject: platformTestSubject,
	}
	fake.server = httptest.NewServer(http.HandlerFunc(fake.serveHTTP))
	t.Cleanup(fake.server.Close)
	return fake
}

func (f *platformKeycloak) spec() PlatformServiceAccountSpec {
	return PlatformServiceAccountSpec{
		ClientID: platformTestClientID, DisplayName: "fleet-bot", ServiceAccountID: platformTestAccountID,
		CreatorUserID: "creator-id", ExpectedIssuer: f.server.URL + "/realms/realm",
		AccessTokenLifetimeSeconds: 300,
	}
}

func (f *platformKeycloak) grantStatus(t *testing.T, secret string) int {
	t.Helper()
	response, err := http.PostForm(f.server.URL+"/realms/realm/protocol/openid-connect/token", url.Values{
		"grant_type": {"client_credentials"}, "client_id": {platformTestClientID},
		"client_secret": {secret}, "scope": {ManagementScopeName},
	})
	if err != nil {
		t.Fatalf("token request: %v", err)
	}
	_ = response.Body.Close()
	return response.StatusCode
}

func (f *platformKeycloak) roles(names []string) []kcRole {
	out := make([]kcRole, 0, len(names))
	for _, name := range names {
		out = append(out, kcRole{ID: f.realmRoles[name], Name: name})
	}
	return out
}

func (f *platformKeycloak) decode(r *http.Request, target any) {
	f.t.Helper()
	if err := json.NewDecoder(r.Body).Decode(target); err != nil {
		f.t.Errorf("decode %s %s: %v", r.Method, r.URL.Path, err)
	}
}

func removeNames(current []string, remove []kcRole) []string {
	return slices.DeleteFunc(current, func(name string) bool {
		return slices.ContainsFunc(remove, func(role kcRole) bool { return role.Name == name })
	})
}

func (f *platformKeycloak) serveHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/realms/realm/protocol/openid-connect/token" {
		f.token(w, r)
		return
	}
	if r.Method != http.MethodGet {
		f.writes = append(f.writes, r.Method+" "+r.URL.Path)
	}
	if f.failPath != "" && r.URL.Path == f.failPath && r.Method != http.MethodGet {
		http.Error(w, "provider-sensitive-body", http.StatusInternalServerError)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/admin/realms/realm")
	clientPath := "/clients/" + platformTestUUID
	userPath := "/users/" + platformTestSubject + "/role-mappings"
	scopePath := "/client-scopes/" + platformTestScopeID
	notFound := func() { http.Error(w, fmt.Sprintf("unexpected %s %s", r.Method, r.URL.Path), http.StatusNotFound) }

	switch {
	case strings.HasPrefix(path, "/roles") && r.Method == http.MethodGet:
		// Like the real provisioner client: no view-realm, so no role reads.
		w.WriteHeader(http.StatusForbidden)
	case path == scopePath+"/scope-mappings/realm/available" && r.Method == http.MethodGet:
		available := []string{}
		for name := range f.realmRoles {
			if f.hideAvailableRoles {
				break
			}
			if !slices.Contains(f.scopeRealmRoles, name) {
				available = append(available, name)
			}
		}
		_ = json.NewEncoder(w).Encode(f.roles(available))

	case path == "/client-scopes" && r.Method == http.MethodGet:
		scopes := []kcClientScope{{ID: "profile-id", Name: "profile", Protocol: "openid-connect"}}
		if f.scope != nil {
			scopes = append(scopes, *f.scope)
		}
		_ = json.NewEncoder(w).Encode(scopes)
	case path == "/client-scopes" && r.Method == http.MethodPost:
		if f.scope != nil {
			w.WriteHeader(http.StatusConflict)
			return
		}
		var scope kcClientScope
		f.decode(r, &scope)
		scope.ID = platformTestScopeID
		f.scope = &scope
		f.scopeCreates++
		w.WriteHeader(http.StatusCreated)
	case path == scopePath && r.Method == http.MethodPut && f.scope != nil:
		var scope kcClientScope
		f.decode(r, &scope)
		scope.ID = platformTestScopeID
		f.scope = &scope
		w.WriteHeader(http.StatusNoContent)
	case path == scopePath+"/protocol-mappers/models" && r.Method == http.MethodGet:
		mappers := make([]kcScopeMapper, 0, len(f.scopeMappers))
		for _, mapper := range f.scopeMappers {
			mappers = append(mappers, mapper)
		}
		_ = json.NewEncoder(w).Encode(mappers)
	case path == scopePath+"/protocol-mappers/models" && r.Method == http.MethodPost:
		var mapper kcScopeMapper
		f.decode(r, &mapper)
		f.mapperSeq++
		mapper.ID = fmt.Sprintf("mapper-%d", f.mapperSeq)
		f.scopeMappers[mapper.Name] = mapper
		w.WriteHeader(http.StatusCreated)
	case strings.HasPrefix(path, scopePath+"/protocol-mappers/models/"):
		id := strings.TrimPrefix(path, scopePath+"/protocol-mappers/models/")
		for name, mapper := range f.scopeMappers {
			if mapper.ID != id {
				continue
			}
			switch r.Method {
			case http.MethodPut:
				var updated kcScopeMapper
				f.decode(r, &updated)
				delete(f.scopeMappers, name)
				f.scopeMappers[updated.Name] = updated
			case http.MethodDelete:
				delete(f.scopeMappers, name)
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		notFound()
	case path == scopePath+"/scope-mappings" && r.Method == http.MethodGet:
		clientMappings := map[string]any{}
		for id, names := range f.scopeClientRoles {
			mappings := make([]kcRole, 0, len(names))
			for _, name := range names {
				mappings = append(mappings, kcRole{ID: name + "-id", Name: name})
			}
			clientMappings["client-"+id] = map[string]any{"id": id, "mappings": mappings}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"realmMappings": f.roles(f.scopeRealmRoles), "clientMappings": clientMappings})
	case path == scopePath+"/scope-mappings/realm":
		var roles []kcRole
		f.decode(r, &roles)
		if r.Method == http.MethodDelete {
			f.scopeRealmRoles = removeNames(f.scopeRealmRoles, roles)
		} else {
			for _, role := range roles {
				f.scopeRealmRoles = append(f.scopeRealmRoles, role.Name)
			}
		}
		w.WriteHeader(http.StatusNoContent)
	case strings.HasPrefix(path, scopePath+"/scope-mappings/clients/") && r.Method == http.MethodDelete:
		delete(f.scopeClientRoles, strings.TrimPrefix(path, scopePath+"/scope-mappings/clients/"))
		w.WriteHeader(http.StatusNoContent)

	case path == "/clients" && r.Method == http.MethodGet && r.URL.Query().Get("clientId") == platformTestProvisionerClientID:
		clients := []kcClient{}
		if !f.provisionerMissing {
			clients = append(clients, kcClient{ID: platformTestProvisionerUUID, ClientID: platformTestProvisionerClientID})
		}
		_ = json.NewEncoder(w).Encode(clients)
	case path == "/clients/"+platformTestProvisionerUUID+"/service-account-user" && r.Method == http.MethodGet:
		_ = json.NewEncoder(w).Encode(map[string]string{"id": platformTestProvisionerSubject})
	case path == "/users/"+platformTestProvisionerSubject+"/role-mappings/realm" && r.Method == http.MethodGet:
		if f.provisionerRolesStatus != 0 {
			w.WriteHeader(f.provisionerRolesStatus)
			return
		}
		_ = json.NewEncoder(w).Encode(f.roles(f.provisionerRealmRoles))
	case path == "/clients" && r.Method == http.MethodGet:
		clients := []kcClient{}
		if f.client != nil && (r.URL.Query().Get("clientId") == "" || r.URL.Query().Get("clientId") == f.client.ClientID) {
			clients = append(clients, *f.client)
		}
		_ = json.NewEncoder(w).Encode(clients)
	case path == "/clients" && r.Method == http.MethodPost:
		if f.client != nil {
			w.WriteHeader(http.StatusConflict)
			return
		}
		body, _ := io.ReadAll(r.Body)
		f.createdPayload = map[string]any{}
		var created kcClient
		if err := json.Unmarshal(body, &f.createdPayload); err != nil {
			f.t.Errorf("decode client: %v", err)
		}
		if err := json.Unmarshal(body, &created); err != nil {
			f.t.Errorf("decode client: %v", err)
		}
		created.ID = platformTestUUID
		f.client = &created
		f.secretSeq++
		f.secret = fmt.Sprintf("secret-%d", f.secretSeq)
		// Keycloak gives a new service-account user the realm default roles.
		f.userRealmRoles = []string{"default-roles-realm"}
		w.Header().Set("Location", f.server.URL+"/admin/realms/realm/clients/"+platformTestUUID)
		w.WriteHeader(http.StatusCreated)
	case f.client == nil && strings.HasPrefix(path, "/clients/"):
		notFound()
	case path == clientPath && r.Method == http.MethodGet:
		_ = json.NewEncoder(w).Encode(f.client)
	case path == clientPath && r.Method == http.MethodPut:
		updated := *f.client
		f.decode(r, &updated)
		// Like Keycloak, an update does not change the scope links.
		updated.ID, updated.DefaultClientScopes, updated.OptionalClientScopes = platformTestUUID, f.client.DefaultClientScopes, f.client.OptionalClientScopes
		f.client = &updated
		w.WriteHeader(http.StatusNoContent)
	case path == clientPath && r.Method == http.MethodDelete:
		f.client = nil
		f.deletes++
		w.WriteHeader(http.StatusNoContent)
	case path == clientPath+"/service-account-user":
		_ = json.NewEncoder(w).Encode(map[string]string{"id": platformTestSubject, "username": "service-account-" + f.client.ClientID})
	case path == clientPath+"/client-secret" && r.Method == http.MethodGet:
		_ = json.NewEncoder(w).Encode(map[string]string{"type": "secret", "value": f.secret})
	case path == clientPath+"/client-secret" && r.Method == http.MethodPost:
		f.secretSeq++
		f.secret = fmt.Sprintf("secret-%d", f.secretSeq)
		_ = json.NewEncoder(w).Encode(map[string]string{"type": "secret", "value": f.secret})
	case path == clientPath+"/default-client-scopes/"+platformTestScopeID && r.Method == http.MethodDelete:
		f.client.DefaultClientScopes = slices.DeleteFunc(f.client.DefaultClientScopes, func(name string) bool { return name == ManagementScopeName })
		w.WriteHeader(http.StatusNoContent)
	case path == clientPath+"/optional-client-scopes/"+platformTestScopeID && r.Method == http.MethodPut:
		if !slices.Contains(f.client.OptionalClientScopes, ManagementScopeName) {
			f.client.OptionalClientScopes = append(f.client.OptionalClientScopes, ManagementScopeName)
		}
		w.WriteHeader(http.StatusNoContent)

	case path == userPath && r.Method == http.MethodGet:
		_ = json.NewEncoder(w).Encode(map[string]any{"realmMappings": f.roles(f.userRealmRoles), "clientMappings": map[string]any{}})
	case path == userPath+"/realm":
		var roles []kcRole
		f.decode(r, &roles)
		if r.Method == http.MethodDelete {
			f.userRealmRoles = removeNames(f.userRealmRoles, roles)
		} else {
			for _, role := range roles {
				f.userRealmRoles = append(f.userRealmRoles, role.Name)
			}
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		notFound()
	}
}

// token is called with f.mu held.
func (f *platformKeycloak) token(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	form, _ := url.ParseQuery(string(body))
	if form.Get("client_id") == "provisioner" {
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "admin-token", "expires_in": 300})
		return
	}
	if f.failGrant {
		http.Error(w, "provider-sensitive-body "+f.secret, http.StatusBadRequest)
		return
	}
	if f.client == nil || !f.client.Enabled || form.Get("client_id") != f.client.ClientID || form.Get("client_secret") != f.secret {
		http.Error(w, `{"error":"invalid_client"}`, http.StatusUnauthorized)
		return
	}
	scope := form.Get("scope")
	f.grantScopes = append(f.grantScopes, scope)
	lifetime := f.tokenLifetime
	if lifetime == 0 {
		_, _ = fmt.Sscan(f.client.Attributes[accessTokenLifespanAttribute], &lifetime)
	}
	now := time.Now().Unix()
	claims := jwt.MapClaims{"iss": f.server.URL + "/realms/realm", "azp": f.client.ClientID, "iat": now, "exp": now + lifetime}
	if scope == ManagementScopeName && slices.Contains(f.client.OptionalClientScopes, ManagementScopeName) {
		audiences := []string{}
		if mapper, ok := f.scopeMappers["hypershell-api-audience"]; ok {
			audiences = append(audiences, mapper.Config["included.custom.audience"])
		}
		if f.extraAudience != "" {
			audiences = append(audiences, f.extraAudience)
		}
		claims["aud"] = audiences
		if _, ok := f.scopeMappers["sub"]; ok {
			claims["sub"] = f.tokenSubject
		}
		if mapper, ok := f.scopeMappers["realm-roles"]; ok && !f.dropTokenRoles {
			// fullScopeAllowed=false: user roles limited to the scope's role mappings.
			roles := []string{}
			for _, role := range f.userRealmRoles {
				if slices.Contains(f.scopeRealmRoles, role) {
					roles = append(roles, role)
				}
			}
			claims[mapper.Config["claim.name"]] = append(roles, f.extraTokenRoles...)
		}
		for name, value := range f.extraClaims {
			claims[name] = value
		}
	} else if f.unscopedAudience != "" {
		claims["aud"] = f.unscopedAudience
	}
	token, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("test-key"))
	_ = json.NewEncoder(w).Encode(map[string]any{"access_token": token, "expires_in": lifetime})
}
