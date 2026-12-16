# PlatformServiceAccountSecretResponse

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
**Credential** | [**PlatformServiceAccountCredential**](PlatformServiceAccountCredential.md) |  |

## Methods

### NewPlatformServiceAccountSecretResponse

`func NewPlatformServiceAccountSecretResponse(id string, name string, status string, createdByUserId NullableString, repositoryId NullableString, repositoryUrl NullableString, federatedCredentials []PlatformServiceAccountFederatedCredential, clientId string, subject string, createdAt time.Time, updatedAt time.Time, conditions []PlatformServiceAccountCondition, credential PlatformServiceAccountCredential, ) *PlatformServiceAccountSecretResponse`

NewPlatformServiceAccountSecretResponse instantiates a new PlatformServiceAccountSecretResponse object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewPlatformServiceAccountSecretResponseWithDefaults

`func NewPlatformServiceAccountSecretResponseWithDefaults() *PlatformServiceAccountSecretResponse`

NewPlatformServiceAccountSecretResponseWithDefaults instantiates a new PlatformServiceAccountSecretResponse object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetId

`func (o *PlatformServiceAccountSecretResponse) GetId() string`

GetId returns the Id field if non-nil, zero value otherwise.

### GetIdOk

`func (o *PlatformServiceAccountSecretResponse) GetIdOk() (*string, bool)`

GetIdOk returns a tuple with the Id field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetId

`func (o *PlatformServiceAccountSecretResponse) SetId(v string)`

SetId sets Id field to given value.


### GetName

`func (o *PlatformServiceAccountSecretResponse) GetName() string`

GetName returns the Name field if non-nil, zero value otherwise.

### GetNameOk

`func (o *PlatformServiceAccountSecretResponse) GetNameOk() (*string, bool)`

GetNameOk returns a tuple with the Name field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetName

`func (o *PlatformServiceAccountSecretResponse) SetName(v string)`

SetName sets Name field to given value.


### GetDescription

`func (o *PlatformServiceAccountSecretResponse) GetDescription() string`

GetDescription returns the Description field if non-nil, zero value otherwise.

### GetDescriptionOk

`func (o *PlatformServiceAccountSecretResponse) GetDescriptionOk() (*string, bool)`

GetDescriptionOk returns a tuple with the Description field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetDescription

`func (o *PlatformServiceAccountSecretResponse) SetDescription(v string)`

SetDescription sets Description field to given value.

### HasDescription

`func (o *PlatformServiceAccountSecretResponse) HasDescription() bool`

HasDescription returns a boolean if a field has been set.

### SetDescriptionNil

`func (o *PlatformServiceAccountSecretResponse) SetDescriptionNil(b bool)`

 SetDescriptionNil sets the value for Description to be an explicit nil

### UnsetDescription
`func (o *PlatformServiceAccountSecretResponse) UnsetDescription()`

UnsetDescription ensures that no value is present for Description, not even an explicit nil
### GetCostCenter

`func (o *PlatformServiceAccountSecretResponse) GetCostCenter() string`

GetCostCenter returns the CostCenter field if non-nil, zero value otherwise.

### GetCostCenterOk

`func (o *PlatformServiceAccountSecretResponse) GetCostCenterOk() (*string, bool)`

GetCostCenterOk returns a tuple with the CostCenter field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCostCenter

`func (o *PlatformServiceAccountSecretResponse) SetCostCenter(v string)`

SetCostCenter sets CostCenter field to given value.

### HasCostCenter

`func (o *PlatformServiceAccountSecretResponse) HasCostCenter() bool`

HasCostCenter returns a boolean if a field has been set.

### SetCostCenterNil

`func (o *PlatformServiceAccountSecretResponse) SetCostCenterNil(b bool)`

 SetCostCenterNil sets the value for CostCenter to be an explicit nil

### UnsetCostCenter
`func (o *PlatformServiceAccountSecretResponse) UnsetCostCenter()`

UnsetCostCenter ensures that no value is present for CostCenter, not even an explicit nil
### GetStatus

`func (o *PlatformServiceAccountSecretResponse) GetStatus() string`

GetStatus returns the Status field if non-nil, zero value otherwise.

### GetStatusOk

`func (o *PlatformServiceAccountSecretResponse) GetStatusOk() (*string, bool)`

GetStatusOk returns a tuple with the Status field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetStatus

`func (o *PlatformServiceAccountSecretResponse) SetStatus(v string)`

SetStatus sets Status field to given value.


### GetUserId

`func (o *PlatformServiceAccountSecretResponse) GetUserId() string`

GetUserId returns the UserId field if non-nil, zero value otherwise.

### GetUserIdOk

`func (o *PlatformServiceAccountSecretResponse) GetUserIdOk() (*string, bool)`

GetUserIdOk returns a tuple with the UserId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetUserId

`func (o *PlatformServiceAccountSecretResponse) SetUserId(v string)`

SetUserId sets UserId field to given value.

### HasUserId

`func (o *PlatformServiceAccountSecretResponse) HasUserId() bool`

HasUserId returns a boolean if a field has been set.

### SetUserIdNil

`func (o *PlatformServiceAccountSecretResponse) SetUserIdNil(b bool)`

 SetUserIdNil sets the value for UserId to be an explicit nil

### UnsetUserId
`func (o *PlatformServiceAccountSecretResponse) UnsetUserId()`

UnsetUserId ensures that no value is present for UserId, not even an explicit nil
### GetCreatedByUserId

`func (o *PlatformServiceAccountSecretResponse) GetCreatedByUserId() string`

GetCreatedByUserId returns the CreatedByUserId field if non-nil, zero value otherwise.

### GetCreatedByUserIdOk

`func (o *PlatformServiceAccountSecretResponse) GetCreatedByUserIdOk() (*string, bool)`

GetCreatedByUserIdOk returns a tuple with the CreatedByUserId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCreatedByUserId

`func (o *PlatformServiceAccountSecretResponse) SetCreatedByUserId(v string)`

SetCreatedByUserId sets CreatedByUserId field to given value.


### SetCreatedByUserIdNil

`func (o *PlatformServiceAccountSecretResponse) SetCreatedByUserIdNil(b bool)`

 SetCreatedByUserIdNil sets the value for CreatedByUserId to be an explicit nil

### UnsetCreatedByUserId
`func (o *PlatformServiceAccountSecretResponse) UnsetCreatedByUserId()`

UnsetCreatedByUserId ensures that no value is present for CreatedByUserId, not even an explicit nil
### GetRepositoryId

`func (o *PlatformServiceAccountSecretResponse) GetRepositoryId() string`

GetRepositoryId returns the RepositoryId field if non-nil, zero value otherwise.

### GetRepositoryIdOk

`func (o *PlatformServiceAccountSecretResponse) GetRepositoryIdOk() (*string, bool)`

GetRepositoryIdOk returns a tuple with the RepositoryId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRepositoryId

`func (o *PlatformServiceAccountSecretResponse) SetRepositoryId(v string)`

SetRepositoryId sets RepositoryId field to given value.


### SetRepositoryIdNil

`func (o *PlatformServiceAccountSecretResponse) SetRepositoryIdNil(b bool)`

 SetRepositoryIdNil sets the value for RepositoryId to be an explicit nil

### UnsetRepositoryId
`func (o *PlatformServiceAccountSecretResponse) UnsetRepositoryId()`

UnsetRepositoryId ensures that no value is present for RepositoryId, not even an explicit nil
### GetSourceCommitSha

`func (o *PlatformServiceAccountSecretResponse) GetSourceCommitSha() string`

GetSourceCommitSha returns the SourceCommitSha field if non-nil, zero value otherwise.

### GetSourceCommitShaOk

`func (o *PlatformServiceAccountSecretResponse) GetSourceCommitShaOk() (*string, bool)`

GetSourceCommitShaOk returns a tuple with the SourceCommitSha field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSourceCommitSha

`func (o *PlatformServiceAccountSecretResponse) SetSourceCommitSha(v string)`

SetSourceCommitSha sets SourceCommitSha field to given value.

### HasSourceCommitSha

`func (o *PlatformServiceAccountSecretResponse) HasSourceCommitSha() bool`

HasSourceCommitSha returns a boolean if a field has been set.

### SetSourceCommitShaNil

`func (o *PlatformServiceAccountSecretResponse) SetSourceCommitShaNil(b bool)`

 SetSourceCommitShaNil sets the value for SourceCommitSha to be an explicit nil

### UnsetSourceCommitSha
`func (o *PlatformServiceAccountSecretResponse) UnsetSourceCommitSha()`

UnsetSourceCommitSha ensures that no value is present for SourceCommitSha, not even an explicit nil
### GetSourcePath

`func (o *PlatformServiceAccountSecretResponse) GetSourcePath() string`

GetSourcePath returns the SourcePath field if non-nil, zero value otherwise.

### GetSourcePathOk

`func (o *PlatformServiceAccountSecretResponse) GetSourcePathOk() (*string, bool)`

GetSourcePathOk returns a tuple with the SourcePath field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSourcePath

`func (o *PlatformServiceAccountSecretResponse) SetSourcePath(v string)`

SetSourcePath sets SourcePath field to given value.

### HasSourcePath

`func (o *PlatformServiceAccountSecretResponse) HasSourcePath() bool`

HasSourcePath returns a boolean if a field has been set.

### SetSourcePathNil

`func (o *PlatformServiceAccountSecretResponse) SetSourcePathNil(b bool)`

 SetSourcePathNil sets the value for SourcePath to be an explicit nil

### UnsetSourcePath
`func (o *PlatformServiceAccountSecretResponse) UnsetSourcePath()`

UnsetSourcePath ensures that no value is present for SourcePath, not even an explicit nil
### GetRepositoryUrl

`func (o *PlatformServiceAccountSecretResponse) GetRepositoryUrl() string`

GetRepositoryUrl returns the RepositoryUrl field if non-nil, zero value otherwise.

### GetRepositoryUrlOk

`func (o *PlatformServiceAccountSecretResponse) GetRepositoryUrlOk() (*string, bool)`

GetRepositoryUrlOk returns a tuple with the RepositoryUrl field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRepositoryUrl

`func (o *PlatformServiceAccountSecretResponse) SetRepositoryUrl(v string)`

SetRepositoryUrl sets RepositoryUrl field to given value.


### SetRepositoryUrlNil

`func (o *PlatformServiceAccountSecretResponse) SetRepositoryUrlNil(b bool)`

 SetRepositoryUrlNil sets the value for RepositoryUrl to be an explicit nil

### UnsetRepositoryUrl
`func (o *PlatformServiceAccountSecretResponse) UnsetRepositoryUrl()`

UnsetRepositoryUrl ensures that no value is present for RepositoryUrl, not even an explicit nil
### GetFederatedCredentials

`func (o *PlatformServiceAccountSecretResponse) GetFederatedCredentials() []PlatformServiceAccountFederatedCredential`

GetFederatedCredentials returns the FederatedCredentials field if non-nil, zero value otherwise.

### GetFederatedCredentialsOk

`func (o *PlatformServiceAccountSecretResponse) GetFederatedCredentialsOk() (*[]PlatformServiceAccountFederatedCredential, bool)`

GetFederatedCredentialsOk returns a tuple with the FederatedCredentials field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetFederatedCredentials

`func (o *PlatformServiceAccountSecretResponse) SetFederatedCredentials(v []PlatformServiceAccountFederatedCredential)`

SetFederatedCredentials sets FederatedCredentials field to given value.


### GetClientId

`func (o *PlatformServiceAccountSecretResponse) GetClientId() string`

GetClientId returns the ClientId field if non-nil, zero value otherwise.

### GetClientIdOk

`func (o *PlatformServiceAccountSecretResponse) GetClientIdOk() (*string, bool)`

GetClientIdOk returns a tuple with the ClientId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetClientId

`func (o *PlatformServiceAccountSecretResponse) SetClientId(v string)`

SetClientId sets ClientId field to given value.


### GetSubject

`func (o *PlatformServiceAccountSecretResponse) GetSubject() string`

GetSubject returns the Subject field if non-nil, zero value otherwise.

### GetSubjectOk

`func (o *PlatformServiceAccountSecretResponse) GetSubjectOk() (*string, bool)`

GetSubjectOk returns a tuple with the Subject field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSubject

`func (o *PlatformServiceAccountSecretResponse) SetSubject(v string)`

SetSubject sets Subject field to given value.


### GetSecretGeneratedAt

`func (o *PlatformServiceAccountSecretResponse) GetSecretGeneratedAt() time.Time`

GetSecretGeneratedAt returns the SecretGeneratedAt field if non-nil, zero value otherwise.

### GetSecretGeneratedAtOk

`func (o *PlatformServiceAccountSecretResponse) GetSecretGeneratedAtOk() (*time.Time, bool)`

GetSecretGeneratedAtOk returns a tuple with the SecretGeneratedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSecretGeneratedAt

`func (o *PlatformServiceAccountSecretResponse) SetSecretGeneratedAt(v time.Time)`

SetSecretGeneratedAt sets SecretGeneratedAt field to given value.

### HasSecretGeneratedAt

`func (o *PlatformServiceAccountSecretResponse) HasSecretGeneratedAt() bool`

HasSecretGeneratedAt returns a boolean if a field has been set.

### SetSecretGeneratedAtNil

`func (o *PlatformServiceAccountSecretResponse) SetSecretGeneratedAtNil(b bool)`

 SetSecretGeneratedAtNil sets the value for SecretGeneratedAt to be an explicit nil

### UnsetSecretGeneratedAt
`func (o *PlatformServiceAccountSecretResponse) UnsetSecretGeneratedAt()`

UnsetSecretGeneratedAt ensures that no value is present for SecretGeneratedAt, not even an explicit nil
### GetDisabledAt

`func (o *PlatformServiceAccountSecretResponse) GetDisabledAt() time.Time`

GetDisabledAt returns the DisabledAt field if non-nil, zero value otherwise.

### GetDisabledAtOk

`func (o *PlatformServiceAccountSecretResponse) GetDisabledAtOk() (*time.Time, bool)`

GetDisabledAtOk returns a tuple with the DisabledAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetDisabledAt

`func (o *PlatformServiceAccountSecretResponse) SetDisabledAt(v time.Time)`

SetDisabledAt sets DisabledAt field to given value.

### HasDisabledAt

`func (o *PlatformServiceAccountSecretResponse) HasDisabledAt() bool`

HasDisabledAt returns a boolean if a field has been set.

### SetDisabledAtNil

`func (o *PlatformServiceAccountSecretResponse) SetDisabledAtNil(b bool)`

 SetDisabledAtNil sets the value for DisabledAt to be an explicit nil

### UnsetDisabledAt
`func (o *PlatformServiceAccountSecretResponse) UnsetDisabledAt()`

UnsetDisabledAt ensures that no value is present for DisabledAt, not even an explicit nil
### GetLastError

`func (o *PlatformServiceAccountSecretResponse) GetLastError() string`

GetLastError returns the LastError field if non-nil, zero value otherwise.

### GetLastErrorOk

`func (o *PlatformServiceAccountSecretResponse) GetLastErrorOk() (*string, bool)`

GetLastErrorOk returns a tuple with the LastError field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetLastError

`func (o *PlatformServiceAccountSecretResponse) SetLastError(v string)`

SetLastError sets LastError field to given value.

### HasLastError

`func (o *PlatformServiceAccountSecretResponse) HasLastError() bool`

HasLastError returns a boolean if a field has been set.

### SetLastErrorNil

`func (o *PlatformServiceAccountSecretResponse) SetLastErrorNil(b bool)`

 SetLastErrorNil sets the value for LastError to be an explicit nil

### UnsetLastError
`func (o *PlatformServiceAccountSecretResponse) UnsetLastError()`

UnsetLastError ensures that no value is present for LastError, not even an explicit nil
### GetCreatedAt

`func (o *PlatformServiceAccountSecretResponse) GetCreatedAt() time.Time`

GetCreatedAt returns the CreatedAt field if non-nil, zero value otherwise.

### GetCreatedAtOk

`func (o *PlatformServiceAccountSecretResponse) GetCreatedAtOk() (*time.Time, bool)`

GetCreatedAtOk returns a tuple with the CreatedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCreatedAt

`func (o *PlatformServiceAccountSecretResponse) SetCreatedAt(v time.Time)`

SetCreatedAt sets CreatedAt field to given value.


### GetUpdatedAt

`func (o *PlatformServiceAccountSecretResponse) GetUpdatedAt() time.Time`

GetUpdatedAt returns the UpdatedAt field if non-nil, zero value otherwise.

### GetUpdatedAtOk

`func (o *PlatformServiceAccountSecretResponse) GetUpdatedAtOk() (*time.Time, bool)`

GetUpdatedAtOk returns a tuple with the UpdatedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetUpdatedAt

`func (o *PlatformServiceAccountSecretResponse) SetUpdatedAt(v time.Time)`

SetUpdatedAt sets UpdatedAt field to given value.


### GetOwners

`func (o *PlatformServiceAccountSecretResponse) GetOwners() []PlatformServiceAccountOwner`

GetOwners returns the Owners field if non-nil, zero value otherwise.

### GetOwnersOk

`func (o *PlatformServiceAccountSecretResponse) GetOwnersOk() (*[]PlatformServiceAccountOwner, bool)`

GetOwnersOk returns a tuple with the Owners field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetOwners

`func (o *PlatformServiceAccountSecretResponse) SetOwners(v []PlatformServiceAccountOwner)`

SetOwners sets Owners field to given value.

### HasOwners

`func (o *PlatformServiceAccountSecretResponse) HasOwners() bool`

HasOwners returns a boolean if a field has been set.

### GetConditions

`func (o *PlatformServiceAccountSecretResponse) GetConditions() []PlatformServiceAccountCondition`

GetConditions returns the Conditions field if non-nil, zero value otherwise.

### GetConditionsOk

`func (o *PlatformServiceAccountSecretResponse) GetConditionsOk() (*[]PlatformServiceAccountCondition, bool)`

GetConditionsOk returns a tuple with the Conditions field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetConditions

`func (o *PlatformServiceAccountSecretResponse) SetConditions(v []PlatformServiceAccountCondition)`

SetConditions sets Conditions field to given value.


### GetCredential

`func (o *PlatformServiceAccountSecretResponse) GetCredential() PlatformServiceAccountCredential`

GetCredential returns the Credential field if non-nil, zero value otherwise.

### GetCredentialOk

`func (o *PlatformServiceAccountSecretResponse) GetCredentialOk() (*PlatformServiceAccountCredential, bool)`

GetCredentialOk returns a tuple with the Credential field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCredential

`func (o *PlatformServiceAccountSecretResponse) SetCredential(v PlatformServiceAccountCredential)`

SetCredential sets Credential field to given value.



[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
