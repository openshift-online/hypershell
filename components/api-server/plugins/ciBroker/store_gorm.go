package ciBroker

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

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
		ids := make([]string, 0, len(rows))
		for i := range rows {
			if rows[i].RegisteredRepositoryID != "" {
				ids = append(ids, rows[i].RegisteredRepositoryID)
			}
		}
		repos, err := s.repositories(ctx, ids)
		if err != nil {
			return nil, err
		}
		for i := range rows {
			t := &rows[i]
			out = append(out, Trust{
				ID: t.ID, GatewayID: t.GatewayID, Subject: t.Subject(),
				Realized: t.StatusExchangeEndpoint != nil && *t.StatusExchangeEndpoint != "" &&
					t.StatusWorkspace != nil && *t.StatusWorkspace != "",
				Registered: repos[t.RegisteredRepositoryID],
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
		IdentityReady: identityReady(a.Conditions), KeycloakClientID: a.KeycloakClientID,
	}
	if a.UserID != nil {
		out.UserID = *a.UserID
	}
	if a.RepositoryID != nil && *a.RepositoryID != "" {
		var repos []repositoryRow
		if err := s.session(ctx).Table("repositories").
			Select("id, url, verification_state, forge_repository_id, forge_owner_id").
			Where("id = ? AND deleted_at IS NULL", *a.RepositoryID).Limit(1).Scan(&repos).Error; err != nil {
			return nil, fmt.Errorf("finding repository: %w", err)
		}
		if len(repos) > 0 {
			out.RepositoryURL = repos[0].URL
			out.Repository = repos[0].ref()
		}
	}
	var creds []psa.FederatedCredential
	if err := s.session(ctx).Where("service_account_id = ?", a.ID).Order("name, id").
		Limit(maxCredentials).Find(&creds).Error; err != nil {
		return nil, fmt.Errorf("listing federated credentials: %w", err)
	}
	for _, c := range creds {
		out.Credentials = append(out.Credentials, Credential{
			ID: c.ID, CIProviderID: c.CIProviderID, Subject: credentialSubject(c),
		})
	}
	return out, nil
}

// GatewayClientID reads the Keycloak client ID of a live gateway: the
// client_id of its oidc object, or the gateway ID when none is persisted
// (PLAT-PSA-09). The control plane names the gateway client scope from the
// same value.
func (s *gormStore) GatewayClientID(ctx context.Context, gatewayID string) (string, bool, error) {
	var rows []struct {
		ID   string
		Oidc *string
	}
	if err := s.session(ctx).Table("gateways").Select("id, oidc").
		Where("id = ? AND deleted_at IS NULL", gatewayID).Limit(1).Scan(&rows).Error; err != nil {
		return "", false, fmt.Errorf("finding gateway: %w", err)
	}
	if len(rows) == 0 {
		return "", false, nil
	}
	return gatewayClientID(rows[0].ID, rows[0].Oidc), true, nil
}

func gatewayClientID(gatewayID string, oidc *string) string {
	if oidc != nil && *oidc != "" {
		var o struct {
			ClientID string `json:"client_id"`
		}
		if err := json.Unmarshal([]byte(*oidc), &o); err == nil && o.ClientID != "" {
			return o.ClientID
		}
	}
	return gatewayID
}

// repositoryRow is the part of a Repository row that the broker reads.
type repositoryRow struct {
	ID                string
	URL               string `gorm:"column:url"`
	VerificationState *string
	ForgeRepositoryID *string
	ForgeOwnerID      *string
}

func (r repositoryRow) ref() *RepositoryRef {
	deref := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	return &RepositoryRef{
		ID: r.ID, State: deref(r.VerificationState),
		ForgeRepositoryID: deref(r.ForgeRepositoryID), ForgeOwnerID: deref(r.ForgeOwnerID),
	}
}

// repositories reads the live Repositories with the given IDs. A missing or
// deleted Repository has no entry.
func (s *gormStore) repositories(ctx context.Context, ids []string) (map[string]*RepositoryRef, error) {
	out := map[string]*RepositoryRef{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []repositoryRow
	if err := s.session(ctx).Table("repositories").
		Select("id, url, verification_state, forge_repository_id, forge_owner_id").
		Where("id IN ? AND deleted_at IS NULL", ids).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("finding repositories: %w", err)
	}
	for _, r := range rows {
		out[r.ID] = r.ref()
	}
	return out, nil
}

func identityReady(c psa.Conditions) bool {
	cond := c.Find(psa.ConditionIdentityReady)
	return cond != nil && cond.Status == psa.ConditionTrue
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
		Events:       c.SubjectEvents,
	}
}

// gormUsedTokens is the UsedTokens adapter over the ci_broker_used_tokens
// table (PLAT-CITR-24). It stores the provider ID, the jti, and the exp of
// an accepted CI token, never the token.
type gormUsedTokens struct{ sessionFactory db.SessionFactory }

// NewGormUsedTokens returns the database UsedTokens.
func NewGormUsedTokens(factory db.SessionFactory) UsedTokens {
	return &gormUsedTokens{sessionFactory: factory}
}

func (u *gormUsedTokens) Accept(ctx context.Context, providerID, jti string, exp time.Time) (bool, error) {
	res := u.sessionFactory.New(ctx).Exec(`
		INSERT INTO ci_broker_used_tokens (ci_provider_id, jti, exp, created_at)
		VALUES (?, ?, ?, NOW())
		ON CONFLICT (ci_provider_id, jti) DO NOTHING`, providerID, jti, exp.UTC())
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 0, nil
}

func (u *gormUsedTokens) Release(ctx context.Context, providerID, jti string) error {
	return u.sessionFactory.New(ctx).
		Exec(`DELETE FROM ci_broker_used_tokens WHERE ci_provider_id = ? AND jti = ?`, providerID, jti).Error
}

func (u *gormUsedTokens) Purge(ctx context.Context, skew time.Duration) (int64, error) {
	// NOW() is the database clock, which every replica shares.
	res := u.sessionFactory.New(ctx).Exec(
		`DELETE FROM ci_broker_used_tokens WHERE exp < NOW() - make_interval(secs => ?)`, skew.Seconds())
	return res.RowsAffected, res.Error
}
