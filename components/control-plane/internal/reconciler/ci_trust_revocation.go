package reconciler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/keycloak"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// This file holds the durable CITrust revocation (ci-trust-ext-api.spec.md
// PLAT-CITR-28, PLAT-CITR-29) and the orphaned artifact sweep (PLAT-CITR-30).

// Revocation states of a CITrust tombstone (PLAT-CITR-29).
const (
	ciTrustRevocationPending   = "pending"
	ciTrustRevocationFinalized = "finalized"
)

// ciTrustListPageSize is the page size of the complete reads the revocation and
// the sweep make. The server caps a page at 500.
const ciTrustListPageSize = 500

// Artifact kinds named by the CITrustOrphanRevoked Event (PLAT-CITR-30).
const (
	orphanKindIdPMapper                    = "IdPMapper"
	orphanKindGroup                        = "Group"
	orphanKindGatewayExchangeAuthorization = "GatewayExchangeAuthorization"
)

// gatewayExchangeLocks serializes, per gateway, every change to the gateway
// exchange authorization: the realization of a trust, and the removal after the
// last trust is gone. A removal also skips a gateway whose authorization was
// realized after the removal read the live trusts, so a trust created during the
// read keeps its authorization (PLAT-CITR-28: decide only from a complete read).
type gatewayExchangeLocks struct {
	mu         sync.Mutex
	locks      map[string]*sync.Mutex
	realizedAt map[string]time.Time
}

func (g *gatewayExchangeLocks) lock(gatewayID string) func() {
	g.mu.Lock()
	if g.locks == nil {
		g.locks = make(map[string]*sync.Mutex)
	}
	l, ok := g.locks[gatewayID]
	if !ok {
		l = &sync.Mutex{}
		g.locks[gatewayID] = l
	}
	g.mu.Unlock()
	l.Lock()
	return l.Unlock
}

// markRealized records that the authorization of the gateway was realized now.
// The caller holds the gateway lock.
func (g *gatewayExchangeLocks) markRealized(gatewayID string, at time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.realizedAt == nil {
		g.realizedAt = make(map[string]time.Time)
	}
	g.realizedAt[gatewayID] = at
}

// realizedSince reports whether the authorization of the gateway was realized
// at or after since. The caller holds the gateway lock.
func (g *gatewayExchangeLocks) realizedSince(gatewayID string, since time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	at, ok := g.realizedAt[gatewayID]
	return ok && !at.Before(since)
}

// SetEventRecorder sets the Kubernetes client and the control-plane namespace
// the orphan sweep records its CITrustOrphanRevoked Events in (PLAT-CITR-30).
// Without it the sweep still removes orphans and logs each removal.
func (r *CITrustReconciler) SetEventRecorder(client kubernetes.Interface, namespace string) {
	r.recordEvent = func(ctx context.Context, kind, name, ownerID string) error {
		return recordCITrustOrphanRevokedEvent(ctx, client, namespace, kind, name, ownerID)
	}
}

// RevocationClusterID returns the cluster whose revocation-pending tombstones
// this control plane lists and revokes (PLAT-CITR-29, "Recovery").
func (r *CITrustReconciler) RevocationClusterID() string {
	return r.clusterID
}

// handleDelete revokes a deleted CITrust from its tombstone and then finalizes
// the delete (PLAT-CITR-29). A payload that is missing, or that is not a
// tombstone, is read again with include_deleted.
func (r *CITrustReconciler) handleDelete(ctx context.Context, id string, trust *pb.CITrust) error {
	tomb := trust
	if tomb == nil || !tomb.GetDeleted() {
		resp, err := r.ciTrustSvc.GetCITrust(ctx, &pb.GetCITrustRequest{Id: id, IncludeDeleted: true})
		if err != nil {
			if isNotFoundRPC(err) {
				slog.DebugContext(ctx, "Deleted CITrust is not found, delete is complete", "ci_trust_id", id)
				return nil
			}
			return fmt.Errorf("CITrust %s: read tombstone: %w", id, err)
		}
		tomb = resp.GetCiTrust()
		if tomb == nil {
			return fmt.Errorf("CITrust %s: read tombstone: empty response", id)
		}
		if !tomb.GetDeleted() {
			// The record is live: the delete event is stale (the id cannot be
			// reused, so this does not happen in practice). The live trust is
			// reconciled by its own events and the resync.
			slog.WarnContext(ctx, "CITrust delete event for a live record, ignoring", "ci_trust_id", id)
			return nil
		}
	}

	owner := tomb.GetRevocationClusterId()
	if tomb.GetRevocationState() != ciTrustRevocationPending {
		if owner == "" || owner != r.clusterID {
			slog.DebugContext(ctx, "CITrust tombstone is not revocation-pending, delete is complete",
				"ci_trust_id", id, "revocation_state", tomb.GetRevocationState())
			return nil
		}
		// A finalized tombstone of this cluster is a trust that was never
		// reported realized, or a revocation this control plane already
		// finalized (PLAT-CITR-29, "Delete event"). A partial realization can
		// still have left artifacts, so they are revoked from the context,
		// best effort; a failed step is retried. Nothing waits for it, so it
		// is not finalized again.
		if err := r.revokeCITrust(ctx, id, tomb, true); err != nil {
			return fmt.Errorf("CITrust %s: revoke never-realized trust: %w", id, err)
		}
		slog.InfoContext(ctx, "Never-realized CITrust revoked", "ci_trust_id", id, "gateway_id", tomb.GetGatewayId())
		return nil
	}
	if owner != r.clusterID {
		slog.DebugContext(ctx, "CITrust revocation belongs to another cluster, skipping",
			"ci_trust_id", id, "revocation_cluster", owner, "cluster", r.clusterID)
		return nil
	}

	if err := r.revokeCITrust(ctx, id, tomb, false); err != nil {
		return fmt.Errorf("CITrust %s: revoke: %w", id, err)
	}
	if _, err := r.ciTrustSvc.FinalizeCITrustDeletion(ctx, &pb.FinalizeCITrustDeletionRequest{Id: id}); err != nil {
		if isNotFoundRPC(err) {
			slog.InfoContext(ctx, "CITrust is unknown at finalization, delete is complete", "ci_trust_id", id)
			return nil
		}
		return fmt.Errorf("CITrust %s: finalize deletion: %w", id, err)
	}
	slog.InfoContext(ctx, "CITrust revoked and deletion finalized",
		"ci_trust_id", id, "gateway_id", tomb.GetGatewayId(), "idp", tomb.GetRevocationIdpAlias())
	return nil
}

// revokeCITrust brings every artifact of the trust to its revoked state, in the
// order of PLAT-CITR-28: the subject mapper, the workspace membership, the
// per-trust group, then the gateway exchange authorization. It uses only the
// revocation context of the tombstone. When the recorded gateway client id does
// not belong to the gateway, the steps that use the gateway client (the
// workspace membership and the exchange authorization) are not run: the mapper
// and the group are still removed, so no identity keeps the gateway role
// through the trust.
//
// For a pending tombstone (bestEffort false) every step must succeed in order,
// and a foreign client id is an error, so the tombstone stays pending. For a
// finalized tombstone (bestEffort true) a failed workspace membership step does
// not stop the later steps, and a foreign client id ends the revocation without
// an error, because no trust on that gateway can have been realized.
func (r *CITrustReconciler) revokeCITrust(ctx context.Context, id string, tomb *pb.CITrust, bestEffort bool) error {
	gatewayID := tomb.GetGatewayId()
	gatewayClientID := tomb.GetRevocationGatewayClientId()
	clientOwned := isGatewayOwnedKeycloakClientID(gatewayClientID, gatewayID)

	// 1. The subject mapper, so no new identity enters the group.
	if _, err := r.keycloakClient.RevokeCITrustMapper(ctx, tomb.GetRevocationIdpAlias(), id); err != nil {
		return fmt.Errorf("remove subject mapper: %w", err)
	}

	workspace := deriveWorkspace(tomb.GetRevocationForge(), tomb.GetSubjectRepository(), tomb.GetSubjectProjectPath())
	groupName := keycloak.CIFederationSpec{TrustID: id, Workspace: workspace}.GroupName()

	// 2. The workspace membership, read from the group before the group goes.
	var membersErr error
	if r.workspaceProvisioning && clientOwned {
		if err := r.revokeWorkspaceMembers(ctx, id, gatewayID, gatewayClientID, workspace, groupName); err != nil {
			membersErr = fmt.Errorf("remove workspace members: %w", err)
			if !bestEffort {
				return membersErr
			}
		}
	}

	// 3. The per-trust group, with its members and its client-role mapping.
	if _, err := r.keycloakClient.DeleteCITrustGroup(ctx, groupName); err != nil {
		return errors.Join(membersErr, fmt.Errorf("remove group %q: %w", groupName, err))
	}
	if !clientOwned {
		if bestEffort {
			slog.WarnContext(ctx, "Recorded gateway client id does not belong to the gateway, skipping workspace membership and exchange authorization",
				"ci_trust_id", id, "gateway_id", gatewayID, "gateway_client_id", gatewayClientID)
			return nil
		}
		return fmt.Errorf("recorded gateway client id %q does not belong to gateway %s: workspace membership and exchange authorization not revoked",
			gatewayClientID, gatewayID)
	}
	// 4. The gateway exchange authorization, when no other live trust needs it.
	if err := r.revokeExchangeAuthorization(ctx, id, gatewayID, gatewayClientID); err != nil {
		return errors.Join(membersErr, err)
	}
	return membersErr
}

// revokeExchangeAuthorization removes the gateway exchange authorization of a
// deleted trust when no other live trust on the gateway needs it (PLAT-CITR-28,
// step 4).
func (r *CITrustReconciler) revokeExchangeAuthorization(ctx context.Context, id, gatewayID, gatewayClientID string) error {

	readStart := time.Now()
	live, err := r.listLiveCITrusts(ctx)
	if err != nil {
		return fmt.Errorf("read live CI trusts: %w", err)
	}
	for _, t := range live {
		if t.GetGatewayId() == gatewayID && t.GetMetadata().GetId() != id {
			slog.DebugContext(ctx, "Another live CITrust references the gateway, keeping its exchange authorization",
				"ci_trust_id", id, "gateway_id", gatewayID, "other_ci_trust_id", t.GetMetadata().GetId())
			return nil
		}
	}
	unlock := r.exchangeLocks.lock(gatewayID)
	defer unlock()
	if r.exchangeLocks.realizedSince(gatewayID, readStart) {
		slog.InfoContext(ctx, "Gateway exchange authorization was realized during the revocation read, keeping it",
			"ci_trust_id", id, "gateway_id", gatewayID)
		return nil
	}
	if _, err := r.keycloakClient.RemoveGatewayExchangeAuthorization(ctx, r.tokenExchangeMode, r.federationClientID, gatewayClientID); err != nil {
		return fmt.Errorf("remove gateway exchange authorization: %w", err)
	}
	return nil
}

// revokeWorkspaceMembers removes from the derived workspace each member of the
// per-trust group that no per-trust group of another live trust on the same
// gateway and workspace holds (PLAT-CITR-28). A gateway that no longer exists,
// has no namespace, or has no Keycloak client holds no membership.
func (r *CITrustReconciler) revokeWorkspaceMembers(ctx context.Context, id, gatewayID, gatewayClientID, workspace, groupName string) error {
	subjects, err := r.keycloakClient.ListGroupMemberSubjects(ctx, groupName)
	if err != nil {
		return fmt.Errorf("list members of group %q: %w", groupName, err)
	}
	if len(subjects) == 0 {
		return nil
	}
	held, err := r.workspaceMembersOfOtherTrusts(ctx, id, gatewayID, workspace)
	if err != nil {
		return err
	}
	remove := make([]string, 0, len(subjects))
	for _, subject := range subjects {
		if !held[subject] {
			remove = append(remove, subject)
		}
	}
	if len(remove) == 0 {
		return nil
	}

	resp, err := r.gatewaySvc.GetGateway(ctx, &pb.GetGatewayRequest{Id: gatewayID, IncludeDeleted: true})
	if err != nil {
		if isNotFoundRPC(err) {
			return nil
		}
		return fmt.Errorf("get gateway %s: %w", gatewayID, err)
	}
	namespace := resp.GetGateway().GetNamespace()
	if namespace == "" {
		return nil
	}
	exists, err := r.keycloakClient.GatewayClientExists(ctx, gatewayClientID)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}
	if r.gatewayBaseDomain == "" {
		return fmt.Errorf("gateway base domain not configured (GATEWAY_API_BASE_DOMAIN); cannot resolve gateway endpoint")
	}
	endpoint := fmt.Sprintf("gw-%s.%s:443", namespace, r.gatewayBaseDomain)
	adminToken, err := r.keycloakClient.MintGatewayAdminToken(ctx, gatewayClientID)
	if err != nil {
		return fmt.Errorf("mint gateway admin token: %w", err)
	}
	session, err := r.dialGateway(endpoint, adminToken, r.gatewayInsecure)
	if err != nil {
		return fmt.Errorf("dial gateway %s: %w", endpoint, err)
	}
	defer func() { _ = session.Close() }()
	if err := session.RemoveMembers(ctx, workspace, remove); err != nil {
		return fmt.Errorf("remove members from workspace %q: %w", workspace, err)
	}
	slog.InfoContext(ctx, "CITrust workspace members removed",
		"ci_trust_id", id, "workspace", workspace, "removed", len(remove), "kept", len(subjects)-len(remove))
	return nil
}

// workspaceMembersOfOtherTrusts returns the subjects that the per-trust groups
// of the other live trusts on the gateway, with the same derived workspace,
// hold. Every read must succeed.
func (r *CITrustReconciler) workspaceMembersOfOtherTrusts(ctx context.Context, id, gatewayID, workspace string) (map[string]bool, error) {
	live, err := r.listLiveCITrusts(ctx)
	if err != nil {
		return nil, fmt.Errorf("read live CI trusts: %w", err)
	}
	forges := make(map[string]string)
	held := make(map[string]bool)
	for _, t := range live {
		otherID := t.GetMetadata().GetId()
		if t.GetGatewayId() != gatewayID || otherID == id || otherID == "" {
			continue
		}
		forge, ok := forges[t.GetCiProviderId()]
		if !ok {
			provider, err := r.resolveProvider(ctx, t)
			if err != nil {
				return nil, err
			}
			forge = provider.GetForge()
			forges[t.GetCiProviderId()] = forge
		}
		otherWorkspace := deriveWorkspace(forge, t.GetSubjectRepository(), t.GetSubjectProjectPath())
		if otherWorkspace != workspace {
			continue
		}
		group := keycloak.CIFederationSpec{TrustID: otherID, Workspace: otherWorkspace}.GroupName()
		members, err := r.keycloakClient.ListGroupMemberSubjects(ctx, group)
		if err != nil {
			return nil, fmt.Errorf("list members of group %q: %w", group, err)
		}
		for _, m := range members {
			held[m] = true
		}
	}
	return held, nil
}

// listLiveCITrusts reads every live CITrust. It fails unless every page is
// read, so a caller never decides from a partial list.
//
// Offset pages are not one snapshot. A delete on an earlier page and a create
// between two page reads leave the total unchanged and still skip a live
// trust. A read of more than one page is therefore confirmed by a second read,
// and both must return the same trusts (PLAT-CITR-28: a complete and
// successful read). A single page is one snapshot and is read once.
func (r *CITrustReconciler) listLiveCITrusts(ctx context.Context) ([]*pb.CITrust, error) {
	out, pages, err := r.readLiveCITrustPages(ctx)
	if err != nil || pages == 1 {
		return out, err
	}
	again, _, err := r.readLiveCITrustPages(ctx)
	if err != nil {
		return nil, fmt.Errorf("confirm the CI trust list: %w", err)
	}
	ids := make(map[string]bool, len(out))
	for _, t := range out {
		ids[t.GetMetadata().GetId()] = true
	}
	if len(again) != len(out) {
		return nil, fmt.Errorf("list CI trusts: the list changed during the read (%d trusts, then %d)", len(out), len(again))
	}
	for _, t := range again {
		if !ids[t.GetMetadata().GetId()] {
			return nil, fmt.Errorf("list CI trusts: the list changed during the read (trust %s appeared)", t.GetMetadata().GetId())
		}
	}
	return out, nil
}

// readLiveCITrustPages reads the live CITrust pages once and returns the
// trusts and the number of pages read.
func (r *CITrustReconciler) readLiveCITrustPages(ctx context.Context) ([]*pb.CITrust, int, error) {
	var out []*pb.CITrust
	seen := make(map[string]bool)
	firstTotal := -1
	for page := int32(1); ; page++ {
		resp, err := r.ciTrustSvc.ListCITrusts(ctx, &pb.ListCITrustsRequest{Page: page, Size: ciTrustListPageSize})
		if err != nil {
			return nil, 0, fmt.Errorf("list CI trusts page %d: %w", page, err)
		}
		for _, item := range resp.GetItems() {
			// A row seen on two pages is counted once, so a duplicate cannot
			// hide a skipped row from the total check below.
			id := item.GetMetadata().GetId()
			if seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, item)
		}
		items := resp.GetItems()
		total := int(resp.GetMetadata().GetTotal())
		if resp.GetMetadata() != nil {
			// A delete between pages shifts the rows and can skip a live
			// trust. A changed or mismatched total makes the read incomplete,
			// so a shared artifact is kept and the caller retries.
			if firstTotal < 0 {
				firstTotal = total
			} else if total != firstTotal {
				return nil, 0, fmt.Errorf("list CI trusts: the list changed during the read (total %d, then %d)", firstTotal, total)
			}
		}
		if len(items) < ciTrustListPageSize || (total > 0 && len(out) >= total) {
			if resp.GetMetadata() != nil && len(out) != total {
				return nil, 0, fmt.Errorf("list CI trusts: read %d trusts, but the total is %d", len(out), total)
			}
			return out, int(page), nil
		}
	}
}

// ListPendingRevocations reads every revocation-pending tombstone of this
// control plane's cluster (PLAT-CITR-29, "Recovery").
func (r *CITrustReconciler) ListPendingRevocations(ctx context.Context) ([]*pb.CITrust, error) {
	var out []*pb.CITrust
	for page := int32(1); ; page++ {
		resp, err := r.ciTrustSvc.ListPendingCITrustRevocations(ctx, &pb.ListPendingCITrustRevocationsRequest{
			ClusterId: r.clusterID, Page: page, Size: ciTrustListPageSize,
		})
		if err != nil {
			return nil, fmt.Errorf("list pending CI trust revocations page %d: %w", page, err)
		}
		items := resp.GetItems()
		out = append(out, items...)
		total := int(resp.GetMetadata().GetTotal())
		if len(items) < ciTrustListPageSize || (total > 0 && len(out) >= total) {
			return out, nil
		}
	}
}

// orphanClass is the classification of a candidate CITrust id (PLAT-CITR-30).
type orphanClass int

const (
	orphanUnknown orphanClass = iota
	orphanKept
	orphanRemovable
)

// classifyCITrustID classifies a candidate id with GetCITrust and
// include_deleted. A failed read is unknown.
func (r *CITrustReconciler) classifyCITrustID(ctx context.Context, id string) orphanClass {
	resp, err := r.ciTrustSvc.GetCITrust(ctx, &pb.GetCITrustRequest{Id: id, IncludeDeleted: true})
	if err != nil {
		if isNotFoundRPC(err) {
			return orphanRemovable
		}
		slog.WarnContext(ctx, "CITrust orphan sweep could not classify a candidate, leaving it until the next resync",
			"ci_trust_id", id, "error", err)
		return orphanUnknown
	}
	trust := resp.GetCiTrust()
	if trust == nil {
		return orphanUnknown
	}
	// A tombstone that is not pending is finalized. A tombstone without a
	// revocation state predates durable deletion and is finalized too
	// (PLAT-CITR-29, "Tombstones from before durable deletion").
	if trust.GetDeleted() && trust.GetRevocationState() != ciTrustRevocationPending {
		return orphanRemovable
	}
	return orphanKept
}

// SweepOrphans finds the CI trust artifacts in the realm whose CITrust has no
// live record and no revocation-pending tombstone, and removes them
// (PLAT-CITR-30). It runs on every periodic CITrust resync. A failed read
// leaves the affected artifacts unchanged; the returned error joins every
// failure so the caller can log it.
func (r *CITrustReconciler) SweepOrphans(ctx context.Context) error {
	if r.keycloakClient == nil {
		return nil
	}
	classes := make(map[string]orphanClass)
	// A trust in the live list is kept without a per-candidate read. When the
	// list fails, every candidate is classified by its own read instead, and
	// no gateway exchange authorization is removed (a failed read is unknown).
	readStart := time.Now()
	live, liveErr := r.listLiveCITrusts(ctx)
	if liveErr == nil {
		for _, t := range live {
			classes[t.GetMetadata().GetId()] = orphanKept
		}
	} else {
		slog.WarnContext(ctx, "CITrust orphan sweep could not list the live trusts, classifying each candidate by its own read", "error", liveErr)
	}
	classify := func(id string) orphanClass {
		if c, ok := classes[id]; ok {
			return c
		}
		c := r.classifyCITrustID(ctx, id)
		classes[id] = c
		return c
	}

	var errs []error
	if err := r.sweepOrphanMappers(ctx, classify); err != nil {
		errs = append(errs, err)
	}
	if err := r.sweepOrphanGroups(ctx, classify); err != nil {
		errs = append(errs, err)
	}
	if liveErr != nil {
		errs = append(errs, fmt.Errorf("orphan sweep: read live CI trusts: %w", liveErr))
	} else if err := r.sweepGatewayExchangeAuthorizations(ctx, live, readStart); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (r *CITrustReconciler) sweepOrphanMappers(ctx context.Context, classify func(string) orphanClass) error {
	aliases, err := r.listCIProviderIdpAliases(ctx)
	if err != nil {
		return fmt.Errorf("orphan sweep: %w", err)
	}
	var errs []error
	for _, alias := range aliases {
		mappers, err := r.keycloakClient.ListCITrustMappers(ctx, alias)
		if err != nil {
			errs = append(errs, fmt.Errorf("orphan sweep: list mappers of IdP %q: %w", alias, err))
			continue
		}
		for _, m := range mappers {
			if classify(m.TrustID) != orphanRemovable {
				continue
			}
			if err := r.keycloakClient.DeleteIdpMapper(ctx, alias, m.ID); err != nil {
				slog.WarnContext(ctx, "CITrust orphan sweep failed to remove an artifact, retrying at the next resync",
					"kind", orphanKindIdPMapper, "name", m.Name, "ci_trust_id", m.TrustID, "idp", alias, "error", err)
				errs = append(errs, fmt.Errorf("orphan sweep: remove mapper %q: %w", m.Name, err))
				continue
			}
			r.orphanRevoked(ctx, orphanKindIdPMapper, m.Name, m.TrustID)
		}
	}
	return errors.Join(errs...)
}

func (r *CITrustReconciler) sweepOrphanGroups(ctx context.Context, classify func(string) orphanClass) error {
	groups, err := r.keycloakClient.ListCITrustGroups(ctx)
	if err != nil {
		return fmt.Errorf("orphan sweep: list groups: %w", err)
	}
	var errs []error
	for _, g := range groups {
		if classify(g.TrustID) != orphanRemovable {
			continue
		}
		if err := r.keycloakClient.DeleteGroup(ctx, g.ID); err != nil {
			slog.WarnContext(ctx, "CITrust orphan sweep failed to remove an artifact, retrying at the next resync",
				"kind", orphanKindGroup, "name", g.Name, "ci_trust_id", g.TrustID, "error", err)
			errs = append(errs, fmt.Errorf("orphan sweep: remove group %q: %w", g.Name, err))
			continue
		}
		r.orphanRevoked(ctx, orphanKindGroup, g.Name, g.TrustID)
	}
	return errors.Join(errs...)
}

// sweepGatewayExchangeAuthorizations removes the exchange authorization of each
// own-cluster gateway that no live trust and no revocation-pending tombstone
// references. It acts only after every read succeeded.
func (r *CITrustReconciler) sweepGatewayExchangeAuthorizations(ctx context.Context, live []*pb.CITrust, readStart time.Time) error {
	pending, err := r.ListPendingRevocations(ctx)
	if err != nil {
		return fmt.Errorf("orphan sweep: read pending CI trust revocations: %w", err)
	}
	gateways, err := r.listOwnGateways(ctx)
	if err != nil {
		return fmt.Errorf("orphan sweep: read gateways: %w", err)
	}
	referenced := make(map[string]bool, len(live)+len(pending))
	for _, t := range live {
		referenced[t.GetGatewayId()] = true
	}
	for _, t := range pending {
		referenced[t.GetGatewayId()] = true
	}

	var errs []error
	for _, gw := range gateways {
		gatewayID := gw.GetMetadata().GetId()
		if gatewayID == "" || referenced[gatewayID] || gw.GetClusterId() != r.clusterID {
			continue
		}
		clientID, err := gatewayKeycloakClientID(gatewayID, gw)
		if err != nil {
			errs = append(errs, fmt.Errorf("orphan sweep: gateway %s: %w", gatewayID, err))
			continue
		}
		removed, err := r.removeUnreferencedExchangeAuthorization(ctx, gatewayID, clientID, readStart)
		if err != nil {
			slog.WarnContext(ctx, "CITrust orphan sweep failed to remove an artifact, retrying at the next resync",
				"kind", orphanKindGatewayExchangeAuthorization, "name", clientID, "gateway_id", gatewayID, "error", err)
			errs = append(errs, fmt.Errorf("orphan sweep: remove exchange authorization of gateway %s: %w", gatewayID, err))
			continue
		}
		if removed {
			r.orphanRevoked(ctx, orphanKindGatewayExchangeAuthorization, clientID, gatewayID)
		}
	}
	return errors.Join(errs...)
}

func (r *CITrustReconciler) removeUnreferencedExchangeAuthorization(ctx context.Context, gatewayID, clientID string, readStart time.Time) (bool, error) {
	unlock := r.exchangeLocks.lock(gatewayID)
	defer unlock()
	if r.exchangeLocks.realizedSince(gatewayID, readStart) {
		return false, nil
	}
	return r.keycloakClient.RemoveGatewayExchangeAuthorization(ctx, r.tokenExchangeMode, r.federationClientID, clientID)
}

// listCIProviderIdpAliases returns the distinct realized IdP aliases of every
// CIProvider.
func (r *CITrustReconciler) listCIProviderIdpAliases(ctx context.Context) ([]string, error) {
	seen := make(map[string]bool)
	var aliases []string
	read := 0
	for page := int32(1); ; page++ {
		resp, err := r.ciProviderSvc.ListCIProviders(ctx, &pb.ListCIProvidersRequest{Page: page, Size: ciTrustListPageSize})
		if err != nil {
			return nil, fmt.Errorf("list CI providers page %d: %w", page, err)
		}
		items := resp.GetItems()
		read += len(items)
		for _, p := range items {
			alias := p.GetStatusIdpAlias()
			if alias != "" && !seen[alias] {
				seen[alias] = true
				aliases = append(aliases, alias)
			}
		}
		total := int(resp.GetMetadata().GetTotal())
		if len(items) < ciTrustListPageSize || (total > 0 && read >= total) {
			return aliases, nil
		}
	}
}

// listOwnGateways reads every gateway of this control plane's cluster.
func (r *CITrustReconciler) listOwnGateways(ctx context.Context) ([]*pb.Gateway, error) {
	clusterID := r.clusterID
	var out []*pb.Gateway
	for page := int32(1); ; page++ {
		resp, err := r.gatewaySvc.ListGateways(ctx, &pb.ListGatewaysRequest{Page: page, Size: ciTrustListPageSize, ClusterId: &clusterID})
		if err != nil {
			return nil, fmt.Errorf("list gateways page %d: %w", page, err)
		}
		items := resp.GetItems()
		out = append(out, items...)
		total := int(resp.GetMetadata().GetTotal())
		if len(items) < ciTrustListPageSize || (total > 0 && len(out) >= total) {
			return out, nil
		}
	}
}

// orphanRevoked logs a removed orphan and records its CITrustOrphanRevoked
// Event. A failed Event write is logged; the removal already happened.
func (r *CITrustReconciler) orphanRevoked(ctx context.Context, kind, name, ownerID string) {
	slog.InfoContext(ctx, "CITrust orphan sweep removed an artifact", "kind", kind, "name", name, "id", ownerID)
	if r.recordEvent == nil {
		return
	}
	if err := r.recordEvent(ctx, kind, name, ownerID); err != nil {
		slog.WarnContext(ctx, "Could not record CITrustOrphanRevoked Event", "kind", kind, "name", name, "id", ownerID, "error", err)
	}
}

// recordCITrustOrphanRevokedEvent records a Normal Event with the reason
// CITrustOrphanRevoked in the control-plane namespace (PLAT-CITR-30). The
// message carries only the artifact kind, its name, and the CITrust or Gateway
// id.
func recordCITrustOrphanRevokedEvent(ctx context.Context, client kubernetes.Interface, namespace, kind, name, ownerID string) error {
	if client == nil || namespace == "" {
		return fmt.Errorf("no Kubernetes client or control-plane namespace configured")
	}
	owner := "CITrust"
	if kind == orphanKindGatewayExchangeAuthorization {
		owner = "Gateway"
	}
	now := metav1.NewTime(time.Now())
	event := &corev1.Event{
		ObjectMeta: metav1.ObjectMeta{
			GenerateName: "citrust-orphan-revoked-",
			Namespace:    namespace,
		},
		InvolvedObject: corev1.ObjectReference{
			Kind:      owner,
			Name:      ownerID,
			Namespace: namespace,
		},
		Reason:         "CITrustOrphanRevoked",
		Message:        fmt.Sprintf("removed orphaned %s %q of %s %s", kind, name, owner, ownerID),
		Type:           corev1.EventTypeNormal,
		Source:         corev1.EventSource{Component: "hypershell-control-plane"},
		FirstTimestamp: now,
		LastTimestamp:  now,
		Count:          1,
	}
	if _, err := client.CoreV1().Events(namespace).Create(ctx, event, metav1.CreateOptions{}); err != nil {
		return fmt.Errorf("create CITrustOrphanRevoked Event: %w", err)
	}
	return nil
}
