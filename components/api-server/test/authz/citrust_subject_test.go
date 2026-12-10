package authz_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/hypershell/components/api-server/test"
)

// createCIProviderRaw registers a CIProvider of the given forge over REST and
// returns its id.
func createCIProviderRaw(t *testing.T, env *conformanceEnv, forge string) string {
	t.Helper()
	body := fmt.Sprintf(`{"forge":%q,"issuer":"https://issuer.example/subject-%s","jwks_url":"https://example.com/jwks","audience":"hypershell","name":"cip-subject-%s"}`,
		forge, short(), short())
	status, resp := env.do(t, http.MethodPost, "ci_providers", body)
	Expect(status).To(Equal(http.StatusCreated), "create %s ci_provider: %s", forge, resp)
	var created struct {
		ID string `json:"id"`
	}
	Expect(json.Unmarshal([]byte(resp), &created)).To(Succeed())
	return created.ID
}

// countCITrustsNamed returns how many live CITrusts carry name.
func countCITrustsNamed(t *testing.T, env *conformanceEnv, name string) int {
	t.Helper()
	status, resp := env.do(t, http.MethodGet, "ci_trusts?search="+url.QueryEscape("name = '"+name+"'"), "")
	Expect(status).To(Equal(http.StatusOK), "find ci_trust by name: %s", resp)
	var list struct {
		Items []json.RawMessage `json:"items"`
	}
	Expect(json.Unmarshal([]byte(resp), &list)).To(Succeed())
	return len(list.Items)
}

// Verifies: PLAT-DATA-25.05
func TestCITrustSubjectKeyOfAnotherForgeRejected(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	env := newConformanceEnv(t, h, client)
	gitlabID := createCIProviderRaw(t, env, "gitlab")

	name := "cit-gitlab-wf-" + short()
	status, resp := env.do(t, http.MethodPost, "ci_trusts", fmt.Sprintf(
		`{"name":%q,"ci_provider_id":%q,"gateway_id":%q,"role":"developer","subject":{"project_path":"grp/proj","workflow_ref":"grp/proj/.github/workflows/ci.yml@refs/heads/main"}}`,
		name, gitlabID, env.gatewayID))
	Expect(status).To(Equal(http.StatusBadRequest), "gitlab subject with workflow_ref: %s", resp)
	Expect(resp).To(ContainSubstring("workflow_ref"))
	Expect(countCITrustsNamed(t, env, name)).To(BeZero(), "a rejected create must create nothing")

	name = "cit-github-norepo-" + short()
	status, resp = env.do(t, http.MethodPost, "ci_trusts", fmt.Sprintf(
		`{"name":%q,"ci_provider_id":%q,"gateway_id":%q,"role":"developer","subject":{"ref":"refs/heads/main"}}`,
		name, env.ciProviderID, env.gatewayID))
	Expect(status).To(Equal(http.StatusBadRequest), "github subject without repository: %s", resp)
	Expect(resp).To(ContainSubstring("repository"))
	Expect(countCITrustsNamed(t, env, name)).To(BeZero(), "a rejected create must create nothing")
}

// Verifies: PLAT-DATA-25.04
func TestCITrustStoresWorkflowRefAndRefProtected(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	env := newConformanceEnv(t, h, client)

	const wf = "openshift-online/hypershell/.github/workflows/fullsend.yml@refs/heads/main"
	name := "cit-github-tight-" + short()
	status, resp := env.do(t, http.MethodPost, "ci_trusts", fmt.Sprintf(
		`{"name":%q,"ci_provider_id":%q,"gateway_id":%q,"role":"developer","subject":{"repository":"openshift-online/hypershell","workflow_ref":%q,"ref_protected":true}}`,
		name, env.ciProviderID, env.gatewayID, wf))
	Expect(status).To(Equal(http.StatusCreated), "create tight github trust: %s", resp)

	var created struct {
		ID      string `json:"id"`
		Subject struct {
			WorkflowRef  *string `json:"workflow_ref"`
			RefProtected *bool   `json:"ref_protected"`
		} `json:"subject"`
	}
	Expect(json.Unmarshal([]byte(resp), &created)).To(Succeed())
	status, resp = env.do(t, http.MethodGet, "ci_trusts/"+created.ID, "")
	Expect(status).To(Equal(http.StatusOK), "get trust: %s", resp)
	Expect(json.Unmarshal([]byte(resp), &created)).To(Succeed())
	Expect(created.Subject.WorkflowRef).NotTo(BeNil())
	Expect(*created.Subject.WorkflowRef).To(Equal(wf))
	Expect(created.Subject.RefProtected).NotTo(BeNil())
	Expect(*created.Subject.RefProtected).To(BeTrue())

	// A PATCH that sets a key the github forge does not list is rejected and the
	// stored trust is unchanged.
	status, resp = env.do(t, http.MethodPatch, "ci_trusts/"+created.ID, `{"subject_project_path":"grp/proj"}`)
	Expect(status).To(Equal(http.StatusBadRequest), "patch adding project_path to a github trust: %s", resp)
	status, resp = env.do(t, http.MethodGet, "ci_trusts/"+created.ID, "")
	Expect(status).To(Equal(http.StatusOK))
	Expect(resp).NotTo(ContainSubstring("grp/proj"), "a rejected patch must change nothing")
}
