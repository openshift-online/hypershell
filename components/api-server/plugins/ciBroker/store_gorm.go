package ciBroker

import (
	"context"
	"errors"
	"fmt"

	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
	"github.com/openshift-online/hypershell/components/api-server/plugins/ciProviders"
	"github.com/openshift-online/hypershell/components/api-server/plugins/ciTrusts"
	psa "github.com/openshift-online/hypershell/components/api-server/plugins/platformServiceAccounts"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"gorm.io/gorm"
)

// maxTrusts and maxCredentials bound every query (STD-API-01).
const (
	maxTrusts      = 500
	maxCredentials = 20
)

// gormStore is the Store adapter over the API server database. It only
// reads.
type gormStore struct{ sessionFactory db.SessionFactory }

// NewGormStore returns the database Store.
func NewGormStore(factory db.SessionFactory) Store { return &gormStore{sessionFactory: factory} }

func (s *gormStore) session(ctx context.Context) *gorm.DB { return s.sessionFactory.New(ctx) }

func (s *gormStore) ProviderByName(ctx context.Context, name string) (*Provider, error) {
	var rows []ciProviders.CIProvider
	if err := s.session(ctx).Where("name = ? AND deleted_at IS NULL", name).Limit(1).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("finding CI provider: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	p := rows[0]
	out := &Provider{ID: p.ID, Name: p.Name, Forge: p.Forge, Issuer: p.Issuer, JWKSURL: p.JwksUrl, Audience: p.Audience}
	if p.StatusIdpAlias != nil {
		out.IdpAlias = *p.StatusIdpAlias
	}
	return out, nil
}

func (s *gormStore) CITrusts(ctx context.Context, providerID, gatewayID string) ([]Trust, error) {
	// Each query reads at most maxTrusts rows (STD-API-01). The broker reads
	// every page, so a provider with more trusts than one page has no trust
	// that the broker skips.
	var out []Trust
	lastID := ""
	for {
		q := s.session(ctx).Where("ci_provider_id = ? AND deleted_at IS NULL AND id > ?", providerID, lastID)
		if gatewayID != "" {
			q = q.Where("gateway_id = ?", gatewayID)
		}
		var rows []ciTrusts.CITrust
		if err := q.Order("id").Limit(maxTrusts).Find(&rows).Error; err != nil {
			return nil, fmt.Errorf("listing CI trusts: %w", err)
		}
		for i := range rows {
			t := &rows[i]
			out = append(out, Trust{
				ID: t.ID, GatewayID: t.GatewayID, Subject: t.Subject(), IDs: t.SubjectIDs,
				Realized: t.StatusExchangeEndpoint != nil && *t.StatusExchangeEndpoint != "" &&
					t.StatusWorkspace != nil && *t.StatusWorkspace != "",
			})
		}
		if len(rows) < maxTrusts {
			return out, nil
		}
		lastID = rows[len(rows)-1].ID
	}
}

func (s *gormStore) AccountByName(ctx context.Context, name string) (*Account, error) {
	var rows []psa.PlatformServiceAccount
	if err := s.session(ctx).Where("name = ? AND deleted_at IS NULL", name).Limit(1).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("finding platform service account: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	a := &rows[0]
	out := &Account{
		ID: a.ID, Name: a.Name, Status: a.Status, Imported: a.IsImported(), Disabled: a.DisabledAt != nil,
		IdentityReady: a.IdentityReady(), KeycloakClientID: a.KeycloakClientID,
	}
	if a.UserID != nil {
		out.UserID = *a.UserID
	}
	if a.IsImported() {
		var urls []string
		if err := s.session(ctx).Table("repositories").Where("id = ? AND deleted_at IS NULL", *a.RepositoryID).
			Limit(1).Pluck("url", &urls).Error; err != nil {
			return nil, fmt.Errorf("finding repository: %w", err)
		}
		if len(urls) > 0 {
			out.RepositoryURL = urls[0]
		}
	}
	var creds []psa.FederatedCredential
	if err := s.session(ctx).Where("service_account_id = ?", a.ID).Order("name, id").
		Limit(maxCredentials).Find(&creds).Error; err != nil {
		return nil, fmt.Errorf("listing federated credentials: %w", err)
	}
	for _, c := range creds {
		out.Credentials = append(out.Credentials, Credential{
			ID: c.ID, CIProviderID: c.CIProviderID, IDs: c.SubjectIDs,
			Subject: credentialSubject(c),
		})
	}
	return out, nil
}

func (s *gormStore) GatewayExists(ctx context.Context, gatewayID string) (bool, error) {
	var count int64
	err := s.session(ctx).Table("gateways").Where("id = ? AND deleted_at IS NULL", gatewayID).Count(&count).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return false, fmt.Errorf("finding gateway: %w", err)
	}
	return count > 0, nil
}

// UserHasGatewayRole uses the per-gateway role rule of the account gateway
// list (PLAT-PSA-19): a live binding of gateway:owner, gateway:admin, or
// gateway:viewer on a live gateway.
func (s *gormStore) UserHasGatewayRole(ctx context.Context, userID, gatewayID string) (bool, error) {
	var count int64
	err := s.session(ctx).Raw(`
		SELECT COUNT(*)
		FROM role_bindings rb
		JOIN roles r ON r.id = rb.role_id AND r.name IN ('gateway:owner', 'gateway:admin', 'gateway:viewer')
		JOIN gateways g ON g.id = rb.gateway_id AND g.deleted_at IS NULL
		WHERE rb.user_id = ? AND rb.gateway_id = ? AND rb.deleted_at IS NULL`, userID, gatewayID).
		Scan(&count).Error
	if err != nil {
		return false, fmt.Errorf("finding gateway role: %w", err)
	}
	return count > 0, nil
}

func credentialSubject(c psa.FederatedCredential) cisubject.Subject {
	return cisubject.Subject{
		Repository:   c.SubjectRepository,
		ProjectPath:  c.SubjectProjectPath,
		Ref:          c.SubjectRef,
		Environment:  c.SubjectEnvironment,
		WorkflowRef:  c.SubjectWorkflowRef,
		RefProtected: c.SubjectRefProtected,
	}
}
