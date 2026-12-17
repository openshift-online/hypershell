package helm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"sigs.k8s.io/yaml"
)

// ShellClient executes Helm operations by shelling out to the helm CLI binary.
// This approach avoids Go dependency conflicts between the Helm SDK and our k8s packages.
type ShellClient struct {
	// HelmBinary is the path to the helm CLI executable (defaults to "helm")
	HelmBinary string
	// ChartPath is the path to the Helm chart archive or directory
	ChartPath string
	// ReleaseSecrets reads Helm's release records, which hold the deployed
	// chart (OSG-SVCX-03). Without it no configuration-only change is proven.
	ReleaseSecrets ReleaseSecretReader

	// routingDecisions holds the gateway service routing value the reconciler
	// decided for each managed gateway namespace (OSG-SVXT-01).
	routingMu              sync.Mutex
	routingDecisions       map[string]bool
	requireRoutingDecision bool
}

// ReleaseName is the name of the Helm release for a gateway.
const ReleaseName = "openshell-gateway"

// Install installs a new Helm release for a gateway.
// It returns an error if the install fails.
func (c *ShellClient) Install(ctx context.Context, namespace string, values map[string]interface{}) error {
	if err := c.applyServiceRoutingDecision(namespace, values); err != nil {
		return err
	}
	valuesFile, err := writeValuesFile(values)
	if err != nil {
		return fmt.Errorf("write values file: %w", err)
	}
	defer func() { _ = os.Remove(valuesFile) }()

	args := []string{
		"install", ReleaseName, c.ChartPath,
		"--namespace", namespace,
		"--create-namespace=false",
		"--wait=false",
		"--timeout", "5m",
		"--values", valuesFile,
	}

	cmd := exec.CommandContext(ctx, c.helmBinary(), args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("helm install %s in namespace %s: %w\nStderr: %s", ReleaseName, namespace, err, stderr.String())
	}

	slog.InfoContext(ctx, "Helm release installed", "release", ReleaseName, "namespace", namespace)
	return nil
}

// Uninstall uninstalls a Helm release for a gateway.
// It returns nil if the release does not exist (idempotent).
func (c *ShellClient) Uninstall(ctx context.Context, namespace string) error {
	args := []string{
		"uninstall", ReleaseName,
		"--namespace", namespace,
		"--wait=false",
		"--timeout", "5m",
	}

	cmd := exec.CommandContext(ctx, c.helmBinary(), args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		// Ignore "release not found" errors (idempotent)
		if strings.Contains(stderr.String(), "not found") {
			slog.InfoContext(ctx, "Helm release not found, already uninstalled", "release", ReleaseName, "namespace", namespace)
			return nil
		}
		return fmt.Errorf("helm uninstall %s in namespace %s: %w\nStderr: %s", ReleaseName, namespace, err, stderr.String())
	}

	slog.InfoContext(ctx, "Helm release uninstalled", "release", ReleaseName, "namespace", namespace)
	return nil
}

// ReleaseStatus represents the status of a Helm release.
type ReleaseStatus struct {
	Name      string
	Namespace string
	Status    string // deployed, failed, pending-install, etc.
	Revision  int
}

// GetReleaseStatus returns the status of a Helm release.
// It returns nil if the release does not exist.
func (c *ShellClient) GetReleaseStatus(ctx context.Context, namespace string) (*ReleaseStatus, error) {
	args := []string{
		"status", ReleaseName,
		"--namespace", namespace,
		"--output", "json",
	}

	cmd := exec.CommandContext(ctx, c.helmBinary(), args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		// Release not found
		if strings.Contains(stderr.String(), "not found") {
			return nil, nil
		}
		return nil, fmt.Errorf("helm status %s in namespace %s: %w\nStderr: %s", ReleaseName, namespace, err, stderr.String())
	}

	// Parse JSON output
	var result struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
		Info      struct {
			Status string `json:"status"`
		} `json:"info"`
		Version int `json:"version"`
	}

	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		return nil, fmt.Errorf("parse helm status output: %w\nOutput: %s", err, stdout.String())
	}

	return &ReleaseStatus{
		Name:      result.Name,
		Namespace: result.Namespace,
		Status:    result.Info.Status,
		Revision:  result.Version,
	}, nil
}

// Upgrade upgrades an existing Helm release.
// This is used to retry failed installs (status=failed or pending-install).
func (c *ShellClient) Upgrade(ctx context.Context, namespace string, values map[string]interface{}) error {
	if err := c.applyServiceRoutingDecision(namespace, values); err != nil {
		return err
	}
	valuesFile, err := writeValuesFile(values)
	if err != nil {
		return fmt.Errorf("write values file: %w", err)
	}
	defer func() { _ = os.Remove(valuesFile) }()

	args := []string{
		"upgrade", ReleaseName, c.ChartPath,
		"--namespace", namespace,
		"--reset-values",
		"--wait=false",
		"--timeout", "5m",
		"--values", valuesFile,
	}

	cmd := exec.CommandContext(ctx, c.helmBinary(), args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("helm upgrade %s in namespace %s: %w\nStderr: %s", ReleaseName, namespace, err, stderr.String())
	}

	slog.InfoContext(ctx, "Helm release upgraded", "release", ReleaseName, "namespace", namespace)
	return nil
}

// helmBinary returns the path to the helm binary.
func (c *ShellClient) helmBinary() string {
	if c.HelmBinary != "" {
		return c.HelmBinary
	}
	return "helm"
}

// writeValuesFile serializes a values map to a temporary YAML file and returns
// its path. The caller is responsible for removing the file when done.
func writeValuesFile(values map[string]interface{}) (string, error) {
	data, err := yaml.Marshal(values)
	if err != nil {
		return "", fmt.Errorf("marshal values to YAML: %w", err)
	}

	f, err := os.CreateTemp("", "helm-values-*.yaml")
	if err != nil {
		return "", fmt.Errorf("create temp values file: %w", err)
	}
	defer func() { _ = f.Close() }()

	if _, err := f.Write(data); err != nil {
		_ = os.Remove(f.Name())
		return "", fmt.Errorf("write values file: %w", err)
	}

	return f.Name(), nil
}

// VerifyHelmAvailable checks if the helm binary is available.
// It returns an error if helm is not found or if the version is too old.
func VerifyHelmAvailable(ctx context.Context, helmBinary string) error {
	cmd := exec.CommandContext(ctx, helmBinary, "version", "--short")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("helm binary not found in PATH or failed to execute: %w\nStderr: %s", err, stderr.String())
	}

	version := strings.TrimSpace(stdout.String())
	slog.InfoContext(ctx, "Helm version detected", "version", version)

	// Basic check: version should contain "v3"
	if !strings.Contains(version, "v3") {
		slog.WarnContext(ctx, "Helm version may be incompatible, expected v3.x", "version", version)
	}

	return nil
}

// WaitForHelmReady waits for a Helm release to reach a ready state.
// This is a helper for testing and may be used in the reconciler for synchronous operations.
func (c *ShellClient) WaitForHelmReady(ctx context.Context, namespace string, timeout time.Duration) error {
	deadline := time.After(timeout)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline:
			return fmt.Errorf("timeout waiting for helm release %s in namespace %s", ReleaseName, namespace)
		case <-ticker.C:
			status, err := c.GetReleaseStatus(ctx, namespace)
			if err != nil {
				slog.WarnContext(ctx, "Failed to check helm release status", "error", err)
				continue
			}
			if status == nil {
				return fmt.Errorf("helm release %s not found in namespace %s", ReleaseName, namespace)
			}
			if status.Status == "deployed" {
				return nil
			}
			if status.Status == "failed" {
				return fmt.Errorf("helm release %s in namespace %s is in failed state", ReleaseName, namespace)
			}
		}
	}
}
