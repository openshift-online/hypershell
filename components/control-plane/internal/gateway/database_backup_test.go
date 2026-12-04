package gateway

import (
	"context"
	"testing"
)

func TestGatewayDatabaseRole(t *testing.T) {
	if got := GatewayDatabaseRole("2ABC"); got != "gw_2abc" {
		t.Fatalf("role %q", got)
	}
}

func TestOpenGatewayDatabaseRequiresInputs(t *testing.T) {
	ctx := context.Background()
	if _, release, err := OpenGatewayDatabase(ctx, DatabaseConfig{AdminCredentialsDir: t.TempDir()}, ""); err == nil || release == nil {
		t.Fatal("want an error and a non-nil release for an empty gateway ID")
	}
	if _, release, err := OpenGatewayDatabase(ctx, DatabaseConfig{AdminCredentialsDir: t.TempDir()}, "gw1"); err == nil || release == nil {
		t.Fatal("want an error and a non-nil release for missing admin credentials")
	}
	if _, err := GatewayDatabaseExists(ctx, DatabaseConfig{AdminCredentialsDir: t.TempDir()}, "gw1"); err == nil {
		t.Fatal("want an error for missing admin credentials")
	}
}
