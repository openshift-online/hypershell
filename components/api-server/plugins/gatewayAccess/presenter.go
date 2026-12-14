package gatewayAccess

import (
	"time"

	"github.com/openshift-online/hypershell/components/api-server/plugins/defaultWorkspaceBootstrap"
)

type grantItemResponse struct {
	RoleBindingID string    `json:"role_binding_id"`
	UserID        string    `json:"user_id"`
	Username      string    `json:"username"`
	Name          *string   `json:"name,omitempty"`
	Email         *string   `json:"email,omitempty"`
	Role          string    `json:"role"`
	GrantedAt     time.Time `json:"granted_at"`
	Workspaces    []string  `json:"workspaces"`
	// ServiceAccountID marks a grant of a PlatformServiceAccount (PLAT-PSA-09).
	ServiceAccountID *string `json:"service_account_id,omitempty"`
	// ClientID is the account's client ID; absent for people (GTW-ACC-03).
	ClientID *string `json:"client_id,omitempty"`
	// CanViewServiceAccount tells whether the caller may read the account;
	// absent for people (GTW-ACC-03).
	CanViewServiceAccount *bool `json:"can_view_service_account,omitempty"`
	// DefaultWorkspace is the default-workspace membership state of a
	// user-tier grant; absent when none is tracked (GTW-ACC-19).
	DefaultWorkspace *DefaultWorkspaceState `json:"default_workspace,omitempty"`
}

type capabilitiesResponse struct {
	CallerRole      string `json:"caller_role,omitempty"`
	CanManageAccess bool   `json:"can_manage_access"`
	CanManageOwners bool   `json:"can_manage_owners"`
}

type listResponse struct {
	Page                int                         `json:"page"`
	Size                int                         `json:"size"`
	Total               int64                       `json:"total"`
	Workspaces          []string                    `json:"workspaces"`
	WorkspaceVisibility workspaceVisibilityResponse `json:"workspace_visibility"`
	Capabilities        capabilitiesResponse        `json:"capabilities"`
	Items               []grantItemResponse         `json:"items"`
}

type workspaceVisibilityResponse struct {
	Status  string `json:"status"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

func presentWorkspaceVisibility(visibility defaultWorkspaceBootstrap.VisibilityStatus) workspaceVisibilityResponse {
	return workspaceVisibilityResponse{Status: visibility.Status, Code: visibility.Code, Message: visibility.Message}
}

type directoryCandidateResponse struct {
	Username string `json:"username"`
	Name     string `json:"name,omitempty"`
	Email    string `json:"email,omitempty"`
	Subject  string `json:"subject,omitempty"`
}

type directoryResponse struct {
	Items []directoryCandidateResponse `json:"items"`
}

// serviceAccountLookupResponse is the PlatformServiceAccount found by client
// ID (GTW-ACC-16). It carries exactly these fields.
type serviceAccountLookupResponse struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	HasAccess bool   `json:"has_access"`
	Role      string `json:"role,omitempty"`
}

// The response types share field names, types, and order with their domain
// counterparts; a direct conversion keeps the JSON tags while avoiding a
// field-by-field copy. A later divergence turns into a compile error here.
func presentGrant(item GrantItem) grantItemResponse {
	return grantItemResponse(item)
}

func presentCapabilities(c Capabilities) capabilitiesResponse {
	return capabilitiesResponse(c)
}

func presentCandidate(c DirectoryCandidate) directoryCandidateResponse {
	return directoryCandidateResponse(c)
}

func presentServiceAccountLookup(l ServiceAccountLookup) serviceAccountLookupResponse {
	return serviceAccountLookupResponse(l)
}
