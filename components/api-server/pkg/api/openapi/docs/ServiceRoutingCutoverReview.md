# ServiceRoutingCutoverReview

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Allowed** | **bool** | Whether a cutover can be requested now. |
**Reason** | Pointer to **string** | Stable reason code when a cutover is not allowed, or cutover_available. | [optional]
**Version** | **string** | Opaque version binding the routing record, the inventory snapshot and the deployed configuration. Send it back with the confirmation. |
**AffectedServices** | **int32** | Number of discovered services whose gateway-mediated URL stops working. |
**Phase** | Pointer to **string** | Current cutover phase, when one was requested. | [optional]
**CutoverReason** | Pointer to **string** | Stable reason code the control plane reported for a blocked cutover, or for a switching cutover that stalled before or after the routing change (OSG-SVXT-02). Absent when the cutover is not blocked or stalled. | [optional]
**RestartRequired** | Pointer to **[]string** | Sandboxes whose supervisor lacks the application listener, at most the first 100 by name. Their services stay unreachable after the cutover until each sandbox is restarted (OSG-SVCX-17). | [optional]
**RestartRequiredTotal** | Pointer to **int64** | Number of sandboxes that need a restart. Present only when restart_required lists the first 100 of more. | [optional]

## Methods

### NewServiceRoutingCutoverReview

`func NewServiceRoutingCutoverReview(allowed bool, version string, affectedServices int32, ) *ServiceRoutingCutoverReview`

NewServiceRoutingCutoverReview instantiates a new ServiceRoutingCutoverReview object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewServiceRoutingCutoverReviewWithDefaults

`func NewServiceRoutingCutoverReviewWithDefaults() *ServiceRoutingCutoverReview`

NewServiceRoutingCutoverReviewWithDefaults instantiates a new ServiceRoutingCutoverReview object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetAllowed

`func (o *ServiceRoutingCutoverReview) GetAllowed() bool`

GetAllowed returns the Allowed field if non-nil, zero value otherwise.

### GetAllowedOk

`func (o *ServiceRoutingCutoverReview) GetAllowedOk() (*bool, bool)`

GetAllowedOk returns a tuple with the Allowed field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetAllowed

`func (o *ServiceRoutingCutoverReview) SetAllowed(v bool)`

SetAllowed sets Allowed field to given value.


### GetReason

`func (o *ServiceRoutingCutoverReview) GetReason() string`

GetReason returns the Reason field if non-nil, zero value otherwise.

### GetReasonOk

`func (o *ServiceRoutingCutoverReview) GetReasonOk() (*string, bool)`

GetReasonOk returns a tuple with the Reason field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetReason

`func (o *ServiceRoutingCutoverReview) SetReason(v string)`

SetReason sets Reason field to given value.

### HasReason

`func (o *ServiceRoutingCutoverReview) HasReason() bool`

HasReason returns a boolean if a field has been set.

### GetVersion

`func (o *ServiceRoutingCutoverReview) GetVersion() string`

GetVersion returns the Version field if non-nil, zero value otherwise.

### GetVersionOk

`func (o *ServiceRoutingCutoverReview) GetVersionOk() (*string, bool)`

GetVersionOk returns a tuple with the Version field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetVersion

`func (o *ServiceRoutingCutoverReview) SetVersion(v string)`

SetVersion sets Version field to given value.


### GetAffectedServices

`func (o *ServiceRoutingCutoverReview) GetAffectedServices() int32`

GetAffectedServices returns the AffectedServices field if non-nil, zero value otherwise.

### GetAffectedServicesOk

`func (o *ServiceRoutingCutoverReview) GetAffectedServicesOk() (*int32, bool)`

GetAffectedServicesOk returns a tuple with the AffectedServices field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetAffectedServices

`func (o *ServiceRoutingCutoverReview) SetAffectedServices(v int32)`

SetAffectedServices sets AffectedServices field to given value.


### GetPhase

`func (o *ServiceRoutingCutoverReview) GetPhase() string`

GetPhase returns the Phase field if non-nil, zero value otherwise.

### GetPhaseOk

`func (o *ServiceRoutingCutoverReview) GetPhaseOk() (*string, bool)`

GetPhaseOk returns a tuple with the Phase field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetPhase

`func (o *ServiceRoutingCutoverReview) SetPhase(v string)`

SetPhase sets Phase field to given value.

### HasPhase

`func (o *ServiceRoutingCutoverReview) HasPhase() bool`

HasPhase returns a boolean if a field has been set.

### GetCutoverReason

`func (o *ServiceRoutingCutoverReview) GetCutoverReason() string`

GetCutoverReason returns the CutoverReason field if non-nil, zero value otherwise.

### GetCutoverReasonOk

`func (o *ServiceRoutingCutoverReview) GetCutoverReasonOk() (*string, bool)`

GetCutoverReasonOk returns a tuple with the CutoverReason field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCutoverReason

`func (o *ServiceRoutingCutoverReview) SetCutoverReason(v string)`

SetCutoverReason sets CutoverReason field to given value.

### HasCutoverReason

`func (o *ServiceRoutingCutoverReview) HasCutoverReason() bool`

HasCutoverReason returns a boolean if a field has been set.

### GetRestartRequired

`func (o *ServiceRoutingCutoverReview) GetRestartRequired() []string`

GetRestartRequired returns the RestartRequired field if non-nil, zero value otherwise.

### GetRestartRequiredOk

`func (o *ServiceRoutingCutoverReview) GetRestartRequiredOk() (*[]string, bool)`

GetRestartRequiredOk returns a tuple with the RestartRequired field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRestartRequired

`func (o *ServiceRoutingCutoverReview) SetRestartRequired(v []string)`

SetRestartRequired sets RestartRequired field to given value.

### HasRestartRequired

`func (o *ServiceRoutingCutoverReview) HasRestartRequired() bool`

HasRestartRequired returns a boolean if a field has been set.

### GetRestartRequiredTotal

`func (o *ServiceRoutingCutoverReview) GetRestartRequiredTotal() int64`

GetRestartRequiredTotal returns the RestartRequiredTotal field if non-nil, zero value otherwise.

### GetRestartRequiredTotalOk

`func (o *ServiceRoutingCutoverReview) GetRestartRequiredTotalOk() (*int64, bool)`

GetRestartRequiredTotalOk returns a tuple with the RestartRequiredTotal field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRestartRequiredTotal

`func (o *ServiceRoutingCutoverReview) SetRestartRequiredTotal(v int64)`

SetRestartRequiredTotal sets RestartRequiredTotal field to given value.

### HasRestartRequiredTotal

`func (o *ServiceRoutingCutoverReview) HasRestartRequiredTotal() bool`

HasRestartRequiredTotal returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
