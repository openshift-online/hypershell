package authz_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/pkg/extsearch"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/test"
)

// listNames issues an ext list and returns the status, body, and item names.
func listNames(t *testing.T, env *conformanceEnv, kind string, query url.Values) (int, string, []string) {
	t.Helper()
	status, body := env.do(t, http.MethodGet, kind+"?"+query.Encode(), "")
	var page struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	var names []string
	if status == http.StatusOK {
		Expect(json.Unmarshal([]byte(body), &page)).To(Succeed(), "decode %s list: %s", kind, body)
		for _, it := range page.Items {
			names = append(names, it.Name)
		}
	}
	return status, body, names
}

// errorForm decodes an error body and returns it without the per-request
// operation_id and with field replaced by a placeholder, so two refusals can be
// compared for the same status and message form.
func errorForm(t *testing.T, body, field string) map[string]interface{} {
	t.Helper()
	var out map[string]interface{}
	Expect(json.Unmarshal([]byte(strings.ReplaceAll(body, field, "FIELD")), &out)).To(Succeed(), "decode error body: %s", body)
	delete(out, "operation_id")
	return out
}

// TestExtKindsSearchFieldsConformance is scenario SDLC-CONF-13.09 over HTTP: for
// every ext Kind, taken with its columns from the plugin registrations and the
// models, every column that the representation does not return (always
// including deleted_at) is refused in search and orderBy with a 400 that names
// the field and the parameter and never reaches the database, and every
// searchable field is accepted in both (STD-API-04).
// Verifies: SDLC-CONF-13.09
func TestExtKindsSearchFieldsConformance(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	env := newConformanceEnv(t, h, client)

	registered := map[string]bool{}
	for _, k := range extsearch.Kinds() {
		k := k
		registered[k.Path()] = true
		t.Run(k.Path(), func(t *testing.T) {
			RegisterTestingT(t)
			fields := map[string]bool{}
			for _, f := range k.Fields() {
				fields[f] = true
			}
			Expect(fields).NotTo(HaveKey("deleted_at"), "deleted_at must not be searchable on %s", k.Path())
			for _, col := range k.Columns() {
				if fields[col] {
					continue
				}
				for _, ident := range []string{col, strings.ToUpper(col), k.Table() + "." + col} {
					status, body := env.do(t, http.MethodGet, k.Path()+"?search="+url.QueryEscape(ident+" is not null"), "")
					Expect(status).To(Equal(http.StatusBadRequest), "%s search on hidden %s: %s", k.Path(), ident, body)
					Expect(body).To(ContainSubstring("unknown search field(s): "+ident), "%s: %s", k.Path(), body)
					Expect(body).NotTo(ContainSubstring("25P02"), "%s: %s", k.Path(), body)

					status, body = env.do(t, http.MethodGet, k.Path()+"?orderBy="+url.QueryEscape(ident+" asc"), "")
					Expect(status).To(Equal(http.StatusBadRequest), "%s orderBy on hidden %s: %s", k.Path(), ident, body)
					Expect(body).To(ContainSubstring("unknown orderBy field(s): "+ident), "%s: %s", k.Path(), body)
				}
			}
			for _, col := range k.Fields() {
				status, body := env.do(t, http.MethodGet, k.Path()+"?search="+url.QueryEscape(col+" is not null"), "")
				Expect(status).To(Equal(http.StatusOK), "%s search on searchable %s: %s", k.Path(), col, body)
				status, body = env.do(t, http.MethodGet, k.Path()+"?orderBy="+url.QueryEscape(col+" desc"), "")
				Expect(status).To(Equal(http.StatusOK), "%s orderBy on searchable %s: %s", k.Path(), col, body)
			}
		})
	}
	for _, kind := range rbac.ExtKinds() {
		Expect(registered).To(HaveKey(kind), "ext Kind %s has no searchable-field registration", kind)
	}
}

// TestAgentRuntimeSearchFields covers STD-API-04.01 through 04.04 on the column
// that the specification names, AgentRuntime.status_message.
// Verifies: STD-API-04.01, STD-API-04.02, STD-API-04.03, STD-API-04.04
func TestAgentRuntimeSearchFields(t *testing.T) {
	RegisterTestingT(t)
	h, client := test.RegisterIntegration(t)
	env := newConformanceEnv(t, h, client)
	ar := createAgentRuntime(t, client, env.owner, env.gatewayID)
	second := createAgentRuntime(t, client, env.owner, env.gatewayID)

	// 04.01: refused before a query, in the same form as a name that is not a column.
	hiddenStatus, hiddenBody := env.do(t, http.MethodGet, "agent_runtimes?search="+url.QueryEscape("status_message like '%x%'"), "")
	unknownStatus, unknownBody := env.do(t, http.MethodGet, "agent_runtimes?search="+url.QueryEscape("no_such_column like '%x%'"), "")
	Expect(hiddenStatus).To(Equal(http.StatusBadRequest), hiddenBody)
	Expect(hiddenBody).To(ContainSubstring("unknown search field(s): status_message"))
	Expect(hiddenBody).NotTo(ContainSubstring("25P02"))
	Expect(unknownStatus).To(Equal(hiddenStatus))
	Expect(errorForm(t, hiddenBody, "status_message")).To(Equal(errorForm(t, unknownBody, "no_such_column")),
		"a hidden column must get the same response form as a name that is not a column")

	// 04.02: case-insensitive.
	status, body := env.do(t, http.MethodGet, "agent_runtimes?search="+url.QueryEscape("STATUS_MESSAGE like '%x%'"), "")
	Expect(status).To(Equal(http.StatusBadRequest), body)
	Expect(body).To(ContainSubstring("unknown search field(s): STATUS_MESSAGE"))
	quoted := "'" + ar.GetName() + "'"
	upperStatus, upperBody, upperNames := listNames(t, env, "agent_runtimes", url.Values{"search": {"NAME = " + quoted}})
	lowerStatus, lowerBody, lowerNames := listNames(t, env, "agent_runtimes", url.Values{"search": {"name = " + quoted}})
	Expect(upperStatus).To(Equal(http.StatusOK), upperBody)
	Expect(lowerStatus).To(Equal(http.StatusOK), lowerBody)
	Expect(upperNames).To(Equal(lowerNames))
	Expect(lowerNames).To(Equal([]string{ar.GetName()}))

	// 04.03: the column part of a qualified identifier is checked.
	for _, search := range []string{"agent_runtimes.status_message like '%x%'", "AGENT_RUNTIMES.STATUS_MESSAGE like '%x%'"} {
		status, body = env.do(t, http.MethodGet, "agent_runtimes?search="+url.QueryEscape(search), "")
		Expect(status).To(Equal(http.StatusBadRequest), body)
		Expect(body).To(ContainSubstring("unknown search field(s)"))
		Expect(strings.ToLower(body)).To(ContainSubstring("agent_runtimes.status_message"))
	}
	status, body = env.do(t, http.MethodGet, "agent_runtimes?search="+url.QueryEscape("gateways.name = 'x'"), "")
	Expect(status).To(Equal(http.StatusBadRequest), body)
	Expect(body).To(ContainSubstring("unknown search field(s): gateways.name"))
	status, body, names := listNames(t, env, "agent_runtimes", url.Values{"search": {"agent_runtimes.name = " + quoted}})
	Expect(status).To(Equal(http.StatusOK), body)
	Expect(names).To(Equal([]string{ar.GetName()}))

	// 04.04: orderBy accepts only searchable fields.
	for _, orderBy := range []string{"status_message asc", "STATUS_MESSAGE desc"} {
		status, body = env.do(t, http.MethodGet, "agent_runtimes?orderBy="+url.QueryEscape(orderBy), "")
		Expect(status).To(Equal(http.StatusBadRequest), body)
		Expect(body).To(ContainSubstring("unknown orderBy field(s): " + strings.Fields(orderBy)[0]))
	}
	status, body, names = listNames(t, env, "agent_runtimes", url.Values{
		"search":  {"name in (" + quoted + ", '" + second.GetName() + "')"},
		"orderBy": {"name asc"},
	})
	Expect(status).To(Equal(http.StatusOK), body)
	Expect(names).To(HaveLen(2))
	Expect(names[0] < names[1]).To(BeTrue(), "items should be ordered by name: %v", names)
}

// TestCITrustNestedFieldSearch is scenario STD-API-04.05: a column that the
// representation returns as a nested field (subject.repository) is searchable.
// Verifies: STD-API-04.05
func TestCITrustNestedFieldSearch(t *testing.T) {
	RegisterTestingT(t)
	h, client := test.RegisterIntegration(t)
	env := newConformanceEnv(t, h, client)

	repo := "org/repo-" + short()
	name := "cit-" + short()
	req := openapi.NewCITrust(env.ciProviderID, env.gatewayID, openapi.CITrustAllOfSubject{Repository: openapi.PtrString(repo)}, "developer")
	req.Name = openapi.PtrString(name)
	_, _, err := client.DefaultAPI.CreateCITrust(env.owner.rest).CITrust(*req).Execute()
	Expect(err).NotTo(HaveOccurred(), "create ci_trust: %s", test.APIErrorReason(err))

	status, body, names := listNames(t, env, "ci_trusts", url.Values{"search": {"subject_repository = '" + repo + "'"}})
	Expect(status).To(Equal(http.StatusOK), body)
	Expect(names).To(ContainElement(name))
}

// TestExtKindsClientSearchesAccepted is scenario STD-API-04.06: the searches
// that shipped clients send today stay accepted. hsctl apply and secret-source
// upload send search=name = '<name>' for every ext Kind; hsctl list passes a
// user's --order-by through, name being the common case; the web console
// platform policies list sends orderBy=name asc; the web console BFF sends
// search=subject = '<subject>' on workspace_memberships.
// Verifies: STD-API-04.06
func TestExtKindsClientSearchesAccepted(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	env := newConformanceEnv(t, h, client)

	for _, kind := range rbac.ExtKinds() {
		kind := kind
		t.Run(kind, func(t *testing.T) {
			RegisterTestingT(t)
			for _, q := range []url.Values{
				{"search": {"name = 'o''brien-" + short() + "'"}},
				{"orderBy": {"name"}},
				{"orderBy": {"name asc"}},
			} {
				status, body := env.do(t, http.MethodGet, kind+"?"+q.Encode(), "")
				Expect(status).To(Equal(http.StatusOK), "%s %v: %s", kind, q, body)
			}
		})
	}
	RegisterTestingT(t)
	status, body := env.do(t, http.MethodGet, "workspace_memberships?"+url.Values{"search": {"subject = 'alice'"}}.Encode(), "")
	Expect(status).To(Equal(http.StatusOK), "BFF membership search: %s", body)
}
