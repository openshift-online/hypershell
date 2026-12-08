# GatewayOwnedWorkspace

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**GatewayId** | **string** |  |
**UserId** | **string** | The owning automation identity&#39;s account user |
**Workspace** | **string** | The OpenShell workspace name |
**CreatedAt** | **time.Time** |  |

## Methods

### NewGatewayOwnedWorkspace

`func NewGatewayOwnedWorkspace(gatewayId string, userId string, workspace string, createdAt time.Time, ) *GatewayOwnedWorkspace`

NewGatewayOwnedWorkspace instantiates a new GatewayOwnedWorkspace object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewGatewayOwnedWorkspaceWithDefaults

`func NewGatewayOwnedWorkspaceWithDefaults() *GatewayOwnedWorkspace`

NewGatewayOwnedWorkspaceWithDefaults instantiates a new GatewayOwnedWorkspace object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetGatewayId

`func (o *GatewayOwnedWorkspace) GetGatewayId() string`

GetGatewayId returns the GatewayId field if non-nil, zero value otherwise.

### GetGatewayIdOk

`func (o *GatewayOwnedWorkspace) GetGatewayIdOk() (*string, bool)`

GetGatewayIdOk returns a tuple with the GatewayId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetGatewayId

`func (o *GatewayOwnedWorkspace) SetGatewayId(v string)`

SetGatewayId sets GatewayId field to given value.


### GetUserId

`func (o *GatewayOwnedWorkspace) GetUserId() string`

GetUserId returns the UserId field if non-nil, zero value otherwise.

### GetUserIdOk

`func (o *GatewayOwnedWorkspace) GetUserIdOk() (*string, bool)`

GetUserIdOk returns a tuple with the UserId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetUserId

`func (o *GatewayOwnedWorkspace) SetUserId(v string)`

SetUserId sets UserId field to given value.


### GetWorkspace

`func (o *GatewayOwnedWorkspace) GetWorkspace() string`

GetWorkspace returns the Workspace field if non-nil, zero value otherwise.

### GetWorkspaceOk

`func (o *GatewayOwnedWorkspace) GetWorkspaceOk() (*string, bool)`

GetWorkspaceOk returns a tuple with the Workspace field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetWorkspace

`func (o *GatewayOwnedWorkspace) SetWorkspace(v string)`

SetWorkspace sets Workspace field to given value.


### GetCreatedAt

`func (o *GatewayOwnedWorkspace) GetCreatedAt() time.Time`

GetCreatedAt returns the CreatedAt field if non-nil, zero value otherwise.

### GetCreatedAtOk

`func (o *GatewayOwnedWorkspace) GetCreatedAtOk() (*time.Time, bool)`

GetCreatedAtOk returns a tuple with the CreatedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCreatedAt

`func (o *GatewayOwnedWorkspace) SetCreatedAt(v time.Time)`

SetCreatedAt sets CreatedAt field to given value.



[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
