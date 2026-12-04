package gatewayRestores_test

import (
	"context"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"

	. "github.com/onsi/gomega"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/test"
)

type bearerToken struct {
	token string
}

func (b *bearerToken) GetRequestMetadata(ctx context.Context, uri ...string) (map[string]string, error) {
	return map[string]string{
		"authorization": "Bearer " + b.token,
	}, nil
}

func (b *bearerToken) RequireTransportSecurity() bool {
	return false
}

func TestGRPCGatewayRestoreCRUD(t *testing.T) {
	h, _ := test.RegisterIntegration(t)
	h.StartControllersServer()

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)
	jwtToken := h.CreateJWTString(account)

	conn, err := grpc.NewClient(
		h.GRPCAddress(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithPerRPCCredentials(&bearerToken{token: jwtToken}),
	)
	Expect(err).NotTo(HaveOccurred())
	defer conn.Close()

	grpcClient := pb.NewGatewayRestoreServiceClient(conn)

	createReq := &pb.CreateGatewayRestoreRequest{
		BackupId:                "TestBackupId",
		TargetCluster:           func() *string { s := "TestTargetCluster"; return &s }(),
		ClusterId:               "TestClusterId",
		GatewayId:               "TestGatewayId",
		CreatedBy:               "TestCreatedBy",
		Phase:                   "TestPhase",
		Message:                 "TestMessage",
		Checks:                  "TestChecks",
		ProviderSecretsRestored: true,
	}
	created, err := grpcClient.CreateGatewayRestore(ctx, createReq)
	Expect(err).NotTo(HaveOccurred())
	Expect(created.Metadata.Id).NotTo(BeEmpty())

	gatewayRestoreID := created.Metadata.Id

	getReq := &pb.GetGatewayRestoreRequest{Id: gatewayRestoreID}
	retrieved, err := grpcClient.GetGatewayRestore(ctx, getReq)
	Expect(err).NotTo(HaveOccurred())
	Expect(retrieved.Metadata.Id).To(Equal(gatewayRestoreID))

	updateReq := &pb.UpdateGatewayRestoreRequest{
		Id:                      gatewayRestoreID,
		BackupId:                func() *string { s := "UpdatedBackupId"; return &s }(),
		TargetCluster:           func() *string { s := "UpdatedTargetCluster"; return &s }(),
		ClusterId:               func() *string { s := "UpdatedClusterId"; return &s }(),
		GatewayId:               func() *string { s := "UpdatedGatewayId"; return &s }(),
		CreatedBy:               func() *string { s := "UpdatedCreatedBy"; return &s }(),
		Phase:                   func() *string { s := "UpdatedPhase"; return &s }(),
		Message:                 func() *string { s := "UpdatedMessage"; return &s }(),
		Checks:                  func() *string { s := "UpdatedChecks"; return &s }(),
		ProviderSecretsRestored: func() *bool { v := false; return &v }(),
	}
	updated, err := grpcClient.UpdateGatewayRestore(ctx, updateReq)
	Expect(err).NotTo(HaveOccurred())
	Expect(updated.Metadata.Id).To(Equal(gatewayRestoreID))

	listReq := &pb.ListGatewayRestoresRequest{
		Page: 1,
		Size: 10,
	}
	listResp, err := grpcClient.ListGatewayRestores(ctx, listReq)
	Expect(err).NotTo(HaveOccurred())
	Expect(listResp.Metadata.Total).To(BeNumerically(">=", 1))

	deleteReq := &pb.DeleteGatewayRestoreRequest{Id: gatewayRestoreID}
	_, err = grpcClient.DeleteGatewayRestore(ctx, deleteReq)
	Expect(err).NotTo(HaveOccurred())

	_, err = grpcClient.GetGatewayRestore(ctx, getReq)
	Expect(err).To(HaveOccurred())
}

func TestGRPCWatchGatewayRestores(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	h.StartControllersServer()

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)
	jwtToken := h.CreateJWTString(account)

	const totalItems = 25

	conn, err := grpc.NewClient(
		h.GRPCAddress(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithPerRPCCredentials(&bearerToken{token: jwtToken}),
	)
	Expect(err).NotTo(HaveOccurred())
	defer conn.Close()

	grpcClient := pb.NewGatewayRestoreServiceClient(conn)

	itemNames := make(map[string]bool, totalItems)
	for i := 0; i < totalItems; i++ {
		itemNames[fmt.Sprintf("watch_test_%d", i)] = true
	}

	var sourceErr error
	var sinkErr error
	var wg sync.WaitGroup
	wg.Add(2)

	sinkReady := make(chan struct{})

	go func() {
		defer wg.Done()
		<-sinkReady
		time.Sleep(100 * time.Millisecond)

		for name := range itemNames {
			gatewayRestoreInput := openapi.GatewayRestore{}
			_, resp, postErr := client.DefaultAPI.CreateGatewayRestore(ctx).GatewayRestore(gatewayRestoreInput).Execute()
			if postErr != nil {
				sourceErr = fmt.Errorf("REST POST failed for %s: %v", name, postErr)
				return
			}
			if resp.StatusCode != 201 {
				sourceErr = fmt.Errorf("REST POST unexpected status %d for %s", resp.StatusCode, name)
				return
			}
		}
	}()

	go func() {
		defer wg.Done()

		watchCtx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()

		stream, streamErr := grpcClient.WatchGatewayRestores(watchCtx, &pb.WatchGatewayRestoresRequest{})
		if streamErr != nil {
			sinkErr = fmt.Errorf("WatchGatewayRestores failed: %v", streamErr)
			close(sinkReady)
			return
		}

		close(sinkReady)

		seen := make(map[string]bool)
		for {
			evt, recvErr := stream.Recv()
			if recvErr == io.EOF {
				break
			}
			if recvErr != nil {
				if watchCtx.Err() != nil {
					sinkErr = fmt.Errorf("sink timed out: saw %d/%d items", len(seen), totalItems)
				} else {
					sinkErr = fmt.Errorf("stream recv error: %v", recvErr)
				}
				return
			}

			if evt.Type != pb.EventType_EVENT_TYPE_CREATED {
				continue
			}

			if evt.ResourceId != "" {
				seen[evt.ResourceId] = true
			}

			if len(seen) == totalItems {
				return
			}
		}
	}()

	wg.Wait()

	Expect(sourceErr).NotTo(HaveOccurred(), "source goroutine error")
	Expect(sinkErr).NotTo(HaveOccurred(), "sink goroutine error")

	listResp, listErr := grpcClient.ListGatewayRestores(context.Background(), &pb.ListGatewayRestoresRequest{
		Page: 1,
		Size: 100,
	})
	Expect(listErr).NotTo(HaveOccurred())
	Expect(int(listResp.Metadata.Total)).To(BeNumerically(">=", totalItems))
}

func TestGRPCGatewayRestoreErrorHandling(t *testing.T) {
	h, _ := test.RegisterIntegration(t)
	h.StartControllersServer()

	account := h.NewRandAccount()
	jwtToken := h.CreateJWTString(account)

	conn, err := grpc.NewClient(
		h.GRPCAddress(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithPerRPCCredentials(&bearerToken{token: jwtToken}),
	)
	Expect(err).NotTo(HaveOccurred())
	defer conn.Close()

	grpcClient := pb.NewGatewayRestoreServiceClient(conn)

	getReq := &pb.GetGatewayRestoreRequest{Id: "nonexistent"}
	_, err = grpcClient.GetGatewayRestore(context.Background(), getReq)
	Expect(err).To(HaveOccurred())

	deleteReq := &pb.DeleteGatewayRestoreRequest{Id: "nonexistent"}
	_, err = grpcClient.DeleteGatewayRestore(context.Background(), deleteReq)
}
