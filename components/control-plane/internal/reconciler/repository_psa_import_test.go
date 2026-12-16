package reconciler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strings"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	"sigs.k8s.io/kustomize/kyaml/filesys"
)

// ---- fakes ----

// fakePSAWriter is a fakeImportWriter that also writes PlatformServiceAccounts.
// It keeps the accounts by id so state carries across passes, and fails a call
// for a named account with the configured error.
type fakePSAWriter struct {
	*fakeImportWriter
	accounts  map[string]*pb.PlatformServiceAccount
	providers []*pb.CIProvider
	listErr   error
	// providersErr fails ListCIProviders; providerLists counts its calls.
	providersErr  error
	providerLists int
	createErr     map[string]error
	updateErr     map[string]error
	deleteErr     map[string]error
	disableErr    map[string]error
	creates       []string
	updates       []string
	deletes       []string
	disables      []string
	owners        []string // import metadata of every PSA call
	// sourcePaths records "<name>=<source_path>" for every create and update.
	sourcePaths []string
	nextID      int
}

func newFakePSAWriter() *fakePSAWriter {
	return &fakePSAWriter{
		fakeImportWriter: newFakeImportWriter(),
		accounts:         map[string]*pb.PlatformServiceAccount{},
		providers: []*pb.CIProvider{
			{Metadata: &pb.ObjectReference{Id: "cip-gh"}, Name: "github-actions", Forge: "github"},
			{Metadata: &pb.ObjectReference{Id: "cip-gl"}, Name: "gitlab-ci", Forge: "gitlab"},
		},
		createErr:  map[string]error{},
		updateErr:  map[string]error{},
		deleteErr:  map[string]error{},
		disableErr: map[string]error{},
	}
}

func (w *fakePSAWriter) record(ctx context.Context) {
	md, _ := metadata.FromOutgoingContext(ctx)
	w.owners = append(w.owners, md.Get(importRepositoryMetadataKey)...)
}

// seed adds an account the Repository imported earlier.
func (w *fakePSAWriter) seed(repoID, name, accountStatus string) *pb.PlatformServiceAccount {
	w.nextID++
	account := &pb.PlatformServiceAccount{
		Id: fmt.Sprintf("psa-%d", w.nextID), Name: name, Status: accountStatus, RepositoryId: &repoID,
	}
	w.accounts[account.Id] = account
	return account
}

func (w *fakePSAWriter) byName(name string) *pb.PlatformServiceAccount {
	for _, account := range w.accounts {
		if account.GetName() == name {
			return account
		}
	}
	return nil
}

func (w *fakePSAWriter) writes() int {
	return len(w.creates) + len(w.updates) + len(w.deletes) + len(w.disables)
}

func (w *fakePSAWriter) ListOwnedPlatformServiceAccounts(ctx context.Context, repoID string) ([]*pb.PlatformServiceAccount, error) {
	w.record(ctx)
	if w.listErr != nil {
		return nil, w.listErr
	}
	var out []*pb.PlatformServiceAccount
	for _, account := range w.accounts {
		if account.GetRepositoryId() == repoID {
			out = append(out, account)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].GetName() < out[j].GetName() })
	return out, nil
}

func (w *fakePSAWriter) ListCIProviders(ctx context.Context) ([]*pb.CIProvider, error) {
	w.providerLists++
	if w.providersErr != nil {
		return nil, w.providersErr
	}
	return w.providers, nil
}

func (w *fakePSAWriter) CreatePlatformServiceAccount(ctx context.Context, repoID string, req *pb.CreatePlatformServiceAccountRequest) error {
	w.record(ctx)
	w.creates = append(w.creates, req.GetName())
	if err := w.createErr[req.GetName()]; err != nil {
		return err
	}
	account := w.seed(repoID, req.GetName(), "ready")
	account.Description, account.CostCenter = req.Description, req.CostCenter
	account.Owners, account.FederatedCredentials = req.GetOwners(), req.GetFederatedCredentials()
	account.SourcePath = req.SourcePath
	w.sourcePaths = append(w.sourcePaths, req.GetName()+"="+req.GetSourcePath())
	return nil
}

func (w *fakePSAWriter) UpdatePlatformServiceAccount(ctx context.Context, repoID string, req *pb.UpdatePlatformServiceAccountRequest) error {
	w.record(ctx)
	account := w.accounts[req.GetId()]
	w.updates = append(w.updates, account.GetName())
	if err := w.updateErr[account.GetName()]; err != nil {
		return err
	}
	account.Description, account.CostCenter = req.Description, req.CostCenter
	account.Owners, account.FederatedCredentials = req.GetOwners(), req.GetFederatedCredentials()
	account.SourcePath = req.SourcePath
	w.sourcePaths = append(w.sourcePaths, account.GetName()+"="+req.GetSourcePath())
	return nil
}

func (w *fakePSAWriter) DeletePlatformServiceAccount(ctx context.Context, repoID, id string) error {
	w.record(ctx)
	account := w.accounts[id]
	w.deletes = append(w.deletes, account.GetName())
	if err := w.deleteErr[account.GetName()]; err != nil {
		return err
	}
	delete(w.accounts, id)
	return nil
}

func (w *fakePSAWriter) DisablePlatformServiceAccount(ctx context.Context, repoID, id string) error {
	w.record(ctx)
	account := w.accounts[id]
	w.disables = append(w.disables, account.GetName())
	if err := w.disableErr[account.GetName()]; err != nil {
		return err
	}
	account.Status = psaStatusDisabled
	return nil
}

// fakeForgeFetcher is a conditional fetcher that also reports the forge default
// branch.
type fakeForgeFetcher struct {
	fakeConditionalFetcher
	forgeBranch string
	forgeErr    error
	forgeCount  int
}

func (f *fakeForgeFetcher) ForgeDefaultBranch(ctx context.Context, repo *pb.Repository, token string) (string, error) {
	f.forgeCount++
	return f.forgeBranch, f.forgeErr
}

func refusal(code codes.Code, reason, message string) error {
	st, err := status.New(code, message).WithDetails(&errdetails.ErrorInfo{Domain: psaErrorDomain, Reason: reason})
	if err != nil {
		return fmt.Errorf("build refusal %s: %w", reason, err)
	}
	return st.Err()
}

// ---- helpers ----

const psaRepoURL = "https://github.com/openshift-online/hypershell"

func psaRepo() *pb.Repository {
	return &pb.Repository{Metadata: &pb.ObjectReference{Id: "r1"}, Name: "hypershell", Url: psaRepoURL, Provider: "github"}
}

// psaManifest declares an account that trusts the repository's own CI.
func psaManifest(name, owner string) string {
	return fmt.Sprintf(`apiVersion: hypershell.redhat.io/v1
kind: PlatformServiceAccount
metadata:
  name: %s
spec:
  owners: [%s]
  federated_credentials:
    - name: main
      provider: github-actions
      subject:
        repository: openshift-online/hypershell
`, name, owner)
}

const psaSandboxTemplate = `apiVersion: hypershell.redhat.io/v1
kind: SandboxTemplate
metadata:
  name: tmpl-1
spec:
  image: img:v1
`

func psaFS(t *testing.T, docs ...string) filesys.FileSystem {
	t.Helper()
	files := map[string]string{
		"/kustomization.yaml": "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - r.yaml\n",
		"/r.yaml":             strings.Join(docs, "---\n"),
	}
	if len(docs) == 0 {
		files["/kustomization.yaml"] = "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\n"
		delete(files, "/r.yaml")
	}
	return inMemFS(t, files)
}

type psaHarness struct {
	t       *testing.T
	repos   *fakeRepoClient
	writer  *fakePSAWriter
	fetcher *fakeForgeFetcher
	r       *RepositoryReconciler
	repo    *pb.Repository
}

func newPSAHarness(t *testing.T, docs ...string) *psaHarness {
	h := &psaHarness{
		t:       t,
		repos:   &fakeRepoClient{},
		writer:  newFakePSAWriter(),
		fetcher: &fakeForgeFetcher{fakeConditionalFetcher: fakeConditionalFetcher{fsys: psaFS(t, docs...), root: "/", revision: "sha-1"}, forgeBranch: "main"},
		repo:    psaRepo(),
	}
	h.r = newReconciler(h.repos, &fakeResolver{token: "t"}, h.fetcher, h.writer)
	return h
}

// pass runs one periodic pass and then stores any status write on the
// Repository, as the API server does.
func (h *psaHarness) pass() {
	h.t.Helper()
	writes := len(h.repos.statusWrites)
	if err := h.r.reconcileRepository(context.Background(), h.repo, passOptions{}); err != nil {
		h.t.Fatalf("reconcile error = %v", err)
	}
	if len(h.repos.statusWrites) > writes {
		h.repo.Status = h.repos.statusWrites[len(h.repos.statusWrites)-1].Status
	}
}

// passErr runs one periodic pass that may fail, stores any status write on the
// Repository, and returns the pass error.
func (h *psaHarness) passErr() error {
	h.t.Helper()
	writes := len(h.repos.statusWrites)
	err := h.r.reconcileRepository(context.Background(), h.repo, passOptions{})
	if len(h.repos.statusWrites) > writes {
		h.repo.Status = h.repos.statusWrites[len(h.repos.statusWrites)-1].Status
	}
	return err
}

func (h *psaHarness) setDocs(docs ...string) {
	h.fetcher.fsys = psaFS(h.t, docs...)
}

func (h *psaHarness) statusLines() []string {
	if h.repo.GetStatus() == "" {
		return nil
	}
	return strings.Split(h.repo.GetStatus(), "\n")
}

// ---- PLAT-PSA-27 ----

// Verifies: PLAT-PSA-27.01
func TestPSAImport_DeclaresOwnCIIdentity(t *testing.T) {
	h := newPSAHarness(t, psaManifest("fullsend-hosted", "jsell-rh"))
	h.pass()

	account := h.writer.byName("fullsend-hosted")
	if account == nil {
		t.Fatal("fullsend-hosted was not created")
	}
	if account.GetRepositoryId() != "r1" {
		t.Errorf("repository_id = %q, want r1", account.GetRepositoryId())
	}
	if got := account.GetOwners(); len(got) != 1 || got[0] != "jsell-rh" {
		t.Errorf("owners = %v, want [jsell-rh]", got)
	}
	creds := account.GetFederatedCredentials()
	if len(creds) != 1 || creds[0].GetCiProviderId() != "cip-gh" || creds[0].GetSubjectRepository() != "openshift-online/hypershell" {
		t.Errorf("federated credentials = %+v, want one github-actions credential trusting openshift-online/hypershell", creds)
	}
	for _, owner := range h.writer.owners {
		if owner != "r1" {
			t.Errorf("PSA call carried import metadata %q, want r1", owner)
		}
	}
	if len(h.repos.statusWrites) != 0 {
		t.Errorf("status writes = %d, want 0 (no report and the status is already empty)", len(h.repos.statusWrites))
	}

	// A re-run against unchanged repository state makes no write: the periodic pass
	// skips the read, and a forced full read finds nothing to change.
	writes := h.writer.writes()
	h.pass()
	if err := h.r.reconcileRepository(context.Background(), h.repo, passOptions{force: true}); err != nil {
		t.Fatalf("forced reconcile error = %v", err)
	}
	if h.writer.writes() != writes || len(h.repos.statusWrites) != 0 {
		t.Errorf("re-run wrote: creates=%v updates=%v deletes=%v disables=%v status=%d",
			h.writer.creates, h.writer.updates, h.writer.deletes, h.writer.disables, len(h.repos.statusWrites))
	}
}

// The import does not refuse a credential whose repository differs from the
// Repository url only in letter case or a ".git" suffix; it sends the declared
// subject to the API server, whose self-trust check compares case-insensitively.
// Verifies: PLAT-PSA-27.03
func TestPSAImport_SelfTrustIgnoresLetterCase(t *testing.T) {
	h := newPSAHarness(t, psaManifest("fullsend-hosted", "jsell-rh"))
	h.repo.Url = "https://github.com/OpenShift-Online/HyperShell.git"
	h.pass()
	if len(h.writer.creates) != 1 || h.writer.byName("fullsend-hosted") == nil {
		t.Fatalf("creates = %v, want fullsend-hosted created", h.writer.creates)
	}
	if got := h.writer.byName("fullsend-hosted").GetFederatedCredentials()[0].GetSubjectRepository(); got != "openshift-online/hypershell" {
		t.Errorf("subject_repository = %q, want the declared value", got)
	}
	if h.repo.GetStatus() != "" {
		t.Errorf("status = %q, want empty", h.repo.GetStatus())
	}
}

// Verifies: PLAT-PSA-27.05
func TestPSAImport_OwnersFollowManifest(t *testing.T) {
	h := newPSAHarness(t, psaManifest("fullsend-hosted", "user-a"))
	h.pass()
	h.setDocs(psaManifest("fullsend-hosted", "user-a, user-b"))
	h.fetcher.revision = "sha-2"
	h.pass()
	account := h.writer.byName("fullsend-hosted")
	if len(h.writer.updates) != 1 || !sameUsernames(account.GetOwners(), []string{"user-a", "user-b"}) {
		t.Errorf("updates = %v owners = %v, want one update to [user-a user-b]", h.writer.updates, account.GetOwners())
	}
	// The same owners in another order and letter case are not a change.
	h.setDocs(psaManifest("fullsend-hosted", "User-B, user-a"))
	h.fetcher.revision = "sha-3"
	h.pass()
	if len(h.writer.updates) != 1 {
		t.Errorf("updates = %v, want no update for the same owner set", h.writer.updates)
	}
}

// Verifies: PLAT-PSA-27.07
func TestPSAImport_DisabledAccountStaysDisabled(t *testing.T) {
	h := newPSAHarness(t, psaManifest("fullsend-hosted", "jsell-rh"))
	h.pass()
	// An owner disables the account; the import runs again, unchanged and changed.
	h.writer.byName("fullsend-hosted").Status = psaStatusDisabled
	if err := h.r.reconcileRepository(context.Background(), h.repo, passOptions{force: true}); err != nil {
		t.Fatalf("forced reconcile error = %v", err)
	}
	h.setDocs(psaManifest("fullsend-hosted", "jsell-rh, user-b"))
	h.fetcher.revision = "sha-2"
	h.pass()
	if got := h.writer.byName("fullsend-hosted").GetStatus(); got != psaStatusDisabled {
		t.Errorf("account status = %q, want disabled", got)
	}
	if len(h.writer.disables) != 0 || len(h.writer.deletes) != 0 {
		t.Errorf("disables = %v deletes = %v, want the import to leave the disabled state alone", h.writer.disables, h.writer.deletes)
	}
}

// Verifies: PLAT-PSA-27.02
func TestPSAImport_ForeignRepositoryRefusedOthersImported(t *testing.T) {
	h := newPSAHarness(t, psaManifest("foreign", "user-a"), psaManifest("ci-own", "user-a"))
	h.writer.createErr["foreign"] = refusal(codes.PermissionDenied, "foreign_repository",
		`platform service account "foreign": credential "main" trusts repository "other-org/tool", not "openshift-online/hypershell"`)
	h.pass()

	if h.writer.byName("foreign") != nil {
		t.Error("the refused account was created")
	}
	if h.writer.byName("ci-own") == nil {
		t.Error("the other declaration was not imported")
	}
	want := `PlatformServiceAccount/foreign: foreign_repository: platform service account "foreign": credential "main" trusts repository "other-org/tool", not "openshift-online/hypershell"`
	if h.repo.GetStatus() != want {
		t.Errorf("status = %q, want %q", h.repo.GetStatus(), want)
	}
	if len(h.repos.statusOwners) != 1 || h.repos.statusOwners[0] != "r1" {
		t.Errorf("status write metadata = %v, want [r1]", h.repos.statusOwners)
	}
	w := h.repos.statusWrites[0]
	if w.GetId() != "r1" || w.SecretSourceId != nil || w.DefaultBranch != nil || w.ImportPath != nil {
		t.Errorf("status write = %+v, want a status-only UpdateRepository of r1", w)
	}
}

// Verifies: PLAT-PSA-26.02
func TestPSAImport_ManifestWithoutOwners(t *testing.T) {
	h := newPSAHarness(t, `apiVersion: hypershell.redhat.io/v1
kind: PlatformServiceAccount
metadata:
  name: no-owners
spec:
  federated_credentials:
    - name: main
      provider: github-actions
      subject:
        repository: openshift-online/hypershell
`)
	h.pass()
	if len(h.writer.creates) != 0 {
		t.Errorf("creates = %v, want none for an invalid manifest", h.writer.creates)
	}
	want := "PlatformServiceAccount/no-owners: invalid_manifest: spec.owners is required"
	if h.repo.GetStatus() != want {
		t.Errorf("status = %q, want %q", h.repo.GetStatus(), want)
	}
}

// Verifies: PLAT-PSA-26.02
func TestParsePSAManifest_Refusals(t *testing.T) {
	cases := []struct {
		name, manifest, want string
	}{
		{"unknown spec field", strings.Replace(psaManifest("a", "u"), "  owners:", "  client_secret: x\n  owners:", 1), "spec.client_secret is not a field"},
		{"unknown top-level field", "status: ready\n" + psaManifest("a", "u"), "status is not a field"},
		{"server-managed metadata field", strings.Replace(psaManifest("a", "u"), "  name: a\n", "  name: a\n  repository_id: r9\n", 1), "metadata.repository_id is not a field"},
		{"wrong apiVersion", strings.Replace(psaManifest("a", "u"), "hypershell.redhat.io/v1", "hypershell.redhat.io/v2", 1), "apiVersion must be"},
		{"duplicate owner", strings.Replace(psaManifest("a", "u"), "owners: [u]", "owners: [u, U]", 1), "more than once"},
		{"empty owners", strings.Replace(psaManifest("a", "u"), "owners: [u]", "owners: []", 1), "1 to 20"},
		{"credentials missing", strings.Replace(psaManifest("a", "u"), "  federated_credentials:", "  ignored_credentials:", 1), "spec.ignored_credentials is not a field"},
		{"unknown credential field", strings.Replace(psaManifest("a", "u"), "      provider:", "      secret: x\n      provider:", 1), "spec.federated_credentials[0].secret is not a field"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newPSAHarness(t, c.manifest)
			h.pass()
			if len(h.writer.creates) != 0 {
				t.Fatalf("creates = %v, want none", h.writer.creates)
			}
			if !strings.Contains(h.repo.GetStatus(), "invalid_manifest: ") || !strings.Contains(h.repo.GetStatus(), c.want) {
				t.Errorf("status = %q, want invalid_manifest naming %q", h.repo.GetStatus(), c.want)
			}
		})
	}
}

// Verifies: PLAT-PSA-27.01
func TestResolvePSACredentials_InvalidContent(t *testing.T) {
	cases := []struct {
		name, manifest, want string
	}{
		{"unknown provider", strings.Replace(psaManifest("a", "u"), "provider: github-actions", "provider: jenkins", 1), `provider "jenkins" is not a registered CIProvider`},
		{"undefined subject key", strings.Replace(psaManifest("a", "u"), "        repository:", "        actor: x\n        repository:", 1), "subject.actor is not a defined subject key"},
		{"bad credential name", strings.Replace(psaManifest("a", "u"), "- name: main", "- name: Main_1", 1), `credential "Main_1": name must be`},
		{"no credentials", strings.Replace(strings.Split(psaManifest("a", "u"), "    - name")[0], "federated_credentials:", "federated_credentials: []", 1), "1 to 20 credentials"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newPSAHarness(t, c.manifest)
			h.pass()
			if len(h.writer.creates) != 0 {
				t.Fatalf("creates = %v, want none", h.writer.creates)
			}
			if !strings.Contains(h.repo.GetStatus(), "invalid_content: ") || !strings.Contains(h.repo.GetStatus(), c.want) {
				t.Errorf("status = %q, want invalid_content naming %q", h.repo.GetStatus(), c.want)
			}
		})
	}
}

// Verifies: PLAT-PSA-27.09
func TestPSAImport_NoAdoptionOfExistingAccount(t *testing.T) {
	h := newPSAHarness(t, psaManifest("ci-bot", "user-a"))
	h.writer.createErr["ci-bot"] = refusal(codes.AlreadyExists, "name_taken", `platform service account "ci-bot" already exists`)
	h.pass()
	if len(h.writer.updates) != 0 || h.writer.byName("ci-bot") != nil {
		t.Error("the import adopted or changed the REST-created account")
	}
	want := `PlatformServiceAccount/ci-bot: name_taken: platform service account "ci-bot" already exists`
	if h.repo.GetStatus() != want {
		t.Errorf("status = %q, want %q", h.repo.GetStatus(), want)
	}
}

// Verifies: PLAT-PSA-27.08
func TestPSAImport_RemovedDeclarationIsPruned(t *testing.T) {
	h := newPSAHarness(t, psaSandboxTemplate)
	h.writer.seed("r1", "fullsend-hosted", "ready")
	other := "r2"
	h.writer.accounts["rest"] = &pb.PlatformServiceAccount{Id: "rest", Name: "fleet-bot", Status: "ready"}
	h.writer.accounts["foreign"] = &pb.PlatformServiceAccount{Id: "foreign", Name: "other-bot", Status: "ready", RepositoryId: &other}
	h.pass()
	if len(h.writer.deletes) != 1 || h.writer.deletes[0] != "fullsend-hosted" {
		t.Errorf("deletes = %v, want only fullsend-hosted", h.writer.deletes)
	}
	if h.repo.GetStatus() != "" {
		t.Errorf("status = %q, want empty", h.repo.GetStatus())
	}
}

// Verifies: PLAT-PSA-27.10
func TestPSAImport_RefusedPruneDisables(t *testing.T) {
	h := newPSAHarness(t, psaSandboxTemplate)
	h.writer.seed("r1", "fullsend-hosted", "ready")
	h.writer.deleteErr["fullsend-hosted"] = refusal(codes.FailedPrecondition, "prune_refused",
		`platform service account "fullsend-hosted" is the only owner of these gateways: fs-123`)
	h.pass()

	account := h.writer.byName("fullsend-hosted")
	if account == nil || account.GetStatus() != psaStatusDisabled {
		t.Fatalf("account = %+v, want it in place and disabled", account)
	}
	want := `PlatformServiceAccount/fullsend-hosted: prune_refused: platform service account "fullsend-hosted" is the only owner of these gateways: fs-123`
	if h.repo.GetStatus() != want {
		t.Errorf("status = %q, want %q", h.repo.GetStatus(), want)
	}
}

// Verifies: PLAT-PSA-27.16
func TestPSAImport_RefusedPruneRetriedWithoutSecondDisable(t *testing.T) {
	h := newPSAHarness(t, psaSandboxTemplate)
	h.writer.seed("r1", "fullsend-hosted", "ready")
	h.writer.deleteErr["fullsend-hosted"] = refusal(codes.FailedPrecondition, "prune_refused",
		`platform service account "fullsend-hosted" is the only owner of these gateways: fs-123`)
	h.pass()
	h.pass()
	if len(h.writer.deletes) != 2 {
		t.Errorf("deletes = %v, want the delete retried on the second pass", h.writer.deletes)
	}
	if len(h.writer.disables) != 1 {
		t.Errorf("disables = %v, want exactly one (no second disable of a disabled account)", h.writer.disables)
	}
	if len(h.repos.statusWrites) != 1 {
		t.Errorf("status writes = %d, want 1 (the unchanged report is not written again)", len(h.repos.statusWrites))
	}

	// fs-123 gets another owner: the next pass deletes the account and clears the report.
	delete(h.writer.deleteErr, "fullsend-hosted")
	h.pass()
	if h.writer.byName("fullsend-hosted") != nil {
		t.Error("fullsend-hosted was not deleted after the refusal went away")
	}
	if h.repo.GetStatus() != "" {
		t.Errorf("status = %q, want empty after the prune succeeded", h.repo.GetStatus())
	}
}

// Another Repository with the same normalized url does not stop the PSA
// import of the import holder: the holder's account is created, an undeclared
// account is pruned, and the status reports nothing. The API server decides the
// import holder (import_allowed and the import gate), so the control plane has
// no url-shared refusal.
// Verifies: PLAT-DATA-44.10
func TestPSAImport_DuplicateRepositoryDoesNotStopHolder(t *testing.T) {
	h := newPSAHarness(t, psaManifest("fullsend-hosted", "jsell-rh"))
	duplicate := &pb.Repository{Metadata: &pb.ObjectReference{Id: "r2"}, Url: "https://GitHub.com/openshift-online/hypershell.git"}
	h.repos.repos = []*pb.Repository{h.repo, duplicate}
	h.writer.seed("r1", "old-bot", "ready")
	h.pass()

	if h.writer.byName("fullsend-hosted") == nil {
		t.Fatal("the holder's account was not imported while a duplicate exists")
	}
	if !slices.Contains(h.writer.deletes, "old-bot") {
		t.Errorf("deletes = %v, want the undeclared old-bot pruned while a duplicate exists", h.writer.deletes)
	}
	if h.repo.GetStatus() != "" {
		t.Errorf("status = %q, want no report for the duplicate", h.repo.GetStatus())
	}
}

// A registration that may not import (it is not the import holder, or in
// enforce it is not Verified) creates, changes, prunes, and disables nothing,
// also for an account and a resource it imported earlier that its root no
// longer declares; each declared account is reported. Once the API server
// allows its import, the next pass imports and prunes as usual.
// Verifies: PLAT-DATA-44.10, PLAT-PSA-27, PLAT-DATT-01.05
func TestPSAImport_RefusedRepositoryImportsAndPrunesNothing(t *testing.T) {
	h := newPSAHarness(t, psaManifest("fullsend-hosted", "jsell-rh"))
	// A Pending registration that is not the import holder: it is read, so
	// each declared account is reported. A Superseded or Expired registration
	// gets no forge read at all (CTRL-CORE-06, "Verification reads").
	h.repo.ImportSource = "none"
	h.repo.ImportAllowed = false
	h.repo.VerificationState = "Pending"
	h.writer.seed("r1", "old-bot", "ready")
	oldTrust := ResourceRef{Kind: "CITrust", Name: "old-trust", ID: "ct-1"}
	h.writer.owned["r1"] = map[ResourceRef]RenderedResource{oldTrust: {Kind: "CITrust", Name: "old-trust"}}
	h.pass()

	if len(h.writer.creates)+len(h.writer.updates)+len(h.writer.deletes)+len(h.writer.disables) != 0 {
		t.Fatalf("PSA writes = creates %v updates %v deletes %v disables %v, want none",
			h.writer.creates, h.writer.updates, h.writer.deletes, h.writer.disables)
	}
	if len(h.writer.upserts) != 0 || len(h.writer.fakeImportWriter.deletes) != 0 {
		t.Fatalf("ext writes = upserts %v deletes %v, want none", h.writer.upserts, h.writer.fakeImportWriter.deletes)
	}
	lines := h.statusLines()
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "PlatformServiceAccount/fullsend-hosted: repository_not_verified: ") {
		t.Fatalf("status = %q, want one repository_not_verified report for fullsend-hosted", h.repo.GetStatus())
	}

	h.repo.ImportSource = "legacy"
	h.repo.ImportAllowed = true
	h.repo.VerificationState = "Pending"
	h.pass()
	if h.writer.byName("fullsend-hosted") == nil {
		t.Fatal("the account was not imported once the import was allowed")
	}
	if !slices.Contains(h.writer.deletes, "old-bot") {
		t.Errorf("deletes = %v, want the undeclared old-bot pruned once the import was allowed", h.writer.deletes)
	}
	if h.repo.GetStatus() != "" {
		t.Errorf("status = %q, want the report removed", h.repo.GetStatus())
	}
}

// An API server that predates Repository verification sends no import_source;
// the import keeps its earlier behavior during the rolling upgrade.
// Verifies: PLAT-PSA-27, PLAT-DATT-01.05
func TestPSAImport_NoImportSourceKeepsImporting(t *testing.T) {
	h := newPSAHarness(t, psaManifest("fullsend-hosted", "jsell-rh"))
	h.pass()
	if h.writer.byName("fullsend-hosted") == nil {
		t.Fatal("the account was not imported from a Repository with no import_source")
	}
}

// An empty optional field is unset, as the API server stores it, so a re-run
// makes no update.
// Verifies: PLAT-PSA-27.01
func TestPSAImport_EmptyOptionalFieldMakesNoUpdate(t *testing.T) {
	h := newPSAHarness(t, strings.Replace(psaManifest("fullsend-hosted", "jsell-rh"), "  name: fullsend-hosted\n", "  name: fullsend-hosted\n  description: \"\"\n", 1))
	h.pass()
	if account := h.writer.byName("fullsend-hosted"); account == nil || account.Description != nil {
		t.Fatalf("account = %+v, want it created with no description", account)
	}
	if err := h.r.reconcileRepository(context.Background(), h.repo, passOptions{force: true}); err != nil {
		t.Fatalf("forced reconcile error = %v", err)
	}
	if len(h.writer.updates) != 0 {
		t.Errorf("updates = %v, want none", h.writer.updates)
	}
}

// A repository-authored name cannot add a status line or a control character.
// Verifies: PLAT-PSA-27
func TestFormatPSAStatus_OneLinePerReport(t *testing.T) {
	got := formatPSAStatus([]psaReport{{Name: "bad\nPlatformServiceAccount/x", Reason: "invalid_manifest", Detail: "key \x1b[31mred"}}, nil)
	want := "PlatformServiceAccount/bad PlatformServiceAccount/x: invalid_manifest: key [31mred"
	if got != want {
		t.Errorf("formatPSAStatus() = %q, want %q", got, want)
	}
}

// A refused prune of an account whose disable is recorded but still converging
// (status degraded, disabled_at set) does not call the disable again.
// Verifies: PLAT-PSA-27.16
func TestPSAImport_RefusedPruneSkipsRecordedDisable(t *testing.T) {
	h := newPSAHarness(t, psaSandboxTemplate)
	h.writer.seed("r1", "fullsend-hosted", "degraded").DisabledAt = timestamppb.Now()
	h.writer.deleteErr["fullsend-hosted"] = refusal(codes.FailedPrecondition, "prune_refused", "only owner of fs-123")
	h.pass()
	if len(h.writer.disables) != 0 {
		t.Errorf("disables = %v, want none for an account with disabled_at set", h.writer.disables)
	}
}

// Verifies: PLAT-PSA-27.11
func TestPSAImport_NonDefaultBranchRefused(t *testing.T) {
	h := newPSAHarness(t, psaManifest("fullsend-hosted", "user-x"), psaSandboxTemplate)
	branch := "user-x-branch"
	h.repo.DefaultBranch = &branch
	h.pass()

	if len(h.writer.creates) != 0 || h.writer.byName("fullsend-hosted") != nil {
		t.Errorf("creates = %v, want no account from a non-default branch", h.writer.creates)
	}
	lines := h.statusLines()
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "PlatformServiceAccount/fullsend-hosted: not_default_branch_root: ") ||
		!strings.Contains(lines[0], `"user-x-branch"`) || !strings.Contains(lines[0], `"main"`) {
		t.Errorf("status = %q, want one not_default_branch_root report naming user-x-branch and main", h.repo.GetStatus())
	}
	if _, ok := h.writer.owned["r1"][ResourceRef{Kind: "SandboxTemplate", Name: "tmpl-1"}]; !ok {
		t.Error("the other importable Kinds on the branch were not imported")
	}
}

// Verifies: PLAT-PSA-27.12
func TestPSAImport_OutsideHypershellRootRefused(t *testing.T) {
	h := newPSAHarness(t, psaManifest("fixture-bot", "user-a"))
	h.writer.seed("r1", "fullsend-hosted", "ready")
	path := "tests/fixtures/hypershell"
	h.repo.ImportPath = &path
	h.pass()
	h.pass()

	if h.writer.writes() != 0 {
		t.Errorf("PSA writes = creates %v updates %v deletes %v disables %v, want none while import_path stays the same",
			h.writer.creates, h.writer.updates, h.writer.deletes, h.writer.disables)
	}
	if !strings.HasPrefix(h.repo.GetStatus(), "PlatformServiceAccount/fixture-bot: not_default_branch_root: ") ||
		!strings.Contains(h.repo.GetStatus(), path) {
		t.Errorf("status = %q, want not_default_branch_root naming %s", h.repo.GetStatus(), path)
	}
}

// Verifies: PLAT-PSA-27
func TestNormalizeImportPath(t *testing.T) {
	for in, want := range map[string]string{
		"":                   "",
		".hypershell":        ".hypershell",
		"./.hypershell/":     ".hypershell",
		"/.hypershell/":      ".hypershell",
		"tests/fixtures/hs/": "tests/fixtures/hs",
	} {
		if got := normalizeImportPath(in); got != want {
			t.Errorf("normalizeImportPath(%q) = %q, want %q", in, got, want)
		}
	}
	h := newPSAHarness(t, psaManifest("fullsend-hosted", "user-a"))
	path := "./.hypershell/"
	h.repo.ImportPath = &path
	h.pass()
	if h.writer.byName("fullsend-hosted") == nil || h.repo.GetStatus() != "" {
		t.Errorf("import_path %q is the .hypershell root; status = %q", path, h.repo.GetStatus())
	}
}

// Verifies: PLAT-PSA-27.13
func TestPSAImport_RestoredDisabledAccountStaysDisabled(t *testing.T) {
	h := newPSAHarness(t, psaSandboxTemplate)
	h.writer.seed("r1", "fullsend-hosted", "ready")
	h.writer.deleteErr["fullsend-hosted"] = refusal(codes.FailedPrecondition, "prune_refused", "only owner of fs-123")
	h.pass()
	if h.repo.GetStatus() == "" {
		t.Fatal("setup: the refused prune was not reported")
	}

	h.setDocs(psaManifest("fullsend-hosted", "jsell-rh"), psaSandboxTemplate)
	h.fetcher.revision = "sha-2"
	h.pass()
	account := h.writer.byName("fullsend-hosted")
	if len(h.writer.updates) != 1 || account.GetOwners()[0] != "jsell-rh" {
		t.Errorf("updates = %v owners = %v, want the declared fields converged", h.writer.updates, account.GetOwners())
	}
	if account.GetStatus() != psaStatusDisabled {
		t.Errorf("status = %q, want the account to stay disabled", account.GetStatus())
	}
	if h.repo.GetStatus() != "" {
		t.Errorf("repository status = %q, want the prune_refused report removed", h.repo.GetStatus())
	}
}

// Verifies: PLAT-PSA-27.14
func TestPSAImport_ReportWrittenOnceAndRemoved(t *testing.T) {
	h := newPSAHarness(t, psaManifest("ci-bot", "user-a"), psaManifest("fullsend-hosted", "user-a"))
	h.writer.createErr["ci-bot"] = refusal(codes.AlreadyExists, "name_taken", `platform service account "ci-bot" already exists`)
	h.pass()
	lines := h.statusLines()
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "PlatformServiceAccount/ci-bot: name_taken: ") {
		t.Fatalf("status = %q, want the one ci-bot name_taken line", h.repo.GetStatus())
	}
	if h.writer.byName("fullsend-hosted") == nil {
		t.Fatal("fullsend-hosted was not imported")
	}

	// Unchanged repository state: the content is read again, no account changes,
	// and the unchanged status is not written again.
	h.pass()
	if h.fetcher.fetchCount != 2 {
		t.Errorf("fetchCount = %d, want 2 (a pass with a report is not a successful import)", h.fetcher.fetchCount)
	}
	if len(h.writer.updates) != 0 || len(h.writer.deletes) != 0 || h.writer.byName("ci-bot") != nil {
		t.Errorf("second pass changed an account: updates=%v deletes=%v", h.writer.updates, h.writer.deletes)
	}
	if len(h.repos.statusWrites) != 1 {
		t.Errorf("status writes = %d, want 1", len(h.repos.statusWrites))
	}

	// The REST-created ci-bot is deleted: the next pass imports it and clears the status.
	delete(h.writer.createErr, "ci-bot")
	h.pass()
	if h.writer.byName("ci-bot") == nil {
		t.Error("ci-bot was not imported after the conflict went away")
	}
	if h.repo.GetStatus() != "" || len(h.repos.statusWrites) != 2 {
		t.Errorf("status = %q after %d writes, want the empty string written once more", h.repo.GetStatus(), len(h.repos.statusWrites))
	}
}

// Verifies: PLAT-PSA-27.15
func TestPSAImport_ForgeDefaultUnreadable(t *testing.T) {
	h := newPSAHarness(t, psaManifest("fullsend-hosted", "jsell-rh"), psaSandboxTemplate)
	h.writer.seed("r1", "fullsend-hosted", "ready")
	h.writer.seed("r1", "old-bot", "ready")
	h.fetcher.forgeErr = errors.New("github API returned 502: bad gateway")
	h.pass()

	if h.writer.writes() != 0 {
		t.Errorf("PSA writes = creates %v updates %v deletes %v disables %v, want none",
			h.writer.creates, h.writer.updates, h.writer.deletes, h.writer.disables)
	}
	want := `PlatformServiceAccount/fullsend-hosted: not_default_branch_root: the import read branch "main" at path ".hypershell", and the forge default branch could not be read`
	if h.repo.GetStatus() != want {
		t.Errorf("status = %q, want %q", h.repo.GetStatus(), want)
	}
	if strings.Contains(h.repo.GetStatus(), "502") {
		t.Error("the report leaked the forge error")
	}
	if _, ok := h.writer.owned["r1"][ResourceRef{Kind: "SandboxTemplate", Name: "tmpl-1"}]; !ok {
		t.Error("the other importable Kinds were not imported")
	}
}

// Verifies: PLAT-PSA-27
func TestPSAImport_ForgeDefaultReadOnUnchangedRevision(t *testing.T) {
	h := newPSAHarness(t, psaManifest("fullsend-hosted", "jsell-rh"))
	h.pass()
	if h.writer.byName("fullsend-hosted") == nil {
		t.Fatal("setup: fullsend-hosted was not imported")
	}
	// Same branch head, same forge default: the forge is read, the content is not.
	h.pass()
	if h.fetcher.fetchCount != 1 || h.fetcher.forgeCount != 2 {
		t.Errorf("fetchCount = %d forgeCount = %d, want 1 and 2", h.fetcher.fetchCount, h.fetcher.forgeCount)
	}
	// The forge default moves away from the branch the import reads: the
	// unchanged head revision no longer skips the pass, and refusal 7 is reported.
	h.fetcher.forgeBranch = "trunk"
	h.pass()
	if h.fetcher.fetchCount != 2 {
		t.Errorf("fetchCount = %d, want a full read after the forge default changed", h.fetcher.fetchCount)
	}
	if !strings.Contains(h.repo.GetStatus(), "not_default_branch_root") || !strings.Contains(h.repo.GetStatus(), `"trunk"`) {
		t.Errorf("status = %q, want not_default_branch_root naming trunk", h.repo.GetStatus())
	}
	if len(h.writer.deletes) != 0 || len(h.writer.disables) != 0 {
		t.Error("refusal 7 pruned or disabled an account")
	}
}

// A pass that cannot render the content keeps the reports of an earlier pass
// only while the import is refused; for an allowed import the content line
// replaces them (PLAT-PSA-27, "Content line" and "Refused import").
// Verifies: PLAT-PSA-27, PLAT-PSA-27.26
func TestPSAImport_StatusWhenContentUnreadable(t *testing.T) {
	h := newPSAHarness(t, psaManifest("ci-bot", "user-a"))
	h.writer.createErr["ci-bot"] = refusal(codes.AlreadyExists, "name_taken", "taken")
	h.pass()
	before := h.repo.GetStatus()
	h.fetcher.fsys = inMemFS(t, map[string]string{"/kustomization.yaml": "resources: [missing.yaml]\n"})
	delete(h.writer.createErr, "ci-bot")

	// Refused: the value stays unchanged.
	h.repo.ImportSource = importSourceLegacy
	h.repo.ImportAllowed = false
	if err := h.passErr(); err == nil {
		t.Fatal("reconcile of an unrenderable subtree returned no error")
	}
	if len(h.repos.statusWrites) != 1 || h.repo.GetStatus() != before {
		t.Errorf("status writes = %d, status = %q; a refused pass that cannot render must leave the status unchanged", len(h.repos.statusWrites), h.repo.GetStatus())
	}

	// Allowed: the content line replaces the report of the earlier pass.
	h.repo.ImportAllowed = true
	if err := h.passErr(); err == nil {
		t.Fatal("reconcile of an unrenderable subtree returned no error")
	}
	if len(h.repos.statusWrites) != 2 || !strings.HasPrefix(h.repo.GetStatus(), "Repository: import_error: render failed: ") {
		t.Errorf("status writes = %d, status = %q; an allowed pass that cannot render must write the content line", len(h.repos.statusWrites), h.repo.GetStatus())
	}
}

// Verifies: PLAT-PSA-27
//
// A failed list of the owned accounts is an import error: the pass writes no
// account, and its phase line replaces the reason of an earlier pass and is the
// only line (PLAT-PSA-27, "Import errors").
func TestPSAImport_ListFailureWritesPhaseLine(t *testing.T) {
	h := newPSAHarness(t, psaManifest("ci-bot", "user-a"))
	h.writer.seed("r1", "old-bot", "ready")
	h.repo.Status = strPtrTest("PlatformServiceAccount/ci-bot: name_taken: taken")
	h.writer.listErr = status.Error(codes.Unavailable, "realm directory unavailable")
	if err := h.passErr(); err == nil {
		t.Fatal("reconcile returned no error for a failed account list")
	}
	if h.writer.writes() != 0 {
		t.Errorf("PSA writes = creates %v updates %v deletes %v disables %v, want none",
			h.writer.creates, h.writer.updates, h.writer.deletes, h.writer.disables)
	}
	want := "PlatformServiceAccount: import_error: list owned accounts failed (Unavailable): realm directory unavailable"
	if h.repo.GetStatus() != want {
		t.Errorf("status = %q, want %q", h.repo.GetStatus(), want)
	}
}

// Verifies: PLAT-PSA-27
//
// A Repository that declares no account still reports a failed list: the
// status must not hide a failed pass.
func TestPSAImport_ListFailureWithoutDeclarations(t *testing.T) {
	h := newPSAHarness(t, psaSandboxTemplate)
	h.writer.listErr = status.Error(codes.DeadlineExceeded, "context deadline exceeded")
	if err := h.passErr(); err == nil {
		t.Fatal("reconcile returned no error for a failed account list")
	}
	want := "PlatformServiceAccount: import_error: list owned accounts failed (DeadlineExceeded): context deadline exceeded"
	if h.repo.GetStatus() != want {
		t.Errorf("status = %q, want %q", h.repo.GetStatus(), want)
	}
}

func strPtrTest(s string) *string { return &s }

// Verifies: PLAT-PSA-27
func TestFormatPSAStatus(t *testing.T) {
	got := formatPSAStatus([]psaReport{
		{Name: "zeta", Reason: "name_taken", Detail: "z"},
		{Name: "alpha", Reason: "prune_refused", Detail: "line one\nline two"},
		{Name: "alpha", Reason: "invalid_owner", Detail: "a"},
	}, nil)
	want := "PlatformServiceAccount/alpha: invalid_owner: a\n" +
		"PlatformServiceAccount/alpha: prune_refused: line one line two\n" +
		"PlatformServiceAccount/zeta: name_taken: z"
	if got != want {
		t.Errorf("formatPSAStatus() = %q, want %q", got, want)
	}
	if formatPSAStatus(nil, nil) != "" {
		t.Error("no report must format as the empty string")
	}
}

// ---- CTRL-CORE-06 ----

// Verifies: CTRL-CORE-06.13
func TestHandle_StatusWriteDoesNotRepeatImport(t *testing.T) {
	h := newPSAHarness(t, psaManifest("ci-bot", "user-a"))
	h.writer.createErr["ci-bot"] = refusal(codes.AlreadyExists, "name_taken", "taken")
	h.pass()
	if h.repo.GetStatus() == "" {
		t.Fatal("setup: the refusal was not reported")
	}
	// The cause goes away; the next pass imports ci-bot and empties the status.
	delete(h.writer.createErr, "ci-bot")
	h.pass()
	if h.repo.GetStatus() != "" {
		t.Fatalf("setup: status = %q, want empty", h.repo.GetStatus())
	}
	fetches, writes, statusWrites := h.fetcher.fetchCount, h.writer.writes(), len(h.repos.statusWrites)

	// The update event of that status write is not a content change.
	event := watcher.Event[*pb.Repository]{Type: watcher.EventUpdated, Resource: h.repo}
	if err := h.r.Handle(context.Background(), event); err != nil {
		t.Fatalf("Handle error = %v", err)
	}
	if h.fetcher.fetchCount != fetches || h.writer.writes() != writes || len(h.repos.statusWrites) != statusWrites {
		t.Errorf("status event: fetches %d->%d, writes %d->%d, status writes %d->%d; want no full read and no write",
			fetches, h.fetcher.fetchCount, writes, h.writer.writes(), statusWrites, len(h.repos.statusWrites))
	}

	// An update event that changes default_branch forces a full read.
	changed := psaRepo()
	branch := "release"
	changed.DefaultBranch = &branch
	changed.Status = h.repo.Status
	if err := h.r.Handle(context.Background(), watcher.Event[*pb.Repository]{Type: watcher.EventUpdated, Resource: changed}); err != nil {
		t.Fatalf("Handle error = %v", err)
	}
	if h.fetcher.fetchCount != fetches+1 {
		t.Errorf("default_branch event fetchCount = %d, want %d", h.fetcher.fetchCount, fetches+1)
	}
}

// Verifies: CTRL-CORE-06.13
func TestHandle_UpdateWithoutRecordForcesRead(t *testing.T) {
	h := newPSAHarness(t, psaSandboxTemplate)
	h.pass()
	// A fresh reconciler (a restart) has no record of the earlier fields.
	h.r = newReconciler(h.repos, &fakeResolver{token: "t"}, h.fetcher, h.writer)
	h.r.recordRevision("r1", "sha-1", contentKey(h.repo))
	if err := h.r.Handle(context.Background(), watcher.Event[*pb.Repository]{Type: watcher.EventUpdated, Resource: h.repo}); err != nil {
		t.Fatalf("Handle error = %v", err)
	}
	if h.fetcher.fetchCount != 2 {
		t.Errorf("fetchCount = %d, want 2 (no record of the earlier fields counts as a change)", h.fetcher.fetchCount)
	}
}

// ---- GitHub forge default branch ----

// Verifies: PLAT-PSA-27.11
func TestGitHubSubtreeFetcher_ForgeDefaultBranch(t *testing.T) {
	var pathSeen, authSeen string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pathSeen, authSeen = r.URL.Path, r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"full_name":"openshift-online/hypershell","default_branch":"main"}`))
	}))
	defer srv.Close()
	f := NewGitHubSubtreeFetcher(srv.Client(), srv.URL)
	branch, err := f.ForgeDefaultBranch(context.Background(), psaRepo(), "tok")
	if err != nil {
		t.Fatalf("ForgeDefaultBranch() error = %v", err)
	}
	if branch != "main" || pathSeen != "/repos/openshift-online/hypershell" || authSeen != "Bearer tok" {
		t.Errorf("branch = %q path = %q auth = %q", branch, pathSeen, authSeen)
	}

	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{}`))
	}))
	defer empty.Close()
	if _, err := NewGitHubSubtreeFetcher(empty.Client(), empty.URL).ForgeDefaultBranch(context.Background(), psaRepo(), ""); err == nil {
		t.Error("an empty default_branch must be an error")
	}
}

// ---- writer ----

// Verifies: PLAT-PSA-28
func TestPSARefusal_ReadsErrorInfo(t *testing.T) {
	reason, message, ok := psaRefusal(refusal(codes.InvalidArgument, "invalid_owner", `owner "x" is a service account`))
	if !ok || reason != "invalid_owner" || message != `owner "x" is a service account` {
		t.Errorf("psaRefusal() = %q, %q, %v", reason, message, ok)
	}
	if _, _, ok := psaRefusal(status.Error(codes.Unavailable, "realm directory unavailable")); ok {
		t.Error("a status without ErrorInfo is not a refusal")
	}
	other, _ := status.New(codes.InvalidArgument, "x").WithDetails(&errdetails.ErrorInfo{Domain: "other", Reason: "invalid_owner"})
	if _, _, ok := psaRefusal(other.Err()); ok {
		t.Error("an ErrorInfo of another domain is not a refusal")
	}
}

// ---- PLAT-PSA-27, "Import errors" ----

// psaManifestWithoutOwners declares an account that breaks PLAT-PSA-26.
func psaManifestWithoutOwners(name string) string {
	return fmt.Sprintf(`apiVersion: hypershell.redhat.io/v1
kind: PlatformServiceAccount
metadata:
  name: %s
spec:
  federated_credentials:
    - name: main
      provider: github-actions
      subject:
        repository: openshift-online/hypershell
`, name)
}

// Verifies: PLAT-PSA-27.18
func TestPSAImport_CIProviderRegistryUnreadable(t *testing.T) {
	h := newPSAHarness(t, psaManifest("fullsend-hosted", "user-a"), psaManifestWithoutOwners("ci-bot"))
	// The production writer wraps the registry error; the line keeps only the
	// gRPC status message, not the chain of wrapped errors.
	h.writer.providersErr = fmt.Errorf("list CI providers: %w", status.Error(codes.DeadlineExceeded, "context deadline exceeded"))
	if err := h.passErr(); err == nil {
		t.Fatal("reconcile returned no error for an unreadable CIProvider registry")
	}
	lines := h.statusLines()
	if len(lines) != 2 ||
		lines[0] != "PlatformServiceAccount: import_error: list CI providers failed (DeadlineExceeded): context deadline exceeded" ||
		lines[1] != "PlatformServiceAccount/ci-bot: invalid_manifest: spec.owners is required" {
		t.Errorf("status = %q, want the list CI providers phase line, then the ci-bot invalid_manifest line", h.repo.GetStatus())
	}
	if len(h.writer.creates) != 0 || len(h.writer.updates) != 0 {
		t.Errorf("creates = %v updates = %v, want no write for fullsend-hosted", h.writer.creates, h.writer.updates)
	}
}

// Verifies: PLAT-PSA-27
//
// A failed registry read stops every later declaration, but the pass reads the
// registry once and writes one phase line for it.
func TestPSAImport_CIProviderFailureIsOnePhaseLine(t *testing.T) {
	h := newPSAHarness(t, psaManifest("alpha-bot", "user-a"), psaManifest("beta-bot", "user-a"))
	h.writer.providersErr = status.Error(codes.Unavailable, "")
	if err := h.passErr(); err == nil {
		t.Fatal("reconcile returned no error for an unreadable CIProvider registry")
	}
	if h.writer.providerLists != 1 {
		t.Errorf("ListCIProviders calls = %d, want 1", h.writer.providerLists)
	}
	want := "PlatformServiceAccount: import_error: list CI providers failed (Unavailable)"
	if h.repo.GetStatus() != want {
		t.Errorf("status = %q, want %q (an empty message adds no suffix)", h.repo.GetStatus(), want)
	}
}

// Verifies: PLAT-PSA-27.20
func TestPSAImport_ImportErrorMessageHoldsNoSecret(t *testing.T) {
	h := newPSAHarness(t, psaManifest("fullsend-hosted", "user-a"))
	planted := "token=s3cr3t-value Bearer abc.def dial tcp 10.0.0.5:9000 hypershell-api.hypershell.svc " +
		strings.Repeat("filler ", 1000/len("filler ")+1)
	h.writer.createErr["fullsend-hosted"] = status.Error(codes.Internal, planted)
	if err := h.passErr(); err == nil {
		t.Fatal("reconcile returned no error for a failed create")
	}
	line := h.repo.GetStatus()
	prefix := "PlatformServiceAccount/fullsend-hosted: import_error: create failed (Internal): "
	if !strings.HasPrefix(line, prefix) || strings.Contains(line, "\n") {
		t.Fatalf("status = %q, want one import_error line with prefix %q", line, prefix)
	}
	for _, leak := range []string{"s3cr3t-value", "abc.def", "10.0.0.5", "9000", "hypershell-api.hypershell.svc"} {
		if strings.Contains(line, leak) {
			t.Errorf("status %q contains %q", line, leak)
		}
	}
	message := strings.TrimPrefix(line, prefix)
	if n := len([]rune(message)); n > importErrorMessageMax || !strings.HasSuffix(message, "...") {
		t.Errorf("message has %d code points and suffix %q, want at most %d ending with ...", n, message[len(message)-3:], importErrorMessageMax)
	}
}

// Verifies: PLAT-PSA-27.21
func TestPSAImport_RefusalKeepsReasonCode(t *testing.T) {
	h := newPSAHarness(t, psaManifest("fullsend-hosted", "ghost"))
	h.writer.createErr["fullsend-hosted"] = refusal(codes.InvalidArgument, "invalid_owner",
		`owner "ghost" does not exist in the identity directory`)
	h.pass()
	want := `PlatformServiceAccount/fullsend-hosted: invalid_owner: owner "ghost" does not exist in the identity directory`
	if h.repo.GetStatus() != want {
		t.Errorf("status = %q, want %q", h.repo.GetStatus(), want)
	}
	if strings.Contains(h.repo.GetStatus(), "import_error") {
		t.Error("a refusal was written as an import_error")
	}
}

// Verifies: PLAT-PSA-27
//
// Each failed account call names its operation; an error without a gRPC
// status has the code Unknown and its text as the message.
func TestPSAImport_AccountImportErrorOperations(t *testing.T) {
	h := newPSAHarness(t, psaManifest("ci-bot", "user-b"), psaSandboxTemplate)
	h.writer.seed("r1", "ci-bot", "ready")
	h.writer.seed("r1", "old-bot", "ready")
	h.writer.seed("r1", "stuck-bot", "ready")
	h.writer.updateErr["ci-bot"] = errors.New("connection reset by peer")
	h.writer.deleteErr["old-bot"] = status.Error(codes.Unavailable, "database is starting")
	h.writer.deleteErr["stuck-bot"] = refusal(codes.FailedPrecondition, "prune_refused", "sole owner of fs-1")
	h.writer.disableErr["stuck-bot"] = status.Error(codes.Aborted, "retry")
	if err := h.passErr(); err == nil {
		t.Fatal("reconcile returned no error for failed account calls")
	}
	want := "PlatformServiceAccount/ci-bot: import_error: update failed (Unknown): connection reset by peer\n" +
		"PlatformServiceAccount/old-bot: import_error: delete failed (Unavailable): database is starting\n" +
		"PlatformServiceAccount/stuck-bot: import_error: disable failed (Aborted): retry\n" +
		"PlatformServiceAccount/stuck-bot: prune_refused: sole owner of fs-1"
	if h.repo.GetStatus() != want {
		t.Errorf("status =\n%s\nwant\n%s", h.repo.GetStatus(), want)
	}
}

// Verifies: PLAT-PSA-27.22
//
// A control-plane failure before the first call is a phase line with the
// operation it stops and the code Unknown.
func TestPSAImport_WriterWithoutPSACapability(t *testing.T) {
	repos := &fakeRepoClient{}
	fetcher := &fakeForgeFetcher{fakeConditionalFetcher: fakeConditionalFetcher{fsys: psaFS(t, psaManifest("ci-bot", "user-a")), root: "/", revision: "sha-1"}, forgeBranch: "main"}
	r := newReconciler(repos, &fakeResolver{token: "t"}, fetcher, newFakeImportWriter())
	repo := psaRepo()
	repo.Status = strPtrTest("PlatformServiceAccount/ci-bot: invalid_owner: old")
	if err := r.reconcileRepository(context.Background(), repo, passOptions{}); err == nil {
		t.Fatal("reconcile returned no error for a writer that cannot write the Kind")
	}
	if len(repos.statusWrites) != 1 {
		t.Fatalf("status writes = %d, want 1", len(repos.statusWrites))
	}
	want := "PlatformServiceAccount: import_error: list owned accounts failed (Unknown): the import writer cannot write PlatformServiceAccount"
	if got := repos.statusWrites[0].GetStatus(); got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
}

// Verifies: PLAT-PSA-27
func TestFormatPSAStatus_ImportErrors(t *testing.T) {
	got := formatPSAStatus(
		[]psaReport{{Name: "beta", Reason: "name_taken", Detail: "taken"}, {Name: "alpha", Reason: "invalid_owner", Detail: "x"}},
		[]psaImportError{
			{Name: "beta", Operation: psaOpCreate, Code: codes.Unavailable, Message: "down"},
			{Operation: psaOpListOwnedAccounts, Code: codes.Unknown},
			{Operation: psaOpListCIProviders, Code: codes.DeadlineExceeded, Message: "slow"},
		})
	want := "PlatformServiceAccount: import_error: list CI providers failed (DeadlineExceeded): slow\n" +
		"PlatformServiceAccount: import_error: list owned accounts failed (Unknown)\n" +
		"PlatformServiceAccount/alpha: invalid_owner: x\n" +
		"PlatformServiceAccount/beta: import_error: create failed (Unavailable): down\n" +
		"PlatformServiceAccount/beta: name_taken: taken"
	if got != want {
		t.Errorf("formatPSAStatus() =\n%s\nwant\n%s", got, want)
	}
}

// Verifies: PLAT-PSA-27.20
func TestSanitizeImportErrorMessage(t *testing.T) {
	jwt := "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ4In0.c2lnbmF0dXJl"
	for _, c := range []struct {
		name, in, want string
		leaks          []string
	}{
		{name: "plain message stays", in: "realm directory unavailable", want: "realm directory unavailable"},
		{name: "one line", in: "first\nsecond\r\n\tthird \x1b[0m", want: "first second third [0m"},
		{name: "url", in: "Post https://user:pw@keycloak.example.com/realms/x?code=1 failed", want: "Post [redacted] failed"},
		{name: "bearer and basic end at white space", in: "Bearer abc.def and basic dXNlcjpwdw== sent", want: "Bearer [redacted] and basic [redacted] sent"},
		{name: "jwt", in: "token " + jwt + " expired", want: "token [redacted] expired", leaks: []string{"eyJ"}},
		{name: "secret key value pairs", in: `token=s3cr3t client_secret: hunter2 Password=pw "api_key":"k1" authorization: x`, want: `token=[redacted] client_secret: [redacted] Password=[redacted] "api_key":[redacted] authorization: [redacted]`},
		{name: "ipv4 with port", in: "dial tcp 10.0.0.5:9000: refused, from 192.168.1.1", want: "dial tcp [redacted]: refused, from [redacted]"},
		{name: "ipv6", in: "dial [fd00::1]:5432 and 2001:db8::8a2e:370:7334 down", want: "dial [redacted] and [redacted] down"},
		{name: "host with port", in: "connect postgres:5432 and db.example.com:443 failed", want: "connect [redacted] and [redacted] failed"},
		{name: "internal host names", in: "lookup hypershell-api.hypershell.svc and api.svc.cluster.local and vm.corp.internal", want: "lookup [redacted] and [redacted] and [redacted]"},
		{name: "long run", in: "key AAAAB3NzaC1yc2EAAAADAQABAAABAQC7 used", want: "key [redacted] used"},
		{name: "timestamps and codes stay", in: "at 12:30:45 code 13", want: "at 12:30:45 code 13"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := sanitizeImportErrorMessage(c.in)
			if got != c.want {
				t.Errorf("sanitizeImportErrorMessage(%q) = %q, want %q", c.in, got, c.want)
			}
			for _, leak := range c.leaks {
				if strings.Contains(got, leak) {
					t.Errorf("result %q contains %q", got, leak)
				}
			}
		})
	}
}

// Verifies: PLAT-PSA-27.20
func TestSanitizeImportErrorMessage_Cut(t *testing.T) {
	exact := strings.Repeat("é", importErrorMessageMax)
	if got := sanitizeImportErrorMessage(exact); got != exact {
		t.Errorf("a message of exactly %d code points was changed", importErrorMessageMax)
	}
	long := strings.Repeat("é", importErrorMessageMax+1)
	got := sanitizeImportErrorMessage(long)
	if n := len([]rune(got)); n != importErrorMessageMax || !strings.HasSuffix(got, "...") {
		t.Errorf("cut message has %d code points, want %d ending with ...", n, importErrorMessageMax)
	}
	// Redaction runs before the cut, so a secret across the limit never leaves
	// a partial value.
	secret := strings.Repeat("a ", 145) + "token=" + strings.Repeat("s", 40)
	if got := sanitizeImportErrorMessage(secret); strings.Contains(got, "ssss") {
		t.Errorf("cut message %q holds part of the secret", got)
	}
}

// Verifies: PLAT-PSA-27.23
func TestPSAImport_RedactedValuesEndAtWhiteSpace(t *testing.T) {
	h := newPSAHarness(t, psaManifest("fullsend-hosted", "user-a"))
	h.writer.createErr["fullsend-hosted"] = status.Error(codes.Unavailable,
		"token=s3cr3t-value Bearer abc.def client_secret: hunter2 retry later")
	if err := h.passErr(); err == nil {
		t.Fatal("reconcile returned no error for a failed create")
	}
	want := "PlatformServiceAccount/fullsend-hosted: import_error: create failed (Unavailable): " +
		"token=[redacted] Bearer [redacted] client_secret: [redacted] retry later"
	if h.repo.GetStatus() != want {
		t.Errorf("status = %q, want %q", h.repo.GetStatus(), want)
	}
}
