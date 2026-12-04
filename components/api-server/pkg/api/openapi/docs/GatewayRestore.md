# GatewayRestore

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Id** | Pointer to **string** |  | [optional]
**Kind** | Pointer to **string** |  | [optional]
**Href** | Pointer to **string** |  | [optional]
**CreatedAt** | Pointer to **time.Time** |  | [optional]
**UpdatedAt** | Pointer to **time.Time** |  | [optional]
**BackupId** | **string** | The GatewayBackup to restore. Immutable (GTW-BKP-02) |
**TargetCluster** | Pointer to **string** | Name of the ManagedCluster to restore onto. Omitted, the API server resolves a target from the backup&#39;s placement (GTW-BKP-09) | [optional]
**ClusterId** | Pointer to **string** | The resolved destination ManagedCluster; selects the controller that runs the restore | [optional] [readonly]
**GatewayId** | Pointer to **string** | The restored gateway&#39;s ID; always the backup&#39;s gateway_id | [optional] [readonly]
**CreatedBy** | Pointer to **string** | Subject of the caller that created the record | [optional] [readonly]
**Phase** | Pointer to **string** | Restore phase, written by the control plane | [optional] [readonly]
**Message** | Pointer to **string** | Human-readable reason for the current phase; never contains secret material | [optional] [readonly]
**Checks** | Pointer to [**[]GatewayRestoreCheck**](GatewayRestoreCheck.md) | Result of each check after restore (GTW-BKP-14) | [optional] [readonly]
**ProviderSecretsRestored** | Pointer to **bool** | True when every provider secret in the backup was written to the restored gateway&#39;s Vault mount (GTW-BKP-02) | [optional] [readonly]
**RebuildSandboxes** | Pointer to **string** | With all, the controller rebuilds every backed-up sandbox when the restore succeeds (GTW-BKP-13). Immutable | [optional] [default to "none"]
**Sandboxes** | Pointer to [**[]GatewayRestoreSandbox**](GatewayRestoreSandbox.md) | One entry per sandbox in the backup (GTW-BKP-13) | [optional] [readonly]
**StartedAt** | Pointer to **time.Time** |  | [optional] [readonly]
**CompletedAt** | Pointer to **time.Time** |  | [optional] [readonly]
**CompletedSteps** | Pointer to **int32** | How many of the restore steps 1 to 5 are complete; a restarted controller resumes from the next one (GTW-BKP-11) | [optional] [readonly]
**CheckingStartedAt** | Pointer to **time.Time** | When the restore entered Checking; the checks time out 15 minutes after it (GTW-BKP-14) | [optional] [readonly]
**HoldsGateway** | Pointer to **bool** | True when the restore failed after its gateway was reactivated; the gateway&#39;s provisioning stays held until the gateway is deleted (GTW-BKP-11) | [optional] [readonly]

## Methods

### NewGatewayRestore

`func NewGatewayRestore(backupId string, ) *GatewayRestore`

NewGatewayRestore instantiates a new GatewayRestore object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewGatewayRestoreWithDefaults

`func NewGatewayRestoreWithDefaults() *GatewayRestore`

NewGatewayRestoreWithDefaults instantiates a new GatewayRestore object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetId

`func (o *GatewayRestore) GetId() string`

GetId returns the Id field if non-nil, zero value otherwise.

### GetIdOk

`func (o *GatewayRestore) GetIdOk() (*string, bool)`

GetIdOk returns a tuple with the Id field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetId

`func (o *GatewayRestore) SetId(v string)`

SetId sets Id field to given value.

### HasId

`func (o *GatewayRestore) HasId() bool`

HasId returns a boolean if a field has been set.

### GetKind

`func (o *GatewayRestore) GetKind() string`

GetKind returns the Kind field if non-nil, zero value otherwise.

### GetKindOk

`func (o *GatewayRestore) GetKindOk() (*string, bool)`

GetKindOk returns a tuple with the Kind field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetKind

`func (o *GatewayRestore) SetKind(v string)`

SetKind sets Kind field to given value.

### HasKind

`func (o *GatewayRestore) HasKind() bool`

HasKind returns a boolean if a field has been set.

### GetHref

`func (o *GatewayRestore) GetHref() string`

GetHref returns the Href field if non-nil, zero value otherwise.

### GetHrefOk

`func (o *GatewayRestore) GetHrefOk() (*string, bool)`

GetHrefOk returns a tuple with the Href field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetHref

`func (o *GatewayRestore) SetHref(v string)`

SetHref sets Href field to given value.

### HasHref

`func (o *GatewayRestore) HasHref() bool`

HasHref returns a boolean if a field has been set.

### GetCreatedAt

`func (o *GatewayRestore) GetCreatedAt() time.Time`

GetCreatedAt returns the CreatedAt field if non-nil, zero value otherwise.

### GetCreatedAtOk

`func (o *GatewayRestore) GetCreatedAtOk() (*time.Time, bool)`

GetCreatedAtOk returns a tuple with the CreatedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCreatedAt

`func (o *GatewayRestore) SetCreatedAt(v time.Time)`

SetCreatedAt sets CreatedAt field to given value.

### HasCreatedAt

`func (o *GatewayRestore) HasCreatedAt() bool`

HasCreatedAt returns a boolean if a field has been set.

### GetUpdatedAt

`func (o *GatewayRestore) GetUpdatedAt() time.Time`

GetUpdatedAt returns the UpdatedAt field if non-nil, zero value otherwise.

### GetUpdatedAtOk

`func (o *GatewayRestore) GetUpdatedAtOk() (*time.Time, bool)`

GetUpdatedAtOk returns a tuple with the UpdatedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetUpdatedAt

`func (o *GatewayRestore) SetUpdatedAt(v time.Time)`

SetUpdatedAt sets UpdatedAt field to given value.

### HasUpdatedAt

`func (o *GatewayRestore) HasUpdatedAt() bool`

HasUpdatedAt returns a boolean if a field has been set.

### GetBackupId

`func (o *GatewayRestore) GetBackupId() string`

GetBackupId returns the BackupId field if non-nil, zero value otherwise.

### GetBackupIdOk

`func (o *GatewayRestore) GetBackupIdOk() (*string, bool)`

GetBackupIdOk returns a tuple with the BackupId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetBackupId

`func (o *GatewayRestore) SetBackupId(v string)`

SetBackupId sets BackupId field to given value.


### GetTargetCluster

`func (o *GatewayRestore) GetTargetCluster() string`

GetTargetCluster returns the TargetCluster field if non-nil, zero value otherwise.

### GetTargetClusterOk

`func (o *GatewayRestore) GetTargetClusterOk() (*string, bool)`

GetTargetClusterOk returns a tuple with the TargetCluster field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetTargetCluster

`func (o *GatewayRestore) SetTargetCluster(v string)`

SetTargetCluster sets TargetCluster field to given value.

### HasTargetCluster

`func (o *GatewayRestore) HasTargetCluster() bool`

HasTargetCluster returns a boolean if a field has been set.

### GetClusterId

`func (o *GatewayRestore) GetClusterId() string`

GetClusterId returns the ClusterId field if non-nil, zero value otherwise.

### GetClusterIdOk

`func (o *GatewayRestore) GetClusterIdOk() (*string, bool)`

GetClusterIdOk returns a tuple with the ClusterId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetClusterId

`func (o *GatewayRestore) SetClusterId(v string)`

SetClusterId sets ClusterId field to given value.

### HasClusterId

`func (o *GatewayRestore) HasClusterId() bool`

HasClusterId returns a boolean if a field has been set.

### GetGatewayId

`func (o *GatewayRestore) GetGatewayId() string`

GetGatewayId returns the GatewayId field if non-nil, zero value otherwise.

### GetGatewayIdOk

`func (o *GatewayRestore) GetGatewayIdOk() (*string, bool)`

GetGatewayIdOk returns a tuple with the GatewayId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetGatewayId

`func (o *GatewayRestore) SetGatewayId(v string)`

SetGatewayId sets GatewayId field to given value.

### HasGatewayId

`func (o *GatewayRestore) HasGatewayId() bool`

HasGatewayId returns a boolean if a field has been set.

### GetCreatedBy

`func (o *GatewayRestore) GetCreatedBy() string`

GetCreatedBy returns the CreatedBy field if non-nil, zero value otherwise.

### GetCreatedByOk

`func (o *GatewayRestore) GetCreatedByOk() (*string, bool)`

GetCreatedByOk returns a tuple with the CreatedBy field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCreatedBy

`func (o *GatewayRestore) SetCreatedBy(v string)`

SetCreatedBy sets CreatedBy field to given value.

### HasCreatedBy

`func (o *GatewayRestore) HasCreatedBy() bool`

HasCreatedBy returns a boolean if a field has been set.

### GetPhase

`func (o *GatewayRestore) GetPhase() string`

GetPhase returns the Phase field if non-nil, zero value otherwise.

### GetPhaseOk

`func (o *GatewayRestore) GetPhaseOk() (*string, bool)`

GetPhaseOk returns a tuple with the Phase field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetPhase

`func (o *GatewayRestore) SetPhase(v string)`

SetPhase sets Phase field to given value.

### HasPhase

`func (o *GatewayRestore) HasPhase() bool`

HasPhase returns a boolean if a field has been set.

### GetMessage

`func (o *GatewayRestore) GetMessage() string`

GetMessage returns the Message field if non-nil, zero value otherwise.

### GetMessageOk

`func (o *GatewayRestore) GetMessageOk() (*string, bool)`

GetMessageOk returns a tuple with the Message field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetMessage

`func (o *GatewayRestore) SetMessage(v string)`

SetMessage sets Message field to given value.

### HasMessage

`func (o *GatewayRestore) HasMessage() bool`

HasMessage returns a boolean if a field has been set.

### GetChecks

`func (o *GatewayRestore) GetChecks() []GatewayRestoreCheck`

GetChecks returns the Checks field if non-nil, zero value otherwise.

### GetChecksOk

`func (o *GatewayRestore) GetChecksOk() (*[]GatewayRestoreCheck, bool)`

GetChecksOk returns a tuple with the Checks field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetChecks

`func (o *GatewayRestore) SetChecks(v []GatewayRestoreCheck)`

SetChecks sets Checks field to given value.

### HasChecks

`func (o *GatewayRestore) HasChecks() bool`

HasChecks returns a boolean if a field has been set.

### GetProviderSecretsRestored

`func (o *GatewayRestore) GetProviderSecretsRestored() bool`

GetProviderSecretsRestored returns the ProviderSecretsRestored field if non-nil, zero value otherwise.

### GetProviderSecretsRestoredOk

`func (o *GatewayRestore) GetProviderSecretsRestoredOk() (*bool, bool)`

GetProviderSecretsRestoredOk returns a tuple with the ProviderSecretsRestored field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetProviderSecretsRestored

`func (o *GatewayRestore) SetProviderSecretsRestored(v bool)`

SetProviderSecretsRestored sets ProviderSecretsRestored field to given value.

### HasProviderSecretsRestored

`func (o *GatewayRestore) HasProviderSecretsRestored() bool`

HasProviderSecretsRestored returns a boolean if a field has been set.

### GetRebuildSandboxes

`func (o *GatewayRestore) GetRebuildSandboxes() string`

GetRebuildSandboxes returns the RebuildSandboxes field if non-nil, zero value otherwise.

### GetRebuildSandboxesOk

`func (o *GatewayRestore) GetRebuildSandboxesOk() (*string, bool)`

GetRebuildSandboxesOk returns a tuple with the RebuildSandboxes field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRebuildSandboxes

`func (o *GatewayRestore) SetRebuildSandboxes(v string)`

SetRebuildSandboxes sets RebuildSandboxes field to given value.

### HasRebuildSandboxes

`func (o *GatewayRestore) HasRebuildSandboxes() bool`

HasRebuildSandboxes returns a boolean if a field has been set.

### GetSandboxes

`func (o *GatewayRestore) GetSandboxes() []GatewayRestoreSandbox`

GetSandboxes returns the Sandboxes field if non-nil, zero value otherwise.

### GetSandboxesOk

`func (o *GatewayRestore) GetSandboxesOk() (*[]GatewayRestoreSandbox, bool)`

GetSandboxesOk returns a tuple with the Sandboxes field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSandboxes

`func (o *GatewayRestore) SetSandboxes(v []GatewayRestoreSandbox)`

SetSandboxes sets Sandboxes field to given value.

### HasSandboxes

`func (o *GatewayRestore) HasSandboxes() bool`

HasSandboxes returns a boolean if a field has been set.

### GetStartedAt

`func (o *GatewayRestore) GetStartedAt() time.Time`

GetStartedAt returns the StartedAt field if non-nil, zero value otherwise.

### GetStartedAtOk

`func (o *GatewayRestore) GetStartedAtOk() (*time.Time, bool)`

GetStartedAtOk returns a tuple with the StartedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetStartedAt

`func (o *GatewayRestore) SetStartedAt(v time.Time)`

SetStartedAt sets StartedAt field to given value.

### HasStartedAt

`func (o *GatewayRestore) HasStartedAt() bool`

HasStartedAt returns a boolean if a field has been set.

### GetCompletedAt

`func (o *GatewayRestore) GetCompletedAt() time.Time`

GetCompletedAt returns the CompletedAt field if non-nil, zero value otherwise.

### GetCompletedAtOk

`func (o *GatewayRestore) GetCompletedAtOk() (*time.Time, bool)`

GetCompletedAtOk returns a tuple with the CompletedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCompletedAt

`func (o *GatewayRestore) SetCompletedAt(v time.Time)`

SetCompletedAt sets CompletedAt field to given value.

### HasCompletedAt

`func (o *GatewayRestore) HasCompletedAt() bool`

HasCompletedAt returns a boolean if a field has been set.

### GetCompletedSteps

`func (o *GatewayRestore) GetCompletedSteps() int32`

GetCompletedSteps returns the CompletedSteps field if non-nil, zero value otherwise.

### GetCompletedStepsOk

`func (o *GatewayRestore) GetCompletedStepsOk() (*int32, bool)`

GetCompletedStepsOk returns a tuple with the CompletedSteps field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCompletedSteps

`func (o *GatewayRestore) SetCompletedSteps(v int32)`

SetCompletedSteps sets CompletedSteps field to given value.

### HasCompletedSteps

`func (o *GatewayRestore) HasCompletedSteps() bool`

HasCompletedSteps returns a boolean if a field has been set.

### GetCheckingStartedAt

`func (o *GatewayRestore) GetCheckingStartedAt() time.Time`

GetCheckingStartedAt returns the CheckingStartedAt field if non-nil, zero value otherwise.

### GetCheckingStartedAtOk

`func (o *GatewayRestore) GetCheckingStartedAtOk() (*time.Time, bool)`

GetCheckingStartedAtOk returns a tuple with the CheckingStartedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCheckingStartedAt

`func (o *GatewayRestore) SetCheckingStartedAt(v time.Time)`

SetCheckingStartedAt sets CheckingStartedAt field to given value.

### HasCheckingStartedAt

`func (o *GatewayRestore) HasCheckingStartedAt() bool`

HasCheckingStartedAt returns a boolean if a field has been set.

### GetHoldsGateway

`func (o *GatewayRestore) GetHoldsGateway() bool`

GetHoldsGateway returns the HoldsGateway field if non-nil, zero value otherwise.

### GetHoldsGatewayOk

`func (o *GatewayRestore) GetHoldsGatewayOk() (*bool, bool)`

GetHoldsGatewayOk returns a tuple with the HoldsGateway field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetHoldsGateway

`func (o *GatewayRestore) SetHoldsGateway(v bool)`

SetHoldsGateway sets HoldsGateway field to given value.

### HasHoldsGateway

`func (o *GatewayRestore) HasHoldsGateway() bool`

HasHoldsGateway returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
