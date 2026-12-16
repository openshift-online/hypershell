# PlatformServiceAccountGetResponse

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Id** | **string** |  |
**Name** | **string** |  |
**Description** | Pointer to **NullableString** |  | [optional]
**CostCenter** | Pointer to **NullableString** |  | [optional]
**Status** | **string** |  |
**UserId** | Pointer to **NullableString** | The HyperShell user that represents this account in role bindings and gateway ownership | [optional]
**CreatedByUserId** | **NullableString** | The user who created the account over REST; null for an imported account | [readonly]
**RepositoryId** | **NullableString** | The importing Repository of an imported account (PLAT-PSA-23); null for a REST-created account | [readonly]
**SourceCommitSha** | Pointer to **NullableString** | The 40-hex commit from which the declarative .hypershell import last created or changed this resource (PLAT-DATA-11, \&quot;Source commit\&quot;). Null for a resource created directly through the REST API or hsctl apply. Set server-side from the import metadata only; read-only in the client contract. A change of it alone does not increment generation. | [optional] [readonly]
**SourcePath** | Pointer to **NullableString** | The path, relative to the repository root, of the file that declared this resource at source_commit_sha (PLAT-DATA-11, \&quot;Source path\&quot;). Empty for an imported resource that no file of the repository declares (a remote base or a generator), and null for a resource created directly through the REST API or hsctl apply. Set server-side only by an import write; read-only in the client contract. A REST value is ignored. | [optional] [readonly]
**RepositoryUrl** | **NullableString** | The url of the importing Repository, read at response time; null when repository_id is null or the Repository no longer exists | [readonly]
**FederatedCredentials** | [**[]PlatformServiceAccountFederatedCredential**](PlatformServiceAccountFederatedCredential.md) | The federated credentials of an imported account, ordered by name; empty for a REST-created account. Only the account&#39;s .hypershell declaration can set them (PLAT-PSA-24). | [readonly]
**ClientId** | **string** |  |
**Subject** | **string** |  |
**SecretGeneratedAt** | Pointer to **NullableTime** |  | [optional]
**DisabledAt** | Pointer to **NullableTime** |  | [optional]
**LastError** | Pointer to **NullableString** |  | [optional]
**CreatedAt** | **time.Time** |  |
**UpdatedAt** | **time.Time** |  |
**Owners** | Pointer to [**[]PlatformServiceAccountOwner**](PlatformServiceAccountOwner.md) | The current owners in owner order, at most 20. Present on list items and on the single-account response; the other responses omit it. | [optional]
**Conditions** | [**[]PlatformServiceAccountCondition**](PlatformServiceAccountCondition.md) | The observed state the control plane reports for an imported account, at most one condition of each type (PLAT-PSA-29); empty for a REST-created account. | [readonly]
**Connection** | Pointer to [**PlatformServiceAccountConnection**](PlatformServiceAccountConnection.md) |  | [optional]

## Methods

### NewPlatformServiceAccountGetResponse

`func NewPlatformServiceAccountGetResponse(id string, name string, status string, createdByUserId NullableString, repositoryId NullableString, repositoryUrl NullableString, federatedCredentials []PlatformServiceAccountFederatedCredential, clientId string, subject string, createdAt time.Time, updatedAt time.Time, conditions []PlatformServiceAccountCondition, ) *PlatformServiceAccountGetResponse`

NewPlatformServiceAccountGetResponse instantiates a new PlatformServiceAccountGetResponse object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewPlatformServiceAccountGetResponseWithDefaults

`func NewPlatformServiceAccountGetResponseWithDefaults() *PlatformServiceAccountGetResponse`

NewPlatformServiceAccountGetResponseWithDefaults instantiates a new PlatformServiceAccountGetResponse object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetId

`func (o *PlatformServiceAccountGetResponse) GetId() string`

GetId returns the Id field if non-nil, zero value otherwise.

### GetIdOk

`func (o *PlatformServiceAccountGetResponse) GetIdOk() (*string, bool)`

GetIdOk returns a tuple with the Id field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetId

`func (o *PlatformServiceAccountGetResponse) SetId(v string)`

SetId sets Id field to given value.


### GetName

`func (o *PlatformServiceAccountGetResponse) GetName() string`

GetName returns the Name field if non-nil, zero value otherwise.

### GetNameOk

`func (o *PlatformServiceAccountGetResponse) GetNameOk() (*string, bool)`

GetNameOk returns a tuple with the Name field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetName

`func (o *PlatformServiceAccountGetResponse) SetName(v string)`

SetName sets Name field to given value.


### GetDescription

`func (o *PlatformServiceAccountGetResponse) GetDescription() string`

GetDescription returns the Description field if non-nil, zero value otherwise.

### GetDescriptionOk

`func (o *PlatformServiceAccountGetResponse) GetDescriptionOk() (*string, bool)`

GetDescriptionOk returns a tuple with the Description field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetDescription

`func (o *PlatformServiceAccountGetResponse) SetDescription(v string)`

SetDescription sets Description field to given value.

### HasDescription

`func (o *PlatformServiceAccountGetResponse) HasDescription() bool`

HasDescription returns a boolean if a field has been set.

### SetDescriptionNil

`func (o *PlatformServiceAccountGetResponse) SetDescriptionNil(b bool)`

 SetDescriptionNil sets the value for Description to be an explicit nil

### UnsetDescription
`func (o *PlatformServiceAccountGetResponse) UnsetDescription()`

UnsetDescription ensures that no value is present for Description, not even an explicit nil
### GetCostCenter

`func (o *PlatformServiceAccountGetResponse) GetCostCenter() string`

GetCostCenter returns the CostCenter field if non-nil, zero value otherwise.

### GetCostCenterOk

`func (o *PlatformServiceAccountGetResponse) GetCostCenterOk() (*string, bool)`

GetCostCenterOk returns a tuple with the CostCenter field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCostCenter

`func (o *PlatformServiceAccountGetResponse) SetCostCenter(v string)`

SetCostCenter sets CostCenter field to given value.

### HasCostCenter

`func (o *PlatformServiceAccountGetResponse) HasCostCenter() bool`

HasCostCenter returns a boolean if a field has been set.

### SetCostCenterNil

`func (o *PlatformServiceAccountGetResponse) SetCostCenterNil(b bool)`

 SetCostCenterNil sets the value for CostCenter to be an explicit nil

### UnsetCostCenter
`func (o *PlatformServiceAccountGetResponse) UnsetCostCenter()`

UnsetCostCenter ensures that no value is present for CostCenter, not even an explicit nil
### GetStatus

`func (o *PlatformServiceAccountGetResponse) GetStatus() string`

GetStatus returns the Status field if non-nil, zero value otherwise.

### GetStatusOk

`func (o *PlatformServiceAccountGetResponse) GetStatusOk() (*string, bool)`

GetStatusOk returns a tuple with the Status field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetStatus

`func (o *PlatformServiceAccountGetResponse) SetStatus(v string)`

SetStatus sets Status field to given value.


### GetUserId

`func (o *PlatformServiceAccountGetResponse) GetUserId() string`

GetUserId returns the UserId field if non-nil, zero value otherwise.

### GetUserIdOk

`func (o *PlatformServiceAccountGetResponse) GetUserIdOk() (*string, bool)`

GetUserIdOk returns a tuple with the UserId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetUserId

`func (o *PlatformServiceAccountGetResponse) SetUserId(v string)`

SetUserId sets UserId field to given value.

### HasUserId

`func (o *PlatformServiceAccountGetResponse) HasUserId() bool`

HasUserId returns a boolean if a field has been set.

### SetUserIdNil

`func (o *PlatformServiceAccountGetResponse) SetUserIdNil(b bool)`

 SetUserIdNil sets the value for UserId to be an explicit nil

### UnsetUserId
`func (o *PlatformServiceAccountGetResponse) UnsetUserId()`

UnsetUserId ensures that no value is present for UserId, not even an explicit nil
### GetCreatedByUserId

`func (o *PlatformServiceAccountGetResponse) GetCreatedByUserId() string`

GetCreatedByUserId returns the CreatedByUserId field if non-nil, zero value otherwise.

### GetCreatedByUserIdOk

`func (o *PlatformServiceAccountGetResponse) GetCreatedByUserIdOk() (*string, bool)`

GetCreatedByUserIdOk returns a tuple with the CreatedByUserId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCreatedByUserId

`func (o *PlatformServiceAccountGetResponse) SetCreatedByUserId(v string)`

SetCreatedByUserId sets CreatedByUserId field to given value.


### SetCreatedByUserIdNil

`func (o *PlatformServiceAccountGetResponse) SetCreatedByUserIdNil(b bool)`

 SetCreatedByUserIdNil sets the value for CreatedByUserId to be an explicit nil

### UnsetCreatedByUserId
`func (o *PlatformServiceAccountGetResponse) UnsetCreatedByUserId()`

UnsetCreatedByUserId ensures that no value is present for CreatedByUserId, not even an explicit nil
### GetRepositoryId

`func (o *PlatformServiceAccountGetResponse) GetRepositoryId() string`

GetRepositoryId returns the RepositoryId field if non-nil, zero value otherwise.

### GetRepositoryIdOk

`func (o *PlatformServiceAccountGetResponse) GetRepositoryIdOk() (*string, bool)`

GetRepositoryIdOk returns a tuple with the RepositoryId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRepositoryId

`func (o *PlatformServiceAccountGetResponse) SetRepositoryId(v string)`

SetRepositoryId sets RepositoryId field to given value.


### SetRepositoryIdNil

`func (o *PlatformServiceAccountGetResponse) SetRepositoryIdNil(b bool)`

 SetRepositoryIdNil sets the value for RepositoryId to be an explicit nil

### UnsetRepositoryId
`func (o *PlatformServiceAccountGetResponse) UnsetRepositoryId()`

UnsetRepositoryId ensures that no value is present for RepositoryId, not even an explicit nil
### GetSourceCommitSha

`func (o *PlatformServiceAccountGetResponse) GetSourceCommitSha() string`

GetSourceCommitSha returns the SourceCommitSha field if non-nil, zero value otherwise.

### GetSourceCommitShaOk

`func (o *PlatformServiceAccountGetResponse) GetSourceCommitShaOk() (*string, bool)`

GetSourceCommitShaOk returns a tuple with the SourceCommitSha field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSourceCommitSha

`func (o *PlatformServiceAccountGetResponse) SetSourceCommitSha(v string)`

SetSourceCommitSha sets SourceCommitSha field to given value.

### HasSourceCommitSha

`func (o *PlatformServiceAccountGetResponse) HasSourceCommitSha() bool`

HasSourceCommitSha returns a boolean if a field has been set.

### SetSourceCommitShaNil

`func (o *PlatformServiceAccountGetResponse) SetSourceCommitShaNil(b bool)`

 SetSourceCommitShaNil sets the value for SourceCommitSha to be an explicit nil

### UnsetSourceCommitSha
`func (o *PlatformServiceAccountGetResponse) UnsetSourceCommitSha()`

UnsetSourceCommitSha ensures that no value is present for SourceCommitSha, not even an explicit nil
### GetSourcePath

`func (o *PlatformServiceAccountGetResponse) GetSourcePath() string`

GetSourcePath returns the SourcePath field if non-nil, zero value otherwise.

### GetSourcePathOk

`func (o *PlatformServiceAccountGetResponse) GetSourcePathOk() (*string, bool)`

GetSourcePathOk returns a tuple with the SourcePath field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSourcePath

`func (o *PlatformServiceAccountGetResponse) SetSourcePath(v string)`

SetSourcePath sets SourcePath field to given value.

### HasSourcePath

`func (o *PlatformServiceAccountGetResponse) HasSourcePath() bool`

HasSourcePath returns a boolean if a field has been set.

### SetSourcePathNil

`func (o *PlatformServiceAccountGetResponse) SetSourcePathNil(b bool)`

 SetSourcePathNil sets the value for SourcePath to be an explicit nil

### UnsetSourcePath
`func (o *PlatformServiceAccountGetResponse) UnsetSourcePath()`

UnsetSourcePath ensures that no value is present for SourcePath, not even an explicit nil
### GetRepositoryUrl

`func (o *PlatformServiceAccountGetResponse) GetRepositoryUrl() string`

GetRepositoryUrl returns the RepositoryUrl field if non-nil, zero value otherwise.

### GetRepositoryUrlOk

`func (o *PlatformServiceAccountGetResponse) GetRepositoryUrlOk() (*string, bool)`

GetRepositoryUrlOk returns a tuple with the RepositoryUrl field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRepositoryUrl

`func (o *PlatformServiceAccountGetResponse) SetRepositoryUrl(v string)`

SetRepositoryUrl sets RepositoryUrl field to given value.


### SetRepositoryUrlNil

`func (o *PlatformServiceAccountGetResponse) SetRepositoryUrlNil(b bool)`

 SetRepositoryUrlNil sets the value for RepositoryUrl to be an explicit nil

### UnsetRepositoryUrl
`func (o *PlatformServiceAccountGetResponse) UnsetRepositoryUrl()`

UnsetRepositoryUrl ensures that no value is present for RepositoryUrl, not even an explicit nil
### GetFederatedCredentials

`func (o *PlatformServiceAccountGetResponse) GetFederatedCredentials() []PlatformServiceAccountFederatedCredential`

GetFederatedCredentials returns the FederatedCredentials field if non-nil, zero value otherwise.

### GetFederatedCredentialsOk

`func (o *PlatformServiceAccountGetResponse) GetFederatedCredentialsOk() (*[]PlatformServiceAccountFederatedCredential, bool)`

GetFederatedCredentialsOk returns a tuple with the FederatedCredentials field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetFederatedCredentials

`func (o *PlatformServiceAccountGetResponse) SetFederatedCredentials(v []PlatformServiceAccountFederatedCredential)`

SetFederatedCredentials sets FederatedCredentials field to given value.


### GetClientId

`func (o *PlatformServiceAccountGetResponse) GetClientId() string`

GetClientId returns the ClientId field if non-nil, zero value otherwise.

### GetClientIdOk

`func (o *PlatformServiceAccountGetResponse) GetClientIdOk() (*string, bool)`

GetClientIdOk returns a tuple with the ClientId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetClientId

`func (o *PlatformServiceAccountGetResponse) SetClientId(v string)`

SetClientId sets ClientId field to given value.


### GetSubject

`func (o *PlatformServiceAccountGetResponse) GetSubject() string`

GetSubject returns the Subject field if non-nil, zero value otherwise.

### GetSubjectOk

`func (o *PlatformServiceAccountGetResponse) GetSubjectOk() (*string, bool)`

GetSubjectOk returns a tuple with the Subject field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSubject

`func (o *PlatformServiceAccountGetResponse) SetSubject(v string)`

SetSubject sets Subject field to given value.


### GetSecretGeneratedAt

`func (o *PlatformServiceAccountGetResponse) GetSecretGeneratedAt() time.Time`

GetSecretGeneratedAt returns the SecretGeneratedAt field if non-nil, zero value otherwise.

### GetSecretGeneratedAtOk

`func (o *PlatformServiceAccountGetResponse) GetSecretGeneratedAtOk() (*time.Time, bool)`

GetSecretGeneratedAtOk returns a tuple with the SecretGeneratedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSecretGeneratedAt

`func (o *PlatformServiceAccountGetResponse) SetSecretGeneratedAt(v time.Time)`

SetSecretGeneratedAt sets SecretGeneratedAt field to given value.

### HasSecretGeneratedAt

`func (o *PlatformServiceAccountGetResponse) HasSecretGeneratedAt() bool`

HasSecretGeneratedAt returns a boolean if a field has been set.

### SetSecretGeneratedAtNil

`func (o *PlatformServiceAccountGetResponse) SetSecretGeneratedAtNil(b bool)`

 SetSecretGeneratedAtNil sets the value for SecretGeneratedAt to be an explicit nil

### UnsetSecretGeneratedAt
`func (o *PlatformServiceAccountGetResponse) UnsetSecretGeneratedAt()`

UnsetSecretGeneratedAt ensures that no value is present for SecretGeneratedAt, not even an explicit nil
### GetDisabledAt

`func (o *PlatformServiceAccountGetResponse) GetDisabledAt() time.Time`

GetDisabledAt returns the DisabledAt field if non-nil, zero value otherwise.

### GetDisabledAtOk

`func (o *PlatformServiceAccountGetResponse) GetDisabledAtOk() (*time.Time, bool)`

GetDisabledAtOk returns a tuple with the DisabledAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetDisabledAt

`func (o *PlatformServiceAccountGetResponse) SetDisabledAt(v time.Time)`

SetDisabledAt sets DisabledAt field to given value.

### HasDisabledAt

`func (o *PlatformServiceAccountGetResponse) HasDisabledAt() bool`

HasDisabledAt returns a boolean if a field has been set.

### SetDisabledAtNil

`func (o *PlatformServiceAccountGetResponse) SetDisabledAtNil(b bool)`

 SetDisabledAtNil sets the value for DisabledAt to be an explicit nil

### UnsetDisabledAt
`func (o *PlatformServiceAccountGetResponse) UnsetDisabledAt()`

UnsetDisabledAt ensures that no value is present for DisabledAt, not even an explicit nil
### GetLastError

`func (o *PlatformServiceAccountGetResponse) GetLastError() string`

GetLastError returns the LastError field if non-nil, zero value otherwise.

### GetLastErrorOk

`func (o *PlatformServiceAccountGetResponse) GetLastErrorOk() (*string, bool)`

GetLastErrorOk returns a tuple with the LastError field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetLastError

`func (o *PlatformServiceAccountGetResponse) SetLastError(v string)`

SetLastError sets LastError field to given value.

### HasLastError

`func (o *PlatformServiceAccountGetResponse) HasLastError() bool`

HasLastError returns a boolean if a field has been set.

### SetLastErrorNil

`func (o *PlatformServiceAccountGetResponse) SetLastErrorNil(b bool)`

 SetLastErrorNil sets the value for LastError to be an explicit nil

### UnsetLastError
`func (o *PlatformServiceAccountGetResponse) UnsetLastError()`

UnsetLastError ensures that no value is present for LastError, not even an explicit nil
### GetCreatedAt

`func (o *PlatformServiceAccountGetResponse) GetCreatedAt() time.Time`

GetCreatedAt returns the CreatedAt field if non-nil, zero value otherwise.

### GetCreatedAtOk

`func (o *PlatformServiceAccountGetResponse) GetCreatedAtOk() (*time.Time, bool)`

GetCreatedAtOk returns a tuple with the CreatedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCreatedAt

`func (o *PlatformServiceAccountGetResponse) SetCreatedAt(v time.Time)`

SetCreatedAt sets CreatedAt field to given value.


### GetUpdatedAt

`func (o *PlatformServiceAccountGetResponse) GetUpdatedAt() time.Time`

GetUpdatedAt returns the UpdatedAt field if non-nil, zero value otherwise.

### GetUpdatedAtOk

`func (o *PlatformServiceAccountGetResponse) GetUpdatedAtOk() (*time.Time, bool)`

GetUpdatedAtOk returns a tuple with the UpdatedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetUpdatedAt

`func (o *PlatformServiceAccountGetResponse) SetUpdatedAt(v time.Time)`

SetUpdatedAt sets UpdatedAt field to given value.


### GetOwners

`func (o *PlatformServiceAccountGetResponse) GetOwners() []PlatformServiceAccountOwner`

GetOwners returns the Owners field if non-nil, zero value otherwise.

### GetOwnersOk

`func (o *PlatformServiceAccountGetResponse) GetOwnersOk() (*[]PlatformServiceAccountOwner, bool)`

GetOwnersOk returns a tuple with the Owners field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetOwners

`func (o *PlatformServiceAccountGetResponse) SetOwners(v []PlatformServiceAccountOwner)`

SetOwners sets Owners field to given value.

### HasOwners

`func (o *PlatformServiceAccountGetResponse) HasOwners() bool`

HasOwners returns a boolean if a field has been set.

### GetConditions

`func (o *PlatformServiceAccountGetResponse) GetConditions() []PlatformServiceAccountCondition`

GetConditions returns the Conditions field if non-nil, zero value otherwise.

### GetConditionsOk

`func (o *PlatformServiceAccountGetResponse) GetConditionsOk() (*[]PlatformServiceAccountCondition, bool)`

GetConditionsOk returns a tuple with the Conditions field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetConditions

`func (o *PlatformServiceAccountGetResponse) SetConditions(v []PlatformServiceAccountCondition)`

SetConditions sets Conditions field to given value.


### GetConnection

`func (o *PlatformServiceAccountGetResponse) GetConnection() PlatformServiceAccountConnection`

GetConnection returns the Connection field if non-nil, zero value otherwise.

### GetConnectionOk

`func (o *PlatformServiceAccountGetResponse) GetConnectionOk() (*PlatformServiceAccountConnection, bool)`

GetConnectionOk returns a tuple with the Connection field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetConnection

`func (o *PlatformServiceAccountGetResponse) SetConnection(v PlatformServiceAccountConnection)`

SetConnection sets Connection field to given value.

### HasConnection

`func (o *PlatformServiceAccountGetResponse) HasConnection() bool`

HasConnection returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
