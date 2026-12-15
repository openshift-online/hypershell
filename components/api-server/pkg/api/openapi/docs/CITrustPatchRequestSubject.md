# CITrustPatchRequestSubject

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Repository** | Pointer to **string** |  | [optional]
**ProjectPath** | Pointer to **string** |  | [optional]
**Ref** | Pointer to **string** |  | [optional]
**Environment** | Pointer to **string** |  | [optional]
**RefProtected** | Pointer to **bool** |  | [optional]
**WorkflowRef** | Pointer to **string** |  | [optional]
**Events** | Pointer to **[]string** | Replaces the stored event list. Omit to keep it. JSON null is refused with 400 (PLAT-DATA-25). | [optional]

## Methods

### NewCITrustPatchRequestSubject

`func NewCITrustPatchRequestSubject() *CITrustPatchRequestSubject`

NewCITrustPatchRequestSubject instantiates a new CITrustPatchRequestSubject object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewCITrustPatchRequestSubjectWithDefaults

`func NewCITrustPatchRequestSubjectWithDefaults() *CITrustPatchRequestSubject`

NewCITrustPatchRequestSubjectWithDefaults instantiates a new CITrustPatchRequestSubject object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetRepository

`func (o *CITrustPatchRequestSubject) GetRepository() string`

GetRepository returns the Repository field if non-nil, zero value otherwise.

### GetRepositoryOk

`func (o *CITrustPatchRequestSubject) GetRepositoryOk() (*string, bool)`

GetRepositoryOk returns a tuple with the Repository field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRepository

`func (o *CITrustPatchRequestSubject) SetRepository(v string)`

SetRepository sets Repository field to given value.

### HasRepository

`func (o *CITrustPatchRequestSubject) HasRepository() bool`

HasRepository returns a boolean if a field has been set.

### GetProjectPath

`func (o *CITrustPatchRequestSubject) GetProjectPath() string`

GetProjectPath returns the ProjectPath field if non-nil, zero value otherwise.

### GetProjectPathOk

`func (o *CITrustPatchRequestSubject) GetProjectPathOk() (*string, bool)`

GetProjectPathOk returns a tuple with the ProjectPath field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetProjectPath

`func (o *CITrustPatchRequestSubject) SetProjectPath(v string)`

SetProjectPath sets ProjectPath field to given value.

### HasProjectPath

`func (o *CITrustPatchRequestSubject) HasProjectPath() bool`

HasProjectPath returns a boolean if a field has been set.

### GetRef

`func (o *CITrustPatchRequestSubject) GetRef() string`

GetRef returns the Ref field if non-nil, zero value otherwise.

### GetRefOk

`func (o *CITrustPatchRequestSubject) GetRefOk() (*string, bool)`

GetRefOk returns a tuple with the Ref field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRef

`func (o *CITrustPatchRequestSubject) SetRef(v string)`

SetRef sets Ref field to given value.

### HasRef

`func (o *CITrustPatchRequestSubject) HasRef() bool`

HasRef returns a boolean if a field has been set.

### GetEnvironment

`func (o *CITrustPatchRequestSubject) GetEnvironment() string`

GetEnvironment returns the Environment field if non-nil, zero value otherwise.

### GetEnvironmentOk

`func (o *CITrustPatchRequestSubject) GetEnvironmentOk() (*string, bool)`

GetEnvironmentOk returns a tuple with the Environment field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetEnvironment

`func (o *CITrustPatchRequestSubject) SetEnvironment(v string)`

SetEnvironment sets Environment field to given value.

### HasEnvironment

`func (o *CITrustPatchRequestSubject) HasEnvironment() bool`

HasEnvironment returns a boolean if a field has been set.

### GetRefProtected

`func (o *CITrustPatchRequestSubject) GetRefProtected() bool`

GetRefProtected returns the RefProtected field if non-nil, zero value otherwise.

### GetRefProtectedOk

`func (o *CITrustPatchRequestSubject) GetRefProtectedOk() (*bool, bool)`

GetRefProtectedOk returns a tuple with the RefProtected field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRefProtected

`func (o *CITrustPatchRequestSubject) SetRefProtected(v bool)`

SetRefProtected sets RefProtected field to given value.

### HasRefProtected

`func (o *CITrustPatchRequestSubject) HasRefProtected() bool`

HasRefProtected returns a boolean if a field has been set.

### GetWorkflowRef

`func (o *CITrustPatchRequestSubject) GetWorkflowRef() string`

GetWorkflowRef returns the WorkflowRef field if non-nil, zero value otherwise.

### GetWorkflowRefOk

`func (o *CITrustPatchRequestSubject) GetWorkflowRefOk() (*string, bool)`

GetWorkflowRefOk returns a tuple with the WorkflowRef field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetWorkflowRef

`func (o *CITrustPatchRequestSubject) SetWorkflowRef(v string)`

SetWorkflowRef sets WorkflowRef field to given value.

### HasWorkflowRef

`func (o *CITrustPatchRequestSubject) HasWorkflowRef() bool`

HasWorkflowRef returns a boolean if a field has been set.

### GetEvents

`func (o *CITrustPatchRequestSubject) GetEvents() []string`

GetEvents returns the Events field if non-nil, zero value otherwise.

### GetEventsOk

`func (o *CITrustPatchRequestSubject) GetEventsOk() (*[]string, bool)`

GetEventsOk returns a tuple with the Events field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetEvents

`func (o *CITrustPatchRequestSubject) SetEvents(v []string)`

SetEvents sets Events field to given value.

### HasEvents

`func (o *CITrustPatchRequestSubject) HasEvents() bool`

HasEvents returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
