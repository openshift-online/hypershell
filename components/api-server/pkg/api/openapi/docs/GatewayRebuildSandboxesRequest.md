# GatewayRebuildSandboxesRequest

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Sandboxes** | Pointer to **[]string** |  | [optional]
**All** | Pointer to **bool** |  | [optional]

## Methods

### NewGatewayRebuildSandboxesRequest

`func NewGatewayRebuildSandboxesRequest() *GatewayRebuildSandboxesRequest`

NewGatewayRebuildSandboxesRequest instantiates a new GatewayRebuildSandboxesRequest object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewGatewayRebuildSandboxesRequestWithDefaults

`func NewGatewayRebuildSandboxesRequestWithDefaults() *GatewayRebuildSandboxesRequest`

NewGatewayRebuildSandboxesRequestWithDefaults instantiates a new GatewayRebuildSandboxesRequest object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetSandboxes

`func (o *GatewayRebuildSandboxesRequest) GetSandboxes() []string`

GetSandboxes returns the Sandboxes field if non-nil, zero value otherwise.

### GetSandboxesOk

`func (o *GatewayRebuildSandboxesRequest) GetSandboxesOk() (*[]string, bool)`

GetSandboxesOk returns a tuple with the Sandboxes field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSandboxes

`func (o *GatewayRebuildSandboxesRequest) SetSandboxes(v []string)`

SetSandboxes sets Sandboxes field to given value.

### HasSandboxes

`func (o *GatewayRebuildSandboxesRequest) HasSandboxes() bool`

HasSandboxes returns a boolean if a field has been set.

### GetAll

`func (o *GatewayRebuildSandboxesRequest) GetAll() bool`

GetAll returns the All field if non-nil, zero value otherwise.

### GetAllOk

`func (o *GatewayRebuildSandboxesRequest) GetAllOk() (*bool, bool)`

GetAllOk returns a tuple with the All field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetAll

`func (o *GatewayRebuildSandboxesRequest) SetAll(v bool)`

SetAll sets All field to given value.

### HasAll

`func (o *GatewayRebuildSandboxesRequest) HasAll() bool`

HasAll returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
