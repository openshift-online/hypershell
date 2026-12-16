# InferenceRoute

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Id** | Pointer to **string** |  | [optional]
**Kind** | Pointer to **string** |  | [optional]
**Href** | Pointer to **string** |  | [optional]
**CreatedAt** | Pointer to **time.Time** |  | [optional]
**UpdatedAt** | Pointer to **time.Time** |  | [optional]
**Name** | Pointer to **string** | Queryable find-by-name key (SDLC-CONF-13). Optional on create; defaults to a stable identity derived from workspace_id/provider_binding_id/model when not supplied. | [optional]
**WorkspaceId** | **string** |  |
**ProviderBindingId** | **string** |  |
**Model** | **string** | Model alias for LLM inference within the agent workspace |
**RepositoryId** | Pointer to **string** | Repository that owns this resource through the control-plane .hypershell import. Null for resources created directly through the REST API or hsctl apply. Set server-side; read-only in the client contract. | [optional] [readonly]
**SourceCommitSha** | Pointer to **NullableString** | The 40-hex commit from which the declarative .hypershell import last created or changed this resource (PLAT-DATA-11, \&quot;Source commit\&quot;). Null for a resource created directly through the REST API or hsctl apply. Set server-side from the import metadata only; read-only in the client contract. | [optional] [readonly]
**SourcePath** | Pointer to **NullableString** | The path, relative to the repository root, of the file that declared this resource at source_commit_sha (PLAT-DATA-11, \&quot;Source path\&quot;). Empty for an imported resource that no file of the repository declares (a remote base or a generator), and null for a resource created directly through the REST API or hsctl apply. Set server-side only by an import write; read-only in the client contract. A REST value is ignored. | [optional] [readonly]

## Methods

### NewInferenceRoute

`func NewInferenceRoute(workspaceId string, providerBindingId string, model string, ) *InferenceRoute`

NewInferenceRoute instantiates a new InferenceRoute object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewInferenceRouteWithDefaults

`func NewInferenceRouteWithDefaults() *InferenceRoute`

NewInferenceRouteWithDefaults instantiates a new InferenceRoute object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetId

`func (o *InferenceRoute) GetId() string`

GetId returns the Id field if non-nil, zero value otherwise.

### GetIdOk

`func (o *InferenceRoute) GetIdOk() (*string, bool)`

GetIdOk returns a tuple with the Id field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetId

`func (o *InferenceRoute) SetId(v string)`

SetId sets Id field to given value.

### HasId

`func (o *InferenceRoute) HasId() bool`

HasId returns a boolean if a field has been set.

### GetKind

`func (o *InferenceRoute) GetKind() string`

GetKind returns the Kind field if non-nil, zero value otherwise.

### GetKindOk

`func (o *InferenceRoute) GetKindOk() (*string, bool)`

GetKindOk returns a tuple with the Kind field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetKind

`func (o *InferenceRoute) SetKind(v string)`

SetKind sets Kind field to given value.

### HasKind

`func (o *InferenceRoute) HasKind() bool`

HasKind returns a boolean if a field has been set.

### GetHref

`func (o *InferenceRoute) GetHref() string`

GetHref returns the Href field if non-nil, zero value otherwise.

### GetHrefOk

`func (o *InferenceRoute) GetHrefOk() (*string, bool)`

GetHrefOk returns a tuple with the Href field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetHref

`func (o *InferenceRoute) SetHref(v string)`

SetHref sets Href field to given value.

### HasHref

`func (o *InferenceRoute) HasHref() bool`

HasHref returns a boolean if a field has been set.

### GetCreatedAt

`func (o *InferenceRoute) GetCreatedAt() time.Time`

GetCreatedAt returns the CreatedAt field if non-nil, zero value otherwise.

### GetCreatedAtOk

`func (o *InferenceRoute) GetCreatedAtOk() (*time.Time, bool)`

GetCreatedAtOk returns a tuple with the CreatedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCreatedAt

`func (o *InferenceRoute) SetCreatedAt(v time.Time)`

SetCreatedAt sets CreatedAt field to given value.

### HasCreatedAt

`func (o *InferenceRoute) HasCreatedAt() bool`

HasCreatedAt returns a boolean if a field has been set.

### GetUpdatedAt

`func (o *InferenceRoute) GetUpdatedAt() time.Time`

GetUpdatedAt returns the UpdatedAt field if non-nil, zero value otherwise.

### GetUpdatedAtOk

`func (o *InferenceRoute) GetUpdatedAtOk() (*time.Time, bool)`

GetUpdatedAtOk returns a tuple with the UpdatedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetUpdatedAt

`func (o *InferenceRoute) SetUpdatedAt(v time.Time)`

SetUpdatedAt sets UpdatedAt field to given value.

### HasUpdatedAt

`func (o *InferenceRoute) HasUpdatedAt() bool`

HasUpdatedAt returns a boolean if a field has been set.

### GetName

`func (o *InferenceRoute) GetName() string`

GetName returns the Name field if non-nil, zero value otherwise.

### GetNameOk

`func (o *InferenceRoute) GetNameOk() (*string, bool)`

GetNameOk returns a tuple with the Name field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetName

`func (o *InferenceRoute) SetName(v string)`

SetName sets Name field to given value.

### HasName

`func (o *InferenceRoute) HasName() bool`

HasName returns a boolean if a field has been set.

### GetWorkspaceId

`func (o *InferenceRoute) GetWorkspaceId() string`

GetWorkspaceId returns the WorkspaceId field if non-nil, zero value otherwise.

### GetWorkspaceIdOk

`func (o *InferenceRoute) GetWorkspaceIdOk() (*string, bool)`

GetWorkspaceIdOk returns a tuple with the WorkspaceId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetWorkspaceId

`func (o *InferenceRoute) SetWorkspaceId(v string)`

SetWorkspaceId sets WorkspaceId field to given value.


### GetProviderBindingId

`func (o *InferenceRoute) GetProviderBindingId() string`

GetProviderBindingId returns the ProviderBindingId field if non-nil, zero value otherwise.

### GetProviderBindingIdOk

`func (o *InferenceRoute) GetProviderBindingIdOk() (*string, bool)`

GetProviderBindingIdOk returns a tuple with the ProviderBindingId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetProviderBindingId

`func (o *InferenceRoute) SetProviderBindingId(v string)`

SetProviderBindingId sets ProviderBindingId field to given value.


### GetModel

`func (o *InferenceRoute) GetModel() string`

GetModel returns the Model field if non-nil, zero value otherwise.

### GetModelOk

`func (o *InferenceRoute) GetModelOk() (*string, bool)`

GetModelOk returns a tuple with the Model field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetModel

`func (o *InferenceRoute) SetModel(v string)`

SetModel sets Model field to given value.


### GetRepositoryId

`func (o *InferenceRoute) GetRepositoryId() string`

GetRepositoryId returns the RepositoryId field if non-nil, zero value otherwise.

### GetRepositoryIdOk

`func (o *InferenceRoute) GetRepositoryIdOk() (*string, bool)`

GetRepositoryIdOk returns a tuple with the RepositoryId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRepositoryId

`func (o *InferenceRoute) SetRepositoryId(v string)`

SetRepositoryId sets RepositoryId field to given value.

### HasRepositoryId

`func (o *InferenceRoute) HasRepositoryId() bool`

HasRepositoryId returns a boolean if a field has been set.

### GetSourceCommitSha

`func (o *InferenceRoute) GetSourceCommitSha() string`

GetSourceCommitSha returns the SourceCommitSha field if non-nil, zero value otherwise.

### GetSourceCommitShaOk

`func (o *InferenceRoute) GetSourceCommitShaOk() (*string, bool)`

GetSourceCommitShaOk returns a tuple with the SourceCommitSha field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSourceCommitSha

`func (o *InferenceRoute) SetSourceCommitSha(v string)`

SetSourceCommitSha sets SourceCommitSha field to given value.

### HasSourceCommitSha

`func (o *InferenceRoute) HasSourceCommitSha() bool`

HasSourceCommitSha returns a boolean if a field has been set.

### SetSourceCommitShaNil

`func (o *InferenceRoute) SetSourceCommitShaNil(b bool)`

 SetSourceCommitShaNil sets the value for SourceCommitSha to be an explicit nil

### UnsetSourceCommitSha
`func (o *InferenceRoute) UnsetSourceCommitSha()`

UnsetSourceCommitSha ensures that no value is present for SourceCommitSha, not even an explicit nil
### GetSourcePath

`func (o *InferenceRoute) GetSourcePath() string`

GetSourcePath returns the SourcePath field if non-nil, zero value otherwise.

### GetSourcePathOk

`func (o *InferenceRoute) GetSourcePathOk() (*string, bool)`

GetSourcePathOk returns a tuple with the SourcePath field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSourcePath

`func (o *InferenceRoute) SetSourcePath(v string)`

SetSourcePath sets SourcePath field to given value.

### HasSourcePath

`func (o *InferenceRoute) HasSourcePath() bool`

HasSourcePath returns a boolean if a field has been set.

### SetSourcePathNil

`func (o *InferenceRoute) SetSourcePathNil(b bool)`

 SetSourcePathNil sets the value for SourcePath to be an explicit nil

### UnsetSourcePath
`func (o *InferenceRoute) UnsetSourcePath()`

UnsetSourcePath ensures that no value is present for SourcePath, not even an explicit nil

[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
