package platformServiceAccounts

import "time"

type itemResponse struct {
	ID                string     `json:"id"`
	Name              string     `json:"name"`
	Description       *string    `json:"description"`
	CostCenter        *string    `json:"cost_center"`
	Status            string     `json:"status"`
	UserID            *string    `json:"user_id"`
	CreatedByUserID   string     `json:"created_by_user_id"`
	ClientID          string     `json:"client_id"`
	Subject           string     `json:"subject"`
	SecretGeneratedAt *time.Time `json:"secret_generated_at"`
	DisabledAt        *time.Time `json:"disabled_at"`
	LastError         *string    `json:"last_error"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

// secretResponse is returned only by a successful create or secret
// regeneration. No other response carries a client secret (PLAT-PSA-03).
type secretResponse struct {
	itemResponse
	Credential Credential `json:"credential"`
}

type getResponse struct {
	itemResponse
	Connection Connection `json:"connection"`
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

type ownerResponse struct {
	UserID    string    `json:"user_id"`
	CreatedAt time.Time `json:"created_at"`
}

type ownerListResponse struct {
	Items []ownerResponse `json:"items"`
}

func presentItem(account *PlatformServiceAccount) itemResponse {
	return itemResponse{
		ID: account.ID, Name: account.Name, Description: account.Description, CostCenter: account.CostCenter,
		Status: account.Status, UserID: account.UserID, CreatedByUserID: account.CreatedByUserID,
		ClientID: account.KeycloakClientID, Subject: account.Subject,
		SecretGeneratedAt: account.SecretGeneratedAt, DisabledAt: account.DisabledAt, LastError: account.LastError,
		CreatedAt: account.CreatedAt, UpdatedAt: account.UpdatedAt,
	}
}

func presentOwner(owner *PlatformServiceAccountOwner) ownerResponse {
	return ownerResponse{UserID: owner.UserID, CreatedAt: owner.CreatedAt}
}

func presentGateway(gateway *AccountGateway) gatewayResponse {
	return gatewayResponse{ID: gateway.ID, Name: gateway.Name, Role: gateway.Role, SoleOwner: gateway.SoleOwner}
}
