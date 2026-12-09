package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
	"github.com/openshift-online/hypershell/components/control-plane/internal/backup/gatewaydb"
	datamodelv1 "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/datamodelv1"
	openshellv1 "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/openshellv1"
	"google.golang.org/protobuf/proto"
)

// MessageBackupDeleted is the rebuild failure when the backup is gone
// (GTW-BKP-13).
const MessageBackupDeleted = "backup deleted"

// internalAnnotationPrefix marks gateway-owned annotations a rebuild leaves
// out (GTW-BKP-13 step 2).
const internalAnnotationPrefix = "internal.openshell.ai/"

// rebuildRequested rebuilds every sandbox entry in rebuild_state requested
// (or rebuilding, left by a restart) of a Succeeded restore (GTW-BKP-13).
func (e *RestoreEngine) rebuildRequested(ctx context.Context, r *pb.GatewayRestore) error {
	entries := parseSandboxes(r.GetSandboxesJson())
	var pending []int
	for i, s := range entries {
		if s.RebuildState == backupcontract.RebuildRequested || s.RebuildState == backupcontract.RebuildRebuilding {
			pending = append(pending, i)
		}
	}
	if len(pending) == 0 {
		return nil
	}
	if e.Settings.Store == nil || e.Settings.KEK == nil {
		return e.failEntries(ctx, r, entries, pending, e.Settings.storeNotConfigured())
	}
	// A deleted backup is detected by its missing manifest: the backup's
	// controller deletes the manifest before any other object (GTW-BKP-15).
	// The backup record is not read, because a control plane may read only its
	// own cluster's backups (GTW-BKP-03) and this restore may come from another.
	lb, err := loadBackup(ctx, e.Settings.Store, e.Settings.KEK, r.GetGatewayId(), r.GetBackupId())
	if err != nil {
		var ve *verifyError
		if errors.As(err, &ve) && errors.Is(err, errBackupMissing) {
			return e.failEntries(ctx, r, entries, pending, MessageBackupDeleted)
		}
		if errors.As(err, &ve) {
			return e.failEntries(ctx, r, entries, pending, "the backup failed verification: "+ve.Error())
		}
		return err
	}
	defs, err := lb.db.Sandboxes()
	if err != nil {
		return e.failEntries(ctx, r, entries, pending, "reading sandbox definitions: "+err.Error())
	}
	byName := map[string]gatewaydb.SandboxDefinition{}
	for _, d := range defs {
		byName[d.Workspace+"/"+d.Name] = d
	}
	run := &restoreRun{r: r, lb: lb}
	spec, err := e.adminSpec(ctx, run)
	if err != nil {
		return err
	}
	if e.Workspaces == nil {
		return e.failEntries(ctx, r, entries, pending, "the gateway bootstrap admin is not configured on this control plane")
	}
	session, err := e.Workspaces.Open(ctx, spec)
	if err != nil {
		return fmt.Errorf("open gateway session for sandbox rebuild: %w", err)
	}
	defer func() { _ = session.Close() }()

	for _, i := range pending {
		entries[i].RebuildState = backupcontract.RebuildRebuilding
		entries[i].Message = ""
		if err := e.writeSandboxes(ctx, r, entries); err != nil {
			return err
		}
		def, ok := byName[entries[i].Workspace+"/"+entries[i].Name]
		if !ok {
			entries[i].RebuildState = backupcontract.RebuildFailed
			entries[i].Message = "the sandbox is not in the backup"
		} else if err := e.rebuildOne(ctx, session, r.GetMetadata().GetId(), def); err != nil {
			entries[i].RebuildState = backupcontract.RebuildFailed
			entries[i].Message = err.Error()
		} else {
			entries[i].RebuildState = backupcontract.RebuildRebuilt
		}
		if err := e.writeSandboxes(ctx, r, entries); err != nil {
			return err
		}
	}
	return nil
}

// failEntries fails the requested entries idx with message. It moves them to
// rebuilding first, as a rebuild does: the API server keeps a requested entry
// requested when a write shows it pending or failed (a request the control
// plane had not seen yet), so a direct requested-to-failed write would be
// undone (GTW-BKP-13).
func (e *RestoreEngine) failEntries(ctx context.Context, r *pb.GatewayRestore, entries []backupcontract.Sandbox, idx []int, message string) error {
	moved := false
	for _, i := range idx {
		if entries[i].RebuildState != backupcontract.RebuildRebuilding {
			entries[i].RebuildState = backupcontract.RebuildRebuilding
			entries[i].Message = ""
			moved = true
		}
	}
	if moved {
		if err := e.writeSandboxes(ctx, r, entries); err != nil {
			return err
		}
	}
	for _, i := range idx {
		entries[i].RebuildState = backupcontract.RebuildFailed
		entries[i].Message = message
	}
	return e.writeSandboxes(ctx, r, entries)
}

func (e *RestoreEngine) writeSandboxes(ctx context.Context, r *pb.GatewayRestore, entries []backupcontract.Sandbox) error {
	raw, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	s := string(raw)
	return e.update(ctx, r, &pb.UpdateGatewayRestoreStatusRequest{Phase: r.GetPhase(), Message: r.GetMessage(), SandboxesJson: &s})
}

// rebuildOne deletes any sandbox with the same workspace and name, then
// creates it from its backed-up definition (GTW-BKP-13 steps 1 and 2).
func (e *RestoreEngine) rebuildOne(ctx context.Context, session GatewayAPI, restoreID string, def gatewaydb.SandboxDefinition) error {
	if err := session.DeleteSandbox(ctx, def.Workspace, def.Name); err != nil {
		return err
	}
	deadline := e.Settings.now().Add(e.Settings.sandboxTimeout())
	for {
		sb, err := session.GetSandbox(ctx, def.Workspace, def.Name)
		if err != nil {
			return err
		}
		if sb == nil {
			break
		}
		if e.Settings.now().After(deadline) {
			return fmt.Errorf("the old sandbox %s/%s was not removed within %s", def.Workspace, def.Name, e.Settings.sandboxTimeout())
		}
		if err := sleep(ctx, e.Settings.pollInterval()); err != nil {
			return err
		}
	}
	return session.CreateSandbox(ctx, RebuildRequest(restoreID, def))
}

// RebuildRequest is the CreateSandbox request that recreates a backed-up
// sandbox: same workspace, name, labels, annotations, and service exposures,
// and the stored resolved spec, without the gateway-owned
// provider_attachment_epoch, internal.openshell.ai/ annotations, or the
// workload_template name (GTW-BKP-13 step 2).
func RebuildRequest(restoreID string, def gatewaydb.SandboxDefinition) *openshellv1.CreateSandboxRequest {
	var spec *openshellv1.SandboxSpec
	if def.Sandbox.GetSpec() != nil {
		spec = proto.Clone(def.Sandbox.GetSpec()).(*openshellv1.SandboxSpec)
		spec.ProviderAttachmentEpoch = ""
	}
	labels := map[string]string{}
	for k, v := range def.Sandbox.GetMetadata().GetLabels() {
		labels[k] = v
	}
	annotations := map[string]string{}
	for k, v := range def.Sandbox.GetMetadata().GetAnnotations() {
		if strings.HasPrefix(k, internalAnnotationPrefix) {
			continue
		}
		annotations[k] = v
	}
	var exposures []*openshellv1.SandboxServiceExposure
	for _, svc := range def.Services {
		exposures = append(exposures, &openshellv1.SandboxServiceExposure{
			Service: svc.GetName(), TargetPort: svc.GetTargetPort(), AuthorizationMode: svc.GetAuthorizationMode(),
		})
	}
	return &openshellv1.CreateSandboxRequest{
		WorkspaceScope:   &datamodelv1.WorkspaceSelector{Selection: &datamodelv1.WorkspaceSelector_Workspace{Workspace: def.Workspace}},
		Spec:             spec,
		Name:             def.Name,
		Labels:           labels,
		Annotations:      annotations,
		ServiceExposures: exposures,
		RequestId:        rebuildRequestID(restoreID, def.Workspace, def.Name),
	}
}

// rebuildRequestID is a stable nonzero UUID so a retried create replays.
func rebuildRequestID(parts ...string) string {
	sum := sha256.Sum256([]byte("hypershell:sandbox-rebuild:" + strings.Join(parts, "\x00")))
	raw := sum[:16]
	raw[6] = (raw[6] & 0x0f) | 0x50
	raw[8] = (raw[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16])
}
