# GatewayAccessWorkspaceVisibility

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Status** | **string** |  |
**Code** | Pointer to **string** | Stable machine-readable reason, present when status is unavailable | [optional]
**Message** | Pointer to **string** | Human-readable reason, present when status is unavailable | [optional]

## Methods

### NewGatewayAccessWorkspaceVisibility

`func NewGatewayAccessWorkspaceVisibility(status string, ) *GatewayAccessWorkspaceVisibility`

NewGatewayAccessWorkspaceVisibility instantiates a new GatewayAccessWorkspaceVisibility object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewGatewayAccessWorkspaceVisibilityWithDefaults

`func NewGatewayAccessWorkspaceVisibilityWithDefaults() *GatewayAccessWorkspaceVisibility`

NewGatewayAccessWorkspaceVisibilityWithDefaults instantiates a new GatewayAccessWorkspaceVisibility object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetStatus

`func (o *GatewayAccessWorkspaceVisibility) GetStatus() string`

GetStatus returns the Status field if non-nil, zero value otherwise.

### GetStatusOk

`func (o *GatewayAccessWorkspaceVisibility) GetStatusOk() (*string, bool)`

GetStatusOk returns a tuple with the Status field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetStatus

`func (o *GatewayAccessWorkspaceVisibility) SetStatus(v string)`

SetStatus sets Status field to given value.


### GetCode

`func (o *GatewayAccessWorkspaceVisibility) GetCode() string`

GetCode returns the Code field if non-nil, zero value otherwise.

### GetCodeOk

`func (o *GatewayAccessWorkspaceVisibility) GetCodeOk() (*string, bool)`

GetCodeOk returns a tuple with the Code field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCode

`func (o *GatewayAccessWorkspaceVisibility) SetCode(v string)`

SetCode sets Code field to given value.

### HasCode

`func (o *GatewayAccessWorkspaceVisibility) HasCode() bool`

HasCode returns a boolean if a field has been set.

### GetMessage

`func (o *GatewayAccessWorkspaceVisibility) GetMessage() string`

GetMessage returns the Message field if non-nil, zero value otherwise.

### GetMessageOk

`func (o *GatewayAccessWorkspaceVisibility) GetMessageOk() (*string, bool)`

GetMessageOk returns a tuple with the Message field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetMessage

`func (o *GatewayAccessWorkspaceVisibility) SetMessage(v string)`

SetMessage sets Message field to given value.

### HasMessage

`func (o *GatewayAccessWorkspaceVisibility) HasMessage() bool`

HasMessage returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
