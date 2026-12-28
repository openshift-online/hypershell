package keycloak

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Verifies: PLAT-CITR-28.01
func TestRevokeCITrust_RemovesMapperAndGroup(t *testing.T) {
	server, state := newFakeCIKeycloak(t)
	client := ciTestClient(server)
	spec := githubSpec()
	if err := client.EnsureCIFederation(t.Context(), spec); err != nil {
		t.Fatalf("EnsureCIFederation: %v", err)
	}
	if _, ok := state.groups[spec.GroupName()]; !ok {
		t.Fatalf("precondition: group %q should exist", spec.GroupName())
	}

	removed, err := client.RevokeCITrustMapper(t.Context(), spec.IdpAlias, spec.TrustID)
	if err != nil || !removed {
		t.Fatalf("RevokeCITrustMapper = %v, %v; want true, nil", removed, err)
	}
	if _, ok := state.idpMappers[ciTrustMapperPrefix+spec.TrustID]; ok {
		t.Error("subject mapper should be removed")
	}
	removed, err = client.DeleteCITrustGroup(t.Context(), spec.GroupName())
	if err != nil || !removed {
		t.Fatalf("DeleteCITrustGroup = %v, %v; want true, nil", removed, err)
	}
	if _, ok := state.groups[spec.GroupName()]; ok {
		t.Error("per-trust group should be removed")
	}

	// A second pass finds both absent: idempotent.
	if removed, err := client.RevokeCITrustMapper(t.Context(), spec.IdpAlias, spec.TrustID); err != nil || removed {
		t.Errorf("second RevokeCITrustMapper = %v, %v; want false, nil", removed, err)
	}
	if removed, err := client.DeleteCITrustGroup(t.Context(), spec.GroupName()); err != nil || removed {
		t.Errorf("second DeleteCITrustGroup = %v, %v; want false, nil", removed, err)
	}
}

// Verifies: PLAT-CITR-28
func TestRevokeCITrustMapper_EmptyAliasOrMissingIdPIsAbsent(t *testing.T) {
	server, state := newFakeCIKeycloak(t)
	client := ciTestClient(server)
	if removed, err := client.RevokeCITrustMapper(t.Context(), "", "trust-123"); err != nil || removed {
		t.Errorf("empty alias = %v, %v; want false, nil", removed, err)
	}
	state.idpExists = false
	if removed, err := client.RevokeCITrustMapper(t.Context(), testIdpAlias, "trust-123"); err != nil || removed {
		t.Errorf("missing IdP = %v, %v; want false, nil", removed, err)
	}
}

// Verifies: PLAT-CITR-28.05
func TestDeleteCITrustGroup_FailedReadIsAnError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/realms/"+testRealm+"/protocol/openid-connect/token" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"t","expires_in":300}`))
			return
		}
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)
	client := ciTestClient(server)
	if _, err := client.DeleteCITrustGroup(t.Context(), "gh-acme-citrust-abc"); err == nil {
		t.Fatal("a failed group read must be an error, not absent")
	}
	if _, err := client.RevokeCITrustMapper(t.Context(), testIdpAlias, "abc"); err == nil {
		t.Fatal("a failed mapper read must be an error, not absent")
	}
}

// Verifies: PLAT-CITR-28.03
func TestRemoveGatewayExchangeAuthorization_FGAPv1DetachesOnlyRequesterPolicy(t *testing.T) {
	server, state := newFakeCIKeycloak(t)
	client := ciTestClient(server)
	spec := githubSpec()
	spec.Mode = TokenExchangeModeFGAPv1
	if err := client.EnsureCIFederation(t.Context(), spec); err != nil {
		t.Fatalf("EnsureCIFederation: %v", err)
	}
	state.permPolicies[testGatewayTEPermID]["other-policy"] = true
	idpBefore := len(state.permPolicies[testIdpTEPermID])

	removed, err := client.RemoveGatewayExchangeAuthorization(t.Context(), TokenExchangeModeFGAPv1, testFederationID, testGatewayClientID)
	if err != nil || !removed {
		t.Fatalf("RemoveGatewayExchangeAuthorization = %v, %v; want true, nil", removed, err)
	}
	if state.permPolicies[testGatewayTEPermID][testFedPolicyID] {
		t.Error("the requester policy should be detached from the gateway permission")
	}
	if !state.permPolicies[testGatewayTEPermID]["other-policy"] {
		t.Error("another policy on the gateway permission must stay attached")
	}
	if len(state.permPolicies[testIdpTEPermID]) != idpBefore || !state.permPolicies[testIdpTEPermID][testFedPolicyID] {
		t.Error("the IdP token-exchange grant must stay unchanged")
	}

	removed, err = client.RemoveGatewayExchangeAuthorization(t.Context(), TokenExchangeModeFGAPv1, testFederationID, testGatewayClientID)
	if err != nil || removed {
		t.Errorf("second removal = %v, %v; want false, nil", removed, err)
	}
}

// Verifies: PLAT-CITR-28
func TestRemoveGatewayExchangeAuthorization_V2RemovesAttribute(t *testing.T) {
	server, state := newFakeCIKeycloak(t)
	client := ciTestClient(server)
	state.gatewayAttrs = map[string]string{standardTokenExchangeEnabledAttribute: "true", "keep": "me"}

	removed, err := client.RemoveGatewayExchangeAuthorization(t.Context(), TokenExchangeModeV2Attribute, testFederationID, testGatewayClientID)
	if err != nil || !removed {
		t.Fatalf("RemoveGatewayExchangeAuthorization = %v, %v; want true, nil", removed, err)
	}
	if _, ok := state.gatewayAttrs[standardTokenExchangeEnabledAttribute]; ok {
		t.Error("the exchange attribute should be removed")
	}
	if state.gatewayAttrs["keep"] != "me" {
		t.Error("other attributes must stay")
	}
	if removed, err := client.RemoveGatewayExchangeAuthorization(t.Context(), TokenExchangeModeV2Attribute, testFederationID, testGatewayClientID); err != nil || removed {
		t.Errorf("second removal = %v, %v; want false, nil", removed, err)
	}
}

// Verifies: PLAT-CITR-29.05
func TestRemoveGatewayExchangeAuthorization_MissingClientIsAbsent(t *testing.T) {
	server, state := newFakeCIKeycloak(t)
	client := ciTestClient(server)
	state.gatewayClientExists = false
	for _, mode := range []TokenExchangeMode{TokenExchangeModeFGAPv1, TokenExchangeModeV2Attribute} {
		if removed, err := client.RemoveGatewayExchangeAuthorization(t.Context(), mode, testFederationID, testGatewayClientID); err != nil || removed {
			t.Errorf("%s: missing client = %v, %v; want false, nil", mode, removed, err)
		}
	}
	if exists, err := client.GatewayClientExists(t.Context(), testGatewayClientID); err != nil || exists {
		t.Errorf("GatewayClientExists = %v, %v; want false, nil", exists, err)
	}
}

// Verifies: PLAT-CITR-30.05
func TestListCITrustArtifacts_OnlyTrustNameForms(t *testing.T) {
	server, state := newFakeCIKeycloak(t)
	client := ciTestClient(server)
	state.idpMappers["citrust-abc"] = idpMapper{ID: "m-1", Name: "citrust-abc"}
	state.idpMappers["repository-claim"] = idpMapper{ID: "m-2", Name: "repository-claim"}
	state.idpMappers["citrust-bad-id"] = idpMapper{ID: "m-3", Name: "citrust-bad-id"}
	state.groups["gh-acme-citrust-abc"] = "g-1"
	state.groups["-citrust-xyz"] = "g-2"
	state.groups["platform-admins"] = "g-3"

	mappers, err := client.ListCITrustMappers(t.Context(), testIdpAlias)
	if err != nil {
		t.Fatalf("ListCITrustMappers: %v", err)
	}
	if len(mappers) != 1 || mappers[0].TrustID != "abc" || mappers[0].ID != "m-1" {
		t.Errorf("mappers = %+v, want only citrust-abc", mappers)
	}
	groups, err := client.ListCITrustGroups(t.Context())
	if err != nil {
		t.Fatalf("ListCITrustGroups: %v", err)
	}
	if len(groups) != 1 || groups[0].TrustID != "abc" || groups[0].ID != "g-1" {
		t.Errorf("groups = %+v, want only gh-acme-citrust-abc", groups)
	}

	state.idpExists = false
	if mappers, err := client.ListCITrustMappers(t.Context(), testIdpAlias); err != nil || len(mappers) != 0 {
		t.Errorf("missing IdP = %v, %v; want none, nil", mappers, err)
	}
}

func TestCITrustIDFromNames(t *testing.T) {
	cases := []struct {
		name   string
		group  bool
		wantID string
		wantOK bool
	}{
		{"citrust-2abcDEF9", false, "2abcDEF9", true},
		{"citrust-", false, "", false},
		{"citrust-a-b", false, "", false},
		{"repository", false, "", false},
		{"gh-acme-citrust-2abc", true, "2abc", true},
		{"gl-my-citrust-team-citrust-xyz", true, "xyz", true},
		{"-citrust-xyz", true, "", false},
		{"gh-acme-citrust-", true, "", false},
	}
	for _, tc := range cases {
		var id string
		var ok bool
		if tc.group {
			id, ok = CITrustIDFromGroupName(tc.name)
		} else {
			id, ok = CITrustIDFromMapperName(tc.name)
		}
		if id != tc.wantID || ok != tc.wantOK {
			t.Errorf("%q: got %q, %v; want %q, %v", tc.name, id, ok, tc.wantID, tc.wantOK)
		}
	}
}
