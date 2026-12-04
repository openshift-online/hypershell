# GatewayBackupManifestItem

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Name** | Pointer to **string** |  | [optional]
**Type** | Pointer to **string** |  | [optional]
**Size** | Pointer to **int64** | Plaintext size | [optional]
**Sha256** | Pointer to **string** | Plaintext SHA-256 | [optional]
**CiphertextSize** | Pointer to **int64** |  | [optional]
**CiphertextSha256** | Pointer to **string** |  | [optional]
**EntryCount** | Pointer to **int64** | Number of provider secrets (provider-secrets item only) | [optional]

## Methods

### NewGatewayBackupManifestItem

`func NewGatewayBackupManifestItem() *GatewayBackupManifestItem`

NewGatewayBackupManifestItem instantiates a new GatewayBackupManifestItem object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewGatewayBackupManifestItemWithDefaults

`func NewGatewayBackupManifestItemWithDefaults() *GatewayBackupManifestItem`

NewGatewayBackupManifestItemWithDefaults instantiates a new GatewayBackupManifestItem object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetName

`func (o *GatewayBackupManifestItem) GetName() string`

GetName returns the Name field if non-nil, zero value otherwise.

### GetNameOk

`func (o *GatewayBackupManifestItem) GetNameOk() (*string, bool)`

GetNameOk returns a tuple with the Name field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetName

`func (o *GatewayBackupManifestItem) SetName(v string)`

SetName sets Name field to given value.

### HasName

`func (o *GatewayBackupManifestItem) HasName() bool`

HasName returns a boolean if a field has been set.

### GetType

`func (o *GatewayBackupManifestItem) GetType() string`

GetType returns the Type field if non-nil, zero value otherwise.

### GetTypeOk

`func (o *GatewayBackupManifestItem) GetTypeOk() (*string, bool)`

GetTypeOk returns a tuple with the Type field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetType

`func (o *GatewayBackupManifestItem) SetType(v string)`

SetType sets Type field to given value.

### HasType

`func (o *GatewayBackupManifestItem) HasType() bool`

HasType returns a boolean if a field has been set.

### GetSize

`func (o *GatewayBackupManifestItem) GetSize() int64`

GetSize returns the Size field if non-nil, zero value otherwise.

### GetSizeOk

`func (o *GatewayBackupManifestItem) GetSizeOk() (*int64, bool)`

GetSizeOk returns a tuple with the Size field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSize

`func (o *GatewayBackupManifestItem) SetSize(v int64)`

SetSize sets Size field to given value.

### HasSize

`func (o *GatewayBackupManifestItem) HasSize() bool`

HasSize returns a boolean if a field has been set.

### GetSha256

`func (o *GatewayBackupManifestItem) GetSha256() string`

GetSha256 returns the Sha256 field if non-nil, zero value otherwise.

### GetSha256Ok

`func (o *GatewayBackupManifestItem) GetSha256Ok() (*string, bool)`

GetSha256Ok returns a tuple with the Sha256 field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSha256

`func (o *GatewayBackupManifestItem) SetSha256(v string)`

SetSha256 sets Sha256 field to given value.

### HasSha256

`func (o *GatewayBackupManifestItem) HasSha256() bool`

HasSha256 returns a boolean if a field has been set.

### GetCiphertextSize

`func (o *GatewayBackupManifestItem) GetCiphertextSize() int64`

GetCiphertextSize returns the CiphertextSize field if non-nil, zero value otherwise.

### GetCiphertextSizeOk

`func (o *GatewayBackupManifestItem) GetCiphertextSizeOk() (*int64, bool)`

GetCiphertextSizeOk returns a tuple with the CiphertextSize field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCiphertextSize

`func (o *GatewayBackupManifestItem) SetCiphertextSize(v int64)`

SetCiphertextSize sets CiphertextSize field to given value.

### HasCiphertextSize

`func (o *GatewayBackupManifestItem) HasCiphertextSize() bool`

HasCiphertextSize returns a boolean if a field has been set.

### GetCiphertextSha256

`func (o *GatewayBackupManifestItem) GetCiphertextSha256() string`

GetCiphertextSha256 returns the CiphertextSha256 field if non-nil, zero value otherwise.

### GetCiphertextSha256Ok

`func (o *GatewayBackupManifestItem) GetCiphertextSha256Ok() (*string, bool)`

GetCiphertextSha256Ok returns a tuple with the CiphertextSha256 field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCiphertextSha256

`func (o *GatewayBackupManifestItem) SetCiphertextSha256(v string)`

SetCiphertextSha256 sets CiphertextSha256 field to given value.

### HasCiphertextSha256

`func (o *GatewayBackupManifestItem) HasCiphertextSha256() bool`

HasCiphertextSha256 returns a boolean if a field has been set.

### GetEntryCount

`func (o *GatewayBackupManifestItem) GetEntryCount() int64`

GetEntryCount returns the EntryCount field if non-nil, zero value otherwise.

### GetEntryCountOk

`func (o *GatewayBackupManifestItem) GetEntryCountOk() (*int64, bool)`

GetEntryCountOk returns a tuple with the EntryCount field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetEntryCount

`func (o *GatewayBackupManifestItem) SetEntryCount(v int64)`

SetEntryCount sets EntryCount field to given value.

### HasEntryCount

`func (o *GatewayBackupManifestItem) HasEntryCount() bool`

HasEntryCount returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
