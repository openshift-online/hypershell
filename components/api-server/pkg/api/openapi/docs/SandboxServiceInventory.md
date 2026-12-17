# SandboxServiceInventory

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**ExposureEnabled** | Pointer to **NullableBool** | Desired exposure setting as stored. null when no choice was recorded. | [optional]
**State** | **string** |  |
**Reason** | Pointer to **string** | Stable reason code for state. | [optional]
**Pending** | **bool** | True while observed_service_exposure_generation is behind service_exposure_generation. |
**MissingListeners** | Pointer to [**[]ServiceSupervisor**](ServiceSupervisor.md) | Sandboxes whose ready supervisor lacks the application listener, at most the first 100 by name (OSG-SVCX-17). | [optional]
**MissingListenersTotal** | Pointer to **int64** | Number of sandboxes whose supervisor lacks the listener. Present only when missing_listeners lists the first 100 of more. | [optional]
**Restart** | Pointer to [**ServiceSupervisor**](ServiceSupervisor.md) |  | [optional]
**Cutover** | Pointer to [**ServiceRoutingCutoverReview**](ServiceRoutingCutoverReview.md) |  | [optional]
**Page** | **int32** |  |
**Size** | **int32** |  |
**Total** | **int32** |  |
**Items** | [**[]SandboxService**](SandboxService.md) |  |

## Methods

### NewSandboxServiceInventory

`func NewSandboxServiceInventory(state string, pending bool, page int32, size int32, total int32, items []SandboxService, ) *SandboxServiceInventory`

NewSandboxServiceInventory instantiates a new SandboxServiceInventory object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewSandboxServiceInventoryWithDefaults

`func NewSandboxServiceInventoryWithDefaults() *SandboxServiceInventory`

NewSandboxServiceInventoryWithDefaults instantiates a new SandboxServiceInventory object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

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

### SetExposureEnabledNil

`func (o *SandboxServiceInventory) SetExposureEnabledNil(b bool)`

 SetExposureEnabledNil sets the value for ExposureEnabled to be an explicit nil

### UnsetExposureEnabled
`func (o *SandboxServiceInventory) UnsetExposureEnabled()`

UnsetExposureEnabled ensures that no value is present for ExposureEnabled, not even an explicit nil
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


### GetReason

`func (o *SandboxServiceInventory) GetReason() string`

GetReason returns the Reason field if non-nil, zero value otherwise.

### GetReasonOk

`func (o *SandboxServiceInventory) GetReasonOk() (*string, bool)`

GetReasonOk returns a tuple with the Reason field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetReason

`func (o *SandboxServiceInventory) SetReason(v string)`

SetReason sets Reason field to given value.

### HasReason

`func (o *SandboxServiceInventory) HasReason() bool`

HasReason returns a boolean if a field has been set.

### GetPending

`func (o *SandboxServiceInventory) GetPending() bool`

GetPending returns the Pending field if non-nil, zero value otherwise.

### GetPendingOk

`func (o *SandboxServiceInventory) GetPendingOk() (*bool, bool)`

GetPendingOk returns a tuple with the Pending field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetPending

`func (o *SandboxServiceInventory) SetPending(v bool)`

SetPending sets Pending field to given value.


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

### GetMissingListenersTotal

`func (o *SandboxServiceInventory) GetMissingListenersTotal() int64`

GetMissingListenersTotal returns the MissingListenersTotal field if non-nil, zero value otherwise.

### GetMissingListenersTotalOk

`func (o *SandboxServiceInventory) GetMissingListenersTotalOk() (*int64, bool)`

GetMissingListenersTotalOk returns a tuple with the MissingListenersTotal field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetMissingListenersTotal

`func (o *SandboxServiceInventory) SetMissingListenersTotal(v int64)`

SetMissingListenersTotal sets MissingListenersTotal field to given value.

### HasMissingListenersTotal

`func (o *SandboxServiceInventory) HasMissingListenersTotal() bool`

HasMissingListenersTotal returns a boolean if a field has been set.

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

### GetCutover

`func (o *SandboxServiceInventory) GetCutover() ServiceRoutingCutoverReview`

GetCutover returns the Cutover field if non-nil, zero value otherwise.

### GetCutoverOk

`func (o *SandboxServiceInventory) GetCutoverOk() (*ServiceRoutingCutoverReview, bool)`

GetCutoverOk returns a tuple with the Cutover field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCutover

`func (o *SandboxServiceInventory) SetCutover(v ServiceRoutingCutoverReview)`

SetCutover sets Cutover field to given value.

### HasCutover

`func (o *SandboxServiceInventory) HasCutover() bool`

HasCutover returns a boolean if a field has been set.

### GetPage

`func (o *SandboxServiceInventory) GetPage() int32`

GetPage returns the Page field if non-nil, zero value otherwise.

### GetPageOk

`func (o *SandboxServiceInventory) GetPageOk() (*int32, bool)`

GetPageOk returns a tuple with the Page field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetPage

`func (o *SandboxServiceInventory) SetPage(v int32)`

SetPage sets Page field to given value.


### GetSize

`func (o *SandboxServiceInventory) GetSize() int32`

GetSize returns the Size field if non-nil, zero value otherwise.

### GetSizeOk

`func (o *SandboxServiceInventory) GetSizeOk() (*int32, bool)`

GetSizeOk returns a tuple with the Size field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSize

`func (o *SandboxServiceInventory) SetSize(v int32)`

SetSize sets Size field to given value.


### GetTotal

`func (o *SandboxServiceInventory) GetTotal() int32`

GetTotal returns the Total field if non-nil, zero value otherwise.

### GetTotalOk

`func (o *SandboxServiceInventory) GetTotalOk() (*int32, bool)`

GetTotalOk returns a tuple with the Total field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetTotal

`func (o *SandboxServiceInventory) SetTotal(v int32)`

SetTotal sets Total field to given value.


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
