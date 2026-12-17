# ProviderBinding

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Id** | Pointer to **string** |  | [optional]
**Kind** | Pointer to **string** |  | [optional]
**Href** | Pointer to **string** |  | [optional]
**CreatedAt** | Pointer to **time.Time** |  | [optional]
**UpdatedAt** | Pointer to **time.Time** |  | [optional]
**Name** | **string** |  |
**WorkspaceId** | **string** |  |
**ProviderSpecId** | **string** |  |
**SecretSourceId** | Pointer to **string** |  | [optional]
**RefreshStrategy** | Pointer to **string** | JSON-encoded credential refresh strategy configuration | [optional]
**RepositoryId** | Pointer to **string** | Repository that owns this resource through the control-plane .hypershell import. Null for resources created directly through the REST API or hsctl apply. Set server-side; read-only in the client contract. | [optional] [readonly]
**SourceCommitSha** | Pointer to **NullableString** | The 40-hex commit from which the declarative .hypershell import last created or changed this resource (PLAT-DATA-11, \&quot;Source commit\&quot;). Null for a resource created directly through the REST API or hsctl apply. Set server-side from the import metadata only; read-only in the client contract. | [optional] [readonly]
**SourcePath** | Pointer to **NullableString** | The path, relative to the repository root, of the file that declared this resource at source_commit_sha (PLAT-DATA-11, \&quot;Source path\&quot;). Empty for an imported resource that no file of the repository declares (a remote base or a generator), and null for a resource created directly through the REST API or hsctl apply. Set server-side only by an import write; read-only in the client contract. A REST value is ignored. | [optional] [readonly]
**Status** | Pointer to **string** |  | [optional] [readonly]

## Methods

### NewProviderBinding

`func NewProviderBinding(name string, workspaceId string, providerSpecId string, ) *ProviderBinding`

NewProviderBinding instantiates a new ProviderBinding object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewProviderBindingWithDefaults

`func NewProviderBindingWithDefaults() *ProviderBinding`

NewProviderBindingWithDefaults instantiates a new ProviderBinding object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetId

`func (o *ProviderBinding) GetId() string`

GetId returns the Id field if non-nil, zero value otherwise.

### GetIdOk

`func (o *ProviderBinding) GetIdOk() (*string, bool)`

GetIdOk returns a tuple with the Id field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetId

`func (o *ProviderBinding) SetId(v string)`

SetId sets Id field to given value.

### HasId

`func (o *ProviderBinding) HasId() bool`

HasId returns a boolean if a field has been set.

### GetKind

`func (o *ProviderBinding) GetKind() string`

GetKind returns the Kind field if non-nil, zero value otherwise.

### GetKindOk

`func (o *ProviderBinding) GetKindOk() (*string, bool)`

GetKindOk returns a tuple with the Kind field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetKind

`func (o *ProviderBinding) SetKind(v string)`

SetKind sets Kind field to given value.

### HasKind

`func (o *ProviderBinding) HasKind() bool`

HasKind returns a boolean if a field has been set.

### GetHref

`func (o *ProviderBinding) GetHref() string`

GetHref returns the Href field if non-nil, zero value otherwise.

### GetHrefOk

`func (o *ProviderBinding) GetHrefOk() (*string, bool)`

GetHrefOk returns a tuple with the Href field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetHref

`func (o *ProviderBinding) SetHref(v string)`

SetHref sets Href field to given value.

### HasHref

`func (o *ProviderBinding) HasHref() bool`

HasHref returns a boolean if a field has been set.

### GetCreatedAt

`func (o *ProviderBinding) GetCreatedAt() time.Time`

GetCreatedAt returns the CreatedAt field if non-nil, zero value otherwise.

### GetCreatedAtOk

`func (o *ProviderBinding) GetCreatedAtOk() (*time.Time, bool)`

GetCreatedAtOk returns a tuple with the CreatedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCreatedAt

`func (o *ProviderBinding) SetCreatedAt(v time.Time)`

SetCreatedAt sets CreatedAt field to given value.

### HasCreatedAt

`func (o *ProviderBinding) HasCreatedAt() bool`

HasCreatedAt returns a boolean if a field has been set.

### GetUpdatedAt

`func (o *ProviderBinding) GetUpdatedAt() time.Time`

GetUpdatedAt returns the UpdatedAt field if non-nil, zero value otherwise.

### GetUpdatedAtOk

`func (o *ProviderBinding) GetUpdatedAtOk() (*time.Time, bool)`

GetUpdatedAtOk returns a tuple with the UpdatedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetUpdatedAt

`func (o *ProviderBinding) SetUpdatedAt(v time.Time)`

SetUpdatedAt sets UpdatedAt field to given value.

### HasUpdatedAt

`func (o *ProviderBinding) HasUpdatedAt() bool`

HasUpdatedAt returns a boolean if a field has been set.

### GetName

`func (o *ProviderBinding) GetName() string`

GetName returns the Name field if non-nil, zero value otherwise.

### GetNameOk

`func (o *ProviderBinding) GetNameOk() (*string, bool)`

GetNameOk returns a tuple with the Name field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetName

`func (o *ProviderBinding) SetName(v string)`

SetName sets Name field to given value.


### GetWorkspaceId

`func (o *ProviderBinding) GetWorkspaceId() string`

GetWorkspaceId returns the WorkspaceId field if non-nil, zero value otherwise.

### GetWorkspaceIdOk

`func (o *ProviderBinding) GetWorkspaceIdOk() (*string, bool)`

GetWorkspaceIdOk returns a tuple with the WorkspaceId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetWorkspaceId

`func (o *ProviderBinding) SetWorkspaceId(v string)`

SetWorkspaceId sets WorkspaceId field to given value.


### GetProviderSpecId

`func (o *ProviderBinding) GetProviderSpecId() string`

GetProviderSpecId returns the ProviderSpecId field if non-nil, zero value otherwise.

### GetProviderSpecIdOk

`func (o *ProviderBinding) GetProviderSpecIdOk() (*string, bool)`

GetProviderSpecIdOk returns a tuple with the ProviderSpecId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetProviderSpecId

`func (o *ProviderBinding) SetProviderSpecId(v string)`

SetProviderSpecId sets ProviderSpecId field to given value.


### GetSecretSourceId

`func (o *ProviderBinding) GetSecretSourceId() string`

GetSecretSourceId returns the SecretSourceId field if non-nil, zero value otherwise.

### GetSecretSourceIdOk

`func (o *ProviderBinding) GetSecretSourceIdOk() (*string, bool)`

GetSecretSourceIdOk returns a tuple with the SecretSourceId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSecretSourceId

`func (o *ProviderBinding) SetSecretSourceId(v string)`

SetSecretSourceId sets SecretSourceId field to given value.

### HasSecretSourceId

`func (o *ProviderBinding) HasSecretSourceId() bool`

HasSecretSourceId returns a boolean if a field has been set.

### GetRefreshStrategy

`func (o *ProviderBinding) GetRefreshStrategy() string`

GetRefreshStrategy returns the RefreshStrategy field if non-nil, zero value otherwise.

### GetRefreshStrategyOk

`func (o *ProviderBinding) GetRefreshStrategyOk() (*string, bool)`

GetRefreshStrategyOk returns a tuple with the RefreshStrategy field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRefreshStrategy

`func (o *ProviderBinding) SetRefreshStrategy(v string)`

SetRefreshStrategy sets RefreshStrategy field to given value.

### HasRefreshStrategy

`func (o *ProviderBinding) HasRefreshStrategy() bool`

HasRefreshStrategy returns a boolean if a field has been set.

### GetRepositoryId

`func (o *ProviderBinding) GetRepositoryId() string`

GetRepositoryId returns the RepositoryId field if non-nil, zero value otherwise.

### GetRepositoryIdOk

`func (o *ProviderBinding) GetRepositoryIdOk() (*string, bool)`

GetRepositoryIdOk returns a tuple with the RepositoryId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRepositoryId

`func (o *ProviderBinding) SetRepositoryId(v string)`

SetRepositoryId sets RepositoryId field to given value.

### HasRepositoryId

`func (o *ProviderBinding) HasRepositoryId() bool`

HasRepositoryId returns a boolean if a field has been set.

### GetSourceCommitSha

`func (o *ProviderBinding) GetSourceCommitSha() string`

GetSourceCommitSha returns the SourceCommitSha field if non-nil, zero value otherwise.

### GetSourceCommitShaOk

`func (o *ProviderBinding) GetSourceCommitShaOk() (*string, bool)`

GetSourceCommitShaOk returns a tuple with the SourceCommitSha field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSourceCommitSha

`func (o *ProviderBinding) SetSourceCommitSha(v string)`

SetSourceCommitSha sets SourceCommitSha field to given value.

### HasSourceCommitSha

`func (o *ProviderBinding) HasSourceCommitSha() bool`

HasSourceCommitSha returns a boolean if a field has been set.

### SetSourceCommitShaNil

`func (o *ProviderBinding) SetSourceCommitShaNil(b bool)`

 SetSourceCommitShaNil sets the value for SourceCommitSha to be an explicit nil

### UnsetSourceCommitSha
`func (o *ProviderBinding) UnsetSourceCommitSha()`

UnsetSourceCommitSha ensures that no value is present for SourceCommitSha, not even an explicit nil
### GetSourcePath

`func (o *ProviderBinding) GetSourcePath() string`

GetSourcePath returns the SourcePath field if non-nil, zero value otherwise.

### GetSourcePathOk

`func (o *ProviderBinding) GetSourcePathOk() (*string, bool)`

GetSourcePathOk returns a tuple with the SourcePath field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSourcePath

`func (o *ProviderBinding) SetSourcePath(v string)`

SetSourcePath sets SourcePath field to given value.

### HasSourcePath

`func (o *ProviderBinding) HasSourcePath() bool`

HasSourcePath returns a boolean if a field has been set.

### SetSourcePathNil

`func (o *ProviderBinding) SetSourcePathNil(b bool)`

 SetSourcePathNil sets the value for SourcePath to be an explicit nil

### UnsetSourcePath
`func (o *ProviderBinding) UnsetSourcePath()`

UnsetSourcePath ensures that no value is present for SourcePath, not even an explicit nil
### GetStatus

`func (o *ProviderBinding) GetStatus() string`

GetStatus returns the Status field if non-nil, zero value otherwise.

### GetStatusOk

`func (o *ProviderBinding) GetStatusOk() (*string, bool)`

GetStatusOk returns a tuple with the Status field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetStatus

`func (o *ProviderBinding) SetStatus(v string)`

SetStatus sets Status field to given value.

### HasStatus

`func (o *ProviderBinding) HasStatus() bool`

HasStatus returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
