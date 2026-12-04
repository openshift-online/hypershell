package serviceaccountkeycloak

import (
	"strings"
	"testing"
)

// Verifies: GTW-BKP-11.01
// A restore recreates a service account's client with its backed-up secret, so
// the account's client ID and secret equal those in the backup.
func TestProvisionServiceAccountKeepsRestoredSecret(t *testing.T) {
	fake := newServiceAccountKeycloak(t, []string{RoleUser}, false)
	fake.secret = "restored-secret"
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
	spec := fake.spec(RoleUser)
	spec.ClientSecret = "restored-secret"

	result, err := client.ProvisionServiceAccount(t.Context(), spec)
	if err != nil {
		t.Fatalf("ProvisionServiceAccount() error = %v", err)
	}
	if result.ClientSecret != "restored-secret" {
		t.Fatal("restored client must keep the backed-up secret")
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.created["secret"] != "restored-secret" {
		t.Fatal("client must be created with the backed-up secret")
	}
	if !fake.enabled {
		t.Fatal("a live restored account must be enabled after verification")
	}
}

func TestProvisionServiceAccountRejectsKeycloakIgnoringRestoredSecret(t *testing.T) {
	fake := newServiceAccountKeycloak(t, []string{RoleUser}, false)
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
	spec := fake.spec(RoleUser)
	spec.ClientSecret = "restored-secret"

	_, err := client.ProvisionServiceAccount(t.Context(), spec)
	if err == nil {
		t.Fatal("expected an error when Keycloak generated a different secret")
	}
	if strings.Contains(err.Error(), "restored-secret") || strings.Contains(err.Error(), fake.secret) {
		t.Fatalf("error leaked a secret: %v", err)
	}
	if !fake.deleted {
		t.Fatal("the partial client must be deleted")
	}
}

func TestProvisionServiceAccountDisabledSkipsTokenCheck(t *testing.T) {
	// failGrant makes any token request fail, so success proves no token was
	// requested for the disabled (expired) restored account.
	fake := newServiceAccountKeycloak(t, []string{RoleUser}, true)
	fake.secret = "restored-secret"
	client := NewClient(fake.server.URL, "realm", "provisioner", "admin-secret")
	spec := fake.spec(RoleUser)
	spec.ClientSecret = "restored-secret"
	spec.Disabled = true

	if _, err := client.ProvisionServiceAccount(t.Context(), spec); err != nil {
		t.Fatalf("ProvisionServiceAccount() error = %v", err)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.enabled {
		t.Fatal("an expired restored account must stay disabled")
	}
	if enabled, _ := fake.created["enabled"].(bool); enabled {
		t.Fatal("client must be created disabled")
	}
}
