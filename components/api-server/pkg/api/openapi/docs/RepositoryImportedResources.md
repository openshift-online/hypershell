# RepositoryImportedResources

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Total** | **int32** | Number of non-deleted resources that a delete of the repository removes (the imported resources of every importable Kind other than AgentRuntime) |
**Counts** | **map[string]int32** | That number for each Kind, keyed by Kind name. A Kind with no such resource is absent. |
**Gateways** | **[]string** | Names of the imported Gateways, ascending, at most 10 |
**PlatformServiceAccounts** | **[]string** | Names of the imported PlatformServiceAccounts, ascending, at most 10 |
**Sources** | Pointer to [**[]RepositoryImportedResourceSource**](RepositoryImportedResourceSource.md) | One object for each name in gateways and in platform_service_accounts, in the same order, gateways first, at most 20. Each object gives the source_path and source_commit_sha of that resource (PLAT-DATA-11, \&quot;Source path\&quot;), so that a client can link each listed resource to its declaration (PLAT-DATA-11, \&quot;Source links\&quot;). | [optional]
**RegisteredCiTrusts** | **int32** | Number of non-deleted CITrusts that the repository did not import and whose registered_repository_id names it |
**DeleteRefusal** | Pointer to **string** | Present only when a delete would be refused at read time. The text of the reason of that 409 after the repository_in_use prefix. | [optional]

## Methods

### NewRepositoryImportedResources

`func NewRepositoryImportedResources(total int32, counts map[string]int32, gateways []string, platformServiceAccounts []string, registeredCiTrusts int32, ) *RepositoryImportedResources`

NewRepositoryImportedResources instantiates a new RepositoryImportedResources object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewRepositoryImportedResourcesWithDefaults

`func NewRepositoryImportedResourcesWithDefaults() *RepositoryImportedResources`

NewRepositoryImportedResourcesWithDefaults instantiates a new RepositoryImportedResources object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetTotal

`func (o *RepositoryImportedResources) GetTotal() int32`

GetTotal returns the Total field if non-nil, zero value otherwise.

### GetTotalOk

`func (o *RepositoryImportedResources) GetTotalOk() (*int32, bool)`

GetTotalOk returns a tuple with the Total field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetTotal

`func (o *RepositoryImportedResources) SetTotal(v int32)`

SetTotal sets Total field to given value.


### GetCounts

`func (o *RepositoryImportedResources) GetCounts() map[string]int32`

GetCounts returns the Counts field if non-nil, zero value otherwise.

### GetCountsOk

`func (o *RepositoryImportedResources) GetCountsOk() (*map[string]int32, bool)`

GetCountsOk returns a tuple with the Counts field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCounts

`func (o *RepositoryImportedResources) SetCounts(v map[string]int32)`

SetCounts sets Counts field to given value.


### GetGateways

`func (o *RepositoryImportedResources) GetGateways() []string`

GetGateways returns the Gateways field if non-nil, zero value otherwise.

### GetGatewaysOk

`func (o *RepositoryImportedResources) GetGatewaysOk() (*[]string, bool)`

GetGatewaysOk returns a tuple with the Gateways field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetGateways

`func (o *RepositoryImportedResources) SetGateways(v []string)`

SetGateways sets Gateways field to given value.


### GetPlatformServiceAccounts

`func (o *RepositoryImportedResources) GetPlatformServiceAccounts() []string`

GetPlatformServiceAccounts returns the PlatformServiceAccounts field if non-nil, zero value otherwise.

### GetPlatformServiceAccountsOk

`func (o *RepositoryImportedResources) GetPlatformServiceAccountsOk() (*[]string, bool)`

GetPlatformServiceAccountsOk returns a tuple with the PlatformServiceAccounts field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetPlatformServiceAccounts

`func (o *RepositoryImportedResources) SetPlatformServiceAccounts(v []string)`

SetPlatformServiceAccounts sets PlatformServiceAccounts field to given value.


### GetSources

`func (o *RepositoryImportedResources) GetSources() []RepositoryImportedResourceSource`

GetSources returns the Sources field if non-nil, zero value otherwise.

### GetSourcesOk

`func (o *RepositoryImportedResources) GetSourcesOk() (*[]RepositoryImportedResourceSource, bool)`

GetSourcesOk returns a tuple with the Sources field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSources

`func (o *RepositoryImportedResources) SetSources(v []RepositoryImportedResourceSource)`

SetSources sets Sources field to given value.

### HasSources

`func (o *RepositoryImportedResources) HasSources() bool`

HasSources returns a boolean if a field has been set.

### GetRegisteredCiTrusts

`func (o *RepositoryImportedResources) GetRegisteredCiTrusts() int32`

GetRegisteredCiTrusts returns the RegisteredCiTrusts field if non-nil, zero value otherwise.

### GetRegisteredCiTrustsOk

`func (o *RepositoryImportedResources) GetRegisteredCiTrustsOk() (*int32, bool)`

GetRegisteredCiTrustsOk returns a tuple with the RegisteredCiTrusts field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRegisteredCiTrusts

`func (o *RepositoryImportedResources) SetRegisteredCiTrusts(v int32)`

SetRegisteredCiTrusts sets RegisteredCiTrusts field to given value.


### GetDeleteRefusal

`func (o *RepositoryImportedResources) GetDeleteRefusal() string`

GetDeleteRefusal returns the DeleteRefusal field if non-nil, zero value otherwise.

### GetDeleteRefusalOk

`func (o *RepositoryImportedResources) GetDeleteRefusalOk() (*string, bool)`

GetDeleteRefusalOk returns a tuple with the DeleteRefusal field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetDeleteRefusal

`func (o *RepositoryImportedResources) SetDeleteRefusal(v string)`

SetDeleteRefusal sets DeleteRefusal field to given value.

### HasDeleteRefusal

`func (o *RepositoryImportedResources) HasDeleteRefusal() bool`

HasDeleteRefusal returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
