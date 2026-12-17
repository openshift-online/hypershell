# RepositoryPullRequest

## Properties

Name | Type | Description | Notes
------------ | ------------- | ------------- | -------------
**Number** | Pointer to **int64** |  | [optional]
**Title** | Pointer to **string** | Title of the pull request as the forge reports it. Untrusted plain text from the forge; clients show it as text, never as HTML, Markdown, or other markup. | [optional] [readonly]
**Author** | Pointer to **string** | Forge login of the pull request author. Untrusted plain text from the forge; clients show it as text, never as HTML, Markdown, or other markup. | [optional] [readonly]
**Url** | Pointer to **string** | https://github.com/&lt;forge_full_name&gt;/pull/&lt;number&gt;, built by the API server. Clients take the link only from this field. | [optional]

## Methods

### NewRepositoryPullRequest

`func NewRepositoryPullRequest() *RepositoryPullRequest`

NewRepositoryPullRequest instantiates a new RepositoryPullRequest object
This constructor will assign default values to properties that have it defined,
and makes sure properties required by API are set, but the set of arguments
will change when the set of required properties is changed

### NewRepositoryPullRequestWithDefaults

`func NewRepositoryPullRequestWithDefaults() *RepositoryPullRequest`

NewRepositoryPullRequestWithDefaults instantiates a new RepositoryPullRequest object
This constructor will only assign default values to properties that have it defined,
but it doesn't guarantee that properties required by API are set

### GetNumber

`func (o *RepositoryPullRequest) GetNumber() int64`

GetNumber returns the Number field if non-nil, zero value otherwise.

### GetNumberOk

`func (o *RepositoryPullRequest) GetNumberOk() (*int64, bool)`

GetNumberOk returns a tuple with the Number field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetNumber

`func (o *RepositoryPullRequest) SetNumber(v int64)`

SetNumber sets Number field to given value.

### HasNumber

`func (o *RepositoryPullRequest) HasNumber() bool`

HasNumber returns a boolean if a field has been set.

### GetTitle

`func (o *RepositoryPullRequest) GetTitle() string`

GetTitle returns the Title field if non-nil, zero value otherwise.

### GetTitleOk

`func (o *RepositoryPullRequest) GetTitleOk() (*string, bool)`

GetTitleOk returns a tuple with the Title field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetTitle

`func (o *RepositoryPullRequest) SetTitle(v string)`

SetTitle sets Title field to given value.

### HasTitle

`func (o *RepositoryPullRequest) HasTitle() bool`

HasTitle returns a boolean if a field has been set.

### GetAuthor

`func (o *RepositoryPullRequest) GetAuthor() string`

GetAuthor returns the Author field if non-nil, zero value otherwise.

### GetAuthorOk

`func (o *RepositoryPullRequest) GetAuthorOk() (*string, bool)`

GetAuthorOk returns a tuple with the Author field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetAuthor

`func (o *RepositoryPullRequest) SetAuthor(v string)`

SetAuthor sets Author field to given value.

### HasAuthor

`func (o *RepositoryPullRequest) HasAuthor() bool`

HasAuthor returns a boolean if a field has been set.

### GetUrl

`func (o *RepositoryPullRequest) GetUrl() string`

GetUrl returns the Url field if non-nil, zero value otherwise.

### GetUrlOk

`func (o *RepositoryPullRequest) GetUrlOk() (*string, bool)`

GetUrlOk returns a tuple with the Url field if it's non-nil, zero value otherwise
and a boolean to check if the value has been set.

### SetUrl

`func (o *RepositoryPullRequest) SetUrl(v string)`

SetUrl sets Url field to given value.

### HasUrl

`func (o *RepositoryPullRequest) HasUrl() bool`

HasUrl returns a boolean if a field has been set.


[[Back to Model list]](../README.md#documentation-for-models) [[Back to API list]](../README.md#documentation-for-api-endpoints) [[Back to README]](../README.md)
