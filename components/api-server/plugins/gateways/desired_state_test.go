package gateways

import (
	"strings"
	"testing"
)

func strPtr(s string) *string { return &s }

// jsonb round-trips reorder keys and add spacing; that must not count as a
// desired-state change or generation is bumped on every control-plane write.
func TestDesiredStateChangedIgnoresJSONNormalization(t *testing.T) {
	stored := &Gateway{
		Oidc:  strPtr(`{"issuer": "https://kc/realms/x", "audience": "a", "jwks_ttl": 3600}`),
		Route: strPtr(`{"host": "a.example.com"}`),
	}
	written := &Gateway{
		Oidc:  strPtr(`{"audience":"a","issuer":"https://kc/realms/x","jwks_ttl":3600}`),
		Route: strPtr(`{"host":"a.example.com"}`),
	}
	if desiredStateChanged(stored, written) {
		t.Fatal("semantically equal oidc/route reported as a desired-state change")
	}

	written.Oidc = strPtr(`{"audience":"b","issuer":"https://kc/realms/x","jwks_ttl":3600}`)
	if !desiredStateChanged(stored, written) {
		t.Fatal("changed oidc audience not reported as a desired-state change")
	}

	written.Oidc = nil
	if !desiredStateChanged(stored, written) {
		t.Fatal("cleared oidc not reported as a desired-state change")
	}
}

// A workspace_mode change is a desired-spec change: it flips the namespace
// topology the control plane provisions, so it must advance generation and
// re-open the convergence gate. (The service funnel rejects such a change
// before it is written; this guards the comparison itself.)
func TestDesiredStateChangedWorkspaceMode(t *testing.T) {
	stored := &Gateway{WorkspaceMode: strPtr("shared")}
	written := &Gateway{WorkspaceMode: strPtr("managed")}
	if !desiredStateChanged(stored, written) {
		t.Fatal("changed workspace_mode not reported as a desired-state change")
	}
	if desiredStateChanged(written, &Gateway{WorkspaceMode: strPtr("managed")}) {
		t.Fatal("unchanged workspace_mode reported as a desired-state change")
	}
}

// A changed target_bundle (including only its #token) is desired state and
// advances generation; deployed_bundle is observed and never does.
// Verifies: PLAT-DATA-33.01, PLAT-DATA-33.05, PLAT-DATA-34.01
func TestDesiredStateChangedTargetAndDeployedBundle(t *testing.T) {
	if !desiredStateChanged(&Gateway{}, &Gateway{TargetBundle: strPtr("b2")}) {
		t.Fatal("first target_bundle not reported as a desired-state change")
	}
	if !desiredStateChanged(&Gateway{TargetBundle: strPtr("b1#1")}, &Gateway{TargetBundle: strPtr("b1#2")}) {
		t.Fatal("new reapply token not reported as a desired-state change")
	}
	if desiredStateChanged(&Gateway{TargetBundle: strPtr("b1")}, &Gateway{TargetBundle: strPtr("b1")}) {
		t.Fatal("unchanged target_bundle reported as a change")
	}
	if desiredStateChanged(&Gateway{}, &Gateway{DeployedBundle: strPtr("bundle-1")}) {
		t.Fatal("deployed_bundle reported as a desired-state change")
	}
}

// A change of a gateway's own allowed_pod_labels is desired state: it re-renders
// that gateway's gateway.toml at its next pass, so it must advance generation.
// A gateway that never sets the field is left alone (no generation bump, no
// re-render), which is what keeps the deployment-wide setting's gateways
// unchanged when the field is added.
// Verifies: PLAT-DATA-47.01, PLAT-DATA-47.04
func TestDesiredStateChangedAllowedPodLabels(t *testing.T) {
	if !desiredStateChanged(&Gateway{}, &Gateway{AllowedPodLabels: encodeAllowedPodLabels([]string{"openclaw.dev/*"})}) {
		t.Fatal("first allowed_pod_labels not reported as a desired-state change")
	}
	if !desiredStateChanged(
		&Gateway{AllowedPodLabels: encodeAllowedPodLabels([]string{"openclaw.dev/*"})},
		&Gateway{AllowedPodLabels: encodeAllowedPodLabels([]string{"openclaw.dev/*", "app.kubernetes.io/name"})},
	) {
		t.Fatal("added allowed_pod_labels entry not reported as a desired-state change")
	}
	if !desiredStateChanged(
		&Gateway{AllowedPodLabels: encodeAllowedPodLabels([]string{"openclaw.dev/*"})},
		&Gateway{},
	) {
		t.Fatal("cleared allowed_pod_labels not reported as a desired-state change")
	}
	if desiredStateChanged(&Gateway{}, &Gateway{}) {
		t.Fatal("a gateway with no allowed_pod_labels reported as changed")
	}
	stored := &Gateway{AllowedPodLabels: encodeAllowedPodLabels([]string{"openclaw.dev/*"})}
	if desiredStateChanged(stored, &Gateway{AllowedPodLabels: encodeAllowedPodLabels([]string{"openclaw.dev/*"})}) {
		t.Fatal("unchanged allowed_pod_labels reported as a change")
	}
}

// source_commit_sha is server-owned import metadata, not desired state: a change
// of it alone never advances generation.
// Verifies: PLAT-DATA-11.08, PLAT-DATA-23
func TestDesiredStateChangedIgnoresSourceCommit(t *testing.T) {
	c1, c2 := strings.Repeat("c1", 20), strings.Repeat("c2", 20)
	if desiredStateChanged(&Gateway{}, &Gateway{SourceCommitSha: &c1}) {
		t.Fatal("first source_commit_sha reported as a desired-state change")
	}
	if desiredStateChanged(&Gateway{SourceCommitSha: &c1}, &Gateway{SourceCommitSha: &c2}) {
		t.Fatal("changed source_commit_sha reported as a desired-state change")
	}
}

// source_path is server-owned import metadata, not desired state: a change of it
// alone, or of it together with source_commit_sha, never advances generation.
// Verifies: PLAT-DATA-11.09, PLAT-DATA-23
func TestDesiredStateChangedIgnoresSourcePath(t *testing.T) {
	p1, p2 := ".hypershell/base/gateway.yaml", ".hypershell/moved/gateway.yaml"
	c1, c2 := strings.Repeat("c1", 20), strings.Repeat("c2", 20)
	if desiredStateChanged(&Gateway{}, &Gateway{SourcePath: &p1}) {
		t.Fatal("first source_path reported as a desired-state change")
	}
	if desiredStateChanged(&Gateway{SourcePath: &p1}, &Gateway{SourcePath: &p2}) {
		t.Fatal("changed source_path reported as a desired-state change")
	}
	if desiredStateChanged(&Gateway{SourcePath: &p1, SourceCommitSha: &c1}, &Gateway{SourcePath: &p2, SourceCommitSha: &c2}) {
		t.Fatal("changed source_path and source_commit_sha reported as a desired-state change")
	}
}
