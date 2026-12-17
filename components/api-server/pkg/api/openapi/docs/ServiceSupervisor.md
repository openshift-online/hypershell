# ServiceSupervisor

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Sandbox** | **string** |  |
**Version** | **string** | Opaque identity of the observed supervisor (sandbox ID and pod UID). |
**RestartAllowed** | Pointer to **bool** | True only when the supervisor image is proven identical by digest (OSG-SVCX-17). | [optional]
**Reason** | Pointer to **string** | Stable reason code when restart is not allowed. | [optional]
**State** | Pointer to **string** |  | [optional]
**At** | Pointer to **int64** |  | [optional]

## Methods

### NewServiceSupervisor

`func NewServiceSupervisor(sandbox string, version string, ) *ServiceSupervisor`

NewServiceSupervisor instantiates a new ServiceSupervisor object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewServiceSupervisorWithDefaults

`func NewServiceSupervisorWithDefaults() *ServiceSupervisor`

NewServiceSupervisorWithDefaults instantiates a new ServiceSupervisor object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetSandbox

`func (o *ServiceSupervisor) GetSandbox() string`

GetSandbox returns the Sandbox field if non-nil, zero value otherwise.

### GetSandboxOk

`func (o *ServiceSupervisor) GetSandboxOk() (*string, bool)`

GetSandboxOk returns a tuple with the Sandbox field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSandbox

`func (o *ServiceSupervisor) SetSandbox(v string)`

SetSandbox sets Sandbox field to given value.


### GetVersion

`func (o *ServiceSupervisor) GetVersion() string`

GetVersion returns the Version field if non-nil, zero value otherwise.

### GetVersionOk

`func (o *ServiceSupervisor) GetVersionOk() (*string, bool)`

GetVersionOk returns a tuple with the Version field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetVersion

`func (o *ServiceSupervisor) SetVersion(v string)`

SetVersion sets Version field to given value.


### GetRestartAllowed

`func (o *ServiceSupervisor) GetRestartAllowed() bool`

GetRestartAllowed returns the RestartAllowed field if non-nil, zero value otherwise.

### GetRestartAllowedOk

`func (o *ServiceSupervisor) GetRestartAllowedOk() (*bool, bool)`

GetRestartAllowedOk returns a tuple with the RestartAllowed field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRestartAllowed

`func (o *ServiceSupervisor) SetRestartAllowed(v bool)`

SetRestartAllowed sets RestartAllowed field to given value.

### HasRestartAllowed

`func (o *ServiceSupervisor) HasRestartAllowed() bool`

HasRestartAllowed returns a boolean if a field has been set.

### GetReason

`func (o *ServiceSupervisor) GetReason() string`

GetReason returns the Reason field if non-nil, zero value otherwise.

### GetReasonOk

`func (o *ServiceSupervisor) GetReasonOk() (*string, bool)`

GetReasonOk returns a tuple with the Reason field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetReason

`func (o *ServiceSupervisor) SetReason(v string)`

SetReason sets Reason field to given value.

### HasReason

`func (o *ServiceSupervisor) HasReason() bool`

HasReason returns a boolean if a field has been set.

### GetState

`func (o *ServiceSupervisor) GetState() string`

GetState returns the State field if non-nil, zero value otherwise.

### GetStateOk

`func (o *ServiceSupervisor) GetStateOk() (*string, bool)`

GetStateOk returns a tuple with the State field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetState

`func (o *ServiceSupervisor) SetState(v string)`

SetState sets State field to given value.

### HasState

`func (o *ServiceSupervisor) HasState() bool`

HasState returns a boolean if a field has been set.

### GetAt

`func (o *ServiceSupervisor) GetAt() int64`

GetAt returns the At field if non-nil, zero value otherwise.

### GetAtOk

`func (o *ServiceSupervisor) GetAtOk() (*int64, bool)`

GetAtOk returns a tuple with the At field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetAt

`func (o *ServiceSupervisor) SetAt(v int64)`

SetAt sets At field to given value.

### HasAt

`func (o *ServiceSupervisor) HasAt() bool`

HasAt returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
