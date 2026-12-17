package prober

import (
	"context"
	"fmt"
)

// Run loads the prober configuration from the environment (OBS-PRB-08) and runs
// the probe loops and metrics endpoint until ctx is cancelled. It is the entry
// point for the control-plane `probe` subcommand (OBS-PRB-10) and never touches
// the reconciler, its watch streams, gateway database provisioning, or Helm
// gateway management.
//
// A configuration error (Config.Validate, OBS-PRB-13) is returned before any
// loop starts, so the process exits non-zero with an error that names the
// setting.
func Run(ctx context.Context) error {
	cfg := Load()
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("prober refused to start: %w", err)
	}
	return New(cfg).Run(ctx)
}
