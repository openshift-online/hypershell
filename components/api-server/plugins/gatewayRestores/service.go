package gatewayRestores

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gatewayBackups"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/hypershell/components/api-server/plugins/managedClusters"
	"github.com/openshift-online/hypershell/components/api-server/plugins/serviceAccounts"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

// GatewayRestoreEventSource is the Source of every event about a GatewayRestore.
const GatewayRestoreEventSource = "GatewayRestores"

// workspaceMembershipEventSource is the event Source of WorkspaceMembership
// records; the AgentRuntime watch fans out on it, so a moved grant is realized
// again with the new subject (GTW-BKP-12).
const workspaceMembershipEventSource = "WorkspaceMemberships"

// restoreLockType serializes restore creates per gateway, so two concurrent
// creates cannot both pass the one-active-restore check (GTW-BKP-09).
const restoreLockType db.LockType = "gateway_restores"

const managedClusterSelectorPrefix = "managed-cluster/"

// CreateInput is the creator-writable part of a GatewayRestore (GTW-BKP-02).
type CreateInput struct {
	BackupID         string
	TargetCluster    *string
	RebuildSandboxes string
}

// StatusUpdate is the control plane's status write-back. Only status fields
// change; nil keeps the stored value.
type StatusUpdate struct {
	Phase                   string
	Message                 string
	Checks                  *string
	ProviderSecretsRestored *bool
	Sandboxes               *string
	StartedAt               *time.Time
	CompletedAt             *time.Time
	// CompletedSteps, CheckingStartedAt, and HoldsGateway are the structured
	// restore progress (GTW-BKP-11, GTW-BKP-14); nil keeps the stored value.
	CompletedSteps    *int32
	CheckingStartedAt *time.Time
	HoldsGateway      *bool
}

// Dependencies are the services a restore uses, resolved per call so they
// follow the environment's service registry.
type Dependencies struct {
	Backups         func() gatewayBackups.GatewayBackupService
	Gateways        func() gateways.GatewayService
	Placement       func() gateways.PlacementResolver
	Clusters        func() managedClusters.ManagedClusterService
	ServiceAccounts func() serviceAccounts.Service
}

type GatewayRestoreService interface {
	Get(ctx context.Context, id string) (*GatewayRestore, *errors.ServiceError)
	GetUnscoped(ctx context.Context, id string) (*GatewayRestore, *errors.ServiceError)
	Create(ctx context.Context, input CreateInput) (*GatewayRestore, *errors.ServiceError)
	Delete(ctx context.Context, id string) *errors.ServiceError
	All(ctx context.Context) (GatewayRestoreList, *errors.ServiceError)
	// UpdateStatus applies the control plane's status write-back.
	UpdateStatus(ctx context.Context, id string, update StatusUpdate) (*GatewayRestore, *errors.ServiceError)
	// RequestRebuild is the platform-admin rebuild action (GTW-BKP-13).
	RequestRebuild(ctx context.Context, id string, sandboxes []string, all bool) (*GatewayRestore, *errors.ServiceError)
	// ReactivateGateway makes the restore's gateway live again (GTW-BKP-11).
	ReactivateGateway(ctx context.Context, id string, input gateways.ReactivationInput) (string, *errors.ServiceError)
	// RestoreServiceAccountClients recreates the restored service accounts'
	// Keycloak clients (GTW-BKP-11 step 5).
	RestoreServiceAccountClients(ctx context.Context, id string, serviceAccountsJSON string) ([]serviceAccounts.RestoredClient, *errors.ServiceError)
	// CompleteRestoredServiceAccounts records the grant move and each account's
	// final status (GTW-BKP-12).
	CompleteRestoredServiceAccounts(ctx context.Context, id string, outcomes []serviceAccounts.RestoreOutcome) *errors.ServiceError
}

func NewGatewayRestoreService(dao GatewayRestoreDao, events services.EventService, lockFactory db.LockFactory, deps Dependencies) GatewayRestoreService {
	return &sqlGatewayRestoreService{dao: dao, events: events, lockFactory: lockFactory, deps: deps}
}

var _ GatewayRestoreService = &sqlGatewayRestoreService{}

type sqlGatewayRestoreService struct {
	dao         GatewayRestoreDao
	events      services.EventService
	lockFactory db.LockFactory
	deps        Dependencies
}

func (s *sqlGatewayRestoreService) Get(ctx context.Context, id string) (*GatewayRestore, *errors.ServiceError) {
	item, err := s.dao.Get(ctx, id)
	if err != nil {
		return nil, services.HandleGetError("GatewayRestore", "id", id, err)
	}
	return item, nil
}

func (s *sqlGatewayRestoreService) GetUnscoped(ctx context.Context, id string) (*GatewayRestore, *errors.ServiceError) {
	item, err := s.dao.GetUnscoped(ctx, id)
	if err != nil {
		return nil, services.HandleGetError("GatewayRestore", "id", id, err)
	}
	return item, nil
}

func (s *sqlGatewayRestoreService) All(ctx context.Context) (GatewayRestoreList, *errors.ServiceError) {
	items, err := s.dao.All(ctx)
	if err != nil {
		return nil, errors.GeneralError("unable to list gateway restores: %s", err)
	}
	return items, nil
}

// Create records a restore request after checking the preconditions and
// resolving the destination cluster (GTW-BKP-09). A failed precondition is a
// 409 naming it; no eligible cluster is a validation error naming the selector.
func (s *sqlGatewayRestoreService) Create(ctx context.Context, input CreateInput) (*GatewayRestore, *errors.ServiceError) {
	backupID := strings.TrimSpace(input.BackupID)
	if backupID == "" {
		return nil, errors.Validation("backup_id is required")
	}
	rebuild := input.RebuildSandboxes
	if rebuild == "" {
		rebuild = RebuildNone
	}
	if rebuild != RebuildNone && rebuild != RebuildAll {
		return nil, errors.Validation("rebuild_sandboxes must be %q or %q", RebuildNone, RebuildAll)
	}
	var target *string
	if input.TargetCluster != nil {
		name := strings.TrimSpace(*input.TargetCluster)
		if name == "" {
			return nil, errors.Validation("target_cluster must name a ManagedCluster when set")
		}
		target = &name
	}

	backupsSvc, gatewaysSvc := s.deps.backups(), s.deps.gateways()
	if backupsSvc == nil || gatewaysSvc == nil {
		return nil, errors.GeneralError("gateway backup or gateway service is not available")
	}
	// The backup's row lock serializes this create with a delete of the
	// backup (GTW-BKP-15): a backup deleted first is not found here, and a
	// delete that waits sees this restore.
	backup, svcErr := backupsSvc.GetForUpdate(ctx, backupID)
	if svcErr != nil {
		if svcErr.Is404() {
			return nil, errors.Conflict("backup %s does not exist", backupID)
		}
		return nil, svcErr
	}
	if backup.Phase != gatewayBackups.PhaseSucceeded {
		return nil, errors.Conflict("backup %s is %s, not %s", backupID, backup.Phase, gatewayBackups.PhaseSucceeded)
	}

	lockOwnerID, err := s.lockFactory.NewAdvisoryLock(ctx, backup.GatewayID, restoreLockType)
	if err != nil {
		return nil, errors.DatabaseAdvisoryLock(err)
	}
	defer s.lockFactory.Unlock(ctx, lockOwnerID)

	gateway, svcErr := gatewaysSvc.GetUnscoped(ctx, backup.GatewayID)
	if svcErr != nil {
		if svcErr.Is404() {
			return nil, errors.Conflict("gateway %s of backup %s does not exist", backup.GatewayID, backupID)
		}
		return nil, svcErr
	}
	if !gateway.DeletedAt.Valid {
		return nil, errors.Conflict("gateway %s still exists; delete it and wait for its deletion to finalize before restoring", gateway.ID)
	}
	if gateway.DeletionFinalizedAt == nil {
		return nil, errors.Conflict("deletion of gateway %s is not finalized yet", gateway.ID)
	}
	active, err := s.dao.HasActiveRestoreForGateway(ctx, gateway.ID)
	if err != nil {
		return nil, errors.GeneralError("unable to check restores of gateway %s: %s", gateway.ID, err)
	}
	if active {
		return nil, errors.Conflict("another restore of gateway %s is in progress", gateway.ID)
	}

	clusterID, svcErr := s.resolveDestination(ctx, gateway, backup, target)
	if svcErr != nil {
		return nil, svcErr
	}
	restore := &GatewayRestore{
		BackupID:         backup.ID,
		TargetCluster:    target,
		ClusterID:        clusterID,
		GatewayID:        backup.GatewayID,
		CreatedBy:        rbac.CallerSubject(ctx),
		Phase:            PhasePending,
		RebuildSandboxes: rebuild,
	}
	created, err := s.dao.Create(ctx, restore)
	if err != nil {
		return nil, services.HandleCreateError("GatewayRestore", err)
	}
	if svcErr := s.emit(ctx, GatewayRestoreEventSource, created.ID, api.CreateEventType); svcErr != nil {
		return nil, svcErr
	}
	return created, nil
}

// resolveDestination applies the gateway placement resolver to the backup's
// placement intent plus the purpose/gateway-backup capability (GTW-BKP-09). An
// explicit target replaces the intent with that cluster's identity selector and
// must also have a connected control plane. A restore is never late-bound.
func (s *sqlGatewayRestoreService) resolveDestination(ctx context.Context, gateway *gateways.Gateway, backup *gatewayBackups.GatewayBackup, target *string) (string, *errors.ServiceError) {
	clustersSvc := s.deps.clusters()
	resolve := s.deps.placement()
	if clustersSvc == nil || resolve == nil {
		return "", errors.GeneralError("managed cluster placement is not available")
	}
	var intent openapi.GatewayPlacementIntent
	switch {
	case target != nil:
		intent.Selector = []string{managedClusterSelectorPrefix + *target}
	default:
		stored, ok := storedPlacement(gateway.Placement)
		if ok {
			intent = stored
		} else {
			// A gateway pinned by cluster_id stores no selector: restore it onto
			// the cluster it was backed up on.
			source, svcErr := clustersSvc.Get(ctx, backup.ClusterID)
			if svcErr != nil {
				if svcErr.Is404() {
					return "", errors.Validation("backup %s has no stored placement selector and its source cluster %s is not registered; set target_cluster", backup.ID, backup.ClusterID)
				}
				return "", svcErr
			}
			intent.Selector = []string{managedClusterSelectorPrefix + source.Name}
		}
	}
	if !containsLabel(intent.Selector, backupcontract.CapabilityGatewayBackup) {
		intent.Selector = append(intent.Selector, backupcontract.CapabilityGatewayBackup)
	}

	clusterID, resolved, svcErr := resolve(ctx, intent)
	if svcErr != nil {
		if svcErr.HttpCode == http.StatusBadRequest {
			return "", errors.Validation("no eligible ManagedCluster for restore placement selector %s: %s", describeIntent(intent), svcErr.Reason)
		}
		return "", svcErr
	}
	if !resolved || clusterID == "" {
		return "", errors.Validation("no eligible ManagedCluster for restore placement selector %s", describeIntent(intent))
	}
	// A named cluster, whether from target_cluster or from a stored or pinned
	// managed-cluster/ token, must have a connected control plane: the restore
	// is never late-bound (GTW-BKP-09).
	if target != nil || namesCluster(intent.Selector) {
		cluster, svcErr := clustersSvc.Get(ctx, clusterID)
		if svcErr != nil {
			return "", svcErr
		}
		if !gateways.PlacementControlPlaneConnected(cluster.LastSeenAt, time.Now()) {
			return "", errors.Validation("no eligible ManagedCluster for restore placement selector %s: managed cluster %s has no connected control plane", describeIntent(intent), cluster.Name)
		}
	}
	return clusterID, nil
}

// namesCluster reports whether a selector holds a managed-cluster/ identity
// token.
func namesCluster(selector []string) bool {
	for _, label := range selector {
		if strings.HasPrefix(strings.TrimSpace(label), managedClusterSelectorPrefix) {
			return true
		}
	}
	return false
}

// UpdateStatus applies the control plane's status write-back. Under the row
// lock it accepts only the allowed phase transitions (RestoreTransitionAllowed)
// and keeps a sandbox the administrator moved to requested from being reset by
// a stale list. A Succeeded restore accepts only a new sandbox list. When the
// restore becomes Failed, its restored service accounts move to error so
// normal cleanup reclaims their clients (GTW-BKP-11).
func (s *sqlGatewayRestoreService) UpdateStatus(ctx context.Context, id string, update StatusUpdate) (*GatewayRestore, *errors.ServiceError) {
	if !IsRestorePhase(update.Phase) {
		return nil, errors.Validation("phase %q is not a restore phase", update.Phase)
	}
	found, err := s.dao.GetForUpdate(ctx, id)
	if err != nil {
		return nil, services.HandleGetError("GatewayRestore", "id", id, err)
	}
	if !RestoreTransitionAllowed(found.Phase, update.Phase) {
		return nil, errors.Conflict("restore %s cannot move from phase %s to phase %s", id, found.Phase, update.Phase)
	}
	if found.Phase == PhaseSucceeded {
		return s.updateSucceededSandboxes(ctx, found, update)
	}
	if update.Checks != nil {
		if svcErr := validateChecks(*update.Checks); svcErr != nil {
			return nil, svcErr
		}
	}
	if update.Sandboxes != nil {
		merged, svcErr := mergeSandboxes(found.Sandboxes, *update.Sandboxes)
		if svcErr != nil {
			return nil, svcErr
		}
		found.Sandboxes = merged
	}
	if svcErr := applyProgress(found, update); svcErr != nil {
		return nil, svcErr
	}
	becameFailed := update.Phase == PhaseFailed && found.Phase != PhaseFailed
	found.Phase = update.Phase
	found.Message = update.Message
	if update.Checks != nil {
		found.Checks = nullableJSON(*update.Checks)
	}
	if update.ProviderSecretsRestored != nil {
		found.ProviderSecretsRestored = *update.ProviderSecretsRestored
	}
	if update.StartedAt != nil {
		found.StartedAt = update.StartedAt
	}
	if update.CompletedAt != nil {
		found.CompletedAt = update.CompletedAt
	}
	updated, err := s.dao.Replace(ctx, found)
	if err != nil {
		return nil, services.HandleUpdateError("GatewayRestore", err)
	}
	if becameFailed {
		if sa := s.deps.serviceAccounts(); sa != nil {
			if _, problem := sa.FailRestoring(ctx, found.GatewayID); problem != nil {
				db.MarkForRollback(ctx, problem)
				return nil, fromAPIError(problem)
			}
		}
	}
	if svcErr := s.emit(ctx, GatewayRestoreEventSource, id, api.UpdateEventType); svcErr != nil {
		return nil, svcErr
	}
	return updated, nil
}

// applyProgress validates and applies the structured restore progress:
// completed_steps stays between 0 and 5 and never goes back, and only a
// Failed restore holds its gateway.
func applyProgress(found *GatewayRestore, update StatusUpdate) *errors.ServiceError {
	if update.CompletedSteps != nil {
		steps := *update.CompletedSteps
		if steps < 0 || steps > MaxCompletedSteps {
			return errors.Validation("completed_steps must be between 0 and %d", MaxCompletedSteps)
		}
		if steps < found.CompletedSteps {
			return errors.Conflict("restore %s has completed %d steps; completed_steps cannot go back to %d", found.ID, found.CompletedSteps, steps)
		}
		found.CompletedSteps = steps
	}
	if update.CheckingStartedAt != nil {
		found.CheckingStartedAt = update.CheckingStartedAt
	}
	if update.HoldsGateway != nil {
		if *update.HoldsGateway && update.Phase != PhaseFailed {
			return errors.Validation("only a %s restore can hold its gateway", PhaseFailed)
		}
		found.HoldsGateway = *update.HoldsGateway
	}
	return nil
}

// updateSucceededSandboxes applies a status write-back to a Succeeded restore:
// only its sandbox list changes (GTW-BKP-13); every other field is frozen.
func (s *sqlGatewayRestoreService) updateSucceededSandboxes(ctx context.Context, found *GatewayRestore, update StatusUpdate) (*GatewayRestore, *errors.ServiceError) {
	if update.Sandboxes == nil {
		return nil, errors.Conflict("restore %s is %s; only its sandbox list can change", found.ID, PhaseSucceeded)
	}
	merged, svcErr := mergeSandboxes(found.Sandboxes, *update.Sandboxes)
	if svcErr != nil {
		return nil, svcErr
	}
	found.Sandboxes = merged
	updated, err := s.dao.Replace(ctx, found)
	if err != nil {
		return nil, services.HandleUpdateError("GatewayRestore", err)
	}
	if svcErr := s.emit(ctx, GatewayRestoreEventSource, found.ID, api.UpdateEventType); svcErr != nil {
		return nil, svcErr
	}
	return updated, nil
}

// RequestRebuild sets rebuild_state requested on the named sandboxes of a
// Succeeded restore, or on every pending or failed one for all (GTW-BKP-13).
// Naming a sandbox that is requested, rebuilding, rebuilt, or unknown is a 409
// naming it; all is a 409 only when no sandbox is pending or failed.
func (s *sqlGatewayRestoreService) RequestRebuild(ctx context.Context, id string, names []string, all bool) (*GatewayRestore, *errors.ServiceError) {
	if all && len(names) > 0 {
		return nil, errors.Validation("name sandboxes or request all, not both")
	}
	if !all && len(names) == 0 {
		return nil, errors.Validation("name at least one sandbox as workspace/name, or request all")
	}
	for _, name := range names {
		if _, _, ok := splitSandboxName(name); !ok {
			return nil, errors.Validation("sandbox %q is not workspace/name", name)
		}
	}
	restore, err := s.dao.GetForUpdate(ctx, id)
	if err != nil {
		return nil, services.HandleGetError("GatewayRestore", "id", id, err)
	}
	if restore.Phase != PhaseSucceeded {
		return nil, errors.Conflict("restore %s is %s; sandboxes can be rebuilt only after it is %s", id, restore.Phase, PhaseSucceeded)
	}
	entries, svcErr := parseSandboxes(restore.Sandboxes)
	if svcErr != nil {
		return nil, svcErr
	}
	selected := 0
	if all {
		for i := range entries {
			if selectable(entries[i].RebuildState) {
				entries[i].RebuildState = backupcontract.RebuildRequested
				entries[i].Message = ""
				selected++
			}
		}
		if selected == 0 {
			return nil, errors.Conflict("restore %s has no sandbox in rebuild_state %s or %s", id, backupcontract.RebuildPending, backupcontract.RebuildFailed)
		}
	} else {
		index := make(map[string]int, len(entries))
		for i, entry := range entries {
			index[entry.Workspace+"/"+entry.Name] = i
		}
		seen := make(map[string]bool, len(names))
		for _, name := range names {
			if seen[name] {
				continue
			}
			seen[name] = true
			i, ok := index[name]
			if !ok {
				return nil, errors.Conflict("sandbox %s is not in restore %s", name, id)
			}
			if !selectable(entries[i].RebuildState) {
				return nil, errors.Conflict("sandbox %s is %s; only a %s or %s sandbox can be rebuilt", name, entries[i].RebuildState, backupcontract.RebuildPending, backupcontract.RebuildFailed)
			}
			entries[i].RebuildState = backupcontract.RebuildRequested
			entries[i].Message = ""
		}
	}
	encoded, err := json.Marshal(entries)
	if err != nil {
		return nil, errors.GeneralError("unable to encode the sandboxes of restore %s: %s", id, err)
	}
	value := string(encoded)
	restore.Sandboxes = &value
	updated, err := s.dao.Replace(ctx, restore)
	if err != nil {
		return nil, services.HandleUpdateError("GatewayRestore", err)
	}
	if svcErr := s.emit(ctx, GatewayRestoreEventSource, id, api.UpdateEventType); svcErr != nil {
		return nil, svcErr
	}
	return updated, nil
}

// Delete soft-deletes a restore in a terminal phase with no sandbox rebuild
// open (GTW-BKP-15). It refuses a Failed restore that holds its gateway
// (holds_gateway) while the gateway is live and no newer restore of it exists:
// that restore is what holds the gateway's provisioning across a controller
// restart (GTW-BKP-11), so it can be deleted only after the gateway is.
func (s *sqlGatewayRestoreService) Delete(ctx context.Context, id string) *errors.ServiceError {
	restore, svcErr := s.Get(ctx, id)
	if svcErr != nil {
		return svcErr
	}
	if !IsTerminalPhase(restore.Phase) {
		return errors.Conflict("restore %s is %s; it can be deleted only when it is %s or %s", id, restore.Phase, PhaseSucceeded, PhaseFailed)
	}
	if restore.Phase == PhaseFailed && restore.HoldsGateway {
		if svcErr := s.requireHoldReleased(ctx, restore); svcErr != nil {
			return svcErr
		}
	}
	entries, svcErr := parseSandboxes(restore.Sandboxes)
	if svcErr != nil {
		return svcErr
	}
	for _, entry := range entries {
		if entry.RebuildState == backupcontract.RebuildRequested || entry.RebuildState == backupcontract.RebuildRebuilding {
			return errors.Conflict("restore %s has sandbox %s/%s %s", id, entry.Workspace, entry.Name, entry.RebuildState)
		}
	}
	if err := s.dao.Delete(ctx, id); err != nil {
		return services.HandleDeleteError("GatewayRestore", errors.GeneralError("%s", err))
	}
	return s.emit(ctx, GatewayRestoreEventSource, id, api.DeleteEventType)
}

// requireHoldReleased refuses to delete a Failed restore that still holds its
// gateway: the gateway is live and no newer restore of it exists.
func (s *sqlGatewayRestoreService) requireHoldReleased(ctx context.Context, restore *GatewayRestore) *errors.ServiceError {
	gatewaysSvc := s.deps.gateways()
	if gatewaysSvc == nil {
		return errors.GeneralError("gateway service is not available")
	}
	gateway, svcErr := gatewaysSvc.GetUnscoped(ctx, restore.GatewayID)
	if svcErr != nil {
		if svcErr.Is404() {
			return nil
		}
		return svcErr
	}
	if gateway.DeletedAt.Valid {
		return nil
	}
	newer, err := s.dao.HasNewerRestore(ctx, restore)
	if err != nil {
		return errors.GeneralError("unable to check restores of gateway %s: %s", restore.GatewayID, err)
	}
	if newer {
		return nil
	}
	return errors.Conflict("restore %s failed after gateway %s was reactivated and holds its provisioning; delete the gateway first, then this restore", restore.ID, restore.GatewayID)
}

// ReactivateGateway makes the restore's deleted gateway live again on the
// restore's cluster, in the caller's transaction (GTW-BKP-11). It acts only on a
// restore in phase Restoring and is idempotent for the same restore.
func (s *sqlGatewayRestoreService) ReactivateGateway(ctx context.Context, id string, input gateways.ReactivationInput) (string, *errors.ServiceError) {
	restore, svcErr := s.restoringRestore(ctx, id)
	if svcErr != nil {
		return "", svcErr
	}
	gatewaysSvc := s.deps.gateways()
	if gatewaysSvc == nil {
		return "", errors.GeneralError("gateway service is not available")
	}
	input.ClusterID = restore.ClusterID
	if _, svcErr := gatewaysSvc.Reactivate(ctx, restore.GatewayID, input); svcErr != nil {
		return "", svcErr
	}
	return restore.GatewayID, nil
}

// RestoreServiceAccountClients recreates the Keycloak clients of the restore's
// service accounts with their backed-up client IDs and secrets (GTW-BKP-11 step
// 5). serviceAccountsJSON is the service-accounts item; it is never stored.
func (s *sqlGatewayRestoreService) RestoreServiceAccountClients(ctx context.Context, id string, serviceAccountsJSON string) ([]serviceAccounts.RestoredClient, *errors.ServiceError) {
	restore, svcErr := s.restoringRestore(ctx, id)
	if svcErr != nil {
		return nil, svcErr
	}
	var items []backupcontract.ServiceAccountItem
	if strings.TrimSpace(serviceAccountsJSON) != "" {
		if err := json.Unmarshal([]byte(serviceAccountsJSON), &items); err != nil {
			// The decoder error can quote input; do not echo it.
			return nil, errors.Validation("service_accounts_json is not a list of service accounts")
		}
	}
	sa := s.deps.serviceAccounts()
	if sa == nil {
		return nil, errors.GeneralError("service-account service is not available")
	}
	results, problem := sa.RestoreClients(ctx, restore.GatewayID, items)
	if problem != nil {
		return nil, fromAPIError(problem)
	}
	return results, nil
}

// CompleteRestoredServiceAccounts records the controller's grant move and each
// restored account's final status, then emits the changed WorkspaceMemberships'
// events so they are realized with the new subjects (GTW-BKP-12).
func (s *sqlGatewayRestoreService) CompleteRestoredServiceAccounts(ctx context.Context, id string, outcomes []serviceAccounts.RestoreOutcome) *errors.ServiceError {
	restore, svcErr := s.restoringRestore(ctx, id)
	if svcErr != nil {
		return svcErr
	}
	sa := s.deps.serviceAccounts()
	if sa == nil {
		return errors.GeneralError("service-account service is not available")
	}
	changed, problem := sa.CompleteRestore(ctx, restore.GatewayID, outcomes)
	if problem != nil {
		return fromAPIError(problem)
	}
	for _, membershipID := range changed {
		if svcErr := s.emit(ctx, workspaceMembershipEventSource, membershipID, api.UpdateEventType); svcErr != nil {
			return svcErr
		}
	}
	return nil
}

func (s *sqlGatewayRestoreService) restoringRestore(ctx context.Context, id string) (*GatewayRestore, *errors.ServiceError) {
	restore, svcErr := s.Get(ctx, id)
	if svcErr != nil {
		return nil, svcErr
	}
	if restore.Phase != PhaseRestoring {
		return nil, errors.Conflict("restore %s is %s, not %s", id, restore.Phase, PhaseRestoring)
	}
	return restore, nil
}

func (s *sqlGatewayRestoreService) emit(ctx context.Context, source, id string, eventType api.EventType) *errors.ServiceError {
	if _, err := s.events.Create(ctx, &api.Event{Source: source, SourceID: id, EventType: eventType}); err != nil {
		return services.HandleCreateError("GatewayRestore event", err)
	}
	return nil
}

func (d Dependencies) backups() gatewayBackups.GatewayBackupService {
	if d.Backups == nil {
		return nil
	}
	return d.Backups()
}

func (d Dependencies) gateways() gateways.GatewayService {
	if d.Gateways == nil {
		return nil
	}
	return d.Gateways()
}

func (d Dependencies) placement() gateways.PlacementResolver {
	if d.Placement == nil {
		return nil
	}
	return d.Placement()
}

func (d Dependencies) clusters() managedClusters.ManagedClusterService {
	if d.Clusters == nil {
		return nil
	}
	return d.Clusters()
}

func (d Dependencies) serviceAccounts() serviceAccounts.Service {
	if d.ServiceAccounts == nil {
		return nil
	}
	return d.ServiceAccounts()
}

// fromAPIError maps a service-account problem to a service error with the same
// HTTP status. Its message never carries a secret.
func fromAPIError(problem *serviceAccounts.APIError) *errors.ServiceError {
	switch problem.Status {
	case http.StatusBadRequest:
		return errors.Validation("%s", problem.Message)
	case http.StatusNotFound:
		return errors.NotFound("%s", problem.Message)
	case http.StatusConflict:
		return errors.Conflict("%s", problem.Message)
	}
	svcErr := errors.GeneralError("%s", problem.Message)
	if problem.Status == http.StatusServiceUnavailable {
		svcErr.HttpCode = http.StatusServiceUnavailable
	}
	return svcErr
}

// storedPlacement decodes the gateway's persisted placement document.
func storedPlacement(stored *string) (openapi.GatewayPlacementIntent, bool) {
	if stored == nil || strings.TrimSpace(*stored) == "" {
		return openapi.GatewayPlacementIntent{}, false
	}
	var parsed struct {
		Selector         []string `json:"selector"`
		ExcludedSelector []string `json:"excludedSelector"`
	}
	if err := json.Unmarshal([]byte(*stored), &parsed); err != nil || len(parsed.Selector) == 0 {
		return openapi.GatewayPlacementIntent{}, false
	}
	return openapi.GatewayPlacementIntent{
		Selector:         append([]string(nil), parsed.Selector...),
		ExcludedSelector: append([]string(nil), parsed.ExcludedSelector...),
	}, true
}

func containsLabel(labels []string, label string) bool {
	for _, l := range labels {
		if strings.TrimSpace(l) == label {
			return true
		}
	}
	return false
}

func describeIntent(intent openapi.GatewayPlacementIntent) string {
	out := "[" + strings.Join(intent.Selector, ", ") + "]"
	if len(intent.ExcludedSelector) > 0 {
		out += " excluding [" + strings.Join(intent.ExcludedSelector, ", ") + "]"
	}
	return out
}

func selectable(state string) bool {
	return state == backupcontract.RebuildPending || state == backupcontract.RebuildFailed
}

func splitSandboxName(name string) (string, string, bool) {
	workspace, sandbox, ok := strings.Cut(name, "/")
	if !ok || workspace == "" || sandbox == "" || strings.Contains(sandbox, "/") {
		return "", "", false
	}
	return workspace, sandbox, true
}

func parseSandboxes(stored *string) ([]backupcontract.Sandbox, *errors.ServiceError) {
	if stored == nil || strings.TrimSpace(*stored) == "" {
		return []backupcontract.Sandbox{}, nil
	}
	var entries []backupcontract.Sandbox
	if err := json.Unmarshal([]byte(*stored), &entries); err != nil {
		return nil, errors.GeneralError("stored sandboxes are not a sandbox list: %s", err)
	}
	return entries, nil
}

func isRebuildState(state string) bool {
	switch state {
	case backupcontract.RebuildPending, backupcontract.RebuildRequested, backupcontract.RebuildRebuilding,
		backupcontract.RebuildRebuilt, backupcontract.RebuildFailed:
		return true
	}
	return false
}

// mergeSandboxes validates the control plane's sandbox list and keeps a
// requested entry requested when the incoming list still shows it pending or
// failed: the control plane had not yet seen the administrator's request.
func mergeSandboxes(stored *string, incoming string) (*string, *errors.ServiceError) {
	var next []backupcontract.Sandbox
	if err := json.Unmarshal([]byte(incoming), &next); err != nil {
		return nil, errors.Validation("sandboxes_json is not a sandbox list")
	}
	current, svcErr := parseSandboxes(stored)
	if svcErr != nil {
		return nil, svcErr
	}
	requested := make(map[string]bool, len(current))
	for _, entry := range current {
		if entry.RebuildState == backupcontract.RebuildRequested {
			requested[entry.Workspace+"/"+entry.Name] = true
		}
	}
	for i, entry := range next {
		if entry.Workspace == "" || entry.Name == "" {
			return nil, errors.Validation("sandboxes_json entry %d needs workspace and name", i)
		}
		if !isRebuildState(entry.RebuildState) {
			return nil, errors.Validation("sandboxes_json entry %s/%s has unknown rebuild_state %q", entry.Workspace, entry.Name, entry.RebuildState)
		}
		if requested[entry.Workspace+"/"+entry.Name] && selectable(entry.RebuildState) {
			next[i].RebuildState = backupcontract.RebuildRequested
			next[i].Message = ""
		}
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		return nil, errors.GeneralError("unable to encode sandboxes: %s", err)
	}
	value := string(encoded)
	return &value, nil
}

func validateChecks(raw string) *errors.ServiceError {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var checks []backupcontract.Check
	if err := json.Unmarshal([]byte(raw), &checks); err != nil {
		return errors.Validation("checks_json is not a list of checks")
	}
	for i, check := range checks {
		if check.Name == "" {
			return errors.Validation("checks_json entry %d needs a name", i)
		}
	}
	return nil
}

func nullableJSON(raw string) *string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	return &raw
}
