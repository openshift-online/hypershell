# PlatformServiceAccountOwner

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**UserId** | **string** |  |
**Username** | **string** |  |
**Name** | **NullableString** | The display name of the owner&#39;s user record; null when it has none |
**Email** | **NullableString** | The email of the owner&#39;s user record; null when it has none |
**CreatedAt** | **time.Time** | When the user became an owner |

## Methods

### NewPlatformServiceAccountOwner

`func NewPlatformServiceAccountOwner(userId string, username string, name NullableString, email NullableString, createdAt time.Time, ) *PlatformServiceAccountOwner`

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


### GetUsername

`func (o *PlatformServiceAccountOwner) GetUsername() string`

GetUsername returns the Username field if non-nil, zero value otherwise.

### GetUsernameOk

`func (o *PlatformServiceAccountOwner) GetUsernameOk() (*string, bool)`

GetUsernameOk returns a tuple with the Username field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetUsername

`func (o *PlatformServiceAccountOwner) SetUsername(v string)`

SetUsername sets Username field to given value.


### GetName

`func (o *PlatformServiceAccountOwner) GetName() string`

GetName returns the Name field if non-nil, zero value otherwise.

### GetNameOk

`func (o *PlatformServiceAccountOwner) GetNameOk() (*string, bool)`

GetNameOk returns a tuple with the Name field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetName

`func (o *PlatformServiceAccountOwner) SetName(v string)`

SetName sets Name field to given value.


### SetNameNil

`func (o *PlatformServiceAccountOwner) SetNameNil(b bool)`

 SetNameNil sets the value for Name to be an explicit nil

### UnsetName
`func (o *PlatformServiceAccountOwner) UnsetName()`

UnsetName ensures that no value is present for Name, not even an explicit nil
### GetEmail

`func (o *PlatformServiceAccountOwner) GetEmail() string`

GetEmail returns the Email field if non-nil, zero value otherwise.

### GetEmailOk

`func (o *PlatformServiceAccountOwner) GetEmailOk() (*string, bool)`

GetEmailOk returns a tuple with the Email field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetEmail

`func (o *PlatformServiceAccountOwner) SetEmail(v string)`

SetEmail sets Email field to given value.


### SetEmailNil

`func (o *PlatformServiceAccountOwner) SetEmailNil(b bool)`

 SetEmailNil sets the value for Email to be an explicit nil

### UnsetEmail
`func (o *PlatformServiceAccountOwner) UnsetEmail()`

UnsetEmail ensures that no value is present for Email, not even an explicit nil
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
