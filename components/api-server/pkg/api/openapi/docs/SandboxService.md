# SandboxService

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Id** | **string** | Stable service identifier (gateway, workspace, sandbox and service name) |
**GatewayId** | **string** |  |
**Gateway** | **string** | Gateway name |
**Host** | **string** | HTTPS host OpenShell returned for the service |
**Workspace** | **string** |  |
**Sandbox** | **string** |  |
**Name** | **string** |  |
**Protocol** | **string** | Application protocol OpenShell reports for the service, for example http |
**Version** | **string** | Opaque installation and route version; send it back on a policy change |
**Access** | **string** | Desired access policy. authenticated means sign-in required. |
**ExpiresUnix** | **int64** | Route lease expiry reported by OpenShell |
**Applied** | **bool** | Whether the control plane has applied the desired access policy |
**LegacyUrl** | Pointer to **string** | Gateway-mediated URL the gateway serves for this service now. Present only while the gateway&#39;s routing record is legacy (OSG-SVXT-02). It stops working at cutover. | [optional]

## Methods

### NewSandboxService

`func NewSandboxService(id string, gatewayId string, gateway string, host string, workspace string, sandbox string, name string, protocol string, version string, access string, expiresUnix int64, applied bool, ) *SandboxService`

NewSandboxService instantiates a new SandboxService object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewSandboxServiceWithDefaults

`func NewSandboxServiceWithDefaults() *SandboxService`

NewSandboxServiceWithDefaults instantiates a new SandboxService object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetId

`func (o *SandboxService) GetId() string`

GetId returns the Id field if non-nil, zero value otherwise.

### GetIdOk

`func (o *SandboxService) GetIdOk() (*string, bool)`

GetIdOk returns a tuple with the Id field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetId

`func (o *SandboxService) SetId(v string)`

SetId sets Id field to given value.


### GetGatewayId

`func (o *SandboxService) GetGatewayId() string`

GetGatewayId returns the GatewayId field if non-nil, zero value otherwise.

### GetGatewayIdOk

`func (o *SandboxService) GetGatewayIdOk() (*string, bool)`

GetGatewayIdOk returns a tuple with the GatewayId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetGatewayId

`func (o *SandboxService) SetGatewayId(v string)`

SetGatewayId sets GatewayId field to given value.


### GetGateway

`func (o *SandboxService) GetGateway() string`

GetGateway returns the Gateway field if non-nil, zero value otherwise.

### GetGatewayOk

`func (o *SandboxService) GetGatewayOk() (*string, bool)`

GetGatewayOk returns a tuple with the Gateway field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetGateway

`func (o *SandboxService) SetGateway(v string)`

SetGateway sets Gateway field to given value.


### GetHost

`func (o *SandboxService) GetHost() string`

GetHost returns the Host field if non-nil, zero value otherwise.

### GetHostOk

`func (o *SandboxService) GetHostOk() (*string, bool)`

GetHostOk returns a tuple with the Host field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetHost

`func (o *SandboxService) SetHost(v string)`

SetHost sets Host field to given value.


### GetWorkspace

`func (o *SandboxService) GetWorkspace() string`

GetWorkspace returns the Workspace field if non-nil, zero value otherwise.

### GetWorkspaceOk

`func (o *SandboxService) GetWorkspaceOk() (*string, bool)`

GetWorkspaceOk returns a tuple with the Workspace field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetWorkspace

`func (o *SandboxService) SetWorkspace(v string)`

SetWorkspace sets Workspace field to given value.


### GetSandbox

`func (o *SandboxService) GetSandbox() string`

GetSandbox returns the Sandbox field if non-nil, zero value otherwise.

### GetSandboxOk

`func (o *SandboxService) GetSandboxOk() (*string, bool)`

GetSandboxOk returns a tuple with the Sandbox field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSandbox

`func (o *SandboxService) SetSandbox(v string)`

SetSandbox sets Sandbox field to given value.


### GetName

`func (o *SandboxService) GetName() string`

GetName returns the Name field if non-nil, zero value otherwise.

### GetNameOk

`func (o *SandboxService) GetNameOk() (*string, bool)`

GetNameOk returns a tuple with the Name field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetName

`func (o *SandboxService) SetName(v string)`

SetName sets Name field to given value.


### GetProtocol

`func (o *SandboxService) GetProtocol() string`

GetProtocol returns the Protocol field if non-nil, zero value otherwise.

### GetProtocolOk

`func (o *SandboxService) GetProtocolOk() (*string, bool)`

GetProtocolOk returns a tuple with the Protocol field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetProtocol

`func (o *SandboxService) SetProtocol(v string)`

SetProtocol sets Protocol field to given value.


### GetVersion

`func (o *SandboxService) GetVersion() string`

GetVersion returns the Version field if non-nil, zero value otherwise.

### GetVersionOk

`func (o *SandboxService) GetVersionOk() (*string, bool)`

GetVersionOk returns a tuple with the Version field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetVersion

`func (o *SandboxService) SetVersion(v string)`

SetVersion sets Version field to given value.


### GetAccess

`func (o *SandboxService) GetAccess() string`

GetAccess returns the Access field if non-nil, zero value otherwise.

### GetAccessOk

`func (o *SandboxService) GetAccessOk() (*string, bool)`

GetAccessOk returns a tuple with the Access field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetAccess

`func (o *SandboxService) SetAccess(v string)`

SetAccess sets Access field to given value.


### GetExpiresUnix

`func (o *SandboxService) GetExpiresUnix() int64`

GetExpiresUnix returns the ExpiresUnix field if non-nil, zero value otherwise.

### GetExpiresUnixOk

`func (o *SandboxService) GetExpiresUnixOk() (*int64, bool)`

GetExpiresUnixOk returns a tuple with the ExpiresUnix field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetExpiresUnix

`func (o *SandboxService) SetExpiresUnix(v int64)`

SetExpiresUnix sets ExpiresUnix field to given value.


### GetApplied

`func (o *SandboxService) GetApplied() bool`

GetApplied returns the Applied field if non-nil, zero value otherwise.

### GetAppliedOk

`func (o *SandboxService) GetAppliedOk() (*bool, bool)`

GetAppliedOk returns a tuple with the Applied field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetApplied

`func (o *SandboxService) SetApplied(v bool)`

SetApplied sets Applied field to given value.


### GetLegacyUrl

`func (o *SandboxService) GetLegacyUrl() string`

GetLegacyUrl returns the LegacyUrl field if non-nil, zero value otherwise.

### GetLegacyUrlOk

`func (o *SandboxService) GetLegacyUrlOk() (*string, bool)`

GetLegacyUrlOk returns a tuple with the LegacyUrl field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetLegacyUrl

`func (o *SandboxService) SetLegacyUrl(v string)`

SetLegacyUrl sets LegacyUrl field to given value.

### HasLegacyUrl

`func (o *SandboxService) HasLegacyUrl() bool`

HasLegacyUrl returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
