# PlatformServiceAccountConnection

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Issuer** | **string** |  |
**TokenEndpoint** | **string** |  |
**GrantType** | **string** |  |
**ClientId** | **string** |  |
**ManagementScope** | **string** | Scope to request for a token that the HyperShell API accepts |
**AccessTokenLifetimeSeconds** | **int32** |  |

## Methods

### NewPlatformServiceAccountConnection

`func NewPlatformServiceAccountConnection(issuer string, tokenEndpoint string, grantType string, clientId string, managementScope string, accessTokenLifetimeSeconds int32, ) *PlatformServiceAccountConnection`

NewPlatformServiceAccountConnection instantiates a new PlatformServiceAccountConnection object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewPlatformServiceAccountConnectionWithDefaults

`func NewPlatformServiceAccountConnectionWithDefaults() *PlatformServiceAccountConnection`

NewPlatformServiceAccountConnectionWithDefaults instantiates a new PlatformServiceAccountConnection object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetIssuer

`func (o *PlatformServiceAccountConnection) GetIssuer() string`

GetIssuer returns the Issuer field if non-nil, zero value otherwise.

### GetIssuerOk

`func (o *PlatformServiceAccountConnection) GetIssuerOk() (*string, bool)`

GetIssuerOk returns a tuple with the Issuer field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetIssuer

`func (o *PlatformServiceAccountConnection) SetIssuer(v string)`

SetIssuer sets Issuer field to given value.


### GetTokenEndpoint

`func (o *PlatformServiceAccountConnection) GetTokenEndpoint() string`

GetTokenEndpoint returns the TokenEndpoint field if non-nil, zero value otherwise.

### GetTokenEndpointOk

`func (o *PlatformServiceAccountConnection) GetTokenEndpointOk() (*string, bool)`

GetTokenEndpointOk returns a tuple with the TokenEndpoint field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetTokenEndpoint

`func (o *PlatformServiceAccountConnection) SetTokenEndpoint(v string)`

SetTokenEndpoint sets TokenEndpoint field to given value.


### GetGrantType

`func (o *PlatformServiceAccountConnection) GetGrantType() string`

GetGrantType returns the GrantType field if non-nil, zero value otherwise.

### GetGrantTypeOk

`func (o *PlatformServiceAccountConnection) GetGrantTypeOk() (*string, bool)`

GetGrantTypeOk returns a tuple with the GrantType field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetGrantType

`func (o *PlatformServiceAccountConnection) SetGrantType(v string)`

SetGrantType sets GrantType field to given value.


### GetClientId

`func (o *PlatformServiceAccountConnection) GetClientId() string`

GetClientId returns the ClientId field if non-nil, zero value otherwise.

### GetClientIdOk

`func (o *PlatformServiceAccountConnection) GetClientIdOk() (*string, bool)`

GetClientIdOk returns a tuple with the ClientId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetClientId

`func (o *PlatformServiceAccountConnection) SetClientId(v string)`

SetClientId sets ClientId field to given value.


### GetManagementScope

`func (o *PlatformServiceAccountConnection) GetManagementScope() string`

GetManagementScope returns the ManagementScope field if non-nil, zero value otherwise.

### GetManagementScopeOk

`func (o *PlatformServiceAccountConnection) GetManagementScopeOk() (*string, bool)`

GetManagementScopeOk returns a tuple with the ManagementScope field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetManagementScope

`func (o *PlatformServiceAccountConnection) SetManagementScope(v string)`

SetManagementScope sets ManagementScope field to given value.


### GetAccessTokenLifetimeSeconds

`func (o *PlatformServiceAccountConnection) GetAccessTokenLifetimeSeconds() int32`

GetAccessTokenLifetimeSeconds returns the AccessTokenLifetimeSeconds field if non-nil, zero value otherwise.

### GetAccessTokenLifetimeSecondsOk

`func (o *PlatformServiceAccountConnection) GetAccessTokenLifetimeSecondsOk() (*int32, bool)`

GetAccessTokenLifetimeSecondsOk returns a tuple with the AccessTokenLifetimeSeconds field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetAccessTokenLifetimeSeconds

`func (o *PlatformServiceAccountConnection) SetAccessTokenLifetimeSeconds(v int32)`

SetAccessTokenLifetimeSeconds sets AccessTokenLifetimeSeconds field to given value.



[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
