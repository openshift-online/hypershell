# PlatformServiceAccountCredential

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Issuer** | **string** |  |
**TokenEndpoint** | **string** |  |
**GrantType** | **string** |  |
**ClientId** | **string** |  |
**ClientSecret** | **string** |  | [readonly]
**ManagementScope** | **string** |  |
**AccessTokenLifetimeSeconds** | **int32** |  |

## Methods

### NewPlatformServiceAccountCredential

`func NewPlatformServiceAccountCredential(issuer string, tokenEndpoint string, grantType string, clientId string, clientSecret string, managementScope string, accessTokenLifetimeSeconds int32, ) *PlatformServiceAccountCredential`

NewPlatformServiceAccountCredential instantiates a new PlatformServiceAccountCredential object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewPlatformServiceAccountCredentialWithDefaults

`func NewPlatformServiceAccountCredentialWithDefaults() *PlatformServiceAccountCredential`

NewPlatformServiceAccountCredentialWithDefaults instantiates a new PlatformServiceAccountCredential object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetIssuer

`func (o *PlatformServiceAccountCredential) GetIssuer() string`

GetIssuer returns the Issuer field if non-nil, zero value otherwise.

### GetIssuerOk

`func (o *PlatformServiceAccountCredential) GetIssuerOk() (*string, bool)`

GetIssuerOk returns a tuple with the Issuer field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetIssuer

`func (o *PlatformServiceAccountCredential) SetIssuer(v string)`

SetIssuer sets Issuer field to given value.


### GetTokenEndpoint

`func (o *PlatformServiceAccountCredential) GetTokenEndpoint() string`

GetTokenEndpoint returns the TokenEndpoint field if non-nil, zero value otherwise.

### GetTokenEndpointOk

`func (o *PlatformServiceAccountCredential) GetTokenEndpointOk() (*string, bool)`

GetTokenEndpointOk returns a tuple with the TokenEndpoint field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetTokenEndpoint

`func (o *PlatformServiceAccountCredential) SetTokenEndpoint(v string)`

SetTokenEndpoint sets TokenEndpoint field to given value.


### GetGrantType

`func (o *PlatformServiceAccountCredential) GetGrantType() string`

GetGrantType returns the GrantType field if non-nil, zero value otherwise.

### GetGrantTypeOk

`func (o *PlatformServiceAccountCredential) GetGrantTypeOk() (*string, bool)`

GetGrantTypeOk returns a tuple with the GrantType field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetGrantType

`func (o *PlatformServiceAccountCredential) SetGrantType(v string)`

SetGrantType sets GrantType field to given value.


### GetClientId

`func (o *PlatformServiceAccountCredential) GetClientId() string`

GetClientId returns the ClientId field if non-nil, zero value otherwise.

### GetClientIdOk

`func (o *PlatformServiceAccountCredential) GetClientIdOk() (*string, bool)`

GetClientIdOk returns a tuple with the ClientId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetClientId

`func (o *PlatformServiceAccountCredential) SetClientId(v string)`

SetClientId sets ClientId field to given value.


### GetClientSecret

`func (o *PlatformServiceAccountCredential) GetClientSecret() string`

GetClientSecret returns the ClientSecret field if non-nil, zero value otherwise.

### GetClientSecretOk

`func (o *PlatformServiceAccountCredential) GetClientSecretOk() (*string, bool)`

GetClientSecretOk returns a tuple with the ClientSecret field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetClientSecret

`func (o *PlatformServiceAccountCredential) SetClientSecret(v string)`

SetClientSecret sets ClientSecret field to given value.


### GetManagementScope

`func (o *PlatformServiceAccountCredential) GetManagementScope() string`

GetManagementScope returns the ManagementScope field if non-nil, zero value otherwise.

### GetManagementScopeOk

`func (o *PlatformServiceAccountCredential) GetManagementScopeOk() (*string, bool)`

GetManagementScopeOk returns a tuple with the ManagementScope field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetManagementScope

`func (o *PlatformServiceAccountCredential) SetManagementScope(v string)`

SetManagementScope sets ManagementScope field to given value.


### GetAccessTokenLifetimeSeconds

`func (o *PlatformServiceAccountCredential) GetAccessTokenLifetimeSeconds() int32`

GetAccessTokenLifetimeSeconds returns the AccessTokenLifetimeSeconds field if non-nil, zero value otherwise.

### GetAccessTokenLifetimeSecondsOk

`func (o *PlatformServiceAccountCredential) GetAccessTokenLifetimeSecondsOk() (*int32, bool)`

GetAccessTokenLifetimeSecondsOk returns a tuple with the AccessTokenLifetimeSeconds field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetAccessTokenLifetimeSeconds

`func (o *PlatformServiceAccountCredential) SetAccessTokenLifetimeSeconds(v int32)`

SetAccessTokenLifetimeSeconds sets AccessTokenLifetimeSeconds field to given value.



[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
