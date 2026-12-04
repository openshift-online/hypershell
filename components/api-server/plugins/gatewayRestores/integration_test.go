package gatewayRestores_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	. "github.com/onsi/gomega"
	"gopkg.in/resty.v1"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/test"
)

func TestGatewayRestoreGet(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	_, _, err := client.DefaultAPI.GetGatewayRestore(context.Background(), "foo").Execute()
	Expect(err).To(HaveOccurred(), "Expected 401 but got nil error")

	_, resp, err := client.DefaultAPI.GetGatewayRestore(ctx, "foo").Execute()
	Expect(err).To(HaveOccurred(), "Expected 404")
	Expect(resp.StatusCode).To(Equal(http.StatusNotFound))

	gatewayRestoreModel, err := newGatewayRestore(h.NewID())
	Expect(err).NotTo(HaveOccurred())

	gatewayRestoreOutput, resp, err := client.DefaultAPI.GetGatewayRestore(ctx, gatewayRestoreModel.ID).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(http.StatusOK))

	Expect(*gatewayRestoreOutput.Id).To(Equal(gatewayRestoreModel.ID), "found object does not match test object")
	Expect(*gatewayRestoreOutput.Kind).To(Equal("GatewayRestore"))
	Expect(*gatewayRestoreOutput.Href).To(Equal(fmt.Sprintf("/api/hypershell/v1/gateway_restores/%s", gatewayRestoreModel.ID)))
	Expect(*gatewayRestoreOutput.CreatedAt).To(BeTemporally("~", gatewayRestoreModel.CreatedAt))
	Expect(*gatewayRestoreOutput.UpdatedAt).To(BeTemporally("~", gatewayRestoreModel.UpdatedAt))
}

func TestGatewayRestorePost(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	gatewayRestoreInput := openapi.GatewayRestore{
		BackupId:                "test-backup_id",
		TargetCluster:           openapi.PtrString("test-target_cluster"),
		ClusterId:               "test-cluster_id",
		GatewayId:               "test-gateway_id",
		CreatedBy:               "test-created_by",
		Phase:                   "test-phase",
		Message:                 "test-message",
		Checks:                  "test-checks",
		ProviderSecretsRestored: true,
		StartedAt:               openapi.PtrTime(time.Now()),
		CompletedAt:             openapi.PtrTime(time.Now()),
	}

	gatewayRestoreOutput, resp, err := client.DefaultAPI.CreateGatewayRestore(ctx).GatewayRestore(gatewayRestoreInput).Execute()
	Expect(err).NotTo(HaveOccurred(), "Error posting object:  %v", err)
	Expect(resp.StatusCode).To(Equal(http.StatusCreated))
	Expect(*gatewayRestoreOutput.Id).NotTo(BeEmpty(), "Expected ID assigned on creation")
	Expect(*gatewayRestoreOutput.Kind).To(Equal("GatewayRestore"))
	Expect(*gatewayRestoreOutput.Href).To(Equal(fmt.Sprintf("/api/hypershell/v1/gateway_restores/%s", *gatewayRestoreOutput.Id)))

	jwtToken := ctx.Value(openapi.ContextAccessToken)
	restyResp, err := resty.R().
		SetHeader("Content-Type", "application/json").
		SetHeader("Authorization", fmt.Sprintf("Bearer %s", jwtToken)).
		SetBody(`{ this is invalid }`).
		Post(h.RestURL("/gateway_restores"))

	Expect(restyResp.StatusCode()).To(Equal(http.StatusBadRequest))
}

func TestGatewayRestorePatch(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	gatewayRestoreModel, err := newGatewayRestore(h.NewID())
	Expect(err).NotTo(HaveOccurred())

	gatewayRestoreOutput, resp, err := client.DefaultAPI.UpdateGatewayRestore(ctx, gatewayRestoreModel.ID).GatewayRestorePatchRequest(openapi.GatewayRestorePatchRequest{}).Execute()
	Expect(err).NotTo(HaveOccurred(), "Error posting object:  %v", err)
	Expect(resp.StatusCode).To(Equal(http.StatusOK))
	Expect(*gatewayRestoreOutput.Id).To(Equal(gatewayRestoreModel.ID))
	Expect(*gatewayRestoreOutput.CreatedAt).To(BeTemporally("~", gatewayRestoreModel.CreatedAt))
	Expect(*gatewayRestoreOutput.Kind).To(Equal("GatewayRestore"))
	Expect(*gatewayRestoreOutput.Href).To(Equal(fmt.Sprintf("/api/hypershell/v1/gateway_restores/%s", *gatewayRestoreOutput.Id)))

	jwtToken := ctx.Value(openapi.ContextAccessToken)
	restyResp, err := resty.R().
		SetHeader("Content-Type", "application/json").
		SetHeader("Authorization", fmt.Sprintf("Bearer %s", jwtToken)).
		SetBody(`{ this is invalid }`).
		Patch(h.RestURL("/gateway_restores/foo"))

	Expect(restyResp.StatusCode()).To(Equal(http.StatusBadRequest))
}

func TestGatewayRestoreDelete(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	gatewayRestoreModel, err := newGatewayRestore(h.NewID())
	Expect(err).NotTo(HaveOccurred())

	resp, err := client.DefaultAPI.DeleteGatewayRestore(ctx, gatewayRestoreModel.ID).Execute()
	Expect(err).NotTo(HaveOccurred(), "Error deleting object: %v", err)
	Expect(resp.StatusCode).To(Equal(http.StatusNoContent))

	_, resp, err = client.DefaultAPI.GetGatewayRestore(ctx, gatewayRestoreModel.ID).Execute()
	Expect(err).To(HaveOccurred(), "Expected deleted object to be absent")
	Expect(resp.StatusCode).To(Equal(http.StatusNotFound))
}

func TestGatewayRestorePaging(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	_, err := newGatewayRestoreList("Bronto", 20)
	Expect(err).NotTo(HaveOccurred())

	list, _, err := client.DefaultAPI.ListGatewayRestores(ctx).Execute()
	Expect(err).NotTo(HaveOccurred(), "Error getting gatewayRestore list: %v", err)
	Expect(len(list.Items)).To(Equal(20))
	Expect(list.Size).To(Equal(int32(20)))
	Expect(list.Total).To(Equal(int32(20)))
	Expect(list.Page).To(Equal(int32(1)))

	list, _, err = client.DefaultAPI.ListGatewayRestores(ctx).Page(2).Size(5).Execute()
	Expect(err).NotTo(HaveOccurred(), "Error getting gatewayRestore list: %v", err)
	Expect(len(list.Items)).To(Equal(5))
	Expect(list.Size).To(Equal(int32(5)))
	Expect(list.Total).To(Equal(int32(20)))
	Expect(list.Page).To(Equal(int32(2)))
}

func TestGatewayRestoreListSearch(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	gatewayRestores, err := newGatewayRestoreList("bronto", 20)
	Expect(err).NotTo(HaveOccurred())

	search := fmt.Sprintf("id in ('%s')", gatewayRestores[0].ID)
	list, _, err := client.DefaultAPI.ListGatewayRestores(ctx).Search(search).Execute()
	Expect(err).NotTo(HaveOccurred(), "Error getting gatewayRestore list: %v", err)
	Expect(len(list.Items)).To(Equal(1))
	Expect(list.Total).To(Equal(int32(1)))
	Expect(*list.Items[0].Id).To(Equal(gatewayRestores[0].ID))
}
