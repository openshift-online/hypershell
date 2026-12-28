package rbac

import (
	"context"
	"fmt"
	"log/slog"

	pkgrbac "github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/plugins/ciTrusts"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/hypershell/components/api-server/plugins/managedClusters"
	"github.com/openshift-online/hypershell/components/api-server/plugins/repositories"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	"github.com/openshift-online/hypershell/components/api-server/plugins/users"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

// managedClusterResolver adapts the managedClusters service to the caller
// binding's subject -> registered cluster id lookup.
type managedClusterResolver struct {
	envServices *environments.Services
}

// newControlPlaneResolver returns the resolver for the control-plane identity
// exemption, or nil when the managedClusters plugin is not registered.
func newControlPlaneResolver(envServices *environments.Services) pkgrbac.RegisteredClusterResolver {
	if managedClusters.Service(envServices) == nil {
		return nil
	}
	return managedClusterResolver{envServices: envServices}
}

func (r managedClusterResolver) RegisteredClusterIDForSubject(ctx context.Context, subject string) (string, bool, error) {
	svc := managedClusters.Service(r.envServices)
	if svc == nil {
		return "", false, fmt.Errorf("managed cluster service is not available")
	}
	cluster, svcErr := svc.FindRegisteredBySubject(ctx, subject)
	if svcErr != nil {
		return "", false, svcErr
	}
	if cluster == nil {
		return "", false, nil
	}
	return cluster.ID, true, nil
}

// gatewayClusterResolver adapts the gateways service to the lookups that hold a
// control plane to its own cluster's gateways.
type gatewayClusterResolver struct {
	envServices *environments.Services
}

func newGatewayClusterResolver(envServices *environments.Services) pkgrbac.GatewayClusterResolver {
	if gateways.Service(envServices) == nil {
		return nil
	}
	return gatewayClusterResolver{envServices: envServices}
}

func (r gatewayClusterResolver) GatewayClusterID(ctx context.Context, gatewayID string) (string, bool, error) {
	clusterID, _, found, err := r.resolveGatewayCluster(ctx, gatewayID)
	return clusterID, found, err
}

// GatewayTombstoneClusterID resolves the gateway with an unscoped lookup (which
// includes soft-deleted rows) and reports its cluster ONLY when it is a tombstone.
// A live gateway or an unknown id reports isTombstone=false, so the caller denies
// FinalizeGatewayDeletion for anything but an own-cluster tombstone (GTW-DEL-10).
func (r gatewayClusterResolver) GatewayTombstoneClusterID(ctx context.Context, gatewayID string) (string, bool, error) {
	clusterID, deleted, found, err := r.resolveGatewayCluster(ctx, gatewayID)
	if err != nil || !found || !deleted {
		return "", false, err
	}
	return clusterID, true, nil
}

// resolveGatewayCluster does the single unscoped gateway lookup both resolver
// methods share: it returns the gateway's cluster, whether its row is soft-deleted
// (a tombstone), and whether it exists at all. An unknown id reports found=false
// with no error.
func (r gatewayClusterResolver) resolveGatewayCluster(ctx context.Context, gatewayID string) (clusterID string, deleted bool, found bool, err error) {
	svc := gateways.Service(r.envServices)
	if svc == nil {
		return "", false, false, fmt.Errorf("gateway service is not available")
	}
	gateway, svcErr := svc.GetUnscoped(ctx, gatewayID)
	if svcErr != nil {
		if svcErr.Is404() {
			return "", false, false, nil
		}
		return "", false, false, svcErr
	}
	return gateway.ClusterId, gateway.DeletedAt.Valid, true, nil
}

func (r gatewayClusterResolver) NamespaceClusterID(ctx context.Context, namespace string) (string, bool, error) {
	svc := gateways.Service(r.envServices)
	if svc == nil {
		return "", false, fmt.Errorf("gateway service is not available")
	}
	clusterID, found, svcErr := svc.ClusterIDByNamespace(ctx, namespace)
	if svcErr != nil {
		return "", false, svcErr
	}
	return clusterID, found, nil
}

// CITrustGatewayClusterID resolves the CITrust's referenced gateway and returns
// that gateway's cluster, backing the own-cluster gate on the control plane's
// CITrust status write-back (SEC-RBAC-27). A missing trust or gateway reports
// found=false (the write is then denied, not errored).
func (r gatewayClusterResolver) CITrustGatewayClusterID(ctx context.Context, ciTrustID string) (string, bool, error) {
	ctSvc := ciTrusts.Service(r.envServices)
	if ctSvc == nil {
		return "", false, fmt.Errorf("ci trust service is not available")
	}
	trust, svcErr := ctSvc.Get(ctx, ciTrustID)
	if svcErr != nil {
		if svcErr.Is404() {
			return "", false, nil
		}
		return "", false, svcErr
	}
	gwSvc := gateways.Service(r.envServices)
	if gwSvc == nil {
		return "", false, fmt.Errorf("gateway service is not available")
	}
	gateway, svcErr := gwSvc.GetUnscoped(ctx, trust.GatewayID)
	if svcErr != nil {
		if svcErr.Is404() {
			return "", false, nil
		}
		return "", false, svcErr
	}
	return gateway.ClusterId, true, nil
}

// CITrustRevocationClusterID resolves a CITrust through a lookup that includes
// tombstones (SEC-RBAC-27, PLAT-CITR-29): a tombstone reports its recorded
// revocation cluster, a live trust the cluster of its referenced gateway. An
// unknown id reports found=false. A live trust whose gateway is missing
// reports found with an empty cluster, which matches no control plane.
func (r gatewayClusterResolver) CITrustRevocationClusterID(ctx context.Context, ciTrustID string) (string, bool, error) {
	ctSvc := ciTrusts.Service(r.envServices)
	if ctSvc == nil {
		return "", false, fmt.Errorf("ci trust service is not available")
	}
	trust, svcErr := ctSvc.GetIncludingDeleted(ctx, ciTrustID)
	if svcErr != nil {
		if svcErr.Is404() {
			return "", false, nil
		}
		return "", false, svcErr
	}
	if trust.IsTombstone() {
		if trust.RevocationClusterID == nil {
			return "", true, nil
		}
		return *trust.RevocationClusterID, true, nil
	}
	gwSvc := gateways.Service(r.envServices)
	if gwSvc == nil {
		return "", false, fmt.Errorf("gateway service is not available")
	}
	gateway, svcErr := gwSvc.GetUnscoped(ctx, trust.GatewayID)
	if svcErr != nil {
		if svcErr.Is404() {
			return "", true, nil
		}
		return "", false, svcErr
	}
	return gateway.ClusterId, true, nil
}

// repositoryImportResolver adapts the repositories service to the import write
// binding's "does this reconciled Repository exist" check.
type repositoryImportResolver struct {
	envServices *environments.Services
}

func newRepositoryImportResolver(envServices *environments.Services) pkgrbac.ImportRepositoryResolver {
	if repositories.Service(envServices) == nil {
		return nil
	}
	return repositoryImportResolver{envServices: envServices}
}

func (r repositoryImportResolver) RepositoryExists(ctx context.Context, repositoryID string) (bool, error) {
	svc := repositories.Service(r.envServices)
	if svc == nil {
		return false, fmt.Errorf("repository service is not available")
	}
	_, svcErr := svc.Get(ctx, repositoryID)
	if svcErr != nil {
		if svcErr.Is404() {
			return false, nil
		}
		return false, svcErr
	}
	return true, nil
}

// LockForImportWrite takes the shared import lock of the Repository for the
// transaction of an import write, so the write is serialized with a delete of
// the Repository (PLAT-DATA-46, "Import writes"). It does not wait: while a
// delete runs it fails, and the import write is refused as Unavailable.
func (r repositoryImportResolver) LockForImportWrite(ctx context.Context, repositoryID string) error {
	svc := repositories.Service(r.envServices)
	if svc == nil {
		return fmt.Errorf("repository service is not available")
	}
	if err := svc.LockForImportWrite(ctx, repositoryID); err != nil {
		return fmt.Errorf("lock repository %s for an import write: %w", repositoryID, err)
	}
	return nil
}

// RepositoryImport reports the computed import_source and the
// verified_commit_sha of a Repository (PLAT-DATA-38, PLAT-DATA-44, PLAT-DATA-11
// "Source commit"). import_source is computed as the Repository presenter
// computes it (repositories.ImportSourceOf), so a Repository with no computed
// status (deleted) has the import_source none.
func (r repositoryImportResolver) RepositoryImport(ctx context.Context, repositoryID string) (pkgrbac.RepositoryImportState, error) {
	svc := repositories.Service(r.envServices)
	if svc == nil {
		return pkgrbac.RepositoryImportState{}, fmt.Errorf("repository service is not available")
	}
	repository, svcErr := svc.Get(ctx, repositoryID)
	if svcErr != nil {
		if svcErr.Is404() {
			return pkgrbac.RepositoryImportState{Source: pkgrbac.ImportSourceNone}, nil
		}
		return pkgrbac.RepositoryImportState{}, svcErr
	}
	statuses, vc, svcErr := svc.Statuses(ctx)
	if svcErr != nil {
		return pkgrbac.RepositoryImportState{}, svcErr
	}
	return pkgrbac.RepositoryImportState{
		Source:            repositories.ImportSourceOf(repository, statuses, vc),
		VerifiedCommitSHA: repository.VerifiedCommitSha,
	}, nil
}

// dependencies resolves the authorizer's services from the environment. A
// service whose plugin is not registered stays nil (see rbac.Dependencies).
func dependencies(env *environments.Env) pkgrbac.Dependencies {
	envServices := &env.Services
	deps := pkgrbac.Dependencies{
		ActivityRecorder: users.ActivityRecorder(envServices),
		Clusters:         managedClusterResolver{envServices: envServices},
		ControlPlanes:    newControlPlaneResolver(envServices),
		Gateways:         newGatewayClusterResolver(envServices),
		Imports:          newRepositoryImportResolver(envServices),
	}
	if rbService := roleBindings.Service(envServices); rbService != nil {
		deps.Lookup = rbService
		deps.Syncer = rbService
	}
	if userService := users.Service(envServices); userService != nil {
		deps.Provisioner = pkgrbac.NewUserProvisioner(userService)
	}
	if deps.ControlPlanes == nil {
		slog.Warn("managedClusters service not registered: registered-cluster control-plane identity is disabled; only RBAC_SERVICE_ACCOUNTS is exempt from gRPC role bindings")
	}
	return deps
}
