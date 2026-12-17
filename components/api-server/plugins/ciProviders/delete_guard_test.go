package ciProviders

import (
	"context"
	"testing"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

// referenceDao answers only the reference checks and records deletes.
type referenceDao struct {
	CIProviderDao
	trusts   []string
	accounts []string
	deleted  []string
}

func (d *referenceDao) ReferencingCITrustIDs(context.Context, string) ([]string, error) {
	return d.trusts, nil
}

func (d *referenceDao) ReferencingServiceAccountIDs(context.Context, string) ([]string, error) {
	return d.accounts, nil
}

func (d *referenceDao) Delete(_ context.Context, id string) error {
	d.deleted = append(d.deleted, id)
	return nil
}

// TestDeleteRefusedWhileAFederatedCredentialReferencesTheProvider covers
// PLAT-CITR-05: a CIProvider referenced by a platform service account's
// federated credential is not deleted, with the same 409 as a CITrust
// reference.
func TestDeleteRefusedWhileAFederatedCredentialReferencesTheProvider(t *testing.T) {
	for name, dao := range map[string]*referenceDao{
		"citrust":              {trusts: []string{"trust-1"}},
		"federated credential": {accounts: []string{"psa-1"}},
	} {
		t.Run(name, func(t *testing.T) {
			service := NewCIProviderService(dao, nil)
			svcErr := service.Delete(context.Background(), "provider-1")
			if svcErr == nil || svcErr.Code != errors.ErrorConflict {
				t.Fatalf("delete error = %v, want a conflict", svcErr)
			}
			if len(dao.deleted) != 0 {
				t.Fatalf("deleted = %v, want nothing deleted", dao.deleted)
			}
		})
	}
}
