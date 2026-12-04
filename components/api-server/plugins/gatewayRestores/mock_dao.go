package gatewayRestores

import (
	"context"

	"gorm.io/gorm"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

var _ GatewayRestoreDao = &gatewayRestoreDaoMock{}

type gatewayRestoreDaoMock struct {
	gatewayRestores GatewayRestoreList
}

func NewMockGatewayRestoreDao() *gatewayRestoreDaoMock {
	return &gatewayRestoreDaoMock{}
}

func (d *gatewayRestoreDaoMock) Get(ctx context.Context, id string) (*GatewayRestore, error) {
	for _, gatewayRestore := range d.gatewayRestores {
		if gatewayRestore.ID == id {
			return gatewayRestore, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (d *gatewayRestoreDaoMock) GetForUpdate(ctx context.Context, id string) (*GatewayRestore, error) {
	return d.Get(ctx, id)
}

func (d *gatewayRestoreDaoMock) Create(ctx context.Context, gatewayRestore *GatewayRestore) (*GatewayRestore, error) {
	d.gatewayRestores = append(d.gatewayRestores, gatewayRestore)
	return gatewayRestore, nil
}

func (d *gatewayRestoreDaoMock) Replace(ctx context.Context, gatewayRestore *GatewayRestore) (*GatewayRestore, error) {
	return nil, errors.NotImplemented("GatewayRestore").AsError()
}

func (d *gatewayRestoreDaoMock) Delete(ctx context.Context, id string) error {
	return errors.NotImplemented("GatewayRestore").AsError()
}

func (d *gatewayRestoreDaoMock) FindByIDs(ctx context.Context, ids []string) (GatewayRestoreList, error) {
	return nil, errors.NotImplemented("GatewayRestore").AsError()
}

func (d *gatewayRestoreDaoMock) All(ctx context.Context) (GatewayRestoreList, error) {
	return d.gatewayRestores, nil
}
