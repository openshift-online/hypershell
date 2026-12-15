# CITrustOptions

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**GatewayId** | **string** |  |
**CanManage** | **bool** | True when the caller passes the SEC-RBAC-22 write check for this gateway |
**AllowedRoles** | **[]string** | Roles a CITrust the caller creates on this gateway may grant; empty when can_manage is false |
**BrokerAvailable** | **bool** | False when the CI token broker is not configured on this instance (PLAT-CITR-19) |
**Providers** | [**[]CITrustOptionsProvider**](CITrustOptionsProvider.md) | Non-deleted CIProviders ordered by name, at most 100 |
**ProvidersTotal** | **int32** | The number of non-deleted CIProvider records |

## Methods

### NewCITrustOptions

`func NewCITrustOptions(gatewayId string, canManage bool, allowedRoles []string, brokerAvailable bool, providers []CITrustOptionsProvider, providersTotal int32, ) *CITrustOptions`

NewCITrustOptions instantiates a new CITrustOptions object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewCITrustOptionsWithDefaults

`func NewCITrustOptionsWithDefaults() *CITrustOptions`

NewCITrustOptionsWithDefaults instantiates a new CITrustOptions object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetGatewayId

`func (o *CITrustOptions) GetGatewayId() string`

GetGatewayId returns the GatewayId field if non-nil, zero value otherwise.

### GetGatewayIdOk

`func (o *CITrustOptions) GetGatewayIdOk() (*string, bool)`

GetGatewayIdOk returns a tuple with the GatewayId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetGatewayId

`func (o *CITrustOptions) SetGatewayId(v string)`

SetGatewayId sets GatewayId field to given value.


### GetCanManage

`func (o *CITrustOptions) GetCanManage() bool`

GetCanManage returns the CanManage field if non-nil, zero value otherwise.

### GetCanManageOk

`func (o *CITrustOptions) GetCanManageOk() (*bool, bool)`

GetCanManageOk returns a tuple with the CanManage field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCanManage

`func (o *CITrustOptions) SetCanManage(v bool)`

SetCanManage sets CanManage field to given value.


### GetAllowedRoles

`func (o *CITrustOptions) GetAllowedRoles() []string`

GetAllowedRoles returns the AllowedRoles field if non-nil, zero value otherwise.

### GetAllowedRolesOk

`func (o *CITrustOptions) GetAllowedRolesOk() (*[]string, bool)`

GetAllowedRolesOk returns a tuple with the AllowedRoles field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetAllowedRoles

`func (o *CITrustOptions) SetAllowedRoles(v []string)`

SetAllowedRoles sets AllowedRoles field to given value.


### GetBrokerAvailable

`func (o *CITrustOptions) GetBrokerAvailable() bool`

GetBrokerAvailable returns the BrokerAvailable field if non-nil, zero value otherwise.

### GetBrokerAvailableOk

`func (o *CITrustOptions) GetBrokerAvailableOk() (*bool, bool)`

GetBrokerAvailableOk returns a tuple with the BrokerAvailable field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetBrokerAvailable

`func (o *CITrustOptions) SetBrokerAvailable(v bool)`

SetBrokerAvailable sets BrokerAvailable field to given value.


### GetProviders

`func (o *CITrustOptions) GetProviders() []CITrustOptionsProvider`

GetProviders returns the Providers field if non-nil, zero value otherwise.

### GetProvidersOk

`func (o *CITrustOptions) GetProvidersOk() (*[]CITrustOptionsProvider, bool)`

GetProvidersOk returns a tuple with the Providers field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetProviders

`func (o *CITrustOptions) SetProviders(v []CITrustOptionsProvider)`

SetProviders sets Providers field to given value.


### GetProvidersTotal

`func (o *CITrustOptions) GetProvidersTotal() int32`

GetProvidersTotal returns the ProvidersTotal field if non-nil, zero value otherwise.

### GetProvidersTotalOk

`func (o *CITrustOptions) GetProvidersTotalOk() (*int32, bool)`

GetProvidersTotalOk returns a tuple with the ProvidersTotal field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetProvidersTotal

`func (o *CITrustOptions) SetProvidersTotal(v int32)`

SetProvidersTotal sets ProvidersTotal field to given value.



[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
