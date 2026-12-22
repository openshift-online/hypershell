package platformServiceAccounts

import (
	"context"
	"errors"
	"fmt"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"gorm.io/gorm"

	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
)

// DeleteImportedForRepository deletes the account id that the Repository
// repositoryID imported, with the import delete of PLAT-PSA-13, for the delete
// of that Repository (PLAT-DATA-46). The caller of the Repository delete needs
// no right on the account (PLAT-DATA-46, "Authority").
//
// pending is true when the account is still stored with the status deleting
// after the delete: its removal is not complete yet. An account that is
// already gone is not an error. Any refusal or failure is returned as an
// error whose text is safe to show.
func DeleteImportedForRepository(ctx context.Context, svc Service, repositoryID, id string) (pending bool, err error) {
	imports, err := newImportService(svc)
	if err != nil {
		return false, err
	}
	ctx = metadata.NewIncomingContext(ctx, metadata.Pairs(rbac.ImportRepositoryMetadataKey, repositoryID))
	if problem := imports.Delete(ctx, id); problem != nil {
		if problem.code == codes.NotFound {
			return false, nil
		}
		if problem.reason == ReasonPruneRefused {
			// The message of this refusal names gateway IDs, which the
			// caller of the Repository delete may not see (PLAT-PSA-13).
			return false, errors.New("the account became the only owner of a gateway after the checks")
		}
		return false, fmt.Errorf("%s", problem.message)
	}
	account, getErr := imports.svc.dao.Get(ctx, id)
	if errors.Is(getErr, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if getErr != nil {
		return false, fmt.Errorf("read the account after its delete: %w", getErr)
	}
	return account.Status == StatusDeleting, nil
}
