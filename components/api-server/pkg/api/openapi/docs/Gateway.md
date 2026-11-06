# Gateway

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Id** | Pointer to **string** |  | [optional]
**Kind** | Pointer to **string** |  | [optional]
**Href** | Pointer to **string** |  | [optional]
**CreatedAt** | Pointer to **time.Time** |  | [optional]
**UpdatedAt** | Pointer to **time.Time** |  | [optional]
**Name** | **string** |  |
**ClusterId** | **string** | Managed cluster this gateway is assigned to. Empty while a late-bound gateway (one created with a placement selector) is awaiting placement; the API server assigns it when a matching ManagedCluster is available. |
**Namespace** | **string** | API-assigned Kubernetes namespace derived from the Gateway identifier | [readonly]
**ExternalDns** | Pointer to **string** | Platform-managed; set by the control plane (PLAT-DATA-23) | [optional] [readonly]
**TlsMode** | Pointer to **string** | Platform-managed; set by the control plane (PLAT-DATA-23) | [optional] [readonly]
**ServiceType** | Pointer to **string** | Platform-managed; set by the control plane (PLAT-DATA-23) | [optional] [readonly]
**Status** | Pointer to **string** | Control-plane-observed operational status (PLAT-DATA-23) | [optional] [readonly]
**Phase** | Pointer to **string** | Control-plane-observed lifecycle phase (PLAT-DATA-23) | [optional] [readonly]
**Image** | Pointer to **string** | Container image for the gateway deployment; platform-managed, control-plane-only (PLAT-DATA-23) | [optional] [readonly]
**SupervisorImage** | Pointer to **string** | Container image for the supervisor sidecar; platform-managed, control-plane-only (PLAT-DATA-23) | [optional] [readonly]
**AdditionalCaBundle** | Pointer to **NullableString** | User-supplied PEM bundle of additional destination CA certificates for sandbox egress to private-PKI destinations; empty means default trust roots. User-writable on create and update (PLAT-DATA-23 allowlist exception) | [optional]
**ServerDnsNames** | Pointer to **[]string** | DNS names for TLS certificate SANs; platform-managed, control-plane-only (PLAT-DATA-23) | [optional] [readonly]
**RouteAddress** | Pointer to **string** | External route address populated by the control plane | [optional] [readonly]
**ConsoleAddress** | Pointer to **string** | Web console address populated by the control plane | [optional] [readonly]
**GatewayVersion** | Pointer to **string** | Runtime version from the last successful gateway health response | [optional] [readonly]
**DeployedBundle** | Pointer to **string** | Control-plane build (release bundle name, or controller image) that ran the last successful provisioning pass (PLAT-DATA-34) | [optional] [readonly]
**ServiceDiscoveryEnabled** | Pointer to **NullableBool** | Sandbox service exposure intent (OSG-SVCX-02). true on, false off, null when no choice was recorded (a gateway that predates the feature). Stored true when a managed gateway is created. Changed only through PATCH by an owner or administrator of a managed gateway (SEC-RBAC-40). | [optional] [readonly]
**ServiceExposureGeneration** | Pointer to **int64** | Advanced on each change of service_discovery_enabled. Separate from generation (PLAT-DATA-06.09). | [optional] [readonly]
**ObservedServiceExposureGeneration** | Pointer to **int64** | Control-plane latch for service_exposure_generation. A smaller value means the change is pending. | [optional] [readonly]
**ServiceExposureState** | Pointer to **string** | Control-plane-reported exposure state (OSG-SVCX-02). legacy_routing is transitional (OSG-SVXT-01): the gateway predates service exposure and still serves its services through gateway-mediated URLs until an explicit cutover. | [optional] [readonly]
**ServiceExposureReason** | Pointer to **string** | Stable reason code for service_exposure_state. Absent when no reason applies. | [optional] [readonly]
**GatewayServiceRouting** | Pointer to **NullableString** | Transitional routing record of a managed gateway (OSG-SVXT-01). legacy keeps the gateway&#39;s deployed gateway-mediated service routing until an explicit cutover or opt-out; disabled means that routing is off for the rest of the gateway&#39;s life; null while the control plane has not established the deployed value, and for gateways that are not managed. | [optional] [readonly]
**ServiceRoutingCutoverPhase** | Pointer to **string** | Phase of the explicit cutover from legacy routing (OSG-SVXT-02). Absent when no cutover was requested. | [optional] [readonly]
**ServiceRoutingCutoverReason** | Pointer to **string** | Stable reason code for a blocked or stalled cutover, with recovery text in the console and CLI. | [optional] [readonly]
**ServiceRoutingCutoverRequestedBy** | Pointer to **string** | User who requested the cutover. | [optional] [readonly]
**ServiceRoutingCutoverRequestedAt** | Pointer to **time.Time** | Time the cutover was requested. | [optional] [readonly]
**TargetBundle** | Pointer to **string** | Release bundle a platform administrator wants this gateway to run, \&quot;&lt;bundle&gt;[#&lt;token&gt;]\&quot;; the token only forces a reapply, and \&quot;current\&quot; means the controller&#39;s own bundle (PLAT-DATA-33). Set through GatewayPatchRequest by platform:admin only. | [optional] [readonly]
**Oidc** | Pointer to **string** | JSON-encoded OIDC authentication configuration (auto-populated by Keycloak provisioning) | [optional] [readonly]
**Route** | Pointer to **string** | JSON-encoded route configuration; platform-managed, control-plane-only (PLAT-DATA-23). The optional certificate sub-key (an empty object) marks a gateway opted in to dedicated per-gateway certificate provisioning; it is provision-time only and cannot be added, removed, or changed after creation. | [optional] [readonly]
**DedicatedRoute** | Pointer to **bool** | Whether the gateway requested the dedicated per-gateway route and wildcard certificate path at creation. | [optional] [readonly]
**CredentialDriver** | Pointer to **string** | JSON-encoded credential storage driver configuration; platform-managed, control-plane-only (PLAT-DATA-23) | [optional] [readonly]
**WorkspaceMode** | Pointer to **string** | How the OpenShell Kubernetes driver maps workspaces to namespaces. \&quot;shared\&quot; places all sandboxes in the gateway namespace; \&quot;managed\&quot; auto-creates per-workspace namespaces; \&quot;operator\&quot; uses pre-provisioned namespaces. Platform-managed (PLAT-DATA-23): the API server defaults it to \&quot;managed\&quot; at create, and no caller can set or change it. Always present on a stored gateway. | [optional] [readonly]
**ExposedServiceCount** | Pointer to **int32** | Unexpired public and protected services on this gateway at list time. Omitted without service management access or a fresh managed inventory. The gateway list orders by it with &#x60;orderBy&#x60; &#x60;exposed_service_count asc&#x60; or &#x60;exposed_service_count desc&#x60;. | [optional] [readonly]
**ActiveSandboxCount** | Pointer to **int32** | Number of active (Running or Pending) agent sandboxes observed in the gateway namespace by the control plane | [optional] [readonly]
**ProvisioningConditions** | Pointer to [**[]GatewayAllOfProvisioningConditions**](GatewayAllOfProvisioningConditions.md) | Ordered list of provisioning conditions describing sub-phase progress | [optional] [readonly]
**CreatedBy** | Pointer to **string** | Display name of the gateway creator, computed at read time from the oldest live gateway:owner binding (PLAT-DATA-36). The username for a human creator, or the current PlatformServiceAccount name when the creator is a platform service account. Absent when the gateway has no live owner. | [optional] [readonly]
**CreatedByServiceAccountId** | Pointer to **string** | ID of the PlatformServiceAccount when the creator is a platform service account (PLAT-DATA-36). Absent for a human creator or when there is no creator. | [optional] [readonly]
**Generation** | Pointer to **int64** | Monotonic desired-state revision, incremented by the API server on any desired-spec change | [optional] [readonly]
**ObservedGeneration** | Pointer to **int64** | Generation the control plane last successfully applied; converged when equal to generation | [optional] [readonly]
**RepositoryId** | Pointer to **string** | Repository that owns this gateway through the control-plane .hypershell import. Null for gateways created directly through the REST API or hsctl apply. Set server-side; read-only in the client contract. | [optional] [readonly]
**SourceCommitSha** | Pointer to **NullableString** | The 40-hex commit from which the declarative .hypershell import last created or changed this resource (PLAT-DATA-11, \&quot;Source commit\&quot;). Null for a resource created directly through the REST API or hsctl apply. Set server-side from the import metadata only; read-only in the client contract. | [optional] [readonly]
**SourcePath** | Pointer to **NullableString** | The path, relative to the repository root, of the file that declared this resource at source_commit_sha (PLAT-DATA-11, \&quot;Source path\&quot;). Empty for an imported resource that no file of the repository declares (a remote base or a generator), and null for a resource created directly through the REST API or hsctl apply. Set server-side only by an import write; read-only in the client contract. A REST value is ignored. | [optional] [readonly]
**CanManageServices** | Pointer to **bool** | Whether the caller is an owner or administrator of this gateway and can manage service exposure. | [optional] [readonly]
**CanDelete** | Pointer to **bool** | Whether the authenticated caller is authorized to delete this gateway (gateway owner or platform admin). Advertised so clients can disable a delete affordance the API would reject; the server remains authoritative. | [optional] [readonly]
**CanEdit** | Pointer to **bool** | Whether the authenticated caller is authorized to modify this gateway (PATCH, e.g. rename) -- gateway owner or admin. Advertised so clients can disable an edit affordance the API would reject; the server remains authoritative. | [optional] [readonly]

## Methods

### NewGateway

`func NewGateway(name string, clusterId string, namespace string, ) *Gateway`

NewGateway instantiates a new Gateway object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewGatewayWithDefaults

`func NewGatewayWithDefaults() *Gateway`

NewGatewayWithDefaults instantiates a new Gateway object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetId

`func (o *Gateway) GetId() string`

GetId returns the Id field if non-nil, zero value otherwise.

### GetIdOk

`func (o *Gateway) GetIdOk() (*string, bool)`

GetIdOk returns a tuple with the Id field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetId

`func (o *Gateway) SetId(v string)`

SetId sets Id field to given value.

### HasId

`func (o *Gateway) HasId() bool`

HasId returns a boolean if a field has been set.

### GetKind

`func (o *Gateway) GetKind() string`

GetKind returns the Kind field if non-nil, zero value otherwise.

### GetKindOk

`func (o *Gateway) GetKindOk() (*string, bool)`

GetKindOk returns a tuple with the Kind field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetKind

`func (o *Gateway) SetKind(v string)`

SetKind sets Kind field to given value.

### HasKind

`func (o *Gateway) HasKind() bool`

HasKind returns a boolean if a field has been set.

### GetHref

`func (o *Gateway) GetHref() string`

GetHref returns the Href field if non-nil, zero value otherwise.

### GetHrefOk

`func (o *Gateway) GetHrefOk() (*string, bool)`

GetHrefOk returns a tuple with the Href field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetHref

`func (o *Gateway) SetHref(v string)`

SetHref sets Href field to given value.

### HasHref

`func (o *Gateway) HasHref() bool`

HasHref returns a boolean if a field has been set.

### GetCreatedAt

`func (o *Gateway) GetCreatedAt() time.Time`

GetCreatedAt returns the CreatedAt field if non-nil, zero value otherwise.

### GetCreatedAtOk

`func (o *Gateway) GetCreatedAtOk() (*time.Time, bool)`

GetCreatedAtOk returns a tuple with the CreatedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCreatedAt

`func (o *Gateway) SetCreatedAt(v time.Time)`

SetCreatedAt sets CreatedAt field to given value.

### HasCreatedAt

`func (o *Gateway) HasCreatedAt() bool`

HasCreatedAt returns a boolean if a field has been set.

### GetUpdatedAt

`func (o *Gateway) GetUpdatedAt() time.Time`

GetUpdatedAt returns the UpdatedAt field if non-nil, zero value otherwise.

### GetUpdatedAtOk

`func (o *Gateway) GetUpdatedAtOk() (*time.Time, bool)`

GetUpdatedAtOk returns a tuple with the UpdatedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetUpdatedAt

`func (o *Gateway) SetUpdatedAt(v time.Time)`

SetUpdatedAt sets UpdatedAt field to given value.

### HasUpdatedAt

`func (o *Gateway) HasUpdatedAt() bool`

HasUpdatedAt returns a boolean if a field has been set.

### GetName

`func (o *Gateway) GetName() string`

GetName returns the Name field if non-nil, zero value otherwise.

### GetNameOk

`func (o *Gateway) GetNameOk() (*string, bool)`

GetNameOk returns a tuple with the Name field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetName

`func (o *Gateway) SetName(v string)`

SetName sets Name field to given value.


### GetClusterId

`func (o *Gateway) GetClusterId() string`

GetClusterId returns the ClusterId field if non-nil, zero value otherwise.

### GetClusterIdOk

`func (o *Gateway) GetClusterIdOk() (*string, bool)`

GetClusterIdOk returns a tuple with the ClusterId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetClusterId

`func (o *Gateway) SetClusterId(v string)`

SetClusterId sets ClusterId field to given value.


### GetNamespace

`func (o *Gateway) GetNamespace() string`

GetNamespace returns the Namespace field if non-nil, zero value otherwise.

### GetNamespaceOk

`func (o *Gateway) GetNamespaceOk() (*string, bool)`

GetNamespaceOk returns a tuple with the Namespace field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetNamespace

`func (o *Gateway) SetNamespace(v string)`

SetNamespace sets Namespace field to given value.


### GetExternalDns

`func (o *Gateway) GetExternalDns() string`

GetExternalDns returns the ExternalDns field if non-nil, zero value otherwise.

### GetExternalDnsOk

`func (o *Gateway) GetExternalDnsOk() (*string, bool)`

GetExternalDnsOk returns a tuple with the ExternalDns field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetExternalDns

`func (o *Gateway) SetExternalDns(v string)`

SetExternalDns sets ExternalDns field to given value.

### HasExternalDns

`func (o *Gateway) HasExternalDns() bool`

HasExternalDns returns a boolean if a field has been set.

### GetTlsMode

`func (o *Gateway) GetTlsMode() string`

GetTlsMode returns the TlsMode field if non-nil, zero value otherwise.

### GetTlsModeOk

`func (o *Gateway) GetTlsModeOk() (*string, bool)`

GetTlsModeOk returns a tuple with the TlsMode field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetTlsMode

`func (o *Gateway) SetTlsMode(v string)`

SetTlsMode sets TlsMode field to given value.

### HasTlsMode

`func (o *Gateway) HasTlsMode() bool`

HasTlsMode returns a boolean if a field has been set.

### GetServiceType

`func (o *Gateway) GetServiceType() string`

GetServiceType returns the ServiceType field if non-nil, zero value otherwise.

### GetServiceTypeOk

`func (o *Gateway) GetServiceTypeOk() (*string, bool)`

GetServiceTypeOk returns a tuple with the ServiceType field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetServiceType

`func (o *Gateway) SetServiceType(v string)`

SetServiceType sets ServiceType field to given value.

### HasServiceType

`func (o *Gateway) HasServiceType() bool`

HasServiceType returns a boolean if a field has been set.

### GetStatus

`func (o *Gateway) GetStatus() string`

GetStatus returns the Status field if non-nil, zero value otherwise.

### GetStatusOk

`func (o *Gateway) GetStatusOk() (*string, bool)`

GetStatusOk returns a tuple with the Status field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetStatus

`func (o *Gateway) SetStatus(v string)`

SetStatus sets Status field to given value.

### HasStatus

`func (o *Gateway) HasStatus() bool`

HasStatus returns a boolean if a field has been set.

### GetPhase

`func (o *Gateway) GetPhase() string`

GetPhase returns the Phase field if non-nil, zero value otherwise.

### GetPhaseOk

`func (o *Gateway) GetPhaseOk() (*string, bool)`

GetPhaseOk returns a tuple with the Phase field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetPhase

`func (o *Gateway) SetPhase(v string)`

SetPhase sets Phase field to given value.

### HasPhase

`func (o *Gateway) HasPhase() bool`

HasPhase returns a boolean if a field has been set.

### GetImage

`func (o *Gateway) GetImage() string`

GetImage returns the Image field if non-nil, zero value otherwise.

### GetImageOk

`func (o *Gateway) GetImageOk() (*string, bool)`

GetImageOk returns a tuple with the Image field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetImage

`func (o *Gateway) SetImage(v string)`

SetImage sets Image field to given value.

### HasImage

`func (o *Gateway) HasImage() bool`

HasImage returns a boolean if a field has been set.

### GetSupervisorImage

`func (o *Gateway) GetSupervisorImage() string`

GetSupervisorImage returns the SupervisorImage field if non-nil, zero value otherwise.

### GetSupervisorImageOk

`func (o *Gateway) GetSupervisorImageOk() (*string, bool)`

GetSupervisorImageOk returns a tuple with the SupervisorImage field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSupervisorImage

`func (o *Gateway) SetSupervisorImage(v string)`

SetSupervisorImage sets SupervisorImage field to given value.

### HasSupervisorImage

`func (o *Gateway) HasSupervisorImage() bool`

HasSupervisorImage returns a boolean if a field has been set.

### GetAdditionalCaBundle

`func (o *Gateway) GetAdditionalCaBundle() string`

GetAdditionalCaBundle returns the AdditionalCaBundle field if non-nil, zero value otherwise.

### GetAdditionalCaBundleOk

`func (o *Gateway) GetAdditionalCaBundleOk() (*string, bool)`

GetAdditionalCaBundleOk returns a tuple with the AdditionalCaBundle field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetAdditionalCaBundle

`func (o *Gateway) SetAdditionalCaBundle(v string)`

SetAdditionalCaBundle sets AdditionalCaBundle field to given value.

### HasAdditionalCaBundle

`func (o *Gateway) HasAdditionalCaBundle() bool`

HasAdditionalCaBundle returns a boolean if a field has been set.

### SetAdditionalCaBundleNil

`func (o *Gateway) SetAdditionalCaBundleNil(b bool)`

 SetAdditionalCaBundleNil sets the value for AdditionalCaBundle to be an explicit nil

### UnsetAdditionalCaBundle
`func (o *Gateway) UnsetAdditionalCaBundle()`

UnsetAdditionalCaBundle ensures that no value is present for AdditionalCaBundle, not even an explicit nil
### GetServerDnsNames

`func (o *Gateway) GetServerDnsNames() []string`

GetServerDnsNames returns the ServerDnsNames field if non-nil, zero value otherwise.

### GetServerDnsNamesOk

`func (o *Gateway) GetServerDnsNamesOk() (*[]string, bool)`

GetServerDnsNamesOk returns a tuple with the ServerDnsNames field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetServerDnsNames

`func (o *Gateway) SetServerDnsNames(v []string)`

SetServerDnsNames sets ServerDnsNames field to given value.

### HasServerDnsNames

`func (o *Gateway) HasServerDnsNames() bool`

HasServerDnsNames returns a boolean if a field has been set.

### GetRouteAddress

`func (o *Gateway) GetRouteAddress() string`

GetRouteAddress returns the RouteAddress field if non-nil, zero value otherwise.

### GetRouteAddressOk

`func (o *Gateway) GetRouteAddressOk() (*string, bool)`

GetRouteAddressOk returns a tuple with the RouteAddress field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRouteAddress

`func (o *Gateway) SetRouteAddress(v string)`

SetRouteAddress sets RouteAddress field to given value.

### HasRouteAddress

`func (o *Gateway) HasRouteAddress() bool`

HasRouteAddress returns a boolean if a field has been set.

### GetConsoleAddress

`func (o *Gateway) GetConsoleAddress() string`

GetConsoleAddress returns the ConsoleAddress field if non-nil, zero value otherwise.

### GetConsoleAddressOk

`func (o *Gateway) GetConsoleAddressOk() (*string, bool)`

GetConsoleAddressOk returns a tuple with the ConsoleAddress field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetConsoleAddress

`func (o *Gateway) SetConsoleAddress(v string)`

SetConsoleAddress sets ConsoleAddress field to given value.

### HasConsoleAddress

`func (o *Gateway) HasConsoleAddress() bool`

HasConsoleAddress returns a boolean if a field has been set.

### GetGatewayVersion

`func (o *Gateway) GetGatewayVersion() string`

GetGatewayVersion returns the GatewayVersion field if non-nil, zero value otherwise.

### GetGatewayVersionOk

`func (o *Gateway) GetGatewayVersionOk() (*string, bool)`

GetGatewayVersionOk returns a tuple with the GatewayVersion field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetGatewayVersion

`func (o *Gateway) SetGatewayVersion(v string)`

SetGatewayVersion sets GatewayVersion field to given value.

### HasGatewayVersion

`func (o *Gateway) HasGatewayVersion() bool`

HasGatewayVersion returns a boolean if a field has been set.

### GetDeployedBundle

`func (o *Gateway) GetDeployedBundle() string`

GetDeployedBundle returns the DeployedBundle field if non-nil, zero value otherwise.

### GetDeployedBundleOk

`func (o *Gateway) GetDeployedBundleOk() (*string, bool)`

GetDeployedBundleOk returns a tuple with the DeployedBundle field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetDeployedBundle

`func (o *Gateway) SetDeployedBundle(v string)`

SetDeployedBundle sets DeployedBundle field to given value.

### HasDeployedBundle

`func (o *Gateway) HasDeployedBundle() bool`

HasDeployedBundle returns a boolean if a field has been set.

### GetServiceDiscoveryEnabled

`func (o *Gateway) GetServiceDiscoveryEnabled() bool`

GetServiceDiscoveryEnabled returns the ServiceDiscoveryEnabled field if non-nil, zero value otherwise.

### GetServiceDiscoveryEnabledOk

`func (o *Gateway) GetServiceDiscoveryEnabledOk() (*bool, bool)`

GetServiceDiscoveryEnabledOk returns a tuple with the ServiceDiscoveryEnabled field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetServiceDiscoveryEnabled

`func (o *Gateway) SetServiceDiscoveryEnabled(v bool)`

SetServiceDiscoveryEnabled sets ServiceDiscoveryEnabled field to given value.

### HasServiceDiscoveryEnabled

`func (o *Gateway) HasServiceDiscoveryEnabled() bool`

HasServiceDiscoveryEnabled returns a boolean if a field has been set.

### SetServiceDiscoveryEnabledNil

`func (o *Gateway) SetServiceDiscoveryEnabledNil(b bool)`

 SetServiceDiscoveryEnabledNil sets the value for ServiceDiscoveryEnabled to be an explicit nil

### UnsetServiceDiscoveryEnabled
`func (o *Gateway) UnsetServiceDiscoveryEnabled()`

UnsetServiceDiscoveryEnabled ensures that no value is present for ServiceDiscoveryEnabled, not even an explicit nil
### GetServiceExposureGeneration

`func (o *Gateway) GetServiceExposureGeneration() int64`

GetServiceExposureGeneration returns the ServiceExposureGeneration field if non-nil, zero value otherwise.

### GetServiceExposureGenerationOk

`func (o *Gateway) GetServiceExposureGenerationOk() (*int64, bool)`

GetServiceExposureGenerationOk returns a tuple with the ServiceExposureGeneration field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetServiceExposureGeneration

`func (o *Gateway) SetServiceExposureGeneration(v int64)`

SetServiceExposureGeneration sets ServiceExposureGeneration field to given value.

### HasServiceExposureGeneration

`func (o *Gateway) HasServiceExposureGeneration() bool`

HasServiceExposureGeneration returns a boolean if a field has been set.

### GetObservedServiceExposureGeneration

`func (o *Gateway) GetObservedServiceExposureGeneration() int64`

GetObservedServiceExposureGeneration returns the ObservedServiceExposureGeneration field if non-nil, zero value otherwise.

### GetObservedServiceExposureGenerationOk

`func (o *Gateway) GetObservedServiceExposureGenerationOk() (*int64, bool)`

GetObservedServiceExposureGenerationOk returns a tuple with the ObservedServiceExposureGeneration field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetObservedServiceExposureGeneration

`func (o *Gateway) SetObservedServiceExposureGeneration(v int64)`

SetObservedServiceExposureGeneration sets ObservedServiceExposureGeneration field to given value.

### HasObservedServiceExposureGeneration

`func (o *Gateway) HasObservedServiceExposureGeneration() bool`

HasObservedServiceExposureGeneration returns a boolean if a field has been set.

### GetServiceExposureState

`func (o *Gateway) GetServiceExposureState() string`

GetServiceExposureState returns the ServiceExposureState field if non-nil, zero value otherwise.

### GetServiceExposureStateOk

`func (o *Gateway) GetServiceExposureStateOk() (*string, bool)`

GetServiceExposureStateOk returns a tuple with the ServiceExposureState field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetServiceExposureState

`func (o *Gateway) SetServiceExposureState(v string)`

SetServiceExposureState sets ServiceExposureState field to given value.

### HasServiceExposureState

`func (o *Gateway) HasServiceExposureState() bool`

HasServiceExposureState returns a boolean if a field has been set.

### GetServiceExposureReason

`func (o *Gateway) GetServiceExposureReason() string`

GetServiceExposureReason returns the ServiceExposureReason field if non-nil, zero value otherwise.

### GetServiceExposureReasonOk

`func (o *Gateway) GetServiceExposureReasonOk() (*string, bool)`

GetServiceExposureReasonOk returns a tuple with the ServiceExposureReason field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetServiceExposureReason

`func (o *Gateway) SetServiceExposureReason(v string)`

SetServiceExposureReason sets ServiceExposureReason field to given value.

### HasServiceExposureReason

`func (o *Gateway) HasServiceExposureReason() bool`

HasServiceExposureReason returns a boolean if a field has been set.

### GetGatewayServiceRouting

`func (o *Gateway) GetGatewayServiceRouting() string`

GetGatewayServiceRouting returns the GatewayServiceRouting field if non-nil, zero value otherwise.

### GetGatewayServiceRoutingOk

`func (o *Gateway) GetGatewayServiceRoutingOk() (*string, bool)`

GetGatewayServiceRoutingOk returns a tuple with the GatewayServiceRouting field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetGatewayServiceRouting

`func (o *Gateway) SetGatewayServiceRouting(v string)`

SetGatewayServiceRouting sets GatewayServiceRouting field to given value.

### HasGatewayServiceRouting

`func (o *Gateway) HasGatewayServiceRouting() bool`

HasGatewayServiceRouting returns a boolean if a field has been set.

### SetGatewayServiceRoutingNil

`func (o *Gateway) SetGatewayServiceRoutingNil(b bool)`

 SetGatewayServiceRoutingNil sets the value for GatewayServiceRouting to be an explicit nil

### UnsetGatewayServiceRouting
`func (o *Gateway) UnsetGatewayServiceRouting()`

UnsetGatewayServiceRouting ensures that no value is present for GatewayServiceRouting, not even an explicit nil
### GetServiceRoutingCutoverPhase

`func (o *Gateway) GetServiceRoutingCutoverPhase() string`

GetServiceRoutingCutoverPhase returns the ServiceRoutingCutoverPhase field if non-nil, zero value otherwise.

### GetServiceRoutingCutoverPhaseOk

`func (o *Gateway) GetServiceRoutingCutoverPhaseOk() (*string, bool)`

GetServiceRoutingCutoverPhaseOk returns a tuple with the ServiceRoutingCutoverPhase field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetServiceRoutingCutoverPhase

`func (o *Gateway) SetServiceRoutingCutoverPhase(v string)`

SetServiceRoutingCutoverPhase sets ServiceRoutingCutoverPhase field to given value.

### HasServiceRoutingCutoverPhase

`func (o *Gateway) HasServiceRoutingCutoverPhase() bool`

HasServiceRoutingCutoverPhase returns a boolean if a field has been set.

### GetServiceRoutingCutoverReason

`func (o *Gateway) GetServiceRoutingCutoverReason() string`

GetServiceRoutingCutoverReason returns the ServiceRoutingCutoverReason field if non-nil, zero value otherwise.

### GetServiceRoutingCutoverReasonOk

`func (o *Gateway) GetServiceRoutingCutoverReasonOk() (*string, bool)`

GetServiceRoutingCutoverReasonOk returns a tuple with the ServiceRoutingCutoverReason field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetServiceRoutingCutoverReason

`func (o *Gateway) SetServiceRoutingCutoverReason(v string)`

SetServiceRoutingCutoverReason sets ServiceRoutingCutoverReason field to given value.

### HasServiceRoutingCutoverReason

`func (o *Gateway) HasServiceRoutingCutoverReason() bool`

HasServiceRoutingCutoverReason returns a boolean if a field has been set.

### GetServiceRoutingCutoverRequestedBy

`func (o *Gateway) GetServiceRoutingCutoverRequestedBy() string`

GetServiceRoutingCutoverRequestedBy returns the ServiceRoutingCutoverRequestedBy field if non-nil, zero value otherwise.

### GetServiceRoutingCutoverRequestedByOk

`func (o *Gateway) GetServiceRoutingCutoverRequestedByOk() (*string, bool)`

GetServiceRoutingCutoverRequestedByOk returns a tuple with the ServiceRoutingCutoverRequestedBy field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetServiceRoutingCutoverRequestedBy

`func (o *Gateway) SetServiceRoutingCutoverRequestedBy(v string)`

SetServiceRoutingCutoverRequestedBy sets ServiceRoutingCutoverRequestedBy field to given value.

### HasServiceRoutingCutoverRequestedBy

`func (o *Gateway) HasServiceRoutingCutoverRequestedBy() bool`

HasServiceRoutingCutoverRequestedBy returns a boolean if a field has been set.

### GetServiceRoutingCutoverRequestedAt

`func (o *Gateway) GetServiceRoutingCutoverRequestedAt() time.Time`

GetServiceRoutingCutoverRequestedAt returns the ServiceRoutingCutoverRequestedAt field if non-nil, zero value otherwise.

### GetServiceRoutingCutoverRequestedAtOk

`func (o *Gateway) GetServiceRoutingCutoverRequestedAtOk() (*time.Time, bool)`

GetServiceRoutingCutoverRequestedAtOk returns a tuple with the ServiceRoutingCutoverRequestedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetServiceRoutingCutoverRequestedAt

`func (o *Gateway) SetServiceRoutingCutoverRequestedAt(v time.Time)`

SetServiceRoutingCutoverRequestedAt sets ServiceRoutingCutoverRequestedAt field to given value.

### HasServiceRoutingCutoverRequestedAt

`func (o *Gateway) HasServiceRoutingCutoverRequestedAt() bool`

HasServiceRoutingCutoverRequestedAt returns a boolean if a field has been set.

### GetTargetBundle

`func (o *Gateway) GetTargetBundle() string`

GetTargetBundle returns the TargetBundle field if non-nil, zero value otherwise.

### GetTargetBundleOk

`func (o *Gateway) GetTargetBundleOk() (*string, bool)`

GetTargetBundleOk returns a tuple with the TargetBundle field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetTargetBundle

`func (o *Gateway) SetTargetBundle(v string)`

SetTargetBundle sets TargetBundle field to given value.

### HasTargetBundle

`func (o *Gateway) HasTargetBundle() bool`

HasTargetBundle returns a boolean if a field has been set.

### GetOidc

`func (o *Gateway) GetOidc() string`

GetOidc returns the Oidc field if non-nil, zero value otherwise.

### GetOidcOk

`func (o *Gateway) GetOidcOk() (*string, bool)`

GetOidcOk returns a tuple with the Oidc field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetOidc

`func (o *Gateway) SetOidc(v string)`

SetOidc sets Oidc field to given value.

### HasOidc

`func (o *Gateway) HasOidc() bool`

HasOidc returns a boolean if a field has been set.

### GetRoute

`func (o *Gateway) GetRoute() string`

GetRoute returns the Route field if non-nil, zero value otherwise.

### GetRouteOk

`func (o *Gateway) GetRouteOk() (*string, bool)`

GetRouteOk returns a tuple with the Route field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRoute

`func (o *Gateway) SetRoute(v string)`

SetRoute sets Route field to given value.

### HasRoute

`func (o *Gateway) HasRoute() bool`

HasRoute returns a boolean if a field has been set.

### GetDedicatedRoute

`func (o *Gateway) GetDedicatedRoute() bool`

GetDedicatedRoute returns the DedicatedRoute field if non-nil, zero value otherwise.

### GetDedicatedRouteOk

`func (o *Gateway) GetDedicatedRouteOk() (*bool, bool)`

GetDedicatedRouteOk returns a tuple with the DedicatedRoute field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetDedicatedRoute

`func (o *Gateway) SetDedicatedRoute(v bool)`

SetDedicatedRoute sets DedicatedRoute field to given value.

### HasDedicatedRoute

`func (o *Gateway) HasDedicatedRoute() bool`

HasDedicatedRoute returns a boolean if a field has been set.

### GetCredentialDriver

`func (o *Gateway) GetCredentialDriver() string`

GetCredentialDriver returns the CredentialDriver field if non-nil, zero value otherwise.

### GetCredentialDriverOk

`func (o *Gateway) GetCredentialDriverOk() (*string, bool)`

GetCredentialDriverOk returns a tuple with the CredentialDriver field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCredentialDriver

`func (o *Gateway) SetCredentialDriver(v string)`

SetCredentialDriver sets CredentialDriver field to given value.

### HasCredentialDriver

`func (o *Gateway) HasCredentialDriver() bool`

HasCredentialDriver returns a boolean if a field has been set.

### GetWorkspaceMode

`func (o *Gateway) GetWorkspaceMode() string`

GetWorkspaceMode returns the WorkspaceMode field if non-nil, zero value otherwise.

### GetWorkspaceModeOk

`func (o *Gateway) GetWorkspaceModeOk() (*string, bool)`

GetWorkspaceModeOk returns a tuple with the WorkspaceMode field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetWorkspaceMode

`func (o *Gateway) SetWorkspaceMode(v string)`

SetWorkspaceMode sets WorkspaceMode field to given value.

### HasWorkspaceMode

`func (o *Gateway) HasWorkspaceMode() bool`

HasWorkspaceMode returns a boolean if a field has been set.

### GetExposedServiceCount

`func (o *Gateway) GetExposedServiceCount() int32`

GetExposedServiceCount returns the ExposedServiceCount field if non-nil, zero value otherwise.

### GetExposedServiceCountOk

`func (o *Gateway) GetExposedServiceCountOk() (*int32, bool)`

GetExposedServiceCountOk returns a tuple with the ExposedServiceCount field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetExposedServiceCount

`func (o *Gateway) SetExposedServiceCount(v int32)`

SetExposedServiceCount sets ExposedServiceCount field to given value.

### HasExposedServiceCount

`func (o *Gateway) HasExposedServiceCount() bool`

HasExposedServiceCount returns a boolean if a field has been set.

### GetActiveSandboxCount

`func (o *Gateway) GetActiveSandboxCount() int32`

GetActiveSandboxCount returns the ActiveSandboxCount field if non-nil, zero value otherwise.

### GetActiveSandboxCountOk

`func (o *Gateway) GetActiveSandboxCountOk() (*int32, bool)`

GetActiveSandboxCountOk returns a tuple with the ActiveSandboxCount field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetActiveSandboxCount

`func (o *Gateway) SetActiveSandboxCount(v int32)`

SetActiveSandboxCount sets ActiveSandboxCount field to given value.

### HasActiveSandboxCount

`func (o *Gateway) HasActiveSandboxCount() bool`

HasActiveSandboxCount returns a boolean if a field has been set.

### GetProvisioningConditions

`func (o *Gateway) GetProvisioningConditions() []GatewayAllOfProvisioningConditions`

GetProvisioningConditions returns the ProvisioningConditions field if non-nil, zero value otherwise.

### GetProvisioningConditionsOk

`func (o *Gateway) GetProvisioningConditionsOk() (*[]GatewayAllOfProvisioningConditions, bool)`

GetProvisioningConditionsOk returns a tuple with the ProvisioningConditions field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetProvisioningConditions

`func (o *Gateway) SetProvisioningConditions(v []GatewayAllOfProvisioningConditions)`

SetProvisioningConditions sets ProvisioningConditions field to given value.

### HasProvisioningConditions

`func (o *Gateway) HasProvisioningConditions() bool`

HasProvisioningConditions returns a boolean if a field has been set.

### GetCreatedBy

`func (o *Gateway) GetCreatedBy() string`

GetCreatedBy returns the CreatedBy field if non-nil, zero value otherwise.

### GetCreatedByOk

`func (o *Gateway) GetCreatedByOk() (*string, bool)`

GetCreatedByOk returns a tuple with the CreatedBy field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCreatedBy

`func (o *Gateway) SetCreatedBy(v string)`

SetCreatedBy sets CreatedBy field to given value.

### HasCreatedBy

`func (o *Gateway) HasCreatedBy() bool`

HasCreatedBy returns a boolean if a field has been set.

### GetCreatedByServiceAccountId

`func (o *Gateway) GetCreatedByServiceAccountId() string`

GetCreatedByServiceAccountId returns the CreatedByServiceAccountId field if non-nil, zero value otherwise.

### GetCreatedByServiceAccountIdOk

`func (o *Gateway) GetCreatedByServiceAccountIdOk() (*string, bool)`

GetCreatedByServiceAccountIdOk returns a tuple with the CreatedByServiceAccountId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCreatedByServiceAccountId

`func (o *Gateway) SetCreatedByServiceAccountId(v string)`

SetCreatedByServiceAccountId sets CreatedByServiceAccountId field to given value.

### HasCreatedByServiceAccountId

`func (o *Gateway) HasCreatedByServiceAccountId() bool`

HasCreatedByServiceAccountId returns a boolean if a field has been set.

### GetGeneration

`func (o *Gateway) GetGeneration() int64`

GetGeneration returns the Generation field if non-nil, zero value otherwise.

### GetGenerationOk

`func (o *Gateway) GetGenerationOk() (*int64, bool)`

GetGenerationOk returns a tuple with the Generation field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetGeneration

`func (o *Gateway) SetGeneration(v int64)`

SetGeneration sets Generation field to given value.

### HasGeneration

`func (o *Gateway) HasGeneration() bool`

HasGeneration returns a boolean if a field has been set.

### GetObservedGeneration

`func (o *Gateway) GetObservedGeneration() int64`

GetObservedGeneration returns the ObservedGeneration field if non-nil, zero value otherwise.

### GetObservedGenerationOk

`func (o *Gateway) GetObservedGenerationOk() (*int64, bool)`

GetObservedGenerationOk returns a tuple with the ObservedGeneration field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetObservedGeneration

`func (o *Gateway) SetObservedGeneration(v int64)`

SetObservedGeneration sets ObservedGeneration field to given value.

### HasObservedGeneration

`func (o *Gateway) HasObservedGeneration() bool`

HasObservedGeneration returns a boolean if a field has been set.

### GetRepositoryId

`func (o *Gateway) GetRepositoryId() string`

GetRepositoryId returns the RepositoryId field if non-nil, zero value otherwise.

### GetRepositoryIdOk

`func (o *Gateway) GetRepositoryIdOk() (*string, bool)`

GetRepositoryIdOk returns a tuple with the RepositoryId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRepositoryId

`func (o *Gateway) SetRepositoryId(v string)`

SetRepositoryId sets RepositoryId field to given value.

### HasRepositoryId

`func (o *Gateway) HasRepositoryId() bool`

HasRepositoryId returns a boolean if a field has been set.

### GetSourceCommitSha

`func (o *Gateway) GetSourceCommitSha() string`

GetSourceCommitSha returns the SourceCommitSha field if non-nil, zero value otherwise.

### GetSourceCommitShaOk

`func (o *Gateway) GetSourceCommitShaOk() (*string, bool)`

GetSourceCommitShaOk returns a tuple with the SourceCommitSha field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSourceCommitSha

`func (o *Gateway) SetSourceCommitSha(v string)`

SetSourceCommitSha sets SourceCommitSha field to given value.

### HasSourceCommitSha

`func (o *Gateway) HasSourceCommitSha() bool`

HasSourceCommitSha returns a boolean if a field has been set.

### SetSourceCommitShaNil

`func (o *Gateway) SetSourceCommitShaNil(b bool)`

 SetSourceCommitShaNil sets the value for SourceCommitSha to be an explicit nil

### UnsetSourceCommitSha
`func (o *Gateway) UnsetSourceCommitSha()`

UnsetSourceCommitSha ensures that no value is present for SourceCommitSha, not even an explicit nil
### GetSourcePath

`func (o *Gateway) GetSourcePath() string`

GetSourcePath returns the SourcePath field if non-nil, zero value otherwise.

### GetSourcePathOk

`func (o *Gateway) GetSourcePathOk() (*string, bool)`

GetSourcePathOk returns a tuple with the SourcePath field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSourcePath

`func (o *Gateway) SetSourcePath(v string)`

SetSourcePath sets SourcePath field to given value.

### HasSourcePath

`func (o *Gateway) HasSourcePath() bool`

HasSourcePath returns a boolean if a field has been set.

### SetSourcePathNil

`func (o *Gateway) SetSourcePathNil(b bool)`

 SetSourcePathNil sets the value for SourcePath to be an explicit nil

### UnsetSourcePath
`func (o *Gateway) UnsetSourcePath()`

UnsetSourcePath ensures that no value is present for SourcePath, not even an explicit nil
### GetCanManageServices

`func (o *Gateway) GetCanManageServices() bool`

GetCanManageServices returns the CanManageServices field if non-nil, zero value otherwise.

### GetCanManageServicesOk

`func (o *Gateway) GetCanManageServicesOk() (*bool, bool)`

GetCanManageServicesOk returns a tuple with the CanManageServices field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCanManageServices

`func (o *Gateway) SetCanManageServices(v bool)`

SetCanManageServices sets CanManageServices field to given value.

### HasCanManageServices

`func (o *Gateway) HasCanManageServices() bool`

HasCanManageServices returns a boolean if a field has been set.

### GetCanDelete

`func (o *Gateway) GetCanDelete() bool`

GetCanDelete returns the CanDelete field if non-nil, zero value otherwise.

### GetCanDeleteOk

`func (o *Gateway) GetCanDeleteOk() (*bool, bool)`

GetCanDeleteOk returns a tuple with the CanDelete field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCanDelete

`func (o *Gateway) SetCanDelete(v bool)`

SetCanDelete sets CanDelete field to given value.

### HasCanDelete

`func (o *Gateway) HasCanDelete() bool`

HasCanDelete returns a boolean if a field has been set.

### GetCanEdit

`func (o *Gateway) GetCanEdit() bool`

GetCanEdit returns the CanEdit field if non-nil, zero value otherwise.

### GetCanEditOk

`func (o *Gateway) GetCanEditOk() (*bool, bool)`

GetCanEditOk returns a tuple with the CanEdit field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCanEdit

`func (o *Gateway) SetCanEdit(v bool)`

SetCanEdit sets CanEdit field to given value.

### HasCanEdit

`func (o *Gateway) HasCanEdit() bool`

HasCanEdit returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
