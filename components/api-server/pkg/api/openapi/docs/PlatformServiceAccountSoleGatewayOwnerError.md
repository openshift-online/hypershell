# PlatformServiceAccountSoleGatewayOwnerError

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Code** | **string** |  |
**Reason** | **string** |  |
**GatewayIds** | Pointer to **[]string** | IDs of the solely owned gateways that the caller can access, sorted by ID. Always present when code is service_account_sole_gateway_owner. | [optional]
**HiddenCount** | Pointer to **int64** | Number of solely owned gateways that the caller cannot access. Always present when code is service_account_sole_gateway_owner. | [optional]

## Methods

### NewPlatformServiceAccountSoleGatewayOwnerError

`func NewPlatformServiceAccountSoleGatewayOwnerError(code string, reason string, ) *PlatformServiceAccountSoleGatewayOwnerError`

NewPlatformServiceAccountSoleGatewayOwnerError instantiates a new PlatformServiceAccountSoleGatewayOwnerError object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewPlatformServiceAccountSoleGatewayOwnerErrorWithDefaults

`func NewPlatformServiceAccountSoleGatewayOwnerErrorWithDefaults() *PlatformServiceAccountSoleGatewayOwnerError`

NewPlatformServiceAccountSoleGatewayOwnerErrorWithDefaults instantiates a new PlatformServiceAccountSoleGatewayOwnerError object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetCode

`func (o *PlatformServiceAccountSoleGatewayOwnerError) GetCode() string`

GetCode returns the Code field if non-nil, zero value otherwise.

### GetCodeOk

`func (o *PlatformServiceAccountSoleGatewayOwnerError) GetCodeOk() (*string, bool)`

GetCodeOk returns a tuple with the Code field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCode

`func (o *PlatformServiceAccountSoleGatewayOwnerError) SetCode(v string)`

SetCode sets Code field to given value.


### GetReason

`func (o *PlatformServiceAccountSoleGatewayOwnerError) GetReason() string`

GetReason returns the Reason field if non-nil, zero value otherwise.

### GetReasonOk

`func (o *PlatformServiceAccountSoleGatewayOwnerError) GetReasonOk() (*string, bool)`

GetReasonOk returns a tuple with the Reason field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetReason

`func (o *PlatformServiceAccountSoleGatewayOwnerError) SetReason(v string)`

SetReason sets Reason field to given value.


### GetGatewayIds

`func (o *PlatformServiceAccountSoleGatewayOwnerError) GetGatewayIds() []string`

GetGatewayIds returns the GatewayIds field if non-nil, zero value otherwise.

### GetGatewayIdsOk

`func (o *PlatformServiceAccountSoleGatewayOwnerError) GetGatewayIdsOk() (*[]string, bool)`

GetGatewayIdsOk returns a tuple with the GatewayIds field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetGatewayIds

`func (o *PlatformServiceAccountSoleGatewayOwnerError) SetGatewayIds(v []string)`

SetGatewayIds sets GatewayIds field to given value.

### HasGatewayIds

`func (o *PlatformServiceAccountSoleGatewayOwnerError) HasGatewayIds() bool`

HasGatewayIds returns a boolean if a field has been set.

### GetHiddenCount

`func (o *PlatformServiceAccountSoleGatewayOwnerError) GetHiddenCount() int64`

GetHiddenCount returns the HiddenCount field if non-nil, zero value otherwise.

### GetHiddenCountOk

`func (o *PlatformServiceAccountSoleGatewayOwnerError) GetHiddenCountOk() (*int64, bool)`

GetHiddenCountOk returns a tuple with the HiddenCount field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetHiddenCount

`func (o *PlatformServiceAccountSoleGatewayOwnerError) SetHiddenCount(v int64)`

SetHiddenCount sets HiddenCount field to given value.

### HasHiddenCount

`func (o *PlatformServiceAccountSoleGatewayOwnerError) HasHiddenCount() bool`

HasHiddenCount returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
