# GatewayAccessGrantRequest

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Username** | Pointer to **string** |  | [optional]
**ServiceAccountId** | Pointer to **string** | ID of a PlatformServiceAccount to grant the role to, in place of username | [optional]
**Subject** | Pointer to **string** | Optional Keycloak subject reference returned by the directory search | [optional]
**Role** | [**GatewayAccessRole**](GatewayAccessRole.md) |  |
**SkipDefaultWorkspaceBootstrap** | Pointer to **bool** | Skip adding an eligible user to the gateway&#39;s OpenShell default workspace | [optional] [default to false]
**WorkspaceCreator** | Pointer to **bool** | Grant the automation workspace creation of GTW-ACC-17. Accepted only for a user-role grant whose target is a PlatformServiceAccount.  | [optional]

## Methods

### NewGatewayAccessGrantRequest

`func NewGatewayAccessGrantRequest(role GatewayAccessRole, ) *GatewayAccessGrantRequest`

NewGatewayAccessGrantRequest instantiates a new GatewayAccessGrantRequest object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewGatewayAccessGrantRequestWithDefaults

`func NewGatewayAccessGrantRequestWithDefaults() *GatewayAccessGrantRequest`

NewGatewayAccessGrantRequestWithDefaults instantiates a new GatewayAccessGrantRequest object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetUsername

`func (o *GatewayAccessGrantRequest) GetUsername() string`

GetUsername returns the Username field if non-nil, zero value otherwise.

### GetUsernameOk

`func (o *GatewayAccessGrantRequest) GetUsernameOk() (*string, bool)`

GetUsernameOk returns a tuple with the Username field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetUsername

`func (o *GatewayAccessGrantRequest) SetUsername(v string)`

SetUsername sets Username field to given value.

### HasUsername

`func (o *GatewayAccessGrantRequest) HasUsername() bool`

HasUsername returns a boolean if a field has been set.

### GetServiceAccountId

`func (o *GatewayAccessGrantRequest) GetServiceAccountId() string`

GetServiceAccountId returns the ServiceAccountId field if non-nil, zero value otherwise.

### GetServiceAccountIdOk

`func (o *GatewayAccessGrantRequest) GetServiceAccountIdOk() (*string, bool)`

GetServiceAccountIdOk returns a tuple with the ServiceAccountId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetServiceAccountId

`func (o *GatewayAccessGrantRequest) SetServiceAccountId(v string)`

SetServiceAccountId sets ServiceAccountId field to given value.

### HasServiceAccountId

`func (o *GatewayAccessGrantRequest) HasServiceAccountId() bool`

HasServiceAccountId returns a boolean if a field has been set.

### GetSubject

`func (o *GatewayAccessGrantRequest) GetSubject() string`

GetSubject returns the Subject field if non-nil, zero value otherwise.

### GetSubjectOk

`func (o *GatewayAccessGrantRequest) GetSubjectOk() (*string, bool)`

GetSubjectOk returns a tuple with the Subject field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSubject

`func (o *GatewayAccessGrantRequest) SetSubject(v string)`

SetSubject sets Subject field to given value.

### HasSubject

`func (o *GatewayAccessGrantRequest) HasSubject() bool`

HasSubject returns a boolean if a field has been set.

### GetRole

`func (o *GatewayAccessGrantRequest) GetRole() GatewayAccessRole`

GetRole returns the Role field if non-nil, zero value otherwise.

### GetRoleOk

`func (o *GatewayAccessGrantRequest) GetRoleOk() (*GatewayAccessRole, bool)`

GetRoleOk returns a tuple with the Role field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRole

`func (o *GatewayAccessGrantRequest) SetRole(v GatewayAccessRole)`

SetRole sets Role field to given value.


### GetSkipDefaultWorkspaceBootstrap

`func (o *GatewayAccessGrantRequest) GetSkipDefaultWorkspaceBootstrap() bool`

GetSkipDefaultWorkspaceBootstrap returns the SkipDefaultWorkspaceBootstrap field if non-nil, zero value otherwise.

### GetSkipDefaultWorkspaceBootstrapOk

`func (o *GatewayAccessGrantRequest) GetSkipDefaultWorkspaceBootstrapOk() (*bool, bool)`

GetSkipDefaultWorkspaceBootstrapOk returns a tuple with the SkipDefaultWorkspaceBootstrap field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSkipDefaultWorkspaceBootstrap

`func (o *GatewayAccessGrantRequest) SetSkipDefaultWorkspaceBootstrap(v bool)`

SetSkipDefaultWorkspaceBootstrap sets SkipDefaultWorkspaceBootstrap field to given value.

### HasSkipDefaultWorkspaceBootstrap

`func (o *GatewayAccessGrantRequest) HasSkipDefaultWorkspaceBootstrap() bool`

HasSkipDefaultWorkspaceBootstrap returns a boolean if a field has been set.

### GetWorkspaceCreator

`func (o *GatewayAccessGrantRequest) GetWorkspaceCreator() bool`

GetWorkspaceCreator returns the WorkspaceCreator field if non-nil, zero value otherwise.

### GetWorkspaceCreatorOk

`func (o *GatewayAccessGrantRequest) GetWorkspaceCreatorOk() (*bool, bool)`

GetWorkspaceCreatorOk returns a tuple with the WorkspaceCreator field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetWorkspaceCreator

`func (o *GatewayAccessGrantRequest) SetWorkspaceCreator(v bool)`

SetWorkspaceCreator sets WorkspaceCreator field to given value.

### HasWorkspaceCreator

`func (o *GatewayAccessGrantRequest) HasWorkspaceCreator() bool`

HasWorkspaceCreator returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
