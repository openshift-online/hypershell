# GatewayAccessChangeRoleRequest

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Role** | Pointer to [**GatewayAccessRole**](GatewayAccessRole.md) |  | [optional]
**WorkspaceCreator** | Pointer to **bool** | Set or clear the automation workspace creation of GTW-ACC-17. Absent leaves it unchanged; accepted only on the user tier with a PlatformServiceAccount target.  | [optional]

## Methods

### NewGatewayAccessChangeRoleRequest

`func NewGatewayAccessChangeRoleRequest() *GatewayAccessChangeRoleRequest`

NewGatewayAccessChangeRoleRequest instantiates a new GatewayAccessChangeRoleRequest object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewGatewayAccessChangeRoleRequestWithDefaults

`func NewGatewayAccessChangeRoleRequestWithDefaults() *GatewayAccessChangeRoleRequest`

NewGatewayAccessChangeRoleRequestWithDefaults instantiates a new GatewayAccessChangeRoleRequest object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetRole

`func (o *GatewayAccessChangeRoleRequest) GetRole() GatewayAccessRole`

GetRole returns the Role field if non-nil, zero value otherwise.

### GetRoleOk

`func (o *GatewayAccessChangeRoleRequest) GetRoleOk() (*GatewayAccessRole, bool)`

GetRoleOk returns a tuple with the Role field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRole

`func (o *GatewayAccessChangeRoleRequest) SetRole(v GatewayAccessRole)`

SetRole sets Role field to given value.

### HasRole

`func (o *GatewayAccessChangeRoleRequest) HasRole() bool`

HasRole returns a boolean if a field has been set.

### GetWorkspaceCreator

`func (o *GatewayAccessChangeRoleRequest) GetWorkspaceCreator() bool`

GetWorkspaceCreator returns the WorkspaceCreator field if non-nil, zero value otherwise.

### GetWorkspaceCreatorOk

`func (o *GatewayAccessChangeRoleRequest) GetWorkspaceCreatorOk() (*bool, bool)`

GetWorkspaceCreatorOk returns a tuple with the WorkspaceCreator field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetWorkspaceCreator

`func (o *GatewayAccessChangeRoleRequest) SetWorkspaceCreator(v bool)`

SetWorkspaceCreator sets WorkspaceCreator field to given value.

### HasWorkspaceCreator

`func (o *GatewayAccessChangeRoleRequest) HasWorkspaceCreator() bool`

HasWorkspaceCreator returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
