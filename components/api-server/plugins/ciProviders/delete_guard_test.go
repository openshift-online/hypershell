package ciProviders

import (
	"context"
	"strings"
	"testing"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

// referenceDao answers only the reference checks and records deletes.
type referenceDao struct {
	CIProviderDao
	trusts   []string
	pending  []string
	accounts []string
	deleted  []string
}

func (d *referenceDao) ReferencingCITrusts(context.Context, string) (CITrustReferences, error) {
	return CITrustReferences{Live: d.trusts, PendingRevocation: d.pending}, nil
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

// TestDeleteConflictNamesAPendingRevocation covers PLAT-CITR-05.03: the 409
// of a CIProvider delete blocked by a deleted CITrust says that its revocation
// is pending, apart from a live CITrust.
func TestDeleteConflictNamesAPendingRevocation(t *testing.T) {
	cases := map[string]struct {
		dao      *referenceDao
		want     []string
		wantNone []string
	}{
		"live only": {
			dao:      &referenceDao{trusts: []string{"trust-live"}},
			want:     []string{"referenced by CITrust(s): trust-live"},
			wantNone: []string{"pending"},
		},
		"pending only": {
			dao:      &referenceDao{pending: []string{"trust-gone"}},
			want:     []string{"deleted CITrust(s) whose revocation is pending: trust-gone", "control plane"},
			wantNone: []string{"referenced by CITrust(s)"},
		},
		"both": {
			dao:  &referenceDao{trusts: []string{"trust-live"}, pending: []string{"trust-gone"}},
			want: []string{"referenced by CITrust(s): trust-live", "revocation is pending: trust-gone"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			svcErr := NewCIProviderService(tc.dao, nil).Delete(context.Background(), "provider-1")
			if svcErr == nil || svcErr.Code != errors.ErrorConflict {
				t.Fatalf("delete error = %v, want a conflict", svcErr)
			}
			for _, want := range tc.want {
				if !strings.Contains(svcErr.Reason, want) {
					t.Errorf("reason %q does not contain %q", svcErr.Reason, want)
				}
			}
			for _, unwanted := range tc.wantNone {
				if strings.Contains(svcErr.Reason, unwanted) {
					t.Errorf("reason %q contains %q", svcErr.Reason, unwanted)
				}
			}
			if len(tc.dao.deleted) != 0 {
				t.Fatalf("deleted = %v, want nothing deleted", tc.dao.deleted)
			}
		})
	}
}
