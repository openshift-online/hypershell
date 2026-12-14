// Package repourl checks and normalizes a Repository URL in hsctl as the API
// server does (specs/platform/data-model.spec.md, PLAT-DATA-10 "Accepted URL
// forms" and "Normalized URL"), so that hsctl register repository refuses a
// value that the API server would refuse before it sends a request
// (CLI-RVER-06). The rules are the rules of
// components/api-server/pkg/repourl; the CLI is its own module, so it keeps a
// copy, and repourl_test.go checks the same cases. The API server stays the
// authority: it also applies the host rule of PLAT-DATA-37, which this package
// does not.
package repourl

import (
	"errors"
	"net/url"
	"strings"
)

// ErrInvalid is returned for a URL that is not one of the accepted forms. Its
// text names the accepted forms (CLI-RVER-06).
var ErrInvalid = errors.New("the URL must be an https URL of a repository with an owner and a repository name, " +
	"such as https://github.com/acme/app, or the Git form git@github.com:acme/app.git; " +
	"it must have no user information, query, or fragment")

// Normalize checks raw against the two accepted forms of PLAT-DATA-10 and
// returns its normalized form: the https scheme, a lowercase host, no trailing
// "/", and no trailing ".git". The scp-like form git@<host>:<path> is written
// as https://<host>/<path>. The path keeps its case.
func Normalize(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "git@") {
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
	last := segments[len(segments)-1]
	for strings.HasSuffix(last, ".git") {
		last = strings.TrimSuffix(last, ".git")
	}
	if last == "" || last == "." || last == ".." {
		return "", ErrInvalid
	}
	return "https://" + asciiLower(host) + "/" + path, nil
}

// Path returns the repository path of a normalized URL without the leading
// "/", for example "acme/app" for https://github.com/acme/app (PLAT-DATA-10,
// "Normalized URL").
func Path(normalized string) string {
	rest := strings.TrimPrefix(normalized, "https://")
	i := strings.Index(rest, "/")
	if i < 0 {
		return ""
	}
	return rest[i+1:]
}

// asciiLower lowercases only the ASCII letters A-Z.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}
