package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/openshift-online/hypershell/components/control-plane/internal/appsverifier"
)

func runAppsVerifier() bool {
	if len(os.Args) < 2 || os.Args[1] != "apps-verifier" {
		return false
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	if len(os.Args) != 2 || appsverifier.Run(ctx) != nil {
		slog.Error("Application verifier startup or serving failed")
		os.Exit(1)
	}
	return true
}
