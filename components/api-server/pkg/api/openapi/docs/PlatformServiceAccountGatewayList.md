# PlatformServiceAccountGatewayList

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Page** | **int32** |  |
**Size** | **int32** |  |
**Total** | **int64** | Number of visible gateways that match the filter |
**HiddenCount** | **int64** | Number of gateways that match the filter and that the caller cannot access |
**Items** | [**[]PlatformServiceAccountGateway**](PlatformServiceAccountGateway.md) |  |

## Methods

### NewPlatformServiceAccountGatewayList

`func NewPlatformServiceAccountGatewayList(page int32, size int32, total int64, hiddenCount int64, items []PlatformServiceAccountGateway, ) *PlatformServiceAccountGatewayList`

NewPlatformServiceAccountGatewayList instantiates a new PlatformServiceAccountGatewayList object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewPlatformServiceAccountGatewayListWithDefaults

`func NewPlatformServiceAccountGatewayListWithDefaults() *PlatformServiceAccountGatewayList`

NewPlatformServiceAccountGatewayListWithDefaults instantiates a new PlatformServiceAccountGatewayList object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetPage

`func (o *PlatformServiceAccountGatewayList) GetPage() int32`

GetPage returns the Page field if non-nil, zero value otherwise.

### GetPageOk

`func (o *PlatformServiceAccountGatewayList) GetPageOk() (*int32, bool)`

GetPageOk returns a tuple with the Page field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetPage

`func (o *PlatformServiceAccountGatewayList) SetPage(v int32)`

SetPage sets Page field to given value.


### GetSize

`func (o *PlatformServiceAccountGatewayList) GetSize() int32`

GetSize returns the Size field if non-nil, zero value otherwise.

### GetSizeOk

`func (o *PlatformServiceAccountGatewayList) GetSizeOk() (*int32, bool)`

GetSizeOk returns a tuple with the Size field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetSize

`func (o *PlatformServiceAccountGatewayList) SetSize(v int32)`

SetSize sets Size field to given value.


### GetTotal

`func (o *PlatformServiceAccountGatewayList) GetTotal() int64`

GetTotal returns the Total field if non-nil, zero value otherwise.

### GetTotalOk

`func (o *PlatformServiceAccountGatewayList) GetTotalOk() (*int64, bool)`

GetTotalOk returns a tuple with the Total field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetTotal

`func (o *PlatformServiceAccountGatewayList) SetTotal(v int64)`

SetTotal sets Total field to given value.


### GetHiddenCount

`func (o *PlatformServiceAccountGatewayList) GetHiddenCount() int64`

GetHiddenCount returns the HiddenCount field if non-nil, zero value otherwise.

### GetHiddenCountOk

`func (o *PlatformServiceAccountGatewayList) GetHiddenCountOk() (*int64, bool)`

GetHiddenCountOk returns a tuple with the HiddenCount field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetHiddenCount

`func (o *PlatformServiceAccountGatewayList) SetHiddenCount(v int64)`

SetHiddenCount sets HiddenCount field to given value.


### GetItems

`func (o *PlatformServiceAccountGatewayList) GetItems() []PlatformServiceAccountGateway`

GetItems returns the Items field if non-nil, zero value otherwise.

### GetItemsOk

`func (o *PlatformServiceAccountGatewayList) GetItemsOk() (*[]PlatformServiceAccountGateway, bool)`

GetItemsOk returns a tuple with the Items field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetItems

`func (o *PlatformServiceAccountGatewayList) SetItems(v []PlatformServiceAccountGateway)`

SetItems sets Items field to given value.



[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
