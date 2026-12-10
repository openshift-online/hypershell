package ciTrusts

import (
	"encoding/json"
	"testing"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
)

// Verifies: PLAT-DATA-25.07
func TestPresentCITrustSubjectIDsAreReadOnly(t *testing.T) {
	trust := &CITrust{Role: "operator", SubjectIDs: cisubject.IDs{RepositoryID: "123", RepositoryOwnerID: "456"}}
	out := PresentCITrust(trust)
	if out.SubjectIds == nil || out.SubjectIds.GetRepositoryId() != "123" || out.SubjectIds.GetRepositoryOwnerId() != "456" {
		t.Fatalf("subject_ids = %+v, want repository_id 123 and repository_owner_id 456", out.SubjectIds)
	}
	if out.SubjectIds.HasProjectId() || out.SubjectIds.HasNamespaceId() {
		t.Fatalf("subject_ids carries GitLab IDs for a GitHub trust: %+v", out.SubjectIds)
	}
	body, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	ids, ok := decoded["subject_ids"].(map[string]any)
	if !ok || ids["repository_id"] != "123" || len(ids) != 2 {
		t.Fatalf("subject_ids JSON = %v", decoded["subject_ids"])
	}

	if PresentCITrust(&CITrust{Role: "operator"}).SubjectIds != nil {
		t.Fatal("a trust without resolved IDs presents subject_ids")
	}

	in := openapi.CITrust{SubjectIds: &openapi.CITrustAllOfSubjectIds{RepositoryId: strPtr("999")}}
	if got := ConvertCITrust(in).SubjectIDs; !got.IsZero() {
		t.Fatalf("ConvertCITrust accepted client subject_ids: %+v", got)
	}
}
