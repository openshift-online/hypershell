# PolicyImpactGateway

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**GatewayId** | Pointer to **string** |  | [optional]
**GatewayName** | Pointer to **string** | Joined on the server; omitted when the caller may not read the gateway (SEC-RBAC-30) | [optional]
**WouldReject24h** | Pointer to **int32** |  | [optional]
**Condition** | Pointer to **string** | The most severe condition across the policies in scope | [optional]
**Message** | Pointer to **string** | The Unsupported message, when there is one | [optional]

## Methods

### NewPolicyImpactGateway

`func NewPolicyImpactGateway() *PolicyImpactGateway`

NewPolicyImpactGateway instantiates a new PolicyImpactGateway object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewPolicyImpactGatewayWithDefaults

`func NewPolicyImpactGatewayWithDefaults() *PolicyImpactGateway`

NewPolicyImpactGatewayWithDefaults instantiates a new PolicyImpactGateway object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetGatewayId

`func (o *PolicyImpactGateway) GetGatewayId() string`

GetGatewayId returns the GatewayId field if non-nil, zero value otherwise.

### GetGatewayIdOk

`func (o *PolicyImpactGateway) GetGatewayIdOk() (*string, bool)`

GetGatewayIdOk returns a tuple with the GatewayId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetGatewayId

`func (o *PolicyImpactGateway) SetGatewayId(v string)`

SetGatewayId sets GatewayId field to given value.

### HasGatewayId

`func (o *PolicyImpactGateway) HasGatewayId() bool`

HasGatewayId returns a boolean if a field has been set.

### GetGatewayName

`func (o *PolicyImpactGateway) GetGatewayName() string`

GetGatewayName returns the GatewayName field if non-nil, zero value otherwise.

### GetGatewayNameOk

`func (o *PolicyImpactGateway) GetGatewayNameOk() (*string, bool)`

GetGatewayNameOk returns a tuple with the GatewayName field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetGatewayName

`func (o *PolicyImpactGateway) SetGatewayName(v string)`

SetGatewayName sets GatewayName field to given value.

### HasGatewayName

`func (o *PolicyImpactGateway) HasGatewayName() bool`

HasGatewayName returns a boolean if a field has been set.

### GetWouldReject24h

`func (o *PolicyImpactGateway) GetWouldReject24h() int32`

GetWouldReject24h returns the WouldReject24h field if non-nil, zero value otherwise.

### GetWouldReject24hOk

`func (o *PolicyImpactGateway) GetWouldReject24hOk() (*int32, bool)`

GetWouldReject24hOk returns a tuple with the WouldReject24h field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetWouldReject24h

`func (o *PolicyImpactGateway) SetWouldReject24h(v int32)`

SetWouldReject24h sets WouldReject24h field to given value.

### HasWouldReject24h

`func (o *PolicyImpactGateway) HasWouldReject24h() bool`

HasWouldReject24h returns a boolean if a field has been set.

### GetCondition

`func (o *PolicyImpactGateway) GetCondition() string`

GetCondition returns the Condition field if non-nil, zero value otherwise.

### GetConditionOk

`func (o *PolicyImpactGateway) GetConditionOk() (*string, bool)`

GetConditionOk returns a tuple with the Condition field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCondition

`func (o *PolicyImpactGateway) SetCondition(v string)`

SetCondition sets Condition field to given value.

### HasCondition

`func (o *PolicyImpactGateway) HasCondition() bool`

HasCondition returns a boolean if a field has been set.

### GetMessage

`func (o *PolicyImpactGateway) GetMessage() string`

GetMessage returns the Message field if non-nil, zero value otherwise.

### GetMessageOk

`func (o *PolicyImpactGateway) GetMessageOk() (*string, bool)`

GetMessageOk returns a tuple with the Message field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetMessage

`func (o *PolicyImpactGateway) SetMessage(v string)`

SetMessage sets Message field to given value.

### HasMessage

`func (o *PolicyImpactGateway) HasMessage() bool`

HasMessage returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
