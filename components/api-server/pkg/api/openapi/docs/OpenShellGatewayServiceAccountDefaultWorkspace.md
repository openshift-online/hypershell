# OpenShellGatewayServiceAccountDefaultWorkspace

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Status** | **string** |  |
**Reason** | Pointer to **string** | Stable machine-readable reason, present when status is failed | [optional]
**Message** | Pointer to **string** | Human-readable reason, present when status is failed | [optional]

## Methods

### NewOpenShellGatewayServiceAccountDefaultWorkspace

`func NewOpenShellGatewayServiceAccountDefaultWorkspace(status string, ) *OpenShellGatewayServiceAccountDefaultWorkspace`

NewOpenShellGatewayServiceAccountDefaultWorkspace instantiates a new OpenShellGatewayServiceAccountDefaultWorkspace object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewOpenShellGatewayServiceAccountDefaultWorkspaceWithDefaults

`func NewOpenShellGatewayServiceAccountDefaultWorkspaceWithDefaults() *OpenShellGatewayServiceAccountDefaultWorkspace`

NewOpenShellGatewayServiceAccountDefaultWorkspaceWithDefaults instantiates a new OpenShellGatewayServiceAccountDefaultWorkspace object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetStatus

`func (o *OpenShellGatewayServiceAccountDefaultWorkspace) GetStatus() string`

GetStatus returns the Status field if non-nil, zero value otherwise.

### GetStatusOk

`func (o *OpenShellGatewayServiceAccountDefaultWorkspace) GetStatusOk() (*string, bool)`

GetStatusOk returns a tuple with the Status field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetStatus

`func (o *OpenShellGatewayServiceAccountDefaultWorkspace) SetStatus(v string)`

SetStatus sets Status field to given value.


### GetReason

`func (o *OpenShellGatewayServiceAccountDefaultWorkspace) GetReason() string`

GetReason returns the Reason field if non-nil, zero value otherwise.

### GetReasonOk

`func (o *OpenShellGatewayServiceAccountDefaultWorkspace) GetReasonOk() (*string, bool)`

GetReasonOk returns a tuple with the Reason field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetReason

`func (o *OpenShellGatewayServiceAccountDefaultWorkspace) SetReason(v string)`

SetReason sets Reason field to given value.

### HasReason

`func (o *OpenShellGatewayServiceAccountDefaultWorkspace) HasReason() bool`

HasReason returns a boolean if a field has been set.

### GetMessage

`func (o *OpenShellGatewayServiceAccountDefaultWorkspace) GetMessage() string`

GetMessage returns the Message field if non-nil, zero value otherwise.

### GetMessageOk

`func (o *OpenShellGatewayServiceAccountDefaultWorkspace) GetMessageOk() (*string, bool)`

GetMessageOk returns a tuple with the Message field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetMessage

`func (o *OpenShellGatewayServiceAccountDefaultWorkspace) SetMessage(v string)`

SetMessage sets Message field to given value.

### HasMessage

`func (o *OpenShellGatewayServiceAccountDefaultWorkspace) HasMessage() bool`

HasMessage returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
