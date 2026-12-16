package ciBroker

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func envOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func readFiles(files map[string]string) func(string) ([]byte, error) {
	return func(p string) ([]byte, error) {
		content, ok := files[p]
		if !ok {
			return nil, errors.New("no such file")
		}
		return []byte(content), nil
	}
}

const issuer = "https://keycloak.example.com/realms/hypershell/"

// PLAT-CITR-19: defaults, derivation of the token endpoint, and the allowlist.
func TestParseConfig(t *testing.T) {
	cfg, err := ParseConfig(envOf(map[string]string{
		EnvAssertionTokenFile:    "/tokens/keycloak",
		EnvAccountNamespace:      "hypershell-ci-accounts",
		EnvTelemetryRepositories: " https://github.com/openshift-online/hypershell , ,https://GitHub.com/openshift-online/hypershell-gitops.git/",
	}), issuer, readFiles(map[string]string{"/tokens/keycloak": "jwt"}))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		ClientID: "ci-federation", AssertionTokenFile: "/tokens/keycloak", AccountNamespace: "hypershell-ci-accounts",
		TelemetryRepositories: []string{"https://github.com/openshift-online/hypershell", "https://github.com/openshift-online/hypershell-gitops"},
		Issuer:                "https://keycloak.example.com/realms/hypershell",
		TokenEndpoint:         "https://keycloak.example.com/realms/hypershell/protocol/openid-connect/token",
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("config = %+v\nwant %+v", cfg, want)
	}
	if !cfg.Enabled() || !cfg.AccountPathEnabled() {
		t.Fatal("broker and account path should be enabled")
	}
	if !cfg.telemetryAllowed("https://github.com/OpenShift-Online/Hypershell.git") || cfg.telemetryAllowed("https://github.com/acme/app") || cfg.telemetryAllowed("") {
		t.Fatal("telemetry allowlist comparison is wrong")
	}
}

// PLAT-CITR-19.01, PLAT-CITT-02: availability.
func TestParseConfigAvailability(t *testing.T) {
	cfg, err := ParseConfig(envOf(nil), issuer, readFiles(nil))
	if err != nil || cfg.Enabled() || cfg.AccountPathEnabled() {
		t.Fatalf("unset settings: cfg = %+v, err = %v; want disabled", cfg, err)
	}
	cfg, err = ParseConfig(envOf(map[string]string{EnvPublicClient: "true", EnvClientID: "other"}), issuer, readFiles(nil))
	if err != nil || !cfg.Enabled() || !cfg.PublicClient || cfg.ClientID != "other" || cfg.AccountPathEnabled() {
		t.Fatalf("public client: cfg = %+v, err = %v", cfg, err)
	}
}

// PLAT-CITR-19.02 and the other start failures, each naming its setting.
func TestParseConfigFailures(t *testing.T) {
	files := readFiles(map[string]string{"/tokens/empty": "  \n", "/tokens/ok": "jwt"})
	cases := []struct {
		name    string
		env     map[string]string
		issuer  string
		setting string
	}{
		{"PLAT-CITR-19.02 allowlist entry without scheme", map[string]string{EnvTelemetryRepositories: "openshift-online/hypershell"}, issuer, EnvTelemetryRepositories},
		{"allowlist http entry", map[string]string{EnvTelemetryRepositories: "http://github.com/a/b"}, issuer, EnvTelemetryRepositories},
		{"allowlist entry without path", map[string]string{EnvTelemetryRepositories: "https://github.com"}, issuer, EnvTelemetryRepositories},
		{"allowlist scp entry", map[string]string{EnvTelemetryRepositories: "git@github.com:a/b"}, issuer, EnvTelemetryRepositories},
		{"namespace not an RFC 1123 label", map[string]string{EnvAccountNamespace: "Bad_Namespace"}, issuer, EnvAccountNamespace},
		{"namespace too long", map[string]string{EnvAccountNamespace: strings.Repeat("a", 64)}, issuer, EnvAccountNamespace},
		{"missing assertion file", map[string]string{EnvAssertionTokenFile: "/tokens/missing"}, issuer, EnvAssertionTokenFile},
		{"empty assertion file", map[string]string{EnvAssertionTokenFile: "/tokens/empty"}, issuer, EnvAssertionTokenFile},
		{"public client not a boolean", map[string]string{EnvPublicClient: "yes"}, issuer, EnvPublicClient},
		{"enabled without JWT issuer", map[string]string{EnvAssertionTokenFile: "/tokens/ok"}, "", EnvAssertionTokenFile},
		{"public client without JWT issuer", map[string]string{EnvPublicClient: "true"}, "", EnvPublicClient},
		{"http JWT issuer", map[string]string{EnvAssertionTokenFile: "/tokens/ok"}, "http://keycloak.example.com/realms/hypershell", EnvAssertionTokenFile},
		{"public client with http JWT issuer", map[string]string{EnvPublicClient: "true"}, "http://keycloak.example.com/realms/hypershell", EnvPublicClient},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ParseConfig(envOf(c.env), c.issuer, files)
			if err == nil || !strings.Contains(err.Error(), c.setting) {
				t.Fatalf("err = %v, want an error naming %s", err, c.setting)
			}
			// The error names only the setting at fault, not one that is unset.
			for _, other := range []string{EnvAssertionTokenFile, EnvPublicClient, EnvAccountNamespace, EnvTelemetryRepositories} {
				if _, set := c.env[other]; !set && strings.Contains(err.Error(), other) {
					t.Fatalf("err = %v names %s, which is not set", err, other)
				}
			}
		})
	}
}
