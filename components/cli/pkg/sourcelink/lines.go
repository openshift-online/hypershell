package sourcelink

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/openshift-online/hypershell/components/cli/pkg/connection"
	"github.com/openshift-online/hypershell/components/cli/pkg/registrationguidance"
	"github.com/openshift-online/hypershell/components/cli/pkg/urls"
)

// noFileText ends the Source line of a resource whose source_path is empty
// (CLI-EXT-07).
const noFileText = "(no file of the repository declares this resource, for example a remote base or a generator)"

// RepositoryReader reads the Repository with the ID and returns the HTTP
// status and body of the response.
type RepositoryReader func(id string) (status int, body []byte, err error)

// ConnectionReader reads a Repository with one GET of the Repository.
func ConnectionReader(conn *connection.Connection) RepositoryReader {
	return func(id string) (int, []byte, error) {
		resp, err := conn.Get(urls.RepositoryPath(url.PathEscape(id)), nil)
		if err != nil {
			return 0, nil, err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return 0, nil, fmt.Errorf("can't read response: %w", err)
		}
		return resp.StatusCode, body, nil
	}
}

// WriteForConnection writes the source lines of the resource in body to w
// (CLI-EXT-07), reading its Repository over conn. It changes neither standard
// output nor the exit status of the get.
func WriteForConnection(w io.Writer, conn *connection.Connection, body []byte) {
	Write(w, ConnectionReader(conn), body)
}

// Write writes the source lines of the resource in body to w (CLI-EXT-07):
// nothing for a resource with an empty repository_id, which sends no
// Repository request; nothing when the read of the Repository returns 403 or
// 404 (PLAT-DATA-41); one line that says the source could not be read for any
// other failure; and otherwise the Source, View, and Edit lines.
func Write(w io.Writer, read RepositoryReader, body []byte) {
	var resource struct {
		RepositoryID    *string `json:"repository_id"`
		SourceCommitSHA *string `json:"source_commit_sha"`
		SourcePath      *string `json:"source_path"`
	}
	if err := json.Unmarshal(body, &resource); err != nil {
		cannotRead(w, fmt.Errorf("can't parse the resource: %w", err))
		return
	}
	id := deref(resource.RepositoryID)
	if id == "" {
		return
	}
	status, repoBody, err := read(id)
	if err != nil {
		cannotRead(w, err)
		return
	}
	switch status {
	case http.StatusOK:
	case http.StatusForbidden, http.StatusNotFound:
		// The caller cannot read the registration: no line and no field of
		// the Repository.
		return
	default:
		cannotRead(w, apiError(status, repoBody))
		return
	}
	var repo Repository
	if err := json.Unmarshal(repoBody, &repo); err != nil {
		cannotRead(w, fmt.Errorf("can't parse the repository: %w", err))
		return
	}
	_, _ = io.WriteString(w, Lines(repo, Source{Path: deref(resource.SourcePath), CommitSHA: deref(resource.SourceCommitSHA)}))
}

// Lines is the text of the source lines of CLI-EXT-07 for a resource whose
// Repository the caller can read. It is empty when the rule cannot name the
// repository.
func Lines(repo Repository, src Source) string {
	links := Build(repo, src)
	if links.Repo == "" {
		return ""
	}
	var b strings.Builder
	path := src.Path
	if path == "" {
		path = links.ImportRoot + "/"
	}
	b.WriteString("Source: " + links.Repo + "/" + registrationguidance.Plain(path))
	if ref := displayRef(repo, src); ref != "" {
		b.WriteString(" @ " + registrationguidance.Plain(ref))
	}
	if src.Path == "" {
		b.WriteString(" " + noFileText)
	}
	b.WriteByte('\n')
	view := links.View
	if src.Path == "" {
		view = links.ImportRootView
	}
	if view != "" {
		b.WriteString("View: " + view + "\n")
	}
	if links.Edit != "" {
		b.WriteString("Edit: " + links.Edit + "\n")
	}
	return b.String()
}

// displayRef is <ref> of the Source line: the first 7 characters of
// source_commit_sha, or forge_default_branch when it is empty.
func displayRef(repo Repository, src Source) string {
	if src.CommitSHA == "" {
		return repo.ForgeDefaultBranch
	}
	r := []rune(src.CommitSHA)
	if len(r) > 7 {
		r = r[:7]
	}
	return string(r)
}

func cannotRead(w io.Writer, err error) {
	_, _ = fmt.Fprintf(w, "The source of the resource could not be read: %s\n", registrationguidance.Plain(err.Error()))
}

// apiError is the status and the reason of an API error response.
func apiError(status int, body []byte) error {
	var problem struct {
		Reason string `json:"reason"`
	}
	if json.Unmarshal(body, &problem) == nil && problem.Reason != "" {
		return fmt.Errorf("can't read the repository: API returned %d: %s", status, problem.Reason)
	}
	return fmt.Errorf("can't read the repository: API returned %d", status)
}

func deref(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}
