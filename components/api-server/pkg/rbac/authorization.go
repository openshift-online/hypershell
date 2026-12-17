package rbac

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/gorilla/mux"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/auth"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/authz"
)

type RoleBindingLookup interface {
	FindBindingsByUserID(ctx context.Context, userID string) ([]BindingSummary, error)
}

type BindingSummary struct {
	RoleName  string
	Scope     string
	GatewayID *string
}

type AuthzConfig struct {
	EnforceRBAC     bool
	ServiceAccounts []string
}

// ServiceAccountsFromEnv reads RBAC_SERVICE_ACCOUNTS as a comma-separated allowlist.
func ServiceAccountsFromEnv() []string {
	serviceAccountEnv := os.Getenv("RBAC_SERVICE_ACCOUNTS")
	if serviceAccountEnv == "" {
		return nil
	}

	serviceAccounts := make([]string, 0)
	for _, entry := range strings.Split(serviceAccountEnv, ",") {
		if trimmed := strings.TrimSpace(entry); trimmed != "" {
			serviceAccounts = append(serviceAccounts, trimmed)
		}
	}
	return serviceAccounts
}

// NewRBACAuthzMiddleware builds the authorizer with only the REST
// dependencies set. clusters resolves the caller's JWT subject to a registered
// ManagedCluster so that a control plane is treated like an
// RBAC_SERVICE_ACCOUNTS entry: it is never recorded as a daily-active user. As
// for allowlisted accounts, it gets no REST role-binding bypass
// (control_plane_identity.go). clusters may be nil.
func NewRBACAuthzMiddleware(lookup RoleBindingLookup, config AuthzConfig, activityRecorder DailyActivityRecorder, clusters RegisteredClusterResolver) *Authorizer {
	return NewAuthorizer(Dependencies{
		Lookup:           lookup,
		ActivityRecorder: activityRecorder,
		ControlPlanes:    clusters,
	}, config)
}

// authorizeHTTP decides one REST request. r carries the route, method and the
// verified token; ctx is the enriched context (local user id, JWT roles).
func (a *Authorizer) authorizeHTTP(ctx context.Context, r *http.Request) (authz.Decision, error) {
	if !a.enforced() {
		recordAuthorizedDailyActivity(ctx, r, a.config.ServiceAccounts, a.deps.ControlPlanes, a.deps.ActivityRecorder)
		return authz.Allow(), nil
	}

	payload, err := auth.GetAuthPayload(r)
	if err != nil || payload == nil || payload.Username == "" {
		return authz.Deny("missing identity"), nil
	}

	if isExemptEndpoint(r) {
		return authz.Allow(), nil
	}

	// Registration is JWT-direct: managed-cluster-registrar is checked from the
	// JWT claim, never from DB role bindings. This runs before the userID gate so
	// a transient user-provisioning DB failure never produces a fatal non-retryable
	// 403 that causes the spoke to exit instead of retrying.
	if strings.HasSuffix(r.URL.Path, "/managed_clusters/registration") && r.Method == http.MethodPost {
		if hasManagedClusterRegistrar(extractJWTRoles(r)) {
			return authz.Allow(), nil
		}
		return authz.Deny("forbidden"), nil
	}

	userID := GetUserIDFromContext(ctx)
	if userID == "" {
		return authz.Deny("forbidden"), nil
	}

	bindings, err := a.deps.Lookup.FindBindingsByUserID(ctx, userID)
	if err != nil {
		return authz.Deny("forbidden"), nil
	}

	resource, resourceID := extractResourceInfo(r)
	gatewayID := extractGatewayID(r, resource)
	jwtRoles := GetJWTRolesFromContext(ctx)

	// Self-deregistration: a control plane may delete the ManagedCluster
	// record registered under its own JWT subject (bin/teardown-cluster in
	// hypershell-gitops deregisters a spoke this way). Any other record
	// needs platform:admin (isAuthorized).
	if resource == "managed_clusters" && r.Method == http.MethodDelete && resourceID != "" {
		own, err := a.isOwnManagedCluster(ctx, resourceID)
		if err != nil {
			return authz.Decision{}, fmt.Errorf("managed cluster lookup failed: %w", err)
		}
		if own {
			return authz.Allow(), nil
		}
	}

	fleetReaderListRead := isFleetReaderListRead(r.Method, resource, gatewayID, isGatewaySubresourceCollection(r, resource), bindings)
	if !fleetReaderListRead && !isAuthorized(r.Method, resource, resourceID, gatewayID, bindings, jwtRoles, extRequestSurface(r.URL.Path)) {
		hide := resource == "service_accounts" || resource == "access" || resource == "sandbox_events" || resource == "effective_policies" || (r.Method == http.MethodGet && resourceID != "")
		if fleetReaderAccessManagement(resource, gatewayID, bindings) {
			// A fleet:reader can read every gateway, so hiding the gateway
			// discloses nothing: an access-management attempt is 403, not 404
			// (SEC-RBAC-29.11, GTW-ACC-08).
			hide = false
		}
		// SEC-RBAC-40: a services sub-route of a gateway the caller cannot read
		// is 404; a caller who can read it but not manage services gets 403.
		if resource == "gateways" && gatewayID != "" && isGatewayServicesRequest(r) {
			hide = !isGatewayAuthorized(http.MethodGet, gatewayID, bindings)
		}
		// SEC-RBAC-40: a service_discovery_enabled change on a gateway the
		// caller cannot read is 404 as well. Other PATCH fields keep their
		// own denial (SEC-RBAC-36).
		if resource == "gateways" && gatewayID != "" && r.Method == http.MethodPatch && isGatewaySingletonRequest(r) && !isGatewayAuthorized(http.MethodGet, gatewayID, bindings) && patchSetsServiceDiscovery(r) {
			hide = true
		}
		return authz.Decision{Reason: "forbidden", HideExistence: hide}, nil
	}

	recordAuthorizedDailyActivity(ctx, r, a.config.ServiceAccounts, a.deps.ControlPlanes, a.deps.ActivityRecorder)
	return authz.Allow(), nil
}

// isOwnManagedCluster reports whether clusterID is the ManagedCluster the
// caller registered under its verified JWT subject.
func (a *Authorizer) isOwnManagedCluster(ctx context.Context, clusterID string) (bool, error) {
	if a.deps.ControlPlanes == nil {
		return false, nil
	}
	subject := subjectFromVerifiedToken(ctx)
	if subject == "" {
		return false, nil
	}
	registeredID, found, err := a.deps.ControlPlanes.RegisteredClusterIDForSubject(ctx, subject)
	if err != nil {
		return false, err
	}
	return found && registeredID == clusterID, nil
}

// recordAuthorizedDailyActivity records the caller as a daily-active user
// unless it is a control-plane identity: an allowlisted account, or a
// registered managed cluster per clusters. A cluster lookup failure skips the
// record; it never fails the request.
func recordAuthorizedDailyActivity(ctx context.Context, r *http.Request, serviceAccounts []string, clusters RegisteredClusterResolver, activityRecorder DailyActivityRecorder) {
	if activityRecorder == nil || isExemptEndpoint(r) {
		return
	}

	payload, err := auth.GetAuthPayload(r)
	if err != nil || payload == nil || payload.Username == "" {
		return
	}
	if isServiceAccount(payload.Username, serviceAccounts) {
		return
	}

	userID := GetUserIDFromContext(ctx)
	if userID == "" {
		return
	}
	if registered, err := registeredClusterCaller(ctx, clusters, subjectFromVerifiedToken(ctx)); err != nil || registered {
		return
	}

	activityRecorder.RecordDailyActivity(ctx, userID, time.Now().UTC())
}

func isExemptEndpoint(r *http.Request) bool {
	path := r.URL.Path

	if strings.HasSuffix(path, "/metadata") {
		return true
	}

	if strings.HasSuffix(path, "/openapi") || strings.HasSuffix(path, "/openapi.html") {
		return true
	}

	if strings.HasSuffix(path, "/errors") {
		return true
	}

	if r.Method == http.MethodGet && (strings.HasSuffix(path, "/roles") || strings.Contains(path, "/roles/")) {
		return true
	}

	return false
}

// roleManagedClusterRegistrar mirrors roles.RoleManagedClusterRegistrar; kept
// local to avoid an import cycle with the managedClusters plugin package.
const roleManagedClusterRegistrar = "managed-cluster-registrar"

func hasManagedClusterRegistrar(jwtRoles []string) bool {
	for _, role := range jwtRoles {
		if role == roleManagedClusterRegistrar {
			return true
		}
	}
	return false
}

func hasGatewayCreator(bindings []BindingSummary) bool {
	for _, b := range bindings {
		if b.RoleName == "gateway:creator" {
			return true
		}
	}
	return false
}

// roleGatewayDedicatedRouteCreator mirrors roles.RoleGatewayDedicatedRouteCreator; kept
// local to avoid an import cycle with the roles plugin package.
const roleGatewayDedicatedRouteCreator = "gateway:dedicated-route-creator"

// hasGatewayDedicatedRouteCreator reports whether the caller holds the
// platform-wide role that entitles it to request a dedicated per-gateway route
// and wildcard certificate at gateway create.
func hasGatewayDedicatedRouteCreator(bindings []BindingSummary) bool {
	for _, b := range bindings {
		if b.RoleName == roleGatewayDedicatedRouteCreator {
			return true
		}
	}
	return false
}

// CanRequestGatewayDedicatedRoute reports whether a caller holding bindings may
// set GatewayCreateRequest.dedicated_route. The entitlement is platform-wide (a
// global binding) rather than per-gateway, because the gateway it applies to does
// not exist yet. platform:admin passes as it does everywhere else; every other
// caller -- including a plain gateway:creator -- does not, because a dedicated
// per-gateway route and certificate is a rate-limited resource.
func CanRequestGatewayDedicatedRoute(bindings []BindingSummary) bool {
	return hasPlatformAdmin(bindings) || hasGatewayDedicatedRouteCreator(bindings)
}

// roleGatewayOperatorWorkspaceCreator mirrors
// roles.RoleGatewayOperatorWorkspaceCreator; kept local to avoid an import cycle
// with the roles plugin package.
const roleGatewayOperatorWorkspaceCreator = "gateway:operator-workspace-creator"

// hasGatewayOperatorWorkspaceCreator reports whether the caller holds the
// platform-wide role that entitles it to select operator workspace mode at
// gateway create.
func hasGatewayOperatorWorkspaceCreator(bindings []BindingSummary) bool {
	for _, b := range bindings {
		if b.RoleName == roleGatewayOperatorWorkspaceCreator {
			return true
		}
	}
	return false
}

// CanRequestGatewayOperatorWorkspace reports whether a caller holding bindings
// may set GatewayCreateRequest.workspace_mode = operator. The entitlement is
// platform-wide (a global binding) rather than per-gateway, because the gateway
// it applies to does not exist yet. platform:admin passes as it does everywhere
// else; every other caller -- including a plain gateway:creator -- does not,
// because operator mode widens a gateway's access to external operator-owned
// namespaces (SEC-RBAC-28 / OSG-OPWS-01).
func CanRequestGatewayOperatorWorkspace(bindings []BindingSummary) bool {
	return hasPlatformAdmin(bindings) || hasGatewayOperatorWorkspaceCreator(bindings)
}

// IsPlatformAdmin reports whether bindings hold platform:admin.
func IsPlatformAdmin(bindings []BindingSummary) bool { return hasPlatformAdmin(bindings) }

func hasPlatformAdmin(bindings []BindingSummary) bool {
	for _, b := range bindings {
		if b.RoleName == "platform:admin" {
			return true
		}
	}
	return false
}

// roleFleetReader mirrors roles.RoleFleetReader; kept local to avoid an import
// cycle with the roles plugin package.
const roleFleetReader = "fleet:reader"

// hasFleetReader reports whether the caller holds the narrow read-only fleet role
// (SEC-RBAC-29). It grants read-only, fleet-wide visibility: the gateway read
// paths (unfiltered list and GET of any gateway), the ManagedCluster reads, the
// platform policy reads, and the collection GET of any gateway's access grants
// and OpenShellGatewayServiceAccounts (isFleetReaderListRead). It is never
// checked to authorize a write, an access-management operation, or a gRPC
// list/watch path.
func hasFleetReader(bindings []BindingSummary) bool {
	for _, b := range bindings {
		if b.RoleName == roleFleetReader {
			return true
		}
	}
	return false
}

// isFleetReaderListRead reports whether the request is one of the two gateway
// sub-resource list reads fleet:reader authorizes on any gateway (SEC-RBAC-29):
// the collection GET of the access grants or of the OpenShellGatewayServiceAccounts.
// collection must be true only for the exact collection path, so the directory
// search, the client ID lookup, and every item path stay unauthorized.
func isFleetReaderListRead(method, resource, gatewayID string, collection bool, bindings []BindingSummary) bool {
	if method != http.MethodGet || gatewayID == "" || !collection {
		return false
	}
	if resource != "access" && resource != "service_accounts" {
		return false
	}
	return hasFleetReader(bindings)
}

// fleetReaderAccessManagement reports whether a refused request is an
// access-facade operation by a fleet:reader. Such a caller can read the gateway,
// so the refusal is 403 rather than an existence-hiding 404 (SEC-RBAC-29.11,
// GTW-ACC-08).
func fleetReaderAccessManagement(resource, gatewayID string, bindings []BindingSummary) bool {
	return resource == "access" && gatewayID != "" && hasFleetReader(bindings)
}

// isGatewaySubresourceCollection reports whether the request targets exactly
// the collection /api/hypershell/v1/gateways/{gateway_id}/{resource}, and not
// an item or a named sub-path such as /access/directory or
// /access/service_account.
func isGatewaySubresourceCollection(r *http.Request, resource string) bool {
	if route := mux.CurrentRoute(r); route != nil {
		if pathTemplate, err := route.GetPathTemplate(); err == nil {
			return strings.HasSuffix(pathTemplate, "/gateways/{gateway_id}/"+resource)
		}
	}
	const prefix = "/api/hypershell/v1/"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		return false
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, prefix), "/"), "/")
	return len(parts) == 3 && parts[0] == "gateways" && parts[1] != "" && parts[2] == resource
}

// roleDashboardViewer mirrors roles.RoleDashboardViewer; kept local to avoid an
// import cycle with the roles plugin package.
const roleDashboardViewer = "dashboard:viewer"

// hasDashboardViewer reports whether the caller holds the narrow operational
// dashboard role (SEC-RBAC-37). It grants only the read surface the dashboard's
// API-backed panels use: the unfiltered gateway list, GET of any gateway, GET of
// any gateway's access facade, and ManagedCluster reads. It is never checked on a
// write, access-management, or gRPC path. platform:admin implies it, but the
// existing platform:admin checks already admit every path it opens.
func hasDashboardViewer(bindings []BindingSummary) bool {
	for _, b := range bindings {
		if b.RoleName == roleDashboardViewer {
			return true
		}
	}
	return false
}

// roleGatewayClusterTargeting mirrors roles.RoleGatewayClusterTargeting; kept local
// to avoid an import cycle with the roles plugin package.
const roleGatewayClusterTargeting = "gateway:cluster-targeting"

func hasGatewayClusterTargeting(bindings []BindingSummary) bool {
	for _, b := range bindings {
		if b.RoleName == roleGatewayClusterTargeting {
			return true
		}
	}
	return false
}

// CanTargetGatewayCluster reports whether a caller holding bindings may choose a
// gateway's cluster at create: pin it by cluster_id, use the managed-cluster/<name>
// identity selector (PLAT-DATA-31), or require a purpose/ label (SEC-RBAC-33,
// SEC-RBAC-34). platform:admin implicitly holds gateway:cluster-targeting; a plain
// gateway:creator places by capability selector only. The entitlement is
// platform-wide because the gateway it applies to does not exist yet.
func CanTargetGatewayCluster(bindings []BindingSummary) bool {
	return hasPlatformAdmin(bindings) || hasGatewayClusterTargeting(bindings)
}

// roleCIFederationAdmin mirrors roles.RoleCIFederationAdmin; kept local to avoid
// an import cycle with the roles plugin package.
const roleCIFederationAdmin = "ci-federation:admin"

// hasCIFederationAdmin reports whether the caller holds the narrow platform-wide
// role that authorizes the ci_providers ext kind (SEC-RBAC-21). It authorizes
// nothing else, so it is checked only at the ci_providers gate.
func hasCIFederationAdmin(bindings []BindingSummary) bool {
	for _, b := range bindings {
		if b.RoleName == roleCIFederationAdmin {
			return true
		}
	}
	return false
}

// rolePlatformPolicyAdmin mirrors roles.RolePlatformPolicyAdmin; kept local to
// avoid an import cycle with the roles plugin package.
const rolePlatformPolicyAdmin = "platform-policy:admin"

// hasPlatformPolicyAdmin reports whether the caller holds the narrow
// platform-wide role that authorizes the platform_gateway_policies ext kind and
// the platform_policy_settings toggle (SEC-RBAC-30). It authorizes nothing else,
// so it is checked only at those gates and on the effective-policies read.
func hasPlatformPolicyAdmin(bindings []BindingSummary) bool {
	for _, b := range bindings {
		if b.RoleName == rolePlatformPolicyAdmin {
			return true
		}
	}
	return false
}

// CanAdministerPlatformPolicies reports whether the caller may author
// PlatformGatewayPolicies and move the global toggle: platform-policy:admin or
// platform:admin (SEC-RBAC-30).
func CanAdministerPlatformPolicies(bindings []BindingSummary) bool {
	return hasPlatformPolicyAdmin(bindings) || hasPlatformAdmin(bindings)
}

// CanSeePolicyTargets reports whether the caller may see policy targets and
// exclusions: platform-policy:admin, fleet:reader, or platform:admin. Gateway
// users may not, so a gateway's effective-policies read never discloses which
// other gateways a policy covers (SEC-RBAC-31).
func CanSeePolicyTargets(bindings []BindingSummary) bool {
	return CanAdministerPlatformPolicies(bindings) || hasFleetReader(bindings)
}

// CanReadAllGateways reports whether the caller may read every gateway:
// platform:admin or fleet:reader (SEC-RBAC-29). Policy reads use it to decide
// whether to join every gateway name (SEC-RBAC-30); it widens no authority.
func CanReadAllGateways(bindings []BindingSummary) bool {
	return hasPlatformAdmin(bindings) || hasFleetReader(bindings)
}

// canReadEffectivePolicies authorizes GET /gateways/{id}/effective_policies:
// every access level of the gateway plus the policy, fleet, and platform roles
// (SEC-RBAC-31). Everyone else is masked as 404.
func canReadEffectivePolicies(gatewayID string, bindings []BindingSummary) bool {
	return hasSandboxEventsAccess(gatewayID, bindings) || CanSeePolicyTargets(bindings)
}

// hasAnyGatewayBinding reports whether the caller holds any gateway-scoped
// binding (owner, admin, or viewer on any gateway). It is the coarse admit gate
// for ci_trusts, whose per-gateway tenancy is resolved and enforced in-handler.
func hasAnyGatewayBinding(bindings []BindingSummary) bool {
	for _, b := range bindings {
		if b.Scope == "gateway" && b.GatewayID != nil {
			return true
		}
	}
	return false
}

func hasUsersInventoryAccess(bindings []BindingSummary, _ []string) bool {
	return hasPlatformAdmin(bindings)
}

func hasDashboardInventoryAccess(bindings []BindingSummary, jwtRoles []string) bool {
	return hasUsersInventoryAccess(bindings, jwtRoles) || hasGatewayCreator(bindings)
}

// extKinds are the Extension API kinds served under /api/hypershell/ext/.
// They are platform-wide authoring kinds (the hsctl extension commands and
// hsctl apply). The middleware gate requires gateway:creator or
// platform:admin for every method by default; three kinds use a different gate
// (ci_providers requires ci-federation:admin, platform_gateway_policies requires
// platform-policy:admin, ci_trusts is per-gateway tenancy, see isAuthorized). The gateway-scoped kinds among them
// (agent_runtimes, secret_sources, ci_trusts) additionally enforce
// per-resource tenancy in their handlers.
//
// Every plugin that registers an ext route with
// RegisterPrefixedRoutes(_, "ext", ...) MUST have its kind here: a kind absent
// from this map is fail-closed for every caller including platform:admin
// (SEC-RBAC-19), which is a latent outage, not a deliberate deny. Keep this map
// in sync with those plugins.
var extKinds = map[string]bool{
	"agent_runtimes":            true,
	"agent_workspaces":          true,
	"ci_providers":              true,
	"ci_trusts":                 true,
	"inference_routes":          true,
	"platform_gateway_policies": true,
	"provider_bindings":         true,
	"provider_specs":            true,
	"repositories":              true,
	"sandbox_templates":         true,
	"secret_sources":            true,
	"workspace_memberships":     true,
}

// ExtKinds returns the registered Extension API kind plural names (the
// extKinds allow-list keys), sorted. It is the single registration source the
// Kind conformance gate and the generic CRUD conformance test enumerate from
// (SDLC-CONF-01, SDLC-CONF-06), so a newly registered ext kind is covered
// without editing either consumer.
func ExtKinds() []string {
	kinds := make([]string, 0, len(extKinds))
	for kind := range extKinds {
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)
	return kinds
}

// IsExtKind reports whether kind is a registered Extension API kind plural
// name (an extKinds allow-list key). The shared list search path uses it to
// fail closed on an ext Kind that has no searchable-field registration
// (STD-API-04).
func IsExtKind(kind string) bool {
	return extKinds[kind]
}

// extRequestSurface reports whether the request path targets the Extension
// API (/api/hypershell/ext/...), whose kinds follow the ext authorization
// rules instead of the /v1 resource rules.
func extRequestSurface(path string) bool {
	return strings.HasPrefix(path, "/api/hypershell/ext/")
}

// CanManageGatewayResources reports whether a caller holding bindings may
// manage (create, update, delete) a gateway-scoped resource belonging to
// gatewayID: a gateway:owner or gateway:admin binding on that gateway, or
// platform:admin (owner-equivalent for management, GTW-ACC-08). A viewer, a
// caller bound only to other gateways, and an unbound caller may not. It is
// the shared in-handler tenancy check for the gateway-scoped extension kinds
// (agent_runtimes, secret_sources); when RBAC enforcement is disabled the
// handler skips the check entirely rather than calling this with nil
// bindings.
func CanManageGatewayResources(bindings []BindingSummary, gatewayID string) bool {
	if gatewayID == "" {
		return false
	}
	if hasPlatformAdmin(bindings) {
		return true
	}
	for _, b := range bindings {
		if b.Scope != "gateway" || b.GatewayID == nil || *b.GatewayID != gatewayID {
			continue
		}
		if b.RoleName == "gateway:owner" || b.RoleName == "gateway:admin" {
			return true
		}
	}
	return false
}

// CanReadGatewayResources reports whether a caller holding bindings may read a
// gateway-scoped resource belonging to gatewayID: a gateway:owner,
// gateway:admin, or gateway:viewer binding on that gateway, or platform:admin.
// It is the shared in-handler read-tenancy check for gateway-scoped extension
// kinds that confine reads to the referenced gateway (ci_trusts, SEC-RBAC-22):
// a caller with no binding on the gateway may not read its records.
func CanReadGatewayResources(bindings []BindingSummary, gatewayID string) bool {
	if gatewayID == "" {
		return false
	}
	if hasPlatformAdmin(bindings) {
		return true
	}
	for _, b := range bindings {
		if b.Scope != "gateway" || b.GatewayID == nil || *b.GatewayID != gatewayID {
			continue
		}
		switch b.RoleName {
		case "gateway:owner", "gateway:admin", "gateway:viewer":
			return true
		}
	}
	return false
}

func extractResourceInfo(r *http.Request) (resource string, resourceID string) {
	resource, resourceID = extractResourceInfoFromRoute(r)
	if resource != "" {
		return resource, resourceID
	}
	return extractResourceInfoFromPath(r.URL.Path)
}

func extractResourceInfoFromRoute(r *http.Request) (resource string, resourceID string) {
	route := mux.CurrentRoute(r)
	if route == nil {
		return "", ""
	}

	pathTemplate, err := route.GetPathTemplate()
	if err != nil {
		return "", ""
	}
	if strings.Contains(pathTemplate, "/gateways/{gateway_id}/service_accounts") {
		return "service_accounts", mux.Vars(r)["service_account_id"]
	}
	if strings.Contains(pathTemplate, "/gateways/{gateway_id}/sandbox_events") {
		return "sandbox_events", ""
	}
	if strings.Contains(pathTemplate, "/gateways/{gateway_id}/effective_policies") {
		return "effective_policies", ""
	}
	if strings.Contains(pathTemplate, "/gateways/{gateway_id}/access") {
		// Collection, item (/access/{user_id}), directory (/access/directory),
		// and client ID lookup (/access/service_account) all resolve to the
		// "access" resource; user_id is empty for the collection, directory,
		// and lookup sub-paths.
		return "access", mux.Vars(r)["user_id"]
	}
	if strings.HasSuffix(pathTemplate, "/platform_gateway_policies/evaluate") {
		// The policy editor dry run is a platform_gateway_policies write
		// (SEC-RBAC-30), not a kind of its own.
		return "platform_gateway_policies", "evaluate"
	}
	if strings.HasSuffix(pathTemplate, "/platform_gateway_policies/enforcement_impact") {
		// The global enforcement impact summary is a platform_gateway_policies
		// read (PLAT-PGP-24, SEC-RBAC-30/31), not a kind of its own.
		return "platform_gateway_policies", "enforcement_impact"
	}
	if strings.HasSuffix(pathTemplate, "/ci_trusts/options") {
		// The CI trust options of a gateway are a ci_trusts read (PLAT-CITR-27),
		// not a kind of its own.
		return "ci_trusts", "options"
	}
	if strings.HasSuffix(pathTemplate, "/gateways/placement-availability") {
		return "gateway_placement_availability", ""
	}

	parts := strings.Split(pathTemplate, "/")
	for i := len(parts) - 1; i >= 0; i-- {
		if parts[i] == "{id}" {
			if i > 0 {
				resource = parts[i-1]
			}
			vars := mux.Vars(r)
			resourceID = vars["id"]
			return
		}
	}

	if len(parts) > 0 {
		resource = parts[len(parts)-1]
	}
	return resource, ""
}

func extractResourceInfoFromPath(path string) (resource string, resourceID string) {
	const v1Prefix = "/api/hypershell/v1/"
	if strings.HasPrefix(path, v1Prefix) {
		return splitResourcePath(strings.Trim(strings.TrimPrefix(path, v1Prefix), "/"))
	}
	const extPrefix = "/api/hypershell/ext/"
	if strings.HasPrefix(path, extPrefix) {
		// Extension kinds are flat: /<kind> and /<kind>/{id}. The special
		// gateway-nested shapes live only under /v1.
		remainder := strings.Trim(strings.TrimPrefix(path, extPrefix), "/")
		if remainder == "" {
			return "", ""
		}
		parts := strings.Split(remainder, "/")
		resource = parts[0]
		if len(parts) > 1 {
			resourceID = parts[1]
		}
		return resource, resourceID
	}
	return "", ""
}

// splitResourcePath parses the remainder of a /api/hypershell/v1/ path into a
// resource and resource ID, including the gateway-nested sub-resources.
func splitResourcePath(remainder string) (resource string, resourceID string) {
	if remainder == "" {
		return "", ""
	}

	parts := strings.Split(remainder, "/")
	if remainder == "gateways/placement-availability" {
		return "gateway_placement_availability", ""
	}
	if strings.Contains(remainder, "gateways/") && strings.Contains(remainder, "/service_accounts") {
		for i, part := range parts {
			if part == "service_accounts" && i+1 < len(parts) {
				return "service_accounts", parts[i+1]
			}
		}
	}
	if strings.Contains(remainder, "gateways/") && strings.Contains(remainder, "/sandbox_events") {
		return "sandbox_events", ""
	}
	if strings.Contains(remainder, "gateways/") && strings.Contains(remainder, "/effective_policies") {
		return "effective_policies", ""
	}
	if strings.Contains(remainder, "gateways/") && strings.Contains(remainder, "/access") {
		for i, part := range parts {
			if part == "access" {
				// /access/directory and /access/service_account are
				// collection reads, not a user's grant (GTW-ACC-09, GTW-ACC-16).
				if i+1 < len(parts) && parts[i+1] != "directory" && parts[i+1] != "service_account" {
					return "access", parts[i+1]
				}
				return "access", ""
			}
		}
	}

	resource = parts[0]
	if len(parts) > 1 {
		resourceID = parts[1]
	}
	return resource, resourceID
}

func extractGatewayID(r *http.Request, resource string) string {
	if resource == "service_accounts" || resource == "access" || resource == "sandbox_events" || resource == "effective_policies" {
		if gatewayID := mux.Vars(r)["gateway_id"]; gatewayID != "" {
			return gatewayID
		}
		_, gatewayID := extractGatewayIDFromPath(r.URL.Path)
		return gatewayID
	}
	if resource == "gateways" {
		vars := mux.Vars(r)
		if gatewayID := vars["id"]; gatewayID != "" {
			return gatewayID
		}
		_, gatewayID := extractGatewayIDFromPath(r.URL.Path)
		return gatewayID
	}
	return ""
}

func extractGatewayIDFromPath(path string) (resource string, gatewayID string) {
	const prefix = "/api/hypershell/v1/"
	if !strings.HasPrefix(path, prefix) {
		return "", ""
	}

	remainder := strings.Trim(strings.TrimPrefix(path, prefix), "/")
	parts := strings.Split(remainder, "/")
	if len(parts) >= 2 && parts[0] == "gateways" {
		return "gateways", parts[1]
	}
	return "", ""
}

func isAuthorized(method string, resource string, resourceID string, gatewayID string, bindings []BindingSummary, jwtRoles []string, extSurface bool) bool {
	// JWT-direct: managed-cluster-registrar is never DB-synced; check JWT claim only.
	if resource == "registration" && method == http.MethodPost {
		return hasManagedClusterRegistrar(jwtRoles)
	}

	if resource == "users" {
		return hasUsersInventoryAccess(bindings, jwtRoles)
	}

	if resource == "gateway_placement_availability" {
		return method == http.MethodPost && hasGatewayCreator(bindings)
	}

	// Extension kinds (/api/hypershell/ext/...): the platform-wide authoring
	// kinds served to hsctl and the generated SDKs. An ext path whose resource
	// is not a known extension kind fails closed rather than falling through to
	// the creator fallback below.
	if extSurface {
		if resource == "platform_policy_settings" {
			// The global enforcement toggle singleton (PLAT-DATA-29): read and
			// written only by platform-policy:admin or platform:admin (SEC-RBAC-30).
			// It is not a listable kind, so it is decided before the kind map.
			return CanAdministerPlatformPolicies(bindings)
		}
		if !extKinds[resource] {
			return false
		}
		switch resource {
		case "ci_providers":
			// A forge registration is a narrow platform operation, not a
			// gateway-authoring one: it requires the dedicated ci-federation:admin
			// role (or platform:admin), NOT gateway:creator (SEC-RBAC-21).
			return hasCIFederationAdmin(bindings) || hasPlatformAdmin(bindings)
		case "platform_gateway_policies":
			// Policy authoring is the dedicated platform-policy:admin role (or
			// platform:admin), never gateway:creator or a gateway role
			// (SEC-RBAC-30). fleet:reader may read policies and their findings,
			// including targets (SEC-RBAC-31), but never write.
			if method == http.MethodGet {
				return CanSeePolicyTargets(bindings)
			}
			return CanAdministerPlatformPolicies(bindings)
		case "ci_trusts":
			// A gateway-scoped tenancy kind (SEC-RBAC-22). The referenced gateway
			// id is not in the ext path (ext kinds are flat and body-addressed),
			// so this gate admits any caller with a gateway binding, a
			// gateway:creator, or platform:admin, and the handler enforces
			// per-gateway tenancy: CanManageGatewayResources on writes and
			// per-gateway read access on reads. A bare gateway:creator with no
			// binding on the referenced gateway is admitted here but rejected
			// in-handler.
			//
			// The CI trust options of a gateway (PLAT-CITR-27) are admitted for
			// every authenticated caller: the handler answers a caller who may not
			// read the gateway with the same 404 as for an unknown gateway
			// (SEC-RBAC-10), which a 403 here would break.
			if method == http.MethodGet && resourceID == "options" {
				return true
			}
			return hasAnyGatewayBinding(bindings) || hasGatewayCreator(bindings) || hasPlatformAdmin(bindings)
		case "repositories":
			// A Repository delete does not require gateway:creator: the owners
			// come from the registration file, not from HyperShell roles, so an
			// owner without a role can remove the registration. The handler
			// allows only an owner, the registrant of a registration with no
			// owners, or platform:admin (PLAT-DATA-41, SEC-RBAC-19). Every other
			// Repository request keeps the gateway:creator gate.
			if method == http.MethodDelete {
				return true
			}
			return hasDashboardInventoryAccess(bindings, jwtRoles)
		default:
			// Every method requires gateway:creator or platform:admin at this gate
			// (the authoring posture of "these kinds are authored over HTTP",
			// grpc_authorization.go). The gateway-scoped kinds (agent_runtimes,
			// secret_sources) additionally enforce per-resource tenancy in their
			// handlers: the caller must hold gateway:owner or gateway:admin on the
			// referenced gateway, or be platform:admin (CanManageGatewayResources).
			return hasDashboardInventoryAccess(bindings, jwtRoles)
		}
	}

	if resource == "managed_clusters" {
		// Reads back gateway placement (the console's cluster picker) and the
		// dashboard inventory. Writes are operator functions: a placeholder
		// squats a name so the control plane that registers under it gets a
		// permanent 409, a rename breaks its control plane's re-registration,
		// and a delete detaches every gateway on the cluster. A control plane
		// deregistering itself is decided in AuthorizeApi before this.
		if method == http.MethodGet {
			// dashboard:viewer reads ManagedClusters for the dashboard's
			// platform overview (SEC-RBAC-37); it gains no write.
			// fleet:reader reads them so the outside prober can attribute each
			// gateway to its managed cluster (SEC-RBAC-29, OBS-PRB-02); it gains
			// no write.
			return hasDashboardInventoryAccess(bindings, jwtRoles) || hasDashboardViewer(bindings) || hasFleetReader(bindings)
		}
		return hasPlatformAdmin(bindings)
	}

	if resource == "gateways" && method == http.MethodPost && resourceID == "" {
		return hasGatewayCreator(bindings)
	}

	if resource == "gateways" && gatewayID != "" {
		// platform:admin may PATCH any gateway so it can set target_bundle
		// (SEC-RBAC-36). The gateway handler limits a platform:admin caller
		// without a gateway binding to that one field (SEC-RBAC-07.05), and
		// can_edit (CanEditGateway) stays false for it.
		if method == http.MethodPatch && hasPlatformAdmin(bindings) {
			return true
		}
		return isGatewayAuthorized(method, gatewayID, bindings)
	}

	// The service collection handler filters by gateway owner and administrator bindings.
	if resource == "services" && resourceID == "" && method == http.MethodGet {
		return true
	}
	if resource == "gateways" && gatewayID == "" {
		// Collection GET is allowed for any authenticated user. The list
		// handler filters to accessible IDs and returns 200 with an empty
		// items array when there are none. Requiring a RoleBinding here
		// 403s any caller without gateway:creator or a per-gateway binding
		// (for example a developer whose Keycloak roles grant neither), and
		// the web console shows "Couldn't load gateways".
		if method == http.MethodGet {
			return true
		}
		return hasPlatformAdmin(bindings) || len(bindings) > 0
	}

	if resource == "service_accounts" && gatewayID != "" {
		// Any gateway role can reach the service-accounts API. The handler applies
		// the finer owner/admin-all vs viewer-own visibility and role-cap rules
		// (admins are capped like owners -- GTW-ACC-11).
		for _, binding := range bindings {
			if binding.Scope == "gateway" && binding.GatewayID != nil && *binding.GatewayID == gatewayID &&
				(binding.RoleName == "gateway:owner" || binding.RoleName == "gateway:admin" || binding.RoleName == "gateway:viewer") {
				return true
			}
		}
		return false
	}

	if resource == "access" && gatewayID != "" {
		if method == http.MethodGet && resourceID == "" && hasDashboardViewer(bindings) {
			// dashboard:viewer may read any gateway's access grants for cost
			// billing-owner attribution (SEC-RBAC-37). The access service still
			// resolves its management tier from real bindings, so it reports no
			// management capability and every write is refused there.
			return true
		}
		return isAccessFacadeAuthorized(gatewayID, bindings)
	}

	if resource == "sandbox_events" && gatewayID != "" {
		return hasSandboxEventsAccess(gatewayID, bindings)
	}

	if resource == "effective_policies" && gatewayID != "" {
		return canReadEffectivePolicies(gatewayID, bindings)
	}

	if resource == "platform_service_accounts" {
		// Any provisioned caller reaches the handler, which decides per account:
		// create needs gateway:creator or platform:admin, and an account is
		// visible only to its owners, platform:admin, and the account itself
		// (PLAT-PSA-02, PLAT-PSA-06). Ownership is not a RoleBinding, so it
		// cannot be decided here.
		return true
	}

	if resource == "role_bindings" {
		return len(bindings) > 0
	}

	return hasGatewayCreator(bindings)
}

// CanDeleteGateway reports whether a caller holding bindings may DELETE the
// gateway. It is the single source of truth shared by the DELETE authorization
// middleware (isGatewayAuthorized) and the Gateway.can_delete capability the REST
// API advertises, so a client's delete affordance never diverges from the check
// the server actually enforces.
func CanDeleteGateway(bindings []BindingSummary, gatewayID string) bool {
	return isGatewayAuthorized(http.MethodDelete, gatewayID, bindings)
}

// CanReadEveryGateway reports whether the caller may read every gateway
// without a per-gateway binding: platform:admin, fleet:reader (SEC-RBAC-29),
// or dashboard:viewer (SEC-RBAC-37). It is the fleet-wide part of the GET rule
// in isGatewayAuthorized; the rest of that rule is a gateway:owner,
// gateway:admin, or gateway:viewer binding on the gateway. Views that report
// other gateways, such as the gateways of a platform service account
// (PLAT-PSA-19), apply the per-gateway part in SQL and this part here.
func CanReadEveryGateway(bindings []BindingSummary) bool {
	return hasPlatformAdmin(bindings) || hasFleetReader(bindings) || hasDashboardViewer(bindings)
}

// CanEditGateway reports whether a caller holding bindings may modify (PATCH) the
// gateway, e.g. rename it. Like CanDeleteGateway it mirrors the enforced check
// (isGatewayAuthorized) so the Gateway.can_edit capability the REST API advertises
// never diverges from authorization: gateway:owner and gateway:admin may edit;
// gateway:viewer and a platform:admin without a per-gateway binding may not.
func CanEditGateway(bindings []BindingSummary, gatewayID string) bool {
	return isGatewayAuthorized(http.MethodPatch, gatewayID, bindings)
}

// CanReadGateway reports whether a caller holding bindings may read (GET) the
// gateway. It mirrors the enforced GET check (isGatewayAuthorized) so a handler
// that denies a narrower action can tell a caller who may read the gateway
// (403) from one who may not (404, existence hidden), as SEC-RBAC-40 requires
// for the gateway services sub-routes.
func CanReadGateway(bindings []BindingSummary, gatewayID string) bool {
	return isGatewayAuthorized(http.MethodGet, gatewayID, bindings)
}

// isGatewayServicesRequest reports a request to a gateway's services
// sub-routes (/gateways/{id}/services, .../services/restart,
// .../services/cutover, and .../services/{service_id}).
func isGatewayServicesRequest(r *http.Request) bool {
	if route := mux.CurrentRoute(r); route != nil {
		if pathTemplate, err := route.GetPathTemplate(); err == nil && strings.Contains(pathTemplate, "/gateways/{id}/services") {
			return true
		}
	}
	const prefix = "/api/hypershell/v1/gateways/"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		return false
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, prefix), "/"), "/")
	return len(parts) >= 2 && parts[0] != "" && parts[1] == "services"
}

// isGatewaySingletonRequest reports a request to /gateways/{id} itself.
func isGatewaySingletonRequest(r *http.Request) bool {
	if route := mux.CurrentRoute(r); route != nil {
		if pathTemplate, err := route.GetPathTemplate(); err == nil {
			return strings.HasSuffix(pathTemplate, "/gateways/{id}")
		}
	}
	const prefix = "/api/hypershell/v1/gateways/"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		return false
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, prefix), "/")
	return rest != "" && !strings.Contains(rest, "/")
}

// maxPatchPeek bounds the request body read to classify a denied PATCH.
const maxPatchPeek = 1 << 20

// patchSetsServiceDiscovery reports whether a JSON PATCH body names
// service_discovery_enabled. It reads at most maxPatchPeek bytes and puts
// them back in front of the unread rest, so the body is unchanged for any
// later reader. An unreadable or non-object body reports false.
func patchSetsServiceDiscovery(r *http.Request) bool {
	if r.Body == nil || r.Body == http.NoBody {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, maxPatchPeek))
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(data), r.Body), r.Body}
	if err != nil {
		return false
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil {
		return false
	}
	// encoding/json matches struct fields case-insensitively, so any
	// casing of the key reaches the handler as the same field.
	for k := range fields {
		if strings.EqualFold(k, "service_discovery_enabled") {
			return true
		}
	}
	return false
}

func isGatewayAuthorized(method string, gatewayID string, bindings []BindingSummary) bool {
	if hasPlatformAdmin(bindings) && (method == http.MethodGet || method == http.MethodDelete) {
		return true
	}

	// fleet:reader grants read-only, fleet-wide gateway visibility (SEC-RBAC-29):
	// it may GET any gateway, but never modify or delete one. Deliberately scoped
	// to GET so it confers no write authority.
	if hasFleetReader(bindings) && method == http.MethodGet {
		return true
	}

	// dashboard:viewer reads any gateway for the operational dashboard
	// (SEC-RBAC-37); like fleet:reader it is scoped to GET.
	if hasDashboardViewer(bindings) && method == http.MethodGet {
		return true
	}

	for _, b := range bindings {
		if b.Scope != "gateway" || b.GatewayID == nil || *b.GatewayID != gatewayID {
			continue
		}
		switch b.RoleName {
		case "gateway:owner":
			return true
		case "gateway:admin":
			// Granted administrator: read and update, but never delete the
			// gateway (GTW-ACC-01). Delete requires gateway:owner.
			if method != http.MethodDelete {
				return true
			}
		case "gateway:viewer":
			if method == http.MethodGet {
				return true
			}
		}
	}
	return false
}

// isAccessFacadeAuthorized is the coarse gate for the gateway access facade
// (/gateways/{gateway_id}/access...). Any caller with a binding on the gateway
// (owner, admin, or viewer) or platform:admin passes; everyone else gets 404
// (existence is not disclosed, per rbac-enforcement.spec.md). The fine-grained
// rules -- owner/admin-only management, owner-tier gating, and last-owner
// protection -- are enforced in the access facade service (403/409), which can
// return descriptive messages the middleware cannot.
// hasSandboxEventsAccess deliberately omits platform:admin. This diagnostic
// facade is visible only through an explicit gateway binding, so it cannot leak
// a gateway's existence or sandbox failures to a platform-only administrator.
func hasSandboxEventsAccess(gatewayID string, bindings []BindingSummary) bool {
	for _, b := range bindings {
		if b.Scope == "gateway" && b.GatewayID != nil && *b.GatewayID == gatewayID {
			switch b.RoleName {
			case "gateway:owner", "gateway:admin", "gateway:viewer":
				return true
			}
		}
	}
	return false
}

func isAccessFacadeAuthorized(gatewayID string, bindings []BindingSummary) bool {
	if hasPlatformAdmin(bindings) {
		return true
	}
	for _, b := range bindings {
		if b.Scope == "gateway" && b.GatewayID != nil && *b.GatewayID == gatewayID {
			return true
		}
	}
	return false
}
