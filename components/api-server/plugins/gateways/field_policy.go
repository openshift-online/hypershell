package gateways

import (
	"context"
	"strings"

	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

// Gateway field-level write policy (data-model.spec.md "Requirement: Gateway Field
// Ownership and Write Policy", PLAT-DATA-23; security/rbac-enforcement.spec.md
// "Requirement: Gateway Field Write Policy", SEC-RBAC-18).
//
// The Gateway resource exposes no non-privileged-writable field after create except
// name, and at create only name plus the create-only inputs (placement, cluster_id,
// dedicated_route). Every other field is owned by the control plane.
// The policy is a single, authoritative, default-deny allowlist enforced in the gateway
// service write funnel (Create / Replace), so REST, gRPC, and the declarative
// .hypershell import are all covered at one chokepoint. Only a control-plane internal
// reconcile write (GatewayWriterControlPlane) bypasses it; a user and a GitOps import
// are both held to the allowlist.

// gatewayFieldOwnership classifies every Gateway model field by json tag so the policy
// and the field-census test share one source of truth. The census test asserts that
// every reflected Gateway field appears here, so a newly added field without a decision
// FAILS the build (default-deny: PLAT-DATA-23.07).
type gatewayFieldClass int

const (
	// fieldUserWritable is writable by a user or import caller: name (create+update)
	// and the create-only inputs (placement, cluster_id, dedicated_route).
	fieldUserWritable gatewayFieldClass = iota
	// fieldPlatformManaged is the control-plane-only desired workload spec.
	fieldPlatformManaged
	// fieldObserved is a control-plane-only observed field.
	fieldObserved
	// fieldServerOwned is owned by the API server/DB and written by no caller.
	fieldServerOwned
	// fieldPlatformAdmin is desired state that only a platform:admin REST
	// caller may change (target_bundle, PLAT-DATA-33 / SEC-RBAC-36); every
	// other writer class, the control plane included, is rejected.
	fieldPlatformAdmin
)

// gatewayFieldOwnership maps each Gateway model json tag to its ownership class. Keep it
// in sync with the Gateway struct in model.go; the field-census test enforces that.
var gatewayFieldOwnership = map[string]gatewayFieldClass{
	// User-writable allowlist.
	"name":            fieldUserWritable,
	"cluster_id":      fieldUserWritable, // create-only (placement); control-plane-assigned on late-bind, not user-writable on update
	"placement":       fieldUserWritable, // create-only
	"dedicated_route": fieldUserWritable, // create-only
	"workspace_mode":  fieldUserWritable,

	// Gateway owner or administrator desired state, REST PATCH only
	// (SEC-RBAC-40). The class keeps it out of generic writes; the handler
	// checks the per-gateway binding and enforceGatewayFieldPolicyUpdate
	// preserves it for every other writer.
	"service_discovery_enabled": fieldPlatformAdmin,
	"target_bundle":             fieldPlatformAdmin, // create-only, operator value only, gated by gateway:operator-workspace-creator (OSG-OPWS-01); otherwise server-defaulted to managed and immutable
	// additional_ca_bundle is user-writable (create + update): it is user-authored
	// trust material (which private CAs a gateway's sandboxes trust for egress),
	// not platform provisioning config. See openshell-gateway-additional-ca.spec.md
	// and the PLAT-DATA-23 allowlist amendment.
	"additional_ca_bundle": fieldUserWritable,

	// Platform-managed (control-plane-only desired workload spec).
	"external_dns":      fieldPlatformManaged,
	"tls_mode":          fieldPlatformManaged,
	"service_type":      fieldPlatformManaged,
	"image":             fieldPlatformManaged,
	"supervisor_image":  fieldPlatformManaged,
	"server_dns_names":  fieldPlatformManaged,
	"oidc":              fieldPlatformManaged,
	"route":             fieldPlatformManaged,
	"credential_driver": fieldPlatformManaged,

	// Control-plane-observed.
	"observed_service_exposure_generation": fieldObserved,
	"service_exposure_state":               fieldObserved,
	"service_exposure_reason":              fieldObserved,
	"status":                               fieldObserved,
	"phase":                                fieldObserved,
	"route_address":                        fieldObserved,
	"console_address":                      fieldObserved,
	"gateway_version":                      fieldObserved,
	"observed_generation":                  fieldObserved,
	"active_sandbox_count":                 fieldObserved,
	"deployed_bundle":                      fieldObserved,
	"provisioning_conditions":              fieldObserved,

	// Server-owned (no caller writes).
	"service_exposure_generation": fieldServerOwned,
	"namespace":                   fieldServerOwned,
	"generation":                  fieldServerOwned,
	"repository_id":               fieldServerOwned,
	// source_commit_sha (PLAT-DATA-11) is set by the import handler from the import
	// metadata, like repository_id; it is not in gatewayUpdateViolation, so an
	// import write that records a new commit is not rejected.
	"source_commit_sha": fieldServerOwned,
	// source_path (PLAT-DATA-11, "Source path") is set by the import handler from the
	// source_path of an import write only; like source_commit_sha it is not in
	// gatewayUpdateViolation or desiredStateChanged, so an import write that records
	// a moved file is not rejected and does not advance generation.
	"source_path": fieldServerOwned,
	// The transitional routing record and cutover (OSG-SVXT-01, OSG-SVXT-02)
	// are never written through the Replace funnel: every writer there keeps
	// the stored values, and only the dedicated, locked writers change them
	// (changeServiceRouting, the cutover request, ReportServiceRouting).
	"gateway_service_routing":              fieldServerOwned,
	"service_routing_cutover_phase":        fieldServerOwned,
	"service_routing_cutover_reason":       fieldServerOwned,
	"service_routing_cutover_requested_by": fieldServerOwned,
	"service_routing_cutover_requested_at": fieldServerOwned,
}

// createWorkloadFields are the platform-managed workload fields that are never set by
// the API server during create. Any value present at create therefore came from the
// caller, so for a user/import create the presence of one is a policy violation. Observed
// fields (status, phase) are excluded here because the create handler legitimately sets
// phase/status server-side for an awaiting-placement gateway; a caller-supplied observed
// field is rejected earlier, at the request boundary.
func gatewayCreateWorkloadViolation(g *Gateway) string {
	if g.ServiceDiscoveryEnabled != nil {
		return "service_discovery_enabled"
	}
	switch {
	case g.ExternalDns != nil:
		return "external_dns"
	case g.TlsMode != nil:
		return "tls_mode"
	case g.ServiceType != nil:
		return "service_type"
	case g.Image != nil:
		return "image"
	case g.SupervisorImage != nil:
		return "supervisor_image"
	case g.ServerDnsNames != nil:
		return "server_dns_names"
	case g.Oidc != nil:
		return "oidc"
	case g.Route != nil:
		return "route"
	case g.CredentialDriver != nil:
		return "credential_driver"
	}
	return ""
}

// enforceGatewayFieldPolicyCreate rejects a user or import create that carries a
// platform-managed workload field. A control-plane internal write retains full access.
// It is the authoritative service-funnel backstop for create (SEC-RBAC-18); the create
// handlers reject caller-supplied forbidden fields earlier with the same field names.
func enforceGatewayFieldPolicyCreate(kind rbac.GatewayWriterKind, incoming *Gateway) *errors.ServiceError {
	if kind.Privileged() {
		return nil
	}
	if field := gatewayCreateWorkloadViolation(incoming); field != "" {
		return gatewayFieldForbidden(kind, field)
	}
	return nil
}

// enforceGatewayFieldPolicyUpdate rejects a user or import update that changes any
// field outside the update allowlist (name). Re-sending an unchanged value is a no-op,
// so idempotent clients that resend the whole object still work (PLAT-DATA-23.03). A
// control-plane internal write retains full access.
func enforceGatewayFieldPolicyUpdate(ctx context.Context, kind rbac.GatewayWriterKind, current, incoming *Gateway) *errors.ServiceError {
	// Every writer except the owner/admin REST PATCH preserves the exposure
	// setting and its generation counters; the control plane writes exposure
	// observations only through SyncServices (OSG-SVCX-02).
	if ctx.Value(serviceManagerKey{}) != true {
		if !boolPtrEq(current.ServiceDiscoveryEnabled, incoming.ServiceDiscoveryEnabled) && kind != rbac.GatewayWriterControlPlane {
			return errors.Forbidden("service_discovery_enabled requires gateway:owner or gateway:admin")
		}
		incoming.ServiceDiscoveryEnabled = current.ServiceDiscoveryEnabled
		incoming.ServiceExposureGeneration = current.ServiceExposureGeneration
	} else if incoming.ServiceDiscoveryEnabled == nil && current.ServiceDiscoveryEnabled != nil {
		return errors.BadRequest("service_discovery_enabled cannot be cleared once a value is stored")
	}
	incoming.ObservedServiceExposureGeneration = current.ObservedServiceExposureGeneration
	incoming.ServiceExposureState = current.ServiceExposureState
	incoming.ServiceExposureReason = current.ServiceExposureReason
	preserveServiceRouting(current, incoming)
	// target_bundle is checked before the control-plane bypass: only a
	// platform:admin REST caller, marked by the handler, may change it
	// (SEC-RBAC-36). Re-sending the stored value is a no-op.
	if !strEq(current.TargetBundle, incoming.TargetBundle) && !targetBundleWriterFromContext(ctx) {
		return errors.Forbidden("field %q can be changed only by a platform:admin caller", "target_bundle")
	}
	if kind.Privileged() {
		return nil
	}
	if field := gatewayUpdateViolation(current, incoming); field != "" {
		return gatewayFieldForbidden(kind, field)
	}
	return nil
}

// gatewayUpdateViolation returns the name of the first non-allowlisted field whose
// incoming value differs from the stored one, or "" when only allowlisted fields
// (name, additional_ca_bundle) changed. additional_ca_bundle is user-writable
// (PLAT-DATA-23 allowlist amendment: user-authored trust material); cluster_id is
// control-plane assigned by late binding and is NOT user-writable on update.
func gatewayUpdateViolation(current, incoming *Gateway) string {
	switch {
	case current.ClusterId != incoming.ClusterId:
		return "cluster_id"
	case !jsonEq(current.Placement, incoming.Placement):
		return "placement"
	case !strEq(current.ExternalDns, incoming.ExternalDns):
		return "external_dns"
	case !strEq(current.TlsMode, incoming.TlsMode):
		return "tls_mode"
	case !strEq(current.ServiceType, incoming.ServiceType):
		return "service_type"
	case !strEq(current.Image, incoming.Image):
		return "image"
	case !strEq(current.SupervisorImage, incoming.SupervisorImage):
		return "supervisor_image"
	case !jsonEq(current.ServerDnsNames, incoming.ServerDnsNames):
		return "server_dns_names"
	case !jsonEq(current.Oidc, incoming.Oidc):
		return "oidc"
	case !jsonEq(current.Route, incoming.Route):
		return "route"
	case dedicatedRouteChanged(current.DedicatedRoute, incoming.DedicatedRoute):
		// A changed dedicated_route is normally reported by the specific,
		// actionable create-only rejection in Replace before this default-deny
		// backstop runs; this case keeps the field non-writable if that check is
		// ever reordered. nil vs false is not a change (both mean not requested).
		return "dedicated_route"
	case !jsonEq(current.CredentialDriver, incoming.CredentialDriver):
		return "credential_driver"
	case !strEq(current.WorkspaceMode, incoming.WorkspaceMode):
		return "workspace_mode"
	case !strEq(current.Status, incoming.Status):
		return "status"
	case !strEq(current.Phase, incoming.Phase):
		return "phase"
	case !strEq(current.RouteAddress, incoming.RouteAddress):
		return "route_address"
	case !strEq(current.ConsoleAddress, incoming.ConsoleAddress):
		return "console_address"
	case !strEq(current.GatewayVersion, incoming.GatewayVersion):
		return "gateway_version"
	case !strEq(current.DeployedBundle, incoming.DeployedBundle):
		return "deployed_bundle"
	case !jsonEq(current.ProvisioningConditions, incoming.ProvisioningConditions):
		return "provisioning_conditions"
	case !intPtrEq(current.ActiveSandboxCount, incoming.ActiveSandboxCount):
		return "active_sandbox_count"
	case current.ObservedGeneration != incoming.ObservedGeneration:
		return "observed_generation"
	}
	return ""
}

// gatewayFieldForbidden builds the field-policy rejection. It is a 403 Forbidden over
// REST and maps to PermissionDenied over gRPC (grpcutil.ServiceErrorToGRPC). The field
// is named so a user, or a git author whose import failed, sees exactly which field is
// platform-managed.
func gatewayFieldForbidden(kind rbac.GatewayWriterKind, field string) *errors.ServiceError {
	return errors.Forbidden(
		"field %q is control-plane-managed and cannot be set by a %s caller", field, kind)
}

// intPtrEq reports whether two optional ints are equal, treating nil as absent.
func intPtrEq(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// defaultGatewayWorkspaceMode is applied by the API server to every gateway
// created without a workspace_mode (openshell-gateway.spec.md, "OSG-CORE-18 --
// Gateway Workspace Mode").
const defaultGatewayWorkspaceMode = "managed"

// gatewayWorkspaceModes is the vocabulary shared with the vendored OpenShell
// chart's workspace_mode validation (shared, managed, operator).
var gatewayWorkspaceModes = []string{"shared", "managed", "operator"}

// validateGatewayWorkspaceValue checks a workspace_mode value against the
// accepted vocabulary.
func validateGatewayWorkspaceValue(mode string) *errors.ServiceError {
	for _, allowed := range gatewayWorkspaceModes {
		if mode == allowed {
			return nil
		}
	}
	return errors.Validation("workspace_mode %q is not valid; allowed: %v", mode, gatewayWorkspaceModes)
}

// applyGatewayWorkspaceCreateDefault defaults a created gateway's workspace_mode
// to managed (OSG-CORE-18.01). By the time this runs,
// applyGatewayWorkspaceModeCreateRequest has already rejected a forbidden
// caller-supplied value, so a non-nil value reaching here is either an entitled
// user's "operator" selection or a control-plane internal write; its vocabulary
// is validated regardless, as defense in depth.
func applyGatewayWorkspaceCreateDefault(gateway *Gateway) *errors.ServiceError {
	if gateway.WorkspaceMode == nil || strings.TrimSpace(*gateway.WorkspaceMode) == "" {
		mode := defaultGatewayWorkspaceMode
		gateway.WorkspaceMode = &mode
		return nil
	}
	trimmed := strings.TrimSpace(*gateway.WorkspaceMode)
	if svcErr := validateGatewayWorkspaceValue(trimmed); svcErr != nil {
		return svcErr
	}
	gateway.WorkspaceMode = &trimmed
	return nil
}

// enforceGatewayWorkspaceUpdateSemantics enforces the value contract on update
// for every writer class, the control plane included: the vocabulary is
// enforced and the stored value is immutable (the same contract as
// credential_driver). A next value of nil (or an explicit clear) keeps the
// stored value, so a whole-row save never clears the required column.
func enforceGatewayWorkspaceUpdateSemantics(current, next *Gateway) *errors.ServiceError {
	if next.WorkspaceMode == nil || strings.TrimSpace(*next.WorkspaceMode) == "" {
		next.WorkspaceMode = current.WorkspaceMode
		return nil
	}
	trimmed := strings.TrimSpace(*next.WorkspaceMode)
	if svcErr := validateGatewayWorkspaceValue(trimmed); svcErr != nil {
		return svcErr
	}
	if current.WorkspaceMode == nil || *current.WorkspaceMode != trimmed {
		return errors.Conflict("workspace mode cannot be changed after the gateway is provisioned; recreate the gateway with the desired mode")
	}
	next.WorkspaceMode = &trimmed
	return nil
}

type targetBundleWriterKey struct{}

// withTargetBundleWriter marks a request whose caller holds platform:admin, so
// the update funnel accepts a target_bundle change (PLAT-DATA-33,
// SEC-RBAC-36). Only the REST PATCH handler sets it, after its role check.
func withTargetBundleWriter(ctx context.Context) context.Context {
	return context.WithValue(ctx, targetBundleWriterKey{}, true)
}

func targetBundleWriterFromContext(ctx context.Context) bool {
	allowed, _ := ctx.Value(targetBundleWriterKey{}).(bool)
	return allowed
}
