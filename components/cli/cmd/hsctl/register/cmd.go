// Package register holds the hand-written 'hsctl register' commands
// (specs/platform/hsctl-repository-verification.spec.md, CLI-RVER-06).
// register is a top-level verb like verify; the generated parent commands are
// not edited for it (CLI-EXT-01).
package register

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/spf13/cobra"

	"github.com/openshift-online/hypershell/components/cli/pkg/apierror"
	"github.com/openshift-online/hypershell/components/cli/pkg/config"
	"github.com/openshift-online/hypershell/components/cli/pkg/connection"
	"github.com/openshift-online/hypershell/components/cli/pkg/dump"
	"github.com/openshift-online/hypershell/components/cli/pkg/registrationguidance"
	"github.com/openshift-online/hypershell/components/cli/pkg/repourl"
	"github.com/openshift-online/hypershell/components/cli/pkg/repoverify"
	"github.com/openshift-online/hypershell/components/cli/pkg/urls"
)

// The API error codes of a Repository create (PLAT-DATA-10, PLAT-DATA-37,
// PLAT-DATA-38).
const (
	codeNotPublic        = "repository_not_public"
	codeNotCanonical     = "repository_url_not_canonical"
	codeHostNotSupported = "repository_host_not_supported"
	codeURLConflict      = "repository_url_conflict"
	codePendingLimit     = "repository_pending_limit"
	codeForgeUnavailable = "forge_unavailable"
)

// provider is the forge of every registration that this command creates.
const provider = "github"

var Cmd = &cobra.Command{
	Use:   "register RESOURCE URL",
	Short: "Register a resource",
}

var repositoryCmd = &cobra.Command{
	Use:     "repository URL",
	Aliases: []string{"repositories"},
	Short:   "Register a repository",
	Long: "Register a public GitHub repository with HyperShell. The registration starts Pending; a maintainer of\n" +
		"the repository verifies it by committing the registration file that the guidance shows.\n\n" +
		"URL is an https URL such as https://github.com/acme/app, or the Git form git@github.com:acme/app.git.\n" +
		"The name defaults to the repository path, for example acme/app.\n\n" +
		"Standard output is the JSON object of the new repository registration. The registration guidance\n" +
		"follows on standard error, as hsctl get repository writes it. To set the secret source, the default\n" +
		"branch, or the import path, use hsctl apply with a Repository manifest.",
	Args: cobra.ExactArgs(1),
	RunE: runRepository,
}

var name string

func init() {
	repositoryCmd.Flags().StringVar(&name, "name", "", "Name of the registration (default: the repository path, for example acme/app)")
	Cmd.AddCommand(repositoryCmd)
}

// Request is the body of the create (CLI-RVER-06). It has no
// secret_source_id, default_branch, or import_path, so that the API server
// and the import apply their defaults.
type Request struct {
	Name     string `json:"name"`
	URL      string `json:"url"`
	Provider string `json:"provider"`
}

// NewRequest checks rawURL against the accepted URL forms of PLAT-DATA-10 and
// builds the create body: the normalized URL, the trimmed name or else the
// repository path, and the provider github. It does not refuse a host other
// than github.com: the API server decides by the verification mode
// (PLAT-DATA-37, "Accepted host").
func NewRequest(rawURL, rawName string) (Request, error) {
	normalized, err := repourl.Normalize(rawURL)
	if err != nil {
		return Request{}, fmt.Errorf("can't register the repository: %w", err)
	}
	n := strings.TrimSpace(rawName)
	if n == "" {
		n = repourl.Path(normalized)
	}
	return Request{Name: n, URL: normalized, Provider: provider}, nil
}

func runRepository(cmd *cobra.Command, argv []string) error {
	request, err := NewRequest(argv[0], name)
	if err != nil {
		return err
	}
	body, err := json.Marshal(request)
	if err != nil {
		return fmt.Errorf("can't encode the registration: %w", err)
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	conn, err := connection.NewConnection().Config(cfg).Build()
	if err != nil {
		return err
	}
	defer conn.Close()

	resp, err := conn.Post(urls.RepositoriesPath, bytes.NewReader(body))
	if err != nil {
		return NoResponseError(err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return NoResponseError(err)
	}
	if resp.StatusCode != http.StatusCreated {
		return RefusalError(resp.StatusCode, respBody)
	}
	if err := dump.Pretty(cmd.OutOrStdout(), respBody); err != nil {
		return err
	}
	// The registration was created: a failure to write the guidance does not
	// change the exit status 0 (CLI-RVER-06).
	if err := repoverify.WriteGuidance(cmd.ErrOrStderr(), respBody, repoverify.SignedInUsername(cfg)); err != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "The registration guidance is not available: %v\n", err)
	}
	return nil
}

// NoResponseError is the error of a create that got no complete response, for
// example a network failure or a timeout: the registration may exist
// (resolved gap of the spec review of #1414, CLI-RVER-06).
func NoResponseError(err error) error {
	return fmt.Errorf("can't register the repository: no response from the API server (%w); "+
		"the registration may have been created, and hsctl list repositories shows it", err)
}

// RefusalError is the error of each refused create of CLI-RVER-06. It names
// the API error code when the response has one. A 400, 409, 429, or 503 gets
// its own message only with its own code; any other response gives the status
// and the API error reason.
func RefusalError(status int, body []byte) error {
	problem := repoverify.ParseProblem(body)
	code := registrationguidance.Plain(problem.ErrorCode())
	what := "can't register the repository"
	withCode := what + " (" + code + ")"
	switch status {
	case http.StatusBadRequest:
		switch code {
		case codeNotPublic:
			return fmt.Errorf("%s: the repository is not public on GitHub, or cannot be read without signing in; "+
				"only a public repository can be registered on this instance", withCode)
		case codeNotCanonical:
			if canonical := CanonicalURL(problem.Reason); canonical != "" {
				return fmt.Errorf("%s: the repository has moved; register its current URL:\n  hsctl register repository %s",
					withCode, registrationguidance.Plain(canonical))
			}
			return fmt.Errorf("%s: the repository has moved; register its current URL with hsctl register repository", withCode)
		case codeHostNotSupported:
			return fmt.Errorf("%s: only repositories on github.com can be registered on this instance", withCode)
		}
	case http.StatusConflict:
		if code == codeURLConflict {
			return fmt.Errorf("%s: the repository already has a Verified registration, so it cannot be registered again; "+
				"hsctl list repositories lists it when you registered or own it, and only its registrant, "+
				"its owners, and platform admins see it", withCode)
		}
	case http.StatusTooManyRequests:
		if code == codePendingLimit {
			return fmt.Errorf("%s: you already hold the most Pending registrations that are allowed; "+
				"delete one or verify it first", withCode)
		}
	case http.StatusServiceUnavailable:
		if code == codeForgeUnavailable {
			return fmt.Errorf("%s: GitHub did not answer the check that the repository is public; try again later", withCode)
		}
	case http.StatusForbidden:
		return &apierror.DeniedError{
			Operation: "register a repository",
			Requires:  "the gateway:creator or platform:admin role: gateway creators and platform admins register repositories",
			Code:      registrationguidance.Plain(problem.Code),
			Reason:    registrationguidance.Plain(problem.Reason),
		}
	}
	detail := problem.Describe()
	if detail == "" {
		detail = strings.TrimSpace(string(body))
	}
	if code != "" {
		return fmt.Errorf("%s: API returned %d (%s): %s", what, status, code, registrationguidance.Plain(detail))
	}
	return fmt.Errorf("%s: API returned %d: %s", what, status, registrationguidance.Plain(detail))
}

// CanonicalURL is the canonical URL that a repository_url_not_canonical reason
// names: its last whitespace-separated word, when that is an absolute https
// URL with the host github.com and a path of two segments (PLAT-DATA-37,
// "Result by mode"). It is "" for any other reason.
func CanonicalURL(reason string) string {
	words := strings.Fields(reason)
	if len(words) == 0 {
		return ""
	}
	candidate := words[len(words)-1]
	u, err := url.Parse(candidate)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(candidate, "#") {
		return ""
	}
	segments := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
	if len(segments) != 2 || segments[0] == "" || segments[1] == "" {
		return ""
	}
	return candidate
}
