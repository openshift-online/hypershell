package apps

import "regexp"

// Keycloak Admin API errors embed the response body after the status code
// ("... returned 403: <body>"). A body may echo client secrets or tokens, so
// it never reaches a log or a wrapped error message.
var responseBody = regexp.MustCompile(`(?s)(returned \d{3}): .*`)

// redactedError keeps the cause for errors.Is and errors.As while its
// message omits any embedded response body.
type redactedError struct{ err error }

func (r redactedError) Error() string {
	return responseBody.ReplaceAllString(r.err.Error(), "$1: response body redacted")
}

func (r redactedError) Unwrap() error { return r.err }

// redactError returns err with any embedded response body removed from its
// message, or nil for a nil error.
func redactError(err error) error {
	if err == nil {
		return nil
	}
	return redactedError{err}
}
