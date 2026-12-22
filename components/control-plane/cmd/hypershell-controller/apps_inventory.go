package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/openshift-online/hypershell/components/control-plane/internal/appsinventory"
)

func runAppsInventory() bool {
	if len(os.Args) < 2 || os.Args[1] != "apps-inventory" {
		return false
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	if len(os.Args) != 2 || appsinventory.Run(ctx) != nil {
		slog.Error("Application inventory startup or serving failed")
		os.Exit(1)
	}
	return true
}
