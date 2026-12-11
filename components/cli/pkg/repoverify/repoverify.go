// Package repoverify connects the registration guidance of PLAT-DATA-45 to the
// hsctl commands (specs/platform/hsctl-repository-verification.spec.md): the
// username of the signed-in user, the guidance after hsctl get and hsctl apply
// (CLI-RVER-01), and the CITrust explanation and advisory (CLI-RVER-03).
package repoverify

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/golang-jwt/jwt/v4"

	"github.com/openshift-online/hypershell/components/cli/pkg/config"
	"github.com/openshift-online/hypershell/components/cli/pkg/registrationguidance"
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
	"  1. hsctl list repositories shows the existing registrations and their state.\n" +
	"  2. When none exists, hsctl apply -f with a Repository manifest registers the repository.\n" +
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

// IsNotRegistered reports whether err is, or wraps, a NotRegisteredError.
func IsNotRegistered(err error) bool {
	var target *NotRegisteredError
	return errors.As(err, &target)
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

// WriteCITrustAdvisory writes the advisory of CLI-RVER-03 to w when the CITrust
// in body has a non-empty enforce_would_block. It writes nothing otherwise. The
// advisory is not an error: no line starts with Error or Warning.
func WriteCITrustAdvisory(w io.Writer, body []byte) error {
	var trust struct {
		Name    string `json:"name"`
		Subject struct {
			Repository  string `json:"repository"`
			ProjectPath string `json:"project_path"`
		} `json:"subject"`
		EnforceWouldBlock []string `json:"enforce_would_block"`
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
	text := fmt.Sprintf("Advisory for CI trust %s: the rule that a CITrust needs a Verified Repository registration is not enforced on this instance. "+
		"For %s, the mode enforce would block: %s. On an instance in the mode enforce, the write or the CI token broker would refuse this trust.\n%s\n",
		registrationguidance.Plain(trust.Name), registrationguidance.Plain(repository),
		registrationguidance.Plain(strings.Join(trust.EnforceWouldBlock, ", ")), registrationSteps)
	if _, err := io.WriteString(w, text); err != nil {
		return fmt.Errorf("can't write the CI trust advisory: %w", err)
	}
	return nil
}
