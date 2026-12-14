# GatewayAccessListItem

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**RoleBindingId** | **string** |  |
**UserId** | **string** |  |
**Username** | **string** |  |
**Name** | Pointer to **NullableString** |  | [optional]
**Email** | Pointer to **NullableString** |  | [optional]
**Role** | [**GatewayAccessRole**](GatewayAccessRole.md) |  |
**ServiceAccountId** | Pointer to **string** | Set when the grant belongs to a PlatformServiceAccount | [optional]
**ClientId** | Pointer to **string** | The client ID of the PlatformServiceAccount; absent for people | [optional]
**CanViewServiceAccount** | Pointer to **bool** | True when the caller may read the PlatformServiceAccount (an owner of the account, a platform admin, or the account itself); absent for people | [optional]
**GrantedAt** | **time.Time** |  |
**Workspaces** | **[]string** | Gateway-scoped workspace names for user rows; empty for admin rows and when workspace_visibility is unavailable |
**DefaultWorkspace** | Pointer to [**GatewayAccessDefaultWorkspace**](GatewayAccessDefaultWorkspace.md) |  | [optional]

## Methods

### NewGatewayAccessListItem

`func NewGatewayAccessListItem(roleBindingId string, userId string, username string, role GatewayAccessRole, grantedAt time.Time, workspaces []string, ) *GatewayAccessListItem`

NewGatewayAccessListItem instantiates a new GatewayAccessListItem object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewGatewayAccessListItemWithDefaults

`func NewGatewayAccessListItemWithDefaults() *GatewayAccessListItem`

NewGatewayAccessListItemWithDefaults instantiates a new GatewayAccessListItem object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetRoleBindingId

`func (o *GatewayAccessListItem) GetRoleBindingId() string`

GetRoleBindingId returns the RoleBindingId field if non-nil, zero value otherwise.

### GetRoleBindingIdOk

`func (o *GatewayAccessListItem) GetRoleBindingIdOk() (*string, bool)`

GetRoleBindingIdOk returns a tuple with the RoleBindingId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRoleBindingId

`func (o *GatewayAccessListItem) SetRoleBindingId(v string)`

SetRoleBindingId sets RoleBindingId field to given value.


### GetUserId

`func (o *GatewayAccessListItem) GetUserId() string`

GetUserId returns the UserId field if non-nil, zero value otherwise.

### GetUserIdOk

`func (o *GatewayAccessListItem) GetUserIdOk() (*string, bool)`

GetUserIdOk returns a tuple with the UserId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetUserId

`func (o *GatewayAccessListItem) SetUserId(v string)`

SetUserId sets UserId field to given value.


### GetUsername

`func (o *GatewayAccessListItem) GetUsername() string`

GetUsername returns the Username field if non-nil, zero value otherwise.

### GetUsernameOk

`func (o *GatewayAccessListItem) GetUsernameOk() (*string, bool)`

GetUsernameOk returns a tuple with the Username field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetUsername

`func (o *GatewayAccessListItem) SetUsername(v string)`

SetUsername sets Username field to given value.


### GetName

`func (o *GatewayAccessListItem) GetName() string`

GetName returns the Name field if non-nil, zero value otherwise.

### GetNameOk

`func (o *GatewayAccessListItem) GetNameOk() (*string, bool)`

GetNameOk returns a tuple with the Name field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetName

`func (o *GatewayAccessListItem) SetName(v string)`

SetName sets Name field to given value.

### HasName

`func (o *GatewayAccessListItem) HasName() bool`

HasName returns a boolean if a field has been set.

### SetNameNil

`func (o *GatewayAccessListItem) SetNameNil(b bool)`

 SetNameNil sets the value for Name to be an explicit nil

### UnsetName
`func (o *GatewayAccessListItem) UnsetName()`

UnsetName ensures that no value is present for Name, not even an explicit nil
### GetEmail

`func (o *GatewayAccessListItem) GetEmail() string`

GetEmail returns the Email field if non-nil, zero value otherwise.

### GetEmailOk

`func (o *GatewayAccessListItem) GetEmailOk() (*string, bool)`

GetEmailOk returns a tuple with the Email field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetEmail

`func (o *GatewayAccessListItem) SetEmail(v string)`

SetEmail sets Email field to given value.

### HasEmail

`func (o *GatewayAccessListItem) HasEmail() bool`

HasEmail returns a boolean if a field has been set.

### SetEmailNil

`func (o *GatewayAccessListItem) SetEmailNil(b bool)`

 SetEmailNil sets the value for Email to be an explicit nil

### UnsetEmail
`func (o *GatewayAccessListItem) UnsetEmail()`

UnsetEmail ensures that no value is present for Email, not even an explicit nil
### GetRole

`func (o *GatewayAccessListItem) GetRole() GatewayAccessRole`

GetRole returns the Role field if non-nil, zero value otherwise.

### GetRoleOk

`func (o *GatewayAccessListItem) GetRoleOk() (*GatewayAccessRole, bool)`

GetRoleOk returns a tuple with the Role field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRole

`func (o *GatewayAccessListItem) SetRole(v GatewayAccessRole)`

SetRole sets Role field to given value.


### GetServiceAccountId

`func (o *GatewayAccessListItem) GetServiceAccountId() string`

GetServiceAccountId returns the ServiceAccountId field if non-nil, zero value otherwise.

### GetServiceAccountIdOk

`func (o *GatewayAccessListItem) GetServiceAccountIdOk() (*string, bool)`

GetServiceAccountIdOk returns a tuple with the ServiceAccountId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetServiceAccountId

`func (o *GatewayAccessListItem) SetServiceAccountId(v string)`

SetServiceAccountId sets ServiceAccountId field to given value.

### HasServiceAccountId

`func (o *GatewayAccessListItem) HasServiceAccountId() bool`

HasServiceAccountId returns a boolean if a field has been set.

### GetClientId

`func (o *GatewayAccessListItem) GetClientId() string`

GetClientId returns the ClientId field if non-nil, zero value otherwise.

### GetClientIdOk

`func (o *GatewayAccessListItem) GetClientIdOk() (*string, bool)`

GetClientIdOk returns a tuple with the ClientId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetClientId

`func (o *GatewayAccessListItem) SetClientId(v string)`

SetClientId sets ClientId field to given value.

### HasClientId

`func (o *GatewayAccessListItem) HasClientId() bool`

HasClientId returns a boolean if a field has been set.

### GetCanViewServiceAccount

`func (o *GatewayAccessListItem) GetCanViewServiceAccount() bool`

GetCanViewServiceAccount returns the CanViewServiceAccount field if non-nil, zero value otherwise.

### GetCanViewServiceAccountOk

`func (o *GatewayAccessListItem) GetCanViewServiceAccountOk() (*bool, bool)`

GetCanViewServiceAccountOk returns a tuple with the CanViewServiceAccount field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCanViewServiceAccount

`func (o *GatewayAccessListItem) SetCanViewServiceAccount(v bool)`

SetCanViewServiceAccount sets CanViewServiceAccount field to given value.

### HasCanViewServiceAccount

`func (o *GatewayAccessListItem) HasCanViewServiceAccount() bool`

HasCanViewServiceAccount returns a boolean if a field has been set.

### GetGrantedAt

`func (o *GatewayAccessListItem) GetGrantedAt() time.Time`

GetGrantedAt returns the GrantedAt field if non-nil, zero value otherwise.

### GetGrantedAtOk

`func (o *GatewayAccessListItem) GetGrantedAtOk() (*time.Time, bool)`

GetGrantedAtOk returns a tuple with the GrantedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetGrantedAt

`func (o *GatewayAccessListItem) SetGrantedAt(v time.Time)`

SetGrantedAt sets GrantedAt field to given value.


### GetWorkspaces

`func (o *GatewayAccessListItem) GetWorkspaces() []string`

GetWorkspaces returns the Workspaces field if non-nil, zero value otherwise.

### GetWorkspacesOk

`func (o *GatewayAccessListItem) GetWorkspacesOk() (*[]string, bool)`

GetWorkspacesOk returns a tuple with the Workspaces field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetWorkspaces

`func (o *GatewayAccessListItem) SetWorkspaces(v []string)`

SetWorkspaces sets Workspaces field to given value.


### GetDefaultWorkspace

`func (o *GatewayAccessListItem) GetDefaultWorkspace() GatewayAccessDefaultWorkspace`

GetDefaultWorkspace returns the DefaultWorkspace field if non-nil, zero value otherwise.

### GetDefaultWorkspaceOk

`func (o *GatewayAccessListItem) GetDefaultWorkspaceOk() (*GatewayAccessDefaultWorkspace, bool)`

GetDefaultWorkspaceOk returns a tuple with the DefaultWorkspace field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetDefaultWorkspace

`func (o *GatewayAccessListItem) SetDefaultWorkspace(v GatewayAccessDefaultWorkspace)`

SetDefaultWorkspace sets DefaultWorkspace field to given value.

### HasDefaultWorkspace

`func (o *GatewayAccessListItem) HasDefaultWorkspace() bool`

HasDefaultWorkspace returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
