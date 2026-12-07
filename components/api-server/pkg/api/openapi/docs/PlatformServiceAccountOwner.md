# PlatformServiceAccountOwner

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**UserId** | **string** |  |
**CreatedAt** | **time.Time** |  |

## Methods

### NewPlatformServiceAccountOwner

`func NewPlatformServiceAccountOwner(userId string, createdAt time.Time, ) *PlatformServiceAccountOwner`

NewPlatformServiceAccountOwner instantiates a new PlatformServiceAccountOwner object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewPlatformServiceAccountOwnerWithDefaults

`func NewPlatformServiceAccountOwnerWithDefaults() *PlatformServiceAccountOwner`

NewPlatformServiceAccountOwnerWithDefaults instantiates a new PlatformServiceAccountOwner object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetUserId

`func (o *PlatformServiceAccountOwner) GetUserId() string`

GetUserId returns the UserId field if non-nil, zero value otherwise.

### GetUserIdOk

`func (o *PlatformServiceAccountOwner) GetUserIdOk() (*string, bool)`

GetUserIdOk returns a tuple with the UserId field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetUserId

`func (o *PlatformServiceAccountOwner) SetUserId(v string)`

SetUserId sets UserId field to given value.


### GetCreatedAt

`func (o *PlatformServiceAccountOwner) GetCreatedAt() time.Time`

GetCreatedAt returns the CreatedAt field if non-nil, zero value otherwise.

### GetCreatedAtOk

`func (o *PlatformServiceAccountOwner) GetCreatedAtOk() (*time.Time, bool)`

GetCreatedAtOk returns a tuple with the CreatedAt field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetCreatedAt

`func (o *PlatformServiceAccountOwner) SetCreatedAt(v time.Time)`

SetCreatedAt sets CreatedAt field to given value.



[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
