package saauth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// loginAsAccount logs the test in as the fake platform's service account and
// drains the scope the login requested.
func loginAsAccount(t *testing.T, platform *fakePlatform) {
	t.Helper()
	var out bytes.Buffer
	cmd := loginCommand(&out)
	cmd.SetArgs([]string{"--url", platform.URL, "--client-id", testClientID, "--client-secret-file", secretFile(t, testSecret)})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("login: %v", err)
	}
	<-platform.scopes
}

// Verifies: PLAT-PSA-17.04
func TestGatewayTokenRequestsOnlyTheGatewayScope(t *testing.T) {
	platform := newFakePlatform(t)
	isolate(t)
	loginAsAccount(t, platform)

	gateway, token, err := GatewayTokenFor(context.Background(), "allowed")
	if err != nil {
		t.Fatalf("GatewayTokenFor: %v", err)
	}
	if scope := <-platform.scopes; scope != "hs-gw-allowed-client" {
		t.Fatalf("requested scope = %q, want only the gateway scope", scope)
	}
	if gateway.Name != "gw-allowed" {
		t.Errorf("gateway name = %q", gateway.Name)
	}
	if token.Audience != "allowed-client-audience" || token.AccessToken == "" || token.ExpiresAt == 0 {
		t.Errorf("token = audience %q, expires_at %d", token.Audience, token.ExpiresAt)
	}
	printed, err := json.Marshal(token)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(printed), testSecret) || strings.Contains(string(printed), testClientID) {
		t.Errorf("the printed token object carries client details: %s", printed)
	}
}

// Verifies: PLAT-PSA-17.03
func TestGatewayTokenWithoutARoleExplainsWhatToDo(t *testing.T) {
	platform := newFakePlatform(t)
	isolate(t)
	loginAsAccount(t, platform)

	for _, id := range []string{"denied", "hidden", "wrong-audience"} {
		_, token, err := GatewayTokenFor(context.Background(), id)
		if !errors.Is(err, ErrNoGatewayAccess) {
			t.Errorf("gateway %s: error = %v, want ErrNoGatewayAccess", id, err)
		}
		if token != nil {
			t.Errorf("gateway %s: a token was returned", id)
		}
	}
}

func TestGatewayTokenNeverSendsTheSecretToAnotherIssuer(t *testing.T) {
	platform := newFakePlatform(t)
	isolate(t)
	loginAsAccount(t, platform)
	before := platform.grants.Load()

	_, _, err := GatewayTokenFor(context.Background(), "other-issuer")
	if err == nil || !strings.Contains(err.Error(), "issuer") {
		t.Fatalf("error = %v, want an issuer mismatch", err)
	}
	if platform.grants.Load() != before {
		t.Fatal("a grant was attempted for a gateway of another issuer")
	}
}

func TestGatewayTokenNeedsAServiceAccountLogin(t *testing.T) {
	isolate(t)
	if _, _, err := GatewayTokenFor(context.Background(), "allowed"); !errors.Is(err, ErrNotServiceAccount) {
		t.Fatalf("error = %v, want ErrNotServiceAccount", err)
	}
}

func TestRegisterWithOpenShellWritesPrivateFiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	token := &GatewayToken{
		AccessToken: "token-value", ExpiresAt: 1234, Issuer: "https://issuer.example/realms/x",
		Audience: "aud", GatewayEndpoint: "gw.example:443", ClientID: testClientID,
	}

	dir, err := RegisterWithOpenShell("my-gw", token)
	if err != nil {
		t.Fatalf("RegisterWithOpenShell: %v", err)
	}
	if want := filepath.Join(home, ".config", "openshell", "gateways", "my-gw"); dir != want {
		t.Fatalf("directory = %q, want %q", dir, want)
	}
	for _, name := range []string{"metadata.json", "oidc_token.json"} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Errorf("%s mode = %o, want 600", name, mode)
		}
	}
	var metadata map[string]any
	raw, _ := os.ReadFile(filepath.Join(dir, "metadata.json"))
	if err := json.Unmarshal(raw, &metadata); err != nil {
		t.Fatal(err)
	}
	// The openshell CLI needs a full URL.
	if metadata["gateway_endpoint"] != "https://gw.example:443" || metadata["gateway_port"] != float64(443) {
		t.Errorf("endpoint = %v port = %v", metadata["gateway_endpoint"], metadata["gateway_port"])
	}
	if metadata["auth_mode"] != "oidc" || metadata["oidc_client_id"] != testClientID {
		t.Errorf("metadata = %v", metadata)
	}
	var saved map[string]any
	raw, _ = os.ReadFile(filepath.Join(dir, "oidc_token.json"))
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if saved["access_token"] != "token-value" || saved["client_id"] != testClientID {
		t.Errorf("token file = %v", saved)
	}
}

func TestRegisterWithOpenShellRefusesUnsafeNamesAndMissingEndpoint(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if _, err := RegisterWithOpenShell("../escape", &GatewayToken{GatewayEndpoint: "gw.example:443"}); err == nil {
		t.Error("a name with a path separator was accepted")
	}
	if _, err := RegisterWithOpenShell("ok", &GatewayToken{}); err == nil {
		t.Error("a gateway without an endpoint was registered")
	}
}
