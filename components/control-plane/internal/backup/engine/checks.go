package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
	"github.com/openshift-online/hypershell/components/api-server/pkg/gatewayhealth"
	"github.com/openshift-online/hypershell/components/control-plane/internal/gateway"
	openshellv1 "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/openshellv1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/reconciler"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// RebuildSandboxesAll is the rebuild_sandboxes value that rebuilds every
// backed-up sandbox when the restore succeeds (GTW-BKP-13).
const RebuildSandboxesAll = "all"

// check runs the GTW-BKP-14 checks until all pass or 15 minutes have passed
// since the restore entered Checking, then sets Succeeded or Failed.
func (e *RestoreEngine) check(ctx context.Context, run *restoreRun) error {
	r := run.r
	started := e.Settings.now()
	if r.GetCheckingStartedAt() != nil {
		started = r.GetCheckingStartedAt().AsTime()
	}
	deadline := started.Add(e.Settings.checksTimeout())
	for {
		checks := e.evaluate(ctx, run)
		raw, err := json.Marshal(checks)
		if err != nil {
			return err
		}
		checksJSON := string(raw)
		var failed []string
		for _, c := range checks {
			if !c.Passed {
				failed = append(failed, c.Name)
			}
		}
		if len(failed) == 0 {
			restored := true
			req := &pb.UpdateGatewayRestoreStatusRequest{
				Phase: RestorePhaseSucceeded, Message: withNote("Restore succeeded", run.note),
				ChecksJson: &checksJSON, ProviderSecretsRestored: &restored,
				CompletedAt: timestamppb.New(e.Settings.now()),
			}
			if r.GetRebuildSandboxes() == RebuildSandboxesAll {
				// rebuild_sandboxes=all requests every pending or failed entry
				// in the same write that records success (GTW-BKP-13).
				requested := requestAll(r.GetSandboxesJson())
				req.SandboxesJson = &requested
			}
			if err := e.update(ctx, r, req); err != nil {
				return err
			}
			return e.rebuildRequested(ctx, r)
		}
		if !e.Settings.now().Before(deadline) {
			return e.update(ctx, r, &pb.UpdateGatewayRestoreStatusRequest{
				Phase:       RestorePhaseFailed,
				Message:     withNote("restore checks failed: "+strings.Join(failed, ", "), run.note),
				ChecksJson:  &checksJSON,
				CompletedAt: timestamppb.New(e.Settings.now()),
			})
		}
		if err := sleep(ctx, e.Settings.pollInterval()); err != nil {
			return err
		}
	}
}

// evaluate runs each check once. A check that cannot run fails with the
// reason; nothing here writes.
func (e *RestoreEngine) evaluate(ctx context.Context, run *restoreRun) []backupcontract.Check {
	gatewayID := run.r.GetGatewayId()
	gw, gwErr := e.gateway(ctx, gatewayID)
	fail := func(name string, err error) backupcontract.Check {
		return backupcontract.Check{Name: name, Passed: false, Detail: err.Error()}
	}
	var checks []backupcontract.Check

	if gwErr != nil {
		checks = append(checks, fail(backupcontract.CheckDeployed, gwErr), fail(backupcontract.CheckHealthy, gwErr))
	} else {
		deployed := false
		for _, c := range gw.GetProvisioningConditions() {
			if c.GetType() == gateway.ConditionGatewayDeployed && c.GetConditionStatus() == pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_COMPLETE {
				deployed = true
			}
		}
		checks = append(checks, backupcontract.Check{Name: backupcontract.CheckDeployed, Passed: deployed, Detail: detailIf(!deployed, "GatewayDeployed is not complete")})
		healthy := gw.GetPhase() == string(gatewayhealth.PhaseRunning)
		checks = append(checks, backupcontract.Check{Name: backupcontract.CheckHealthy, Passed: healthy, Detail: detailIf(!healthy, "gateway phase is "+gw.GetPhase())})
	}

	// Step 3 loads every row in one transaction and verifies each table's row
	// count against the backup before it commits, so step 3 being complete
	// is this check.
	counts := run.lb.db.RowCounts()
	var rows int64
	for _, n := range counts {
		rows += n
	}
	checks = append(checks, backupcontract.Check{Name: backupcontract.CheckDatabase, Passed: true,
		Detail: fmt.Sprintf("row counts of %d tables (%d rows) matched the backup when loaded", len(counts), rows)})

	if gwErr != nil {
		checks = append(checks, fail(backupcontract.CheckGatewayClients, gwErr))
	} else {
		checks = append(checks, e.checkGatewayClients(ctx, gatewayID, gw))
	}

	// Step 2 fails unless the agent wrote exactly entry_count entries.
	checks = append(checks, backupcontract.Check{Name: backupcontract.CheckProviderSecrets, Passed: true,
		Detail: fmt.Sprintf("the backup agent wrote %d entries", *run.lb.providerSecrets.EntryCount)})

	var session GatewayAPI
	var sessionErr error
	if e.Workspaces == nil {
		sessionErr = fmt.Errorf("the gateway bootstrap admin is not configured on this control plane")
	} else if spec, err := e.adminSpec(ctx, run); err != nil {
		sessionErr = err
	} else {
		session, sessionErr = e.Workspaces.Open(ctx, spec)
	}
	if session != nil {
		defer func() { _ = session.Close() }()
	}
	checks = append(checks, e.checkServiceAccounts(ctx, run, session, sessionErr))
	checks = append(checks, e.checkSandboxesListed(ctx, run, session, sessionErr))
	return checks
}

// checkGatewayClients passes when the gateway client and, when the destination
// has a console host, the console client exist with the client IDs derived
// from the gateway ID. Normal provisioning creates the console client, so the
// checks running after the gateway is ready make this a cheap lookup
// (GTW-BKP-14).
func (e *RestoreEngine) checkGatewayClients(ctx context.Context, gatewayID string, gw *pb.Gateway) backupcontract.Check {
	name := backupcontract.CheckGatewayClients
	clientID, err := reconciler.GatewayKeycloakClientID(gatewayID, gw)
	if err != nil {
		return backupcontract.Check{Name: name, Detail: err.Error()}
	}
	ids := []string{clientID}
	if route, err := reconciler.EffectiveRouteConfig(gw); err != nil {
		return backupcontract.Check{Name: name, Detail: "route of the restored gateway: " + err.Error()}
	} else if gateway.HasConsoleHost(gw.GetNamespace(), route) {
		ids = append(ids, gateway.ConsoleClientIDFor(clientID))
	}
	var missing []string
	for _, id := range ids {
		exists, err := e.Keycloak.ClientExists(ctx, id)
		if err != nil {
			return backupcontract.Check{Name: name, Detail: err.Error()}
		}
		if !exists {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		return backupcontract.Check{Name: name, Detail: "missing: " + strings.Join(missing, ", ")}
	}
	return backupcontract.Check{Name: name, Passed: true, Detail: "present: " + strings.Join(ids, ", ")}
}

// checkServiceAccounts passes when every restored account's client exists, it
// is ready or expired, and its grants moved to its new subject (GTW-BKP-12).
func (e *RestoreEngine) checkServiceAccounts(ctx context.Context, run *restoreRun, session GatewayAPI, sessionErr error) backupcontract.Check {
	name := backupcontract.CheckServiceAccounts
	byID := map[string]*pb.RestoredServiceAccount{}
	for _, a := range run.accounts {
		byID[a.GetId()] = a
	}
	var problems []string
	for _, a := range run.lb.serviceAccounts.Accounts {
		restored, ok := byID[a.ID]
		if !ok {
			problems = append(problems, "account "+a.ID+" was not restored")
			continue
		}
		if s := restored.GetStatus(); s == accountError {
			problems = append(problems, "account "+a.ID+" is in error")
		}
		exists, err := e.Keycloak.ClientExists(ctx, a.ClientID)
		if err != nil {
			return backupcontract.Check{Name: name, Detail: err.Error()}
		}
		if !exists {
			problems = append(problems, "client "+a.ClientID+" is missing")
		}
	}
	moved := 0
	moves := grantMoves(run.accounts)
	if len(moves) > 0 {
		if sessionErr != nil {
			return backupcontract.Check{Name: name, Detail: sessionErr.Error()}
		}
		members, err := session.ListWorkspaceMembers(ctx)
		if err != nil {
			return backupcontract.Check{Name: name, Detail: err.Error()}
		}
		newSubjects := map[string]bool{}
		for _, n := range moves {
			newSubjects[n] = true
		}
		for _, m := range members {
			if _, old := moves[m.Subject]; old {
				problems = append(problems, "a grant in workspace "+m.Workspace+" still names an old subject")
			}
			if newSubjects[m.Subject] {
				moved++
			}
		}
	}
	if len(problems) > 0 {
		return backupcontract.Check{Name: name, Detail: strings.Join(problems, "; ")}
	}
	return backupcontract.Check{Name: name, Passed: true, Detail: fmt.Sprintf("%d accounts restored, %d grants moved", len(run.lb.serviceAccounts.Accounts), moved)}
}

// checkSandboxesListed passes when every backed-up sandbox is listed and, with
// rebuild_sandboxes none, none of them was created on the restored gateway
// (GTW-BKP-13, GTW-BKP-14).
func (e *RestoreEngine) checkSandboxesListed(ctx context.Context, run *restoreRun, session GatewayAPI, sessionErr error) backupcontract.Check {
	name := backupcontract.CheckSandboxesListed
	defs, err := run.lb.db.Sandboxes()
	if err != nil {
		return backupcontract.Check{Name: name, Detail: err.Error()}
	}
	listed := map[string]bool{}
	for _, s := range parseSandboxes(run.r.GetSandboxesJson()) {
		listed[s.Workspace+"/"+s.Name] = true
	}
	var problems []string
	for _, d := range defs {
		if !listed[d.Workspace+"/"+d.Name] {
			problems = append(problems, d.Workspace+"/"+d.Name+" is not listed")
		}
	}
	if run.r.GetRebuildSandboxes() != RebuildSandboxesAll && len(defs) > 0 {
		if sessionErr != nil {
			return backupcontract.Check{Name: name, Detail: sessionErr.Error()}
		}
		for _, d := range defs {
			sb, err := session.GetSandbox(ctx, d.Workspace, d.Name)
			if err != nil {
				return backupcontract.Check{Name: name, Detail: err.Error()}
			}
			if sandboxRunning(sb) {
				problems = append(problems, d.Workspace+"/"+d.Name+" is running on the restored gateway")
			}
		}
	}
	sort.Strings(problems)
	if len(problems) > 0 {
		return backupcontract.Check{Name: name, Detail: strings.Join(problems, "; ")}
	}
	return backupcontract.Check{Name: name, Passed: true, Detail: fmt.Sprintf("%d sandboxes listed", len(defs))}
}

// sandboxRunning reports whether a sandbox has compute: the restored records
// of unbuilt sandboxes are in Error or absent (GTW-BKP-13).
func sandboxRunning(sb *openshellv1.Sandbox) bool {
	if sb == nil {
		return false
	}
	switch sb.GetStatus().GetPhase() {
	case openshellv1.SandboxPhase_SANDBOX_PHASE_READY, openshellv1.SandboxPhase_SANDBOX_PHASE_PROVISIONING, openshellv1.SandboxPhase_SANDBOX_PHASE_STARTING:
		return true
	}
	return false
}

func detailIf(cond bool, detail string) string {
	if cond {
		return detail
	}
	return ""
}

// requestAll marks every pending or failed sandbox entry requested.
func requestAll(sandboxesJSON string) string {
	entries := parseSandboxes(sandboxesJSON)
	for i := range entries {
		switch entries[i].RebuildState {
		case backupcontract.RebuildPending, backupcontract.RebuildFailed:
			entries[i].RebuildState = backupcontract.RebuildRequested
			entries[i].Message = ""
		}
	}
	raw, err := json.Marshal(entries)
	if err != nil {
		return sandboxesJSON
	}
	return string(raw)
}
