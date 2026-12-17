package reconciler

import (
	"net"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The message of a PlatformServiceAccount import error (platform-service-accounts.spec.md,
// PLAT-PSA-27, "Import errors", "Message"). The Repository status is visible to
// the owners of the Repository, so the gRPC status message of a failed call is
// made one line, stripped of credentials and internal addresses, and cut to a
// bounded length before the import writes it.

const (
	// importErrorMessageMax is the most Unicode code points of a message.
	importErrorMessageMax = 300
	importErrorEllipsis   = "..."
	redactedText          = "[redacted]"
)

var (
	// A URL: `<scheme>://` up to the next white space.
	redactURLPattern = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://\S*`)
	// The credential that follows `Bearer ` or `Basic `, up to the next white
	// space. The scheme word stays so the message still says what failed.
	redactAuthSchemePattern = regexp.MustCompile(`(?i)\b(Bearer|Basic)( +)\S+`)
	// A JSON Web Token: three base64url segments joined by `.`, the first
	// starting with `eyJ`.
	redactJWTPattern = regexp.MustCompile(`eyJ[A-Za-z0-9_-]*\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*`)
	// The value of a `<key>=<value>` or `<key>: <value>` pair whose key names a
	// secret, up to the next white space. An optional quote after the key covers
	// a JSON-style `"token": "value"`.
	redactSecretPairPattern = regexp.MustCompile(`(?i)([A-Za-z0-9_.-]*(?:token|secret|password|credential|authorization|apikey|api_key)[A-Za-z0-9_.-]*"?)(=|: *)\S+`)
	// An IPv6 candidate, bracketed or not, with an optional port. A match is
	// redacted only when it parses as an IPv6 address (redactIPv6).
	redactIPv6CandidatePattern = regexp.MustCompile(`\[?(?:[0-9A-Fa-f]{0,4}:){2,7}[0-9A-Fa-f.]*(?:%[0-9A-Za-z]+)?\]?(?::[0-9]+)?`)
	// An IPv4 address with its port when present.
	redactIPv4Pattern = regexp.MustCompile(`\b(?:[0-9]{1,3}\.){3}[0-9]{1,3}(?::[0-9]+)?\b`)
	// A host name with a port.
	redactHostPortPattern = regexp.MustCompile(`\b[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?)*:[0-9]+\b`)
	// A dotted host name whose last label is svc, local, or internal.
	redactInternalHostPattern = regexp.MustCompile(`(?i)\b(?:[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?\.)+(?:svc|local|internal)\b`)
	// A run of 32 or more characters that looks like encoded key material.
	redactLongRunPattern = regexp.MustCompile(`[A-Za-z0-9+/=_]{32,}`)
)

// sanitizeImportErrorMessage applies the PLAT-PSA-27 "Message" steps in order:
// one line, redaction, then the cut. Redaction runs before the cut, so a cut
// cannot leave part of a secret.
func sanitizeImportErrorMessage(msg string) string {
	msg = singleLine(msg)
	msg = redactImportErrorMessage(msg)
	return cutImportErrorMessage(msg)
}

// redactImportErrorMessage replaces each credential and internal address with
// [redacted]. URLs go first because they contain host names, ports, and query
// credentials; IPv6 goes before host:port because an IPv6 address contains
// colons; the long-run rule goes last and catches remaining key material.
func redactImportErrorMessage(msg string) string {
	msg = redactURLPattern.ReplaceAllString(msg, redactedText)
	msg = redactAuthSchemePattern.ReplaceAllString(msg, "${1}${2}"+redactedText)
	msg = redactJWTPattern.ReplaceAllString(msg, redactedText)
	msg = redactSecretPairPattern.ReplaceAllString(msg, "${1}${2}"+redactedText)
	msg = redactIPv6CandidatePattern.ReplaceAllStringFunc(msg, redactIPv6)
	msg = redactIPv4Pattern.ReplaceAllString(msg, redactedText)
	msg = redactHostPortPattern.ReplaceAllStringFunc(msg, redactHostPort)
	msg = redactInternalHostPattern.ReplaceAllString(msg, redactedText)
	msg = redactLongRunPattern.ReplaceAllString(msg, redactedText)
	return msg
}

// redactHostPort redacts a `<host>:<port>` whose host has a letter, so a time
// of day such as `12:30` stays; an IPv4 address with a port is already redacted.
func redactHostPort(candidate string) string {
	host := candidate[:strings.LastIndexByte(candidate, ':')]
	if strings.IndexFunc(host, func(r rune) bool { return r < utf8.RuneSelf && unicode.IsLetter(r) }) < 0 {
		return candidate
	}
	return redactedText
}

// redactIPv6 returns [redacted] when candidate is an IPv6 address, with or
// without brackets, a zone, or a port, and candidate unchanged otherwise.
func redactIPv6(candidate string) string {
	if isIPv6(candidate) {
		return redactedText
	}
	if host, _, err := net.SplitHostPort(candidate); err == nil && isIPv6(host) {
		return redactedText
	}
	if i := strings.LastIndex(candidate, ":"); i > 0 && isIPv6(candidate[:i]) {
		// An unbracketed address followed by `:<port>`.
		return redactedText
	}
	return candidate
}

func isIPv6(s string) bool {
	s = strings.TrimSuffix(strings.TrimPrefix(s, "["), "]")
	if i := strings.IndexByte(s, '%'); i >= 0 {
		s = s[:i]
	}
	ip := net.ParseIP(s)
	return ip != nil && strings.Contains(s, ":")
}

// cutImportErrorMessage cuts msg to at most importErrorMessageMax code points.
// A cut message ends with `...` inside that limit.
func cutImportErrorMessage(msg string) string {
	if utf8.RuneCountInString(msg) <= importErrorMessageMax {
		return msg
	}
	runes := []rune(msg)
	kept := strings.TrimRight(string(runes[:importErrorMessageMax-utf8.RuneCountInString(importErrorEllipsis)]), " ")
	return kept + importErrorEllipsis
}
