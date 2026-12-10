# PlatformServiceAccountPatchRequest

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Name** | Pointer to **string** |  | [optional]
**Description** | Pointer to **string** | An empty string clears the description | [optional]
**CostCenter** | Pointer to **string** | An empty string clears the cost center | [optional]

## Methods

### NewPlatformServiceAccountPatchRequest

`func NewPlatformServiceAccountPatchRequest() *PlatformServiceAccountPatchRequest`

NewPlatformServiceAccountPatchRequest instantiates a new PlatformServiceAccountPatchRequest object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewPlatformServiceAccountPatchRequestWithDefaults

`func NewPlatformServiceAccountPatchRequestWithDefaults() *PlatformServiceAccountPatchRequest`

NewPlatformServiceAccountPatchRequestWithDefaults instantiates a new PlatformServiceAccountPatchRequest object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetName

`func (o *PlatformServiceAccountPatchRequest) GetName() string`

GetName returns the Name field if non-nil, zero value otherwise.

### GetNameOk

`func (o *PlatformServiceAccountPatchRequest) GetNameOk() (*string, bool)`

GetNameOk returns a tuple with the Name field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetName

`func (o *PlatformServiceAccountPatchRequest) SetName(v string)`

SetName sets Name field to given value.

### HasName

`func (o *PlatformServiceAccountPatchRequest) HasName() bool`

HasName returns a boolean if a field has been set.

### GetDescription

`func (o *PlatformServiceAccountPatchRequest) GetDescription() string`

GetDescription returns the Description field if non-nil, zero value otherwise.

### GetDescriptionOk

`func (o *PlatformServiceAccountPatchRequest) GetDescriptionOk() (*string, bool)`

GetDescriptionOk returns a tuple with the Description field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetDescription

`func (o *PlatformServiceAccountPatchRequest) SetDescription(v string)`

SetDescription sets Description field to given value.

### HasDescription

`func (o *PlatformServiceAccountPatchRequest) HasDescription() bool`

HasDescription returns a boolean if a field has been set.

### GetCostCenter

`func (o *PlatformServiceAccountPatchRequest) GetCostCenter() string`

GetCostCenter returns the CostCenter field if non-nil, zero value otherwise.

### GetCostCenterOk

`func (o *PlatformServiceAccountPatchRequest) GetCostCenterOk() (*string, bool)`

GetCostCenterOk returns a tuple with the CostCenter field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCostCenter

`func (o *PlatformServiceAccountPatchRequest) SetCostCenter(v string)`

SetCostCenter sets CostCenter field to given value.

### HasCostCenter

`func (o *PlatformServiceAccountPatchRequest) HasCostCenter() bool`

HasCostCenter returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
