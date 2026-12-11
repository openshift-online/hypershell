package reconciler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/cli/pkg/kustomize"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
	"sigs.k8s.io/kustomize/kyaml/filesys"
)

// ImportableKinds is the canonical set of Kinds the RepositoryReconciler imports
// from a `.hypershell` root, defined in data-model.spec.md ("Declarative
// `.hypershell` Import"): exactly nine. It is a SUBSET of the Kinds `hsctl apply`
// accepts; `hsctl apply` also accepts platform-admin Kinds (ManagedCluster, Role,
// RoleBinding) that are NOT importable through a Repository. `Repository` itself is
// explicitly EXCLUDED so that importing one repository cannot register further
// repositories (recursive/transitive import). `CIProvider` is also EXCLUDED: it is a
// platform-wide registration authored over HTTP by a ci-federation:admin, not
// repository-owned (data-model.spec.md PLAT-DATA-25). `PlatformServiceAccount` is
// written by its own phase (repository_psa_import.go, PLAT-PSA-27), not by UpsertAll.
var ImportableKinds = map[string]struct{}{
	"AgentRuntime":           {},
	"SandboxTemplate":        {},
	"ProviderSpec":           {},
	"ProviderBinding":        {},
	"InferenceRoute":         {},
	"SecretSource":           {},
	"Gateway":                {},
	"CITrust":                {},
	"PlatformServiceAccount": {},
}

// isImportableKind reports whether kind is one of the canonical importable Kinds.
// Repository and the platform-admin Kinds (ManagedCluster, Role, RoleBinding) are
// deliberately absent, so a `.hypershell` root that declares them is ignored by
// the import rather than upserted.
func isImportableKind(kind string) bool {
	_, ok := ImportableKinds[kind]
	return ok
}

// RenderedResource is one HyperShell resource extracted from the rendered
// kustomization: its Kind, its metadata.name, and its spec body. The reconciler
// never carries raw secret values here; a SecretSource declaration references a
// stored value by path, it does not embed the value. Doc is the whole rendered
// document of a PlatformServiceAccount, which the import checks field by field
// against PLAT-PSA-26; it is nil for the other Kinds.
type RenderedResource struct {
	Kind string
	Name string
	Spec map[string]interface{}
	Doc  map[string]interface{}
}

// ResourceRef identifies a Repository-owned resource already persisted in the API,
// used to drive prune decisions.
type ResourceRef struct {
	Kind string
	Name string
	ID   string
}

// SubtreeFetcher reads ONLY the import_path subtree of a Repository (default
// `.hypershell`) and returns an in-memory filesystem containing it plus the
// kustomize root path within that filesystem. Implementations SHALL NOT clone the
// repository, write to disk, or shell out: the whole read is in-process and
// in-memory (control-plane.spec.md "Import loop is in-process with no disk or
// external process"). token is the bearer credential resolved for this
// Repository.
type SubtreeFetcher interface {
	Fetch(ctx context.Context, repo *pb.Repository, token string) (fsys filesys.FileSystem, root string, err error)
}

// ConditionalSubtreeFetcher is an OPTIONAL capability a SubtreeFetcher MAY
// implement so the reconciler can skip the heavy subtree read when the upstream has
// not changed. HeadRevision returns an opaque revision id (the import branch's head
// commit SHA) for the Repository through a single lightweight request. The
// reconciler compares it with the revision it last imported and, when unchanged,
// skips Fetch, render, and every API write (control-plane.spec.md, "Conditional
// upstream fetch"). A fetcher that does not implement this interface is always read
// in full.
type ConditionalSubtreeFetcher interface {
	SubtreeFetcher
	HeadRevision(ctx context.Context, repo *pb.Repository, token string) (revision string, err error)
}

// CredentialResolver resolves the bearer token used to read a Repository's
// subtree. The platform GitHub App credential is the default transport; when the
// Repository declares a secret_source_id, that per-Repository credential takes
// precedence (control-plane.spec.md step 1).
type CredentialResolver interface {
	Resolve(ctx context.Context, repo *pb.Repository) (token string, err error)
}

// ImportWriter upserts and prunes the Repository-owned ext resources the import
// renders, over the generated gRPC write path. Every write is marked server-side
// with its owning Repository (the x-hypershell-import-repository-id binding), and
// prune is scoped to a single Repository so one import never deletes another
// Repository's resources or resources created directly over REST / `hsctl apply`.
type ImportWriter interface {
	// ListOwned returns every resource currently owned by repoID. It takes the same
	// per-pass cache UpsertAll was given so the platform-wide CITrust scan and
	// owned-filter run ONCE for the whole pass rather than a second time here (FINDING 2).
	ListOwned(ctx context.Context, repoID string, cache *citrustPassCache) ([]ResourceRef, error)
	// UpsertAll creates each absent resource and updates each changed one, marking
	// every write owned by repoID. It is given the whole desired set for one pass so
	// it can fetch any shared read (for example the owned CITrust/Gateway sets and the
	// CIProvider registry a CITrust upsert resolves against) ONCE per pass rather than
	// once per resource, keeping a pass O(all) not O(N*all) (FINDING 4). The caller
	// threads the same cache into ListOwned so the two together scan the CITrust table
	// once (FINDING 2). An error for one resource is collected and returned (already
	// wrapped with the resource's Kind/Name) without aborting the rest of the import, so
	// one bad declaration never hides the others. Every importable Kind except
	// PlatformServiceAccount, which has its own write path (PlatformServiceAccountWriter),
	// is written here.
	UpsertAll(ctx context.Context, repoID string, desired []RenderedResource, cache *citrustPassCache) []error
	// Delete removes one Repository-owned resource.
	Delete(ctx context.Context, repoID string, ref ResourceRef) error
}

// RepositoryReconciler is the system's single git-to-API sync component (the
// declarative `.hypershell` import reconciler). For each registered Repository it
// reads only the import_path subtree over the GitHub API, renders it in memory
// through the shared pkg/kustomize library, filters to the canonical importable
// Kinds, and reconciles (create/update/prune) the rendered ext resources into the
// API over the gRPC write path, marking each with its owning Repository. It does
// NOT provision any resource cluster-side: each imported Kind is reconciled into
// the cluster by its own per-Kind reconciler. See control-plane.spec.md
// ("Declarative `.hypershell` Import Reconciliation").
//
// The reconciler is driven two ways and is idempotent either way: the Repository
// watch stream reconciles a created or changed Repository in real time (Handle),
// while a slow periodic pass (Run) re-checks every Repository for upstream drift.
// Both make the upstream read conditional on the branch head revision, so repeated
// passes over unchanged repository state are side-effect free and cost no heavy
// GitHub reads.
type RepositoryReconciler struct {
	repos    pb.RepositoryServiceClient
	creds    CredentialResolver
	fetcher  SubtreeFetcher
	writer   ImportWriter
	interval time.Duration
	// listPageSize bounds the Repository enumeration page.
	listPageSize int32

	// mu guards lastRevision, lastSeen, psaRelevant, forgeDefault, and repoLocks.
	mu sync.Mutex
	// lastRevision records the branch head revision last imported per Repository id,
	// together with the content fields it was read with, so the conditional fetch can
	// skip an unchanged subtree. It is in-memory only: after a restart it is empty, so
	// the first pass reads in full (control-plane.spec.md, "Conditional upstream fetch").
	lastRevision map[string]string
	// lastSeen records the content fields (contentKey) of each Repository as the
	// reconciler last saw them, so an update event that changes only status does not
	// force a full read (CTRL-CORE-06).
	lastSeen map[string]string
	// psaRelevant records the Repositories that own or declare a
	// PlatformServiceAccount; their forge default branch is read on every pass
	// (PLAT-PSA-27). forgeDefault is the forge default branch read on the last pass.
	psaRelevant  map[string]bool
	forgeDefault map[string]string
	// repoLocks serializes reconciles of the SAME Repository so the periodic pass and
	// a concurrent watch event never race on list-then-write; distinct Repositories
	// still reconcile concurrently.
	repoLocks map[string]*sync.Mutex
}

// defaultDriftInterval is the periodic drift re-check cadence when the caller passes
// a non-positive interval. It is deliberately slow (hourly): real-time import is
// driven by the watch stream, and the conditional fetch keeps each periodic tick
// cheap.
const defaultDriftInterval = time.Hour

// NewRepositoryReconciler builds the import reconciler. interval is the periodic
// drift re-check cadence; a non-positive interval defaults to one hour.
func NewRepositoryReconciler(repos pb.RepositoryServiceClient, creds CredentialResolver, fetcher SubtreeFetcher, writer ImportWriter, interval time.Duration) *RepositoryReconciler {
	if interval <= 0 {
		interval = defaultDriftInterval
	}
	return &RepositoryReconciler{
		repos:        repos,
		creds:        creds,
		fetcher:      fetcher,
		writer:       writer,
		interval:     interval,
		listPageSize: 100,
		lastRevision: map[string]string{},
		lastSeen:     map[string]string{},
		psaRelevant:  map[string]bool{},
		forgeDefault: map[string]string{},
		repoLocks:    map[string]*sync.Mutex{},
	}
}

// Run drives the SLOW periodic drift re-check until ctx is cancelled. It reconciles
// every registered Repository once immediately (which also seeds the Repositories
// already registered at startup, since the watch stream does not replay them), then
// again on each tick. Real-time response to a created or changed Repository is
// handled by the watch stream through Handle, not this loop.
func (r *RepositoryReconciler) Run(ctx context.Context) error {
	slog.InfoContext(ctx, "Repository import reconciler started (event-driven via Repository watch)", "interval", r.interval)
	r.reconcileOnce(ctx)
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			r.reconcileOnce(ctx)
		}
	}
}

// Handle imports a single Repository in response to a watch event, driving the
// event-driven import. A create forces a full re-import (bypassing the conditional
// revision check). An update forces one only when it changes a field that selects or
// reaches the content (url, provider, secret_source_id, default_branch, import_path),
// because such a change can select a different subtree even when the branch head
// revision is unchanged. An update that changes only status - the import's own
// status write (PLAT-PSA-27) - is handled as a periodic pass with the conditional
// fetch (CTRL-CORE-06). With no record of the earlier fields, for example after a
// restart, the update counts as a change. A delete drops the cached revision; pruning
// a deleted Repository's resources is out of scope (the api-server blocks deleting a
// referenced Repository).
func (r *RepositoryReconciler) Handle(ctx context.Context, event watcher.Event[*pb.Repository]) error {
	repo := event.Resource
	if repo == nil {
		return nil
	}
	repoID := repo.GetMetadata().GetId()
	if event.Type == watcher.EventDeleted {
		r.forget(repoID)
		return nil
	}
	force := true
	if event.Type == watcher.EventUpdated {
		force = r.contentChanged(repoID, repo)
	}
	// Return the error without logging it here: WatchRepositories logs a failed
	// event-driven import once, so logging again would double-report it.
	return r.reconcileRepository(ctx, repo, force)
}

// contentKey joins the Repository fields that select or reach the imported
// content (CTRL-CORE-06), and whether the import is refused, so a change of the
// import gate forces a full pass.
func contentKey(repo *pb.Repository) string {
	return strings.Join([]string{
		repo.GetUrl(), repo.GetProvider(), repo.GetSecretSourceId(),
		repo.GetDefaultBranch(), repo.GetImportPath(),
		strconv.FormatBool(importRefused(repo)),
	}, "\x00")
}

// importRefused reports whether the API server says repo may not import: its
// import_source is set and import_allowed is false (data-model.spec.md,
// PLAT-DATA-38 "Import gating" and PLAT-DATA-44 "Import source"). An API server
// that predates Repository verification sends no import_source; the import then
// keeps its earlier behavior during the rolling upgrade. Every current API server
// sends verified_commit, legacy, or none.
func importRefused(repo *pb.Repository) bool {
	return repo.GetImportSource() != "" && !repo.GetImportAllowed()
}

// refusedImport is the PlatformServiceAccount result of a pass whose import is
// refused: one repository_not_verified report for each declared account, and no
// write, so no account is created, changed, pruned, or disabled.
func refusedImport(repo *pb.Repository, docs []RenderedResource) psaPassResult {
	var res psaPassResult
	detail := fmt.Sprintf("the Repository may not import: verification_state %q, import_source %q",
		repo.GetVerificationState(), repo.GetImportSource())
	for _, doc := range docs {
		res.reports = append(res.reports, psaReport{Name: doc.Name, Reason: psaReasonRepositoryNotVerified, Detail: detail})
	}
	return res
}

// contentChanged reports whether repo's content fields differ from the ones the
// reconciler last saw, or whether it has no record of them.
func (r *RepositoryReconciler) contentChanged(repoID string, repo *pb.Repository) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	prev, ok := r.lastSeen[repoID]
	return !ok || prev != contentKey(repo)
}

// reconcileOnce enumerates every registered Repository and reconciles each one. A
// failure reconciling one Repository is logged and does not abort the others: the
// loop is best-effort per Repository and retried on the next tick.
func (r *RepositoryReconciler) reconcileOnce(ctx context.Context) {
	repos, err := r.listRepositories(ctx)
	if err != nil {
		slog.WarnContext(ctx, "Repository import: listing repositories failed", "error", err)
		return
	}
	for _, repo := range repos {
		// force=false: the periodic pass uses the conditional head-revision check and
		// skips the heavy read when the subtree is unchanged.
		if err := r.reconcileRepository(ctx, repo, false); err != nil {
			slog.WarnContext(ctx, "Repository import: reconciling repository failed",
				"name", repo.GetName(),
				"repository_id", repo.GetMetadata().GetId(),
				"error", err)
		}
	}
}

// listRepositories pages through every registered Repository.
func (r *RepositoryReconciler) listRepositories(ctx context.Context) ([]*pb.Repository, error) {
	var out []*pb.Repository
	for page := int32(1); ; page++ {
		resp, err := r.repos.ListRepositories(ctx, &pb.ListRepositoriesRequest{Page: page, Size: r.listPageSize})
		if err != nil {
			return nil, fmt.Errorf("list repositories (page %d): %w", page, err)
		}
		items := resp.GetItems()
		out = append(out, items...)
		if int32(len(items)) < r.listPageSize {
			break
		}
	}
	return out, nil
}

// reconcileRepository performs the import for one Repository: resolve the
// credential, (conditionally) read the subtree, render it, filter to the importable
// Kinds, upsert each, then prune Repository-owned resources no longer present.
// Errors from individual resources are collected so one bad declaration does not
// hide the rest, and prune is scoped to this Repository only. When force is false
// and the fetcher supports a head-revision probe, an unchanged subtree is skipped
// before any heavy read. Reconciles of the same Repository are serialized so the
// periodic pass and a concurrent watch event never race.
func (r *RepositoryReconciler) reconcileRepository(ctx context.Context, repo *pb.Repository, force bool) error {
	repoID := repo.GetMetadata().GetId()
	if repoID == "" {
		return fmt.Errorf("repository %q has no id", repo.GetName())
	}

	unlock := r.lockRepository(repoID)
	defer unlock()
	key := contentKey(repo)
	r.markSeen(repoID, key)

	token, err := r.creds.Resolve(ctx, repo)
	if err != nil {
		return fmt.Errorf("resolve credential: %w", err)
	}
	forge := newForgeDefaultLookup(r.fetcher, repo, token)

	// Conditional upstream fetch: when the fetcher can report the branch head
	// revision, skip the heavy tree+blob read if nothing changed since the last
	// successful import. A forced reconcile (a content-field change) always reads in
	// full because it can select a different subtree at the same revision. A probe
	// failure is non-fatal: fall back to the full read. For a Repository that owns or
	// declares a PlatformServiceAccount the forge default branch is read on every
	// pass, and a change of it, or a failed read, forces the full read (PLAT-PSA-27).
	var revision string
	if cond, ok := r.fetcher.(ConditionalSubtreeFetcher); ok {
		rev, revErr := cond.HeadRevision(ctx, repo, token)
		if revErr != nil {
			slog.WarnContext(ctx, "Repository import: head revision probe failed, reading in full",
				"name", repo.GetName(),
				"repository_id", repoID,
				"error", revErr)
		} else {
			if !force && rev != "" && r.revisionUnchanged(repoID, rev, key) && !r.forgeDefaultMoved(ctx, repoID, forge) {
				return nil
			}
			revision = rev
		}
	}

	fSys, root, err := r.fetcher.Fetch(ctx, repo, token)
	if err != nil {
		return fmt.Errorf("fetch import subtree: %w", err)
	}

	rendered, err := renderImportables(fSys, root)
	if err != nil {
		return fmt.Errorf("render import subtree: %w", err)
	}
	desired, psaDocs := splitPSA(rendered)

	var errs []error
	var psa psaPassResult
	if importRefused(repo) {
		// Import gating (data-model.spec.md, PLAT-DATA-38; PLAT-PSA-27,
		// refusal 5): a Repository that may not import creates, changes, and
		// prunes nothing, so a registration that is not the import holder never
		// removes what it imported earlier (PLAT-DATA-44, "A change of import
		// holder").
		slog.InfoContext(ctx, "Repository import: refused, the Repository may not import",
			"name", repo.GetName(),
			"repository_id", repoID,
			"verification_state", repo.GetVerificationState(),
			"import_source", repo.GetImportSource())
		psa = refusedImport(repo, psaDocs)
	} else {
		errs = r.importExtResources(ctx, repoID, desired)
		psa = r.importPlatformServiceAccounts(ctx, repo, psaDocs, forge)
	}
	r.recordPSAState(repoID, psa)
	errs = append(errs, psa.errs...)

	// Write the Repository status only from a PSA phase that evaluated every
	// declaration, and only when the value changes (PLAT-PSA-27, "Status format").
	if len(psa.errs) == 0 {
		next := formatPSAStatus(psa.reports)
		if next != repo.GetStatus() {
			if _, err := r.repos.UpdateRepository(withOwnership(ctx, repoID), &pb.UpdateRepositoryRequest{Id: repoID, Status: &next}); err != nil {
				errs = append(errs, fmt.Errorf("write repository status: %w", err))
			}
		}
	}

	// Record the imported revision only after a fully successful pass with no
	// PlatformServiceAccount report, so any failure or refusal leaves the cache stale
	// and the next pass reads again rather than skipping (PLAT-PSA-27, "Re-evaluation").
	if revision != "" && len(errs) == 0 && len(psa.reports) == 0 {
		r.recordRevision(repoID, revision, key)
	}

	return errors.Join(errs...)
}

// importExtResources upserts the rendered ext resources and prunes the
// Repository-owned ones no longer rendered. Errors are collected so one bad
// declaration does not hide the rest.
func (r *RepositoryReconciler) importExtResources(ctx context.Context, repoID string, desired []RenderedResource) []error {
	var errs []error

	// Track what we intend to own after this pass so prune can remove the rest.
	desiredKeys := make(map[ResourceRef]struct{}, len(desired))
	for _, res := range desired {
		desiredKeys[ResourceRef{Kind: res.Kind, Name: res.Name}] = struct{}{}
	}

	// One shared per-pass CITrust cache threaded through both UpsertAll and ListOwned so
	// the platform-wide CITrust scan happens once for the whole pass, not once for the
	// upserts and again for the prune list (FINDING 2). It loads lazily inside the writer.
	citrustCache := &citrustPassCache{}

	// Upsert the whole desired set in one call so the writer can share per-pass reads
	// across resources (FINDING 4). Per-resource errors are collected, not fatal.
	errs = append(errs, r.writer.UpsertAll(ctx, repoID, desired, citrustCache)...)

	owned, err := r.writer.ListOwned(ctx, repoID, citrustCache)
	if err != nil {
		return append(errs, fmt.Errorf("list owned resources: %w", err))
	}
	// Prune in REVERSE dependency order (FINDING 3): a dependent kind must be deleted
	// BEFORE the kind it references, so we never leave a CITrust pointing at a Gateway
	// that has already been (soft-)deleted in the same pass. This is the exact inverse of
	// the create ordering in renderImportables; both share importOrderLess so the two
	// directions can never drift apart.
	sort.Slice(owned, func(i, j int) bool {
		return importOrderLess(owned[i].Kind, owned[i].Name, owned[j].Kind, owned[j].Name, true)
	})
	for _, ref := range owned {
		if _, keep := desiredKeys[ResourceRef{Kind: ref.Kind, Name: ref.Name}]; keep {
			continue
		}
		if err := r.writer.Delete(ctx, repoID, ref); err != nil {
			errs = append(errs, fmt.Errorf("prune %s/%s: %w", ref.Kind, ref.Name, err))
		} else {
			slog.InfoContext(ctx, "Repository import: pruned owned resource",
				"kind", ref.Kind,
				"name", ref.Name,
				"repository_id", repoID)
		}
	}
	return errs
}

// markSeen records the content fields of repoID as last seen.
func (r *RepositoryReconciler) markSeen(repoID, key string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastSeen[repoID] = key
}

// recordPSAState stores whether repoID owns or declares a PlatformServiceAccount
// and the forge default branch this pass read.
func (r *RepositoryReconciler) recordPSAState(repoID string, psa psaPassResult) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if psa.relevant {
		r.psaRelevant[repoID] = true
	} else {
		delete(r.psaRelevant, repoID)
	}
	r.forgeDefault[repoID] = psa.forgeBranch
}

// forgeDefaultMoved reports, for a Repository that owns or declares a
// PlatformServiceAccount, whether the forge default branch differs from the one
// the last pass read or cannot be read. Either forces a full pass (PLAT-PSA-27).
func (r *RepositoryReconciler) forgeDefaultMoved(ctx context.Context, repoID string, forge *forgeDefaultLookup) bool {
	r.mu.Lock()
	relevant := r.psaRelevant[repoID]
	last := r.forgeDefault[repoID]
	r.mu.Unlock()
	if !relevant {
		return false
	}
	branch, err := forge.get(ctx)
	return err != nil || branch != last
}

// lockRepository serializes reconciles of a single Repository. It returns the
// unlock function the caller defers.
func (r *RepositoryReconciler) lockRepository(repoID string) func() {
	r.mu.Lock()
	lk := r.repoLocks[repoID]
	if lk == nil {
		lk = &sync.Mutex{}
		r.repoLocks[repoID] = lk
	}
	r.mu.Unlock()
	lk.Lock()
	return lk.Unlock
}

// revisionUnchanged reports whether rev matches the revision last imported for
// repoID with the same content fields (key).
func (r *RepositoryReconciler) revisionUnchanged(repoID, rev, key string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastRevision[repoID] == rev+"\x00"+key
}

// recordRevision stores the revision imported for repoID with its content fields.
func (r *RepositoryReconciler) recordRevision(repoID, rev, key string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastRevision[repoID] = rev + "\x00" + key
}

// forget drops all per-Repository state (cached revision, last seen fields,
// PlatformServiceAccount state, and reconcile lock) for repoID when the Repository
// is deleted, so no map grows without bound.
func (r *RepositoryReconciler) forget(repoID string) {
	// Wait for an in-flight pass of the Repository, so it cannot re-add the
	// entries after they are dropped.
	unlock := r.lockRepository(repoID)
	defer unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.lastRevision, repoID)
	delete(r.lastSeen, repoID)
	delete(r.psaRelevant, repoID)
	delete(r.forgeDefault, repoID)
	delete(r.repoLocks, repoID)
}

// renderImportables renders the kustomize root and returns only the resources
// whose Kind is importable. It rejects Repository (to prevent recursive import)
// and the platform-admin Kinds by simply not including them; a declaration with
// no metadata.name is an error because it cannot be owned or pruned.
func renderImportables(fSys filesys.FileSystem, root string) ([]RenderedResource, error) {
	resMap, err := kustomize.Build(fSys, root)
	if err != nil {
		return nil, err
	}

	var out []RenderedResource
	for _, res := range resMap.Resources() {
		kind := res.GetKind()
		if !isImportableKind(kind) {
			// Repository, ManagedCluster, Role, RoleBinding, and anything else are
			// deliberately ignored by the import.
			slog.Info("Repository import: ignoring non-importable kind", "kind", kind, "name", res.GetName())
			continue
		}
		doc, err := res.Map()
		if err != nil {
			return nil, fmt.Errorf("%s/%s: read rendered resource: %w", kind, res.GetName(), err)
		}
		if kind == psaKind {
			// The PSA phase checks the whole document against PLAT-PSA-26 and
			// reports a break as invalid_manifest, so the shape is not checked here.
			if res.GetName() == "" {
				return nil, fmt.Errorf("importable %s declaration has no metadata.name", kind)
			}
			out = append(out, RenderedResource{Kind: kind, Name: res.GetName(), Doc: doc})
			continue
		}
		spec, err := extractSpec(doc)
		if err != nil {
			return nil, fmt.Errorf("%s/%s: %w", kind, res.GetName(), err)
		}
		identity, err := resourceIdentity(kind, res.GetName(), spec)
		if err != nil {
			return nil, err
		}
		out = append(out, RenderedResource{Kind: kind, Name: identity, Spec: spec})
	}

	// Order by dependency precedence (not alphabetically) so a kind that owns a
	// foreign key another imported kind resolves BY NAME is upserted first, letting a
	// single import pass succeed. A CITrust resolves its gateway_id against the
	// Repository's own gateways (#871/#873), so a fresh repo declaring both a Gateway
	// and a CITrust referencing it must write the Gateway before the CITrust in the
	// SAME pass (FINDING 1). Within one precedence tier, name keeps the order
	// deterministic for stable logs and tests.
	sort.Slice(out, func(i, j int) bool {
		return importOrderLess(out[i].Kind, out[i].Name, out[j].Kind, out[j].Name, false)
	})
	return out, nil
}

// importOrderLess is the single comparator behind both import orderings (FINDING 3):
// renderImportables sorts in create order (reverse=false, dependency targets before
// their dependents) and the prune pass sorts in the exact inverse (reverse=true,
// dependents before their targets) so a CITrust is deleted before the Gateway it
// references. Parameterizing one comparator by direction keeps the two from drifting
// apart. Precedence tiers and the Kind tiebreak follow the direction; Name always sorts
// ascending so logs and tests stay deterministic in both directions.
func importOrderLess(kindI, nameI, kindJ, nameJ string, reverse bool) bool {
	pi, pj := importKindPrecedence(kindI), importKindPrecedence(kindJ)
	if pi != pj {
		if reverse {
			return pi > pj
		}
		return pi < pj
	}
	if kindI != kindJ {
		if reverse {
			return kindI > kindJ
		}
		return kindI < kindJ
	}
	return nameI < nameJ
}

// importKindPrecedence returns the upsert order of a Kind within one import pass:
// dependency targets (the foreign keys another kind resolves) sort before their
// dependents, so a single pass over a fresh repository succeeds without a second
// reconcile. Gateway and CIProvider identities must exist before a CITrust that
// references them is written; CITrust therefore sorts last. An unlisted kind sorts
// into a neutral middle tier. Lower is earlier.
func importKindPrecedence(kind string) int {
	switch kind {
	case "Gateway":
		return 0
	case "ProviderSpec":
		return 1
	case "SandboxTemplate":
		return 1
	case "SecretSource":
		return 1
	case "AgentRuntime":
		return 2
	case "ProviderBinding":
		return 2
	case "InferenceRoute":
		return 3
	case "CITrust":
		return 4
	default:
		return 2
	}
}

// resourceIdentity derives the stable identity used to match a desired resource
// against an already-owned one for upsert and prune. Most Kinds are identified by
// metadata.name. InferenceRoute carries no name on its API surface and is
// immutable (Create/Delete only), so it is identified by its
// (workspace_id, provider_binding_id, model) tuple: changing any field is a new
// identity, which the reconciler realizes as a create of the new plus a prune of
// the old. The writer derives the same identity from the persisted proto message,
// so render-side and API-side identities compare equal.
func resourceIdentity(kind, name string, spec map[string]interface{}) (string, error) {
	if kind == "InferenceRoute" {
		identity := inferenceRouteIdentity(
			specString(spec, "workspace_id"),
			specString(spec, "provider_binding_id"),
			specString(spec, "model"),
		)
		if identity == "||" {
			return "", fmt.Errorf("importable InferenceRoute declaration is missing workspace_id, provider_binding_id, and model")
		}
		return identity, nil
	}
	if name == "" {
		return "", fmt.Errorf("importable %s declaration has no metadata.name", kind)
	}
	return name, nil
}

// inferenceRouteIdentity composes the stable identity of an InferenceRoute.
func inferenceRouteIdentity(workspaceID, providerBindingID, model string) string {
	return workspaceID + "|" + providerBindingID + "|" + model
}

// specString reads a string field from a spec map, returning "" when absent or
// not a string.
func specString(spec map[string]interface{}, key string) string {
	if spec == nil {
		return ""
	}
	v, ok := spec[key].(string)
	if !ok {
		return ""
	}
	return v
}

// extractSpec pulls the spec map out of a rendered resource document. A resource
// with no spec yields an empty (non-nil) map so callers can read fields safely.
func extractSpec(doc map[string]interface{}) (map[string]interface{}, error) {
	raw, ok := doc["spec"]
	if !ok || raw == nil {
		return map[string]interface{}{}, nil
	}
	spec, ok := raw.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("spec is not a mapping")
	}
	return spec, nil
}
