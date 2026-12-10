package test

import (
	"context"
	"hash/fnv"
	"strconv"
	"strings"

	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
	"github.com/openshift-online/hypershell/components/api-server/pkg/forgeid"
)

// FakeForgeResolver is the forge identity resolver of the integration test
// environment, so no test calls a real forge (PLAT-DATA-25). It derives
// stable IDs from the lowercased repository or project path; a forgejo
// matcher gets none. A test that needs a refusal or an outage installs its own
// resolver with forgeid.SetDefault.
type FakeForgeResolver struct{}

func (FakeForgeResolver) Resolve(_ context.Context, forge, _ string, s cisubject.Subject) (cisubject.IDs, error) {
	id := func(prefix, name string) string {
		h := fnv.New32a()
		_, _ = h.Write([]byte(prefix + strings.ToLower(name)))
		return strconv.FormatUint(uint64(h.Sum32())+1, 10)
	}
	switch strings.ToLower(forge) {
	case cisubject.ForgeGitHub:
		if s.Repository == nil {
			return cisubject.IDs{}, &forgeid.NotFoundError{Key: "subject.repository", Detail: "is required"}
		}
		owner, _, _ := strings.Cut(*s.Repository, "/")
		return cisubject.IDs{RepositoryID: id("repo:", *s.Repository), RepositoryOwnerID: id("owner:", owner)}, nil
	case cisubject.ForgeGitLab:
		if s.ProjectPath == nil {
			return cisubject.IDs{}, &forgeid.NotFoundError{Key: "subject.project_path", Detail: "is required"}
		}
		ns := *s.ProjectPath
		if i := strings.LastIndex(ns, "/"); i >= 0 {
			ns = ns[:i]
		}
		return cisubject.IDs{ProjectID: id("project:", *s.ProjectPath), NamespaceID: id("namespace:", ns)}, nil
	}
	return cisubject.IDs{}, nil
}
