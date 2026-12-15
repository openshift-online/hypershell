package repoverify

import (
	"strings"
	"testing"
)

// envOf returns a getenv func that reads only m.
func envOf(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

// noteNaming returns the first note that names setting.
func noteNaming(notes []string, setting string) (string, bool) {
	for _, n := range notes {
		if strings.Contains(n, setting) {
			return n, true
		}
	}
	return "", false
}

const hyp0 = "https://api.hyp0.infra.hypershell.app"

// Verifies: PLAT-DATA-37.08
// Verifies: PLAT-DATA-44.01
// Verifies: PLAT-DATA-44.04
func TestLoadSettingsValid(t *testing.T) {
	cases := []struct {
		name         string
		env          map[string]string
		wantMode     Mode
		wantDisabled bool
		wantInstance string
		wantAPIBase  string
		wantToken    string
		// wantNotes maps each setting that must have a note to a phrase the
		// note contains.
		wantNotes map[string]string
		noNotes   []string
	}{
		{
			name:         "37.08 nothing set: verification disabled, mode observe, defaults",
			env:          map[string]string{},
			wantMode:     ModeObserve,
			wantDisabled: true,
			wantAPIBase:  DefaultGitHubAPIBase,
			wantNotes: map[string]string{
				EnvVerification:  "observe",
				EnvInstanceURL:   "disabled",
				EnvGitHubAPIBase: DefaultGitHubAPIBase,
				EnvGitHubToken:   "anonymous",
			},
		},
		{
			name:         "44.01 mode unset with an instance URL is observe",
			env:          map[string]string{EnvInstanceURL: hyp0},
			wantMode:     ModeObserve,
			wantInstance: hyp0,
			wantAPIBase:  DefaultGitHubAPIBase,
			wantNotes:    map[string]string{EnvVerification: "observe"},
			noNotes:      []string{EnvInstanceURL},
		},
		{
			name:         "44.04 enforce without an instance URL keeps the mode observe",
			env:          map[string]string{EnvVerification: "enforce"},
			wantMode:     ModeObserve,
			wantDisabled: true,
			wantAPIBase:  DefaultGitHubAPIBase,
			wantNotes:    map[string]string{EnvInstanceURL: "disabled"},
			noNotes:      []string{EnvVerification},
		},
		{
			name:         "enforce with an instance URL is enforce",
			env:          map[string]string{EnvVerification: "enforce", EnvInstanceURL: hyp0},
			wantMode:     ModeEnforce,
			wantInstance: hyp0,
			wantAPIBase:  DefaultGitHubAPIBase,
			noNotes:      []string{EnvVerification, EnvInstanceURL},
		},
		{
			name:         "observe with an instance URL is observe",
			env:          map[string]string{EnvVerification: "observe", EnvInstanceURL: hyp0},
			wantMode:     ModeObserve,
			wantInstance: hyp0,
			wantAPIBase:  DefaultGitHubAPIBase,
		},
		{
			name:         "instance URL scheme and host are lowercased and trailing slashes removed",
			env:          map[string]string{EnvInstanceURL: "HTTPS://API.Hyp0.Infra.HyperShell.app///"},
			wantMode:     ModeObserve,
			wantInstance: hyp0,
			wantAPIBase:  DefaultGitHubAPIBase,
		},
		{
			name:         "instance URL path case is kept",
			env:          map[string]string{EnvInstanceURL: "https://Example.com/HyperShell/"},
			wantMode:     ModeObserve,
			wantInstance: "https://example.com/HyperShell",
			wantAPIBase:  DefaultGitHubAPIBase,
		},
		{
			name:         "API base and token file set",
			env:          map[string]string{EnvGitHubAPIBase: "http://ghe.example.com/api/v3/", EnvGitHubToken: "/var/run/token"},
			wantMode:     ModeObserve,
			wantDisabled: true,
			wantAPIBase:  "http://ghe.example.com/api/v3",
			wantToken:    "/var/run/token",
			noNotes:      []string{EnvGitHubAPIBase, EnvGitHubToken},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, notes, err := LoadSettings(envOf(tc.env))
			if err != nil {
				t.Fatalf("LoadSettings error: %v", err)
			}
			if s.Mode() != tc.wantMode {
				t.Fatalf("Mode() = %q, want %q", s.Mode(), tc.wantMode)
			}
			if s.Enforce() != (tc.wantMode == ModeEnforce) {
				t.Fatalf("Enforce() = %t", s.Enforce())
			}
			if s.Disabled() != tc.wantDisabled {
				t.Fatalf("Disabled() = %t, want %t", s.Disabled(), tc.wantDisabled)
			}
			if s.InstanceURL != tc.wantInstance {
				t.Fatalf("InstanceURL = %q, want %q", s.InstanceURL, tc.wantInstance)
			}
			if s.GitHubAPIBase != tc.wantAPIBase {
				t.Fatalf("GitHubAPIBase = %q, want %q", s.GitHubAPIBase, tc.wantAPIBase)
			}
			if s.GitHubTokenFile != tc.wantToken {
				t.Fatalf("GitHubTokenFile = %q, want %q", s.GitHubTokenFile, tc.wantToken)
			}
			for setting, phrase := range tc.wantNotes {
				n, ok := noteNaming(notes, setting)
				if !ok {
					t.Fatalf("no start note names %s; notes: %q", setting, notes)
				}
				if !strings.Contains(n, phrase) {
					t.Fatalf("note %q does not say %q", n, phrase)
				}
			}
			for _, setting := range tc.noNotes {
				if n, ok := noteNaming(notes, setting); ok {
					t.Fatalf("unexpected note for a set setting %s: %q", setting, n)
				}
			}
		})
	}
}

// Verifies: PLAT-DATA-37.09
// Verifies: PLAT-DATA-44.03
func TestLoadSettingsInvalidStopsStart(t *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		setting string
		secret  string
	}{
		{name: "44.03 mode strict", env: map[string]string{EnvVerification: "strict"}, setting: EnvVerification},
		{name: "44.03 mode Enforce", env: map[string]string{EnvVerification: "Enforce", EnvInstanceURL: hyp0}, setting: EnvVerification},
		{name: "mode OBSERVE", env: map[string]string{EnvVerification: "OBSERVE"}, setting: EnvVerification},
		{name: "37.09 instance URL http", env: map[string]string{EnvInstanceURL: "http://api.hyp0.infra.hypershell.app"}, setting: EnvInstanceURL},
		{
			name:    "37.09 instance URL with user information",
			env:     map[string]string{EnvInstanceURL: "https://someone:userinfo-part@api.hyp0.infra.hypershell.app"},
			setting: EnvInstanceURL,
			secret:  "userinfo-part",
		},
		{name: "37.09 instance URL with no scheme", env: map[string]string{EnvInstanceURL: "api.hyp0.infra.hypershell.app"}, setting: EnvInstanceURL},
		{name: "instance URL with a query", env: map[string]string{EnvInstanceURL: "https://api.example.com/?a=b"}, setting: EnvInstanceURL},
		{name: "instance URL with an empty query", env: map[string]string{EnvInstanceURL: "https://api.example.com/?"}, setting: EnvInstanceURL},
		{name: "instance URL with a fragment", env: map[string]string{EnvInstanceURL: "https://api.example.com/#x"}, setting: EnvInstanceURL},
		{name: "instance URL with no host", env: map[string]string{EnvInstanceURL: "https:///path"}, setting: EnvInstanceURL},
		{name: "37.09 API base with no scheme", env: map[string]string{EnvGitHubAPIBase: "api.github.com"}, setting: EnvGitHubAPIBase},
		{name: "37.09 API base ftp", env: map[string]string{EnvGitHubAPIBase: "ftp://api.github.com"}, setting: EnvGitHubAPIBase},
		{name: "37.09 API base relative", env: map[string]string{EnvGitHubAPIBase: "/api/v3"}, setting: EnvGitHubAPIBase},
		{name: "37.09 API base with no host", env: map[string]string{EnvGitHubAPIBase: "https://"}, setting: EnvGitHubAPIBase},
		{
			name:    "37.09 API base with user information",
			env:     map[string]string{EnvGitHubAPIBase: "https://someone:hunter2@api.github.com"},
			setting: EnvGitHubAPIBase,
			secret:  "hunter2",
		},
		{name: "37.09 API base with a query", env: map[string]string{EnvGitHubAPIBase: "https://api.github.com/?x=1"}, setting: EnvGitHubAPIBase},
		{name: "37.09 API base with an empty query", env: map[string]string{EnvGitHubAPIBase: "https://api.github.com/?"}, setting: EnvGitHubAPIBase},
		{name: "37.09 API base with a fragment", env: map[string]string{EnvGitHubAPIBase: "https://api.github.com/#x"}, setting: EnvGitHubAPIBase},
		{name: "37.09 API base with an empty fragment", env: map[string]string{EnvGitHubAPIBase: "https://api.github.com/#"}, setting: EnvGitHubAPIBase},
		{name: "37.09 API base unparsable", env: map[string]string{EnvGitHubAPIBase: "http://[::1"}, setting: EnvGitHubAPIBase},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := LoadSettings(envOf(tc.env))
			if err == nil {
				t.Fatalf("LoadSettings accepted an invalid %s", tc.setting)
			}
			if !strings.Contains(err.Error(), tc.setting) {
				t.Fatalf("error %q does not name %s", err.Error(), tc.setting)
			}
			if tc.secret != "" && strings.Contains(err.Error(), tc.secret) {
				t.Fatalf("the error for %s contains the user information", tc.setting)
			}

			// Configure returns the error and installs nothing, so the caller
			// stops before it serves a request.
			sentinel := Settings{ConfiguredMode: ModeEnforce, InstanceURL: "https://sentinel.example", GitHubAPIBase: "https://s.example"}
			useSettings(t, sentinel)
			cerr := Configure(envOf(tc.env))
			if cerr == nil || !strings.Contains(cerr.Error(), tc.setting) {
				t.Fatalf("Configure error = %v, want one that names %s", cerr, tc.setting)
			}
			if Current() != sentinel {
				t.Fatalf("Configure installed settings after an error: %+v", Current())
			}
		})
	}
}

// Verifies: PLAT-DATA-37.08
// Verifies: PLAT-DATA-44.01
// Verifies: PLAT-DATA-44.04
func TestConfigureInstallsSettingsAndLogsStartLines(t *testing.T) {
	cases := []struct {
		name     string
		env      map[string]string
		wantMode Mode
		disabled bool
		// wantLog are phrases that one start log line holds with the setting.
		wantLog map[string]string
	}{
		{
			name:     "37.08 no instance URL starts with verification disabled",
			env:      map[string]string{},
			wantMode: ModeObserve,
			disabled: true,
			wantLog:  map[string]string{EnvInstanceURL: "disabled", EnvVerification: "observe"},
		},
		{
			name:     "44.01 default mode observe",
			env:      map[string]string{EnvInstanceURL: hyp0},
			wantMode: ModeObserve,
			wantLog:  map[string]string{EnvVerification: "observe"},
		},
		{
			name:     "44.04 enforce without an instance URL",
			env:      map[string]string{EnvVerification: "enforce"},
			wantMode: ModeObserve,
			disabled: true,
			wantLog:  map[string]string{EnvInstanceURL: "disabled"},
		},
		{
			name:     "enforce with an instance URL",
			env:      map[string]string{EnvVerification: "enforce", EnvInstanceURL: hyp0},
			wantMode: ModeEnforce,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useSettings(t, Current())
			logs := captureLogs(t)
			if err := Configure(envOf(tc.env)); err != nil {
				t.Fatalf("Configure error: %v", err)
			}
			got := Current()
			if got.Mode() != tc.wantMode || got.Disabled() != tc.disabled {
				t.Fatalf("Current mode=%q disabled=%t, want mode=%q disabled=%t",
					got.Mode(), got.Disabled(), tc.wantMode, tc.disabled)
			}
			lines := strings.Split(logs.String(), "\n")
			for setting, phrase := range tc.wantLog {
				found := false
				for _, l := range lines {
					if strings.Contains(l, setting) && strings.Contains(l, phrase) {
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("no start log line names %s and says %q", setting, phrase)
				}
			}
			if !strings.Contains(logs.String(), "mode="+string(tc.wantMode)) {
				t.Fatalf("the effective mode %q was not logged", tc.wantMode)
			}
		})
	}
}

func TestLoadSettingsDefaults(t *testing.T) {
	s, _, err := LoadSettings(envOf(nil))
	if err != nil {
		t.Fatal(err)
	}
	want := Settings{ConfiguredMode: ModeObserve, GitHubAPIBase: DefaultGitHubAPIBase}
	if s != want {
		t.Fatalf("LoadSettings with nothing set = %+v, want %+v", s, want)
	}
}

func TestNormalizeInstanceURL(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{in: hyp0, want: hyp0},
		{in: "  https://API.example.com/  ", want: "https://api.example.com"},
		{in: "https://api.example.com:8443/", want: "https://api.example.com:8443"},
		{in: "https://api.example.com/a/b//", want: "https://api.example.com/a/b"},
		{in: "http://api.example.com", wantErr: true},
		{in: "https://u@api.example.com", wantErr: true},
		{in: "https://api.example.com?x=1", wantErr: true},
		{in: "https://api.example.com#frag", wantErr: true},
		{in: "https://api.example.com#", wantErr: true},
		{in: "api.example.com", wantErr: true},
		{in: "https:api.example.com", wantErr: true},
		{in: "", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got, err := NormalizeInstanceURL(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("NormalizeInstanceURL(%q) = %q, want an error", tc.in, got)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("NormalizeInstanceURL(%q) = %q, %v, want %q", tc.in, got, err, tc.want)
			}
		})
	}
}
