package gateways

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"log/slog"
	"net/http"
	"reflect"

	"gorm.io/gorm"

	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

const gatewaysLockType db.LockType = "gateways"

type GatewayService interface {
	Get(ctx context.Context, id string) (*Gateway, *errors.ServiceError)
	GetUnscoped(ctx context.Context, id string) (*Gateway, *errors.ServiceError)
	Create(ctx context.Context, gateway *Gateway) (*Gateway, *errors.ServiceError)
	Replace(ctx context.Context, gateway *Gateway) (*Gateway, *errors.ServiceError)
	Delete(ctx context.Context, id string) *errors.ServiceError

	// FinalizeDeletion records that the control plane has finished reclaiming every
	// Gateway-owned resource for a deleted gateway (GTW-DEL-01), resolving its
	// durable delete convergence window (OBS-SLI-01.03). It is idempotent and a
	// no-op when no open delete window remains.
	FinalizeDeletion(ctx context.Context, id string) *errors.ServiceError

	All(ctx context.Context) (GatewayList, *errors.ServiceError)

	// AdjustActiveSandboxCount applies a relative delta to the
	// active_sandbox_count of the gateway backing the given namespace and returns
	// the resulting count. It is a no-op returning 0 when no live gateway backs
	// the namespace.
	AdjustActiveSandboxCount(ctx context.Context, namespace string, delta int) (int, *errors.ServiceError)

	// SetActiveSandboxCount sets the active_sandbox_count of the gateway backing
	// the given namespace to an absolute value and returns it (self-heal path).
	SetActiveSandboxCount(ctx context.Context, namespace string, count int) (int, *errors.ServiceError)

	// SetGatewayVersion sets the last runtime version that the health reconciler
	// observed. It does not change any other gateway field.
	SetGatewayVersion(ctx context.Context, id, version string) (string, *errors.ServiceError)

	FindByIDs(ctx context.Context, ids []string) (GatewayList, *errors.ServiceError)

	// FindUnplaced returns late-bound gateways awaiting placement (persisted
	// placement selector, empty cluster_id). The API server re-resolves these when
	// a matching ManagedCluster appears.
	FindUnplaced(ctx context.Context) (GatewayList, *errors.ServiceError)

	// ClusterIDByNamespace returns the cluster the live gateway backing
	// namespace is assigned to; found is false when no live gateway backs it.
	ClusterIDByNamespace(ctx context.Context, namespace string) (clusterID string, found bool, svcErr *errors.ServiceError)

	// CountByPhase returns the number of gateways in each phase.
	CountByPhase(ctx context.Context) (map[string]int64, *errors.ServiceError)

	OnUpsert(ctx context.Context, id string) error
	OnDelete(ctx context.Context, id string) error
}

// GatewayBindingCleaner deletes every role binding scoped to a gateway. The
// gateway delete calls it in the same transaction as the row delete, so no
// binding outlives its gateway.
type GatewayBindingCleaner func(ctx context.Context, gatewayID string) *errors.ServiceError

// NewGatewayService builds the gateway service. bindingCleaner may be nil when
// the role bindings plugin is absent; the gateway delete then skips binding
// cleanup.
func NewGatewayService(
	lockFactory db.LockFactory,
	gatewayDao GatewayDao,
	events services.EventService,
	bindingCleaner GatewayBindingCleaner,
) GatewayService {
	return newGatewayService(lockFactory, gatewayDao, events, bindingCleaner, nil)
}

// newGatewayService is the internal constructor that also wires the durable
// change-convergence store (OBS-SLI-01 through OBS-SLI-04). A nil convergence
// store disables convergence tracking (the exported NewGatewayService path, used
// where tracking is not under test); the production plugin wires a real store.
func newGatewayService(
	lockFactory db.LockFactory,
	gatewayDao GatewayDao,
	events services.EventService,
	bindingCleaner GatewayBindingCleaner,
	convergence *convergenceStore,
) GatewayService {
	return &sqlGatewayService{
		lockFactory:    lockFactory,
		gatewayDao:     gatewayDao,
		events:         events,
		bindingCleaner: bindingCleaner,
		convergence:    convergence,
	}
}

var _ GatewayService = &sqlGatewayService{}

type sqlGatewayService struct {
	lockFactory    db.LockFactory
	gatewayDao     GatewayDao
	events         services.EventService
	bindingCleaner GatewayBindingCleaner
	convergence    *convergenceStore
}

func (s *sqlGatewayService) OnUpsert(ctx context.Context, id string) error {
	gateway, err := s.gatewayDao.Get(ctx, id)
	if err != nil {
		return err
	}

	slog.InfoContext(ctx, "Do idempotent somethings with this gateway", "gateway_id", gateway.ID)

	return nil
}

func (s *sqlGatewayService) OnDelete(ctx context.Context, id string) error {
	slog.InfoContext(ctx, "This gateway has been deleted", "gateway_id", id)
	return nil
}

func (s *sqlGatewayService) Get(ctx context.Context, id string) (*Gateway, *errors.ServiceError) {
	gateway, err := s.gatewayDao.Get(ctx, id)
	if err != nil {
		return nil, services.HandleGetError("Gateway", "id", id, err)
	}
	return gateway, nil
}

func (s *sqlGatewayService) GetUnscoped(ctx context.Context, id string) (*Gateway, *errors.ServiceError) {
	gateway, err := s.gatewayDao.GetUnscoped(ctx, id)
	if err != nil {
		return nil, services.HandleGetError("Gateway", "id", id, err)
	}
	return gateway, nil
}

func (s *sqlGatewayService) Create(ctx context.Context, gateway *Gateway) (*Gateway, *errors.ServiceError) {
	// Default-deny field policy: a user or import caller may create a gateway with only
	// name + placement; a platform-managed field is rejected (PLAT-DATA-23 / SEC-RBAC-18).
	// Only a control-plane internal write bypasses this. It runs before the
	// dedicated_route translation below, so the route document the API server applies
	// on the caller's behalf is never mistaken for a caller-supplied route.
	kind := rbac.GatewayWriterKindFromContext(ctx)
	if svcErr := enforceGatewayFieldPolicyCreate(kind, gateway); svcErr != nil {
		return nil, svcErr
	}
	// dedicated_route translation: reject an import request for it (imports may not
	// opt a gateway in) and otherwise apply the platform-managed route opt-in
	if svcErr := applyGatewayDedicatedRouteCreateRequest(kind, gateway); svcErr != nil {
		return nil, svcErr
	}
	// The route.certificate opt-in is validated at the API boundary, not just
	// during provisioning: an invalid shape would otherwise be accepted and only
	// fail asynchronously in the control plane, with the actionable detail buried
	// in controller logs rather than the user-visible condition message. The
	// route field is control-plane-authored (PLAT-DATA-23), so this guards the
	// privileged authoring path, and running it after the default above means the
	// server-applied dedicated-route route is validated by the same check.
	if svcErr := validateRouteCertificateShape(gateway.Route); svcErr != nil {
		return nil, svcErr
	}
	// workspace_mode operator opt-in: reject an import create that sets the field,
	// and reject a user-supplied shared/managed (only operator is caller-settable).
	// An entitled user-supplied operator is allowed here; the entitlement itself is
	// checked at the create boundary (operatorWorkspaceAuthorizer). OSG-OPWS-01.
	if svcErr := applyGatewayWorkspaceModeCreateRequest(kind, gateway); svcErr != nil {
		return nil, svcErr
	}
	// workspace_mode default: the API server applies the managed default here, after
	// the policy check, so every creator class that supplies no value (REST, gRPC,
	// import, control plane) gets it; a valid caller/control-plane value is kept and
	// vocabulary-validated (OSG-CORE-18).
	if svcErr := applyGatewayWorkspaceCreateDefault(gateway); svcErr != nil {
		return nil, svcErr
	}
	// A new managed gateway defaults exposure on; every other mode records no
	// choice (OSG-SVCX-02.01).
	gateway.ServiceDiscoveryEnabled = nil
	gateway.ServiceExposureGeneration = 0
	gateway.ObservedServiceExposureGeneration = 0
	gateway.ServiceExposureState = nil
	gateway.ServiceExposureReason = nil
	// A gateway created with service exposure never has gateway-mediated
	// service routing: a new managed gateway stores the routing record
	// disabled, and every other mode leaves it absent (OSG-SVXT-01).
	gateway.GatewayServiceRouting = nil
	gateway.ServiceRoutingCutoverPhase = nil
	gateway.ServiceRoutingCutoverReason = nil
	gateway.ServiceRoutingCutoverRequestedBy = nil
	gateway.ServiceRoutingCutoverRequestedAt = nil
	if gateway.supportsServices() {
		enabled := true
		gateway.ServiceDiscoveryEnabled = &enabled
		gateway.ServiceExposureGeneration = 1
		disabled := serviceRoutingDisabled
		gateway.GatewayServiceRouting = &disabled
	}
	gateway.CaptureTraceContext(ctx)
	gateway, err := s.gatewayDao.Create(ctx, gateway)
	if err != nil {
		return nil, services.HandleCreateError("Gateway", err)
	}

	// Open the create convergence window in the same transaction as the row
	// create, with its clock starting at the create time (OBS-SLI-01.01).
	if s.convergence != nil {
		if err := s.convergence.onCreate(ctx, gateway.ID, gateway.CreatedAt); err != nil {
			db.MarkForRollback(ctx, err)
			return nil, services.HandleCreateError("Gateway", err)
		}
	}

	_, evErr := s.events.Create(ctx, &api.Event{
		Source:    "Gateways",
		SourceID:  gateway.ID,
		EventType: api.CreateEventType,
	})
	if evErr != nil {
		return nil, services.HandleCreateError("Gateway", evErr)
	}

	return gateway, nil
}

func (s *sqlGatewayService) Replace(ctx context.Context, gateway *Gateway) (*Gateway, *errors.ServiceError) {
	lockOwnerID, err := s.lockFactory.NewAdvisoryLock(ctx, gateway.ID, gatewaysLockType)
	if err != nil {
		return nil, errors.DatabaseAdvisoryLock(err)
	}
	defer s.lockFactory.Unlock(ctx, lockOwnerID)
	gateway.CaptureTraceContext(ctx)

	// generation is API-server-owned: increment it iff a desired-spec field
	// changed, and never trust a client-supplied value. observed_generation is a
	// monotonic convergence latch written only by the control plane. See
	// data-model.spec.md § Gateway Generation Tracking.
	current, getErr := s.gatewayDao.Get(ctx, gateway.ID)
	if getErr != nil {
		return nil, services.HandleGetError("Gateway", "id", gateway.ID, getErr)
	}

	// route.certificate is a provision-time-only opt-in (docs/investigations/
	// per-gateway-certificates.md §7.7): the dedicated certificate provisioning
	// path is chosen when the gateway is created, so any update that adds,
	// removes, or alters the key is rejected. Other route sub-keys (e.g. host)
	// keep their normal update semantics. Checked before the default-deny field
	// policy below so a route.certificate mutation gets this specific, actionable
	// conflict rather than the generic field-policy rejection (an unchanged route
	// is a no-op for both checks).
	if routeCertificateChanged(current.Route, gateway.Route) {
		return nil, errors.Conflict("%s", routeCertificateImmutableReason)
	}
	// dedicated_route is create-only (the placement/cluster_id ownership class), so
	// a request to add or remove it after creation is rejected for every writer
	// class with delete-and-recreate guidance, checked before the field policy so
	// the caller gets that specific reason rather than the generic rejection. An
	// unchanged resend (including nil vs false) is a no-op.
	if dedicatedRouteChanged(current.DedicatedRoute, gateway.DedicatedRoute) {
		return nil, errors.Conflict("%s", dedicatedRouteImmutableReason)
	}
	// Shape is validated after the immutability check so an update that both
	// alters the opt-in and carries an invalid shape reports the more
	// fundamental provision-time violation.
	if svcErr := validateRouteCertificateShape(gateway.Route); svcErr != nil {
		return nil, svcErr
	}
	// Default-deny field policy: a user or import caller may change only name; any other
	// changed field is rejected (PLAT-DATA-23 / SEC-RBAC-18). Re-sending an unchanged
	// value is a no-op. Only a control-plane internal write bypasses this. Evaluated
	// under the advisory lock so current is the authoritative stored state.
	if svcErr := enforceGatewayFieldPolicyUpdate(ctx, rbac.GatewayWriterKindFromContext(ctx), current, gateway); svcErr != nil {
		return nil, svcErr
	}
	// workspace_mode value semantics apply to every writer class, the control
	// plane included: vocabulary enforced, stored value immutable, an omitted
	// value keeps the stored one (OSG-CORE-18).
	if svcErr := enforceGatewayWorkspaceUpdateSemantics(current, gateway); svcErr != nil {
		return nil, svcErr
	}
	// credential_driver is fixed after creation for every writer class, the
	// control plane included: changing it would orphan stored provider
	// credentials (OSG-CRED-13).
	if svcErr := enforceGatewayCredentialDriverUpdateSemantics(current, gateway); svcErr != nil {
		return nil, svcErr
	}
	// An owner/admin exposure PATCH changes the setting only when it differs
	// from the value stored under this lock. Deciding here, not from the
	// handler's earlier read, keeps concurrent PATCHes from skipping the
	// generation increment, the grant and restart cleanup, or the opt-out
	// (OSG-SVCX-03, OSG-SVXT-04). The DAO advances
	// service_exposure_generation in SQL.
	if ctx.Value(serviceManagerKey{}) == true {
		changed := gateway.ServiceDiscoveryEnabled != nil && !boolPtrEq(current.ServiceDiscoveryEnabled, gateway.ServiceDiscoveryEnabled)
		if gateway.ServiceDiscoveryEnabled == nil {
			gateway.ServiceDiscoveryEnabled = current.ServiceDiscoveryEnabled
		}
		ctx = context.WithValue(ctx, exposureChangedKey{}, changed)
	}
	newGeneration := current.Generation
	if desiredStateChanged(current, gateway) {
		newGeneration = current.Generation + 1
		// A new desired generation restarts provisioning: drop the prior
		// generation's progress so the control plane repopulates it from the
		// beginning. Clearing (rather than merging) is what lets a step legitimately
		// return to Pending/InProgress when the workload is genuinely re-provisioned.
		gateway.ProvisioningConditions = nil
	} else {
		// Same generation: provisioning conditions only move forward. Redundant
		// control-plane reconcile passes -- a watch re-seed on reconnect, or two
		// controller pods overlapping during a rollout (neither serialized end to
		// end) -- replay earlier-stage conditions, and last-writer-wins would let a
		// completed step flip back to InProgress. Merging under this row's advisory
		// lock keeps a Running gateway from ever reporting an unfinished step. See
		// specs/platform/openshell-gateway-health.spec.md.
		merged, mergeErr := mergeMonotonicProvisioningConditions(current.ProvisioningConditions, gateway.ProvisioningConditions)
		if mergeErr != nil {
			return nil, errors.GeneralError("merge provisioning conditions for gateway %s: %s", gateway.ID, mergeErr)
		}
		gateway.ProvisioningConditions = merged
	}
	gateway.Generation = newGeneration
	if gateway.ObservedGeneration != current.ObservedGeneration {
		if gateway.ObservedGeneration < current.ObservedGeneration || gateway.ObservedGeneration > newGeneration {
			return nil, errors.BadRequest(
				"observed_generation %d out of range [%d, %d]",
				gateway.ObservedGeneration, current.ObservedGeneration, newGeneration)
		}
	}

	// An unplaced gateway has no controller. Initialize the service choice
	// exactly once on first placement, under the gateway lock (OSG-SVCX-02.05).
	if current.ClusterId == "" && gateway.ClusterId != "" && gateway.supportsServices() &&
		current.ServiceDiscoveryEnabled == nil && current.GatewayServiceRouting == nil && current.ServiceExposureGeneration == 0 {
		ctx = context.WithValue(ctx, initialServicePlacementKey{}, true)
	}
	updated, err := s.gatewayDao.Replace(ctx, gateway)
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return nil, services.HandleGetError("Gateway", "id", gateway.ID, err)
	}
	if err != nil {
		return nil, services.HandleUpdateError("Gateway", err)
	}
	gateway = updated

	// Reconcile the durable convergence state with this status write in the same
	// transaction, under the advisory lock held above: record transition
	// timestamps, open or advance the window on a generation change, record the
	// provision metrics, and resolve within_10m when the newest generation has
	// converged inside its budget (OBS-SLI-01 / OBS-SLI-02 / OBS-SLI-04).
	if s.convergence != nil {
		if err := s.convergence.onStatusWrite(ctx, current, gateway); err != nil {
			db.MarkForRollback(ctx, err)
			return nil, services.HandleUpdateError("Gateway", err)
		}
	}

	_, evErr := s.events.Create(ctx, &api.Event{
		Source:    "Gateways",
		SourceID:  gateway.ID,
		EventType: api.UpdateEventType,
	})
	if evErr != nil {
		return nil, services.HandleUpdateError("Gateway", evErr)
	}

	return gateway, nil
}

func (s *sqlGatewayService) AdjustActiveSandboxCount(ctx context.Context, namespace string, delta int) (int, *errors.ServiceError) {
	// The DAO emits the Gateway update Event in the same transaction as the count
	// mutation (transactional outbox), so there is no separate event write here to
	// drift from the persisted value.
	count, err := s.gatewayDao.AdjustActiveSandboxCount(ctx, namespace, delta)
	if err != nil {
		return 0, services.HandleUpdateError("Gateway", err)
	}
	return count, nil
}

func (s *sqlGatewayService) SetActiveSandboxCount(ctx context.Context, namespace string, count int) (int, *errors.ServiceError) {
	resulting, err := s.gatewayDao.SetActiveSandboxCount(ctx, namespace, count)
	if err != nil {
		return 0, services.HandleUpdateError("Gateway", err)
	}
	return resulting, nil
}

func (s *sqlGatewayService) SetGatewayVersion(ctx context.Context, id, version string) (string, *errors.ServiceError) {
	resulting, err := s.gatewayDao.SetGatewayVersion(ctx, id, version)
	if err != nil {
		if stderrors.Is(err, gorm.ErrRecordNotFound) {
			return "", services.HandleGetError("Gateway", "id", id, err)
		}
		return "", services.HandleUpdateError("Gateway", err)
	}
	return resulting, nil
}

// desiredStateChanged reports whether any workload-altering (desired-spec) field
// differs between the persisted Gateway and the incoming update. A changed
// target_bundle (PLAT-DATA-33) also counts; deployed_bundle (PLAT-DATA-34)
// never does. Observed fields
// (status, phase, route_address, generation, observed_generation) and identity
// fields (name, namespace) are excluded: they do not alter the live
// workload and must not advance generation. See data-model.spec.md.
func desiredStateChanged(current, next *Gateway) bool {
	return current.ClusterId != next.ClusterId ||
		!jsonEq(current.Placement, next.Placement) ||
		!strEq(current.ExternalDns, next.ExternalDns) ||
		!strEq(current.TlsMode, next.TlsMode) ||
		!strEq(current.ServiceType, next.ServiceType) ||
		!strEq(current.Image, next.Image) ||
		!strEq(current.SupervisorImage, next.SupervisorImage) ||
		!strEq(current.AdditionalCABundle, next.AdditionalCABundle) ||
		!strEq(current.ServerDnsNames, next.ServerDnsNames) ||
		!jsonEq(current.Oidc, next.Oidc) ||
		!jsonEq(current.Route, next.Route) ||
		!strEq(current.CredentialDriver, next.CredentialDriver) ||
		!strEq(current.WorkspaceMode, next.WorkspaceMode) ||
		!strEq(current.TargetBundle, next.TargetBundle)
}

// jsonEq compares two optional JSON documents semantically. Oidc and Route are
// jsonb columns, so the stored text is normalized by PostgreSQL (key order,
// spacing) and never byte-equals the compact JSON a client writes back. A
// byte compare would report a spurious desired-state change on every write,
// bumping generation and re-opening the control plane's convergence gate.
// Unparseable values are treated as changed unless byte-identical.
func jsonEq(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	if *a == *b {
		return true
	}
	var av, bv any
	if json.Unmarshal([]byte(*a), &av) != nil || json.Unmarshal([]byte(*b), &bv) != nil {
		return false
	}
	return reflect.DeepEqual(av, bv)
}

func strEq(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// routeCertificateImmutableReason is the user-facing reason for rejecting a
// route.certificate mutation after creation. It is a named constant so the
// gRPC handler can recognize this one conflict and present it as
// FailedPrecondition instead of the framework's blanket 409-to-AlreadyExists
// mapping (API UX review finding 4): "the resource exists in a state that
// forbids this change", not "you are creating a duplicate".
const routeCertificateImmutableReason = "route.certificate is provision-time only and cannot be added, removed, or changed after gateway creation; delete and re-create the gateway to change certificate provisioning. " +
	"PATCH replaces the whole route document, so keep certificate: {} unchanged when editing other route keys on an opted-in gateway"

// routeCertificate returns the parsed value of the route JSON's certificate
// sub-key. A nil value means the gateway is not opted in to per-gateway
// certificate provisioning: the key is absent, explicitly JSON null, or the
// document is not a JSON object. Any non-null value, including the empty
// object ({}), means opted in. ok is false only when the route text is not
// valid JSON at all; such a write cannot pass the jsonb column constraint, so
// callers skip the immutability check and let the database reject it.
func routeCertificate(route *string) (value any, ok bool) {
	if route == nil {
		return nil, true
	}
	var doc any
	if err := json.Unmarshal([]byte(*route), &doc); err != nil {
		return nil, false
	}
	obj, isObject := doc.(map[string]any)
	if !isObject {
		return nil, true
	}
	cert, present := obj["certificate"]
	if !present || cert == nil {
		return nil, true
	}
	return cert, true
}

// routeCertificateChanged reports whether the provision-time-only certificate
// opt-in differs between the stored route and the incoming route: absent vs
// present, or present with a different value. The comparison is on the parsed
// certificate sub-key, so whitespace and key-order differences elsewhere in
// the route document never trigger it, and certificate:null counts as absent.
// See docs/investigations/per-gateway-certificates.md §7.7.
func routeCertificateChanged(current, next *string) bool {
	currentCert, currentOK := routeCertificate(current)
	nextCert, nextOK := routeCertificate(next)
	if !currentOK || !nextOK {
		return false
	}
	if (currentCert == nil) != (nextCert == nil) {
		return true
	}
	if currentCert == nil {
		return false
	}
	return !reflect.DeepEqual(currentCert, nextCert)
}

// validateRouteCertificateShape rejects route documents whose certificate
// sub-key cannot mean what the caller intends, at the API boundary where the
// caller gets an immediate, actionable 400 instead of an asynchronously failing
// provisioning pass. Two shapes are invalid:
//
//   - a non-empty certificate object (or a non-object value): the certificate
//     issuer is cluster infrastructure (GATEWAY_EXTERNAL_ISSUER on the control
//     plane), never gateway input, so fields like issuer would be silently
//     discarded - a natural cert-manager idiom the API must not swallow
//   - certificate combined with host: a dedicated-certificate gateway always
//     uses the derived gw-<namespace> hostname (mirrors the control plane's
//     ValidateGatewayConfig, which fails provisioning on this combination)
//
// A route that is not valid JSON is left to the jsonb column to reject, and a
// route without a certificate key is unconstrained here.
func validateRouteCertificateShape(route *string) *errors.ServiceError {
	if route == nil {
		return nil
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(*route), &doc); err != nil {
		return nil
	}
	cert, present := doc["certificate"]
	if !present || cert == nil {
		return nil
	}
	obj, isObject := cert.(map[string]any)
	if !isObject || len(obj) > 0 {
		return errors.BadRequest(
			"route.certificate accepts no fields: the certificate issuer is cluster infrastructure (GATEWAY_EXTERNAL_ISSUER on the control plane), never gateway input; write the opt-in as an empty object (\"certificate\": {})")
	}
	if host, hasHost := doc["host"]; hasHost && host != nil && host != "" {
		return errors.BadRequest(
			"route.host is not supported with route.certificate: a dedicated-certificate gateway uses the derived gw-<namespace> hostname")
	}
	return nil
}

func (s *sqlGatewayService) Delete(ctx context.Context, id string) *errors.ServiceError {
	// Serialize with placement assignment and other Gateway replacements. A
	// Gateway without a cluster has never been handed to a control plane, so the
	// delete path itself must determine whether finalization is necessary.
	lockOwnerID, err := s.lockFactory.NewAdvisoryLock(ctx, id, gatewaysLockType)
	if err != nil {
		return errors.DatabaseAdvisoryLock(err)
	}
	defer s.lockFactory.Unlock(ctx, lockOwnerID)

	gateway, svcErr := s.Get(ctx, id)
	if svcErr != nil {
		return svcErr
	}

	// Delete the gateway row through the cleanup barrier so the row disappears
	// while the service-account lifecycle lock is still held. finalize captures
	// its own error so a row-deletion failure is reported distinctly from a
	// cleanup-unavailable failure.
	var deleteErr error
	finalize := func(ctx context.Context) error {
		deleteErr = s.gatewayDao.Delete(ctx, id)
		return deleteErr
	}
	if err := cleanBeforeDeletion(ctx, id, finalize); err != nil {
		if deleteErr != nil {
			return services.HandleDeleteError("Gateway", errors.GeneralError("Unable to delete gateway: %s", deleteErr))
		}
		serviceErr := errors.GeneralError("gateway service-account cleanup is unavailable")
		serviceErr.HttpCode = http.StatusServiceUnavailable
		return serviceErr
	}

	// Delete the gateway's role bindings with it. A binding left behind is
	// listed by every control-plane role binding resync, which then asks for
	// the missing gateway on every pass, forever.
	if s.bindingCleaner != nil {
		if svcErr := s.bindingCleaner(ctx, id); svcErr != nil {
			db.MarkForRollback(ctx, svcErr)
			return svcErr
		}
	}

	// Open the delete convergence window in the same transaction as the row
	// delete. The delete converges only after the control plane reports
	// finalization complete (FinalizeDeletion); until then the deadline sweep
	// governs it (OBS-SLI-01.03).
	if s.convergence != nil {
		// Read the tombstone after the row delete acquired its database lock. A
		// placement committed while the delete was waiting must not be mistaken
		// for an unplaced Gateway and finalized before its resources are cleaned.
		gateway, err = s.gatewayDao.GetUnscoped(ctx, id)
		if err != nil {
			db.MarkForRollback(ctx, err)
			return services.HandleDeleteError("Gateway", err)
		}
		if err := s.convergence.onDeleteRequested(ctx, gateway); err != nil {
			db.MarkForRollback(ctx, err)
			return services.HandleDeleteError("Gateway", err)
		}
		if gateway.ClusterId == "" {
			// No cluster could have provisioned resources for this Gateway. The
			// API-server cleanup barriers have already completed, and no scoped
			// control-plane watcher can receive its delete event.
			if err := s.convergence.onDeleteFinalized(ctx, id); err != nil {
				db.MarkForRollback(ctx, err)
				return services.HandleDeleteError("Gateway", err)
			}
		}
	}

	_, evErr := s.events.Create(ctx, &api.Event{
		Source:    "Gateways",
		SourceID:  id,
		EventType: api.DeleteEventType,
	})
	if evErr != nil {
		return services.HandleDeleteError("Gateway", evErr)
	}

	return nil
}

func (s *sqlGatewayService) FinalizeDeletion(ctx context.Context, id string) *errors.ServiceError {
	if s.convergence == nil {
		return nil
	}
	if err := s.convergence.onDeleteFinalized(ctx, id); err != nil {
		db.MarkForRollback(ctx, err)
		return errors.GeneralError("Unable to finalize gateway deletion convergence for %s: %s", id, err)
	}
	return nil
}

func (s *sqlGatewayService) ClusterIDByNamespace(ctx context.Context, namespace string) (string, bool, *errors.ServiceError) {
	clusterID, err := s.gatewayDao.ClusterIDByNamespace(ctx, namespace)
	if err != nil {
		if stderrors.Is(err, gorm.ErrRecordNotFound) {
			return "", false, nil
		}
		return "", false, errors.GeneralError("Unable to look up the gateway in namespace %s: %s", namespace, err)
	}
	return clusterID, true, nil
}

func (s *sqlGatewayService) FindByIDs(ctx context.Context, ids []string) (GatewayList, *errors.ServiceError) {
	gateways, err := s.gatewayDao.FindByIDs(ctx, ids)
	if err != nil {
		return nil, errors.GeneralError("Unable to get all gateways: %s", err)
	}
	return gateways, nil
}

func (s *sqlGatewayService) FindUnplaced(ctx context.Context) (GatewayList, *errors.ServiceError) {
	gateways, err := s.gatewayDao.FindUnplaced(ctx)
	if err != nil {
		return nil, errors.GeneralError("Unable to list unplaced gateways: %s", err)
	}
	return gateways, nil
}

func (s *sqlGatewayService) All(ctx context.Context) (GatewayList, *errors.ServiceError) {
	gateways, err := s.gatewayDao.All(ctx)
	if err != nil {
		return nil, errors.GeneralError("Unable to get all gateways: %s", err)
	}
	return gateways, nil
}

func (s *sqlGatewayService) CountByPhase(ctx context.Context) (map[string]int64, *errors.ServiceError) {
	counts, err := s.gatewayDao.CountByPhase(ctx)
	if err != nil {
		return nil, errors.GeneralError("Unable to count gateways by phase: %s", err)
	}
	return counts, nil
}
