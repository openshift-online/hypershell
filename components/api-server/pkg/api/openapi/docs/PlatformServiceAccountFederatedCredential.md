# PlatformServiceAccountFederatedCredential

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Name** | **string** |  |
**Provider** | **string** | The name of the CIProvider that issues the trusted CI tokens |
**Subject** | [**PlatformServiceAccountFederatedCredentialSubject**](PlatformServiceAccountFederatedCredentialSubject.md) |  |
**SubjectIds** | Pointer to [**PlatformServiceAccountFederatedCredentialSubjectIds**](PlatformServiceAccountFederatedCredentialSubjectIds.md) |  | [optional]

## Methods

### NewPlatformServiceAccountFederatedCredential

`func NewPlatformServiceAccountFederatedCredential(name string, provider string, subject PlatformServiceAccountFederatedCredentialSubject, ) *PlatformServiceAccountFederatedCredential`

NewPlatformServiceAccountFederatedCredential instantiates a new PlatformServiceAccountFederatedCredential object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewPlatformServiceAccountFederatedCredentialWithDefaults

`func NewPlatformServiceAccountFederatedCredentialWithDefaults() *PlatformServiceAccountFederatedCredential`

NewPlatformServiceAccountFederatedCredentialWithDefaults instantiates a new PlatformServiceAccountFederatedCredential object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetName

`func (o *PlatformServiceAccountFederatedCredential) GetName() string`

GetName returns the Name field if non-nil, zero value otherwise.

### GetNameOk

`func (o *PlatformServiceAccountFederatedCredential) GetNameOk() (*string, bool)`

GetNameOk returns a tuple with the Name field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetName

`func (o *PlatformServiceAccountFederatedCredential) SetName(v string)`

SetName sets Name field to given value.


### GetProvider

`func (o *PlatformServiceAccountFederatedCredential) GetProvider() string`

GetProvider returns the Provider field if non-nil, zero value otherwise.

### GetProviderOk

`func (o *PlatformServiceAccountFederatedCredential) GetProviderOk() (*string, bool)`

GetProviderOk returns a tuple with the Provider field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetProvider

`func (o *PlatformServiceAccountFederatedCredential) SetProvider(v string)`

SetProvider sets Provider field to given value.


### GetSubject

`func (o *PlatformServiceAccountFederatedCredential) GetSubject() PlatformServiceAccountFederatedCredentialSubject`

GetSubject returns the Subject field if non-nil, zero value otherwise.

### GetSubjectOk

`func (o *PlatformServiceAccountFederatedCredential) GetSubjectOk() (*PlatformServiceAccountFederatedCredentialSubject, bool)`

GetSubjectOk returns a tuple with the Subject field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSubject

`func (o *PlatformServiceAccountFederatedCredential) SetSubject(v PlatformServiceAccountFederatedCredentialSubject)`

SetSubject sets Subject field to given value.

### GetSubjectIds

`func (o *PlatformServiceAccountFederatedCredential) GetSubjectIds() PlatformServiceAccountFederatedCredentialSubjectIds`

GetSubjectIds returns the SubjectIds field if non-nil, zero value otherwise.

### GetSubjectIdsOk

`func (o *PlatformServiceAccountFederatedCredential) GetSubjectIdsOk() (*PlatformServiceAccountFederatedCredentialSubjectIds, bool)`

GetSubjectIdsOk returns a tuple with the SubjectIds field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSubjectIds

`func (o *PlatformServiceAccountFederatedCredential) SetSubjectIds(v PlatformServiceAccountFederatedCredentialSubjectIds)`

SetSubjectIds sets SubjectIds field to given value.

### HasSubjectIds

`func (o *PlatformServiceAccountFederatedCredential) HasSubjectIds() bool`

HasSubjectIds returns a boolean if a field has been set.



[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
