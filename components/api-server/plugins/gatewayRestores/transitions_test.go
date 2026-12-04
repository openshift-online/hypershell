package gatewayRestores_test

import (
	"context"
	"testing"
	"time"

	. "github.com/onsi/gomega"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gatewayBackups"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gatewayRestores"
	"github.com/openshift-online/hypershell/components/api-server/test"
)

func TestRestoreTransitionAllowed(t *testing.T) {
	RegisterTestingT(t)
	const (
		pending   = gatewayRestores.PhasePending
		verifying = gatewayRestores.PhaseVerifying
		restoring = gatewayRestores.PhaseRestoring
		checking  = gatewayRestores.PhaseChecking
		succeeded = gatewayRestores.PhaseSucceeded
		failed    = gatewayRestores.PhaseFailed
	)
	allowed := map[[2]string]bool{
		{pending, verifying}: true, {verifying, restoring}: true, {restoring, checking}: true, {checking, succeeded}: true,
		{pending, failed}: true, {verifying, failed}: true, {restoring, failed}: true, {checking, failed}: true,
		// A progress message keeps a non-terminal phase; a Succeeded restore
		// keeps its phase while its sandbox list changes.
		{pending, pending}: true, {verifying, verifying}: true, {restoring, restoring}: true, {checking, checking}: true,
		{succeeded, succeeded}: true,
	}
	phases := []string{pending, verifying, restoring, checking, succeeded, failed}
	for _, from := range phases {
		for _, to := range phases {
			Expect(gatewayRestores.RestoreTransitionAllowed(from, to)).To(Equal(allowed[[2]string{from, to}]), "%s -> %s", from, to)
		}
	}
	Expect(gatewayRestores.RestoreTransitionAllowed("", verifying)).To(BeTrue(), "an unset phase is Pending")
}

func TestBackupTransitionAllowed(t *testing.T) {
	RegisterTestingT(t)
	const (
		pending   = gatewayBackups.PhasePending
		running   = gatewayBackups.PhaseRunning
		succeeded = gatewayBackups.PhaseSucceeded
		failed    = gatewayBackups.PhaseFailed
	)
	allowed := map[[2]string]bool{
		{pending, running}: true, {pending, failed}: true,
		{running, running}: true, {running, succeeded}: true, {running, failed}: true,
	}
	phases := []string{pending, running, succeeded, failed}
	for _, from := range phases {
		for _, to := range phases {
			Expect(gatewayBackups.BackupTransitionAllowed(from, to)).To(Equal(allowed[[2]string{from, to}]), "%s -> %s", from, to)
		}
	}
}

// The API server enforces restore phase transitions under the row lock: a
// skipped phase or a change to a finished restore is FailedPrecondition naming
// both phases, and a Succeeded restore accepts only a new sandbox list.
func TestGatewayRestoreStatusRejectsDisallowedTransitions(t *testing.T) {
	h, _ := test.RegisterIntegration(t)
	f := newRestoreFixture(t, true)
	restore := createRestore(f, f.a)
	rc := restoreClient(t, h)
	ctx := context.Background()
	update := func(phase string, sandboxes *string) error {
		_, err := rc.UpdateGatewayRestoreStatus(ctx, &pb.UpdateGatewayRestoreStatusRequest{Id: restore.ID, Phase: phase, Message: "m", SandboxesJson: sandboxes})
		return err
	}
	expectRejected := func(err error, from, to string) {
		Expect(status.Code(err)).To(Equal(codes.FailedPrecondition), "%s -> %s: %v", from, to, err)
		Expect(status.Convert(err).Message()).To(And(ContainSubstring(from), ContainSubstring(to)))
	}

	expectRejected(update(gatewayRestores.PhaseRestoring, nil), gatewayRestores.PhasePending, gatewayRestores.PhaseRestoring)
	expectRejected(update(gatewayRestores.PhaseSucceeded, nil), gatewayRestores.PhasePending, gatewayRestores.PhaseSucceeded)
	setPhase(rc, restore.ID, gatewayRestores.PhaseRestoring)
	Expect(update(gatewayRestores.PhaseRestoring, nil)).To(Succeed(), "a progress message keeps the phase")
	expectRejected(update(gatewayRestores.PhaseVerifying, nil), gatewayRestores.PhaseRestoring, gatewayRestores.PhaseVerifying)
	setPhase(rc, restore.ID, gatewayRestores.PhaseSucceeded)

	// Succeeded is frozen except for the sandbox list.
	expectRejected(update(gatewayRestores.PhaseFailed, nil), gatewayRestores.PhaseSucceeded, gatewayRestores.PhaseFailed)
	expectRejected(update(gatewayRestores.PhaseChecking, nil), gatewayRestores.PhaseSucceeded, gatewayRestores.PhaseChecking)
	Expect(status.Code(update(gatewayRestores.PhaseSucceeded, nil))).To(Equal(codes.FailedPrecondition), "no sandbox list")
	sandboxes := sandboxesJSON("dev/agent-1:pending")
	Expect(update(gatewayRestores.PhaseSucceeded, &sandboxes)).To(Succeed())
	got, err := rc.GetGatewayRestore(ctx, &pb.GetGatewayRestoreRequest{Id: restore.ID})
	Expect(err).NotTo(HaveOccurred())
	Expect(got.GetGatewayRestore().GetPhase()).To(Equal(gatewayRestores.PhaseSucceeded))
	Expect(got.GetGatewayRestore().GetMessage()).NotTo(Equal("m"), "a Succeeded restore keeps its message")
	Expect(got.GetGatewayRestore().GetSandboxesJson()).To(ContainSubstring("agent-1"))

	// Failed is final.
	failedRestore := createRestore(f, f.a)
	_, err = rc.UpdateGatewayRestoreStatus(ctx, &pb.UpdateGatewayRestoreStatusRequest{Id: failedRestore.ID, Phase: gatewayRestores.PhaseFailed})
	Expect(err).NotTo(HaveOccurred())
	_, err = rc.UpdateGatewayRestoreStatus(ctx, &pb.UpdateGatewayRestoreStatusRequest{Id: failedRestore.ID, Phase: gatewayRestores.PhaseFailed})
	expectRejected(err, gatewayRestores.PhaseFailed, gatewayRestores.PhaseFailed)
}

// The structured restore progress round-trips through gRPC and REST, and the
// API server keeps it consistent: completed_steps stays in 0..5 and never goes
// back, and only a Failed restore can hold its gateway.
func TestGatewayRestoreProgressFields(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	f := newRestoreFixture(t, true)
	restore := createRestore(f, f.a)
	rc := restoreClient(t, h)
	ctx := context.Background()
	setPhase(rc, restore.ID, gatewayRestores.PhaseRestoring)
	steps := func(n int32) *int32 { return &n }
	update := func(req *pb.UpdateGatewayRestoreStatusRequest) (*pb.GatewayRestore, error) {
		req.Id = restore.ID
		resp, err := rc.UpdateGatewayRestoreStatus(ctx, req)
		return resp.GetGatewayRestore(), err
	}

	got, err := update(&pb.UpdateGatewayRestoreStatusRequest{Phase: gatewayRestores.PhaseRestoring, CompletedSteps: steps(3)})
	Expect(err).NotTo(HaveOccurred())
	Expect(got.GetCompletedSteps()).To(Equal(int32(3)))
	_, err = update(&pb.UpdateGatewayRestoreStatusRequest{Phase: gatewayRestores.PhaseRestoring, CompletedSteps: steps(2)})
	Expect(status.Code(err)).To(Equal(codes.FailedPrecondition), "completed_steps went back: %v", err)
	_, err = update(&pb.UpdateGatewayRestoreStatusRequest{Phase: gatewayRestores.PhaseRestoring, CompletedSteps: steps(6)})
	Expect(status.Code(err)).To(Equal(codes.InvalidArgument), "completed_steps out of range: %v", err)
	holds := true
	_, err = update(&pb.UpdateGatewayRestoreStatusRequest{Phase: gatewayRestores.PhaseRestoring, HoldsGateway: &holds})
	Expect(status.Code(err)).To(Equal(codes.InvalidArgument), "a Restoring restore cannot hold its gateway: %v", err)

	started := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	got, err = update(&pb.UpdateGatewayRestoreStatusRequest{Phase: gatewayRestores.PhaseChecking, CompletedSteps: steps(5), CheckingStartedAt: timestamppb.New(started)})
	Expect(err).NotTo(HaveOccurred())
	Expect(got.GetCheckingStartedAt().AsTime()).To(BeTemporally("==", started))
	got, err = update(&pb.UpdateGatewayRestoreStatusRequest{Phase: gatewayRestores.PhaseFailed, HoldsGateway: &holds})
	Expect(err).NotTo(HaveOccurred())
	Expect(got.GetHoldsGateway()).To(BeTrue())
	Expect(got.GetCompletedSteps()).To(Equal(int32(5)), "an update without completed_steps keeps it")

	rest := h.NewAuthenticatedContext(h.NewRandAccount())
	presented, _, err := client.DefaultAPI.GetGatewayRestore(rest, restore.ID).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(presented.GetCompletedSteps()).To(Equal(int32(5)))
	Expect(presented.GetCheckingStartedAt()).To(BeTemporally("==", started))
	Expect(presented.GetHoldsGateway()).To(BeTrue())
}
