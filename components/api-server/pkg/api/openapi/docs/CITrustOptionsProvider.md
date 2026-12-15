# CITrustOptionsProvider

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Id** | **string** |  |
**Name** | **string** |  |
**Forge** | **string** |  |
**Ready** | **bool** | True when the provider&#39;s status.idp_alias is set |

## Methods

### NewCITrustOptionsProvider

`func NewCITrustOptionsProvider(id string, name string, forge string, ready bool, ) *CITrustOptionsProvider`

NewCITrustOptionsProvider instantiates a new CITrustOptionsProvider object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewCITrustOptionsProviderWithDefaults

`func NewCITrustOptionsProviderWithDefaults() *CITrustOptionsProvider`

NewCITrustOptionsProviderWithDefaults instantiates a new CITrustOptionsProvider object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetId

`func (o *CITrustOptionsProvider) GetId() string`

GetId returns the Id field if non-nil, zero value otherwise.

### GetIdOk

`func (o *CITrustOptionsProvider) GetIdOk() (*string, bool)`

GetIdOk returns a tuple with the Id field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetId

`func (o *CITrustOptionsProvider) SetId(v string)`

SetId sets Id field to given value.


### GetName

`func (o *CITrustOptionsProvider) GetName() string`

GetName returns the Name field if non-nil, zero value otherwise.

### GetNameOk

`func (o *CITrustOptionsProvider) GetNameOk() (*string, bool)`

GetNameOk returns a tuple with the Name field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetName

`func (o *CITrustOptionsProvider) SetName(v string)`

SetName sets Name field to given value.


### GetForge

`func (o *CITrustOptionsProvider) GetForge() string`

GetForge returns the Forge field if non-nil, zero value otherwise.

### GetForgeOk

`func (o *CITrustOptionsProvider) GetForgeOk() (*string, bool)`

GetForgeOk returns a tuple with the Forge field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetForge

`func (o *CITrustOptionsProvider) SetForge(v string)`

SetForge sets Forge field to given value.


### GetReady

`func (o *CITrustOptionsProvider) GetReady() bool`

GetReady returns the Ready field if non-nil, zero value otherwise.

### GetReadyOk

`func (o *CITrustOptionsProvider) GetReadyOk() (*bool, bool)`

GetReadyOk returns a tuple with the Ready field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetReady

`func (o *CITrustOptionsProvider) SetReady(v bool)`

SetReady sets Ready field to given value.



[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
