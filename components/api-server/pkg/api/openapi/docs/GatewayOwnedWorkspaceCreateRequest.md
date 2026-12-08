# GatewayOwnedWorkspaceCreateRequest

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Name** | **string** | Workspace name: a lowercase DNS-1123 label of at most 19 characters, never the reserved name default  |

## Methods

### NewGatewayOwnedWorkspaceCreateRequest

`func NewGatewayOwnedWorkspaceCreateRequest(name string, ) *GatewayOwnedWorkspaceCreateRequest`

NewGatewayOwnedWorkspaceCreateRequest instantiates a new GatewayOwnedWorkspaceCreateRequest object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewGatewayOwnedWorkspaceCreateRequestWithDefaults

`func NewGatewayOwnedWorkspaceCreateRequestWithDefaults() *GatewayOwnedWorkspaceCreateRequest`

NewGatewayOwnedWorkspaceCreateRequestWithDefaults instantiates a new GatewayOwnedWorkspaceCreateRequest object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetName

`func (o *GatewayOwnedWorkspaceCreateRequest) GetName() string`

GetName returns the Name field if non-nil, zero value otherwise.

### GetNameOk

`func (o *GatewayOwnedWorkspaceCreateRequest) GetNameOk() (*string, bool)`

GetNameOk returns a tuple with the Name field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetName

`func (o *GatewayOwnedWorkspaceCreateRequest) SetName(v string)`

SetName sets Name field to given value.



[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
