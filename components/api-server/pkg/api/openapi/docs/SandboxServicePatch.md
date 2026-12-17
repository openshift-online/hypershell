# SandboxServicePatch

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Version** | **string** |  |
**Access** | **string** |  |
**Confirm** | Pointer to **bool** | Required and true for public access. | [optional]

## Methods

### NewSandboxServicePatch

`func NewSandboxServicePatch(version string, access string, ) *SandboxServicePatch`

NewSandboxServicePatch instantiates a new SandboxServicePatch object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewSandboxServicePatchWithDefaults

`func NewSandboxServicePatchWithDefaults() *SandboxServicePatch`

NewSandboxServicePatchWithDefaults instantiates a new SandboxServicePatch object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetVersion

`func (o *SandboxServicePatch) GetVersion() string`

GetVersion returns the Version field if non-nil, zero value otherwise.

### GetVersionOk

`func (o *SandboxServicePatch) GetVersionOk() (*string, bool)`

GetVersionOk returns a tuple with the Version field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetVersion

`func (o *SandboxServicePatch) SetVersion(v string)`

SetVersion sets Version field to given value.


### GetAccess

`func (o *SandboxServicePatch) GetAccess() string`

GetAccess returns the Access field if non-nil, zero value otherwise.

### GetAccessOk

`func (o *SandboxServicePatch) GetAccessOk() (*string, bool)`

GetAccessOk returns a tuple with the Access field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetAccess

`func (o *SandboxServicePatch) SetAccess(v string)`

SetAccess sets Access field to given value.


### GetConfirm

`func (o *SandboxServicePatch) GetConfirm() bool`

GetConfirm returns the Confirm field if non-nil, zero value otherwise.

### GetConfirmOk

`func (o *SandboxServicePatch) GetConfirmOk() (*bool, bool)`

GetConfirmOk returns a tuple with the Confirm field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetConfirm

`func (o *SandboxServicePatch) SetConfirm(v bool)`

SetConfirm sets Confirm field to given value.

### HasConfirm

`func (o *SandboxServicePatch) HasConfirm() bool`

HasConfirm returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
