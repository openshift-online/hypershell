# ServiceRoutingCutoverRequest

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Version** | **string** | The version of the reviewed cutover. |
**Confirm** | **bool** | Must be true after reviewing the permanent loss of the gateway-mediated URLs. |

## Methods

### NewServiceRoutingCutoverRequest

`func NewServiceRoutingCutoverRequest(version string, confirm bool, ) *ServiceRoutingCutoverRequest`

NewServiceRoutingCutoverRequest instantiates a new ServiceRoutingCutoverRequest object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewServiceRoutingCutoverRequestWithDefaults

`func NewServiceRoutingCutoverRequestWithDefaults() *ServiceRoutingCutoverRequest`

NewServiceRoutingCutoverRequestWithDefaults instantiates a new ServiceRoutingCutoverRequest object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetVersion

`func (o *ServiceRoutingCutoverRequest) GetVersion() string`

GetVersion returns the Version field if non-nil, zero value otherwise.

### GetVersionOk

`func (o *ServiceRoutingCutoverRequest) GetVersionOk() (*string, bool)`

GetVersionOk returns a tuple with the Version field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetVersion

`func (o *ServiceRoutingCutoverRequest) SetVersion(v string)`

SetVersion sets Version field to given value.


### GetConfirm

`func (o *ServiceRoutingCutoverRequest) GetConfirm() bool`

GetConfirm returns the Confirm field if non-nil, zero value otherwise.

### GetConfirmOk

`func (o *ServiceRoutingCutoverRequest) GetConfirmOk() (*bool, bool)`

GetConfirmOk returns a tuple with the Confirm field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetConfirm

`func (o *ServiceRoutingCutoverRequest) SetConfirm(v bool)`

SetConfirm sets Confirm field to given value.



[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
