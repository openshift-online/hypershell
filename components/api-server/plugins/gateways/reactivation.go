package gateways

import (
	"bytes"
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/openshift-online/hypershell/components/api-server/pkg/gatewayhealth"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roles"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

// Gateway reactivation for a restore (gateway-backup-restore.spec.md GTW-BKP-11,
// gateway-deletion-finalization.spec.md GTW-DEL-12). The restore's destination
// controller calls GatewayRestoreService/ReactivateGateway with the API-owned
// items it read from the verified backup; the gatewayRestores plugin authorizes
// the call and hands the items here, so the gateway field policy, generation,
// and convergence tracking stay in this package.

// ReactivationInput carries the API-owned backup items a restore reactivates a
// gateway from. Each JSON document is what GatewayBackupService/
// GetGatewayBackupSnapshot returned when the backup ran: the gateway row, its
// RoleBindings, and its OpenShellGatewayServiceAccount rows, keyed by column.
type ReactivationInput struct {
	ClusterID           string
	RecordJSON          string
	RoleBindingsJSON    string
	ServiceAccountsJSON string
}

// ReactivatedRoleBinding is one RoleBinding the reactivation undeletes, or
// inserts under its original ID when its row is gone.
type ReactivatedRoleBinding struct {
	ID        string `json:"id"`
	RoleID    string `json:"role_id"`
	Scope     string `json:"scope"`
	UserID    string `json:"user_id"`
	GatewayID string `json:"gateway_id"`
}

// ReactivatedServiceAccount is one OpenShellGatewayServiceAccount row the
// reactivation undeletes in status restoring, or inserts under its original ID
// when its row is gone. It never carries a client secret.
type ReactivatedServiceAccount struct {
	ID               string    `json:"id"`
	GatewayID        string    `json:"gateway_id"`
	Name             string    `json:"name"`
	Description      *string   `json:"description"`
	CredentialType   string    `json:"credential_type"`
	Role             string    `json:"role"`
	CreatedByUserID  string    `json:"created_by_user_id"`
	KeycloakClientID string    `json:"keycloak_client_id"`
	Subject          string    `json:"subject"`
	ExpiresAt        time.Time `json:"expires_at"`
}

// reactivationRecord is the part of the backed-up gateway row a restore puts
// back: the user- and admin-writable desired state. id and namespace are never
// taken from it; the namespace is derived from the unchanged gateway ID
// (PLAT-DATA-03). jsonb columns are accepted as nested JSON or as JSON text.
type reactivationRecord struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	Placement        json.RawMessage `json:"placement"`
	TargetBundle     *string         `json:"target_bundle"`
	DedicatedRoute   *bool           `json:"dedicated_route"`
	CredentialDriver json.RawMessage `json:"credential_driver"`
	WorkspaceMode    *string         `json:"workspace_mode"`
	Oidc             json.RawMessage `json:"oidc"`
	Route            json.RawMessage `json:"route"`
	TlsMode          *string         `json:"tls_mode"`
	ServiceType      *string         `json:"service_type"`
	ExternalDns      *string         `json:"external_dns"`
}

// serviceAccountClientIDPrefix is the Keycloak client ID prefix of every
// service account of a gateway (see serviceAccounts Create). A restored row
// must keep it, so a restore cannot claim another gateway's client.
func serviceAccountClientIDPrefix(gatewayID string) string {
	return "hs-sa-" + gatewayID + "-"
}

// Reactivate makes the deleted gateway id live again on input.ClusterID, in the
// caller's transaction (GTW-BKP-11): it clears the deletion and its
// finalization, sets the desired state from the record item, resets observed
// status so provisioning reruns, advances generation, undeletes the backed-up
// RoleBindings and OpenShellGatewayServiceAccounts (the accounts in status
// restoring), opens a create convergence window, and emits a create event so
// the controller treats it as a new lifecycle that supersedes the delete
// tombstone (GTW-DEL-12). A gateway already live on input.ClusterID is returned
// unchanged, so a repeated call for the same restore is a no-op.
func (s *sqlGatewayService) Reactivate(ctx context.Context, id string, input ReactivationInput) (*Gateway, *errors.ServiceError) {
	if input.ClusterID == "" {
		return nil, errors.Validation("cluster_id is required to reactivate gateway %s", id)
	}
	lockOwnerID, err := s.lockFactory.NewAdvisoryLock(ctx, id, gatewaysLockType)
	if err != nil {
		return nil, errors.DatabaseAdvisoryLock(err)
	}
	defer s.lockFactory.Unlock(ctx, lockOwnerID)

	current, getErr := s.gatewayDao.GetUnscoped(ctx, id)
	if getErr != nil {
		return nil, services.HandleGetError("Gateway", "id", id, getErr)
	}
	if !current.DeletedAt.Valid {
		if current.ClusterId == input.ClusterID {
			return current, nil
		}
		return nil, errors.Conflict("gateway %s is live on another cluster", id)
	}
	if current.DeletionFinalizedAt == nil {
		return nil, errors.Conflict("deletion of gateway %s is not finalized", id)
	}

	record, svcErr := parseReactivationRecord(id, input.RecordJSON)
	if svcErr != nil {
		return nil, svcErr
	}
	bindings, svcErr := parseReactivatedRoleBindings(id, input.RoleBindingsJSON)
	if svcErr != nil {
		return nil, svcErr
	}
	accounts, svcErr := parseReactivatedServiceAccounts(id, input.ServiceAccountsJSON)
	if svcErr != nil {
		return nil, svcErr
	}

	next := *current
	next.DeletedAt = gorm.DeletedAt{}
	next.DeletionFinalizedAt = nil
	next.ClusterId = input.ClusterID
	if svcErr := applyReactivationRecord(&next, record); svcErr != nil {
		return nil, svcErr
	}
	// Observed status belongs to the deleted lifecycle: clear it so the
	// destination controller provisions from the beginning. The control-plane
	// derived workload fields (image, supervisor_image, server_dns_names) are
	// recomputed by the destination controller.
	pending := string(gatewayhealth.PhasePending)
	next.Phase = &pending
	next.Status = nil
	next.Image = nil
	next.SupervisorImage = nil
	next.ServerDnsNames = nil
	next.RouteAddress = nil
	next.ConsoleAddress = nil
	next.GatewayVersion = nil
	next.ActiveSandboxCount = nil
	next.ProvisioningConditions = nil
	next.DeployedBundle = nil
	next.Generation = current.Generation + 1
	next.CaptureTraceContext(ctx)

	if err := s.gatewayDao.Reactivate(ctx, &next, bindings, accounts); err != nil {
		db.MarkForRollback(ctx, err)
		if stderrors.Is(err, ErrRestoredBindingRefused) {
			return nil, errors.Validation("role_bindings_json may restore only gateway:owner, gateway:admin, and gateway:viewer bindings of this gateway")
		}
		return nil, errors.GeneralError("Unable to reactivate gateway %s: %s", id, err)
	}
	if s.convergence != nil {
		if err := s.convergence.onReactivate(ctx, id, current.CreatedAt, next.Generation); err != nil {
			db.MarkForRollback(ctx, err)
			return nil, errors.GeneralError("Unable to open the convergence window of gateway %s: %s", id, err)
		}
	}
	for _, binding := range bindings {
		if _, evErr := s.events.Create(ctx, &api.Event{Source: "RoleBindings", SourceID: binding.ID, EventType: api.CreateEventType}); evErr != nil {
			return nil, evErr
		}
	}
	if _, evErr := s.events.Create(ctx, &api.Event{Source: "Gateways", SourceID: id, EventType: api.CreateEventType}); evErr != nil {
		return nil, evErr
	}
	reactivated, getErr := s.gatewayDao.Get(ctx, id)
	if getErr != nil {
		return nil, services.HandleGetError("Gateway", "id", id, getErr)
	}
	return reactivated, nil
}

func parseReactivationRecord(gatewayID, raw string) (*reactivationRecord, *errors.ServiceError) {
	if strings.TrimSpace(raw) == "" {
		return nil, errors.Validation("record_json is required")
	}
	var record reactivationRecord
	if err := json.Unmarshal([]byte(raw), &record); err != nil {
		// The decoder error can quote the input; do not echo it.
		return nil, errors.Validation("record_json is not a gateway record")
	}
	if record.ID != "" && record.ID != gatewayID {
		return nil, errors.Validation("record_json describes gateway %s, not %s", record.ID, gatewayID)
	}
	return &record, nil
}

// applyReactivationRecord sets the desired-state fields of g from record.
func applyReactivationRecord(g *Gateway, record *reactivationRecord) *errors.ServiceError {
	if strings.TrimSpace(record.Name) != "" {
		g.Name = record.Name
	}
	var svcErr *errors.ServiceError
	if g.Placement, svcErr = jsonbField("placement", record.Placement); svcErr != nil {
		return svcErr
	}
	if g.CredentialDriver, svcErr = jsonbField("credential_driver", record.CredentialDriver); svcErr != nil {
		return svcErr
	}
	if g.Oidc, svcErr = jsonbField("oidc", record.Oidc); svcErr != nil {
		return svcErr
	}
	if g.Route, svcErr = jsonbField("route", record.Route); svcErr != nil {
		return svcErr
	}
	g.TargetBundle = record.TargetBundle
	g.DedicatedRoute = record.DedicatedRoute
	if record.WorkspaceMode != nil && *record.WorkspaceMode != "" {
		g.WorkspaceMode = record.WorkspaceMode
	}
	g.TlsMode = record.TlsMode
	g.ServiceType = record.ServiceType
	g.ExternalDns = record.ExternalDns
	return nil
}

// jsonbField converts a jsonb column value from the record into the stored JSON
// text. It accepts JSON null, a nested JSON document, or a JSON string holding
// the document's text; a string that is not JSON text is a JSON string value.
func jsonbField(name string, raw json.RawMessage) (*string, *errors.ServiceError) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	if !json.Valid(trimmed) {
		return nil, errors.Validation("record_json field %s is not valid JSON", name)
	}
	if trimmed[0] == '"' {
		var text string
		if err := json.Unmarshal(trimmed, &text); err != nil {
			return nil, errors.Validation("record_json field %s is not valid JSON", name)
		}
		if text == "" {
			return nil, nil
		}
		if json.Valid([]byte(text)) {
			return &text, nil
		}
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, trimmed); err != nil {
		return nil, errors.Validation("record_json field %s is not valid JSON", name)
	}
	value := compact.String()
	return &value, nil
}

func parseReactivatedRoleBindings(gatewayID, raw string) ([]ReactivatedRoleBinding, *errors.ServiceError) {
	var bindings []ReactivatedRoleBinding
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &bindings); err != nil {
			return nil, errors.Validation("role_bindings_json is not a list of role bindings")
		}
	}
	for i, b := range bindings {
		if b.ID == "" || b.RoleID == "" || b.UserID == "" {
			return nil, errors.Validation("role_bindings_json entry %d needs id, role_id, and user_id", i)
		}
		if b.GatewayID != gatewayID || b.Scope != "gateway" {
			return nil, errors.Validation("role binding %s is not a gateway binding of gateway %s", b.ID, gatewayID)
		}
	}
	return bindings, nil
}

func parseReactivatedServiceAccounts(gatewayID, raw string) ([]ReactivatedServiceAccount, *errors.ServiceError) {
	var accounts []ReactivatedServiceAccount
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &accounts); err != nil {
			return nil, errors.Validation("service_accounts_json is not a list of service accounts")
		}
	}
	for i, a := range accounts {
		if a.ID == "" || a.Name == "" || a.Role == "" || a.CreatedByUserID == "" || a.ExpiresAt.IsZero() {
			return nil, errors.Validation("service_accounts_json entry %d needs id, name, role, created_by_user_id, and expires_at", i)
		}
		if a.GatewayID != gatewayID {
			return nil, errors.Validation("service account %s does not belong to gateway %s", a.ID, gatewayID)
		}
		if a.KeycloakClientID != serviceAccountClientIDPrefix(gatewayID)+a.ID {
			return nil, errors.Validation("service account %s: keycloak_client_id must be %s%s", a.ID, serviceAccountClientIDPrefix(gatewayID), a.ID)
		}
		if a.CredentialType == "" {
			accounts[i].CredentialType = "client_secret"
		}
	}
	return accounts, nil
}

// reactivateGatewayRow, restoreRoleBinding, and restoreServiceAccount are the
// SQL of sqlGatewayDao.Reactivate, kept here with the rest of the restore path.
func reactivateGatewayRow(g2 *gorm.DB, gateway *Gateway) error {
	result := g2.Unscoped().Model(&Gateway{}).
		Where("id = ? AND deleted_at IS NOT NULL", gateway.ID).
		Updates(map[string]any{
			"deleted_at":              nil,
			"deletion_finalized_at":   nil,
			"cluster_id":              gateway.ClusterId,
			"name":                    gateway.Name,
			"placement":               gateway.Placement,
			"target_bundle":           gateway.TargetBundle,
			"dedicated_route":         gateway.DedicatedRoute,
			"credential_driver":       gateway.CredentialDriver,
			"workspace_mode":          gateway.WorkspaceMode,
			"oidc":                    gateway.Oidc,
			"route":                   gateway.Route,
			"tls_mode":                gateway.TlsMode,
			"service_type":            gateway.ServiceType,
			"external_dns":            gateway.ExternalDns,
			"phase":                   gateway.Phase,
			"status":                  nil,
			"image":                   nil,
			"supervisor_image":        nil,
			"server_dns_names":        nil,
			"route_address":           nil,
			"console_address":         nil,
			"gateway_version":         nil,
			"active_sandbox_count":    nil,
			"provisioning_conditions": nil,
			"deployed_bundle":         nil,
			"generation":              gateway.Generation,
			"traceparent":             gateway.Traceparent,
			"tracestate":              gateway.Tracestate,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("gateway %s is not deleted", gateway.ID)
	}
	return nil
}

// ErrRestoredBindingRefused is returned by the DAO's Reactivate when the
// role-bindings item names a role other than a gateway role, or a binding ID
// that belongs to another binding. Nothing has been written when it is returned
// before the gateway row; the caller rolls the transaction back in any case.
var ErrRestoredBindingRefused = stderrors.New("restored role binding refused")

// restorableGatewayRoles are the only roles a restore may bind: the
// gateway-scoped roles a gateway's RoleBindings carry (roleBindings
// validateScopeMatchesRole). A controller can never restore a platform or global
// role such as platform:admin through a reactivation (SEC-RBAC-38).
var restorableGatewayRoles = []string{roles.RoleGatewayOwner, roles.RoleGatewayAdmin, roles.RoleGatewayViewer}

// checkRestoredRoles resolves every binding's role_id against the roles table,
// in the reactivation's transaction, and refuses any role that is not a
// gateway role.
func checkRestoredRoles(g2 *gorm.DB, bindings []ReactivatedRoleBinding) error {
	for _, b := range bindings {
		var n int64
		if err := g2.Raw(`SELECT count(*) FROM roles WHERE id = ? AND deleted_at IS NULL AND name IN ?`,
			b.RoleID, restorableGatewayRoles).Scan(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			return ErrRestoredBindingRefused
		}
	}
	return nil
}

// restoreRoleBinding undeletes the gateway's binding b and returns the ID of
// the restored row. It prefers the row with b's ID, then another soft-deleted
// row of the gateway with the same role and user; only when neither exists does
// it insert b under its original ID. checkRestoredRoles has already refused any
// role that is not a gateway role.
func restoreRoleBinding(g2 *gorm.DB, gatewayID string, b ReactivatedRoleBinding) (string, error) {
	result := g2.Exec(`UPDATE role_bindings SET deleted_at = NULL, updated_at = now()
		WHERE id = ? AND gateway_id = ? AND scope = 'gateway' AND role_id = ? AND user_id = ?`,
		b.ID, gatewayID, b.RoleID, b.UserID)
	if result.Error != nil {
		return "", result.Error
	}
	if result.RowsAffected > 0 {
		return b.ID, nil
	}
	var existing int64
	if err := g2.Raw(`SELECT count(*) FROM role_bindings WHERE id = ?`, b.ID).Scan(&existing).Error; err != nil {
		return "", err
	}
	if existing > 0 {
		// The ID names a binding of another gateway, role, or user.
		return "", ErrRestoredBindingRefused
	}
	var deletedIDs []string
	if err := g2.Raw(`SELECT id FROM role_bindings
		WHERE gateway_id = ? AND scope = 'gateway' AND role_id = ? AND user_id = ? AND deleted_at IS NOT NULL
		ORDER BY deleted_at DESC LIMIT 1`, gatewayID, b.RoleID, b.UserID).Scan(&deletedIDs).Error; err != nil {
		return "", err
	}
	if len(deletedIDs) == 1 {
		if err := g2.Exec(`UPDATE role_bindings SET deleted_at = NULL, updated_at = now() WHERE id = ?`, deletedIDs[0]).Error; err != nil {
			return "", err
		}
		return deletedIDs[0], nil
	}
	if err := g2.Exec(`INSERT INTO role_bindings (id, created_at, updated_at, role_id, scope, user_id, gateway_id)
		VALUES (?, now(), now(), ?, 'gateway', ?, ?)`, b.ID, b.RoleID, b.UserID, gatewayID).Error; err != nil {
		return "", err
	}
	return b.ID, nil
}

func restoreServiceAccount(g2 *gorm.DB, gatewayID string, a ReactivatedServiceAccount) error {
	// restore_old_subject keeps the backed-up subject server-side: recreating
	// the client replaces subject, and the grant move must start from the
	// backed-up one (GTW-BKP-12).
	result := g2.Exec(`UPDATE open_shell_gateway_service_accounts
		SET deleted_at = NULL, status = 'restoring', keycloak_client_uuid = '', last_error = NULL,
			revoked_at = NULL, subject = ?, restore_old_subject = ?, updated_at = now()
		WHERE id = ? AND gateway_id = ?`, a.Subject, a.Subject, a.ID, gatewayID)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected > 0 {
		return nil
	}
	var existing int64
	if err := g2.Raw(`SELECT count(*) FROM open_shell_gateway_service_accounts WHERE id = ?`, a.ID).Scan(&existing).Error; err != nil {
		return err
	}
	if existing > 0 {
		return fmt.Errorf("service account %s belongs to another gateway", a.ID)
	}
	return g2.Exec(`INSERT INTO open_shell_gateway_service_accounts
		(id, created_at, updated_at, gateway_id, name, description, credential_type, role, status,
		 created_by_user_id, keycloak_client_id, keycloak_client_uuid, subject, restore_old_subject, expires_at)
		VALUES (?, now(), now(), ?, ?, ?, ?, ?, 'restoring', ?, ?, '', ?, ?, ?)`,
		a.ID, gatewayID, a.Name, a.Description, a.CredentialType, a.Role,
		a.CreatedByUserID, a.KeycloakClientID, a.Subject, a.Subject, a.ExpiresAt).Error
}
