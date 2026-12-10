package platformServiceAccounts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"
)

// identityService feeds the identity reconciler of imported accounts in the
// control plane (PLAT-PSA-29). It reads only imported accounts and writes
// only their conditions, keycloak_client_uuid, and subject.
type identityService struct {
	svc *service
	dao *sqlDao
}

func newIdentityService(svc Service) (*identityService, error) {
	concrete, ok := svc.(*service)
	if !ok || concrete == nil {
		return nil, errors.New("platform service-account service is not available")
	}
	dao, ok := concrete.dao.(*sqlDao)
	if !ok || dao == nil {
		return nil, errors.New("platform service-account store is not SQL backed")
	}
	return &identityService{svc: concrete, dao: dao}, nil
}

// importedOnly limits a query to imported accounts (PLAT-PSA-23).
func importedOnly(query *gorm.DB) *gorm.DB {
	return query.Where("repository_id IS NOT NULL AND repository_id <> ''")
}

// List returns one page of the imported accounts that are not deleted,
// ordered by created_at and ID, and their total.
func (s *identityService) List(ctx context.Context, page, size int) ([]PlatformServiceAccount, int64, error) {
	query := importedOnly(s.dao.session(ctx).Model(&PlatformServiceAccount{}))
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count imported platform service accounts: %w", err)
	}
	var accounts []PlatformServiceAccount
	if err := query.Order("created_at ASC").Order("id ASC").Offset((page - 1) * size).Limit(size).Find(&accounts).Error; err != nil {
		return nil, 0, fmt.Errorf("list imported platform service accounts: %w", err)
	}
	return accounts, total, nil
}

// Get returns the imported account that is not deleted, or nil when there is
// none with this ID.
func (s *identityService) Get(ctx context.Context, id string) (*PlatformServiceAccount, error) {
	return s.find(importedOnly(s.dao.session(ctx)), id)
}

// GetUnscoped returns the imported account including a deleted one, so a
// delete event carries the account as it was before the delete
// (STD-RCON-07). It returns nil when there is none with this ID.
func (s *identityService) GetUnscoped(ctx context.Context, id string) (*PlatformServiceAccount, error) {
	return s.find(importedOnly(s.dao.session(ctx).Unscoped()), id)
}

func (s *identityService) find(query *gorm.DB, id string) (*PlatformServiceAccount, error) {
	var account PlatformServiceAccount
	err := query.Where("id = ?", id).Take(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load imported platform service account %s: %w", id, err)
	}
	return &account, nil
}

// IdentityReport is one ReportPlatformServiceAccountIdentity request.
type IdentityReport struct {
	ID        string
	Condition Condition
	// KeycloakClientUUID and Subject are set only after the reconciler
	// recreated the client (PLAT-PSA-29 Repair).
	KeycloakClientUUID *string
	Subject            *string
}

// Limits of a reported condition, the same as the limits of a CIProvider
// condition, so that a report cannot grow the stored conditions column and
// every account response without bound.
const (
	maxReportReasonLength  = 64
	maxReportMessageLength = 1024
)

// validateReport checks the request shape. It is pure, so the refusals can be
// tested without a database.
func validateReport(report IdentityReport) error {
	if strings.TrimSpace(report.ID) == "" {
		return status.Error(codes.InvalidArgument, "id is required")
	}
	if report.Condition.Type != ConditionIdentityReady {
		return status.Errorf(codes.InvalidArgument, "condition type must be %s", ConditionIdentityReady)
	}
	if !validConditionStatus(report.Condition.Status) {
		return status.Error(codes.InvalidArgument, "condition status must be True, False, or Unknown")
	}
	if strings.TrimSpace(report.Condition.Reason) == "" {
		return status.Error(codes.InvalidArgument, "condition reason is required")
	}
	if len(report.Condition.Reason) > maxReportReasonLength {
		return status.Errorf(codes.InvalidArgument, "condition reason is longer than %d characters", maxReportReasonLength)
	}
	if len(report.Condition.Message) > maxReportMessageLength {
		return status.Errorf(codes.InvalidArgument, "condition message is longer than %d characters", maxReportMessageLength)
	}
	if report.Condition.ObservedGeneration < 0 {
		return status.Error(codes.InvalidArgument, "condition observed_generation must not be negative")
	}
	if report.KeycloakClientUUID != nil && strings.TrimSpace(*report.KeycloakClientUUID) == "" {
		return status.Error(codes.InvalidArgument, "keycloak_client_uuid must not be empty when set")
	}
	if report.Subject != nil && strings.TrimSpace(*report.Subject) == "" {
		return status.Error(codes.InvalidArgument, "subject must not be empty when set")
	}
	// Keycloak client UUIDs and service-account user IDs are UUIDs; any other
	// value is refused, so a report cannot point the account at an arbitrary
	// subject.
	if report.KeycloakClientUUID != nil && !keycloakIDPattern.MatchString(*report.KeycloakClientUUID) {
		return status.Error(codes.InvalidArgument, "keycloak_client_uuid must be a UUID")
	}
	if report.Subject != nil && !keycloakIDPattern.MatchString(*report.Subject) {
		return status.Error(codes.InvalidArgument, "subject must be a UUID")
	}
	return nil
}

// keycloakIDPattern matches a Keycloak object ID: a UUID in canonical form.
var keycloakIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// identityChanges returns the columns a report changes, or nil when the
// report equals the stored state.
func identityChanges(account *PlatformServiceAccount, report IdentityReport, merged Conditions, conditionsChanged bool) map[string]any {
	changes := map[string]any{}
	if conditionsChanged {
		changes["conditions"] = merged
	}
	if report.KeycloakClientUUID != nil && *report.KeycloakClientUUID != account.KeycloakClientUUID {
		changes["keycloak_client_uuid"] = *report.KeycloakClientUUID
	}
	// The account user has no own subject column: users are matched by
	// username, and the account's subject is the OIDC subject of the account
	// user (rbac.PlatformAccountIdentity.Subject).
	if report.Subject != nil && *report.Subject != account.Subject {
		changes["subject"] = *report.Subject
	}
	if len(changes) == 0 {
		return nil
	}
	return changes
}

// Report writes the IdentityReady condition of one imported account and,
// after a recreate, its client UUID and subject (PLAT-PSA-29). It never
// changes generation, status, disabled_at, updated_at, a declared field, or a
// federated credential, and makes no write when the request equals the
// stored state.
func (s *identityService) Report(ctx context.Context, report IdentityReport) (*PlatformServiceAccount, error) {
	if err := validateReport(report); err != nil {
		return nil, err
	}
	// The account lock serializes the report with the other account writers.
	unlock, problem := s.svc.lock(ctx, report.ID)
	if problem != nil {
		return nil, status.Error(codes.Unavailable, "the platform service account could not be locked")
	}
	defer unlock()
	account, err := s.svc.dao.Get(ctx, report.ID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, status.Error(codes.NotFound, "the platform service account was not found")
	}
	if err != nil {
		slog.ErrorContext(ctx, "platform service account could not be loaded for an identity report", "service_account_id", report.ID, "error", err)
		return nil, status.Error(codes.Internal, "the request could not be completed")
	}
	if !account.IsImported() {
		return nil, status.Error(codes.FailedPrecondition, "the platform service account is not an imported account")
	}
	if message := observedGenerationProblem(account.Conditions, account.Generation, report.Condition.ObservedGeneration); message != "" {
		return nil, status.Error(codes.FailedPrecondition, message)
	}
	merged, conditionsChanged := mergeCondition(account.Conditions, report.Condition, s.svc.now().UTC())
	changes := identityChanges(account, report, merged, conditionsChanged)
	if changes == nil {
		return account, nil
	}
	// UpdateColumns writes only these columns: no hook, no updated_at.
	if err := s.dao.session(ctx).Model(&PlatformServiceAccount{}).Where("id = ?", account.ID).UpdateColumns(changes).Error; err != nil {
		slog.ErrorContext(ctx, "platform service account identity report could not be saved", "service_account_id", account.ID, "error", err)
		return nil, status.Error(codes.Internal, "the request could not be completed")
	}
	account.Conditions = merged
	if value, ok := changes["keycloak_client_uuid"].(string); ok {
		account.KeycloakClientUUID = value
	}
	if value, ok := changes["subject"].(string); ok {
		account.Subject = value
	}
	if err := publishImported(ctx, s.dao.events, account, api.UpdateEventType); err != nil {
		slog.ErrorContext(ctx, "platform service account identity report event could not be recorded", "service_account_id", account.ID, "error", err)
		return nil, status.Error(codes.Internal, "the request could not be completed")
	}
	return account, nil
}
