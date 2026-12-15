# CIProviderAllOfStatus

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**IdpAlias** | Pointer to **string** | The Keycloak IdP alias the control plane created or adopted | [optional]
**Conditions** | Pointer to [**[]CIProviderCondition**](CIProviderCondition.md) | Status conditions that the control plane writes, at most one of each type, for example BrokerOnlyExchange (PLAT-DATA-24, PLAT-CITR-21). Read-only; a condition holds no secret or token. | [optional]

## Methods

### NewCIProviderAllOfStatus

`func NewCIProviderAllOfStatus() *CIProviderAllOfStatus`

NewCIProviderAllOfStatus instantiates a new CIProviderAllOfStatus object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewCIProviderAllOfStatusWithDefaults

`func NewCIProviderAllOfStatusWithDefaults() *CIProviderAllOfStatus`

NewCIProviderAllOfStatusWithDefaults instantiates a new CIProviderAllOfStatus object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetIdpAlias

`func (o *CIProviderAllOfStatus) GetIdpAlias() string`

GetIdpAlias returns the IdpAlias field if non-nil, zero value otherwise.

### GetIdpAliasOk

`func (o *CIProviderAllOfStatus) GetIdpAliasOk() (*string, bool)`

GetIdpAliasOk returns a tuple with the IdpAlias field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetIdpAlias

`func (o *CIProviderAllOfStatus) SetIdpAlias(v string)`

SetIdpAlias sets IdpAlias field to given value.

### HasIdpAlias

`func (o *CIProviderAllOfStatus) HasIdpAlias() bool`

HasIdpAlias returns a boolean if a field has been set.

### GetConditions

`func (o *CIProviderAllOfStatus) GetConditions() []CIProviderCondition`

GetConditions returns the Conditions field if non-nil, zero value otherwise.

### GetConditionsOk

`func (o *CIProviderAllOfStatus) GetConditionsOk() (*[]CIProviderCondition, bool)`

GetConditionsOk returns a tuple with the Conditions field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetConditions

`func (o *CIProviderAllOfStatus) SetConditions(v []CIProviderCondition)`

SetConditions sets Conditions field to given value.

### HasConditions

`func (o *CIProviderAllOfStatus) HasConditions() bool`

HasConditions returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
