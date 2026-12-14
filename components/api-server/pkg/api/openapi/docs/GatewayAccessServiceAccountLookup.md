# GatewayAccessServiceAccountLookup

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Id** | **string** | The PlatformServiceAccount ID; the service_account_id of a grant request |
**Name** | **string** | The current name of the PlatformServiceAccount |
**Status** | **string** |  |
**HasAccess** | **bool** | True when the account holds a role on this gateway; role is then set |
**Role** | Pointer to [**GatewayAccessRole**](GatewayAccessRole.md) |  | [optional]

## Methods

### NewGatewayAccessServiceAccountLookup

`func NewGatewayAccessServiceAccountLookup(id string, name string, status string, hasAccess bool, ) *GatewayAccessServiceAccountLookup`

NewGatewayAccessServiceAccountLookup instantiates a new GatewayAccessServiceAccountLookup object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewGatewayAccessServiceAccountLookupWithDefaults

`func NewGatewayAccessServiceAccountLookupWithDefaults() *GatewayAccessServiceAccountLookup`

NewGatewayAccessServiceAccountLookupWithDefaults instantiates a new GatewayAccessServiceAccountLookup object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetId

`func (o *GatewayAccessServiceAccountLookup) GetId() string`

GetId returns the Id field if non-nil, zero value otherwise.

### GetIdOk

`func (o *GatewayAccessServiceAccountLookup) GetIdOk() (*string, bool)`

GetIdOk returns a tuple with the Id field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetId

`func (o *GatewayAccessServiceAccountLookup) SetId(v string)`

SetId sets Id field to given value.


### GetName

`func (o *GatewayAccessServiceAccountLookup) GetName() string`

GetName returns the Name field if non-nil, zero value otherwise.

### GetNameOk

`func (o *GatewayAccessServiceAccountLookup) GetNameOk() (*string, bool)`

GetNameOk returns a tuple with the Name field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetName

`func (o *GatewayAccessServiceAccountLookup) SetName(v string)`

SetName sets Name field to given value.


### GetStatus

`func (o *GatewayAccessServiceAccountLookup) GetStatus() string`

GetStatus returns the Status field if non-nil, zero value otherwise.

### GetStatusOk

`func (o *GatewayAccessServiceAccountLookup) GetStatusOk() (*string, bool)`

GetStatusOk returns a tuple with the Status field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetStatus

`func (o *GatewayAccessServiceAccountLookup) SetStatus(v string)`

SetStatus sets Status field to given value.


### GetHasAccess

`func (o *GatewayAccessServiceAccountLookup) GetHasAccess() bool`

GetHasAccess returns the HasAccess field if non-nil, zero value otherwise.

### GetHasAccessOk

`func (o *GatewayAccessServiceAccountLookup) GetHasAccessOk() (*bool, bool)`

GetHasAccessOk returns a tuple with the HasAccess field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetHasAccess

`func (o *GatewayAccessServiceAccountLookup) SetHasAccess(v bool)`

SetHasAccess sets HasAccess field to given value.


### GetRole

`func (o *GatewayAccessServiceAccountLookup) GetRole() GatewayAccessRole`

GetRole returns the Role field if non-nil, zero value otherwise.

### GetRoleOk

`func (o *GatewayAccessServiceAccountLookup) GetRoleOk() (*GatewayAccessRole, bool)`

GetRoleOk returns a tuple with the Role field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRole

`func (o *GatewayAccessServiceAccountLookup) SetRole(v GatewayAccessRole)`

SetRole sets Role field to given value.

### HasRole

`func (o *GatewayAccessServiceAccountLookup) HasRole() bool`

HasRole returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
