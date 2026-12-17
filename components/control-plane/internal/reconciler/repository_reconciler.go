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
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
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
	// SourcePath is the repository-relative path of the file that declared the
	// resource, or empty when no file of the repository declared it. Every import
	// create and update sends it (data-model.spec.md, PLAT-DATA-11, "Source
	// path").
	SourcePath string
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

	// forge reads the repository and its registration file for the verification
	// pass and the `.hypershell` root at a verified commit, by forge repository ID;
	// limits is the forge rate-limit backoff shared with the import reads
	// (CTRL-CORE-06). A nil forge disables the verification pass.
	forge  RepositoryForge
	limits *ForgeRateLimits
	now    func() time.Time

	// mu guards lastRevision, lastSeen, psaRelevant, forgeDefault, repoLocks,
	// postponed, and prSearch.
	mu sync.Mutex
	// lastRevision records the branch head revision last imported per Repository id,
	// together with the content fields it was read with, so the conditional fetch can
	// skip an unchanged subtree. It is in-memory only: after a restart it is empty, so
	// the first pass reads in full (control-plane.spec.md, "Conditional upstream fetch").
	lastRevision map[string]string
	// lastSeen records the content fields (contentKey) of each Repository as the
	// reconciler last saw them, so an update event that changes only status does not
	// force a full read (CTRL-CORE-06).
	lastSeen map[string]seenState
	// psaRelevant records the Repositories that own or declare a
	// PlatformServiceAccount; their forge default branch is read on every pass
	// (PLAT-PSA-27). forgeDefault is the forge default branch read on the last pass.
	psaRelevant  map[string]bool
	forgeDefault map[string]string
	// repoLocks serializes reconciles of the SAME Repository so the periodic pass and
	// a concurrent watch event never race on list-then-write; distinct Repositories
	// still reconcile concurrently.
	repoLocks map[string]*sync.Mutex
	// postponed holds at most one pass for each Repository that a core
	// rate-limit backoff postponed (CTRL-CORE-06, "Forge rate limits").
	postponed map[string]postponedPass
	// prSearch caches the pull request search result of each Repository for 10
	// minutes (CTRL-CORE-06, "Pull request search").
	prSearch map[string]pullRequestSearchEntry
}

// seenState is what the reconciler last saw of a Repository: its content fields
// (contentKey) and its verification_requested_at, so an update event can be
// classified (CTRL-CORE-06, "Event-driven").
type seenState struct {
	key       string
	requested string
	// rest is every field of the Repository except the check fields and the
	// write metadata (checkFreeKey), so an update event that changes only the
	// check fields can be recognized (CTRL-CORE-06.33).
	rest string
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
		lastSeen:     map[string]seenState{},
		psaRelevant:  map[string]bool{},
		forgeDefault: map[string]string{},
		repoLocks:    map[string]*sync.Mutex{},
		postponed:    map[string]postponedPass{},
		prSearch:     map[string]pullRequestSearchEntry{},
	}
}

// Run drives the SLOW periodic drift re-check until ctx is cancelled. It reconciles
// every registered Repository once immediately (which also seeds the Repositories
// already registered at startup, since the watch stream does not replay them), then
// again on each tick. Real-time response to a created or changed Repository is
// handled by the watch stream through Handle, not this loop.
func (r *RepositoryReconciler) Run(ctx context.Context) error {
	slog.InfoContext(ctx, "Repository import reconciler started (event-driven via Repository watch)", "interval", r.interval)
	// The passes that a core rate-limit backoff postponed run within seconds of
	// its end, independent of the slow drift re-check below.
	go r.runPostponedLoop(ctx)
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

// runPostponedLoop runs the postponed passes once a core backoff ends, until ctx
// is cancelled.
func (r *RepositoryReconciler) runPostponedLoop(ctx context.Context) {
	ticker := time.NewTicker(postponedPassPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.runPostponed(ctx)
		}
	}
}

// Handle reconciles a single Repository in response to a watch event
// (CTRL-CORE-06, "Event-driven"). A create event, an update event that changes
// verification_requested_at, and an update event with no record of the earlier
// fields (for example after a restart) cause a verification pass without the
// conditional fetch, followed by the import when the gate allows it; a
// verification request also skips the cached pull request search. An update
// that changes a content field (secret_source_id, or the import gate) forces a
// full read with no verification read. Any other update, for example the
// import's own status write or the API server's write of the verification
// fields after a report, imports with the conditional fetch and makes no
// verification read. A delete drops the per-Repository state and makes no
// forge read, no report, and no API write: the API server removes the
// resources that the Repository imported as part of its delete, so the
// reconciler never prunes for a deleted Repository (CTRL-CORE-06, "Deleted
// Repository"; data-model.spec.md, PLAT-DATA-46).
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
	opts := firstPassOptions(repo)
	if event.Type == watcher.EventUpdated {
		opts = r.classifyUpdate(repoID, repo)
		if opts.skip {
			return nil
		}
	}
	// Return the error without logging it here: WatchRepositories logs a failed
	// event-driven import once, so logging again would double-report it.
	return r.reconcileRepository(ctx, repo, opts)
}

// classifyUpdate selects the pass of an update event from what changed since
// the reconciler last saw the Repository.
func (r *RepositoryReconciler) classifyUpdate(repoID string, repo *pb.Repository) passOptions {
	r.mu.Lock()
	defer r.mu.Unlock()
	prev, ok := r.lastSeen[repoID]
	switch {
	case !ok:
		return firstPassOptions(repo)
	case prev.requested != requestedAt(repo):
		return passOptions{force: true, verify: true, freshSearch: true}
	case prev.key != contentKey(repo):
		return passOptions{force: true}
	case prev.rest != "" && prev.rest == checkFreeKey(repo):
		// Only the check fields changed: the API server wrote them from a
		// report of this reconciler, so the event causes no forge read and
		// no import (CTRL-CORE-06.33).
		return passOptions{skip: true}
	}
	return passOptions{}
}

// firstPassOptions selects the pass of a Repository that the reconciler has no
// record of (a create event, or the first event after a restart): a
// verification pass without the conditional fetch. When the Repository holds
// an unanswered verification request, for example one sent before a restart
// of the control plane or before the upgrade that added
// verification_request_answered_at, the pass is that request's pass: it skips
// the cached pull request search and its report carries the
// verification_requested_at, so the request is answered (CTRL-CORE-06,
// "Verification requests"; CTRL-CORE-06.34).
func firstPassOptions(repo *pb.Repository) passOptions {
	return passOptions{force: true, verify: true, freshSearch: requestUnanswered(repo)}
}

// requestUnanswered reports whether repo holds a verification request with no
// answer: verification_requested_at is set and
// verification_request_answered_at is unset or earlier (PLAT-DATA-43).
func requestUnanswered(repo *pb.Repository) bool {
	requested := repo.GetVerificationRequestedAt()
	if requested == nil {
		return false
	}
	answered := repo.GetVerificationRequestAnsweredAt()
	return answered == nil || answered.AsTime().Before(requested.AsTime())
}

// checkFreeKey is the deterministic encoding of repo without the check fields
// (last_checked_at, last_check_reason, last_check_message, and
// verification_request_answered_at; PLAT-DATA-38) and without the write
// metadata (updated_at and the trace context), or "" when it cannot be encoded.
func checkFreeKey(repo *pb.Repository) string {
	c, ok := proto.Clone(repo).(*pb.Repository)
	if !ok || c == nil {
		return ""
	}
	c.LastCheckedAt = nil
	c.LastCheckReason = ""
	c.LastCheckMessage = ""
	c.VerificationRequestAnsweredAt = nil
	if c.Metadata != nil {
		c.Metadata.UpdatedAt = nil
		c.Metadata.Traceparent = nil
		c.Metadata.Tracestate = nil
	}
	b, err := proto.MarshalOptions{Deterministic: true}.Marshal(c)
	if err != nil {
		return ""
	}
	return string(b)
}

// requestedAt is the verification_requested_at of repo as a comparable string,
// "" when unset.
func requestedAt(repo *pb.Repository) string {
	ts := repo.GetVerificationRequestedAt()
	if ts == nil {
		return ""
	}
	return ts.AsTime().UTC().Format(time.RFC3339Nano)
}

// contentKey joins the Repository fields that select or reach the imported
// content (CTRL-CORE-06), and whether the import is refused, so a change of the
// import gate forces a full pass.
func contentKey(repo *pb.Repository) string {
	return strings.Join([]string{
		repo.GetUrl(), repo.GetProvider(), repo.GetSecretSourceId(),
		repo.GetDefaultBranch(), repo.GetImportPath(), repo.GetImportSource(),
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

// reconcileOnce enumerates every registered Repository and reconciles each one. A
// failure reconciling one Repository is logged and does not abort the others: the
// loop is best-effort per Repository and retried on the next tick.
//
// A Repository that the reconciler holds state for and that the list no longer
// returns was deleted: its state is dropped, with no pass for it (CTRL-CORE-06,
// "Deleted Repository").
func (r *RepositoryReconciler) reconcileOnce(ctx context.Context) {
	// Take the ids before the list, so a Repository created after the list is
	// never taken for a deleted one.
	held := r.heldRepositoryIDs()
	repos, err := r.listRepositories(ctx)
	if err != nil {
		slog.WarnContext(ctx, "Repository import: listing repositories failed", "error", err)
		return
	}
	listed := make(map[string]struct{}, len(repos))
	for _, repo := range repos {
		listed[repo.GetMetadata().GetId()] = struct{}{}
	}
	for _, id := range held {
		if _, ok := listed[id]; ok {
			continue
		}
		// The list reads offset pages: a delete between two page reads can
		// move a live Repository past a page boundary. Its state is dropped
		// only when a read confirms that it is gone, so a postponed pass of a
		// live Repository is never lost.
		if r.repositoryGone(ctx, id) {
			r.forget(id)
		}
	}
	for _, repo := range repos {
		// The periodic drift re-check makes a verification pass and uses the
		// conditional fetch, which skips the heavy read when the subtree is
		// unchanged (CTRL-CORE-06).
		if err := r.reconcileRepository(ctx, repo, passOptions{verify: true}); err != nil {
			slog.WarnContext(ctx, "Repository import: reconciling repository failed",
				"name", repo.GetName(),
				"repository_id", repo.GetMetadata().GetId(),
				"error", err)
		}
	}
}

// repositoryGone reports whether a read of Repository repoID finds it deleted.
// A failed read is not taken for a delete.
func (r *RepositoryReconciler) repositoryGone(ctx context.Context, repoID string) bool {
	_, err := r.repos.GetRepository(ctx, &pb.GetRepositoryRequest{Id: repoID})
	return status.Code(err) == codes.NotFound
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

// reconcileRepository performs one pass for one Repository: the verification
// read and report (when opts.verify and verification applies), and the import of
// the content that the import_source selects. Reconciles of the same Repository
// are serialized so the periodic pass and a concurrent watch event never race.
//
// The order follows CTRL-CORE-06 ("Verification reads"): for the import_source
// legacy the import goes first, so a verification read never delays or replaces
// it; for verified_commit the import reads the `.hypershell` root at the commit
// of the report of the same pass, and only when the response shows the
// Repository Verified at that commit. A Superseded or Expired registration gets
// no forge read and imports nothing. During a core rate-limit backoff the pass
// makes no forge read, a verification pass sends a READ_FAILED report with
// failed_read NONE, and the pass is postponed and runs when the backoff ends.
func (r *RepositoryReconciler) reconcileRepository(ctx context.Context, repo *pb.Repository, opts passOptions) error {
	repoID := repo.GetMetadata().GetId()
	if repoID == "" {
		return fmt.Errorf("repository %q has no id", repo.GetName())
	}

	unlock := r.lockRepository(repoID)
	defer unlock()
	return r.reconcileLocked(ctx, repoID, repo, opts)
}

// reconcileLocked is one pass of reconcileRepository; the caller holds the
// per-Repository lock.
func (r *RepositoryReconciler) reconcileLocked(ctx context.Context, repoID string, repo *pb.Repository, opts passOptions) error {
	r.markSeen(repoID, repo)

	if closedRegistration(repo) {
		return nil
	}
	if r.coreBlocked() {
		// A verification pass that starts in a core backoff makes no forge
		// read and answers with a failed check (CTRL-CORE-06, "Forge rate
		// limits"); the pass runs when the backoff ends.
		if opts.verify && r.verificationApplies(repo) {
			r.reportInBackoff(ctx, repo, opts)
		}
		r.postpone(repo, opts)
		return nil
	}

	token, err := r.creds.Resolve(ctx, repo)
	if err != nil {
		return fmt.Errorf("resolve credential: %w", err)
	}

	verify := opts.verify && r.verificationApplies(repo)
	if !verify {
		postponed, err := r.importContent(ctx, repo, token, opts.force, r.heldSource(repo))
		if postponed {
			r.postpone(repo, opts)
			return nil
		}
		if errors.Is(err, errRepositoryDeleted) {
			return nil
		}
		return err
	}

	if repo.GetImportSource() == importSourceLegacy {
		// The legacy import first, with the Repository that the reconciler
		// holds; it does not depend on the report (CTRL-CORE-06.20).
		postponed, importErr := r.importContent(ctx, repo, token, opts.force, r.heldSource(repo))
		if postponed {
			// The import read met a core rate limit, so the verification reads
			// of this pass would start in the backoff: answer with a failed
			// check and run the pass when the backoff ends.
			r.reportInBackoff(ctx, repo, opts)
			r.postpone(repo, opts)
			return nil
		}
		if errors.Is(importErr, errRepositoryDeleted) {
			// The Repository was deleted while the import ran: the pass ends
			// with no forge read and no report (CTRL-CORE-06.35).
			return nil
		}
		res, verifyErr := r.verify(ctx, repo, token, opts)
		if verifyErr != nil && r.deletedDuringPass(ctx, repoID, []error{verifyErr}, nil) {
			return nil
		}
		if res.postponed {
			r.postpone(repo, passOptions{verify: true, freshSearch: opts.freshSearch})
		}
		if res.reported {
			r.markReported(repoID, res.repo, repo)
		}
		return errors.Join(importErr, verifyErr)
	}

	res, err := r.verify(ctx, repo, token, opts)
	if err != nil {
		if r.deletedDuringPass(ctx, repoID, []error{err}, nil) {
			// The report was refused because the Repository was deleted
			// (CTRL-CORE-06.35).
			return nil
		}
		return err
	}
	if res.reported {
		r.markReported(repoID, res.repo, repo)
	}
	if res.postponed {
		r.postpone(repo, opts)
		return nil
	}
	if !res.reported || res.readFailed {
		// A failed check, or a report that the API server refused: nothing is
		// imported at a new verified commit (CTRL-CORE-06.18).
		return nil
	}
	cur := res.repo
	src := r.reportedSource(cur, res)
	postponed, err := r.importContent(ctx, cur, token, opts.force, src)
	if postponed {
		// A core rate limit met the import read after the report: the import of
		// this commit runs when the backoff ends, with no second report.
		r.postpone(cur, passOptions{force: opts.force})
		return nil
	}
	if errors.Is(err, errRepositoryDeleted) {
		return nil
	}
	return err
}

// contentSource is the content that one import reads.
type contentSource struct {
	// atCommit reads the `.hypershell` root at commit by forge repository ID
	// (the import_source verified_commit, CTRL-CORE-06 step 2); otherwise the
	// import_path subtree at the head of default_branch is read (legacy).
	atCommit    bool
	forgeID     string
	commit      string
	forgeBranch string
	// none reads nothing: a refused import with no content to evaluate.
	none bool
}

// heldSource selects the content of a pass with no report of the same pass:
// the verified_commit_sha for verified_commit, the legacy subtree for legacy
// (and for an API server that predates verification). For a refused import it
// selects the content that the PlatformServiceAccount reports are taken from
// (PLAT-PSA-27, refusal 5), and never a commit that no report verified
// (CTRL-CORE-06, step 2): the verified_commit_sha by forge repository ID when
// there is one, else the legacy subtree unless the import_source is
// verified_commit. A refused import writes nothing in any case. A refused
// import of a Repository that the forge does not find by its ID, or reports as
// not public, reads nothing: its content cannot be read anonymously, so the
// pass keeps the PlatformServiceAccount reports of the last pass instead of
// failing on each drift check (CTRL-CORE-06, step 2).
func (r *RepositoryReconciler) heldSource(repo *pb.Repository) contentSource {
	if importRefused(repo) && forgeUnreadable(repo) {
		return contentSource{none: true}
	}
	verifiedAt := contentSource{atCommit: true, forgeID: repo.GetForgeRepositoryId(),
		commit: repo.GetVerifiedCommitSha(), forgeBranch: repo.GetForgeDefaultBranch()}
	hasVerified := r.forge != nil && verifiedAt.forgeID != "" && commitSHAPattern.MatchString(verifiedAt.commit)
	switch {
	case hasVerified && (importRefused(repo) || repo.GetImportSource() == importSourceVerifiedCommit):
		return verifiedAt
	case repo.GetImportSource() == importSourceVerifiedCommit:
		return contentSource{none: true}
	}
	return contentSource{}
}

// recordedPublic reports whether the platform records repo as public: it has a
// recorded forge identity, and its last report did not find the repository
// missing or not public (CTRL-CORE-06, "Rejected credential").
func recordedPublic(repo *pb.Repository) bool {
	return repo.GetForgeRepositoryId() != "" && !forgeUnreadable(repo)
}

// forgeUnreadable reports whether the last report found that the forge does not
// serve the repository anonymously: RepositoryNotFound or RepositoryNotPublic.
func forgeUnreadable(repo *pb.Repository) bool {
	switch repo.GetVerificationReason() {
	case verificationReasonNotFound, verificationReasonNotPublic:
		return true
	}
	return false
}

// reportedSource selects the content of a pass whose report the API server
// accepted, from the Repository of its response: the reported commit when the
// response shows the Repository Verified at it and allows the import, the
// legacy subtree when the response says legacy, and otherwise what heldSource
// selects for the response, so a refused import never reads the reported
// commit that no report verified.
func (r *RepositoryReconciler) reportedSource(cur *pb.Repository, res verificationResult) contentSource {
	if cur.GetImportSource() == importSourceVerifiedCommit && !importRefused(cur) {
		if res.forgeID != "" && commitSHAPattern.MatchString(res.commit) &&
			cur.GetVerificationState() == verificationStateVerified && cur.GetVerifiedCommitSha() == res.commit {
			return contentSource{atCommit: true, forgeID: res.forgeID, commit: res.commit, forgeBranch: res.forgeBranch}
		}
		return contentSource{none: true}
	}
	return r.heldSource(cur)
}

// importContent reads the content that src selects, renders it, filters to the
// importable Kinds, upserts each, then prunes the Repository-owned resources no
// longer present. Errors from individual resources are collected so one bad
// declaration does not hide the rest, and prune is scoped to this Repository
// only. When force is false the read is conditional: an unchanged commit (or
// branch head) is skipped before any heavy read. A refused import creates,
// changes, and prunes nothing. postponed is true when a core rate limit stopped
// a read; the caller postpones the pass.
func (r *RepositoryReconciler) importContent(ctx context.Context, repo *pb.Repository, token string, force bool, src contentSource) (postponed bool, err error) {
	repoID := repo.GetMetadata().GetId()
	if src.none {
		return false, nil
	}
	key := contentKey(repo)
	// An import read of a Repository that the platform records as public is
	// sent again anonymously when the forge rejects its credential
	// (CTRL-CORE-06, "Rejected credential").
	ctx = withForgeReadScope(ctx, forgeReadKindImport, recordedPublic(repo), credentialSource(repo.GetSecretSourceId()))

	var (
		forge    *forgeDefaultLookup
		revision string
		fSys     filesys.FileSystem
		root     string
	)
	if src.atCommit {
		// The `.hypershell` root of the forge default branch at one commit: the
		// forge default branch is the one that the verification read returned,
		// and the content is its root (PLAT-PSA-27, refusal 7 holds).
		forge = &forgeDefaultLookup{done: true, branch: src.forgeBranch, rootOfForgeDefault: true}
		revision = src.commit
		if !force && r.revisionUnchanged(repoID, revision, key) {
			return false, nil
		}
		fSys, root, err = r.readVerifiedCommit(ctx, src.forgeID, src.commit, token)
	} else {
		forge = newForgeDefaultLookup(r.fetcher, repo, token)
		// Conditional upstream fetch: when the fetcher can report the branch head
		// revision, skip the heavy tree+blob read if nothing changed since the last
		// successful import. A forced reconcile always reads in full because it can
		// select a different subtree at the same revision. A probe failure other than
		// a core rate limit is non-fatal: fall back to the full read. For a
		// Repository that owns or declares a PlatformServiceAccount the forge default
		// branch is read on every pass, and a change of it, or a failed read, forces
		// the full read (PLAT-PSA-27).
		if cond, ok := r.fetcher.(ConditionalSubtreeFetcher); ok {
			rev, revErr := cond.HeadRevision(ctx, repo, token)
			switch {
			case isCoreRateLimited(revErr):
				return true, nil
			case revErr != nil:
				r.countImportReadFailure(ctx, revErr, token)
				slog.WarnContext(ctx, "Repository import: head revision probe failed, reading in full",
					"name", repo.GetName(),
					"repository_id", repoID,
					"error", revErr)
			default:
				if !force && rev != "" && r.revisionUnchanged(repoID, rev, key) && !r.forgeDefaultMoved(ctx, repoID, forge) {
					return false, nil
				}
				revision = rev
			}
		}
		// Read the subtree at the probed revision when the fetcher can, so the
		// content and the commit recorded as its source are the same commit
		// (PLAT-DATA-11, "Source commit").
		if rf, ok := r.fetcher.(revisionFetcher); ok && commitSHAPattern.MatchString(revision) {
			fSys, root, err = rf.FetchRevision(ctx, repo, token, revision)
		} else {
			fSys, root, err = r.fetcher.Fetch(ctx, repo, token)
		}
	}
	if err != nil {
		if isCoreRateLimited(err) {
			return true, nil
		}
		r.countImportReadFailure(ctx, err, token)
		return false, r.contentFailed(ctx, repo, contentOpFetch, revision, err)
	}

	rendered, err := renderImportables(fSys, root, importSubtreeRoot(repo, src.atCommit))
	if err != nil {
		return false, r.contentFailed(ctx, repo, contentOpRender, revision, err)
	}
	desired, psaDocs := splitPSA(rendered)

	var errs []error
	var psa psaPassResult
	if importRefused(repo) {
		// Import gating (data-model.spec.md, PLAT-DATA-38; PLAT-PSA-27,
		// refusal 5): a Repository that may not import creates, changes, and
		// prunes nothing, so a registration that is not the import holder never
		// removes what it imported earlier (PLAT-DATA-44, "A change of import
		// holder"), and a removed proof prunes nothing (CTRL-CORE-06.15).
		slog.InfoContext(ctx, "Repository import: refused, the Repository may not import",
			"name", repo.GetName(),
			"repository_id", repoID,
			"verification_state", repo.GetVerificationState(),
			"import_source", repo.GetImportSource())
		psa = refusedImport(repo, psaDocs)
	} else {
		// Every create and update carries the commit that the import read
		// (PLAT-DATA-11, "Source commit"; SEC-RBAC-09).
		wctx := ctx
		if commitSHAPattern.MatchString(revision) {
			wctx = withImportCommit(ctx, revision)
		}
		errs = r.importExtResources(wctx, repoID, desired)
		psa = r.importPlatformServiceAccounts(wctx, repo, psaDocs, forge)
	}
	if !importRefused(repo) && r.deletedDuringPass(ctx, repoID, errs, psa.importErrs) {
		// The Repository was deleted while the pass ran, and the API server
		// removes what it imported: the pass ends with no retry and no status
		// write, and the refusal is not an import failure (CTRL-CORE-06,
		// "Deleted Repository"; CTRL-CORE-06.35).
		slog.InfoContext(ctx, "Repository import: the Repository was deleted during the pass, ending it",
			"name", repo.GetName(),
			"repository_id", repoID)
		return false, errRepositoryDeleted
	}
	r.recordPSAState(repoID, psa)
	if len(psa.importErrs) > 0 {
		// Each import error is logged here once, with its fields; the pass
		// error only counts them, so the caller's log of the pass does not
		// repeat them (PLAT-PSA-27, "Logs").
		logImportErrors(ctx, repoID, psa.importErrs)
		errs = append(errs, fmt.Errorf("%s import: %d import error(s), written to the Repository status", psaKind, len(psa.importErrs)))
	}

	// Write the Repository status from every pass that runs the PSA phase, also
	// when it has import errors, so the status keeps no reason of an earlier
	// pass; write only when the value changes (PLAT-PSA-27, "Status format").
	next := formatPSAStatus(psa.reports, psa.importErrs)
	if next != repo.GetStatus() {
		if _, err := r.repos.UpdateRepository(withOwnership(ctx, repoID), &pb.UpdateRepositoryRequest{Id: repoID, Status: &next}); err != nil {
			if r.deletedDuringPass(ctx, repoID, []error{err}, nil) {
				// The delete committed after the import writes and before
				// the status write: the pass ends as for a refused import
				// write, and the status write is not an import failure
				// (CTRL-CORE-06.35).
				slog.InfoContext(ctx, "Repository import: the Repository was deleted during the pass, ending it",
					"name", repo.GetName(),
					"repository_id", repoID)
				return false, errRepositoryDeleted
			}
			errs = append(errs, fmt.Errorf("write repository status: %w", err))
		}
	}

	// Record the imported revision only after a fully successful pass with no
	// PlatformServiceAccount report or import error. Any failure or refusal
	// drops the revision of an earlier successful import, so the next pass
	// reads again rather than skipping, also at that revision (PLAT-PSA-27,
	// "Re-evaluation").
	switch {
	case len(errs) > 0 || len(psa.reports) > 0:
		r.forgetRevision(repoID)
	case revision != "":
		r.recordRevision(repoID, revision, key)
	}

	return false, errors.Join(errs...)
}

// revisionFetcher is an OPTIONAL capability of a SubtreeFetcher: it reads the
// import_path subtree at a given revision (a commit SHA).
type revisionFetcher interface {
	FetchRevision(ctx context.Context, repo *pb.Repository, token, ref string) (filesys.FileSystem, string, error)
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

// heldRepositoryIDs returns the id of each Repository that the reconciler holds
// state for: one that a pass has seen, or that has a postponed pass.
func (r *RepositoryReconciler) heldRepositoryIDs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := make([]string, 0, len(r.lastSeen))
	for id := range r.lastSeen {
		ids = append(ids, id)
	}
	for id := range r.postponed {
		if _, seen := r.lastSeen[id]; !seen {
			ids = append(ids, id)
		}
	}
	return ids
}

// deletedDuringPass reports whether errs or importErrs (the PlatformServiceAccount
// import errors of the pass) hold a write that the API server refused because
// Repository repoID was deleted while the pass ran. The API server serializes
// the delete of a Repository with its import writes: a write while the delete
// runs is Unavailable, and a write for a deleted Repository is PermissionDenied,
// or NotFound for a write of the Repository itself (data-model.spec.md,
// PLAT-DATA-46 "Import writes"). Either is taken for a delete only when a read of the Repository
// then finds it gone. A failed read, or a Repository that still exists (a
// delete still in progress, or that failed), is not a delete: the pass then
// reports its errors as before and the next pass retries.
func (r *RepositoryReconciler) deletedDuringPass(ctx context.Context, repoID string, errs []error, importErrs []psaImportError) bool {
	refused := false
	for _, err := range errs {
		if deleteRefusalCode(status.Code(err)) {
			refused = true
			break
		}
	}
	for _, ie := range importErrs {
		if refused {
			break
		}
		refused = deleteRefusalCode(ie.Code)
	}
	if !refused {
		return false
	}
	_, err := r.repos.GetRepository(ctx, &pb.GetRepositoryRequest{Id: repoID})
	return status.Code(err) == codes.NotFound
}

// deleteRefusalCode reports whether code is one that the API server gives a
// write for a Repository that is being deleted (Unavailable) or that is gone
// (PermissionDenied for an import write, NotFound for a write of the
// Repository itself).
func deleteRefusalCode(code codes.Code) bool {
	return code == codes.PermissionDenied || code == codes.Unavailable || code == codes.NotFound
}

// errRepositoryDeleted is the result of an import that ended because the
// Repository was deleted while the pass ran (CTRL-CORE-06.35). The caller ends
// the pass with no further forge read, no report, and no error.
var errRepositoryDeleted = errors.New("the Repository was deleted during the pass")

// known reports whether a pass has seen repoID since it was last forgotten.
// The caller holds the per-Repository lock, so a delete cannot run between the
// check and the pass.
func (r *RepositoryReconciler) known(repoID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.lastSeen[repoID]
	return ok
}

// markSeen records the content fields and verification_requested_at of repo as
// last seen.
func (r *RepositoryReconciler) markSeen(repoID string, repo *pb.Repository) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastSeen[repoID] = seenState{key: contentKey(repo), requested: requestedAt(repo), rest: checkFreeKey(repo)}
}

// markReported records the content fields of the report response, so the
// update event of the report causes no second read, and keeps the
// verification_requested_at of the Repository that the pass started with. A
// verification request made while the pass ran is not served by it: its update
// event still starts a pass with a fresh search (CTRL-CORE-06.27).
func (r *RepositoryReconciler) markReported(repoID string, response, started *pb.Repository) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastSeen[repoID] = seenState{key: contentKey(response), requested: requestedAt(started), rest: checkFreeKey(started)}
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

// forgetRevision drops the revision recorded for repoID, so the next pass
// reads the content in full whatever its head revision (PLAT-PSA-27,
// "Re-evaluation").
func (r *RepositoryReconciler) forgetRevision(repoID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.lastRevision, repoID)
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
	delete(r.postponed, repoID)
	delete(r.prSearch, repoID)
}

// renderImportables renders the kustomize root and returns only the resources
// whose Kind is importable. It rejects Repository (to prevent recursive import)
// and the platform-admin Kinds by simply not including them; a declaration with
// no metadata.name is an error because it cannot be owned or pruned.
//
// The render enables the kustomize origin annotations, so that each resource
// gets the source path of the file that declared it, relative to the repository
// root; subtreeRoot is the repository-relative directory that the import read.
// The annotation is removed from each object before anything reads it, so the
// compared and written content is the content of a render without the option
// (data-model.spec.md, PLAT-DATA-11, "Source path"; CTRL-CORE-06 step 3).
func renderImportables(fSys filesys.FileSystem, root, subtreeRoot string) ([]RenderedResource, error) {
	resMap, err := kustomize.Build(fSys, root, kustomize.WithOriginAnnotations())
	if err != nil {
		return nil, err
	}

	isFile := fetchedFile(fSys, root)
	var out []RenderedResource
	for _, res := range resMap.Resources() {
		origin, err := res.GetOrigin()
		if err != nil {
			return nil, fmt.Errorf("%s/%s: read the kustomize origin annotation: %w", res.GetKind(), res.GetName(), err)
		}
		if err := res.SetOrigin(nil); err != nil {
			return nil, fmt.Errorf("%s/%s: remove the kustomize origin annotation: %w", res.GetKind(), res.GetName(), err)
		}
		var sourcePath string
		if origin != nil {
			sourcePath = sourcePathFromOrigin(subtreeRoot, true, origin.Path, origin.Repo, isFile)
		}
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
			out = append(out, RenderedResource{Kind: kind, Name: res.GetName(), Doc: doc, SourcePath: sourcePath})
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
		out = append(out, RenderedResource{Kind: kind, Name: identity, Spec: spec, SourcePath: sourcePath})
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

// countImportReadFailure publishes the INVALID_RESPONSE fact of a failed import
// read that request did not already publish: a forge response that is not a
// success, or a success without the fields that the read needs (CTRL-CORE-06,
// "Forge read health"). An error with no forge response, such as an import path
// with no files, is no failed read.
func (r *RepositoryReconciler) countImportReadFailure(ctx context.Context, err error, token string) {
	if forgeErrorStatus(err) == 0 || countedByRequest(err, false) {
		return
	}
	if r.limits.classifyReadFailure(err, token) == forgeReadFailureInvalidResponse {
		r.limits.readFailed(ctx, forgeReadKindImport, forgeReadFailureInvalidResponse)
	}
}
