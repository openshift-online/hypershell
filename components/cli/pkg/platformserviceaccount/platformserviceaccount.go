// Package platformserviceaccount holds what the hand-written
// PlatformServiceAccount commands share: API paths, one request helper, and
// the writer for responses that may carry a client secret
// (specs/platform/platform-service-accounts.spec.md, PLAT-PSA-15).
package platformserviceaccount

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"

	"github.com/openshift-online/hypershell/components/cli/pkg/config"
	"github.com/openshift-online/hypershell/components/cli/pkg/connection"
	"github.com/openshift-online/hypershell/components/cli/pkg/serviceaccount"
	"github.com/openshift-online/hypershell/components/cli/pkg/urls"
)

var costCenterPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

func CollectionPath() string { return urls.PlatformServiceAccountsPath }

func ItemPath(id string) string { return CollectionPath() + "/" + url.PathEscape(id) }

// ActionPath is the path of regenerate_secret, disable or enable.
func ActionPath(id, action string) string { return ItemPath(id) + "/" + action }

func OwnersPath(id string) string { return ItemPath(id) + "/owners" }

// GatewaysPath is the account's gateways sub-collection (PLAT-PSA-19).
func GatewaysPath(id string) string { return ItemPath(id) + "/gateways" }

func OwnerPath(id, userID string) string { return OwnersPath(id) + "/" + url.PathEscape(userID) }

// ValidateCostCenter mirrors the API rule so a typo fails before any request.
func ValidateCostCenter(value string) error {
	if !costCenterPattern.MatchString(value) {
		return fmt.Errorf("--cost-center must be 1 to 64 characters from letters, digits, '.', '_' and '-'")
	}
	return nil
}

func ValidateOutput(value string) error { return serviceaccount.ValidateOutput(value) }

// Call sends one request as the saved login and returns the response body and
// status when the status is one of accepted.
func Call(method, path string, query url.Values, body any, accepted ...int) ([]byte, int, error) {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, 0, fmt.Errorf("can't encode request: %w", err)
		}
		reader = bytes.NewReader(encoded)
	}
	cfg, err := config.Load()
	if err != nil {
		return nil, 0, err
	}
	conn, err := connection.NewConnectionBuilder().Config(cfg).Build()
	if err != nil {
		return nil, 0, err
	}
	defer conn.Close()
	return serviceaccount.Request(conn, method, path, query, reader, accepted...)
}

// CallWithSecret runs a request whose response carries a client secret. It
// creates the mode-0600 output file before the request, so a secret is never
// produced without a private place to put it, and writes the response only to
// that file or, with no file, to writer.
func CallWithSecret(writer io.Writer, outputFile, method, path string, body any, accepted ...int) error {
	file, err := serviceaccount.ReserveOutput(outputFile)
	if err != nil {
		return err
	}
	response, _, err := Call(method, path, nil, body, accepted...)
	if err != nil {
		serviceaccount.ReleaseOutput(file)
		return err
	}
	return write(writer, file, response)
}

// Write prints an API response as indented JSON.
func Write(writer io.Writer, body []byte) error { return write(writer, nil, body) }

func write(writer io.Writer, file *os.File, body []byte) error {
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		serviceaccount.ReleaseOutput(file)
		return fmt.Errorf("API returned invalid JSON: %w", err)
	}
	var rendered bytes.Buffer
	encoder := json.NewEncoder(&rendered)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		serviceaccount.ReleaseOutput(file)
		return fmt.Errorf("can't encode output: %w", err)
	}
	if file == nil {
		_, err := writer.Write(rendered.Bytes())
		return err
	}
	defer file.Close()
	if _, err := file.Write(rendered.Bytes()); err != nil {
		return fmt.Errorf("can't write output file %q: %w", file.Name(), err)
	}
	return file.Sync()
}

// Status is the JSON printed when the API answers with no body.
func Status(status, id string) []byte { return serviceaccount.EmptyJSON(status, id) }
