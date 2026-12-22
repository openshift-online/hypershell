# RepositoryImportedResourceSource

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Kind** | **string** | The Kind of the resource |
**Name** | **string** | The name of the resource, as listed in gateways or platform_service_accounts |
**SourcePath** | Pointer to **NullableString** | The repository-relative path of the file that declared the resource at source_commit_sha (PLAT-DATA-11, \&quot;Source path\&quot;). Empty or null when no file of the repository declares it. | [optional]
**SourceCommitSha** | Pointer to **NullableString** | The commit of the import that last created or changed the resource (PLAT-DATA-11, \&quot;Source commit\&quot;) | [optional]

## Methods

### NewRepositoryImportedResourceSource

`func NewRepositoryImportedResourceSource(kind string, name string, ) *RepositoryImportedResourceSource`

NewRepositoryImportedResourceSource instantiates a new RepositoryImportedResourceSource object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewRepositoryImportedResourceSourceWithDefaults

`func NewRepositoryImportedResourceSourceWithDefaults() *RepositoryImportedResourceSource`

NewRepositoryImportedResourceSourceWithDefaults instantiates a new RepositoryImportedResourceSource object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetKind

`func (o *RepositoryImportedResourceSource) GetKind() string`

GetKind returns the Kind field if non-nil, zero value otherwise.

### GetKindOk

`func (o *RepositoryImportedResourceSource) GetKindOk() (*string, bool)`

GetKindOk returns a tuple with the Kind field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetKind

`func (o *RepositoryImportedResourceSource) SetKind(v string)`

SetKind sets Kind field to given value.


### GetName

`func (o *RepositoryImportedResourceSource) GetName() string`

GetName returns the Name field if non-nil, zero value otherwise.

### GetNameOk

`func (o *RepositoryImportedResourceSource) GetNameOk() (*string, bool)`

GetNameOk returns a tuple with the Name field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetName

`func (o *RepositoryImportedResourceSource) SetName(v string)`

SetName sets Name field to given value.


### GetSourcePath

`func (o *RepositoryImportedResourceSource) GetSourcePath() string`

GetSourcePath returns the SourcePath field if non-nil, zero value otherwise.

### GetSourcePathOk

`func (o *RepositoryImportedResourceSource) GetSourcePathOk() (*string, bool)`

GetSourcePathOk returns a tuple with the SourcePath field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSourcePath

`func (o *RepositoryImportedResourceSource) SetSourcePath(v string)`

SetSourcePath sets SourcePath field to given value.

### HasSourcePath

`func (o *RepositoryImportedResourceSource) HasSourcePath() bool`

HasSourcePath returns a boolean if a field has been set.

### SetSourcePathNil

`func (o *RepositoryImportedResourceSource) SetSourcePathNil(b bool)`

 SetSourcePathNil sets the value for SourcePath to be an explicit nil

### UnsetSourcePath
`func (o *RepositoryImportedResourceSource) UnsetSourcePath()`

UnsetSourcePath ensures that no value is present for SourcePath, not even an explicit nil
### GetSourceCommitSha

`func (o *RepositoryImportedResourceSource) GetSourceCommitSha() string`

GetSourceCommitSha returns the SourceCommitSha field if non-nil, zero value otherwise.

### GetSourceCommitShaOk

`func (o *RepositoryImportedResourceSource) GetSourceCommitShaOk() (*string, bool)`

GetSourceCommitShaOk returns a tuple with the SourceCommitSha field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSourceCommitSha

`func (o *RepositoryImportedResourceSource) SetSourceCommitSha(v string)`

SetSourceCommitSha sets SourceCommitSha field to given value.

### HasSourceCommitSha

`func (o *RepositoryImportedResourceSource) HasSourceCommitSha() bool`

HasSourceCommitSha returns a boolean if a field has been set.

### SetSourceCommitShaNil

`func (o *RepositoryImportedResourceSource) SetSourceCommitShaNil(b bool)`

 SetSourceCommitShaNil sets the value for SourceCommitSha to be an explicit nil

### UnsetSourceCommitSha
`func (o *RepositoryImportedResourceSource) UnsetSourceCommitSha()`

UnsetSourceCommitSha ensures that no value is present for SourceCommitSha, not even an explicit nil

[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
