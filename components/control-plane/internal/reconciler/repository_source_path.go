package reconciler

import (
	"path/filepath"
	"strings"

	"sigs.k8s.io/kustomize/kyaml/filesys"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
)

// maxSourcePathBytes is the longest source_path that the API server accepts
// from an import write (data-model.spec.md, PLAT-DATA-11, "Source path").
const maxSourcePathBytes = 1024

// importSubtreeRoot returns the repository-relative directory that an import
// read: `.hypershell` for an import at a verified commit (the import_source
// verified_commit), and the Repository's import_path, `.hypershell` when unset,
// for a legacy import (data-model.spec.md, PLAT-DATA-11, "Source path";
// PLAT-DATA-44, "Import source"). It is the same directory that the subtree read
// selects.
func importSubtreeRoot(repo *pb.Repository, atCommit bool) string {
	if atCommit {
		return defaultImportPath
	}
	importPath := strings.Trim(repo.GetImportPath(), "/")
	if importPath == "" {
		return defaultImportPath
	}
	return importPath
}

// sourcePathFromOrigin computes the source path of one rendered object from its
// kustomize origin annotation (data-model.spec.md, PLAT-DATA-11, "Source path").
// present reports that the object had the annotation; originPath and originRepo
// are its `path` and `repo`. subtreeRoot is the repository-relative directory
// that the import read (importSubtreeRoot), and the origin path is relative to
// it, because the fetched subtree is the kustomize root.
//
// An object from a file of the fetched subtree (a `path` and no `repo`, and the
// path names a file that isFile reports) gets the subtree root joined with that
// path, normalized: `/` is the only separator, and there is no leading `/` and
// no empty, `.`, or `..` segment. isFile receives the normalized path relative
// to the subtree root. Every other object gets an empty source path: one from a
// remote base (a `repo`), one from a plain remote file URL (kustomize then sets
// a `path` such as `https:/example.com/x.yaml` and no `repo`, and the path names
// no file of the subtree), one with no `path` (for example one that a generator
// made), one with no annotation, and one whose normalized path is not inside the
// subtree root. A path that the API server would refuse (longer than 1024
// bytes, or with a `\` or a control character) is also empty, so that a file
// name cannot fail the import of a resource whose content is valid.
func sourcePathFromOrigin(subtreeRoot string, present bool, originPath, originRepo string, isFile func(rel string) bool) string {
	if !present || originRepo != "" || originPath == "" {
		return ""
	}
	rootSegments, ok := normalizedSegments(nil, subtreeRoot)
	if !ok || len(rootSegments) == 0 {
		return ""
	}
	segments, ok := normalizedSegments(append([]string(nil), rootSegments...), originPath)
	if !ok || len(segments) <= len(rootSegments) {
		return ""
	}
	for i, segment := range rootSegments {
		if segments[i] != segment {
			return ""
		}
	}
	joined := strings.Join(segments, "/")
	if !sourcePathAcceptable(joined) {
		return ""
	}
	if isFile == nil || !isFile(strings.Join(segments[len(rootSegments):], "/")) {
		return ""
	}
	return joined
}

// fetchedFile returns the isFile check of sourcePathFromOrigin for a render of
// the kustomize root `root` in fSys: it reports whether rel, relative to the
// root, names a regular file of the fetched subtree (data-model.spec.md,
// PLAT-DATA-11, "Source path").
func fetchedFile(fSys filesys.FileSystem, root string) func(rel string) bool {
	return func(rel string) bool {
		p := filepath.Join(root, filepath.FromSlash(rel))
		return fSys.Exists(p) && !fSys.IsDir(p)
	}
}

// normalizedSegments appends the segments of p to base, resolving each `.` and
// empty segment (dropped) and each `..` segment (removes the last segment). It
// returns false when a `..` segment leaves the repository root.
func normalizedSegments(base []string, p string) ([]string, bool) {
	for _, segment := range strings.Split(p, "/") {
		switch segment {
		case "", ".":
			continue
		case "..":
			if len(base) == 0 {
				return nil, false
			}
			base = base[:len(base)-1]
		default:
			base = append(base, segment)
		}
	}
	return base, true
}

// sourcePathAcceptable reports whether the API server accepts p as the
// source_path of an import write, beyond the segment rules that
// normalizedSegments already holds (data-model.spec.md, PLAT-DATA-11, "Source
// path").
func sourcePathAcceptable(p string) bool {
	if len(p) > maxSourcePathBytes {
		return false
	}
	for i := 0; i < len(p); i++ {
		if c := p[i]; c == '\\' || c < 0x20 || c == 0x7f {
			return false
		}
	}
	return true
}
