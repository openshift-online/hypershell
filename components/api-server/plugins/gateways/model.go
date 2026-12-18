package gateways

import (
	"encoding/hex"
	"fmt"
	"time"

	hypershellapi "github.com/openshift-online/hypershell/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/segmentio/ksuid"
	"gorm.io/gorm"
)

const gatewayNamespacePrefix = "openshell-"

type Gateway struct {
	api.Meta
	hypershellapi.TraceMeta
	Name      string `json:"name"`
	ClusterId string `json:"cluster_id"`
	Namespace string `json:"namespace"`
	// Placement is the persisted capability-label placement selector for a
	// late-bound gateway, stored as a JSON-encoded GatewayPlacementIntent
	// ({"selector":[...]}). NULL for a gateway pinned with
	// an explicit ClusterId. The API server resolves it to a concrete ClusterId at
	// create time and re-evaluates it for late binding. See data-model.spec.md,
	// "Requirement: Gateway Placement and Late Binding".
	Placement       *string `json:"placement" gorm:"type:jsonb"`
	ExternalDns     *string `json:"external_dns"`
	TlsMode         *string `json:"tls_mode"`
	ServiceType     *string `json:"service_type"`
	Status          *string `json:"status"`
	Phase           *string `json:"phase"`
	Image           *string `json:"image"`
	SupervisorImage *string `json:"supervisor_image"`
	ServerDnsNames  *string `json:"server_dns_names" gorm:"type:jsonb"`
	RouteAddress    *string `json:"route_address"`
	ConsoleAddress  *string `json:"console_address"`
	GatewayVersion  *string `json:"gateway_version"`
	Oidc            *string `json:"oidc" gorm:"type:jsonb"`
	Route           *string `json:"route" gorm:"type:jsonb"`
	// DedicatedRoute records a create-time request for the dedicated per-gateway
	// route and wildcard certificate path. User-writable at create only, and only
	// for a caller holding the gateway:dedicated-route-creator entitlement
	// (PLAT-DATA-23); the API server translates it into the platform-managed
	// route.certificate opt-in the control plane keys on. NULL on gateways created
	// without the request, which means "not requested" (same as false).
	DedicatedRoute   *bool   `json:"dedicated_route"`
	CredentialDriver *string `json:"credential_driver" gorm:"type:jsonb"`
	// WorkspaceMode selects how the OpenShell Kubernetes driver maps workspaces
	// to namespaces (shared/managed/operator). Platform-managed (PLAT-DATA-23):
	// the API server defaults it to "managed" at create; no caller can set or
	// change it (the service funnel enforces the vocabulary and immutability).
	// The column is NOT NULL; gateways that predate it were backfilled to the
	// "shared" mode they already ran in (openshell-gateway.spec.md, "OSG-CORE-18
	// -- Gateway Workspace Mode").
	WorkspaceMode *string `json:"workspace_mode"`
	// AdditionalCABundle is the user-supplied PEM bundle of additional destination
	// CA certificates for sandbox egress to private-PKI destinations. Empty means
	// default trust roots only. USER-WRITABLE (create and update) per the
	// PLAT-DATA-23 allowlist: it is user-authored trust material, not platform
	// provisioning config. See openshell-gateway-additional-ca.spec.md.
	AdditionalCABundle     *string `json:"additional_ca_bundle"`
	ActiveSandboxCount     *int    `json:"active_sandbox_count"`
	ProvisioningConditions *string `json:"provisioning_conditions" gorm:"type:jsonb"`
	Generation             int64   `json:"generation" gorm:"not null;default:1"`
	ObservedGeneration     int64   `json:"observed_generation" gorm:"not null;default:0"`
	// RepositoryId is the control-plane import ownership mark: the Repository that
	// owns this gateway through the declarative .hypershell import. NULL for gateways
	// created directly through the REST API or hsctl apply. Read-only in the client
	// contract; set server-side from the import binding, never from a client body.
	RepositoryId *string `json:"repository_id"`
	// SourceCommitSha is the 40-hex commit from which the declarative .hypershell
	// import last created or changed this resource (PLAT-DATA-11, "Source commit").
	// It is read-only: set server-side only from the import metadata
	// (x-hypershell-import-commit-sha), never from a client body, and nil for a
	// resource created directly through the REST API or hsctl apply. Server-owned in
	// the field policy; a change of it alone never advances generation.
	SourceCommitSha *string `json:"source_commit_sha"`
	// SourcePath is the repository-relative path of the file that declared this
	// resource at SourceCommitSha (PLAT-DATA-11, "Source path"). It is read-only:
	// set server-side only from the source_path of an import write, never from a
	// client body; empty when no file of the repository declared it, and nil for a
	// resource created directly through the REST API or hsctl apply.
	SourcePath *string `json:"source_path"`
	// TargetBundle is the release bundle a platform administrator wants this
	// gateway to run, "<bundle>[#<token>]" (data-model.spec.md PLAT-DATA-33).
	// Desired state, writable by platform:admin only; the control plane applies
	// it only when the bundle (without the token) is its own.
	TargetBundle *string `json:"target_bundle"`
	// ServiceDiscoveryEnabled is the owner's service exposure choice
	// (OSG-SVCX-02): true, false, or nil when no choice was recorded. Only a
	// gateway owner or administrator changes it through REST; it never
	// advances generation.
	ServiceDiscoveryEnabled *bool `json:"service_discovery_enabled"`
	// ServiceExposureGeneration advances on each exposure setting change;
	// the control plane acknowledges it through
	// ObservedServiceExposureGeneration under the observed_generation latch
	// rules (OSG-SVCX-02).
	ServiceExposureGeneration         int64 `json:"service_exposure_generation" gorm:"not null;default:0"`
	ObservedServiceExposureGeneration int64 `json:"observed_service_exposure_generation" gorm:"not null;default:0"`
	// ServiceExposureState and ServiceExposureReason are control-plane-owned
	// observations written only by SyncServices. nil means not_evaluated.
	ServiceExposureState  *string `json:"service_exposure_state"`
	ServiceExposureReason *string `json:"service_exposure_reason"`
	// DeployedBundle names the control-plane build that ran the last successful
	// provisioning pass (PLAT-DATA-34). Control-plane-observed; never advances
	// generation.
	DeployedBundle *string `json:"deployed_bundle"`
	// GatewayServiceRouting is the transitional routing record of a managed
	// gateway (OSG-SVXT-01): "legacy", "disabled", or nil while the control
	// plane has not established the deployed value (and for every other
	// workspace mode). Read-only for every caller; it changes only through
	// changeServiceRouting along the one-way transitions.
	GatewayServiceRouting *string `json:"gateway_service_routing"`
	// The explicit cutover (OSG-SVXT-02): phase, stable reason code, and who
	// requested it when. Written only by the cutover request, the
	// ReportServiceRouting path and the opt-out.
	ServiceRoutingCutoverPhase       *string    `json:"service_routing_cutover_phase"`
	ServiceRoutingCutoverReason      *string    `json:"service_routing_cutover_reason"`
	ServiceRoutingCutoverRequestedBy *string    `json:"service_routing_cutover_requested_by"`
	ServiceRoutingCutoverRequestedAt *time.Time `json:"service_routing_cutover_requested_at"`
}

type GatewayList []*Gateway
type GatewayIndex map[string]*Gateway

func (l GatewayList) Index() GatewayIndex {
	index := GatewayIndex{}
	for _, o := range l {
		index[o.ID] = o
	}
	return index
}

func (d *Gateway) BeforeCreate(tx *gorm.DB) error {
	d.ID = api.NewID()

	id, err := ksuid.Parse(d.ID)
	if err != nil {
		return fmt.Errorf("parse generated gateway ID: %w", err)
	}
	d.Namespace = gatewayNamespacePrefix + hex.EncodeToString(id.Payload()[:8])
	d.Generation = 1
	d.ObservedGeneration = 0
	return nil
}
