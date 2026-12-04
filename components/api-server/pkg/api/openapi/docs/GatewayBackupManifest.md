# GatewayBackupManifest

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**FormatVersion** | Pointer to **int32** |  | [optional]
**DeployedBundle** | Pointer to **string** |  | [optional]
**OpenshellMigration** | Pointer to **int64** |  | [optional]
**ObjectPrefix** | Pointer to **string** |  | [optional]
**Items** | Pointer to [**[]GatewayBackupManifestItem**](GatewayBackupManifestItem.md) |  | [optional]

## Methods

### NewGatewayBackupManifest

`func NewGatewayBackupManifest() *GatewayBackupManifest`

NewGatewayBackupManifest instantiates a new GatewayBackupManifest object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewGatewayBackupManifestWithDefaults

`func NewGatewayBackupManifestWithDefaults() *GatewayBackupManifest`

NewGatewayBackupManifestWithDefaults instantiates a new GatewayBackupManifest object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetFormatVersion

`func (o *GatewayBackupManifest) GetFormatVersion() int32`

GetFormatVersion returns the FormatVersion field if non-nil, zero value otherwise.

### GetFormatVersionOk

`func (o *GatewayBackupManifest) GetFormatVersionOk() (*int32, bool)`

GetFormatVersionOk returns a tuple with the FormatVersion field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetFormatVersion

`func (o *GatewayBackupManifest) SetFormatVersion(v int32)`

SetFormatVersion sets FormatVersion field to given value.

### HasFormatVersion

`func (o *GatewayBackupManifest) HasFormatVersion() bool`

HasFormatVersion returns a boolean if a field has been set.

### GetDeployedBundle

`func (o *GatewayBackupManifest) GetDeployedBundle() string`

GetDeployedBundle returns the DeployedBundle field if non-nil, zero value otherwise.

### GetDeployedBundleOk

`func (o *GatewayBackupManifest) GetDeployedBundleOk() (*string, bool)`

GetDeployedBundleOk returns a tuple with the DeployedBundle field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetDeployedBundle

`func (o *GatewayBackupManifest) SetDeployedBundle(v string)`

SetDeployedBundle sets DeployedBundle field to given value.

### HasDeployedBundle

`func (o *GatewayBackupManifest) HasDeployedBundle() bool`

HasDeployedBundle returns a boolean if a field has been set.

### GetOpenshellMigration

`func (o *GatewayBackupManifest) GetOpenshellMigration() int64`

GetOpenshellMigration returns the OpenshellMigration field if non-nil, zero value otherwise.

### GetOpenshellMigrationOk

`func (o *GatewayBackupManifest) GetOpenshellMigrationOk() (*int64, bool)`

GetOpenshellMigrationOk returns a tuple with the OpenshellMigration field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetOpenshellMigration

`func (o *GatewayBackupManifest) SetOpenshellMigration(v int64)`

SetOpenshellMigration sets OpenshellMigration field to given value.

### HasOpenshellMigration

`func (o *GatewayBackupManifest) HasOpenshellMigration() bool`

HasOpenshellMigration returns a boolean if a field has been set.

### GetObjectPrefix

`func (o *GatewayBackupManifest) GetObjectPrefix() string`

GetObjectPrefix returns the ObjectPrefix field if non-nil, zero value otherwise.

### GetObjectPrefixOk

`func (o *GatewayBackupManifest) GetObjectPrefixOk() (*string, bool)`

GetObjectPrefixOk returns a tuple with the ObjectPrefix field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetObjectPrefix

`func (o *GatewayBackupManifest) SetObjectPrefix(v string)`

SetObjectPrefix sets ObjectPrefix field to given value.

### HasObjectPrefix

`func (o *GatewayBackupManifest) HasObjectPrefix() bool`

HasObjectPrefix returns a boolean if a field has been set.

### GetItems

`func (o *GatewayBackupManifest) GetItems() []GatewayBackupManifestItem`

GetItems returns the Items field if non-nil, zero value otherwise.

### GetItemsOk

`func (o *GatewayBackupManifest) GetItemsOk() (*[]GatewayBackupManifestItem, bool)`

GetItemsOk returns a tuple with the Items field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetItems

`func (o *GatewayBackupManifest) SetItems(v []GatewayBackupManifestItem)`

SetItems sets Items field to given value.

### HasItems

`func (o *GatewayBackupManifest) HasItems() bool`

HasItems returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
