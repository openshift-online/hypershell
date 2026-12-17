package platformServiceAccounts

import (
	"time"

	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
	"github.com/openshift-online/hypershell/components/api-server/pkg/directory"
)

type itemResponse struct {
	ID                string     `json:"id"`
	Name              string     `json:"name"`
	Description       *string    `json:"description"`
	CostCenter        *string    `json:"cost_center"`
	Status            string     `json:"status"`
	UserID            *string    `json:"user_id"`
	CreatedByUserID   *string    `json:"created_by_user_id"`
	ClientID          string     `json:"client_id"`
	Subject           string     `json:"subject"`
	SecretGeneratedAt *time.Time `json:"secret_generated_at"`
	DisabledAt        *time.Time `json:"disabled_at"`
	LastError         *string    `json:"last_error"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	// FederatedCredentials is always present: the credentials of an imported
	// account ordered by name, and empty for a REST-created account
	// (PLAT-PSA-24).
	FederatedCredentials []federatedCredentialResponse `json:"federated_credentials"`
	RepositoryID         *string                       `json:"repository_id"`
	RepositoryURL        *string                       `json:"repository_url"`
	// SourceCommitSha is the read-only import source commit (PLAT-DATA-11); null
	// for a REST-created account.
	SourceCommitSha *string `json:"source_commit_sha"`
	// SourcePath is the read-only repository file that declared the account at
	// SourceCommitSha (PLAT-DATA-11, "Source path"); null for a REST-created
	// account.
	SourcePath *string `json:"source_path"`
	// Conditions is always present: the observed state the control plane
	// reports for an imported account, and empty for a REST-created account
	// (PLAT-PSA-29).
	Conditions []Condition `json:"conditions"`
	// Owners is present on list items and on the single-account response
	// (PLAT-PSA-20) and omitted from the other responses.
	Owners *[]ownerResponse `json:"owners,omitempty"`
}

// secretResponse is returned only by a successful create or secret
// regeneration. No other response carries a client secret (PLAT-PSA-03).
type secretResponse struct {
	itemResponse
	Credential Credential `json:"credential"`
}

// getResponse is the single-account response. An imported account has no
// client credentials, so its response has no connection object
// (PLAT-PSA-24).
type getResponse struct {
	itemResponse
	Connection *Connection `json:"connection,omitempty"`
}

// federatedCredentialResponse is one federated credential (PLAT-PSA-24). It
// carries no CI token and no secret.
type federatedCredentialResponse struct {
	Name     string                   `json:"name"`
	Provider string                   `json:"provider"`
	Subject  federatedSubjectResponse `json:"subject"`
}

// federatedSubjectResponse has only the claim matcher keys that are set.
type federatedSubjectResponse struct {
	Repository   *string `json:"repository,omitempty"`
	ProjectPath  *string `json:"project_path,omitempty"`
	Ref          *string `json:"ref,omitempty"`
	Environment  *string `json:"environment,omitempty"`
	WorkflowRef  *string `json:"workflow_ref,omitempty"`
	RefProtected *bool   `json:"ref_protected,omitempty"`
	// Events is the GitHub event allowlist, sorted; absent when not set.
	Events *[]string `json:"events,omitempty"`
}

type listResponse struct {
	Page  int            `json:"page"`
	Size  int            `json:"size"`
	Total int64          `json:"total"`
	Items []itemResponse `json:"items"`
}

// gatewayResponse is one gateway of an account (PLAT-PSA-19).
type gatewayResponse struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Role      string `json:"role"`
	SoleOwner bool   `json:"sole_owner"`
}

type gatewayListResponse struct {
	Page        int               `json:"page"`
	Size        int               `json:"size"`
	Total       int64             `json:"total"`
	HiddenCount int64             `json:"hidden_count"`
	Items       []gatewayResponse `json:"items"`
}

// ownerResponse is the owner object (PLAT-PSA-20). name and email are always
// present and are null when the user record has none.
type ownerResponse struct {
	UserID    string    `json:"user_id"`
	Username  string    `json:"username"`
	Name      *string   `json:"name"`
	Email     *string   `json:"email"`
	CreatedAt time.Time `json:"created_at"`
}

type ownerListResponse struct {
	Items []ownerResponse `json:"items"`
}

// directoryCandidateResponse has the shape of a gateway directory candidate
// (GTW-ACC-09): absent fields are omitted.
type directoryCandidateResponse struct {
	Username string `json:"username"`
	Name     string `json:"name,omitempty"`
	Email    string `json:"email,omitempty"`
	Subject  string `json:"subject,omitempty"`
}

type directoryResponse struct {
	Items []directoryCandidateResponse `json:"items"`
}

func presentItem(account *PlatformServiceAccount) itemResponse {
	return itemResponse{
		ID: account.ID, Name: account.Name, Description: account.Description, CostCenter: account.CostCenter,
		Status: account.Status, UserID: account.UserID, CreatedByUserID: account.CreatedByUserID,
		ClientID: account.KeycloakClientID, Subject: account.Subject,
		SecretGeneratedAt: account.SecretGeneratedAt, DisabledAt: account.DisabledAt, LastError: account.LastError,
		CreatedAt: account.CreatedAt, UpdatedAt: account.UpdatedAt,
		FederatedCredentials: presentFederatedCredentials(account.FederatedCredentials),
		RepositoryID:         account.RepositoryID, RepositoryURL: account.RepositoryURL,
		SourceCommitSha: account.SourceCommitSha,
		SourcePath:      account.SourcePath,
		Conditions:      presentConditions(account.Conditions),
	}
}

// presentConditions returns the conditions list, never nil, so a
// REST-created account has an empty array (PLAT-PSA-29).
func presentConditions(conditions Conditions) []Condition {
	out := make([]Condition, 0, len(conditions))
	return append(out, conditions...)
}

// presentFederatedCredentials keeps the order the reader loaded (by name) and
// never returns more than the credential maximum (STD-API-01).
func presentFederatedCredentials(credentials []FederatedCredential) []federatedCredentialResponse {
	if len(credentials) > maxFederatedCredentials {
		credentials = credentials[:maxFederatedCredentials]
	}
	result := make([]federatedCredentialResponse, 0, len(credentials))
	for i := range credentials {
		c := &credentials[i]
		result = append(result, federatedCredentialResponse{
			Name: c.Name, Provider: c.ProviderName,
			Subject: federatedSubjectResponse{
				Repository: nonEmpty(c.SubjectRepository), ProjectPath: nonEmpty(c.SubjectProjectPath),
				Ref: nonEmpty(c.SubjectRef), Environment: nonEmpty(c.SubjectEnvironment),
				WorkflowRef: nonEmpty(c.SubjectWorkflowRef), RefProtected: c.SubjectRefProtected,
				Events: cisubject.NormalizeEventsPtr(c.SubjectEvents),
			},
		})
	}
	return result
}

func nonEmpty(value *string) *string {
	if value == nil || *value == "" {
		return nil
	}
	return value
}

// presentGet is the single-account response: owners, federated credentials,
// and the connection object of a REST-created account.
func presentGet(account *PlatformServiceAccount, connection Connection) getResponse {
	response := getResponse{itemResponse: presentItemWithOwners(account)}
	if !account.IsImported() {
		response.Connection = &connection
	}
	return response
}

// presentItemWithOwners is presentItem plus the owners array of list items
// and the single-account response (PLAT-PSA-20). The array never holds more
// than MaxOwners owners, the bound STD-API-01 requires; the service already
// loads at most that many.
func presentItemWithOwners(account *PlatformServiceAccount) itemResponse {
	item := presentItem(account)
	shown := account.Owners
	if len(shown) > MaxOwners {
		shown = shown[:MaxOwners]
	}
	owners := make([]ownerResponse, 0, len(shown))
	for i := range shown {
		owners = append(owners, presentOwner(&shown[i]))
	}
	item.Owners = &owners
	return item
}

func presentOwner(owner *Owner) ownerResponse {
	return ownerResponse{UserID: owner.UserID, Username: owner.Username, Name: owner.Name, Email: owner.Email, CreatedAt: owner.CreatedAt}
}

func presentCandidate(user directory.User) directoryCandidateResponse {
	return directoryCandidateResponse(user)
}

func presentGateway(gateway *AccountGateway) gatewayResponse {
	return gatewayResponse{ID: gateway.ID, Name: gateway.Name, Role: gateway.Role, SoleOwner: gateway.SoleOwner}
}
