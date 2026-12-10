# CITrustAllOfSubjectIds

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**RepositoryId** | Pointer to **string** | GitHub: the immutable repository ID (the repository_id claim) | [optional]
**RepositoryOwnerId** | Pointer to **string** | GitHub: the immutable repository owner ID (the repository_owner_id claim) | [optional]
**ProjectId** | Pointer to **string** | GitLab: the immutable project ID (the project_id claim) | [optional]
**NamespaceId** | Pointer to **string** | GitLab: the immutable namespace ID (the namespace_id claim) | [optional]

## Methods

### NewCITrustAllOfSubjectIds

`func NewCITrustAllOfSubjectIds() *CITrustAllOfSubjectIds`

NewCITrustAllOfSubjectIds instantiates a new CITrustAllOfSubjectIds object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewCITrustAllOfSubjectIdsWithDefaults

`func NewCITrustAllOfSubjectIdsWithDefaults() *CITrustAllOfSubjectIds`

NewCITrustAllOfSubjectIdsWithDefaults instantiates a new CITrustAllOfSubjectIds object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetRepositoryId

`func (o *CITrustAllOfSubjectIds) GetRepositoryId() string`

GetRepositoryId returns the RepositoryId field if non-nil, zero value otherwise.

### GetRepositoryIdOk

`func (o *CITrustAllOfSubjectIds) GetRepositoryIdOk() (*string, bool)`

GetRepositoryIdOk returns a tuple with the RepositoryId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRepositoryId

`func (o *CITrustAllOfSubjectIds) SetRepositoryId(v string)`

SetRepositoryId sets RepositoryId field to given value.

### HasRepositoryId

`func (o *CITrustAllOfSubjectIds) HasRepositoryId() bool`

HasRepositoryId returns a boolean if a field has been set.

### GetRepositoryOwnerId

`func (o *CITrustAllOfSubjectIds) GetRepositoryOwnerId() string`

GetRepositoryOwnerId returns the RepositoryOwnerId field if non-nil, zero value otherwise.

### GetRepositoryOwnerIdOk

`func (o *CITrustAllOfSubjectIds) GetRepositoryOwnerIdOk() (*string, bool)`

GetRepositoryOwnerIdOk returns a tuple with the RepositoryOwnerId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRepositoryOwnerId

`func (o *CITrustAllOfSubjectIds) SetRepositoryOwnerId(v string)`

SetRepositoryOwnerId sets RepositoryOwnerId field to given value.

### HasRepositoryOwnerId

`func (o *CITrustAllOfSubjectIds) HasRepositoryOwnerId() bool`

HasRepositoryOwnerId returns a boolean if a field has been set.

### GetProjectId

`func (o *CITrustAllOfSubjectIds) GetProjectId() string`

GetProjectId returns the ProjectId field if non-nil, zero value otherwise.

### GetProjectIdOk

`func (o *CITrustAllOfSubjectIds) GetProjectIdOk() (*string, bool)`

GetProjectIdOk returns a tuple with the ProjectId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetProjectId

`func (o *CITrustAllOfSubjectIds) SetProjectId(v string)`

SetProjectId sets ProjectId field to given value.

### HasProjectId

`func (o *CITrustAllOfSubjectIds) HasProjectId() bool`

HasProjectId returns a boolean if a field has been set.

### GetNamespaceId

`func (o *CITrustAllOfSubjectIds) GetNamespaceId() string`

GetNamespaceId returns the NamespaceId field if non-nil, zero value otherwise.

### GetNamespaceIdOk

`func (o *CITrustAllOfSubjectIds) GetNamespaceIdOk() (*string, bool)`

GetNamespaceIdOk returns a tuple with the NamespaceId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetNamespaceId

`func (o *CITrustAllOfSubjectIds) SetNamespaceId(v string)`

SetNamespaceId sets NamespaceId field to given value.

### HasNamespaceId

`func (o *CITrustAllOfSubjectIds) HasNamespaceId() bool`

HasNamespaceId returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
