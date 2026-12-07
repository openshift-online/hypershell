# PolicyEnforcementImpact

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Kind** | Pointer to **string** |  | [optional]
**Gateways** | Pointer to **int32** |  | [optional]
**AffectedGateways** | Pointer to **int32** |  | [optional]
**PendingGateways** | Pointer to **int32** |  | [optional]
**UnsupportedGateways** | Pointer to **int32** |  | [optional]
**WouldReject24h** | Pointer to **int32** |  | [optional]
**WouldAddDefaults24h** | Pointer to **int32** |  | [optional]
**TopGateways** | Pointer to [**[]PolicyImpactGateway**](PolicyImpactGateway.md) |  | [optional]

## Methods

### NewPolicyEnforcementImpact

`func NewPolicyEnforcementImpact() *PolicyEnforcementImpact`

NewPolicyEnforcementImpact instantiates a new PolicyEnforcementImpact object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewPolicyEnforcementImpactWithDefaults

`func NewPolicyEnforcementImpactWithDefaults() *PolicyEnforcementImpact`

NewPolicyEnforcementImpactWithDefaults instantiates a new PolicyEnforcementImpact object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetKind

`func (o *PolicyEnforcementImpact) GetKind() string`

GetKind returns the Kind field if non-nil, zero value otherwise.

### GetKindOk

`func (o *PolicyEnforcementImpact) GetKindOk() (*string, bool)`

GetKindOk returns a tuple with the Kind field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetKind

`func (o *PolicyEnforcementImpact) SetKind(v string)`

SetKind sets Kind field to given value.

### HasKind

`func (o *PolicyEnforcementImpact) HasKind() bool`

HasKind returns a boolean if a field has been set.

### GetGateways

`func (o *PolicyEnforcementImpact) GetGateways() int32`

GetGateways returns the Gateways field if non-nil, zero value otherwise.

### GetGatewaysOk

`func (o *PolicyEnforcementImpact) GetGatewaysOk() (*int32, bool)`

GetGatewaysOk returns a tuple with the Gateways field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetGateways

`func (o *PolicyEnforcementImpact) SetGateways(v int32)`

SetGateways sets Gateways field to given value.

### HasGateways

`func (o *PolicyEnforcementImpact) HasGateways() bool`

HasGateways returns a boolean if a field has been set.

### GetAffectedGateways

`func (o *PolicyEnforcementImpact) GetAffectedGateways() int32`

GetAffectedGateways returns the AffectedGateways field if non-nil, zero value otherwise.

### GetAffectedGatewaysOk

`func (o *PolicyEnforcementImpact) GetAffectedGatewaysOk() (*int32, bool)`

GetAffectedGatewaysOk returns a tuple with the AffectedGateways field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetAffectedGateways

`func (o *PolicyEnforcementImpact) SetAffectedGateways(v int32)`

SetAffectedGateways sets AffectedGateways field to given value.

### HasAffectedGateways

`func (o *PolicyEnforcementImpact) HasAffectedGateways() bool`

HasAffectedGateways returns a boolean if a field has been set.

### GetPendingGateways

`func (o *PolicyEnforcementImpact) GetPendingGateways() int32`

GetPendingGateways returns the PendingGateways field if non-nil, zero value otherwise.

### GetPendingGatewaysOk

`func (o *PolicyEnforcementImpact) GetPendingGatewaysOk() (*int32, bool)`

GetPendingGatewaysOk returns a tuple with the PendingGateways field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetPendingGateways

`func (o *PolicyEnforcementImpact) SetPendingGateways(v int32)`

SetPendingGateways sets PendingGateways field to given value.

### HasPendingGateways

`func (o *PolicyEnforcementImpact) HasPendingGateways() bool`

HasPendingGateways returns a boolean if a field has been set.

### GetUnsupportedGateways

`func (o *PolicyEnforcementImpact) GetUnsupportedGateways() int32`

GetUnsupportedGateways returns the UnsupportedGateways field if non-nil, zero value otherwise.

### GetUnsupportedGatewaysOk

`func (o *PolicyEnforcementImpact) GetUnsupportedGatewaysOk() (*int32, bool)`

GetUnsupportedGatewaysOk returns a tuple with the UnsupportedGateways field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetUnsupportedGateways

`func (o *PolicyEnforcementImpact) SetUnsupportedGateways(v int32)`

SetUnsupportedGateways sets UnsupportedGateways field to given value.

### HasUnsupportedGateways

`func (o *PolicyEnforcementImpact) HasUnsupportedGateways() bool`

HasUnsupportedGateways returns a boolean if a field has been set.

### GetWouldReject24h

`func (o *PolicyEnforcementImpact) GetWouldReject24h() int32`

GetWouldReject24h returns the WouldReject24h field if non-nil, zero value otherwise.

### GetWouldReject24hOk

`func (o *PolicyEnforcementImpact) GetWouldReject24hOk() (*int32, bool)`

GetWouldReject24hOk returns a tuple with the WouldReject24h field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetWouldReject24h

`func (o *PolicyEnforcementImpact) SetWouldReject24h(v int32)`

SetWouldReject24h sets WouldReject24h field to given value.

### HasWouldReject24h

`func (o *PolicyEnforcementImpact) HasWouldReject24h() bool`

HasWouldReject24h returns a boolean if a field has been set.

### GetWouldAddDefaults24h

`func (o *PolicyEnforcementImpact) GetWouldAddDefaults24h() int32`

GetWouldAddDefaults24h returns the WouldAddDefaults24h field if non-nil, zero value otherwise.

### GetWouldAddDefaults24hOk

`func (o *PolicyEnforcementImpact) GetWouldAddDefaults24hOk() (*int32, bool)`

GetWouldAddDefaults24hOk returns a tuple with the WouldAddDefaults24h field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetWouldAddDefaults24h

`func (o *PolicyEnforcementImpact) SetWouldAddDefaults24h(v int32)`

SetWouldAddDefaults24h sets WouldAddDefaults24h field to given value.

### HasWouldAddDefaults24h

`func (o *PolicyEnforcementImpact) HasWouldAddDefaults24h() bool`

HasWouldAddDefaults24h returns a boolean if a field has been set.

### GetTopGateways

`func (o *PolicyEnforcementImpact) GetTopGateways() []PolicyImpactGateway`

GetTopGateways returns the TopGateways field if non-nil, zero value otherwise.

### GetTopGatewaysOk

`func (o *PolicyEnforcementImpact) GetTopGatewaysOk() (*[]PolicyImpactGateway, bool)`

GetTopGatewaysOk returns a tuple with the TopGateways field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetTopGateways

`func (o *PolicyEnforcementImpact) SetTopGateways(v []PolicyImpactGateway)`

SetTopGateways sets TopGateways field to given value.

### HasTopGateways

`func (o *PolicyEnforcementImpact) HasTopGateways() bool`

HasTopGateways returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
