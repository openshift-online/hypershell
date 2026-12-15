# PlatformServiceAccountFederatedCredentialSubject

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Repository** | Pointer to **string** |  | [optional]
**ProjectPath** | Pointer to **string** |  | [optional]
**Ref** | Pointer to **string** |  | [optional]
**Environment** | Pointer to **string** |  | [optional]
**WorkflowRef** | Pointer to **string** |  | [optional]
**RefProtected** | Pointer to **bool** |  | [optional]
**Events** | Pointer to **[]string** | GitHub only: the event names whose runs the credential accepts, sorted. When absent, the broker accepts push, schedule, and workflow_dispatch (PLAT-DATA-25, \&quot;Event rule\&quot;). | [optional]

## Methods

### NewPlatformServiceAccountFederatedCredentialSubject

`func NewPlatformServiceAccountFederatedCredentialSubject() *PlatformServiceAccountFederatedCredentialSubject`

NewPlatformServiceAccountFederatedCredentialSubject instantiates a new PlatformServiceAccountFederatedCredentialSubject object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewPlatformServiceAccountFederatedCredentialSubjectWithDefaults

`func NewPlatformServiceAccountFederatedCredentialSubjectWithDefaults() *PlatformServiceAccountFederatedCredentialSubject`

NewPlatformServiceAccountFederatedCredentialSubjectWithDefaults instantiates a new PlatformServiceAccountFederatedCredentialSubject object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetRepository

`func (o *PlatformServiceAccountFederatedCredentialSubject) GetRepository() string`

GetRepository returns the Repository field if non-nil, zero value otherwise.

### GetRepositoryOk

`func (o *PlatformServiceAccountFederatedCredentialSubject) GetRepositoryOk() (*string, bool)`

GetRepositoryOk returns a tuple with the Repository field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRepository

`func (o *PlatformServiceAccountFederatedCredentialSubject) SetRepository(v string)`

SetRepository sets Repository field to given value.

### HasRepository

`func (o *PlatformServiceAccountFederatedCredentialSubject) HasRepository() bool`

HasRepository returns a boolean if a field has been set.

### GetProjectPath

`func (o *PlatformServiceAccountFederatedCredentialSubject) GetProjectPath() string`

GetProjectPath returns the ProjectPath field if non-nil, zero value otherwise.

### GetProjectPathOk

`func (o *PlatformServiceAccountFederatedCredentialSubject) GetProjectPathOk() (*string, bool)`

GetProjectPathOk returns a tuple with the ProjectPath field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetProjectPath

`func (o *PlatformServiceAccountFederatedCredentialSubject) SetProjectPath(v string)`

SetProjectPath sets ProjectPath field to given value.

### HasProjectPath

`func (o *PlatformServiceAccountFederatedCredentialSubject) HasProjectPath() bool`

HasProjectPath returns a boolean if a field has been set.

### GetRef

`func (o *PlatformServiceAccountFederatedCredentialSubject) GetRef() string`

GetRef returns the Ref field if non-nil, zero value otherwise.

### GetRefOk

`func (o *PlatformServiceAccountFederatedCredentialSubject) GetRefOk() (*string, bool)`

GetRefOk returns a tuple with the Ref field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRef

`func (o *PlatformServiceAccountFederatedCredentialSubject) SetRef(v string)`

SetRef sets Ref field to given value.

### HasRef

`func (o *PlatformServiceAccountFederatedCredentialSubject) HasRef() bool`

HasRef returns a boolean if a field has been set.

### GetEnvironment

`func (o *PlatformServiceAccountFederatedCredentialSubject) GetEnvironment() string`

GetEnvironment returns the Environment field if non-nil, zero value otherwise.

### GetEnvironmentOk

`func (o *PlatformServiceAccountFederatedCredentialSubject) GetEnvironmentOk() (*string, bool)`

GetEnvironmentOk returns a tuple with the Environment field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetEnvironment

`func (o *PlatformServiceAccountFederatedCredentialSubject) SetEnvironment(v string)`

SetEnvironment sets Environment field to given value.

### HasEnvironment

`func (o *PlatformServiceAccountFederatedCredentialSubject) HasEnvironment() bool`

HasEnvironment returns a boolean if a field has been set.

### GetWorkflowRef

`func (o *PlatformServiceAccountFederatedCredentialSubject) GetWorkflowRef() string`

GetWorkflowRef returns the WorkflowRef field if non-nil, zero value otherwise.

### GetWorkflowRefOk

`func (o *PlatformServiceAccountFederatedCredentialSubject) GetWorkflowRefOk() (*string, bool)`

GetWorkflowRefOk returns a tuple with the WorkflowRef field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetWorkflowRef

`func (o *PlatformServiceAccountFederatedCredentialSubject) SetWorkflowRef(v string)`

SetWorkflowRef sets WorkflowRef field to given value.

### HasWorkflowRef

`func (o *PlatformServiceAccountFederatedCredentialSubject) HasWorkflowRef() bool`

HasWorkflowRef returns a boolean if a field has been set.

### GetRefProtected

`func (o *PlatformServiceAccountFederatedCredentialSubject) GetRefProtected() bool`

GetRefProtected returns the RefProtected field if non-nil, zero value otherwise.

### GetRefProtectedOk

`func (o *PlatformServiceAccountFederatedCredentialSubject) GetRefProtectedOk() (*bool, bool)`

GetRefProtectedOk returns a tuple with the RefProtected field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRefProtected

`func (o *PlatformServiceAccountFederatedCredentialSubject) SetRefProtected(v bool)`

SetRefProtected sets RefProtected field to given value.

### HasRefProtected

`func (o *PlatformServiceAccountFederatedCredentialSubject) HasRefProtected() bool`

HasRefProtected returns a boolean if a field has been set.

### GetEvents

`func (o *PlatformServiceAccountFederatedCredentialSubject) GetEvents() []string`

GetEvents returns the Events field if non-nil, zero value otherwise.

### GetEventsOk

`func (o *PlatformServiceAccountFederatedCredentialSubject) GetEventsOk() (*[]string, bool)`

GetEventsOk returns a tuple with the Events field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetEvents

`func (o *PlatformServiceAccountFederatedCredentialSubject) SetEvents(v []string)`

SetEvents sets Events field to given value.

### HasEvents

`func (o *PlatformServiceAccountFederatedCredentialSubject) HasEvents() bool`

HasEvents returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
