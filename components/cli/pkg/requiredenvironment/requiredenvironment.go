// Package requiredenvironment writes the required-environment line of
// specs/platform/ci-trust-ext-api.spec.md PLAT-CITR-26: after hsctl prints a
// CITrust, or a PlatformServiceAccount with federated credentials, whose
// subject sets environment, it says on standard error that the trust or the
// credential requires that environment and names it. Standard output stays the
// API object, and the line does not change the exit status.
package requiredenvironment

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
)

type subject struct {
	Environment string `json:"environment"`
}

type ciTrust struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Subject subject `json:"subject"`
}

type platformServiceAccount struct {
	ID                   string `json:"id"`
	Name                 string `json:"name"`
	FederatedCredentials []struct {
		Name    string  `json:"name"`
		Subject subject `json:"subject"`
	} `json:"federated_credentials"`
}

// WriteCITrust writes one line to w when the CITrust in body sets
// subject.environment, and nothing otherwise.
func WriteCITrust(w io.Writer, body []byte) error {
	var trust ciTrust
	if err := json.Unmarshal(body, &trust); err != nil {
		return fmt.Errorf("can't read the CI trust: %w", err)
	}
	if trust.Subject.Environment == "" {
		return nil
	}
	name := trust.Name
	if name == "" {
		name = trust.ID
	}
	if _, err := fmt.Fprintf(w, "CI trust %s requires environment %q\n", display(name), trust.Subject.Environment); err != nil {
		return fmt.Errorf("can't write the required environment of CI trust %s: %w", display(name), err)
	}
	return nil
}

// WritePlatformServiceAccount writes one line to w for each federated
// credential of the PlatformServiceAccount in body that sets
// subject.environment, naming the credential.
func WritePlatformServiceAccount(w io.Writer, body []byte) error {
	var account platformServiceAccount
	if err := json.Unmarshal(body, &account); err != nil {
		return fmt.Errorf("can't read the platform service account: %w", err)
	}
	name := account.Name
	if name == "" {
		name = account.ID
	}
	for _, credential := range account.FederatedCredentials {
		if credential.Subject.Environment == "" {
			continue
		}
		if _, err := fmt.Fprintf(w, "Federated credential %s of platform service account %s requires environment %q\n",
			display(credential.Name), display(name), credential.Subject.Environment); err != nil {
			return fmt.Errorf("can't write the required environment of federated credential %s: %w", display(credential.Name), err)
		}
	}
	return nil
}

// display returns s unchanged when it has only printable characters, and
// quoted with escapes otherwise, so an API value cannot write control or
// bidirectional characters to the terminal.
func display(s string) string {
	quoted := strconv.Quote(s)
	if quoted == `"`+s+`"` && s != "" {
		return s
	}
	return quoted
}
