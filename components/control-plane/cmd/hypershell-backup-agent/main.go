// Command hypershell-backup-agent is the gateway backup agent
// (specs/platform/gateway-backup-restore.spec.md, GTW-BKP-06). The controller
// runs it as a Job in one gateway's namespace to read or write that gateway's
// provider secrets and seal or open them under the agent root key. It writes
// only counts, sizes, digests, and the wrapped data key to its termination
// message; provider secret values never leave memory.
package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/backup"
	"github.com/openshift-online/hypershell/components/control-plane/internal/backup/agent"
	"github.com/openshift-online/hypershell/components/control-plane/internal/logging"
)

func main() {
	os.Exit(run())
}

func run() int {
	level, levelErr := logging.ParseLevel(os.Getenv("HYPERSHELL_LOG_LEVEL"))
	format, formatErr := logging.ParseFormat(os.Getenv("HYPERSHELL_LOG_FORMAT"))
	if os.Getenv("HYPERSHELL_LOG_FORMAT") == "" {
		format = "json"
		formatErr = nil
	}
	logging.Install(os.Stderr, level, format)
	if levelErr != nil {
		slog.Warn("invalid HYPERSHELL_LOG_LEVEL; using default", "error", levelErr)
	}
	if formatErr != nil {
		slog.Warn("invalid HYPERSHELL_LOG_FORMAT; using default", "error", formatErr)
	}

	terminationLog := os.Getenv(agent.EnvTerminationLog)
	if terminationLog == "" {
		terminationLog = agent.DefaultTerminationLog
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 9*time.Minute)
	defer cancel()

	cfg, err := agent.ConfigFromEnv(os.Getenv)
	var report backup.AgentReport
	if err != nil {
		report = backup.AgentReport{Mode: cfg.Mode, FailedCheck: agent.CheckConfig, Error: err.Error()}
	} else {
		report, err = agent.Run(ctx, cfg)
	}

	outcome := "succeeded"
	if err != nil {
		outcome = "failed: " + report.FailedCheck
	}
	backup.AuditAgent(ctx, cfg.Mode, backup.AuditFields{
		ID: cfg.RecordID, GatewayID: cfg.GatewayID, ClusterID: cfg.ClusterID, Outcome: outcome,
	}, report.EntryCount)

	raw, mErr := json.Marshal(report)
	if mErr == nil {
		if wErr := os.WriteFile(terminationLog, raw, 0o644); wErr != nil {
			slog.Error("write termination message", "error", wErr)
		}
	}
	if err != nil {
		slog.Error("backup agent failed", "mode", cfg.Mode, "failed_check", report.FailedCheck, "error", report.Error)
		return 1
	}
	slog.Info("backup agent finished", "mode", cfg.Mode, "entry_count", report.EntryCount, "entries_written", report.EntriesWritten)
	return 0
}
