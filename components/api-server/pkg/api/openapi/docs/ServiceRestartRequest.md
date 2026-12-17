# ServiceRestartRequest

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Sandbox** | **string** |  |
**Version** | **string** |  |
**Confirm** | **bool** | Must be true after acknowledging sandbox downtime. |

## Methods

### NewServiceRestartRequest

`func NewServiceRestartRequest(sandbox string, version string, confirm bool, ) *ServiceRestartRequest`

NewServiceRestartRequest instantiates a new ServiceRestartRequest object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewServiceRestartRequestWithDefaults

`func NewServiceRestartRequestWithDefaults() *ServiceRestartRequest`

NewServiceRestartRequestWithDefaults instantiates a new ServiceRestartRequest object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetSandbox

`func (o *ServiceRestartRequest) GetSandbox() string`

GetSandbox returns the Sandbox field if non-nil, zero value otherwise.

### GetSandboxOk

`func (o *ServiceRestartRequest) GetSandboxOk() (*string, bool)`

GetSandboxOk returns a tuple with the Sandbox field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSandbox

`func (o *ServiceRestartRequest) SetSandbox(v string)`

SetSandbox sets Sandbox field to given value.


### GetVersion

`func (o *ServiceRestartRequest) GetVersion() string`

GetVersion returns the Version field if non-nil, zero value otherwise.

### GetVersionOk

`func (o *ServiceRestartRequest) GetVersionOk() (*string, bool)`

GetVersionOk returns a tuple with the Version field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetVersion

`func (o *ServiceRestartRequest) SetVersion(v string)`

SetVersion sets Version field to given value.


### GetConfirm

`func (o *ServiceRestartRequest) GetConfirm() bool`

GetConfirm returns the Confirm field if non-nil, zero value otherwise.

### GetConfirmOk

`func (o *ServiceRestartRequest) GetConfirmOk() (*bool, bool)`

GetConfirmOk returns a tuple with the Confirm field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetConfirm

`func (o *ServiceRestartRequest) SetConfirm(v bool)`

SetConfirm sets Confirm field to given value.



[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
