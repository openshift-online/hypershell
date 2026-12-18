package gateways_test

import (
	"testing"

	"gorm.io/gorm"

	. "github.com/onsi/gomega"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/hypershell/components/api-server/test"
)

// Verifies: GTW-DEL-05.03
func TestGatewayReplaceAfterDelete(t *testing.T) {
	h, _ := test.RegisterIntegration(t)
	dao := gateways.NewGatewayDao(&h.Env().Database.SessionFactory)
	ctx := t.Context()
	created, err := newGateway(h.NewID())
	Expect(err).NotTo(HaveOccurred())
	// Reproduce a status writer that read a live row before DELETE committed.
	stale, err := dao.Get(ctx, created.ID)
	Expect(err).NotTo(HaveOccurred())
	Expect(dao.Delete(ctx, created.ID)).To(Succeed())
	tombstone, err := dao.GetUnscoped(ctx, created.ID)
	Expect(err).NotTo(HaveOccurred())
	_, err = dao.Get(ctx, created.ID)
	Expect(err).To(MatchError(gorm.ErrRecordNotFound))
	stale.Status = stringPtr("Healthy")
	_, replaceErr := dao.Replace(ctx, stale)
	_, err = dao.Get(ctx, created.ID)
	Expect(err).To(MatchError(gorm.ErrRecordNotFound))
	Expect(replaceErr).To(MatchError(gorm.ErrRecordNotFound))
	final, err := dao.GetUnscoped(ctx, created.ID)
	Expect(err).NotTo(HaveOccurred())
	Expect(final.DeletedAt).To(Equal(tombstone.DeletedAt))
	Expect(final.Status).To(Equal(tombstone.Status))
}
