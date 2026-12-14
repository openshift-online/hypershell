package roles_test

import (
	"net/http"
	"slices"
	"testing"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/test"
)

// TestRoleListRejectsNonColumnOrderBy covers the shared list path through the
// authz-exempt GET /roles route: an orderBy that is not a column of the Kind
// is a 400 before SQL (rh-trex-ai checks it against the model's columns), and
// the response never carries database text.
func TestRoleListRejectsNonColumnOrderBy(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())

	payloads := []string{
		"CAST((SELECT\tname\tFROM\troles\tLIMIT\t1)\tAS\tint)",
		"(select name from roles limit 1)",
		"id,(SELECT\tCASE\tWHEN\t1=1\tTHEN\tpg_sleep(0)\tEND)",
		"roles.name;select 1",
		"users.username",
		"not_a_column",
	}
	for _, payload := range payloads {
		t.Run(payload, func(t *testing.T) {
			RegisterTestingT(t)
			_, resp, err := client.DefaultAPI.ListRoles(ctx).OrderBy(payload).Execute()
			Expect(err).To(HaveOccurred())
			Expect(resp).NotTo(BeNil())
			Expect(resp.StatusCode).To(Equal(http.StatusBadRequest))
			var body string
			if apiErr, ok := err.(*openapi.GenericOpenAPIError); ok {
				body = string(apiErr.Body())
			}
			Expect(body).NotTo(ContainSubstring("gateway:"))
			Expect(body).NotTo(ContainSubstring("SQLSTATE"))
			Expect(body).NotTo(ContainSubstring("invalid input syntax"))
		})
	}
}

func TestRoleListAcceptsColumnOrderBy(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())

	names := func(orderBy string) []string {
		list, resp, err := client.DefaultAPI.ListRoles(ctx).OrderBy(orderBy).Execute()
		Expect(err).NotTo(HaveOccurred())
		Expect(resp.StatusCode).To(Equal(http.StatusOK))
		out := make([]string, 0, len(list.Items))
		for _, r := range list.Items {
			out = append(out, r.Name)
		}
		return out
	}
	asc := names("name")
	desc := names(" name  desc ,id")
	Expect(len(asc)).To(BeNumerically(">=", 3))
	reversed := append([]string(nil), asc...)
	slices.Reverse(reversed)
	Expect(desc).To(Equal(reversed))

	// Field and direction are case-insensitive, and any whitespace separates
	// them; the term is still only ever a column name.
	for _, orderBy := range []string{"NAME desc", "name DESC", "name\tdesc"} {
		Expect(names(orderBy)).To(Equal(reversed), "orderBy %q", orderBy)
	}

	_, resp, err := client.DefaultAPI.ListRoles(ctx).OrderBy("roles.created_at asc").Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(http.StatusOK))
}
