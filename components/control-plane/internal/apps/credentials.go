package apps

import (
	"strings"

	core "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	auth "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"
)

// Request sanitization and the response cookie filter (OSG-SVCX-13). Nothing
// in this file logs, returns or records a credential or cookie value.

// reservedCookiePrefixes are compared in lower case. Only the platform sets
// or reads these cookies on a service host.
var reservedCookiePrefixes = []string{"__host-hs-", "_oauth2_proxy", "hypershell_"}

// strippedHeaders are removed from every forwarded request in both modes.
// Headers that start with strippedPrefixes are removed as received.
var (
	strippedHeaders  = []string{"proxy-authorization", "x-forwarded-access-token", "x-forwarded-user", "x-forwarded-email", "x-forwarded-groups", "x-forwarded-preferred-username"}
	strippedPrefixes = []string{"x-hypershell-", "x-auth-request-"}
	identityHeaders  = []string{"x-hypershell-user-id", "x-hypershell-name", "x-hypershell-email"}
)

func reservedCookie(name string) bool {
	name = strings.ToLower(name)
	for _, p := range reservedCookiePrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// requestFields returns every value of one request header as Envoy received
// it. Envoy sends header_map when encode_raw_headers is set; otherwise it
// sends one map entry in which repeated fields are joined with commas. The
// application Gateway does not set encode_raw_headers, so repeated
// Authorization fields arrive comma-joined: they are never a supported Bearer
// credential and are rejected as malformed or denied as a failed sign-in
// (OSG-SVCX-13).
func requestFields(req *auth.AttributeContext_HttpRequest, name string) []string {
	if hm := req.GetHeaderMap(); hm != nil {
		var values []string
		for _, h := range hm.GetHeaders() {
			if strings.EqualFold(h.GetKey(), name) {
				values = append(values, headerValue(h))
			}
		}
		return values
	}
	if v, ok := req.GetHeaders()[name]; ok {
		return []string{v}
	}
	return nil
}

func headerValue(h *core.HeaderValue) string {
	if h.GetValue() != "" {
		return h.GetValue()
	}
	return string(h.GetRawValue())
}

// requestHeaderNames lists the lower-case names of all request headers.
func requestHeaderNames(req *auth.AttributeContext_HttpRequest) []string {
	var names []string
	if hm := req.GetHeaderMap(); hm != nil {
		for _, h := range hm.GetHeaders() {
			names = append(names, strings.ToLower(h.GetKey()))
		}
		return names
	}
	for k := range req.GetHeaders() {
		names = append(names, strings.ToLower(k))
	}
	return names
}

// removedHeaders returns the request headers that ingress removes in both
// modes, including every caller header with a reserved prefix.
func removedHeaders(req *auth.AttributeContext_HttpRequest) []string {
	removed := append([]string(nil), strippedHeaders...)
	removed = append(removed, identityHeaders...)
	for _, name := range requestHeaderNames(req) {
		for _, p := range strippedPrefixes {
			if strings.HasPrefix(name, p) && !contains(removed, name) {
				removed = append(removed, name)
			}
		}
	}
	return removed
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

func isTchar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	return strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0
}

func isToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isTchar(s[i]) {
			return false
		}
	}
	return true
}

// isToken68 implements token68 of RFC 9110, section 11.2.
func isToken68(s string) bool {
	body := strings.TrimRight(s, "=")
	if body == "" {
		return false
	}
	for i := 0; i < len(body); i++ {
		if !isToken68Char(body[i]) {
			return false
		}
	}
	return true
}

// isToken68Char reports whether c may appear before the padding of a token68:
// ALPHA, DIGIT, "-", ".", "_", "~", "+" or "/".
func isToken68Char(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-._~+/", c) >= 0
}

// visible reports whether s has only visible ASCII characters and spaces.
func visible(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

// splitScheme splits a credentials value at the first run of spaces.
func splitScheme(v string) (scheme, rest string) {
	scheme, rest, _ = strings.Cut(v, " ")
	return scheme, strings.TrimLeft(rest, " ")
}

// wellFormedCredentials implements credentials of RFC 9110, section 11.4:
// auth-scheme [ 1*SP ( token68 / #auth-param ) ].
func wellFormedCredentials(v string) bool {
	if !visible(v) {
		return false
	}
	scheme, rest := splitScheme(v)
	if !isToken(scheme) {
		return false
	}
	if rest == "" {
		// A trailing space with nothing after it is not a credential.
		return !strings.HasSuffix(v, " ")
	}
	return isToken68(rest) || authParams(rest)
}

// authParams implements #auth-param with
// auth-param = token BWS "=" BWS ( token / quoted-string ).
func authParams(s string) bool {
	seen := false
	for {
		s = strings.TrimLeft(s, " \t")
		if s == "" {
			return seen
		}
		if s[0] == ',' {
			s = s[1:]
			continue
		}
		i := 0
		for i < len(s) && isTchar(s[i]) {
			i++
		}
		if i == 0 {
			return false
		}
		s = strings.TrimLeft(s[i:], " \t")
		if s == "" || s[0] != '=' {
			return false
		}
		s = strings.TrimLeft(s[1:], " \t")
		if s == "" {
			return false
		}
		if s[0] == '"' {
			end := quotedEnd(s)
			if end < 0 {
				return false
			}
			s = s[end:]
		} else {
			i = 0
			for i < len(s) && isTchar(s[i]) {
				i++
			}
			if i == 0 {
				return false
			}
			s = s[i:]
		}
		seen = true
		s = strings.TrimLeft(s, " \t")
		if s != "" && s[0] != ',' {
			return false
		}
	}
}

// quotedEnd returns the index after the closing quote of a quoted-string
// that starts at s[0], or -1.
func quotedEnd(s string) int {
	for i := 1; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		}
	}
	return -1
}

// bearerCredential reports whether v is "Bearer" (any case), one or more
// spaces and one token68 (RFC 6750, section 2.1).
func bearerCredential(v string) bool {
	scheme, rest := splitScheme(v)
	return visible(v) && strings.EqualFold(scheme, "Bearer") && isToken68(rest)
}

// authorizationRejection is the reason code for a request that ingress
// rejects with 400 because of its Authorization header, or "".
func authorizationRejection(values []string, public bool) string {
	switch {
	case len(values) == 0:
		return ""
	case len(values) > 1:
		return "duplicate"
	case values[0] == "":
		return "empty"
	case !wellFormedCredentials(values[0]):
		// A comma-joined duplicate is never a valid token68.
		return "malformed"
	case public && !bearerCredential(values[0]):
		return "unsupported_scheme"
	}
	return ""
}

type cookiePair struct{ name, value string }

func isCookieOctet(c byte) bool {
	return c == 0x21 || c >= 0x23 && c <= 0x2b || c >= 0x2d && c <= 0x3a || c >= 0x3c && c <= 0x5b || c >= 0x5d && c <= 0x7e
}

func cookieValue(v string) bool {
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		v = v[1 : len(v)-1]
	}
	for i := 0; i < len(v); i++ {
		if !isCookieOctet(v[i]) {
			return false
		}
	}
	return true
}

// parseCookieHeader parses the cookie-string of RFC 6265, section 4.2.1.
// It accepts the separator ";" with optional spaces, which browsers and
// HTTP/2 joining produce, and fails on anything else.
func parseCookieHeader(header string) ([]cookiePair, bool) {
	var pairs []cookiePair
	for _, part := range strings.Split(header, ";") {
		part = strings.Trim(part, " ")
		if part == "" {
			return nil, false
		}
		name, value, ok := strings.Cut(part, "=")
		if !ok || !isToken(name) || !cookieValue(value) {
			return nil, false
		}
		pairs = append(pairs, cookiePair{name, value})
	}
	return pairs, len(pairs) > 0
}

func joinCookies(pairs []cookiePair) string {
	parts := make([]string, len(pairs))
	for i, p := range pairs {
		parts[i] = p.name + "=" + p.value
	}
	return strings.Join(parts, "; ")
}

// splitRequestCookies separates the Cookie fields of a request into the
// application cookies, in the order received, and the reserved platform
// cookies. Split HTTP/2 fields are joined with "; " first (RFC 9113, section
// 8.2.3). When the header cannot be parsed, ok is false and the
// application receives no cookie; the reserved cookies that parse on their
// own still go to the OAuth2 Proxy.
func splitRequestCookies(fields []string) (app, platform string, ok bool) {
	if len(fields) == 0 {
		return "", "", true
	}
	pairs, ok := parseCookieHeader(strings.Join(fields, "; "))
	if !ok {
		return "", reservedCookies(fields), false
	}
	var a, p []cookiePair
	for _, c := range pairs {
		if reservedCookie(c.name) {
			p = append(p, c)
		} else {
			a = append(a, c)
		}
	}
	return joinCookies(a), joinCookies(p), true
}

// reservedCookies keeps the reserved cookies of a Cookie header that cannot be
// parsed as a whole, each one that parses on its own, so that a malformed
// application cookie cannot end the platform session. The application
// receives none of them.
func reservedCookies(fields []string) string {
	var p []cookiePair
	for _, part := range strings.Split(strings.Join(fields, ";"), ";") {
		name, value, ok := strings.Cut(strings.Trim(part, " "), "=")
		if ok && isToken(name) && reservedCookie(name) && cookieValue(value) {
			p = append(p, cookiePair{name, value})
		}
	}
	return joinCookies(p)
}

// reservedOAuthPath reports whether the request path, without its query, is
// under the /oauth2 prefix that the OAuth2 Proxy route matches. Gateway API
// path prefixes ignore a trailing slash, so /oauth2 itself is included.
func reservedOAuthPath(path string) bool {
	path, _, _ = strings.Cut(path, "?")
	return path == "/oauth2" || strings.HasPrefix(path, "/oauth2/")
}

// allowedSetCookie reports whether ingress returns one application
// Set-Cookie field: it must set exactly one non-reserved cookie (RFC 6265,
// section 4.1) and must not have a Domain attribute.
func allowedSetCookie(field string) bool {
	if !visible(strings.ReplaceAll(field, "\t", " ")) {
		return false
	}
	parts := strings.Split(field, ";")
	name, value, ok := strings.Cut(strings.Trim(parts[0], " \t"), "=")
	if !ok || !isToken(name) || reservedCookie(name) || !cookieValue(strings.Trim(value, " \t")) {
		return false
	}
	for _, attr := range parts[1:] {
		key, _, _ := strings.Cut(attr, "=")
		if strings.EqualFold(strings.Trim(key, " \t"), "domain") {
			return false
		}
	}
	return true
}
