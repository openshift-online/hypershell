# OpenShellGatewayServiceAccountWorkspaceVisibility

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Status** | **string** |  |
**Code** | Pointer to **string** | Stable machine-readable reason, present when status is unavailable | [optional]
**Message** | Pointer to **string** | Human-readable reason, present when status is unavailable | [optional]

## Methods

### NewOpenShellGatewayServiceAccountWorkspaceVisibility

`func NewOpenShellGatewayServiceAccountWorkspaceVisibility(status string, ) *OpenShellGatewayServiceAccountWorkspaceVisibility`

NewOpenShellGatewayServiceAccountWorkspaceVisibility instantiates a new OpenShellGatewayServiceAccountWorkspaceVisibility object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewOpenShellGatewayServiceAccountWorkspaceVisibilityWithDefaults

`func NewOpenShellGatewayServiceAccountWorkspaceVisibilityWithDefaults() *OpenShellGatewayServiceAccountWorkspaceVisibility`

NewOpenShellGatewayServiceAccountWorkspaceVisibilityWithDefaults instantiates a new OpenShellGatewayServiceAccountWorkspaceVisibility object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetStatus

`func (o *OpenShellGatewayServiceAccountWorkspaceVisibility) GetStatus() string`

GetStatus returns the Status field if non-nil, zero value otherwise.

### GetStatusOk

`func (o *OpenShellGatewayServiceAccountWorkspaceVisibility) GetStatusOk() (*string, bool)`

GetStatusOk returns a tuple with the Status field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetStatus

`func (o *OpenShellGatewayServiceAccountWorkspaceVisibility) SetStatus(v string)`

SetStatus sets Status field to given value.


### GetCode

`func (o *OpenShellGatewayServiceAccountWorkspaceVisibility) GetCode() string`

GetCode returns the Code field if non-nil, zero value otherwise.

### GetCodeOk

`func (o *OpenShellGatewayServiceAccountWorkspaceVisibility) GetCodeOk() (*string, bool)`

GetCodeOk returns a tuple with the Code field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCode

`func (o *OpenShellGatewayServiceAccountWorkspaceVisibility) SetCode(v string)`

SetCode sets Code field to given value.

### HasCode

`func (o *OpenShellGatewayServiceAccountWorkspaceVisibility) HasCode() bool`

HasCode returns a boolean if a field has been set.

### GetMessage

`func (o *OpenShellGatewayServiceAccountWorkspaceVisibility) GetMessage() string`

GetMessage returns the Message field if non-nil, zero value otherwise.

### GetMessageOk

`func (o *OpenShellGatewayServiceAccountWorkspaceVisibility) GetMessageOk() (*string, bool)`

GetMessageOk returns a tuple with the Message field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetMessage

`func (o *OpenShellGatewayServiceAccountWorkspaceVisibility) SetMessage(v string)`

SetMessage sets Message field to given value.

### HasMessage

`func (o *OpenShellGatewayServiceAccountWorkspaceVisibility) HasMessage() bool`

HasMessage returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
