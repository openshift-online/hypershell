package saauth

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v4"
	"github.com/spf13/cobra"

	"github.com/openshift-online/hypershell/components/cli/pkg/config"
	"github.com/openshift-online/hypershell/components/cli/pkg/connection"
)

const (
	testClientID = "hs-psa-test"
	testSecret   = "test-only-secret-value"
)

// fakePlatform is the HyperShell API login discovery, the issuer and one API
// endpoint in a single loopback server.
type fakePlatform struct {
	*httptest.Server
	grants   atomic.Int32
	lifetime time.Duration
	scopes   chan string
}

func newFakePlatform(t *testing.T) *fakePlatform {
	t.Helper()
	platform := &fakePlatform{lifetime: 5 * time.Minute, scopes: make(chan string, 16)}
	mux := http.NewServeMux()
	platform.Server = httptest.NewServer(mux)
	t.Cleanup(platform.Close)
	issuer := platform.URL + "/realms/test"
	writeJSON := func(w http.ResponseWriter, status int, value any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(value)
	}
	mux.HandleFunc("/api/hypershell/v1/auth/config", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"issuer_url": issuer})
	})
	mux.HandleFunc("/realms/test/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"issuer": issuer, "token_endpoint": issuer + "/token"})
	})
	mux.HandleFunc("/realms/test/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.PostForm.Get("grant_type") != "client_credentials" || r.PostForm.Get("client_id") != testClientID || r.PostForm.Get("client_secret") != testSecret {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_client"})
			return
		}
		scope := r.PostForm.Get("scope")
		// The issuer refuses a gateway scope that is not linked to the client.
		if scope == GatewayScopePrefix+"denied-client" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_scope"})
			return
		}
		platform.scopes <- scope
		serial := platform.grants.Add(1)
		claims := jwt.MapClaims{
			"preferred_username": "service-account-" + testClientID, "jti": serial,
			"exp": time.Now().Add(platform.lifetime).Unix(),
		}
		if client, isGateway := strings.CutPrefix(scope, GatewayScopePrefix); isGateway {
			claims["aud"] = []string{client + "-audience"}
		}
		token, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("test-signing-key"))
		writeJSON(w, http.StatusOK, map[string]any{"access_token": token, "expires_in": int(platform.lifetime.Seconds())})
	})
	mux.HandleFunc("/api/hypershell/v1/gateways", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": []any{}})
	})
	mux.HandleFunc("/api/hypershell/v1/gateways/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/api/hypershell/v1/gateways/")
		gatewayIssuer, audience := issuer, id+"-client-audience"
		switch id {
		case "allowed", "denied":
		case "other-issuer":
			gatewayIssuer = "https://elsewhere.example/realms/x"
		case "wrong-audience":
			audience = "another-audience"
		default:
			writeJSON(w, http.StatusNotFound, map[string]string{"reason": "resource not found"})
			return
		}
		oidc, _ := json.Marshal(map[string]string{"issuer": gatewayIssuer, "client_id": id + "-client", "audience": audience})
		writeJSON(w, http.StatusOK, map[string]any{"name": "gw-" + id, "route_address": "gw-" + id + ".example:443", "oidc": string(oidc)})
	})
	return platform
}

// isolate points hsctl at an empty configuration location and clears the
// environment mode, then installs the store like main does.
func isolate(t *testing.T) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("HYPERSHELL_CONFIG", file)
	t.Setenv(EnvURL, "")
	t.Setenv(EnvClientID, "")
	t.Setenv(EnvClientSecret, "")
	Install()
	t.Cleanup(func() {
		config.SetStore(nil)
		connection.SetTokenProviderFactory(nil)
	})
	return file
}

func loginCommand(out *bytes.Buffer) *cobra.Command {
	cmd := &cobra.Command{Use: "login", SilenceUsage: true, SilenceErrors: true, RunE: func(*cobra.Command, []string) error {
		return errors.New("generated login ran")
	}}
	flags := cmd.Flags()
	flags.String("url", "", "")
	flags.String("token", "", "")
	flags.String("token-file", "", "")
	flags.String("issuer-url", "", "")
	flags.String("client-id", "hypershell-cli", "")
	flags.Bool("insecure", false, "")
	flags.Bool("no-browser", false, "")
	WireLogin(cmd)
	cmd.SetOut(out)
	cmd.SetErr(out)
	return cmd
}

func secretFile(t *testing.T, value string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte(value+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func callAPI(t *testing.T) {
	t.Helper()
	conn, err := connection.NewConnectionBuilder().Build()
	if err != nil {
		t.Fatalf("build connection: %v", err)
	}
	defer conn.Close()
	response, err := conn.Get("/api/hypershell/v1/gateways", nil)
	if err != nil {
		t.Fatalf("API call: %v", err)
	}
	if err := response.Body.Close(); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("API status = %d, want 200", response.StatusCode)
	}
}

// Verifies: PLAT-PSA-16.01
func TestLoginFromSecretFileSavesAUsableServiceAccountSession(t *testing.T) {
	platform := newFakePlatform(t)
	file := isolate(t)
	var out bytes.Buffer
	cmd := loginCommand(&out)
	cmd.SetArgs([]string{"--url", platform.URL, "--client-id", testClientID, "--client-secret-file", secretFile(t, testSecret)})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("login: %v", err)
	}
	if strings.Contains(out.String(), testSecret) {
		t.Fatal("login printed the client secret")
	}
	if scope := <-platform.scopes; scope != ManagementScope {
		t.Fatalf("requested scope = %q, want only %q", scope, ManagementScope)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("config mode = %v, want 0600", info.Mode().Perm())
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RefreshToken != "" || cfg.CanRefresh() {
		t.Fatal("a service account session must not hold a refresh token")
	}
	if clientID, ok := Active(); !ok || clientID != testClientID {
		t.Fatalf("Active() = %q, %v; want the service account", clientID, ok)
	}

	whoami := &cobra.Command{Use: "whoami", RunE: func(*cobra.Command, []string) error { return nil }}
	WireWhoami(whoami)
	var identity bytes.Buffer
	whoami.SetOut(&identity)
	whoami.SetArgs(nil)
	if err := whoami.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(identity.String(), "service account") || strings.Contains(identity.String(), testSecret) {
		t.Fatalf("whoami output = %q", identity.String())
	}
	callAPI(t)
	if got := platform.grants.Load(); got != 1 {
		t.Fatalf("token grants = %d, want 1: a valid token must be reused", got)
	}
}

// Verifies: PLAT-PSA-16.03
func TestExpiredTokenIsRenewedWithTheClientCredentials(t *testing.T) {
	platform := newFakePlatform(t)
	isolate(t)
	platform.lifetime = 10 * time.Second // inside the 30 second renewal margin
	cmd := loginCommand(&bytes.Buffer{})
	cmd.SetArgs([]string{"--url", platform.URL, "--client-id", testClientID, "--client-secret-file", secretFile(t, testSecret)})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("login: %v", err)
	}
	before, _ := config.Load()
	platform.lifetime = 5 * time.Minute
	callAPI(t)
	if got := platform.grants.Load(); got != 2 {
		t.Fatalf("token grants = %d, want 2", got)
	}
	after, _ := config.Load()
	if after.AccessToken == before.AccessToken {
		t.Fatal("the renewed token was not saved")
	}
	if _, ok := Active(); !ok {
		t.Fatal("renewal dropped the saved client secret")
	}
}

// Verifies: PLAT-PSA-16.02
func TestEnvironmentLoginCreatesNoConfigurationFile(t *testing.T) {
	platform := newFakePlatform(t)
	file := isolate(t)
	t.Setenv(EnvURL, platform.URL)
	t.Setenv(EnvClientID, testClientID)
	t.Setenv(EnvClientSecret, testSecret)
	callAPI(t)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("configuration file exists after an environment login (stat error: %v)", err)
	}
}

// Verifies: PLAT-PSA-16.04
func TestSecretOnTheCommandLineIsRefused(t *testing.T) {
	isolate(t)
	cmd := loginCommand(&bytes.Buffer{})
	cmd.SetArgs([]string{"--client-id", testClientID, "--client-secret", testSecret})
	err := cmd.Execute()
	if err == nil {
		t.Fatal("login accepted a client secret argument")
	}
	for _, want := range []string{"--client-secret-file", EnvClientSecret} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %s", err, want)
		}
	}
	if strings.Contains(err.Error(), testSecret) {
		t.Fatal("the error repeats the client secret")
	}
}

// The client ID of an imported account has no client secret, so the token
// endpoint rejects the grant like a wrong secret. hsctl cannot tell the cases
// apart, so the message names every one of them.
// Verifies: PLAT-PSA-16.05
func TestRejectedCredentialsExplainTheLikelyCauses(t *testing.T) {
	platform := newFakePlatform(t)
	file := isolate(t)
	cmd := loginCommand(&bytes.Buffer{})
	cmd.SetArgs([]string{"--url", platform.URL, "--client-id", testClientID, "--client-secret-file", secretFile(t, "wrong-value")})
	err := cmd.Execute()
	if !errors.Is(err, ErrCredentialsRejected) {
		t.Fatalf("error = %v, want ErrCredentialsRejected", err)
	}
	for _, want := range []string{"wrong or was regenerated", "disabled or deleted", "imported account", "no client secret"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name the case %q", err, want)
		}
	}
	if _, ok := Active(); ok {
		t.Fatal("a rejected login saved a service account login")
	}
	if _, statErr := os.Stat(file); !os.IsNotExist(statErr) {
		t.Fatal("a failed login wrote a configuration file")
	}
}

func TestLogoutAndOtherLoginsRemoveTheSavedSecret(t *testing.T) {
	for name, change := range map[string]func(*config.Config){
		"logout":           func(cfg *config.Config) { cfg.Disarm() },
		"token-file login": func(cfg *config.Config) { cfg.AccessToken = "another-token"; cfg.ClearOIDC() },
		"browser login": func(cfg *config.Config) {
			cfg.AccessToken, cfg.RefreshToken, cfg.ClientID = "another-token", "refresh", "hypershell-cli"
		},
	} {
		t.Run(name, func(t *testing.T) {
			platform := newFakePlatform(t)
			file := isolate(t)
			cmd := loginCommand(&bytes.Buffer{})
			cmd.SetArgs([]string{"--url", platform.URL, "--client-id", testClientID, "--client-secret-file", secretFile(t, testSecret)})
			if err := cmd.Execute(); err != nil {
				t.Fatalf("login: %v", err)
			}
			cfg, _ := config.Load()
			change(cfg)
			if err := config.Save(cfg); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(data, []byte(testSecret)) {
				t.Fatal("the client secret is still in the configuration file")
			}
		})
	}
}

func TestOtherLoginsKeepTheGeneratedBehavior(t *testing.T) {
	isolate(t)
	cmd := loginCommand(&bytes.Buffer{})
	cmd.SetArgs([]string{"--url", "http://localhost:1"})
	if err := cmd.Execute(); err == nil || err.Error() != "generated login ran" {
		t.Fatalf("error = %v, want the generated login to run", err)
	}
}
