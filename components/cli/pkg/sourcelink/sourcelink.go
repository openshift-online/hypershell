// Package sourcelink builds the links to the declaration of an imported
// resource (specs/platform/data-model.spec.md, PLAT-DATA-11 "Source links") and
// writes the source lines of hsctl get (specs/platform/hsctl-extension-commands.spec.md,
// CLI-EXT-07). The links come only from the REST representation of the
// Repository and the source_path and source_commit_sha of the resource; no
// host, path, or ref comes from any other value.
package sourcelink

import (
	"net/url"
	"strings"

	"github.com/openshift-online/hypershell/components/cli/pkg/registrationguidance"
	"github.com/openshift-online/hypershell/components/cli/pkg/repourl"
)

// The Repository providers that the rule gives links for.
const (
	ProviderGitHub  = "github"
	ProviderForgejo = "forgejo"
)

// githubHost is the only accepted host of a github Repository (PLAT-DATA-37,
// "Accepted host").
const githubHost = "github.com"

// DefaultImportRoot is the subtree that an import at a verified commit reads
// (PLAT-DATA-44, "Import source").
const DefaultImportRoot = ".hypershell"

// Repository holds the fields of the REST representation of a Repository that
// the rule reads (PLAT-DATA-10).
type Repository struct {
	Provider           string `json:"provider"`
	URL                string `json:"url"`
	ForgeFullName      string `json:"forge_full_name"`
	ForgeDefaultBranch string `json:"forge_default_branch"`
	ImportSource       string `json:"import_source"`
	ImportPath         string `json:"import_path"`
}

// Source is the source of an imported resource: its source_path and
// source_commit_sha (PLAT-DATA-11, "Source path" and "Source commit").
type Source struct {
	Path      string
	CommitSHA string
}

// Links are the result of the rule for one resource. A link that the rule
// does not give is empty.
type Links struct {
	// Repo is <repo> of "Repository base", for example
	// openshift-online/hypershell; empty when the rule cannot name the
	// repository, and then every link is empty too.
	Repo string
	// ImportRoot is the import root of "Import root", for example .hypershell.
	ImportRoot string
	// View is the link to view the file at the view ref.
	View string
	// Edit is the link to edit the file on forge_default_branch.
	Edit string
	// ImportRootView is the link to view the import root at the view ref, for
	// a resource whose source_path is empty.
	ImportRootView string
}

// Build applies the rule of PLAT-DATA-11, "Source links".
func Build(repo Repository, src Source) Links {
	name := repoName(repo)
	if name == "" {
		return Links{}
	}
	links := Links{Repo: name, ImportRoot: importRoot(repo)}
	base, ok := baseURL(repo, name)
	if !ok {
		return links
	}

	commit := ""
	if isCommitSHA(src.CommitSHA) {
		commit = src.CommitSHA
	}
	branch := repo.ForgeDefaultBranch
	if !safePath(branch) {
		branch = ""
	}
	// view is the view link of target, with githubKind blob for a file and
	// tree for a directory; forgejo uses one form for both.
	view := func(githubKind, target string) string {
		switch {
		case commit == "" && branch == "":
			return ""
		case repo.Provider == ProviderForgejo && commit != "":
			return base + "/src/commit/" + p(commit) + suffix(target)
		case repo.Provider == ProviderForgejo:
			return base + "/src/branch/" + p(branch) + suffix(target)
		case commit != "":
			return base + "/" + githubKind + "/" + p(commit) + suffix(target)
		default:
			return base + "/" + githubKind + "/" + p(branch) + suffix(target)
		}
	}

	if src.Path != "" {
		if !safePath(src.Path) {
			return links
		}
		links.View = view("blob", src.Path)
		if branch != "" {
			edit := "/edit/"
			if repo.Provider == ProviderForgejo {
				edit = "/_edit/"
			}
			links.Edit = base + edit + p(branch) + suffix(src.Path)
		}
		return links
	}
	if safePath(links.ImportRoot) {
		links.ImportRootView = view("tree", links.ImportRoot)
	}
	return links
}

// safePath reports whether v can name a link target or ref (PLAT-DATA-11,
// "Source links", "Segments"): not empty, no empty, '.', or '..' segment, and
// no '\'.
func safePath(v string) bool {
	if v == "" || strings.Contains(v, "\\") {
		return false
	}
	for _, segment := range strings.Split(v, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

// p is Path of PLAT-DATA-45, "Encoding".
func p(v string) string { return registrationguidance.Path(v) }

// suffix is "/" and the encoded path, or nothing for an empty path.
func suffix(v string) string {
	if v == "" {
		return ""
	}
	return "/" + p(v)
}

// repoName is <repo> of "Repository base": forge_full_name when it is set, and
// otherwise the repository path of the normalized url, with exactly two
// segments as PLAT-DATA-40 requires of forge_full_name.
func repoName(repo Repository) string {
	name := repo.ForgeFullName
	if name == "" {
		normalized, err := repourl.Normalize(repo.URL)
		if err != nil {
			return ""
		}
		name = repourl.Path(normalized)
	}
	owner, rest, ok := strings.Cut(name, "/")
	if !ok || !isNameSegment(owner) || !isNameSegment(rest) {
		return ""
	}
	return name
}

// isNameSegment is a part of forge_full_name (PLAT-DATA-40): 1 to 100 ASCII
// letters, digits, '-', '_', and '.', and neither '.' nor '..'.
func isNameSegment(s string) bool {
	if s == "" || len(s) > 100 || s == "." || s == ".." {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		allowed := c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.'
		if !allowed {
			return false
		}
	}
	return true
}

// baseURL is the base of "Repository base" for the github and forgejo
// providers. It reports false for any other provider, or when url is not an
// https URL of an accepted host.
func baseURL(repo Repository, name string) (string, bool) {
	normalized, err := repourl.Normalize(repo.URL)
	if err != nil {
		return "", false
	}
	u, err := url.Parse(normalized)
	if err != nil || u.Scheme != "https" || !isHost(u.Host) {
		return "", false
	}
	switch repo.Provider {
	case ProviderGitHub:
		if u.Host != githubHost {
			return "", false
		}
		return "https://" + githubHost + "/" + p(name), true
	case ProviderForgejo:
		return "https://" + u.Host + "/" + p(name), true
	}
	return "", false
}

// isHost accepts a lowercase host name with an optional port: ASCII letters,
// digits, '.', '-', and ':'.
func isHost(h string) bool {
	if h == "" {
		return false
	}
	for i := 0; i < len(h); i++ {
		c := h[i]
		allowed := c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == ':'
		if !allowed {
			return false
		}
	}
	return true
}

// importRoot is "Import root": import_path for the import_source legacy, and
// otherwise .hypershell, without a leading or trailing '/', and .hypershell
// when that is empty. It is the subtree that the import reads (CTRL-CORE-06).
func importRoot(repo Repository) string {
	if repo.ImportSource != "legacy" {
		return DefaultImportRoot
	}
	if root := strings.Trim(repo.ImportPath, "/"); root != "" {
		return root
	}
	return DefaultImportRoot
}

// isCommitSHA reports whether v is 40 hexadecimal characters.
func isCommitSHA(v string) bool {
	if len(v) != 40 {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		isHex := c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
		if !isHex {
			return false
		}
	}
	return true
}
