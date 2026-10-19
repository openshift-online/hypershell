package gateways

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/gorilla/mux"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/pkg/extsearch"
	"github.com/openshift-online/hypershell/components/api-server/pkg/gatewayhealth"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api/presenters"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/handlers"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

type OwnerBindingCreator interface {
	CreateOwnerBinding(ctx context.Context, userID string, gatewayID string) error
}

type GatewayVisibilityFilter interface {
	AccessibleGatewayIDs(ctx context.Context, userID string) ([]string, error)
}

var _ handlers.RestHandler = gatewayHandler{}

// GatewayOwnerLookup resolves the created_by fields of gateways (PLAT-DATA-36).
type GatewayOwnerLookup interface {
	FindCreatorsByGatewayIDs(ctx context.Context, gatewayIDs []string) (map[string]rbac.GatewayCreator, error)
}

// gatewayPatchRequest is the strict decode target for the Gateway PATCH body. name
// and additional_ca_bundle are the only user-writable fields on update (PLAT-DATA-23
// allowlist; the bundle is user-authored trust material, see
// openshell-gateway-additional-ca.spec.md); every other gateway field is
// platform-managed / control-plane-only. The generated
// openapi.GatewayPatchRequest has no required property, so the OpenAPI generator does
// not emit a DisallowUnknownFields decoder for it; without the strict decode below a
// user PATCH that sets a control-plane-only field (for example phase) would be
// silently dropped and return 200 instead of being rejected. This mirrors the strict
// create contract and is the REST-boundary counterpart to the service field policy
// (SEC-RBAC-18); the service Replace funnel remains the authoritative backstop for the
// gRPC and import paths.
type gatewayPatchRequest struct {
	Name               *string `json:"name,omitempty"`
	AdditionalCABundle *string `json:"additional_ca_bundle,omitempty"`
	// additionalCABundleSet preserves whether additional_ca_bundle was explicitly
	// supplied: a *string alone cannot distinguish an omitted field from a JSON
	// null. Both null and an empty string clear the stored bundle (follow-source
	// removal); an omitted field leaves it untouched.
	additionalCABundleSet bool
}

// UnmarshalJSON decodes the PATCH body and rejects any field outside the update
// allowlist (name, additional_ca_bundle). An unknown field produces a json decode
// error, which the handler framework surfaces as a 400 naming the offending field.
func (p *gatewayPatchRequest) UnmarshalJSON(data []byte) error {
	type alias gatewayPatchRequest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var decoded alias
	if err := decoder.Decode(&decoded); err != nil {
		return err
	}
	*p = gatewayPatchRequest(decoded)

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	raw, found := fields["additional_ca_bundle"]
	p.additionalCABundleSet = found
	if found && string(raw) == "null" {
		empty := ""
		p.AdditionalCABundle = &empty
	}
	return nil
}

type gatewayHandler struct {
	inventory         inventoryStore
	gateway           GatewayService
	generic           services.GenericService
	ownerBinding      OwnerBindingCreator
	visibilityFilter  GatewayVisibilityFilter
	ownerLookup       GatewayOwnerLookup
	ownership         GatewayOwnershipLookup
	bindingLookup     rbac.RoleBindingLookup
	clusters          RegisteredClusterLookup
	enforceRBAC       bool
	dedicatedRoute    dedicatedRouteAuthorizer
	operatorWorkspace operatorWorkspaceAuthorizer
	clusterTargeting  clusterTargetingAuthorizer
	placement         PlacementResolver
	availability      PlacementAvailabilityResolver
}

// callerBindings loads the current caller's role bindings once, or nil when RBAC
// is not enforced, no lookup is wired, or the caller is unidentified. Errors
// degrade to nil, which is fail-closed for the can_delete capability: a gateway
// the caller cannot be shown to own is reported as not deletable.
func (h gatewayHandler) callerBindings(ctx context.Context) []rbac.BindingSummary {
	if !h.enforceRBAC || h.bindingLookup == nil {
		return nil
	}
	userID := rbac.GetUserIDFromContext(ctx)
	if userID == "" {
		return nil
	}
	bindings, err := h.bindingLookup.FindBindingsByUserID(ctx, userID)
	if err != nil {
		return nil
	}
	return bindings
}

func (h gatewayHandler) creator(ctx context.Context, gatewayID string) rbac.GatewayCreator {
	if h.ownerLookup == nil {
		return rbac.GatewayCreator{}
	}
	creators, err := h.ownerLookup.FindCreatorsByGatewayIDs(ctx, []string{gatewayID})
	if err != nil {
		// created_by is display data; the response omits it rather than fail.
		slog.WarnContext(ctx, "gateway creator lookup failed", "gateway_id", gatewayID, "error", err)
		return rbac.GatewayCreator{}
	}
	return creators[gatewayID]
}

// callerCanDelete reports whether the caller holding bindings may DELETE the
// gateway, mirroring the RBAC middleware's enforced check exactly
// (rbac.CanDeleteGateway). Advertised as Gateway.can_delete so a client can
// disable a delete affordance the server would reject. When RBAC is not enforced
// the server permits every delete, so it reports true.
func (h gatewayHandler) callerCanDelete(bindings []rbac.BindingSummary, gatewayID string) bool {
	if !h.enforceRBAC {
		return true
	}
	return rbac.CanDeleteGateway(bindings, gatewayID)
}

// callerCanEdit reports whether the caller holding bindings may modify (PATCH,
// e.g. rename) the gateway, mirroring the enforced check (rbac.CanEditGateway).
// Advertised as Gateway.can_edit so a client can disable an edit affordance the
// server would reject. When RBAC is not enforced every edit is permitted, so it
// reports true.
// callerIsPlatformAdmin reports whether the caller may change target_bundle
// (SEC-RBAC-36). With RBAC enforcement disabled (dev mode) every caller may.
func (h gatewayHandler) callerIsPlatformAdmin(ctx context.Context) bool {
	if !h.enforceRBAC {
		return true
	}
	return rbac.HasPlatformAdminRole(ctx, rbac.GetUserIDFromContext(ctx))
}

func (h gatewayHandler) callerCanEdit(bindings []rbac.BindingSummary, gatewayID string) bool {
	if !h.enforceRBAC {
		return true
	}
	return rbac.CanEditGateway(bindings, gatewayID)
}

func (h gatewayHandler) GetPlacementAvailability(w http.ResponseWriter, r *http.Request) {
	if h.availability == nil {
		handlers.HandleGet(w, r, &handlers.HandlerConfig{Action: func() (interface{}, *errors.ServiceError) {
			return nil, errors.GeneralError("gateway placement resolver is unavailable")
		}, ErrorHandler: handlers.HandleError})
		return
	}
	var request openapi.GatewayPlacementAvailabilityRequest
	handlers.Handle(w, r, &handlers.HandlerConfig{Body: &request, Action: func() (interface{}, *errors.ServiceError) {
		if len(request.Selectors) == 0 || len(request.Selectors) > 32 {
			return nil, errors.Validation("selectors must contain between 1 and 32 selectors")
		}
		// A probed managed-cluster/<name> selector or purpose/ label is gated to
		// gateway:cluster-targeting like the create boundaries, before any name is
		// resolved (SEC-RBAC-33.03, SEC-RBAC-35).
		if svcErr := h.clusterTargeting.authorizeAvailability(r.Context(), request.Selectors); svcErr != nil {
			return nil, svcErr
		}
		availability, svcErr := h.availability(r.Context(), request.Selectors)
		if svcErr != nil {
			return nil, svcErr
		}
		return availability, nil
	}, ErrorHandler: handlers.HandleError}, http.StatusOK)
}

// resolveGatewayPlacement validates and resolves a late-bound placement intent for
// a gateway being created, mutating the model in place. It persists the placement
// selector so the API server can re-evaluate it, assigns a resolved cluster_id when
// an eligible cluster matches, and otherwise leaves the gateway unplaced in the
// Pending phase with an awaiting-placement status so it binds when a matching
// cluster appears (gateway-provision-placement.spec.md WEB-PLC-07).
func (h gatewayHandler) resolveGatewayPlacement(ctx context.Context, intent openapi.GatewayPlacementIntent, model *Gateway) *errors.ServiceError {
	if placementErr := validatePlacementIntent(&intent); placementErr != nil {
		return placementErr
	}
	if h.placement == nil {
		return errors.GeneralError("gateway placement resolver is unavailable")
	}
	placementJSON, marshalErr := marshalPlacement(intent)
	if marshalErr != nil {
		return errors.GeneralError("failed to persist gateway placement: %s", marshalErr)
	}
	model.Placement = placementJSON
	clusterID, resolved, placementErr := h.placement(ctx, intent)
	if placementErr != nil {
		return placementErr
	}
	if resolved {
		model.ClusterId = clusterID
		return nil
	}
	applyAwaitingPlacement(model)
	return nil
}

// applyAwaitingPlacement marks a late-bound gateway that currently matches no
// eligible cluster as unplaced: empty cluster_id, the canonical Pending phase, and
// a human-readable awaiting-placement status. The API server assigns a cluster_id
// when a matching ManagedCluster becomes available (data-model.spec.md, "Gateway
// Placement and Late Binding").
// anyAccessibleUnowned reports whether the caller's authorized gateway set
// (accessibleIDs) contains at least one gateway the caller does not own
// (ownedIDs) - the "has other owned gateways" toggle condition for a scoped
// caller (WEB-UIEX-07, SEC-RBAC-10). It is a true SET DIFFERENCE (some accessible
// id is absent from the owned set), robust even when the owned set is not a strict
// subset of the accessible set: a prior `len(accessible) > len(owned)` comparison
// silently returned the wrong answer whenever the caller owned a gateway outside
// its accessible set (FINDING 3).
func anyAccessibleUnowned(accessibleIDs, ownedIDs []string) bool {
	ownedSet := make(map[string]struct{}, len(ownedIDs))
	for _, id := range ownedIDs {
		ownedSet[id] = struct{}{}
	}
	for _, id := range accessibleIDs {
		if _, owned := ownedSet[id]; !owned {
			return true
		}
	}
	return false
}

func applyAwaitingPlacement(model *Gateway) {
	model.ClusterId = ""
	pending := string(gatewayhealth.PhasePending)
	model.Phase = &pending
	status := awaitingPlacementStatus
	model.Status = &status
}

func NewGatewayHandler(gateway GatewayService, generic services.GenericService, ownerBinding OwnerBindingCreator, visibilityFilter GatewayVisibilityFilter, ownerLookup GatewayOwnerLookup, ownership GatewayOwnershipLookup, bindingLookup rbac.RoleBindingLookup, clusters RegisteredClusterLookup, enforceRBAC bool, placement PlacementResolver, availability PlacementAvailabilityResolver) *gatewayHandler {
	h := &gatewayHandler{
		gateway:           gateway,
		generic:           generic,
		ownerBinding:      ownerBinding,
		visibilityFilter:  visibilityFilter,
		ownerLookup:       ownerLookup,
		ownership:         ownership,
		bindingLookup:     bindingLookup,
		clusters:          clusters,
		enforceRBAC:       enforceRBAC,
		dedicatedRoute:    newDedicatedRouteAuthorizer(bindingLookup, enforceRBAC),
		operatorWorkspace: newOperatorWorkspaceAuthorizer(bindingLookup, enforceRBAC),
		clusterTargeting:  newClusterTargetingAuthorizer(bindingLookup, enforceRBAC),
		placement:         placement,
		availability:      availability,
	}
	return h
}

func (h gatewayHandler) Create(w http.ResponseWriter, r *http.Request) {
	var gateway openapi.GatewayCreateRequest
	cfg := &handlers.HandlerConfig{
		Body:       &gateway,
		Validators: []handlers.Validate{},
		Action: func() (interface{}, *errors.ServiceError) {
			ctx := r.Context()
			gatewayModel := ConvertGateway(gateway)
			// dedicated_route is a create-only, user-writable request flag, but only
			// for a caller holding the platform-wide gateway:dedicated-route-creator
			// entitlement (or platform:admin). The check is body-dependent, so it lives
			// here rather than in the path authorization middleware.
			if svcErr := h.dedicatedRoute.authorizeCreate(ctx, gatewayModel.DedicatedRoute); svcErr != nil {
				return nil, svcErr
			}
			// workspace_mode = operator is a create-only user-writable selection, but only
			// for a caller holding the platform-wide gateway:operator-workspace-creator
			// entitlement (or platform:admin). The check is body-dependent, so it lives
			// here rather than in the path authorization middleware (OSG-OPWS-01 / SEC-RBAC-28).
			if svcErr := h.operatorWorkspace.authorizeCreate(ctx, gatewayModel.WorkspaceMode); svcErr != nil {
				return nil, svcErr
			}
			// cluster_id is optional: a gateway is either pinned to a cluster
			// (cluster_id) or late-bound by a placement selector. Exactly one must be
			// supplied. See data-model.spec.md, "Gateway Placement and Late Binding".
			pinnedCluster := strings.TrimSpace(gateway.GetClusterId())
			hasCluster := pinnedCluster != ""
			hasPlacement := gateway.HasPlacement()
			if hasCluster && hasPlacement {
				return nil, errors.Validation("provide exactly one of cluster_id or placement, not both")
			}
			if !hasCluster && !hasPlacement {
				return nil, errors.Validation("a gateway must be created with either a cluster_id (pinned) or a placement selector (late-bound)")
			}
			if hasCluster {
				// Pinning by cluster_id skips the capability checks a selector applies,
				// so it needs gateway:cluster-targeting (platform:admin includes it).
				// The gate runs before the cluster is resolved (SEC-RBAC-34).
				if svcErr := h.clusterTargeting.authorizePin(ctx, true); svcErr != nil {
					return nil, svcErr
				}
				if clusterErr := validateClusterReference(ctx, h.clusters, pinnedCluster); clusterErr != nil {
					return nil, clusterErr
				}
				gatewayModel.ClusterId = pinnedCluster
			} else {
				placementIntent := gateway.GetPlacement()
				// A managed-cluster/<name> token or a required purpose/ label chooses
				// the cluster, so it needs gateway:cluster-targeting. The gate is
				// body-dependent, so it runs here, before the selector is validated or
				// resolved, and rejects other callers with 403 (SEC-RBAC-33, SEC-RBAC-35).
				if svcErr := h.clusterTargeting.authorizePlacement(ctx, placementIntent); svcErr != nil {
					return nil, svcErr
				}
				if clusterErr := h.resolveGatewayPlacement(ctx, placementIntent, gatewayModel); clusterErr != nil {
					return nil, clusterErr
				}
			}
			// additional_ca_bundle is user-writable at create (PLAT-DATA-23 allowlist);
			// validate the PEM framing before persisting.
			if bundleErr := validateAdditionalCABundle(gatewayModel.AdditionalCABundle); bundleErr != nil {
				return nil, bundleErr
			}
			gatewayModel, err := h.gateway.Create(ctx, gatewayModel)
			if err != nil {
				return nil, err
			}

			userID := rbac.GetUserIDFromContext(ctx)
			if userID != "" && h.ownerBinding != nil {
				if bindErr := h.ownerBinding.CreateOwnerBinding(ctx, userID, gatewayModel.ID); bindErr != nil {
					return nil, errors.GeneralError("failed to create owner binding: %s", bindErr)
				}
			}

			// The creator just received a gateway:owner binding (or RBAC is off), so
			// they can always delete and edit what they just created.
			return PresentGateway(gatewayModel, h.creator(ctx, gatewayModel.ID), true, true, true), nil
		},
		ErrorHandler: handlers.HandleError,
	}

	handlers.Handle(w, r, cfg, http.StatusCreated)
}

// gatewayPatchRequest is the strict decode target for the Gateway PATCH body. name
// and additional_ca_bundle are the user-writable fields on update (PLAT-DATA-23;
// the bundle is user-authored trust material); every other gateway field is
// platform-managed / control-plane-only (target_bundle is the separate
// platform:admin exception, PLAT-DATA-33 / SEC-RBAC-36). The generated
// openapi.GatewayPatchRequest has no required property, so the OpenAPI generator does
// not emit a DisallowUnknownFields decoder for it; without the strict decode below a
// user PATCH that sets a control-plane-only field (for example phase) would be
// silently dropped and return 200 instead of being rejected. This mirrors the strict
// create contract and is the REST-boundary counterpart to the service field policy
// (SEC-RBAC-18); the service Replace funnel remains the authoritative backstop for the
// gRPC and import paths.
type gatewayPatchRequest struct {
	ServiceDiscoveryEnabled *bool   `json:"service_discovery_enabled,omitempty"`
	Name                    *string `json:"name,omitempty"`
	// TargetBundle is writable by platform:admin only (PLAT-DATA-33,
	// SEC-RBAC-36).
	TargetBundle *string `json:"target_bundle,omitempty"`
	// AdditionalCABundle is user-writable on update (PLAT-DATA-23 allowlist).
	AdditionalCABundle *string `json:"additional_ca_bundle,omitempty"`
	// additionalCABundleSet preserves whether additional_ca_bundle was explicitly
	// supplied: a *string alone cannot distinguish an omitted field from a JSON
	// null. Both null and an empty string clear the stored bundle (follow-source
	// removal); an omitted field leaves it untouched.
	additionalCABundleSet bool
}

// UnmarshalJSON decodes the PATCH body and rejects any field outside the update
// allowlist (name, target_bundle, additional_ca_bundle). An unknown field produces
// a json decode error, which the handler framework surfaces as a 400 naming the
// offending field.
func (p *gatewayPatchRequest) UnmarshalJSON(data []byte) error {
	type alias gatewayPatchRequest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var decoded alias
	if err := decoder.Decode(&decoded); err != nil {
		return err
	}
	*p = gatewayPatchRequest(decoded)

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	raw, found := fields["additional_ca_bundle"]
	p.additionalCABundleSet = found
	if found && string(raw) == "null" {
		empty := ""
		p.AdditionalCABundle = &empty
	}
	return nil
}

func (h gatewayHandler) Patch(w http.ResponseWriter, r *http.Request) {
	var patch gatewayPatchRequest

	cfg := &handlers.HandlerConfig{
		Body:       &patch,
		Validators: []handlers.Validate{},
		Action: func() (interface{}, *errors.ServiceError) {
			ctx := r.Context()
			id := mux.Vars(r)["id"]
			found, err := h.gateway.Get(ctx, id)
			if err != nil {
				return nil, err
			}

			bindings := h.callerBindings(ctx)
			// The middleware lets platform:admin PATCH any gateway so it can set
			// target_bundle (SEC-RBAC-36); every other change still needs a
			// gateway:owner or gateway:admin binding (SEC-RBAC-07.05).
			if patch.Name != nil && *patch.Name != found.Name && !h.callerCanEdit(bindings, found.ID) {
				return nil, errors.Forbidden("renaming gateway %s requires gateway:owner or gateway:admin", found.ID)
			}
			if patch.Name != nil {
				found.Name = *patch.Name
			}
			if patch.ServiceDiscoveryEnabled != nil {
				if !h.canManageServices(bindings, id) {
					return nil, errors.Forbidden("service management requires gateway:owner or gateway:admin on this gateway")
				}
				if !serviceClusterEnabled(found.ClusterId) {
					return nil, errors.Conflict("service exposure is unavailable on this cluster")
				}
				if !found.supportsServices() {
					return nil, errors.Conflict("ineligible: service exposure needs workspace_mode managed; create a managed gateway to expose services")
				}
				// The change is desired state: accept it while the controller
				// is offline and show it as pending (OSG-SVCX-02.04).
				// Whether the setting changes is decided by the service under
				// the gateway's advisory lock against the stored value, so
				// concurrent PATCHes cannot skip an increment or an opt-out
				// (OSG-SVCX-03, OSG-SVXT-04).
				ctx = context.WithValue(ctx, serviceManagerKey{}, true)
				enabled := *patch.ServiceDiscoveryEnabled
				found.ServiceDiscoveryEnabled = &enabled
			}
			if patch.TargetBundle != nil {
				if h.callerIsPlatformAdmin(ctx) {
					ctx = withTargetBundleWriter(ctx)
				}
				if *patch.TargetBundle == "" {
					found.TargetBundle = nil
				} else {
					target := strings.TrimSpace(*patch.TargetBundle)
					found.TargetBundle = &target
				}
			}
			// additional_ca_bundle is user-writable on update (PLAT-DATA-23 allowlist).
			// An omitted field leaves the stored bundle untouched; an explicit null or
			// empty string clears it (follow-source removal).
			if patch.additionalCABundleSet {
				if bundleErr := validateAdditionalCABundle(patch.AdditionalCABundle); bundleErr != nil {
					return nil, bundleErr
				}
				found.AdditionalCABundle = patch.AdditionalCABundle
			}

			gatewayModel, err := h.gateway.Replace(ctx, found)
			if err != nil {
				return nil, err
			}
			converted := PresentGateway(gatewayModel, h.creator(ctx, gatewayModel.ID), h.callerCanDelete(bindings, gatewayModel.ID), h.callerCanEdit(bindings, gatewayModel.ID), h.canManageServices(bindings, gatewayModel.ID))
			h.setServiceCount(ctx, gatewayModel, bindings, &converted)
			return converted, nil
		},
		ErrorHandler: handlers.HandleError,
	}

	handlers.Handle(w, r, cfg, http.StatusOK)
}

// gatewayDefaultOrder and gatewayOrderTiebreak express the gateway list's
// default newest-first ordering: creation time descending with a stable
// secondary order by identifier so equal creation timestamps are deterministic
// across pages. The framework applies them before pagination, so the first page
// holds the newest accessible gateways overall (WEB-ARCH-02, WEB-API-01).
const (
	gatewayDefaultOrder  = "created_at desc"
	gatewayOrderTiebreak = "gateways.id asc"
)

// gatewayOrderWithStableTiebreak returns the effective ordering for a gateway
// list request. With no caller-chosen sort it applies the newest-first default
// (creation time descending). In all cases it guarantees a stable secondary
// order by gateway identifier so pagination is deterministic when the primary
// sort values tie, including for the explicit "created_at desc" the console
// sends for its newest-first default (WEB-ARCH-02, WEB-API-01). Orderings that
// are already stable are returned unchanged: an explicit id sort, or the
// created_by sort which appends its own gateways.id tiebreak in the list DAO.
func gatewayOrderWithStableTiebreak(orderBy []string) []string {
	if len(orderBy) == 0 {
		return []string{gatewayDefaultOrder, gatewayOrderTiebreak}
	}
	for _, term := range orderBy {
		field, _, _ := strings.Cut(strings.TrimSpace(term), " ")
		switch field {
		case "id", "gateways.id", "created_by":
			return orderBy
		}
	}
	return append(orderBy, gatewayOrderTiebreak)
}

func (h gatewayHandler) List(w http.ResponseWriter, r *http.Request) {
	cfg := &handlers.HandlerConfig{
		Action: func() (interface{}, *errors.ServiceError) {
			ctx := r.Context()

			listArgs := services.NewListArguments(r.URL.Query())

			// Apply the newest-first default when the caller chose no sort (a
			// user-chosen sort overrides it and clearing it restores newest-first),
			// and guarantee a stable id tiebreak for every sort so pagination is
			// deterministic across pages (WEB-ARCH-02).
			listArgs.OrderBy = gatewayOrderWithStableTiebreak(listArgs.OrderBy)

			// The "Show only my gateways" ownership filter is requested as a query
			// flag; the server applies it before pagination (WEB-UIEX-07).
			onlyMine := r.URL.Query().Get("mine") == "true"

			userID := rbac.GetUserIDFromContext(ctx)
			// platform:admin, fleet:reader, and dashboard:viewer see the whole
			// fleet unfiltered (SEC-RBAC-07, SEC-RBAC-29, SEC-RBAC-37); every
			// other caller is scoped to its accessible gateways (SEC-RBAC-10).
			hasFleetWideRead := rbac.HasPlatformAdminRole(ctx, userID) ||
				rbac.HasFleetReaderRole(ctx, userID) ||
				rbac.HasDashboardViewerRole(ctx, userID)
			scoped := userID != "" && h.visibilityFilter != nil && !hasFleetWideRead

			// Check the caller's search on its own before any restriction is
			// appended. Only a complete, valid expression can be wrapped in
			// parentheses without closing them early; without this check a value
			// such as `name = 'x') or (name = 'y'` escapes the visibility filter
			// and lists gateways the caller cannot see (SEC-RBAC-10.05).
			if strings.TrimSpace(listArgs.Search) != "" {
				if searchErr := extsearch.ValidateSearchColumns(listArgs.Search, &Gateway{}); searchErr != nil {
					return nil, searchErr
				}
			}

			appendSearch := func(filter string) {
				if listArgs.Search != "" {
					listArgs.Search = "(" + listArgs.Search + ") and " + filter
				} else {
					listArgs.Search = filter
				}
			}

			// ownedIDs are the gateways the caller owns (holds gateway:owner),
			// matched by stable identity rather than display name. They drive both
			// the ownership filter and, together with the authorized set, the
			// toggle-visibility flag (WEB-UIEX-07, SEC-RBAC-10).
			var ownedIDs []string
			if h.ownership != nil && userID != "" {
				owned, ownErr := h.ownership.OwnedGatewayIDs(ctx, userID)
				if ownErr != nil {
					return nil, errors.GeneralError("failed to resolve owned gateways: %s", ownErr)
				}
				ownedIDs = owned
			}

			var accessibleIDs []string
			if scoped {
				ids, filterErr := h.visibilityFilter.AccessibleGatewayIDs(ctx, userID)
				if filterErr != nil {
					return nil, errors.GeneralError("failed to check gateway access: %s", filterErr)
				}
				accessibleIDs = ids
			}

			// hasUnownedVisibleGateways reports whether the caller's full authorized
			// gateway list -- before search, optional filters, and the ownership
			// filter -- contains at least one gateway the caller can see but does NOT
			// own. It is computed over the authorized set only and never discloses
			// gateways the caller cannot see (WEB-API-01, SEC-RBAC-10). For a
			// scoped (non-admin) caller the authorized set is accessibleIDs, so the
			// flag is a SET DIFFERENCE - true when some accessible gateway is not in
			// the owned set - which is robust even if the owned set is not a strict
			// subset of the accessible set (a size comparison would misfire then);
			// otherwise a single bounded existence query is used instead of
			// enumerating pages. (It backs the generated HasOtherOwnedGateways API
			// field, whose name predates this clarification.)
			hasUnownedVisibleGateways := false
			if scoped {
				hasUnownedVisibleGateways = anyAccessibleUnowned(accessibleIDs, ownedIDs)
			} else if h.ownership != nil {
				exists, existsErr := h.ownership.OtherOwnerGatewayExists(ctx, userID)
				if existsErr != nil {
					return nil, errors.GeneralError("failed to check gateway ownership: %s", existsErr)
				}
				hasUnownedVisibleGateways = exists
			}

			emptyGatewayList := func() openapi.GatewayList {
				kindStr := "GatewayList"
				pageVal := int32(listArgs.Page)
				sizeVal := int32(0)
				totalVal := int32(0)
				flag := hasUnownedVisibleGateways
				return openapi.GatewayList{
					Kind:                  &kindStr,
					Page:                  &pageVal,
					Size:                  &sizeVal,
					Total:                 &totalVal,
					HasOtherOwnedGateways: &flag,
					Items:                 []openapi.Gateway{},
				}
			}

			if scoped {
				if len(accessibleIDs) == 0 {
					return emptyGatewayList(), nil
				}
				appendSearch(visibilitySearchFilter(accessibleIDs))
			}

			// Restrict to owned gateways before pagination when the ownership
			// filter is on. The owned set is a subset of the authorized set, so
			// composing it with the visibility filter above stays correct.
			if onlyMine {
				if len(ownedIDs) == 0 {
					return emptyGatewayList(), nil
				}
				appendSearch(visibilitySearchFilter(ownedIDs))
			}

			// One serviceCountScope (the caller's permitted gateways, the
			// service exposure clusters and the request time) defines the
			// counts, so a count the caller cannot receive sorts as unknown
			// (SEC-RBAC-40). Ordered by exposed_service_count, the list
			// statement orders the full filtered collection before pagination
			// and also returns the count of each gateway on the page, so the
			// page is in the order of the counts it shows (OSG-SVCX-16).
			bindings := h.callerBindings(ctx)
			countScope := h.newServiceCountScope(manageableGatewayIDs(bindings))
			pageCounts := &pageServiceCounts{}
			countScope.ordered = ordersByServiceCount(listArgs.OrderBy)
			countScope.page = pageCounts
			var gateways []Gateway
			paging, err := h.generic.List(withServiceCountScope(ctx, countScope), "id", listArgs, &gateways)
			if err != nil {
				return nil, err
			}

			kindStr := "GatewayList"
			pageVal := int32(paging.Page)
			sizeVal := int32(paging.Size)
			totalVal := int32(paging.Total)
			flag := hasUnownedVisibleGateways
			gatewayList := openapi.GatewayList{
				Kind:                  &kindStr,
				Page:                  &pageVal,
				Size:                  &sizeVal,
				Total:                 &totalVal,
				HasOtherOwnedGateways: &flag,
				Items:                 []openapi.Gateway{},
			}

			gatewayIDs := make([]string, len(gateways))
			for i, gw := range gateways {
				gatewayIDs[i] = gw.ID
			}
			creators := map[string]rbac.GatewayCreator{}
			if h.ownerLookup != nil {
				if found, lookupErr := h.ownerLookup.FindCreatorsByGatewayIDs(ctx, gatewayIDs); lookupErr == nil {
					creators = found
				} else {
					slog.WarnContext(ctx, "gateway creator lookup failed", "gateway_count", len(gatewayIDs), "error", lookupErr)
				}
			}
			counts := pageCounts.counts
			if !pageCounts.read {
				counts = h.inventory.serviceCounts(ctx, gateways, countScope)
			}
			for _, gateway := range gateways {
				converted := PresentGateway(&gateway, creators[gateway.ID], h.callerCanDelete(bindings, gateway.ID), h.callerCanEdit(bindings, gateway.ID), h.canManageServices(bindings, gateway.ID))
				if count, ok := counts[gateway.ID]; ok {
					converted.ExposedServiceCount = openapi.PtrInt32(count)
				}
				gatewayList.Items = append(gatewayList.Items, converted)
			}
			if listArgs.Fields != nil {
				filteredItems, err := presenters.SliceFilter(listArgs.Fields, gatewayList.Items)
				if err != nil {
					return nil, err
				}
				return filteredItems, nil
			}
			return gatewayList, nil
		},
	}

	handlers.HandleList(w, r, cfg)
}

// setServiceCount sets exposed_service_count on one Gateway representation
// with the list computation in one query, and leaves it omitted when the
// count is unknown or the caller cannot manage services (OSG-SVCX-16).
func (h gatewayHandler) setServiceCount(ctx context.Context, gateway *Gateway, bindings []rbac.BindingSummary, out *openapi.Gateway) {
	counts := h.inventory.serviceCounts(ctx, []Gateway{*gateway}, h.newServiceCountScope(manageableGatewayIDs(bindings)))
	if count, ok := counts[gateway.ID]; ok {
		out.ExposedServiceCount = openapi.PtrInt32(count)
	}
}

func visibilitySearchFilter(ids []string) string {
	quoted := make([]string, len(ids))
	for i, id := range ids {
		quoted[i] = "'" + id + "'"
	}
	return "id in (" + strings.Join(quoted, ",") + ")"
}

func (h gatewayHandler) Get(w http.ResponseWriter, r *http.Request) {
	cfg := &handlers.HandlerConfig{
		Action: func() (interface{}, *errors.ServiceError) {
			id := mux.Vars(r)["id"]
			ctx := r.Context()
			gateway, err := h.gateway.Get(ctx, id)
			if err != nil {
				return nil, err
			}

			// Platform-admin view is captured by the framework audit trail on
			// both REST and gRPC (SEC-AUD-01); no hand-written log line here.
			bindings := h.callerBindings(ctx)
			converted := PresentGateway(gateway, h.creator(ctx, gateway.ID), h.callerCanDelete(bindings, gateway.ID), h.callerCanEdit(bindings, gateway.ID), h.canManageServices(bindings, gateway.ID))
			h.setServiceCount(ctx, gateway, bindings, &converted)
			return converted, nil
		},
	}

	handlers.HandleGet(w, r, cfg)
}

func (h gatewayHandler) Delete(w http.ResponseWriter, r *http.Request) {
	cfg := &handlers.HandlerConfig{
		Action: func() (interface{}, *errors.ServiceError) {
			id := mux.Vars(r)["id"]
			ctx := r.Context()

			// Platform-admin delete is captured by the framework audit trail on
			// both REST and gRPC (SEC-AUD-01, SEC-AUD-08); the earlier
			// hand-written REST-only log line left the gRPC delete path with no
			// record, so it has been removed.
			err := h.gateway.Delete(ctx, id)
			if err != nil {
				return nil, err
			}

			return nil, nil
		},
	}
	handlers.HandleDelete(w, r, cfg, http.StatusNoContent)
}

func (h gatewayHandler) MetricsGateways(w http.ResponseWriter, r *http.Request) {
	counts, svcErr := h.gateway.CountByPhase(r.Context())
	if svcErr != nil {
		http.Error(w, svcErr.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]interface{}{"counts": counts}); err != nil {
		slog.ErrorContext(r.Context(), "Failed to encode gateway metrics response", "error", err)
	}
}

type serviceManagerKey struct{}

// exposureChangedKey marks a PATCH that changes the stored exposure setting.
type exposureChangedKey struct{}

func (h gatewayHandler) canManageServices(bindings []rbac.BindingSummary, id string) bool {
	if !h.enforceRBAC {
		return true
	}
	for _, b := range bindings {
		if serviceManagerBinding(b) && *b.GatewayID == id {
			return true
		}
	}
	return false
}

func serviceManagerBinding(b rbac.BindingSummary) bool {
	return b.Scope == "gateway" && (b.RoleName == "gateway:owner" || b.RoleName == "gateway:admin") && b.GatewayID != nil && *b.GatewayID != ""
}
