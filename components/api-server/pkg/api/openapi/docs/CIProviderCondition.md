# CIProviderCondition

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Type** | **string** | The condition type, for example BrokerOnlyExchange |
**Status** | **string** | Whether the condition holds |
**Reason** | **string** | A machine-readable reason, for example Restricted or PublicRequester |
**Message** | **string** | A human-readable description of the condition |
**LastTransitionTime** | **time.Time** | When the status last changed |

## Methods

### NewCIProviderCondition

`func NewCIProviderCondition(type_ string, status string, reason string, message string, lastTransitionTime time.Time, ) *CIProviderCondition`

NewCIProviderCondition instantiates a new CIProviderCondition object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewCIProviderConditionWithDefaults

`func NewCIProviderConditionWithDefaults() *CIProviderCondition`

NewCIProviderConditionWithDefaults instantiates a new CIProviderCondition object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetType

`func (o *CIProviderCondition) GetType() string`

GetType returns the Type field if non-nil, zero value otherwise.

### GetTypeOk

`func (o *CIProviderCondition) GetTypeOk() (*string, bool)`

GetTypeOk returns a tuple with the Type field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetType

`func (o *CIProviderCondition) SetType(v string)`

SetType sets Type field to given value.


### GetStatus

`func (o *CIProviderCondition) GetStatus() string`

GetStatus returns the Status field if non-nil, zero value otherwise.

### GetStatusOk

`func (o *CIProviderCondition) GetStatusOk() (*string, bool)`

GetStatusOk returns a tuple with the Status field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetStatus

`func (o *CIProviderCondition) SetStatus(v string)`

SetStatus sets Status field to given value.


### GetReason

`func (o *CIProviderCondition) GetReason() string`

GetReason returns the Reason field if non-nil, zero value otherwise.

### GetReasonOk

`func (o *CIProviderCondition) GetReasonOk() (*string, bool)`

GetReasonOk returns a tuple with the Reason field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetReason

`func (o *CIProviderCondition) SetReason(v string)`

SetReason sets Reason field to given value.


### GetMessage

`func (o *CIProviderCondition) GetMessage() string`

GetMessage returns the Message field if non-nil, zero value otherwise.

### GetMessageOk

`func (o *CIProviderCondition) GetMessageOk() (*string, bool)`

GetMessageOk returns a tuple with the Message field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetMessage

`func (o *CIProviderCondition) SetMessage(v string)`

SetMessage sets Message field to given value.


### GetLastTransitionTime

`func (o *CIProviderCondition) GetLastTransitionTime() time.Time`

GetLastTransitionTime returns the LastTransitionTime field if non-nil, zero value otherwise.

### GetLastTransitionTimeOk

`func (o *CIProviderCondition) GetLastTransitionTimeOk() (*time.Time, bool)`

GetLastTransitionTimeOk returns a tuple with the LastTransitionTime field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetLastTransitionTime

`func (o *CIProviderCondition) SetLastTransitionTime(v time.Time)`

SetLastTransitionTime sets LastTransitionTime field to given value.



[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
