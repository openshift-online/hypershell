# CITrust

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Id** | Pointer to **string** |  | [optional]
**Kind** | Pointer to **string** |  | [optional]
**Href** | Pointer to **string** |  | [optional]
**CreatedAt** | Pointer to **time.Time** |  | [optional]
**UpdatedAt** | Pointer to **time.Time** |  | [optional]
**Name** | Pointer to **string** | Queryable find-by-name key (SDLC-CONF-13). Optional on create; defaults to a stable identity derived from ci_provider_id/gateway_id/role when not supplied. | [optional]
**CiProviderId** | **string** | Reference to the CIProvider whose issuer is trusted |
**GatewayId** | **string** | Reference to the Gateway this CI may operate |
**Subject** | [**CITrustAllOfSubject**](CITrustAllOfSubject.md) |  |
**Role** | **string** | The gateway role granted to the federated CI session |
**RepositoryId** | Pointer to **string** | Repository that owns this CITrust through the control-plane .hypershell import. Null for trusts created directly through the REST API or hsctl apply. Set server-side; read-only in the client contract. | [optional] [readonly]
**SourceCommitSha** | Pointer to **NullableString** | The 40-hex commit from which the declarative .hypershell import last created or changed this resource (PLAT-DATA-11, \&quot;Source commit\&quot;). Null for a resource created directly through the REST API or hsctl apply. Set server-side from the import metadata only; read-only in the client contract. | [optional] [readonly]
**SourcePath** | Pointer to **NullableString** | The path, relative to the repository root, of the file that declared this resource at source_commit_sha (PLAT-DATA-11, \&quot;Source path\&quot;). Empty for an imported resource that no file of the repository declares (a remote base or a generator), and null for a resource created directly through the REST API or hsctl apply. Set server-side only by an import write; read-only in the client contract. A REST value is ignored. | [optional] [readonly]
**RegisteredRepositoryId** | Pointer to **string** | The Repository registration of the repository that the subject names, recorded at create and at a subject or ci_provider_id change (PLAT-DATA-42). Empty when no registration was found. | [optional] [readonly]
**RepositoryRegistration** | Pointer to **string** | verified, repository_not_verified, or repository_not_registered; computed at read time | [optional] [readonly]
**EnforceWouldBlock** | Pointer to **[]string** | What the verification mode enforce blocks for this CITrust; computed at read time | [optional] [readonly]
**Status** | Pointer to [**CITrustAllOfStatus**](CITrustAllOfStatus.md) |  | [optional]

## Methods

### NewCITrust

`func NewCITrust(ciProviderId string, gatewayId string, subject CITrustAllOfSubject, role string, ) *CITrust`

NewCITrust instantiates a new CITrust object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewCITrustWithDefaults

`func NewCITrustWithDefaults() *CITrust`

NewCITrustWithDefaults instantiates a new CITrust object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetId

`func (o *CITrust) GetId() string`

GetId returns the Id field if non-nil, zero value otherwise.

### GetIdOk

`func (o *CITrust) GetIdOk() (*string, bool)`

GetIdOk returns a tuple with the Id field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetId

`func (o *CITrust) SetId(v string)`

SetId sets Id field to given value.

### HasId

`func (o *CITrust) HasId() bool`

HasId returns a boolean if a field has been set.

### GetKind

`func (o *CITrust) GetKind() string`

GetKind returns the Kind field if non-nil, zero value otherwise.

### GetKindOk

`func (o *CITrust) GetKindOk() (*string, bool)`

GetKindOk returns a tuple with the Kind field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetKind

`func (o *CITrust) SetKind(v string)`

SetKind sets Kind field to given value.

### HasKind

`func (o *CITrust) HasKind() bool`

HasKind returns a boolean if a field has been set.

### GetHref

`func (o *CITrust) GetHref() string`

GetHref returns the Href field if non-nil, zero value otherwise.

### GetHrefOk

`func (o *CITrust) GetHrefOk() (*string, bool)`

GetHrefOk returns a tuple with the Href field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetHref

`func (o *CITrust) SetHref(v string)`

SetHref sets Href field to given value.

### HasHref

`func (o *CITrust) HasHref() bool`

HasHref returns a boolean if a field has been set.

### GetCreatedAt

`func (o *CITrust) GetCreatedAt() time.Time`

GetCreatedAt returns the CreatedAt field if non-nil, zero value otherwise.

### GetCreatedAtOk

`func (o *CITrust) GetCreatedAtOk() (*time.Time, bool)`

GetCreatedAtOk returns a tuple with the CreatedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCreatedAt

`func (o *CITrust) SetCreatedAt(v time.Time)`

SetCreatedAt sets CreatedAt field to given value.

### HasCreatedAt

`func (o *CITrust) HasCreatedAt() bool`

HasCreatedAt returns a boolean if a field has been set.

### GetUpdatedAt

`func (o *CITrust) GetUpdatedAt() time.Time`

GetUpdatedAt returns the UpdatedAt field if non-nil, zero value otherwise.

### GetUpdatedAtOk

`func (o *CITrust) GetUpdatedAtOk() (*time.Time, bool)`

GetUpdatedAtOk returns a tuple with the UpdatedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetUpdatedAt

`func (o *CITrust) SetUpdatedAt(v time.Time)`

SetUpdatedAt sets UpdatedAt field to given value.

### HasUpdatedAt

`func (o *CITrust) HasUpdatedAt() bool`

HasUpdatedAt returns a boolean if a field has been set.

### GetName

`func (o *CITrust) GetName() string`

GetName returns the Name field if non-nil, zero value otherwise.

### GetNameOk

`func (o *CITrust) GetNameOk() (*string, bool)`

GetNameOk returns a tuple with the Name field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetName

`func (o *CITrust) SetName(v string)`

SetName sets Name field to given value.

### HasName

`func (o *CITrust) HasName() bool`

HasName returns a boolean if a field has been set.

### GetCiProviderId

`func (o *CITrust) GetCiProviderId() string`

GetCiProviderId returns the CiProviderId field if non-nil, zero value otherwise.

### GetCiProviderIdOk

`func (o *CITrust) GetCiProviderIdOk() (*string, bool)`

GetCiProviderIdOk returns a tuple with the CiProviderId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCiProviderId

`func (o *CITrust) SetCiProviderId(v string)`

SetCiProviderId sets CiProviderId field to given value.


### GetGatewayId

`func (o *CITrust) GetGatewayId() string`

GetGatewayId returns the GatewayId field if non-nil, zero value otherwise.

### GetGatewayIdOk

`func (o *CITrust) GetGatewayIdOk() (*string, bool)`

GetGatewayIdOk returns a tuple with the GatewayId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetGatewayId

`func (o *CITrust) SetGatewayId(v string)`

SetGatewayId sets GatewayId field to given value.


### GetSubject

`func (o *CITrust) GetSubject() CITrustAllOfSubject`

GetSubject returns the Subject field if non-nil, zero value otherwise.

### GetSubjectOk

`func (o *CITrust) GetSubjectOk() (*CITrustAllOfSubject, bool)`

GetSubjectOk returns a tuple with the Subject field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSubject

`func (o *CITrust) SetSubject(v CITrustAllOfSubject)`

SetSubject sets Subject field to given value.


### GetRole

`func (o *CITrust) GetRole() string`

GetRole returns the Role field if non-nil, zero value otherwise.

### GetRoleOk

`func (o *CITrust) GetRoleOk() (*string, bool)`

GetRoleOk returns a tuple with the Role field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRole

`func (o *CITrust) SetRole(v string)`

SetRole sets Role field to given value.


### GetRepositoryId

`func (o *CITrust) GetRepositoryId() string`

GetRepositoryId returns the RepositoryId field if non-nil, zero value otherwise.

### GetRepositoryIdOk

`func (o *CITrust) GetRepositoryIdOk() (*string, bool)`

GetRepositoryIdOk returns a tuple with the RepositoryId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRepositoryId

`func (o *CITrust) SetRepositoryId(v string)`

SetRepositoryId sets RepositoryId field to given value.

### HasRepositoryId

`func (o *CITrust) HasRepositoryId() bool`

HasRepositoryId returns a boolean if a field has been set.

### GetSourceCommitSha

`func (o *CITrust) GetSourceCommitSha() string`

GetSourceCommitSha returns the SourceCommitSha field if non-nil, zero value otherwise.

### GetSourceCommitShaOk

`func (o *CITrust) GetSourceCommitShaOk() (*string, bool)`

GetSourceCommitShaOk returns a tuple with the SourceCommitSha field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSourceCommitSha

`func (o *CITrust) SetSourceCommitSha(v string)`

SetSourceCommitSha sets SourceCommitSha field to given value.

### HasSourceCommitSha

`func (o *CITrust) HasSourceCommitSha() bool`

HasSourceCommitSha returns a boolean if a field has been set.

### SetSourceCommitShaNil

`func (o *CITrust) SetSourceCommitShaNil(b bool)`

 SetSourceCommitShaNil sets the value for SourceCommitSha to be an explicit nil

### UnsetSourceCommitSha
`func (o *CITrust) UnsetSourceCommitSha()`

UnsetSourceCommitSha ensures that no value is present for SourceCommitSha, not even an explicit nil
### GetSourcePath

`func (o *CITrust) GetSourcePath() string`

GetSourcePath returns the SourcePath field if non-nil, zero value otherwise.

### GetSourcePathOk

`func (o *CITrust) GetSourcePathOk() (*string, bool)`

GetSourcePathOk returns a tuple with the SourcePath field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSourcePath

`func (o *CITrust) SetSourcePath(v string)`

SetSourcePath sets SourcePath field to given value.

### HasSourcePath

`func (o *CITrust) HasSourcePath() bool`

HasSourcePath returns a boolean if a field has been set.

### SetSourcePathNil

`func (o *CITrust) SetSourcePathNil(b bool)`

 SetSourcePathNil sets the value for SourcePath to be an explicit nil

### UnsetSourcePath
`func (o *CITrust) UnsetSourcePath()`

UnsetSourcePath ensures that no value is present for SourcePath, not even an explicit nil
### GetRegisteredRepositoryId

`func (o *CITrust) GetRegisteredRepositoryId() string`

GetRegisteredRepositoryId returns the RegisteredRepositoryId field if non-nil, zero value otherwise.

### GetRegisteredRepositoryIdOk

`func (o *CITrust) GetRegisteredRepositoryIdOk() (*string, bool)`

GetRegisteredRepositoryIdOk returns a tuple with the RegisteredRepositoryId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRegisteredRepositoryId

`func (o *CITrust) SetRegisteredRepositoryId(v string)`

SetRegisteredRepositoryId sets RegisteredRepositoryId field to given value.

### HasRegisteredRepositoryId

`func (o *CITrust) HasRegisteredRepositoryId() bool`

HasRegisteredRepositoryId returns a boolean if a field has been set.

### GetRepositoryRegistration

`func (o *CITrust) GetRepositoryRegistration() string`

GetRepositoryRegistration returns the RepositoryRegistration field if non-nil, zero value otherwise.

### GetRepositoryRegistrationOk

`func (o *CITrust) GetRepositoryRegistrationOk() (*string, bool)`

GetRepositoryRegistrationOk returns a tuple with the RepositoryRegistration field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRepositoryRegistration

`func (o *CITrust) SetRepositoryRegistration(v string)`

SetRepositoryRegistration sets RepositoryRegistration field to given value.

### HasRepositoryRegistration

`func (o *CITrust) HasRepositoryRegistration() bool`

HasRepositoryRegistration returns a boolean if a field has been set.

### GetEnforceWouldBlock

`func (o *CITrust) GetEnforceWouldBlock() []string`

GetEnforceWouldBlock returns the EnforceWouldBlock field if non-nil, zero value otherwise.

### GetEnforceWouldBlockOk

`func (o *CITrust) GetEnforceWouldBlockOk() (*[]string, bool)`

GetEnforceWouldBlockOk returns a tuple with the EnforceWouldBlock field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetEnforceWouldBlock

`func (o *CITrust) SetEnforceWouldBlock(v []string)`

SetEnforceWouldBlock sets EnforceWouldBlock field to given value.

### HasEnforceWouldBlock

`func (o *CITrust) HasEnforceWouldBlock() bool`

HasEnforceWouldBlock returns a boolean if a field has been set.

### GetStatus

`func (o *CITrust) GetStatus() CITrustAllOfStatus`

GetStatus returns the Status field if non-nil, zero value otherwise.

### GetStatusOk

`func (o *CITrust) GetStatusOk() (*CITrustAllOfStatus, bool)`

GetStatusOk returns a tuple with the Status field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetStatus

`func (o *CITrust) SetStatus(v CITrustAllOfStatus)`

SetStatus sets Status field to given value.

### HasStatus

`func (o *CITrust) HasStatus() bool`

HasStatus returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
