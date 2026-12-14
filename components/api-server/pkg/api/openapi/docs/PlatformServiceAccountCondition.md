# PlatformServiceAccountCondition

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Type** | **string** | The condition type; the control plane reports IdentityReady |
**Status** | **string** |  |
**Reason** | **string** |  |
**Message** | **string** |  |
**LastTransitionTime** | **time.Time** | The time the status last changed |
**ObservedGeneration** | **int64** | The account generation the control plane acted on |

## Methods

### NewPlatformServiceAccountCondition

`func NewPlatformServiceAccountCondition(type_ string, status string, reason string, message string, lastTransitionTime time.Time, observedGeneration int64, ) *PlatformServiceAccountCondition`

NewPlatformServiceAccountCondition instantiates a new PlatformServiceAccountCondition object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewPlatformServiceAccountConditionWithDefaults

`func NewPlatformServiceAccountConditionWithDefaults() *PlatformServiceAccountCondition`

NewPlatformServiceAccountConditionWithDefaults instantiates a new PlatformServiceAccountCondition object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetType

`func (o *PlatformServiceAccountCondition) GetType() string`

GetType returns the Type field if non-nil, zero value otherwise.

### GetTypeOk

`func (o *PlatformServiceAccountCondition) GetTypeOk() (*string, bool)`

GetTypeOk returns a tuple with the Type field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetType

`func (o *PlatformServiceAccountCondition) SetType(v string)`

SetType sets Type field to given value.


### GetStatus

`func (o *PlatformServiceAccountCondition) GetStatus() string`

GetStatus returns the Status field if non-nil, zero value otherwise.

### GetStatusOk

`func (o *PlatformServiceAccountCondition) GetStatusOk() (*string, bool)`

GetStatusOk returns a tuple with the Status field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetStatus

`func (o *PlatformServiceAccountCondition) SetStatus(v string)`

SetStatus sets Status field to given value.


### GetReason

`func (o *PlatformServiceAccountCondition) GetReason() string`

GetReason returns the Reason field if non-nil, zero value otherwise.

### GetReasonOk

`func (o *PlatformServiceAccountCondition) GetReasonOk() (*string, bool)`

GetReasonOk returns a tuple with the Reason field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetReason

`func (o *PlatformServiceAccountCondition) SetReason(v string)`

SetReason sets Reason field to given value.


### GetMessage

`func (o *PlatformServiceAccountCondition) GetMessage() string`

GetMessage returns the Message field if non-nil, zero value otherwise.

### GetMessageOk

`func (o *PlatformServiceAccountCondition) GetMessageOk() (*string, bool)`

GetMessageOk returns a tuple with the Message field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetMessage

`func (o *PlatformServiceAccountCondition) SetMessage(v string)`

SetMessage sets Message field to given value.


### GetLastTransitionTime

`func (o *PlatformServiceAccountCondition) GetLastTransitionTime() time.Time`

GetLastTransitionTime returns the LastTransitionTime field if non-nil, zero value otherwise.

### GetLastTransitionTimeOk

`func (o *PlatformServiceAccountCondition) GetLastTransitionTimeOk() (*time.Time, bool)`

GetLastTransitionTimeOk returns a tuple with the LastTransitionTime field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetLastTransitionTime

`func (o *PlatformServiceAccountCondition) SetLastTransitionTime(v time.Time)`

SetLastTransitionTime sets LastTransitionTime field to given value.


### GetObservedGeneration

`func (o *PlatformServiceAccountCondition) GetObservedGeneration() int64`

GetObservedGeneration returns the ObservedGeneration field if non-nil, zero value otherwise.

### GetObservedGenerationOk

`func (o *PlatformServiceAccountCondition) GetObservedGenerationOk() (*int64, bool)`

GetObservedGenerationOk returns a tuple with the ObservedGeneration field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetObservedGeneration

`func (o *PlatformServiceAccountCondition) SetObservedGeneration(v int64)`

SetObservedGeneration sets ObservedGeneration field to given value.



[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
