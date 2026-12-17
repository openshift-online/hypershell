# Repository

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Id** | Pointer to **string** |  | [optional]
**Kind** | Pointer to **string** |  | [optional]
**Href** | Pointer to **string** |  | [optional]
**CreatedAt** | Pointer to **time.Time** |  | [optional]
**UpdatedAt** | Pointer to **time.Time** |  | [optional]
**Name** | **string** | Human-readable identifier for the repository registration |
**Url** | **string** | Git remote URL (e.g. https://github.com/openshift-online/hypershell) |
**Provider** | **string** | Provider type the credential targets: github (extensible) |
**SecretSourceId** | Pointer to **string** | Optional reference to a SecretSource holding the provider credential. Omit for a public repository, which is read anonymously. | [optional]
**DefaultBranch** | Pointer to **string** | Branch the import process reads when none is otherwise specified | [optional]
**ImportPath** | Pointer to **string** | Directory within the repository to import (default .hypershell) | [optional]
**Status** | Pointer to **string** | Registration/import health | [optional] [readonly]
**ForgeRepositoryId** | Pointer to **string** | Immutable forge repository id, recorded once from the forge | [optional] [readonly]
**ForgeOwnerId** | Pointer to **string** | Immutable forge owner id, recorded once from the forge | [optional] [readonly]
**ForgeFullName** | Pointer to **string** | Current owner/name that the forge reports | [optional] [readonly]
**ForgeDefaultBranch** | Pointer to **string** | Current default branch that the forge reports | [optional] [readonly]
**Registrant** | Pointer to **string** | Username of the user who created the registration | [optional] [readonly]
**Owners** | Pointer to **[]string** | Valid owners of the last matching registration file entry | [optional] [readonly]
**VerificationState** | Pointer to **string** | Pending, Verified, Unverified, Superseded, or Expired | [optional] [readonly]
**VerificationReason** | Pointer to **string** | Reason of the last state change or observation | [optional] [readonly]
**ChallengeId** | Pointer to **string** | Public id of the registration challenge (hsreg-&lt;id&gt;) | [optional] [readonly]
**Challenge** | Pointer to **string** | Secret challenge; present only for the registrant and the owners | [optional] [readonly]
**InstanceUrl** | Pointer to **string** | Normalized instance URL that a matching registration entry names; empty when unset | [optional] [readonly]
**PendingExpiresAt** | Pointer to **NullableTime** | Expiry of a Pending registration in mode enforce; null in mode observe | [optional] [readonly]
**VerifiedAt** | Pointer to **NullableTime** | Time of the last move to Verified | [optional] [readonly]
**VerifiedCommitSha** | Pointer to **string** | Commit of the last matching observation | [optional] [readonly]
**PullRequest** | Pointer to [**NullableRepositoryPullRequest**](RepositoryPullRequest.md) |  | [optional]
**ImportSource** | Pointer to **string** | verified_commit, legacy, or none | [optional] [readonly]
**ImportAllowed** | Pointer to **bool** | True when import_source is not none | [optional] [readonly]
**VerificationRequestedAt** | Pointer to **NullableTime** | Time of the last accepted verification request | [optional] [readonly]
**VerificationRequestAnsweredAt** | Pointer to **NullableTime** | The last_checked_at of the report that answered the verification request of verification_requested_at; null before the first answer. The request is unanswered while it is null or earlier than verification_requested_at (PLAT-DATA-43) | [optional] [readonly]
**LastCheckedAt** | Pointer to **NullableTime** | Time at which the API server accepted the last observation report, whatever its result; null before the first one | [optional] [readonly]
**LastCheckReason** | Pointer to **string** | Outcome of the last accepted report, Observed, ForgeUnavailable, or ForgeCredentialRejected; empty before the first report | [optional] [readonly]
**LastCheckMessage** | Pointer to **string** | For a failed check, one plain-text sentence that names the failed read and its cause; empty otherwise. Show it only as text | [optional] [readonly]
**VerificationMode** | Pointer to **string** | Verification mode of the instance, observe or enforce | [optional] [readonly]
**EnforceWouldBlock** | Pointer to **[]string** | What the mode enforce blocks for this registration | [optional] [readonly]
**ImportedResources** | Pointer to [**RepositoryImportedResources**](RepositoryImportedResources.md) |  | [optional]

## Methods

### NewRepository

`func NewRepository(name string, url string, provider string, ) *Repository`

NewRepository instantiates a new Repository object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewRepositoryWithDefaults

`func NewRepositoryWithDefaults() *Repository`

NewRepositoryWithDefaults instantiates a new Repository object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetId

`func (o *Repository) GetId() string`

GetId returns the Id field if non-nil, zero value otherwise.

### GetIdOk

`func (o *Repository) GetIdOk() (*string, bool)`

GetIdOk returns a tuple with the Id field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetId

`func (o *Repository) SetId(v string)`

SetId sets Id field to given value.

### HasId

`func (o *Repository) HasId() bool`

HasId returns a boolean if a field has been set.

### GetKind

`func (o *Repository) GetKind() string`

GetKind returns the Kind field if non-nil, zero value otherwise.

### GetKindOk

`func (o *Repository) GetKindOk() (*string, bool)`

GetKindOk returns a tuple with the Kind field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetKind

`func (o *Repository) SetKind(v string)`

SetKind sets Kind field to given value.

### HasKind

`func (o *Repository) HasKind() bool`

HasKind returns a boolean if a field has been set.

### GetHref

`func (o *Repository) GetHref() string`

GetHref returns the Href field if non-nil, zero value otherwise.

### GetHrefOk

`func (o *Repository) GetHrefOk() (*string, bool)`

GetHrefOk returns a tuple with the Href field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetHref

`func (o *Repository) SetHref(v string)`

SetHref sets Href field to given value.

### HasHref

`func (o *Repository) HasHref() bool`

HasHref returns a boolean if a field has been set.

### GetCreatedAt

`func (o *Repository) GetCreatedAt() time.Time`

GetCreatedAt returns the CreatedAt field if non-nil, zero value otherwise.

### GetCreatedAtOk

`func (o *Repository) GetCreatedAtOk() (*time.Time, bool)`

GetCreatedAtOk returns a tuple with the CreatedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCreatedAt

`func (o *Repository) SetCreatedAt(v time.Time)`

SetCreatedAt sets CreatedAt field to given value.

### HasCreatedAt

`func (o *Repository) HasCreatedAt() bool`

HasCreatedAt returns a boolean if a field has been set.

### GetUpdatedAt

`func (o *Repository) GetUpdatedAt() time.Time`

GetUpdatedAt returns the UpdatedAt field if non-nil, zero value otherwise.

### GetUpdatedAtOk

`func (o *Repository) GetUpdatedAtOk() (*time.Time, bool)`

GetUpdatedAtOk returns a tuple with the UpdatedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetUpdatedAt

`func (o *Repository) SetUpdatedAt(v time.Time)`

SetUpdatedAt sets UpdatedAt field to given value.

### HasUpdatedAt

`func (o *Repository) HasUpdatedAt() bool`

HasUpdatedAt returns a boolean if a field has been set.

### GetName

`func (o *Repository) GetName() string`

GetName returns the Name field if non-nil, zero value otherwise.

### GetNameOk

`func (o *Repository) GetNameOk() (*string, bool)`

GetNameOk returns a tuple with the Name field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetName

`func (o *Repository) SetName(v string)`

SetName sets Name field to given value.


### GetUrl

`func (o *Repository) GetUrl() string`

GetUrl returns the Url field if non-nil, zero value otherwise.

### GetUrlOk

`func (o *Repository) GetUrlOk() (*string, bool)`

GetUrlOk returns a tuple with the Url field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetUrl

`func (o *Repository) SetUrl(v string)`

SetUrl sets Url field to given value.


### GetProvider

`func (o *Repository) GetProvider() string`

GetProvider returns the Provider field if non-nil, zero value otherwise.

### GetProviderOk

`func (o *Repository) GetProviderOk() (*string, bool)`

GetProviderOk returns a tuple with the Provider field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetProvider

`func (o *Repository) SetProvider(v string)`

SetProvider sets Provider field to given value.


### GetSecretSourceId

`func (o *Repository) GetSecretSourceId() string`

GetSecretSourceId returns the SecretSourceId field if non-nil, zero value otherwise.

### GetSecretSourceIdOk

`func (o *Repository) GetSecretSourceIdOk() (*string, bool)`

GetSecretSourceIdOk returns a tuple with the SecretSourceId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSecretSourceId

`func (o *Repository) SetSecretSourceId(v string)`

SetSecretSourceId sets SecretSourceId field to given value.

### HasSecretSourceId

`func (o *Repository) HasSecretSourceId() bool`

HasSecretSourceId returns a boolean if a field has been set.

### GetDefaultBranch

`func (o *Repository) GetDefaultBranch() string`

GetDefaultBranch returns the DefaultBranch field if non-nil, zero value otherwise.

### GetDefaultBranchOk

`func (o *Repository) GetDefaultBranchOk() (*string, bool)`

GetDefaultBranchOk returns a tuple with the DefaultBranch field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetDefaultBranch

`func (o *Repository) SetDefaultBranch(v string)`

SetDefaultBranch sets DefaultBranch field to given value.

### HasDefaultBranch

`func (o *Repository) HasDefaultBranch() bool`

HasDefaultBranch returns a boolean if a field has been set.

### GetImportPath

`func (o *Repository) GetImportPath() string`

GetImportPath returns the ImportPath field if non-nil, zero value otherwise.

### GetImportPathOk

`func (o *Repository) GetImportPathOk() (*string, bool)`

GetImportPathOk returns a tuple with the ImportPath field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetImportPath

`func (o *Repository) SetImportPath(v string)`

SetImportPath sets ImportPath field to given value.

### HasImportPath

`func (o *Repository) HasImportPath() bool`

HasImportPath returns a boolean if a field has been set.

### GetStatus

`func (o *Repository) GetStatus() string`

GetStatus returns the Status field if non-nil, zero value otherwise.

### GetStatusOk

`func (o *Repository) GetStatusOk() (*string, bool)`

GetStatusOk returns a tuple with the Status field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetStatus

`func (o *Repository) SetStatus(v string)`

SetStatus sets Status field to given value.

### HasStatus

`func (o *Repository) HasStatus() bool`

HasStatus returns a boolean if a field has been set.

### GetForgeRepositoryId

`func (o *Repository) GetForgeRepositoryId() string`

GetForgeRepositoryId returns the ForgeRepositoryId field if non-nil, zero value otherwise.

### GetForgeRepositoryIdOk

`func (o *Repository) GetForgeRepositoryIdOk() (*string, bool)`

GetForgeRepositoryIdOk returns a tuple with the ForgeRepositoryId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetForgeRepositoryId

`func (o *Repository) SetForgeRepositoryId(v string)`

SetForgeRepositoryId sets ForgeRepositoryId field to given value.

### HasForgeRepositoryId

`func (o *Repository) HasForgeRepositoryId() bool`

HasForgeRepositoryId returns a boolean if a field has been set.

### GetForgeOwnerId

`func (o *Repository) GetForgeOwnerId() string`

GetForgeOwnerId returns the ForgeOwnerId field if non-nil, zero value otherwise.

### GetForgeOwnerIdOk

`func (o *Repository) GetForgeOwnerIdOk() (*string, bool)`

GetForgeOwnerIdOk returns a tuple with the ForgeOwnerId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetForgeOwnerId

`func (o *Repository) SetForgeOwnerId(v string)`

SetForgeOwnerId sets ForgeOwnerId field to given value.

### HasForgeOwnerId

`func (o *Repository) HasForgeOwnerId() bool`

HasForgeOwnerId returns a boolean if a field has been set.

### GetForgeFullName

`func (o *Repository) GetForgeFullName() string`

GetForgeFullName returns the ForgeFullName field if non-nil, zero value otherwise.

### GetForgeFullNameOk

`func (o *Repository) GetForgeFullNameOk() (*string, bool)`

GetForgeFullNameOk returns a tuple with the ForgeFullName field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetForgeFullName

`func (o *Repository) SetForgeFullName(v string)`

SetForgeFullName sets ForgeFullName field to given value.

### HasForgeFullName

`func (o *Repository) HasForgeFullName() bool`

HasForgeFullName returns a boolean if a field has been set.

### GetForgeDefaultBranch

`func (o *Repository) GetForgeDefaultBranch() string`

GetForgeDefaultBranch returns the ForgeDefaultBranch field if non-nil, zero value otherwise.

### GetForgeDefaultBranchOk

`func (o *Repository) GetForgeDefaultBranchOk() (*string, bool)`

GetForgeDefaultBranchOk returns a tuple with the ForgeDefaultBranch field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetForgeDefaultBranch

`func (o *Repository) SetForgeDefaultBranch(v string)`

SetForgeDefaultBranch sets ForgeDefaultBranch field to given value.

### HasForgeDefaultBranch

`func (o *Repository) HasForgeDefaultBranch() bool`

HasForgeDefaultBranch returns a boolean if a field has been set.

### GetRegistrant

`func (o *Repository) GetRegistrant() string`

GetRegistrant returns the Registrant field if non-nil, zero value otherwise.

### GetRegistrantOk

`func (o *Repository) GetRegistrantOk() (*string, bool)`

GetRegistrantOk returns a tuple with the Registrant field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRegistrant

`func (o *Repository) SetRegistrant(v string)`

SetRegistrant sets Registrant field to given value.

### HasRegistrant

`func (o *Repository) HasRegistrant() bool`

HasRegistrant returns a boolean if a field has been set.

### GetOwners

`func (o *Repository) GetOwners() []string`

GetOwners returns the Owners field if non-nil, zero value otherwise.

### GetOwnersOk

`func (o *Repository) GetOwnersOk() (*[]string, bool)`

GetOwnersOk returns a tuple with the Owners field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetOwners

`func (o *Repository) SetOwners(v []string)`

SetOwners sets Owners field to given value.

### HasOwners

`func (o *Repository) HasOwners() bool`

HasOwners returns a boolean if a field has been set.

### GetVerificationState

`func (o *Repository) GetVerificationState() string`

GetVerificationState returns the VerificationState field if non-nil, zero value otherwise.

### GetVerificationStateOk

`func (o *Repository) GetVerificationStateOk() (*string, bool)`

GetVerificationStateOk returns a tuple with the VerificationState field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetVerificationState

`func (o *Repository) SetVerificationState(v string)`

SetVerificationState sets VerificationState field to given value.

### HasVerificationState

`func (o *Repository) HasVerificationState() bool`

HasVerificationState returns a boolean if a field has been set.

### GetVerificationReason

`func (o *Repository) GetVerificationReason() string`

GetVerificationReason returns the VerificationReason field if non-nil, zero value otherwise.

### GetVerificationReasonOk

`func (o *Repository) GetVerificationReasonOk() (*string, bool)`

GetVerificationReasonOk returns a tuple with the VerificationReason field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetVerificationReason

`func (o *Repository) SetVerificationReason(v string)`

SetVerificationReason sets VerificationReason field to given value.

### HasVerificationReason

`func (o *Repository) HasVerificationReason() bool`

HasVerificationReason returns a boolean if a field has been set.

### GetChallengeId

`func (o *Repository) GetChallengeId() string`

GetChallengeId returns the ChallengeId field if non-nil, zero value otherwise.

### GetChallengeIdOk

`func (o *Repository) GetChallengeIdOk() (*string, bool)`

GetChallengeIdOk returns a tuple with the ChallengeId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetChallengeId

`func (o *Repository) SetChallengeId(v string)`

SetChallengeId sets ChallengeId field to given value.

### HasChallengeId

`func (o *Repository) HasChallengeId() bool`

HasChallengeId returns a boolean if a field has been set.

### GetChallenge

`func (o *Repository) GetChallenge() string`

GetChallenge returns the Challenge field if non-nil, zero value otherwise.

### GetChallengeOk

`func (o *Repository) GetChallengeOk() (*string, bool)`

GetChallengeOk returns a tuple with the Challenge field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetChallenge

`func (o *Repository) SetChallenge(v string)`

SetChallenge sets Challenge field to given value.

### HasChallenge

`func (o *Repository) HasChallenge() bool`

HasChallenge returns a boolean if a field has been set.

### GetInstanceUrl

`func (o *Repository) GetInstanceUrl() string`

GetInstanceUrl returns the InstanceUrl field if non-nil, zero value otherwise.

### GetInstanceUrlOk

`func (o *Repository) GetInstanceUrlOk() (*string, bool)`

GetInstanceUrlOk returns a tuple with the InstanceUrl field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetInstanceUrl

`func (o *Repository) SetInstanceUrl(v string)`

SetInstanceUrl sets InstanceUrl field to given value.

### HasInstanceUrl

`func (o *Repository) HasInstanceUrl() bool`

HasInstanceUrl returns a boolean if a field has been set.

### GetPendingExpiresAt

`func (o *Repository) GetPendingExpiresAt() time.Time`

GetPendingExpiresAt returns the PendingExpiresAt field if non-nil, zero value otherwise.

### GetPendingExpiresAtOk

`func (o *Repository) GetPendingExpiresAtOk() (*time.Time, bool)`

GetPendingExpiresAtOk returns a tuple with the PendingExpiresAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetPendingExpiresAt

`func (o *Repository) SetPendingExpiresAt(v time.Time)`

SetPendingExpiresAt sets PendingExpiresAt field to given value.

### HasPendingExpiresAt

`func (o *Repository) HasPendingExpiresAt() bool`

HasPendingExpiresAt returns a boolean if a field has been set.

### SetPendingExpiresAtNil

`func (o *Repository) SetPendingExpiresAtNil(b bool)`

 SetPendingExpiresAtNil sets the value for PendingExpiresAt to be an explicit nil

### UnsetPendingExpiresAt
`func (o *Repository) UnsetPendingExpiresAt()`

UnsetPendingExpiresAt ensures that no value is present for PendingExpiresAt, not even an explicit nil
### GetVerifiedAt

`func (o *Repository) GetVerifiedAt() time.Time`

GetVerifiedAt returns the VerifiedAt field if non-nil, zero value otherwise.

### GetVerifiedAtOk

`func (o *Repository) GetVerifiedAtOk() (*time.Time, bool)`

GetVerifiedAtOk returns a tuple with the VerifiedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetVerifiedAt

`func (o *Repository) SetVerifiedAt(v time.Time)`

SetVerifiedAt sets VerifiedAt field to given value.

### HasVerifiedAt

`func (o *Repository) HasVerifiedAt() bool`

HasVerifiedAt returns a boolean if a field has been set.

### SetVerifiedAtNil

`func (o *Repository) SetVerifiedAtNil(b bool)`

 SetVerifiedAtNil sets the value for VerifiedAt to be an explicit nil

### UnsetVerifiedAt
`func (o *Repository) UnsetVerifiedAt()`

UnsetVerifiedAt ensures that no value is present for VerifiedAt, not even an explicit nil
### GetVerifiedCommitSha

`func (o *Repository) GetVerifiedCommitSha() string`

GetVerifiedCommitSha returns the VerifiedCommitSha field if non-nil, zero value otherwise.

### GetVerifiedCommitShaOk

`func (o *Repository) GetVerifiedCommitShaOk() (*string, bool)`

GetVerifiedCommitShaOk returns a tuple with the VerifiedCommitSha field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetVerifiedCommitSha

`func (o *Repository) SetVerifiedCommitSha(v string)`

SetVerifiedCommitSha sets VerifiedCommitSha field to given value.

### HasVerifiedCommitSha

`func (o *Repository) HasVerifiedCommitSha() bool`

HasVerifiedCommitSha returns a boolean if a field has been set.

### GetPullRequest

`func (o *Repository) GetPullRequest() RepositoryPullRequest`

GetPullRequest returns the PullRequest field if non-nil, zero value otherwise.

### GetPullRequestOk

`func (o *Repository) GetPullRequestOk() (*RepositoryPullRequest, bool)`

GetPullRequestOk returns a tuple with the PullRequest field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetPullRequest

`func (o *Repository) SetPullRequest(v RepositoryPullRequest)`

SetPullRequest sets PullRequest field to given value.

### HasPullRequest

`func (o *Repository) HasPullRequest() bool`

HasPullRequest returns a boolean if a field has been set.

### SetPullRequestNil

`func (o *Repository) SetPullRequestNil(b bool)`

 SetPullRequestNil sets the value for PullRequest to be an explicit nil

### UnsetPullRequest
`func (o *Repository) UnsetPullRequest()`

UnsetPullRequest ensures that no value is present for PullRequest, not even an explicit nil
### GetImportSource

`func (o *Repository) GetImportSource() string`

GetImportSource returns the ImportSource field if non-nil, zero value otherwise.

### GetImportSourceOk

`func (o *Repository) GetImportSourceOk() (*string, bool)`

GetImportSourceOk returns a tuple with the ImportSource field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetImportSource

`func (o *Repository) SetImportSource(v string)`

SetImportSource sets ImportSource field to given value.

### HasImportSource

`func (o *Repository) HasImportSource() bool`

HasImportSource returns a boolean if a field has been set.

### GetImportAllowed

`func (o *Repository) GetImportAllowed() bool`

GetImportAllowed returns the ImportAllowed field if non-nil, zero value otherwise.

### GetImportAllowedOk

`func (o *Repository) GetImportAllowedOk() (*bool, bool)`

GetImportAllowedOk returns a tuple with the ImportAllowed field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetImportAllowed

`func (o *Repository) SetImportAllowed(v bool)`

SetImportAllowed sets ImportAllowed field to given value.

### HasImportAllowed

`func (o *Repository) HasImportAllowed() bool`

HasImportAllowed returns a boolean if a field has been set.

### GetVerificationRequestedAt

`func (o *Repository) GetVerificationRequestedAt() time.Time`

GetVerificationRequestedAt returns the VerificationRequestedAt field if non-nil, zero value otherwise.

### GetVerificationRequestedAtOk

`func (o *Repository) GetVerificationRequestedAtOk() (*time.Time, bool)`

GetVerificationRequestedAtOk returns a tuple with the VerificationRequestedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetVerificationRequestedAt

`func (o *Repository) SetVerificationRequestedAt(v time.Time)`

SetVerificationRequestedAt sets VerificationRequestedAt field to given value.

### HasVerificationRequestedAt

`func (o *Repository) HasVerificationRequestedAt() bool`

HasVerificationRequestedAt returns a boolean if a field has been set.

### SetVerificationRequestedAtNil

`func (o *Repository) SetVerificationRequestedAtNil(b bool)`

 SetVerificationRequestedAtNil sets the value for VerificationRequestedAt to be an explicit nil

### UnsetVerificationRequestedAt
`func (o *Repository) UnsetVerificationRequestedAt()`

UnsetVerificationRequestedAt ensures that no value is present for VerificationRequestedAt, not even an explicit nil
### GetVerificationRequestAnsweredAt

`func (o *Repository) GetVerificationRequestAnsweredAt() time.Time`

GetVerificationRequestAnsweredAt returns the VerificationRequestAnsweredAt field if non-nil, zero value otherwise.

### GetVerificationRequestAnsweredAtOk

`func (o *Repository) GetVerificationRequestAnsweredAtOk() (*time.Time, bool)`

GetVerificationRequestAnsweredAtOk returns a tuple with the VerificationRequestAnsweredAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetVerificationRequestAnsweredAt

`func (o *Repository) SetVerificationRequestAnsweredAt(v time.Time)`

SetVerificationRequestAnsweredAt sets VerificationRequestAnsweredAt field to given value.

### HasVerificationRequestAnsweredAt

`func (o *Repository) HasVerificationRequestAnsweredAt() bool`

HasVerificationRequestAnsweredAt returns a boolean if a field has been set.

### SetVerificationRequestAnsweredAtNil

`func (o *Repository) SetVerificationRequestAnsweredAtNil(b bool)`

 SetVerificationRequestAnsweredAtNil sets the value for VerificationRequestAnsweredAt to be an explicit nil

### UnsetVerificationRequestAnsweredAt
`func (o *Repository) UnsetVerificationRequestAnsweredAt()`

UnsetVerificationRequestAnsweredAt ensures that no value is present for VerificationRequestAnsweredAt, not even an explicit nil
### GetLastCheckedAt

`func (o *Repository) GetLastCheckedAt() time.Time`

GetLastCheckedAt returns the LastCheckedAt field if non-nil, zero value otherwise.

### GetLastCheckedAtOk

`func (o *Repository) GetLastCheckedAtOk() (*time.Time, bool)`

GetLastCheckedAtOk returns a tuple with the LastCheckedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetLastCheckedAt

`func (o *Repository) SetLastCheckedAt(v time.Time)`

SetLastCheckedAt sets LastCheckedAt field to given value.

### HasLastCheckedAt

`func (o *Repository) HasLastCheckedAt() bool`

HasLastCheckedAt returns a boolean if a field has been set.

### SetLastCheckedAtNil

`func (o *Repository) SetLastCheckedAtNil(b bool)`

 SetLastCheckedAtNil sets the value for LastCheckedAt to be an explicit nil

### UnsetLastCheckedAt
`func (o *Repository) UnsetLastCheckedAt()`

UnsetLastCheckedAt ensures that no value is present for LastCheckedAt, not even an explicit nil
### GetLastCheckReason

`func (o *Repository) GetLastCheckReason() string`

GetLastCheckReason returns the LastCheckReason field if non-nil, zero value otherwise.

### GetLastCheckReasonOk

`func (o *Repository) GetLastCheckReasonOk() (*string, bool)`

GetLastCheckReasonOk returns a tuple with the LastCheckReason field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetLastCheckReason

`func (o *Repository) SetLastCheckReason(v string)`

SetLastCheckReason sets LastCheckReason field to given value.

### HasLastCheckReason

`func (o *Repository) HasLastCheckReason() bool`

HasLastCheckReason returns a boolean if a field has been set.

### GetLastCheckMessage

`func (o *Repository) GetLastCheckMessage() string`

GetLastCheckMessage returns the LastCheckMessage field if non-nil, zero value otherwise.

### GetLastCheckMessageOk

`func (o *Repository) GetLastCheckMessageOk() (*string, bool)`

GetLastCheckMessageOk returns a tuple with the LastCheckMessage field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetLastCheckMessage

`func (o *Repository) SetLastCheckMessage(v string)`

SetLastCheckMessage sets LastCheckMessage field to given value.

### HasLastCheckMessage

`func (o *Repository) HasLastCheckMessage() bool`

HasLastCheckMessage returns a boolean if a field has been set.

### GetVerificationMode

`func (o *Repository) GetVerificationMode() string`

GetVerificationMode returns the VerificationMode field if non-nil, zero value otherwise.

### GetVerificationModeOk

`func (o *Repository) GetVerificationModeOk() (*string, bool)`

GetVerificationModeOk returns a tuple with the VerificationMode field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetVerificationMode

`func (o *Repository) SetVerificationMode(v string)`

SetVerificationMode sets VerificationMode field to given value.

### HasVerificationMode

`func (o *Repository) HasVerificationMode() bool`

HasVerificationMode returns a boolean if a field has been set.

### GetEnforceWouldBlock

`func (o *Repository) GetEnforceWouldBlock() []string`

GetEnforceWouldBlock returns the EnforceWouldBlock field if non-nil, zero value otherwise.

### GetEnforceWouldBlockOk

`func (o *Repository) GetEnforceWouldBlockOk() (*[]string, bool)`

GetEnforceWouldBlockOk returns a tuple with the EnforceWouldBlock field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetEnforceWouldBlock

`func (o *Repository) SetEnforceWouldBlock(v []string)`

SetEnforceWouldBlock sets EnforceWouldBlock field to given value.

### HasEnforceWouldBlock

`func (o *Repository) HasEnforceWouldBlock() bool`

HasEnforceWouldBlock returns a boolean if a field has been set.

### GetImportedResources

`func (o *Repository) GetImportedResources() RepositoryImportedResources`

GetImportedResources returns the ImportedResources field if non-nil, zero value otherwise.

### GetImportedResourcesOk

`func (o *Repository) GetImportedResourcesOk() (*RepositoryImportedResources, bool)`

GetImportedResourcesOk returns a tuple with the ImportedResources field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetImportedResources

`func (o *Repository) SetImportedResources(v RepositoryImportedResources)`

SetImportedResources sets ImportedResources field to given value.

### HasImportedResources

`func (o *Repository) HasImportedResources() bool`

HasImportedResources returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
