// Package repoverify holds the Repository verification rules that more than
// one plugin uses: the instance settings and the verification mode
// (PLAT-DATA-37 "Settings", PLAT-DATA-44), the forge public check
// (PLAT-DATA-37), the registration file (PLAT-DATA-39), the state machine
// (PLAT-DATA-38), and the import source (PLAT-DATA-44, "Import source").
// The repositories, ciTrusts, and platformServiceAccounts plugins and the RBAC
// import gate read it, so it lives outside every plugin.
package repoverify

import (
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"sync"
)

// Mode is the repository verification mode of the instance (PLAT-DATA-44).
type Mode string

const (
	ModeObserve Mode = "observe"
	ModeEnforce Mode = "enforce"
)

// Names of the settings of PLAT-DATA-37 ("Settings").
const (
	EnvVerification  = "HYPERSHELL_REPOSITORY_VERIFICATION"
	EnvInstanceURL   = "HYPERSHELL_INSTANCE_URL"
	EnvGitHubAPIBase = "HYPERSHELL_GITHUB_API_BASE"
	EnvGitHubToken   = "HYPERSHELL_GITHUB_TOKEN_FILE"

	// DefaultGitHubAPIBase is the GitHub API base when HYPERSHELL_GITHUB_API_BASE
	// is unset; the control plane uses the same default (CTRL-CORE-06).
	DefaultGitHubAPIBase = "https://api.github.com"
)

// Settings are the verification settings read at start.
type Settings struct {
	// ConfiguredMode is the value of HYPERSHELL_REPOSITORY_VERIFICATION (or
	// observe when unset).
	ConfiguredMode Mode
	// InstanceURL is the normalized HYPERSHELL_INSTANCE_URL; empty when unset.
	InstanceURL string
	// GitHubAPIBase is the GitHub API base without a trailing "/".
	GitHubAPIBase string
	// GitHubTokenFile is the path of the token file; empty when unset.
	GitHubTokenFile string
}

// Disabled reports whether repository verification is disabled because
// HYPERSHELL_INSTANCE_URL is unset (PLAT-DATA-44, "Verification disabled").
func (s Settings) Disabled() bool { return s.InstanceURL == "" }

// Mode is the effective mode: observe when verification is disabled, also
// when HYPERSHELL_REPOSITORY_VERIFICATION is enforce (PLAT-DATA-44).
func (s Settings) Mode() Mode {
	if s.Disabled() {
		return ModeObserve
	}
	return s.ConfiguredMode
}

// Enforce reports whether the effective mode is enforce.
func (s Settings) Enforce() bool { return s.Mode() == ModeEnforce }

// LoadSettings parses the settings from getenv. Only a set but invalid value
// is an error, and the error names the setting (PLAT-DATA-37.09, PLAT-DATA-44.03).
// notes are the start log lines, one for each unset setting and one when
// verification is disabled; they contain no secret.
func LoadSettings(getenv func(string) string) (Settings, []string, error) {
	s := Settings{ConfiguredMode: ModeObserve, GitHubAPIBase: DefaultGitHubAPIBase}
	var notes []string

	switch mode := getenv(EnvVerification); mode {
	case "":
		notes = append(notes, EnvVerification+" is unset; repository verification uses the mode observe")
	case string(ModeObserve), string(ModeEnforce):
		s.ConfiguredMode = Mode(mode)
	default:
		return Settings{}, nil, fmt.Errorf("%s must be observe or enforce", EnvVerification)
	}

	if raw := getenv(EnvInstanceURL); raw == "" {
		notes = append(notes, EnvInstanceURL+" is unset; repository verification is disabled and the mode is observe")
	} else {
		normalized, err := NormalizeInstanceURL(raw)
		if err != nil {
			return Settings{}, nil, fmt.Errorf("%s: %w", EnvInstanceURL, err)
		}
		s.InstanceURL = normalized
	}

	if raw := getenv(EnvGitHubAPIBase); raw == "" {
		notes = append(notes, EnvGitHubAPIBase+" is unset; the GitHub API base is "+DefaultGitHubAPIBase)
	} else {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" ||
			u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") {
			return Settings{}, nil, fmt.Errorf("%s must be an absolute https or http URL with no user information, query, or fragment", EnvGitHubAPIBase)
		}
		s.GitHubAPIBase = strings.TrimRight(raw, "/")
	}

	if path := getenv(EnvGitHubToken); path == "" {
		notes = append(notes, EnvGitHubToken+" is unset; forge requests are sent anonymously")
	} else {
		s.GitHubTokenFile = path
	}
	return s, notes, nil
}

// NormalizeInstanceURL accepts an absolute https URL with a host and no user
// information, query, or fragment, and returns it with the scheme and the host
// lowercased and trailing "/" characters removed (PLAT-DATA-37, PLAT-DATA-39).
func NormalizeInstanceURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") || u.Opaque != "" {
		return "", fmt.Errorf("must be an absolute https URL with a host and no user information, query, or fragment")
	}
	return "https://" + strings.ToLower(u.Host) + strings.TrimRight(u.EscapedPath(), "/"), nil
}

var (
	currentMu sync.RWMutex
	current   = Settings{ConfiguredMode: ModeObserve, GitHubAPIBase: DefaultGitHubAPIBase}
)

// Current returns the settings of the running API server. Before Configure it
// returns the defaults: mode observe, verification disabled.
func Current() Settings {
	currentMu.RLock()
	defer currentMu.RUnlock()
	return current
}

// Configure reads the settings from getenv, logs one line for each unset
// setting, and installs them. It returns an error that names an invalid
// setting, so the caller stops the API server before it serves a request.
func Configure(getenv func(string) string) error {
	s, notes, err := LoadSettings(getenv)
	if err != nil {
		return err
	}
	for _, note := range notes {
		slog.Info(note)
	}
	slog.Info("repository verification mode", "mode", string(s.Mode()))
	SetCurrent(s)
	return nil
}

// SetCurrent installs settings. Tests use it to run a case in each mode.
func SetCurrent(s Settings) {
	currentMu.Lock()
	defer currentMu.Unlock()
	current = s
}
