# GatewayBackup

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Id** | Pointer to **string** |  | [optional]
**Kind** | Pointer to **string** |  | [optional]
**Href** | Pointer to **string** |  | [optional]
**CreatedAt** | Pointer to **time.Time** |  | [optional]
**UpdatedAt** | Pointer to **time.Time** |  | [optional]
**GatewayId** | **string** | The gateway to back up. Immutable (GTW-BKP-01) |
**GatewayName** | Pointer to **string** | The gateway&#39;s name when the backup was requested | [optional] [readonly]
**ClusterId** | Pointer to **string** | The gateway&#39;s ManagedCluster when the backup was requested; selects the controller that runs the backup | [optional] [readonly]
**CreatedBy** | Pointer to **string** | Subject of the caller that created the record | [optional] [readonly]
**Phase** | Pointer to **string** | Backup phase, written by the control plane | [optional] [readonly]
**Message** | Pointer to **string** | Human-readable reason for the current phase; never contains secret material | [optional] [readonly]
**Manifest** | Pointer to [**GatewayBackupManifest**](GatewayBackupManifest.md) |  | [optional]
**StartedAt** | Pointer to **time.Time** |  | [optional] [readonly]
**CompletedAt** | Pointer to **time.Time** |  | [optional] [readonly]

## Methods

### NewGatewayBackup

`func NewGatewayBackup(gatewayId string, ) *GatewayBackup`

NewGatewayBackup instantiates a new GatewayBackup object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewGatewayBackupWithDefaults

`func NewGatewayBackupWithDefaults() *GatewayBackup`

NewGatewayBackupWithDefaults instantiates a new GatewayBackup object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetId

`func (o *GatewayBackup) GetId() string`

GetId returns the Id field if non-nil, zero value otherwise.

### GetIdOk

`func (o *GatewayBackup) GetIdOk() (*string, bool)`

GetIdOk returns a tuple with the Id field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetId

`func (o *GatewayBackup) SetId(v string)`

SetId sets Id field to given value.

### HasId

`func (o *GatewayBackup) HasId() bool`

HasId returns a boolean if a field has been set.

### GetKind

`func (o *GatewayBackup) GetKind() string`

GetKind returns the Kind field if non-nil, zero value otherwise.

### GetKindOk

`func (o *GatewayBackup) GetKindOk() (*string, bool)`

GetKindOk returns a tuple with the Kind field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetKind

`func (o *GatewayBackup) SetKind(v string)`

SetKind sets Kind field to given value.

### HasKind

`func (o *GatewayBackup) HasKind() bool`

HasKind returns a boolean if a field has been set.

### GetHref

`func (o *GatewayBackup) GetHref() string`

GetHref returns the Href field if non-nil, zero value otherwise.

### GetHrefOk

`func (o *GatewayBackup) GetHrefOk() (*string, bool)`

GetHrefOk returns a tuple with the Href field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetHref

`func (o *GatewayBackup) SetHref(v string)`

SetHref sets Href field to given value.

### HasHref

`func (o *GatewayBackup) HasHref() bool`

HasHref returns a boolean if a field has been set.

### GetCreatedAt

`func (o *GatewayBackup) GetCreatedAt() time.Time`

GetCreatedAt returns the CreatedAt field if non-nil, zero value otherwise.

### GetCreatedAtOk

`func (o *GatewayBackup) GetCreatedAtOk() (*time.Time, bool)`

GetCreatedAtOk returns a tuple with the CreatedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCreatedAt

`func (o *GatewayBackup) SetCreatedAt(v time.Time)`

SetCreatedAt sets CreatedAt field to given value.

### HasCreatedAt

`func (o *GatewayBackup) HasCreatedAt() bool`

HasCreatedAt returns a boolean if a field has been set.

### GetUpdatedAt

`func (o *GatewayBackup) GetUpdatedAt() time.Time`

GetUpdatedAt returns the UpdatedAt field if non-nil, zero value otherwise.

### GetUpdatedAtOk

`func (o *GatewayBackup) GetUpdatedAtOk() (*time.Time, bool)`

GetUpdatedAtOk returns a tuple with the UpdatedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetUpdatedAt

`func (o *GatewayBackup) SetUpdatedAt(v time.Time)`

SetUpdatedAt sets UpdatedAt field to given value.

### HasUpdatedAt

`func (o *GatewayBackup) HasUpdatedAt() bool`

HasUpdatedAt returns a boolean if a field has been set.

### GetGatewayId

`func (o *GatewayBackup) GetGatewayId() string`

GetGatewayId returns the GatewayId field if non-nil, zero value otherwise.

### GetGatewayIdOk

`func (o *GatewayBackup) GetGatewayIdOk() (*string, bool)`

GetGatewayIdOk returns a tuple with the GatewayId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetGatewayId

`func (o *GatewayBackup) SetGatewayId(v string)`

SetGatewayId sets GatewayId field to given value.


### GetGatewayName

`func (o *GatewayBackup) GetGatewayName() string`

GetGatewayName returns the GatewayName field if non-nil, zero value otherwise.

### GetGatewayNameOk

`func (o *GatewayBackup) GetGatewayNameOk() (*string, bool)`

GetGatewayNameOk returns a tuple with the GatewayName field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetGatewayName

`func (o *GatewayBackup) SetGatewayName(v string)`

SetGatewayName sets GatewayName field to given value.

### HasGatewayName

`func (o *GatewayBackup) HasGatewayName() bool`

HasGatewayName returns a boolean if a field has been set.

### GetClusterId

`func (o *GatewayBackup) GetClusterId() string`

GetClusterId returns the ClusterId field if non-nil, zero value otherwise.

### GetClusterIdOk

`func (o *GatewayBackup) GetClusterIdOk() (*string, bool)`

GetClusterIdOk returns a tuple with the ClusterId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetClusterId

`func (o *GatewayBackup) SetClusterId(v string)`

SetClusterId sets ClusterId field to given value.

### HasClusterId

`func (o *GatewayBackup) HasClusterId() bool`

HasClusterId returns a boolean if a field has been set.

### GetCreatedBy

`func (o *GatewayBackup) GetCreatedBy() string`

GetCreatedBy returns the CreatedBy field if non-nil, zero value otherwise.

### GetCreatedByOk

`func (o *GatewayBackup) GetCreatedByOk() (*string, bool)`

GetCreatedByOk returns a tuple with the CreatedBy field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCreatedBy

`func (o *GatewayBackup) SetCreatedBy(v string)`

SetCreatedBy sets CreatedBy field to given value.

### HasCreatedBy

`func (o *GatewayBackup) HasCreatedBy() bool`

HasCreatedBy returns a boolean if a field has been set.

### GetPhase

`func (o *GatewayBackup) GetPhase() string`

GetPhase returns the Phase field if non-nil, zero value otherwise.

### GetPhaseOk

`func (o *GatewayBackup) GetPhaseOk() (*string, bool)`

GetPhaseOk returns a tuple with the Phase field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetPhase

`func (o *GatewayBackup) SetPhase(v string)`

SetPhase sets Phase field to given value.

### HasPhase

`func (o *GatewayBackup) HasPhase() bool`

HasPhase returns a boolean if a field has been set.

### GetMessage

`func (o *GatewayBackup) GetMessage() string`

GetMessage returns the Message field if non-nil, zero value otherwise.

### GetMessageOk

`func (o *GatewayBackup) GetMessageOk() (*string, bool)`

GetMessageOk returns a tuple with the Message field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetMessage

`func (o *GatewayBackup) SetMessage(v string)`

SetMessage sets Message field to given value.

### HasMessage

`func (o *GatewayBackup) HasMessage() bool`

HasMessage returns a boolean if a field has been set.

### GetManifest

`func (o *GatewayBackup) GetManifest() GatewayBackupManifest`

GetManifest returns the Manifest field if non-nil, zero value otherwise.

### GetManifestOk

`func (o *GatewayBackup) GetManifestOk() (*GatewayBackupManifest, bool)`

GetManifestOk returns a tuple with the Manifest field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetManifest

`func (o *GatewayBackup) SetManifest(v GatewayBackupManifest)`

SetManifest sets Manifest field to given value.

### HasManifest

`func (o *GatewayBackup) HasManifest() bool`

HasManifest returns a boolean if a field has been set.

### GetStartedAt

`func (o *GatewayBackup) GetStartedAt() time.Time`

GetStartedAt returns the StartedAt field if non-nil, zero value otherwise.

### GetStartedAtOk

`func (o *GatewayBackup) GetStartedAtOk() (*time.Time, bool)`

GetStartedAtOk returns a tuple with the StartedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetStartedAt

`func (o *GatewayBackup) SetStartedAt(v time.Time)`

SetStartedAt sets StartedAt field to given value.

### HasStartedAt

`func (o *GatewayBackup) HasStartedAt() bool`

HasStartedAt returns a boolean if a field has been set.

### GetCompletedAt

`func (o *GatewayBackup) GetCompletedAt() time.Time`

GetCompletedAt returns the CompletedAt field if non-nil, zero value otherwise.

### GetCompletedAtOk

`func (o *GatewayBackup) GetCompletedAtOk() (*time.Time, bool)`

GetCompletedAtOk returns a tuple with the CompletedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCompletedAt

`func (o *GatewayBackup) SetCompletedAt(v time.Time)`

SetCompletedAt sets CompletedAt field to given value.

### HasCompletedAt

`func (o *GatewayBackup) HasCompletedAt() bool`

HasCompletedAt returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
