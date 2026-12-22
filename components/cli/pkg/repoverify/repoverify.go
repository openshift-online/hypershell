// Package repoverify connects the registration guidance of PLAT-DATA-45 to the
// hsctl commands (specs/platform/hsctl-repository-verification.spec.md): the
// username of the signed-in user, the guidance after hsctl get and hsctl apply
// (CLI-RVER-01), and the CITrust explanation and advisory (CLI-RVER-03).
package repoverify

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/golang-jwt/jwt/v4"

	"github.com/openshift-online/hypershell/components/cli/pkg/config"
	"github.com/openshift-online/hypershell/components/cli/pkg/connection"
	"github.com/openshift-online/hypershell/components/cli/pkg/registrationguidance"
	"github.com/openshift-online/hypershell/components/cli/pkg/urls"
)

// SignedInUsername returns the preferred_username claim of the stored access
// token, as hsctl whoami reads it, or "" when there is none: no saved login, a
// token that is not a JWT (the browser build has no stored token), or no such
// claim. The claim is a display hint only; the API server authorizes requests.
func SignedInUsername(cfg *config.Config) string {
	if cfg == nil || cfg.AccessToken == "" {
		return ""
	}
	parsed, err := config.ParseToken(cfg.AccessToken)
	if err != nil {
		return ""
	}
	claims, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		return ""
	}
	user, _ := claims["preferred_username"].(string)
	return user
}

// WriteGuidance writes the guidance text of the Repository in body to w
// (CLI-RVER-01). username is the signed-in user, "" when unknown.
func WriteGuidance(w io.Writer, body []byte, username string) error {
	repo, err := registrationguidance.Parse(body)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(w, registrationguidance.Text(repo, registrationguidance.Build(repo, username))); err != nil {
		return fmt.Errorf("can't write the registration guidance: %w", err)
	}
	return nil
}

// Problem is the error body of the API: code and reason.
type Problem struct {
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// ParseProblem reads the API error body. A body that is not JSON gives an empty
// Problem.
func ParseProblem(body []byte) Problem {
	var p Problem
	_ = json.Unmarshal(body, &p)
	return p
}

var reasonCode = regexp.MustCompile(`^([a-z][a-z0-9]*(?:_[a-z0-9]+)+):`)

// ErrorCode is the API error code of the response: the snake_case prefix of the
// reason (for example repository_registration_closed), or else the code field.
func (p Problem) ErrorCode() string {
	if m := reasonCode.FindStringSubmatch(p.Reason); m != nil {
		return m[1]
	}
	return p.Code
}

// Describe is the code and reason of the API error for a message, for example
// "repository_registration_closed: the registration is Expired (HYPERSHELL-409)".
func (p Problem) Describe() string {
	switch {
	case p.Reason != "" && p.Code != "" && p.Code != p.ErrorCode():
		return p.Reason + " (" + p.Code + ")"
	case p.Reason != "":
		return p.Reason
	default:
		return p.Code
	}
}

// NotRegisteredCode is the reason prefix of a CITrust write that has no
// Verified Repository in the mode enforce (PLAT-DATA-42).
const NotRegisteredCode = "repository_not_registered"

// registrationSteps are the steps of CLI-RVER-03.
const registrationSteps = "To register and verify the repository:\n" +
	"  1. hsctl list repositories shows the registrations that you registered or own, and their state.\n" +
	"  2. When none exists, hsctl register repository <url> registers the repository.\n" +
	"  3. A maintainer commits the file that hsctl get repository <id> shows.\n" +
	"  4. hsctl verify repository <id> requests the check.\n" +
	"  5. Then create the trust again."

// NotRegisteredError reports a CITrust write that the API refused because the
// repository of its subject has no Verified Repository registration
// (CLI-RVER-03).
type NotRegisteredError struct {
	Repository string
	Problem    Problem
}

func (e *NotRegisteredError) Error() string {
	repository := e.Repository
	if repository == "" {
		repository = "the repository of the trust's subject"
	}
	return fmt.Sprintf("the CI trust was refused (%s): %s has no Verified Repository registration on this instance, "+
		"and a CITrust on this instance needs a Verified Repository registration of that repository (API returned 400: %s)\n%s",
		NotRegisteredCode, registrationguidance.Plain(repository), registrationguidance.Plain(e.Problem.Describe()), registrationSteps)
}

// ExplainCITrustWrite returns a NotRegisteredError when status and body are a
// 400 whose reason starts with repository_not_registered:, and nil otherwise.
// request is the JSON body of the write, which names the subject's repository.
func ExplainCITrustWrite(status int, body, request []byte) error {
	if status != 400 {
		return nil
	}
	problem := ParseProblem(body)
	if !strings.HasPrefix(problem.Reason, NotRegisteredCode+":") {
		return nil
	}
	return &NotRegisteredError{Repository: subjectRepository(request, problem.Reason), Problem: problem}
}

// subjectRepository is subject.repository or subject.project_path of the
// request, else the repository that the reason names after the code.
func subjectRepository(request []byte, reason string) string {
	var trust struct {
		Subject struct {
			Repository  string `json:"repository"`
			ProjectPath string `json:"project_path"`
		} `json:"subject"`
	}
	if json.Unmarshal(request, &trust) == nil {
		if trust.Subject.Repository != "" {
			return trust.Subject.Repository
		}
		if trust.Subject.ProjectPath != "" {
			return trust.Subject.ProjectPath
		}
	}
	rest := strings.TrimSpace(strings.TrimPrefix(reason, NotRegisteredCode+":"))
	if word, _, ok := strings.Cut(rest, " "); ok {
		return word
	}
	return rest
}

// The values of a CITrust's enforce_would_block (PLAT-DATA-42).
const (
	BlockNotRegistered = "repository_not_registered"
	BlockNotVerified   = "repository_not_verified"
)

// ModeLookup returns the verification_mode of the Repository with the ID, or
// an error when it cannot read it.
type ModeLookup func(id string) (string, error)

// ConnectionModeLookup reads the verification_mode of a Repository with one
// GET of the Repository.
func ConnectionModeLookup(conn *connection.Connection) ModeLookup {
	return func(id string) (string, error) {
		resp, err := conn.Get(urls.RepositoryPath(url.PathEscape(id)), nil)
		if err != nil {
			return "", fmt.Errorf("can't read repository %s: %w", id, err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return "", fmt.Errorf("can't read repository %s: %w", id, err)
		}
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("can't read repository %s: API returned %d", id, resp.StatusCode)
		}
		var repo struct {
			VerificationMode string `json:"verification_mode"`
		}
		if err := json.Unmarshal(body, &repo); err != nil {
			return "", fmt.Errorf("can't parse repository %s: %w", id, err)
		}
		return repo.VerificationMode, nil
	}
}

// verifySteps are the steps for a trust whose Repository registration exists
// and is not Verified: the trust itself needs no change. %[1]s is the ID.
const verifySteps = "To verify the registration:\n" +
	"  1. hsctl get repository %[1]s shows the registration file that a maintainer commits.\n" +
	"  2. hsctl verify repository %[1]s requests the check.\n" +
	"  3. The trust needs no change: once the registration is Verified, the CI token broker accepts it.\n"

// WriteCITrustAdvisory writes the advisory of CLI-RVER-03 to w after a
// successful write of the CITrust in body that has a non-empty
// enforce_would_block. created is true when the write created the trust. A
// CITrust carries enforce_would_block in both modes (PLAT-DATA-42), so the
// mode decides the text:
//
//   - repository_not_registered on a create: enforce refuses such a create,
//     so the instance is in observe; the observe advisory. An update that
//     keeps repository_not_registered succeeds in enforce too
//     (PLAT-DATA-42.04), so an update gives the note that claims neither mode.
//   - repository_not_verified with a registered_repository_id: lookup reads
//     the verification_mode of that Repository once. observe gives the observe
//     advisory; enforce gives a note that the CI token broker refuses the trust
//     until the registration is Verified; an error or an unknown mode gives a
//     note that claims neither mode.
//
// It writes nothing for an empty enforce_would_block. Nothing it writes is an
// error: no line starts with Error or Warning.
func WriteCITrustAdvisory(w io.Writer, body []byte, created bool, lookup ModeLookup) error {
	var trust struct {
		Name    string `json:"name"`
		Subject struct {
			Repository  string `json:"repository"`
			ProjectPath string `json:"project_path"`
		} `json:"subject"`
		RegisteredRepositoryID string   `json:"registered_repository_id"`
		EnforceWouldBlock      []string `json:"enforce_would_block"`
	}
	if err := json.Unmarshal(body, &trust); err != nil || len(trust.EnforceWouldBlock) == 0 {
		return nil
	}
	repository := trust.Subject.Repository
	if repository == "" {
		repository = trust.Subject.ProjectPath
	}
	if repository == "" {
		repository = "the repository of its subject"
	}
	name := registrationguidance.Plain(trust.Name)
	repository = registrationguidance.Plain(repository)
	blocks := registrationguidance.Plain(strings.Join(trust.EnforceWouldBlock, ", "))
	registered := registrationguidance.Plain(trust.RegisteredRepositoryID)
	if contains(trust.EnforceWouldBlock, BlockNotRegistered) {
		// A trust whose registered_repository_id names a deleted Repository
		// reads as repository_not_registered and keeps the ID (PLAT-DATA-42).
		// That registration no longer exists, so the steps register the
		// repository again and do not name the stored ID.
		registered = ""
	}

	mode := ""
	switch {
	case contains(trust.EnforceWouldBlock, BlockNotRegistered):
		if created {
			mode = registrationguidance.ModeObserve
		}
	case contains(trust.EnforceWouldBlock, BlockNotVerified) && trust.RegisteredRepositoryID != "" && lookup != nil:
		if m, err := lookup(trust.RegisteredRepositoryID); err == nil {
			mode = m
		}
	}

	var text string
	switch {
	case mode == registrationguidance.ModeObserve:
		text = fmt.Sprintf("Advisory for CI trust %s: the rule that a CITrust needs a Verified Repository registration is not enforced on this instance. "+
			"For %s, the mode enforce would block: %s. On an instance in the mode enforce, the write or the CI token broker would refuse this trust.\n%s\n",
			name, repository, blocks, registrationSteps)
	case mode == registrationguidance.ModeEnforce && registered != "":
		text = fmt.Sprintf("Note for CI trust %s: the Repository registration %s of %s is not Verified (%s). "+
			"This instance is in the mode enforce, so the CI token broker refuses this trust until the Repository registration is Verified.\n",
			name, registered, repository, blocks) + fmt.Sprintf(verifySteps, registered)
	case registered != "":
		text = fmt.Sprintf("Note for CI trust %s: the Repository registration %s of %s is not Verified (%s). "+
			"On an instance in the mode enforce, the CI token broker refuses this trust until the Repository registration is Verified.\n",
			name, registered, repository, blocks) + fmt.Sprintf(verifySteps, registered)
	default:
		text = fmt.Sprintf("Note for CI trust %s: for %s, the mode enforce blocks: %s. "+
			"On an instance in the mode enforce, the CI token broker refuses this trust until %s has a Verified Repository registration.\n%s\n",
			name, repository, blocks, repository, registrationSteps)
	}
	if _, err := io.WriteString(w, text); err != nil {
		return fmt.Errorf("can't write the CI trust advisory: %w", err)
	}
	return nil
}

func contains(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
