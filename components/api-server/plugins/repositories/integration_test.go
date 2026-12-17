package repositories_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"

	// Register the sibling ext plugins' routes + migrations in this test binary:
	// the scenario creates a SecretSource (FK target) and AgentRuntimes, and the
	// Repository delete-guard queries the agent_runtimes table.
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/agentRuntimes"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/secretSources"
)

// TestRepositoryCreateAndSelectorContract exercises the Repository ext kind and
// the AgentRuntime repository selector through the full HTTP server stack
// (the /api/hypershell/ext prefixed-router path), which the service-level unit
// tests do not cover.
// Verifies: PLAT-DATA-10.01, PLAT-DATA-10.02, PLAT-DATA-10.03, PLAT-DATA-09.02, PLAT-DATA-46.02
func TestRepositoryCreateAndSelectorContract(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	// A SecretSource is the Repository.secret_source_id FK target.
	// agent_runtime_id is required by the SecretSource contract; the path is
	// derived server-side (a client-supplied path is ignored).
	ss, resp, err := client.DefaultAPI.CreateSecretSource(ctx).SecretSource(openapi.SecretSource{
		Name:           "gh-cred",
		AgentRuntimeId: "ar-repositories-test",
		Purpose:        "source_control",
		Backend:        "kubernetes",
	}).Execute()
	Expect(err).NotTo(HaveOccurred(), "create secret source: %v", err)
	Expect(resp.StatusCode).To(Equal(http.StatusCreated))

	// Create a Repository (github provider, existing secret source) -> 201.
	repo, resp, err := client.DefaultAPI.CreateRepository(ctx).Repository(openapi.Repository{
		Name:           "hypershell",
		Url:            "https://github.com/openshift-online/hypershell",
		Provider:       "github",
		SecretSourceId: ss.Id,
	}).Execute()
	Expect(err).NotTo(HaveOccurred(), "create repository: %v", err)
	Expect(resp.StatusCode).To(Equal(http.StatusCreated))
	Expect(*repo.ImportPath).To(Equal(".hypershell"), "import_path should default to .hypershell")
	Expect(repo.GetVerificationState()).To(Equal("Pending"), "a new registration is Pending")

	// A public repository with no secret_source_id -> 201 (anonymous read).
	pubRepo, resp, err := client.DefaultAPI.CreateRepository(ctx).Repository(openapi.Repository{
		Name:     "public-repo",
		Url:      "https://github.com/openshift-online/public",
		Provider: "github",
	}).Execute()
	Expect(err).NotTo(HaveOccurred(), "create public repository: %v", err)
	Expect(resp.StatusCode).To(Equal(http.StatusCreated))
	Expect(pubRepo.SecretSourceId).To(BeNil(), "public repository should carry no secret_source_id")
	Expect(pubRepo.GetVerificationState()).To(Equal("Pending"), "a new registration is Pending")

	// A set-but-nonexistent secret_source_id -> 400.
	_, resp, err = client.DefaultAPI.CreateRepository(ctx).Repository(openapi.Repository{
		Name: "missing-ss", Url: "https://github.com/openshift-online/missing-ss", Provider: "github", SecretSourceId: openapi.PtrString("does-not-exist"),
	}).Execute()
	Expect(err).To(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(http.StatusBadRequest))

	// Unsupported provider -> 400.
	_, resp, err = client.DefaultAPI.CreateRepository(ctx).Repository(openapi.Repository{
		Name: "bad", Url: "https://github.com/openshift-online/bad-provider", Provider: "gitlab", SecretSourceId: ss.Id,
	}).Execute()
	Expect(err).To(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(http.StatusBadRequest))

	// AgentRuntime selector WITHOUT repository_id -> 422.
	_, resp, err = client.DefaultAPI.CreateAgentRuntime(ctx).AgentRuntime(openapi.AgentRuntime{
		Name:      "rev-norepo",
		GatewayId: "g1",
		Selector:  []string{"agent/reviewable"},
	}).Execute()
	Expect(err).To(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(http.StatusUnprocessableEntity))

	// AgentRuntime WITH repository_id + selector -> 201.
	reviewer, resp, err := client.DefaultAPI.CreateAgentRuntime(ctx).AgentRuntime(openapi.AgentRuntime{
		Name:         "reviewer",
		GatewayId:    "g1",
		RepositoryId: repo.Id,
		Selector:     []string{"agent/reviewable", "agent/ready"},
	}).Execute()
	Expect(err).NotTo(HaveOccurred(), "create agent runtime with repository: %v", err)
	Expect(resp.StatusCode).To(Equal(http.StatusCreated))

	// Deleting a Repository still referenced by an AgentRuntime -> 409 whose
	// reason is repository_in_use: and names the AgentRuntime as name (id);
	// nothing changes (PLAT-DATA-46.02).
	resp, err = client.DefaultAPI.DeleteRepository(ctx, *repo.Id).Execute()
	Expect(err).To(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(http.StatusConflict))
	reason := test.APIErrorReason(err)
	Expect(reason).To(HavePrefix("repository_in_use: "))
	Expect(reason).To(ContainSubstring("reviewer (" + *reviewer.Id + ")"))
	_, resp, err = client.DefaultAPI.GetRepository(ctx, *repo.Id).Execute()
	Expect(err).NotTo(HaveOccurred(), "get refused repository: %v", err)
	Expect(resp.StatusCode).To(Equal(http.StatusOK))
	var liveRuntimes int64
	Expect(environments.Environment().Database.SessionFactory.New(context.Background()).
		Raw("SELECT count(*) FROM agent_runtimes WHERE id = ? AND deleted_at IS NULL", *reviewer.Id).
		Scan(&liveRuntimes).Error).To(Succeed())
	Expect(liveRuntimes).To(Equal(int64(1)), "a refused delete changes nothing")
}

// TestRepositoryDeleteRemovesImportedResources exercises PLAT-DATA-46 through
// the full HTTP stack: a get by ID by a caller who may delete the
// registration carries imported_resources with the counts by Kind, the list
// omits it, and a delete removes the imported resource with the registration.
// Verifies: PLAT-DATA-46.01, PLAT-DATA-46.06
func TestRepositoryDeleteRemovesImportedResources(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	owner := "acme-" + strings.ToLower(api.NewID())[:10]
	repo, resp, err := client.DefaultAPI.CreateRepository(ctx).Repository(openapi.Repository{
		Name:     "imported",
		Url:      "https://github.com/" + owner + "/imported",
		Provider: "github",
	}).Execute()
	Expect(err).NotTo(HaveOccurred(), "create repository: %v", err)
	Expect(resp.StatusCode).To(Equal(http.StatusCreated))

	ss, resp, err := client.DefaultAPI.CreateSecretSource(ctx).SecretSource(openapi.SecretSource{
		Name:           "imported-cred",
		AgentRuntimeId: "ar-repositories-import-test",
		Purpose:        "source_control",
		Backend:        "kubernetes",
	}).Execute()
	Expect(err).NotTo(HaveOccurred(), "create secret source: %v", err)
	Expect(resp.StatusCode).To(Equal(http.StatusCreated))

	// Mark the SecretSource as imported from the Repository, as the control
	// plane's import does.
	session := environments.Environment().Database.SessionFactory.New(context.Background())
	Expect(session.Exec("UPDATE secret_sources SET repository_id = ? WHERE id = ?", *repo.Id, *ss.Id).Error).To(Succeed())

	// The registrant of a Pending registration with no owners may delete it,
	// so the get by ID carries what a delete removes.
	got, resp, err := client.DefaultAPI.GetRepository(ctx, *repo.Id).Execute()
	Expect(err).NotTo(HaveOccurred(), "get repository: %v", err)
	Expect(resp.StatusCode).To(Equal(http.StatusOK))
	Expect(got.ImportedResources).NotTo(BeNil(), "get by ID should carry imported_resources")
	Expect(got.ImportedResources.Total).To(Equal(int32(1)))
	Expect(got.ImportedResources.Counts).To(HaveKeyWithValue("SecretSource", int32(1)))
	Expect(got.ImportedResources.DeleteRefusal).To(BeNil())

	// The list never carries imported_resources.
	list, _, err := client.DefaultAPI.ListRepositories(ctx).Size(1000).Execute()
	Expect(err).NotTo(HaveOccurred(), "list repositories: %v", err)
	found := false
	for _, r := range list.Items {
		if r.Id != nil && *r.Id == *repo.Id {
			found = true
			Expect(r.ImportedResources).To(BeNil(), "the list should omit imported_resources")
		}
	}
	Expect(found).To(BeTrue(), "the list should include the repository")

	// A delete removes the imported SecretSource and the registration.
	resp, err = client.DefaultAPI.DeleteRepository(ctx, *repo.Id).Execute()
	Expect(err).NotTo(HaveOccurred(), "delete repository: %v", err)
	Expect(resp.StatusCode).To(Equal(http.StatusNoContent))

	var live int64
	Expect(session.Raw("SELECT count(*) FROM secret_sources WHERE id = ? AND deleted_at IS NULL", *ss.Id).Scan(&live).Error).To(Succeed())
	Expect(live).To(BeZero(), "the imported SecretSource should be removed")
	_, resp, err = client.DefaultAPI.GetRepository(ctx, *repo.Id).Execute()
	Expect(err).To(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(http.StatusNotFound))
}

// TestRepositoryURLNormalizedAndUnique exercises the PLAT-DATA-10 url rules
// through the full HTTP stack: a non-accepted url is a 400 that creates
// nothing, an accepted url is stored normalized, and a second create whose url
// normalizes to the same value is a 409 whose ext API Error reason starts with
// repository_url_conflict: and names the normalized url.
// Verifies: PLAT-DATA-10.05, PLAT-DATA-10.07, PLAT-DATA-10.08, PLAT-DATA-10.09, PLAT-DATA-10.10
func TestRepositoryURLNormalizedAndUnique(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	// A per-run owner keeps this test independent of other records in the
	// shared test database.
	owner := "acme-" + strings.ToLower(api.NewID())[:10]
	countWithOwner := func() int {
		list, _, err := client.DefaultAPI.ListRepositories(ctx).Size(1000).Execute()
		Expect(err).NotTo(HaveOccurred(), "list repositories: %v", err)
		n := 0
		for _, r := range list.Items {
			if strings.Contains(strings.ToLower(r.Url), owner) {
				n++
			}
		}
		return n
	}

	// PLAT-DATA-10.08: other url forms are rejected with 400 and create nothing.
	for _, raw := range []string{
		"http://github.com/" + owner + "/app",
		"ssh://git@github.com/" + owner + "/app.git",
		"https://token@github.com/" + owner + "/app",
		"https://github.com",
		"https://github.com/" + owner,
	} {
		_, resp, err := client.DefaultAPI.CreateRepository(ctx).Repository(openapi.Repository{
			Name: "invalid-url", Url: raw, Provider: "github",
		}).Execute()
		Expect(err).To(HaveOccurred(), "url %q should be rejected", raw)
		Expect(resp.StatusCode).To(Equal(http.StatusBadRequest), "url %q", raw)
		// The 400 never echoes the url, which can carry user information.
		Expect(test.APIErrorReason(err)).NotTo(ContainSubstring("token@"), "url %q", raw)
	}
	Expect(countWithOwner()).To(Equal(0), "a rejected url must create no Repository")

	// PLAT-DATA-10.07: the stored url is normalized.
	created, resp, err := client.DefaultAPI.CreateRepository(ctx).Repository(openapi.Repository{
		Name: "app", Url: "git@GitHub.com:" + owner + "/app.git", Provider: "github",
	}).Execute()
	Expect(err).NotTo(HaveOccurred(), "create repository: %s", test.APIErrorReason(err))
	Expect(resp.StatusCode).To(Equal(http.StatusCreated))
	normalized := "https://github.com/" + owner + "/app"
	Expect(created.Url).To(Equal(normalized))
	got, _, err := client.DefaultAPI.GetRepository(ctx, *created.Id).Execute()
	Expect(err).NotTo(HaveOccurred(), "get repository: %v", err)
	Expect(got.Url).To(Equal(normalized), "the stored url is the normalized form")

	// PLAT-DATA-10.09: while the registration is Pending, another registration
	// of the same repository is created, with its own challenge.
	second, resp, err := client.DefaultAPI.CreateRepository(ctx).Repository(openapi.Repository{
		Name: "app-2", Url: normalized, Provider: "github",
	}).Execute()
	Expect(err).NotTo(HaveOccurred(), "second pending registration: %s", test.APIErrorReason(err))
	Expect(resp.StatusCode).To(Equal(http.StatusCreated))
	Expect(second.GetVerificationState()).To(Equal("Pending"))
	Expect(second.GetChallengeId()).NotTo(Equal(created.GetChallengeId()))
	// R1 is unchanged by the second create.
	r1After, _, err := client.DefaultAPI.GetRepository(ctx, *created.Id).Execute()
	Expect(err).NotTo(HaveOccurred(), "get R1: %v", err)
	Expect(r1After.GetVerificationState()).To(Equal(got.GetVerificationState()))
	Expect(r1After.GetChallengeId()).To(Equal(got.GetChallengeId()))
	Expect(r1After.Url).To(Equal(got.Url))
	Expect(r1After.GetUpdatedAt()).To(BeTemporally("==", got.GetUpdatedAt()))

	// PLAT-DATA-10.05: once a registration is Verified, a case/.git/trailing-slash
	// variant, the scp-like form, and a repeated .git suffix of the same
	// repository all get 409 and create nothing.
	session := environments.Environment().Database.SessionFactory.New(context.Background())
	Expect(session.Exec("UPDATE repositories SET verification_state = 'Verified', verified_at = now() WHERE id = ?", *created.Id).Error).To(Succeed())
	for _, raw := range []string{
		"https://GitHub.com/" + strings.ToUpper(owner) + "/App.git/",
		"git@github.com:" + owner + "/app.git",
		// One trailing .git is removed, giving app.git; its key still
		// equals the key of the stored app.
		"https://github.com/" + owner + "/app.git.git",
		"https://github.com/" + owner + "/app.git.git.git",
	} {
		_, resp, err := client.DefaultAPI.CreateRepository(ctx).Repository(openapi.Repository{
			Name: "dup", Url: raw, Provider: "github",
		}).Execute()
		Expect(err).To(HaveOccurred(), "url %q should conflict", raw)
		Expect(resp.StatusCode).To(Equal(http.StatusConflict), "url %q", raw)
		reason := test.APIErrorReason(err)
		Expect(reason).To(HavePrefix("repository_url_conflict:"), "url %q", raw)
		Expect(strings.ToLower(reason)).To(ContainSubstring(normalized), "reason names the normalized url")
	}
	Expect(countWithOwner()).To(Equal(2), "a conflicting create must not add another Repository")

	// PLAT-DATA-10.10: default_branch is read-only after create.
	branch := "develop"
	_, resp, err = client.DefaultAPI.UpdateRepository(ctx, *created.Id).
		RepositoryPatchRequest(openapi.RepositoryPatchRequest{DefaultBranch: &branch}).Execute()
	Expect(err).To(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(http.StatusBadRequest))
	Expect(test.APIErrorReason(err)).To(HavePrefix("repository_field_read_only:"))
	// R1 is unchanged by the refused PATCH.
	r1Refused, _, err := client.DefaultAPI.GetRepository(ctx, *created.Id).Execute()
	Expect(err).NotTo(HaveOccurred(), "get R1: %v", err)
	Expect(r1Refused.DefaultBranch).To(Equal(got.DefaultBranch))
	Expect(r1Refused.Url).To(Equal(got.Url))
	Expect(r1Refused.GetVerificationState()).To(Equal("Verified"))
}

// A list may not search or sort by the challenge: either would reveal it one
// character at a time to a caller who may not read it (PLAT-DATA-41,
// "Challenge visibility").
// Verifies: PLAT-DATA-41.06
func TestRepositoryListRefusesChallengeSearchAndSort(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	for _, search := range []string{
		"challenge like 'hsrc_a%'", "repositories.challenge = 'x'",
		"CHALLENGE like 'hsrc_a%'", "Challenge like 'hsrc_a%'", "repositories.Challenge = 'x'",
		"REPOSITORIES.CHALLENGE = 'x'", "repositories.`challenge` = 'x'", "[challenge] = 'x'",
		`"challenge" = 'x'`,
	} {
		_, resp, err := client.DefaultAPI.ListRepositories(ctx).Search(search).Execute()
		Expect(err).To(HaveOccurred(), "search %q", search)
		Expect(resp.StatusCode).To(Equal(http.StatusBadRequest), "search %q", search)
	}
	// The upstream orderBy parser lowercases and refuses the challenge too;
	// extsearch.ValidateOrderBy is a second check (unit test in pkg/extsearch).
	for _, orderBy := range []string{"challenge", "CHALLENGE desc", "repositories.Challenge"} {
		_, resp, err := client.DefaultAPI.ListRepositories(ctx).OrderBy(orderBy).Execute()
		Expect(err).To(HaveOccurred(), "orderBy %q", orderBy)
		Expect(resp.StatusCode).To(Equal(http.StatusBadRequest), "orderBy %q", orderBy)
	}
}
