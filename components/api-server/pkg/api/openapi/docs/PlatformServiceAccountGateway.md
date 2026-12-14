# PlatformServiceAccountGateway

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Id** | **string** |  |
**Name** | **string** |  |
**Role** | **string** | The account&#39;s highest role on the gateway, in the gateway access list vocabulary |
**SoleOwner** | **bool** | True when the account is the only owner of the gateway |

## Methods

### NewPlatformServiceAccountGateway

`func NewPlatformServiceAccountGateway(id string, name string, role string, soleOwner bool, ) *PlatformServiceAccountGateway`

NewPlatformServiceAccountGateway instantiates a new PlatformServiceAccountGateway object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewPlatformServiceAccountGatewayWithDefaults

`func NewPlatformServiceAccountGatewayWithDefaults() *PlatformServiceAccountGateway`

NewPlatformServiceAccountGatewayWithDefaults instantiates a new PlatformServiceAccountGateway object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetId

`func (o *PlatformServiceAccountGateway) GetId() string`

GetId returns the Id field if non-nil, zero value otherwise.

### GetIdOk

`func (o *PlatformServiceAccountGateway) GetIdOk() (*string, bool)`

GetIdOk returns a tuple with the Id field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetId

`func (o *PlatformServiceAccountGateway) SetId(v string)`

SetId sets Id field to given value.


### GetName

`func (o *PlatformServiceAccountGateway) GetName() string`

GetName returns the Name field if non-nil, zero value otherwise.

### GetNameOk

`func (o *PlatformServiceAccountGateway) GetNameOk() (*string, bool)`

GetNameOk returns a tuple with the Name field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetName

`func (o *PlatformServiceAccountGateway) SetName(v string)`

SetName sets Name field to given value.


### GetRole

`func (o *PlatformServiceAccountGateway) GetRole() string`

GetRole returns the Role field if non-nil, zero value otherwise.

### GetRoleOk

`func (o *PlatformServiceAccountGateway) GetRoleOk() (*string, bool)`

GetRoleOk returns a tuple with the Role field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetRole

`func (o *PlatformServiceAccountGateway) SetRole(v string)`

SetRole sets Role field to given value.


### GetSoleOwner

`func (o *PlatformServiceAccountGateway) GetSoleOwner() bool`

GetSoleOwner returns the SoleOwner field if non-nil, zero value otherwise.

### GetSoleOwnerOk

`func (o *PlatformServiceAccountGateway) GetSoleOwnerOk() (*bool, bool)`

GetSoleOwnerOk returns a tuple with the SoleOwner field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSoleOwner

`func (o *PlatformServiceAccountGateway) SetSoleOwner(v bool)`

SetSoleOwner sets SoleOwner field to given value.



[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
