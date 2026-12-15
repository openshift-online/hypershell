# SandboxServiceInventory

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**MissingListeners** | Pointer to [**[]ServiceSupervisor**](ServiceSupervisor.md) |  | [optional]
**Restart** | Pointer to [**ServiceSupervisor**](ServiceSupervisor.md) |  | [optional]
**ExposureEnabled** | Pointer to **bool** | Desired exposure setting for a scoped inventory, including while discovery is unavailable. | [optional]
**State** | **string** |  |
**Items** | [**[]SandboxService**](SandboxService.md) |  |

## Methods

### NewSandboxServiceInventory

`func NewSandboxServiceInventory(state string, items []SandboxService, ) *SandboxServiceInventory`

NewSandboxServiceInventory instantiates a new SandboxServiceInventory object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewSandboxServiceInventoryWithDefaults

`func NewSandboxServiceInventoryWithDefaults() *SandboxServiceInventory`

NewSandboxServiceInventoryWithDefaults instantiates a new SandboxServiceInventory object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetMissingListeners

`func (o *SandboxServiceInventory) GetMissingListeners() []ServiceSupervisor`

GetMissingListeners returns the MissingListeners field if non-nil, zero value otherwise.

### GetMissingListenersOk

`func (o *SandboxServiceInventory) GetMissingListenersOk() (*[]ServiceSupervisor, bool)`

GetMissingListenersOk returns a tuple with the MissingListeners field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetMissingListeners

`func (o *SandboxServiceInventory) SetMissingListeners(v []ServiceSupervisor)`

SetMissingListeners sets MissingListeners field to given value.

### HasMissingListeners

`func (o *SandboxServiceInventory) HasMissingListeners() bool`

HasMissingListeners returns a boolean if a field has been set.

### GetRestart

`func (o *SandboxServiceInventory) GetRestart() ServiceSupervisor`

GetRestart returns the Restart field if non-nil, zero value otherwise.

### GetRestartOk

`func (o *SandboxServiceInventory) GetRestartOk() (*ServiceSupervisor, bool)`

GetRestartOk returns a tuple with the Restart field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRestart

`func (o *SandboxServiceInventory) SetRestart(v ServiceSupervisor)`

SetRestart sets Restart field to given value.

### HasRestart

`func (o *SandboxServiceInventory) HasRestart() bool`

HasRestart returns a boolean if a field has been set.

### GetExposureEnabled

`func (o *SandboxServiceInventory) GetExposureEnabled() bool`

GetExposureEnabled returns the ExposureEnabled field if non-nil, zero value otherwise.

### GetExposureEnabledOk

`func (o *SandboxServiceInventory) GetExposureEnabledOk() (*bool, bool)`

GetExposureEnabledOk returns a tuple with the ExposureEnabled field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetExposureEnabled

`func (o *SandboxServiceInventory) SetExposureEnabled(v bool)`

SetExposureEnabled sets ExposureEnabled field to given value.

### HasExposureEnabled

`func (o *SandboxServiceInventory) HasExposureEnabled() bool`

HasExposureEnabled returns a boolean if a field has been set.

### GetState

`func (o *SandboxServiceInventory) GetState() string`

GetState returns the State field if non-nil, zero value otherwise.

### GetStateOk

`func (o *SandboxServiceInventory) GetStateOk() (*string, bool)`

GetStateOk returns a tuple with the State field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetState

`func (o *SandboxServiceInventory) SetState(v string)`

SetState sets State field to given value.


### GetItems

`func (o *SandboxServiceInventory) GetItems() []SandboxService`

GetItems returns the Items field if non-nil, zero value otherwise.

### GetItemsOk

`func (o *SandboxServiceInventory) GetItemsOk() (*[]SandboxService, bool)`

GetItemsOk returns a tuple with the Items field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetItems

`func (o *SandboxServiceInventory) SetItems(v []SandboxService)`

SetItems sets Items field to given value.



[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
