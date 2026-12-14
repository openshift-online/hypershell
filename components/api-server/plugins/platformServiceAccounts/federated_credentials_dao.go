package platformServiceAccounts

import (
	"fmt"

	"gorm.io/gorm"
)

// maxFederatedCredentials is the most federated credentials one account can
// have (PLAT-PSA-24). It bounds every read of an account's credentials
// (STD-API-01).
const maxFederatedCredentials = 20

// loadFederatedCredentials returns the federated credentials of the accounts,
// keyed by account ID, each slice ordered by name. It is one query for any
// number of accounts. ProviderName is the name of the referenced CIProvider,
// or empty when that provider no longer exists.
func loadFederatedCredentials(tx *gorm.DB, accountIDs ...string) (map[string][]FederatedCredential, error) {
	result := make(map[string][]FederatedCredential, len(accountIDs))
	if len(accountIDs) == 0 {
		return result, nil
	}
	type row struct {
		FederatedCredential
		ProviderNameColumn *string `gorm:"column:provider_name"`
	}
	var rows []row
	// At most maxFederatedCredentials per account, cut in the database, so
	// the read stays bounded for any page.
	err := tx.Raw(`
		SELECT ranked.*
		FROM (
			SELECT fc.*, cp.name AS provider_name,
			       ROW_NUMBER() OVER (PARTITION BY fc.service_account_id ORDER BY fc.name ASC, fc.id ASC) AS credential_rank
			FROM platform_service_account_federated_credentials fc
			LEFT JOIN ci_providers cp ON cp.id = fc.ci_provider_id AND cp.deleted_at IS NULL
			WHERE fc.service_account_id IN ?
		) ranked
		WHERE ranked.credential_rank <= ?
		ORDER BY ranked.service_account_id ASC, ranked.name ASC, ranked.id ASC`,
		accountIDs, maxFederatedCredentials).
		Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("loading federated credentials: %w", err)
	}
	for _, r := range rows {
		cred := r.FederatedCredential
		if r.ProviderNameColumn != nil {
			cred.ProviderName = *r.ProviderNameColumn
		}
		result[cred.ServiceAccountID] = append(result[cred.ServiceAccountID], cred)
	}
	return result, nil
}

// loadRepositoryURLs returns the URL of each non-deleted Repository among
// repositoryIDs, keyed by Repository ID, in one query. A missing key means
// the Repository does not exist or is deleted.
func loadRepositoryURLs(tx *gorm.DB, repositoryIDs ...string) (map[string]string, error) {
	result := make(map[string]string, len(repositoryIDs))
	if len(repositoryIDs) == 0 {
		return result, nil
	}
	type row struct {
		ID  string `gorm:"column:id"`
		URL string `gorm:"column:url"`
	}
	var rows []row
	err := tx.Table("repositories").
		Select("id, url").
		Where("id IN ? AND deleted_at IS NULL", repositoryIDs).
		Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("loading repository URLs: %w", err)
	}
	for _, r := range rows {
		result[r.ID] = r.URL
	}
	return result, nil
}
