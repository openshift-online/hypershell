# PlatformServiceAccountList

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Page** | **int32** |  |
**Size** | **int32** |  |
**Total** | **int64** |  |
**Items** | [**[]PlatformServiceAccount**](PlatformServiceAccount.md) |  |

## Methods

### NewPlatformServiceAccountList

`func NewPlatformServiceAccountList(page int32, size int32, total int64, items []PlatformServiceAccount, ) *PlatformServiceAccountList`

NewPlatformServiceAccountList instantiates a new PlatformServiceAccountList object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewPlatformServiceAccountListWithDefaults

`func NewPlatformServiceAccountListWithDefaults() *PlatformServiceAccountList`

NewPlatformServiceAccountListWithDefaults instantiates a new PlatformServiceAccountList object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetPage

`func (o *PlatformServiceAccountList) GetPage() int32`

GetPage returns the Page field if non-nil, zero value otherwise.

### GetPageOk

`func (o *PlatformServiceAccountList) GetPageOk() (*int32, bool)`

GetPageOk returns a tuple with the Page field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetPage

`func (o *PlatformServiceAccountList) SetPage(v int32)`

SetPage sets Page field to given value.


### GetSize

`func (o *PlatformServiceAccountList) GetSize() int32`

GetSize returns the Size field if non-nil, zero value otherwise.

### GetSizeOk

`func (o *PlatformServiceAccountList) GetSizeOk() (*int32, bool)`

GetSizeOk returns a tuple with the Size field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSize

`func (o *PlatformServiceAccountList) SetSize(v int32)`

SetSize sets Size field to given value.


### GetTotal

`func (o *PlatformServiceAccountList) GetTotal() int64`

GetTotal returns the Total field if non-nil, zero value otherwise.

### GetTotalOk

`func (o *PlatformServiceAccountList) GetTotalOk() (*int64, bool)`

GetTotalOk returns a tuple with the Total field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetTotal

`func (o *PlatformServiceAccountList) SetTotal(v int64)`

SetTotal sets Total field to given value.


### GetItems

`func (o *PlatformServiceAccountList) GetItems() []PlatformServiceAccount`

GetItems returns the Items field if non-nil, zero value otherwise.

### GetItemsOk

`func (o *PlatformServiceAccountList) GetItemsOk() (*[]PlatformServiceAccount, bool)`

GetItemsOk returns a tuple with the Items field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetItems

`func (o *PlatformServiceAccountList) SetItems(v []PlatformServiceAccount)`

SetItems sets Items field to given value.



[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
