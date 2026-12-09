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
// https://<host>/<path>. Path case is kept; compare with Key.
func Normalize(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	var host, path string
	switch {
	case strings.HasPrefix(raw, "git@"):
		rest := strings.TrimPrefix(raw, "git@")
		i := strings.Index(rest, ":")
		if i <= 0 {
			return "", ErrInvalid
		}
		host, path = rest[:i], rest[i+1:]
		if strings.ContainsAny(host, "/@?#") || strings.HasPrefix(path, "/") || strings.ContainsAny(path, "?#") {
			return "", ErrInvalid
		}
	default:
		u, err := url.Parse(raw)
		if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" || u.User != nil ||
			u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") || u.Opaque != "" {
			return "", ErrInvalid
		}
		host, path = u.Host, strings.TrimPrefix(u.Path, "/")
	}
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
	return "https://" + strings.ToLower(host) + "/" + path, nil
}

// Key is the comparison key of a normalized URL: two Repository URLs are the
// same when their keys are equal (ASCII case-insensitive, PLAT-DATA-10).
func Key(normalized string) string { return strings.ToLower(normalized) }

// StoredKey is Key for a stored value, which may predate normalization. A
// stored value that is not an accepted form compares by its lowercased,
// trimmed raw value, so it never equals an accepted URL by accident.
func StoredKey(stored string) string {
	if n, err := Normalize(stored); err == nil {
		return Key(n)
	}
	return "raw:" + strings.ToLower(strings.TrimSpace(stored))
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
