// Package verify holds the hand-written 'hsctl verify' commands
// (specs/platform/hsctl-repository-verification.spec.md, CLI-RVER-02). verify is
// a top-level verb like disable and enable; the generated parent commands are
// not edited for it (CLI-EXT-01).
package verify

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/openshift-online/hypershell/components/cli/pkg/apierror"
	"github.com/openshift-online/hypershell/components/cli/pkg/config"
	"github.com/openshift-online/hypershell/components/cli/pkg/connection"
	"github.com/openshift-online/hypershell/components/cli/pkg/dump"
	"github.com/openshift-online/hypershell/components/cli/pkg/registrationguidance"
	"github.com/openshift-online/hypershell/components/cli/pkg/repoverify"
	"github.com/openshift-online/hypershell/components/cli/pkg/urls"
)

// The API error codes of a verification request (PLAT-DATA-43).
const (
	codeRateLimited = "repository_verify_rate_limited"
	codeClosed      = "repository_registration_closed"
	codeUnavailable = "repository_verification_unavailable"
)

// defaultRetryAfter is the wait when a 429 has no usable Retry-After header:
// the API server accepts one request per Repository each minute.
const defaultRetryAfter = 60

var Cmd = &cobra.Command{
	Use:   "verify RESOURCE ID",
	Short: "Request a verification of a resource now",
}

var repositoryCmd = &cobra.Command{
	Use:     "repository ID",
	Aliases: []string{"repositories"},
	Short:   "Request a verification of a repository registration now",
	Long: "Ask HyperShell to read the registration file of the repository now, instead of at the hourly check.\n\n" +
		"The registrant, an owner, or a platform admin may request a verification, once a minute for each\n" +
		"repository. The result appears in the repository within seconds, also when HyperShell cannot read the\n" +
		"repository (the last check shows the failed read): run hsctl get repository ID.\n" +
		"Standard output is the JSON object of the repository.",
	Args: cobra.ExactArgs(1),
	RunE: runRepository,
}

func init() {
	Cmd.AddCommand(repositoryCmd)
}

// VerifyPath is the verification request of a Repository (PLAT-DATA-43).
func VerifyPath(id string) string {
	return urls.RepositoryPath(url.PathEscape(id)) + "/verify"
}

func runRepository(cmd *cobra.Command, argv []string) error {
	id := argv[0]
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	conn, err := connection.NewConnection().Config(cfg).Build()
	if err != nil {
		return err
	}
	defer conn.Close()

	// The request has an empty body (PLAT-DATA-43, step 1).
	resp, err := conn.Post(VerifyPath(id), nil)
	if err != nil {
		return fmt.Errorf("can't request a verification of repository %s: %w", id, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("can't read response: %w", err)
	}
	if resp.StatusCode == http.StatusAccepted {
		if err := dump.Pretty(cmd.OutOrStdout(), body); err != nil {
			return err
		}
		// The request was accepted: a failed write of the note does not
		// change the exit status (CLI-RVER-02, 202 exits 0).
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "%s", AcceptedMessage(id))
		return nil
	}
	return RefusalError(id, resp.StatusCode, resp.Header.Get("Retry-After"), body)
}

// AcceptedMessage is the standard error of a 202 Accepted (CLI-RVER-02).
func AcceptedMessage(id string) string {
	id = registrationguidance.Plain(id)
	return "The verification of repository " + id + " was requested. The result appears in the repository within seconds, " +
		"also when HyperShell cannot read the repository (the last check shows the failed read):\n" +
		"  hsctl get repository " + id + "\n" +
		"Without a request, verification can take up to one hour after the file is committed.\n"
}

// RefusalError is the error of each refused verification request of
// CLI-RVER-02. It names the API error code: the code of the reason, or, for a
// 429 whose body has none, the code that PLAT-DATA-43 gives that status. A 409
// or 503 gets its own message only with its own code.
func RefusalError(id string, status int, retryAfter string, body []byte) error {
	problem := repoverify.ParseProblem(body)
	code := registrationguidance.Plain(problem.ErrorCode())
	shown := registrationguidance.Plain(id)
	what := "can't request a verification of repository " + shown
	withCode := func(fallback string) string {
		if code == "" {
			code = fallback
		}
		return what + " (" + code + ")"
	}
	switch status {
	case http.StatusTooManyRequests:
		return fmt.Errorf("%s: a verification of this repository was requested less than a minute ago; "+
			"the next check is possible in %d seconds", withCode(codeRateLimited), RetryAfterSeconds(retryAfter))
	// A 409 or 503 with any other code, for example a 503 from a router while
	// the API server restarts, is not the refusal of PLAT-DATA-43, so it gets
	// the message of any other response.
	case http.StatusConflict:
		if code == codeClosed {
			return fmt.Errorf("%s: the registration is Superseded or Expired and cannot verify; "+
				"a new registration of the repository is needed (hsctl apply -f with a Repository manifest)", withCode(codeClosed))
		}
	case http.StatusServiceUnavailable:
		if code == codeUnavailable {
			return fmt.Errorf("%s: verification is disabled on this instance", withCode(codeUnavailable))
		}
	case http.StatusForbidden:
		return &apierror.DeniedError{
			Operation: "request a verification of repository " + shown,
			Requires:  "the caller to be the registrant of the registration, one of its owners, or a platform admin",
			Code:      registrationguidance.Plain(problem.Code),
			Reason:    registrationguidance.Plain(problem.Reason),
		}
	case http.StatusNotFound:
		return fmt.Errorf("can't request a verification: no repository has the ID %s (API returned 404%s)", shown, codeSuffix(problem))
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

func codeSuffix(problem repoverify.Problem) string {
	if d := problem.Describe(); d != "" {
		return " " + registrationguidance.Plain(d)
	}
	return ""
}

// RetryAfterSeconds is the whole seconds of a Retry-After header, or 60 when
// the header is absent or not a non-negative integer (CLI-RVER-02).
func RetryAfterSeconds(header string) int {
	header = strings.TrimSpace(header)
	if header == "" || strings.TrimLeft(header, "0123456789") != "" {
		return defaultRetryAfter
	}
	seconds, err := strconv.Atoi(header)
	if err != nil {
		return defaultRetryAfter
	}
	return seconds
}
