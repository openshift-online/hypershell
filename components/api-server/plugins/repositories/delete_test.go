package repositories

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
)

// fakeRemover removes imported resources from a vfDao. It records each
// removal and whether the Repository still existed at that time. failID
// fails the removal of that resource; pendingID leaves that removal pending.
type fakeRemover struct {
	mu        sync.Mutex
	dao       *vfDao
	failID    string
	pendingID string
	removed   []ImportedResource
	repoAlive []bool
}

func (r *fakeRemover) Remove(_ context.Context, repositoryID string, res ImportedResource) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if res.ID == r.failID {
		return errors.New("keycloak is not available: dial tcp 10.0.0.1:443")
	}
	if res.ID == r.pendingID {
		return errRemovalPending
	}
	r.removed = append(r.removed, res)
	r.repoAlive = append(r.repoAlive, r.dao.stored(repositoryID) != nil)
	r.dao.mu.Lock()
	defer r.dao.mu.Unlock()
	kept := r.dao.imported[repositoryID][:0]
	for _, other := range r.dao.imported[repositoryID] {
		if other.ID != res.ID {
			kept = append(kept, other)
		}
	}
	r.dao.imported[repositoryID] = kept
	return nil
}

func (r *fakeRemover) calls() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.removed)
}

// newDeleteFixture is newVFFixture with a fakeRemover and empty impact maps.
func newDeleteFixture(owners ownerChecker) (*vfFixture, *fakeRemover) {
	f := newVFFixture(owners)
	f.dao.runtimes = map[string][]NamedResource{}
	f.dao.imported = map[string][]ImportedResource{}
	f.dao.soleOwners = map[string][]SoleOwnerAccount{}
	f.dao.registeredTrusts = map[string]int64{}
	remover := &fakeRemover{dao: f.dao}
	svc := newRepositoryService(f.dao, f.events, owners, remover)
	f.svc = svc
	f.handler = NewRepositoryHandler(svc, vfGeneric{dao: f.dao}, &accessResolver{bindings: vfStandardLookup()})
	return f, remover
}

func (f *vfFixture) importInto(id string, resources ...ImportedResource) {
	f.dao.mu.Lock()
	defer f.dao.mu.Unlock()
	f.dao.imported[id] = append(f.dao.imported[id], resources...)
}

// importedOf decodes imported_resources of a get response, or nil when absent.
func importedOf(t *testing.T, rec *httptest.ResponseRecorder) map[string]interface{} {
	t.Helper()
	raw, ok := vfJSON(t, rec)["imported_resources"]
	if !ok {
		return nil
	}
	m, ok := raw.(map[string]interface{})
	if !ok {
		t.Fatalf("imported_resources is not an object: %v", raw)
	}
	return m
}

func TestDeleteRefusalText(t *testing.T) {
	var runtimes []NamedResource
	for i := 12; i >= 1; i-- {
		runtimes = append(runtimes, NamedResource{ID: fmt.Sprintf("ar-%02d", i), Name: fmt.Sprintf("rt-%02d", i)})
	}
	got := deleteRefusal("R1", runtimes, nil)
	want := "R1 is referenced by agent runtimes rt-01 (ar-01), rt-02 (ar-02), rt-03 (ar-03), rt-04 (ar-04), " +
		"rt-05 (ar-05), rt-06 (ar-06), rt-07 (ar-07), rt-08 (ar-08), rt-09 (ar-09), rt-10 (ar-10) and 2 more."
	if got != want {
		t.Fatalf("runtime refusal:\n got %q\nwant %q", got, want)
	}

	got = deleteRefusal("R1", []NamedResource{{ID: "ar-1", Name: "reviewer"}},
		[]SoleOwnerAccount{{Name: "zeta", Gateways: 3}, {Name: "fullsend-hosted", Gateways: 1}})
	want = "R1 is referenced by agent runtimes reviewer (ar-1). " +
		"R1 imported platform service accounts that are the only owner of gateways: " +
		"fullsend-hosted (only owner of 1 gateway), zeta (only owner of 3 gateways)."
	if got != want {
		t.Fatalf("combined refusal:\n got %q\nwant %q", got, want)
	}

	if got := deleteRefusal("R1", nil, nil); got != "" {
		t.Fatalf("no refusal should be empty, got %q", got)
	}
	if got := deleteRefusal("", []NamedResource{{ID: "ar-1", Name: "reviewer"}}, nil); !strings.HasPrefix(got, "The repository is referenced") {
		t.Fatalf("an unnamed repository should read as The repository, got %q", got)
	}
}

func TestSortForRemoval(t *testing.T) {
	in := []ImportedResource{
		{Kind: kindSecretSource, ID: "8", Name: "s"},
		{Kind: kindProviderSpec, ID: "7", Name: "ps"},
		{Kind: kindProviderBinding, ID: "6", Name: "pb"},
		{Kind: kindInferenceRoute, ID: "5", Name: "ir"},
		{Kind: kindSandboxTemplate, ID: "4", Name: "st"},
		{Kind: kindGateway, ID: "3b", Name: "gw-b"},
		{Kind: kindGateway, ID: "3a", Name: "gw-a"},
		{Kind: kindPlatformServiceAccount, ID: "2", Name: "psa"},
		{Kind: kindCITrust, ID: "1", Name: "ci"},
	}
	var got []string
	for _, r := range sortForRemoval(in) {
		got = append(got, r.ID)
	}
	want := []string{"1", "2", "3a", "3b", "4", "5", "6", "7", "8"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("removal order = %v, want %v", got, want)
	}
}

// A delete removes every imported resource with the delete of its Kind, a
// resource before what it references, and deletes the Repository last.
// Verifies: PLAT-DATA-46.01
func TestDeleteRemovesImportedResourcesRepositoryLast(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f, remover := newDeleteFixture(vfValid("maint-1"))
	r1 := f.vfVerified(t, "https://github.com/acme/app", "user-a", "123", "456", "maint-1")
	f.importInto(r1.ID,
		ImportedResource{Kind: kindSecretSource, ID: "ss-1", Name: "creds"},
		ImportedResource{Kind: kindSandboxTemplate, ID: "st-1", Name: "st-1"},
		ImportedResource{Kind: kindPlatformServiceAccount, ID: "psa-1", Name: "fullsend-hosted"},
		ImportedResource{Kind: kindProviderSpec, ID: "ps-1", Name: "spec"},
		ImportedResource{Kind: kindCITrust, ID: "ct-1", Name: "ci-main"},
		ImportedResource{Kind: kindInferenceRoute, ID: "ir-1", Name: "route"},
		ImportedResource{Kind: kindGateway, ID: "gw-1", Name: "gw-a"},
		ImportedResource{Kind: kindProviderBinding, ID: "pb-1", Name: "binding"},
	)

	rec := f.do(t, "delete", "maint-1", r1.ID, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d (%s), want 204", rec.Code, rec.Body.String())
	}
	var kinds []string
	for _, r := range remover.removed {
		kinds = append(kinds, r.Kind)
	}
	if !reflect.DeepEqual(kinds, removalOrder) {
		t.Fatalf("removal order = %v, want %v", kinds, removalOrder)
	}
	for i, alive := range remover.repoAlive {
		if !alive {
			t.Fatalf("the Repository was deleted before the removal of %s", remover.removed[i].Kind)
		}
	}
	if f.dao.stored(r1.ID) != nil || f.dao.deletes != 1 {
		t.Fatal("the Repository was not deleted")
	}
	if len(f.dao.locks) == 0 || f.dao.locks[0] != "delete:"+r1.ID {
		t.Fatalf("the delete did not take the import lock first: %v", f.dao.locks)
	}
	if n := len(f.events.events); n != 1 || f.events.events[0].SourceID != r1.ID {
		t.Fatalf("want exactly the Repository delete event, got %d events", n)
	}
}

// An AgentRuntime that references the Repository refuses the delete, and the
// delete changes nothing.
// Verifies: PLAT-DATA-46.02
func TestDeleteRefusedByAgentRuntimeChangesNothing(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f, remover := newDeleteFixture(vfValid("maint-1"))
	r1 := f.vfVerified(t, "https://github.com/acme/app", "user-a", "123", "456", "maint-1")
	f.importInto(r1.ID, ImportedResource{Kind: kindSandboxTemplate, ID: "st-1", Name: "st-1"})
	f.dao.runtimes[r1.ID] = []NamedResource{{ID: "ar-1", Name: "reviewer"}}

	rec := f.do(t, "delete", "maint-1", r1.ID, "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("delete = %d, want 409", rec.Code)
	}
	reason := vfReason(t, rec)
	if !strings.HasPrefix(reason, inUseReasonPrefix) || !strings.Contains(reason, "reviewer (ar-1)") {
		t.Fatalf("reason = %q, want repository_in_use naming reviewer (ar-1)", reason)
	}
	if remover.calls() != 0 || f.dao.stored(r1.ID) == nil || f.dao.deletes != 0 || f.events.total() != 0 {
		t.Fatal("the refused delete changed something")
	}
}

// An imported account that is the only owner of a gateway refuses the
// delete; the reason names the account and its count, and no gateway.
// Verifies: PLAT-DATA-46.03
func TestDeleteRefusedBySoleGatewayOwner(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f, remover := newDeleteFixture(vfValid("maint-1"))
	r1 := f.vfVerified(t, "https://github.com/acme/app", "user-a", "123", "456", "maint-1")
	f.importInto(r1.ID, ImportedResource{Kind: kindPlatformServiceAccount, ID: "psa-1", Name: "fullsend-hosted"})
	f.dao.soleOwners[r1.ID] = []SoleOwnerAccount{{Name: "fullsend-hosted", Gateways: 1}}

	rec := f.do(t, "delete", "user-p", r1.ID, "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("delete by platform:admin = %d, want 409", rec.Code)
	}
	reason := vfReason(t, rec)
	if !strings.HasPrefix(reason, inUseReasonPrefix) || !strings.Contains(reason, "fullsend-hosted (only owner of 1 gateway)") {
		t.Fatalf("reason = %q, want repository_in_use naming fullsend-hosted with 1 gateway", reason)
	}
	if strings.Contains(reason, "fs-123") {
		t.Fatalf("reason names a gateway: %q", reason)
	}
	if remover.calls() != 0 || f.dao.stored(r1.ID) == nil || f.dao.deletes != 0 {
		t.Fatal("the refused delete changed something")
	}
}

// A failed removal stops the delete with 503: the Repository and every
// resource not removed yet are kept; a repeated delete finishes it.
// Verifies: PLAT-DATA-46.04
func TestDeleteIncompleteKeepsRegistration(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f, remover := newDeleteFixture(vfValid("maint-1"))
	r1 := f.vfVerified(t, "https://github.com/acme/app", "user-a", "123", "456", "maint-1")
	f.importInto(r1.ID,
		ImportedResource{Kind: kindCITrust, ID: "ct-1", Name: "ci-main"},
		ImportedResource{Kind: kindPlatformServiceAccount, ID: "psa-1", Name: "fullsend-hosted"},
		ImportedResource{Kind: kindGateway, ID: "gw-1", Name: "gw-a"},
	)
	remover.failID = "psa-1"

	rec := f.do(t, "delete", "maint-1", r1.ID, "")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("delete = %d, want 503", rec.Code)
	}
	reason := vfReason(t, rec)
	if !strings.HasPrefix(reason, deleteIncompleteReasonPrefix) || !strings.Contains(reason, "PlatformServiceAccount fullsend-hosted") {
		t.Fatalf("reason = %q, want repository_delete_incomplete naming PlatformServiceAccount fullsend-hosted", reason)
	}
	if strings.Contains(reason, "keycloak") || strings.Contains(reason, "10.0.0.1") {
		t.Fatalf("reason carries internal detail: %q", reason)
	}
	if f.dao.stored(r1.ID) == nil || f.dao.deletes != 0 || f.events.total() != 0 {
		t.Fatal("the incomplete delete removed the Repository")
	}
	if remover.calls() != 1 || remover.removed[0].ID != "ct-1" {
		t.Fatalf("want only ci-main removed before the failure, got %v", remover.removed)
	}
	if left, _ := f.dao.ImportedResources(context.Background(), r1.ID); len(left) != 2 {
		t.Fatalf("want the account and the gateway kept, got %v", left)
	}

	remover.failID = ""
	if rec := f.do(t, "delete", "maint-1", r1.ID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("repeated delete = %d, want 204", rec.Code)
	}
	if f.dao.stored(r1.ID) != nil {
		t.Fatal("the repeated delete kept the Repository")
	}
}

// An account whose removal is pending stops the delete with 503 that says so;
// the Repository is kept until a repeated delete after the removal completes.
// Verifies: PLAT-DATA-46.04
func TestDeletePendingAccountIncomplete(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f, remover := newDeleteFixture(vfValid("maint-1"))
	r1 := f.vfVerified(t, "https://github.com/acme/app", "user-a", "123", "456", "maint-1")
	f.importInto(r1.ID,
		ImportedResource{Kind: kindCITrust, ID: "ct-1", Name: "ci-main"},
		ImportedResource{Kind: kindPlatformServiceAccount, ID: "psa-1", Name: "fullsend-hosted"},
	)
	remover.pendingID = "psa-1"

	rec := f.do(t, "delete", "maint-1", r1.ID, "")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("delete = %d, want 503", rec.Code)
	}
	reason := vfReason(t, rec)
	if !strings.HasPrefix(reason, deleteIncompleteReasonPrefix) ||
		!strings.Contains(reason, "PlatformServiceAccount fullsend-hosted is pending") {
		t.Fatalf("reason = %q, want a pending repository_delete_incomplete for fullsend-hosted", reason)
	}
	if f.dao.stored(r1.ID) == nil || f.dao.deletes != 0 {
		t.Fatal("the incomplete delete removed the Repository")
	}

	remover.pendingID = ""
	if rec := f.do(t, "delete", "maint-1", r1.ID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("repeated delete = %d, want 204", rec.Code)
	}
}

// With no remover, a Repository that imported a resource is not deleted.
func TestDeleteWithoutRemoverIsIncomplete(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f, _ := newDeleteFixture(vfValid("maint-1"))
	svc := newRepositoryService(f.dao, f.events, vfValid("maint-1"), nil)
	f.handler = NewRepositoryHandler(svc, vfGeneric{dao: f.dao}, &accessResolver{bindings: vfStandardLookup()})
	r1 := f.vfVerified(t, "https://github.com/acme/app", "user-a", "123", "456", "maint-1")
	f.importInto(r1.ID, ImportedResource{Kind: kindSandboxTemplate, ID: "st-1", Name: "st-1"})

	rec := f.do(t, "delete", "maint-1", r1.ID, "")
	if rec.Code != http.StatusServiceUnavailable || !strings.HasPrefix(vfReason(t, rec), deleteIncompleteReasonPrefix) {
		t.Fatalf("delete = %d %q, want 503 repository_delete_incomplete", rec.Code, vfReason(t, rec))
	}
	if f.dao.stored(r1.ID) == nil {
		t.Fatal("the Repository was deleted with its resources kept")
	}
}

// The registrant reads a Pending registration with no imported resource, and
// deletes it.
// Verifies: PLAT-DATA-46.05
func TestImportedResourcesEmptyForPendingRegistrant(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f, _ := newDeleteFixture(vfValid())
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")

	rec := f.do(t, "get", "user-a", r1.ID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get = %d, want 200", rec.Code)
	}
	var body struct {
		ImportedResources map[string]json.RawMessage `json:"imported_resources"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	want := map[string]string{
		"total": "0", "counts": "{}", "gateways": "[]", "platform_service_accounts": "[]", "registered_ci_trusts": "0",
		"sources": "[]",
	}
	for key, value := range want {
		if got := string(body.ImportedResources[key]); got != value {
			t.Fatalf("imported_resources.%s = %s, want %s", key, got, value)
		}
	}
	if _, ok := body.ImportedResources["delete_refusal"]; ok {
		t.Fatal("delete_refusal present with no refusal")
	}
	if rec := f.do(t, "delete", "user-a", r1.ID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d, want 204", rec.Code)
	}
}

// The get by ID states what a delete removes; the list does not.
// Verifies: PLAT-DATA-46.06
func TestImportedResourcesShape(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f, _ := newDeleteFixture(vfValid("maint-1"))
	r1 := f.vfVerified(t, "https://github.com/acme/app", "user-a", "123", "456", "maint-1")
	gatewayPath, accountPath := ".hypershell/base/gateways/gw-a.yaml", ".hypershell/base/platform/fullsend-hosted-psa.yaml"
	commit := strings.Repeat("c1", 20)
	f.importInto(r1.ID,
		ImportedResource{Kind: kindGateway, ID: "gw-1", Name: "gw-a", SourcePath: &gatewayPath, SourceCommitSha: &commit},
		ImportedResource{Kind: kindCITrust, ID: "ct-1", Name: "ci-main"},
		ImportedResource{Kind: kindPlatformServiceAccount, ID: "psa-1", Name: "fullsend-hosted", SourcePath: &accountPath, SourceCommitSha: &commit},
	)
	f.dao.registeredTrusts[r1.ID] = 1

	got := vfRepresentation(t, f.do(t, "get", "maint-1", r1.ID, "")).ImportedResources
	if got == nil {
		t.Fatal("the owner's get has no imported_resources")
	}
	wantCounts := map[string]int32{"CITrust": 1, "Gateway": 1, "PlatformServiceAccount": 1}
	if got.Total != 3 || !reflect.DeepEqual(got.Counts, wantCounts) ||
		!reflect.DeepEqual(got.Gateways, []string{"gw-a"}) ||
		!reflect.DeepEqual(got.PlatformServiceAccounts, []string{"fullsend-hosted"}) ||
		got.RegisteredCiTrusts != 1 || got.DeleteRefusal != nil {
		t.Fatalf("imported_resources = %+v", *got)
	}
	// sources has one object per listed name, Gateways first, with the source
	// file and commit of each declaration.
	wantSources := []struct{ kind, name, path string }{
		{"Gateway", "gw-a", gatewayPath},
		{"PlatformServiceAccount", "fullsend-hosted", accountPath},
	}
	if len(got.Sources) != len(wantSources) {
		t.Fatalf("imported_resources.sources = %+v, want %d entries", got.Sources, len(wantSources))
	}
	for i, want := range wantSources {
		source := got.Sources[i]
		if source.Kind != want.kind || source.Name != want.name || source.GetSourcePath() != want.path || source.GetSourceCommitSha() != commit {
			t.Fatalf("imported_resources.sources[%d] = %+v, want %s %s at %s@%s", i, source, want.kind, want.name, want.path, commit)
		}
	}

	rec := f.do(t, "list", "maint-1", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d, want 200", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "imported_resources") {
		t.Fatal("the list response carries imported_resources")
	}
}

// The name lists show at most 10 names, in ascending order; the counts are
// complete.
func TestImportedResourcesNameLimit(t *testing.T) {
	var resources []ImportedResource
	for i := 12; i >= 1; i-- {
		resources = append(resources, ImportedResource{Kind: kindGateway, ID: fmt.Sprintf("gw-%02d", i), Name: fmt.Sprintf("gw-%02d", i)})
	}
	got := PresentImportedResources(NewDeleteImpact(resources, nil, nil, 0), "R1")
	if got.Total != 12 || got.Counts["Gateway"] != 12 || len(got.Gateways) != 10 || got.Gateways[0] != "gw-01" || got.Gateways[9] != "gw-10" {
		t.Fatalf("imported_resources = %+v", *got)
	}
}

// sources follows the name lists: at most 10 Gateways in ascending name order,
// then the PlatformServiceAccounts; a resource with no recorded source has a
// null source_path and source_commit_sha.
// Verifies: PLAT-DATA-46.06
func TestImportedResourcesSources(t *testing.T) {
	var resources []ImportedResource
	for i := 12; i >= 1; i-- {
		path := fmt.Sprintf(".hypershell/gateways/gw-%02d.yaml", i)
		resources = append(resources, ImportedResource{Kind: kindGateway, ID: fmt.Sprintf("gw-%02d", i), Name: fmt.Sprintf("gw-%02d", i), SourcePath: &path})
	}
	resources = append(resources,
		ImportedResource{Kind: kindPlatformServiceAccount, ID: "psa-1", Name: "legacy"},
		ImportedResource{Kind: kindCITrust, ID: "ct-1", Name: "ci-main"},
	)
	got := PresentImportedResources(NewDeleteImpact(resources, nil, nil, 0), "R1")
	if len(got.Sources) != 11 {
		t.Fatalf("imported_resources.sources has %d entries, want 11", len(got.Sources))
	}
	for i := 0; i < 10; i++ {
		source := got.Sources[i]
		name := fmt.Sprintf("gw-%02d", i+1)
		if source.Kind != "Gateway" || source.Name != name || source.GetSourcePath() != ".hypershell/gateways/"+name+".yaml" {
			t.Fatalf("imported_resources.sources[%d] = %+v, want Gateway %s", i, source, name)
		}
	}
	last := got.Sources[10]
	if last.Kind != "PlatformServiceAccount" || last.Name != "legacy" {
		t.Fatalf("imported_resources.sources[10] = %+v, want PlatformServiceAccount legacy", last)
	}
	if path, set := last.GetSourcePathOk(); path != nil || !set {
		t.Fatalf("legacy source_path = %v (set %v), want explicit null", path, set)
	}
	if commit, set := last.GetSourceCommitShaOk(); commit != nil || !set {
		t.Fatalf("legacy source_commit_sha = %v (set %v), want explicit null", commit, set)
	}
}

// Only a caller who may delete the registration sees imported_resources.
// Verifies: PLAT-DATA-46.07
func TestImportedResourcesVisibility(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f, _ := newDeleteFixture(vfValid("maint-1"))
	r1 := f.vfVerified(t, "https://github.com/acme/app", "user-a", "123", "456", "maint-1")
	f.importInto(r1.ID,
		ImportedResource{Kind: kindGateway, ID: "gw-1", Name: "gw-a"},
		ImportedResource{Kind: kindPlatformServiceAccount, ID: "psa-1", Name: "fullsend-hosted"},
	)
	r2 := f.vfPending(t, "https://github.com/acme/other", "user-a", "", "")

	// A caller who does not see the registration gets the 404 of a hidden
	// registration (PLAT-DATA-41, "Visible registrations"), which carries
	// no imported_resources either.
	cases := []struct {
		name, user, id string
		code           int
		sees           bool
	}{
		{"owner", "maint-1", r1.ID, http.StatusOK, true},
		{"admin who is not an owner", "user-p", r1.ID, http.StatusOK, true},
		{"registrant of a registration with owners", "user-a", r1.ID, http.StatusOK, false},
		{"unrelated gateway:creator", "user-b", r1.ID, http.StatusNotFound, false},
		{"registrant of a registration with no owners", "user-a", r2.ID, http.StatusOK, true},
		{"unrelated gateway:creator, no owners", "user-b", r2.ID, http.StatusNotFound, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := f.do(t, "get", tc.user, tc.id, "")
			if rec.Code != tc.code {
				t.Fatalf("get = %d, want %d", rec.Code, tc.code)
			}
			if strings.Contains(rec.Body.String(), "gw-a") || strings.Contains(rec.Body.String(), "fullsend-hosted") {
				if !tc.sees {
					t.Fatal("the response names an imported resource")
				}
			}
			if tc.code != http.StatusOK {
				return
			}
			if sees := importedOf(t, rec) != nil; sees != tc.sees {
				t.Fatalf("imported_resources present = %v, want %v", sees, tc.sees)
			}
		})
	}
}

// delete_refusal is the 409 reason after the prefix, and goes away with the
// refusal.
// Verifies: PLAT-DATA-46.08
func TestImportedResourcesDeleteRefusalMatchesConflict(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f, _ := newDeleteFixture(vfValid("maint-1"))
	r1 := f.vfVerified(t, "https://github.com/acme/app", "user-a", "123", "456", "maint-1")
	f.importInto(r1.ID, ImportedResource{Kind: kindSandboxTemplate, ID: "st-1", Name: "st-1"})
	f.dao.runtimes[r1.ID] = []NamedResource{{ID: "ar-1", Name: "reviewer"}}

	got := vfRepresentation(t, f.do(t, "get", "maint-1", r1.ID, "")).ImportedResources
	if got == nil || got.Total != 1 || got.DeleteRefusal == nil || !strings.Contains(*got.DeleteRefusal, "reviewer (ar-1)") {
		t.Fatalf("imported_resources = %+v, want total 1 and a refusal naming reviewer (ar-1)", got)
	}
	rec := f.do(t, "delete", "maint-1", r1.ID, "")
	if rec.Code != http.StatusConflict || vfReason(t, rec) != inUseReasonPrefix+*got.DeleteRefusal {
		t.Fatalf("delete = %d %q, want 409 with the reason %q", rec.Code, vfReason(t, rec), inUseReasonPrefix+*got.DeleteRefusal)
	}

	f.dao.runtimes[r1.ID] = nil
	got = vfRepresentation(t, f.do(t, "get", "maint-1", r1.ID, "")).ImportedResources
	if got == nil || got.DeleteRefusal != nil {
		t.Fatalf("imported_resources = %+v, want no delete_refusal", got)
	}
}

// The delete checks the caller again against the Repository as read under its
// lock: a caller who lost the right to delete in between gets 403, and a
// Repository deleted in between gets 404; nothing is removed.
// Verifies: PLAT-DATA-46.07
func TestDeleteRechecksCallerUnderLock(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f, remover := newDeleteFixture(vfValid("maint-1"))
	r2 := f.vfPending(t, "https://github.com/acme/other", "user-a", "", "")
	f.importInto(r2.ID, ImportedResource{Kind: kindSandboxTemplate, ID: "st-1", Name: "st-1"})

	// An owner is added after the handler check: the registrant may no longer
	// delete.
	f.dao.getForUpdateHook = func(id string) {
		f.dao.mu.Lock()
		defer f.dao.mu.Unlock()
		f.dao.repos[id].Owners = `["maint-1"]`
	}
	rec := f.do(t, "delete", "user-a", r2.ID, "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("delete = %d (%s), want 403", rec.Code, rec.Body.String())
	}
	if remover.calls() != 0 || f.dao.stored(r2.ID) == nil || f.dao.deletes != 0 {
		t.Fatal("the refused delete changed something")
	}

	// The Repository is deleted after the handler check.
	f.dao.getForUpdateHook = func(id string) {
		f.dao.mu.Lock()
		defer f.dao.mu.Unlock()
		delete(f.dao.repos, id)
	}
	if rec := f.do(t, "delete", "maint-1", r2.ID, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("delete = %d, want 404", rec.Code)
	}
	if remover.calls() != 0 {
		t.Fatal("a removal ran for a deleted Repository")
	}
}

// A delete whose removal budget ran out stops with the 503 of an incomplete
// delete, with no further removal.
// Verifies: PLAT-DATA-46.04
func TestDeleteRemovalBudgetExhausted(t *testing.T) {
	f, remover := newDeleteFixture(vfValid())
	svc := newRepositoryService(f.dao, f.events, vfValid(), remover)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	svcErr := svc.removeImported(ctx, "r1", ImportedResource{Kind: kindGateway, ID: "gw-1", Name: "gw-a"})
	if svcErr == nil || svcErr.HttpCode != http.StatusServiceUnavailable {
		t.Fatalf("removeImported = %v, want 503", svcErr)
	}
	if !strings.HasPrefix(svcErr.Reason, deleteIncompleteReasonPrefix) || !strings.Contains(svcErr.Reason, "ran out of time before Gateway gw-a") {
		t.Fatalf("reason = %q", svcErr.Reason)
	}
	if remover.calls() != 0 {
		t.Fatal("a removal ran after the budget ran out")
	}
}

// A refusal built from cut lists counts the names that it leaves out from the
// totals, as the bounded read of DeleteImpactSummary gives them.
// Verifies: PLAT-DATA-46.08
func TestDeleteRefusalOfTotals(t *testing.T) {
	var runtimes []NamedResource
	for i := 0; i < refusalListLimit; i++ {
		runtimes = append(runtimes, NamedResource{ID: fmt.Sprintf("ar-%02d", i), Name: fmt.Sprintf("rt-%02d", i)})
	}
	got := deleteRefusalOfTotals("R1", runtimes, 25, nil, 0)
	if !strings.HasSuffix(got, "and 15 more.") {
		t.Fatalf("refusal = %q, want it to end with \"and 15 more.\"", got)
	}
	full := append([]NamedResource(nil), runtimes...)
	for i := refusalListLimit; i < 25; i++ {
		full = append(full, NamedResource{ID: fmt.Sprintf("ar-%02d", i), Name: fmt.Sprintf("rt-%02d", i)})
	}
	if want := deleteRefusal("R1", full, nil); got != want {
		t.Fatalf("refusal of totals = %q, want the refusal of the full list %q", got, want)
	}
	impact := NewDeleteImpact(nil, full, nil, 0)
	if len(impact.Runtimes) != refusalListLimit || impact.RuntimeTotal != 25 || impact.Refusal("R1") != got {
		t.Fatalf("NewDeleteImpact runtimes %d total %d refusal %q", len(impact.Runtimes), impact.RuntimeTotal, impact.Refusal("R1"))
	}
}

// A failed read of what a delete removes does not fail the get: the response
// omits imported_resources, and the client treats the impact as unknown.
// Verifies: PLAT-DATA-46.10
func TestImportedResourcesReadFailureOmitsField(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f, _ := newDeleteFixture(vfValid())
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")
	f.dao.mu.Lock()
	f.dao.impactErr = errors.New("connection reset")
	f.dao.mu.Unlock()

	rec := f.do(t, "get", "user-a", r1.ID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get = %d, want 200", rec.Code)
	}
	if got := importedOf(t, rec); got != nil {
		t.Fatalf("imported_resources = %v, want absent after a failed read", got)
	}
}

// A delete that finds another delete of the same Repository running does not
// wait for it: it answers 503 repository_delete_incomplete and changes
// nothing.
// Verifies: PLAT-DATA-46.09
func TestDeleteWhileAnotherDeleteRunsIsIncomplete(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f, remover := newDeleteFixture(vfValid())
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")
	f.importInto(r1.ID, ImportedResource{Kind: kindSandboxTemplate, ID: "st-1", Name: "st-1"})
	f.dao.mu.Lock()
	f.dao.deleteLockErr = errDeleteInProgress
	f.dao.mu.Unlock()

	rec := f.do(t, "delete", "user-a", r1.ID, "")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("delete = %d, want 503", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "repository_delete_incomplete: the registration is busy") {
		t.Fatalf("body = %s, want the busy reason", rec.Body.String())
	}
	if remover.calls() != 0 || f.dao.stored(r1.ID) == nil {
		t.Fatal("a busy delete removed something")
	}
}
