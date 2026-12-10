// Package repourl validates and normalizes Repository URLs (PLAT-DATA-10).
package repourl

import (
	"errors"
	"net/url"
	"strings"
)

// ErrInvalid is returned for a URL that is not one of the accepted forms.
var ErrInvalid = errors.New("url must be an https URL or git@<host>:<path> with an owner (or group) and a repository name, and no user information, query, or fragment")

// Normalize validates raw against the two accepted forms of PLAT-DATA-10 and
// returns its normalized form: https scheme, lowercase host, no trailing "/",
// and no trailing ".git". The scp-like form git@<host>:<path> is written as
// https://<host>/<path>. Path case is kept; compare with Key. Only one
// trailing ".git" is removed, so Normalize is not a fixed point for a path
// that ends in ".git" more than once. The normalized form is itself an
// accepted form, and Key(raw) == Key(Normalize(raw)).
func Normalize(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "git@") {
		// The scp-like form is rewritten as https://<host>/<path> and then
		// checked by the same https rules, so both forms refuse the same
		// characters (for example control characters).
		rest := strings.TrimPrefix(raw, "git@")
		i := strings.Index(rest, ":")
		if i <= 0 {
			return "", ErrInvalid
		}
		host, path := rest[:i], rest[i+1:]
		if strings.ContainsAny(host, "/@?#") || strings.HasPrefix(path, "/") || strings.ContainsAny(path, "?#") {
			return "", ErrInvalid
		}
		raw = "https://" + host + "/" + path
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") || u.Opaque != "" {
		return "", ErrInvalid
	}
	host, path := u.Host, strings.TrimPrefix(u.Path, "/")
	// A percent-encoded or dot-segment path, or a host with a trailing dot,
	// would name one repository by a second spelling and defeat the unique
	// URL and the self-trust path check, so those forms are refused.
	if host == "" || strings.ContainsAny(host, " \t") || strings.HasSuffix(host, ".") || strings.Contains(raw, "%") {
		return "", ErrInvalid
	}
	path = strings.TrimRight(path, "/")
	path = strings.TrimSuffix(path, ".git")
	segments := strings.Split(path, "/")
	if len(segments) < 2 {
		return "", ErrInvalid
	}
	for _, s := range segments {
		if s == "" || s == "." || s == ".." || strings.ContainsAny(s, " \t\\") {
			return "", ErrInvalid
		}
	}
	// The stored form must itself be an accepted form, so that a stored
	// value and a new value have the same Key. A last segment that becomes
	// empty or a dot segment when its other trailing ".git" are removed (for
	// example "acme/.git.git", stored as "acme/.git", or "acme/..git.git")
	// would not be accepted on the next normalization, so it is refused.
	last := segments[len(segments)-1]
	for strings.HasSuffix(last, ".git") {
		last = strings.TrimSuffix(last, ".git")
	}
	if last == "" || last == "." || last == ".." {
		return "", ErrInvalid
	}
	return "https://" + asciiLower(host) + "/" + path, nil
}

// Key is the comparison key of a Repository URL: two Repository URLs are the
// same when their keys are equal (ASCII case-insensitive, PLAT-DATA-10). The
// key of a new value and the key of a stored value are computed by this one
// function. Normalize removes one trailing ".git", so Key applies it until the
// value no longer changes: "acme/app.git.git.git", stored as
// "acme/app.git.git", has the same key as "acme/app" on both sides of the
// uniqueness check: Key(u) == Key(Normalize(u)) for an accepted u.
//
// A value that is not an accepted form compares by its ASCII-lowercased,
// trimmed raw value, so it never equals an accepted URL by accident.
func Key(u string) string {
	n, err := Normalize(u)
	if err != nil {
		return "raw:" + asciiLower(strings.TrimSpace(u))
	}
	for {
		next, err := Normalize(n)
		// Each pass that changes n removes a ".git" or a "/", so the
		// loop ends; a value that stops being accepted keeps its last
		// accepted form.
		if err != nil || next == n {
			return asciiLower(n)
		}
		n = next
	}
}

// asciiLower lowercases only the ASCII letters A-Z, as the PLAT-DATA-10
// comparison is ASCII case-insensitive.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

// Path returns the repository path of a normalized URL without the leading
// "/", for example "acme/app" (PLAT-PSA-27, refusal 2).
func Path(normalized string) string {
	i := strings.Index(strings.TrimPrefix(normalized, "https://"), "/")
	if i < 0 {
		return ""
	}
	return strings.TrimPrefix(normalized, "https://")[i+1:]
}
