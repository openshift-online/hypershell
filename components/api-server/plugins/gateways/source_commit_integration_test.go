package gateways_test

import (
	"context"
	"strings"
	"testing"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

// TestGatewayReplaceSourceCommitOnlyKeepsGeneration proves an import write whose
// only change is source_commit_sha persists the new commit and does not advance
// generation: the source commit is server-owned, not desired state.
// Verifies: PLAT-DATA-11.08, PLAT-DATA-23
func TestGatewayReplaceSourceCommitOnlyKeepsGeneration(t *testing.T) {
	test.RegisterIntegration(t)

	gatewayService := gateways.Service(&environments.Environment().Services)
	created, err := gatewayService.Create(controlPlaneWriteContext(), &gateways.Gateway{
		Name:      "source-commit-generation",
		ClusterId: "test-cluster_id",
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(created.SourceCommitSha).To(BeNil(), "a direct create has no source commit")

	importCtx := rbac.WithGatewayWriterKind(context.Background(), rbac.GatewayWriterImport)
	for _, commit := range []string{strings.Repeat("c1", 20), strings.Repeat("c2", 20)} {
		current, svcErr := gatewayService.Get(context.Background(), created.ID)
		Expect(svcErr).To(BeNil())
		next := *current
		next.SourceCommitSha = &commit
		updated, svcErr := gatewayService.Replace(importCtx, &next)
		Expect(svcErr).To(BeNil(), "a source-commit-only import write must be accepted")
		Expect(updated.Generation).To(Equal(created.Generation), "a source-commit-only change must not advance generation")

		stored, svcErr := gatewayService.Get(context.Background(), created.ID)
		Expect(svcErr).To(BeNil())
		Expect(stored.SourceCommitSha).NotTo(BeNil())
		Expect(*stored.SourceCommitSha).To(Equal(commit))
		Expect(stored.Generation).To(Equal(created.Generation))
	}
}

// TestGatewayReplaceSourcePathOnlyKeepsGeneration proves an import write whose
// only change is source_path (a moved declaration file) persists the new path and
// does not advance generation: the source path is server-owned, not desired state.
// Verifies: PLAT-DATA-11.09, PLAT-DATA-23
func TestGatewayReplaceSourcePathOnlyKeepsGeneration(t *testing.T) {
	test.RegisterIntegration(t)

	gatewayService := gateways.Service(&environments.Environment().Services)
	created, err := gatewayService.Create(controlPlaneWriteContext(), &gateways.Gateway{
		Name:      "source-path-generation",
		ClusterId: "test-cluster_id",
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(created.SourcePath).To(BeNil(), "a direct create has no source path")

	importCtx := rbac.WithGatewayWriterKind(context.Background(), rbac.GatewayWriterImport)
	for _, path := range []string{".hypershell/base/gateway.yaml", ".hypershell/moved/gateway.yaml", ""} {
		current, svcErr := gatewayService.Get(context.Background(), created.ID)
		Expect(svcErr).To(BeNil())
		next := *current
		next.SourcePath = &path
		updated, svcErr := gatewayService.Replace(importCtx, &next)
		Expect(svcErr).To(BeNil(), "a source-path-only import write must be accepted")
		Expect(updated.Generation).To(Equal(created.Generation), "a source-path-only change must not advance generation")

		stored, svcErr := gatewayService.Get(context.Background(), created.ID)
		Expect(svcErr).To(BeNil())
		Expect(stored.SourcePath).NotTo(BeNil())
		Expect(*stored.SourcePath).To(Equal(path))
		Expect(stored.Generation).To(Equal(created.Generation))
	}
}
