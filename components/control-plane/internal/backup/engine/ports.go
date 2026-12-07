// Package engine runs gateway backups and restores on the controller that owns
// them (gateway-backup-restore.spec.md GTW-BKP-08 to GTW-BKP-15,
// control-plane.spec.md CTRL-CORE-23). The engines talk to the cluster,
// Keycloak, the gateway database, Vault, the backup agent, and the gateway's
// OpenShell API only through the ports below, so they are tested with fakes.
package engine

import (
	"context"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
	"github.com/openshift-online/hypershell/components/control-plane/internal/backup"
	"github.com/openshift-online/hypershell/components/control-plane/internal/backup/agentjob"
	"github.com/openshift-online/hypershell/components/control-plane/internal/backup/gatewaydb"
	"github.com/openshift-online/hypershell/components/control-plane/internal/defaultworkspace"
	openshellv1 "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/openshellv1"
)

// Cluster is the Kubernetes side of a gateway: its namespace and its JWT
// signing key Secret.
type Cluster interface {
	NamespaceExists(ctx context.Context, namespace string) (bool, error)
	EnsureNamespace(ctx context.Context, namespace string) error
	// ReadJWTKey reads Secret openshell-gateway-jwt-keys.
	ReadJWTKey(ctx context.Context, namespace string) (*backupcontract.JWTKey, error)
	// WriteJWTKey creates or updates Secret openshell-gateway-jwt-keys.
	WriteJWTKey(ctx context.Context, namespace string, key *backupcontract.JWTKey) error
}

// Keycloak reads and recreates the gateway's Keycloak clients.
type Keycloak interface {
	ClientExists(ctx context.Context, clientID string) (bool, error)
	// ConsoleClientSecret returns the console client's secret, or found=false
	// when the gateway has no console client.
	ConsoleClientSecret(ctx context.Context, consoleClientID string) (secret string, found bool, err error)
	// ServiceAccountClientSecret reads a service-account client's secret by
	// UUID, or by client ID when the UUID is unknown.
	ServiceAccountClientSecret(ctx context.Context, clientUUID, clientID string) (string, error)
	// EnsureGatewayClient creates the gateway client with clientID unless it
	// exists.
	EnsureGatewayClient(ctx context.Context, clientID string) error
	// EnsureConsoleClient creates the console client with its backed-up
	// secret unless it exists.
	EnsureConsoleClient(ctx context.Context, consoleClientID, gatewayClientID, redirectURI, webOrigin, secret string) error
	// ServiceAccountSubject returns the subject Keycloak assigned to a
	// service-account client, or found=false when the client is missing.
	ServiceAccountSubject(ctx context.Context, clientID string) (subject string, found bool, err error)
}

// Database reads and restores database gw_<gatewayID>.
type Database interface {
	Dump(ctx context.Context, gatewayID string) (*gatewaydb.Dump, error)
	Exists(ctx context.Context, gatewayID string) (bool, error)
	// Provision creates the gateway's database, login role, and credentials
	// Secret through the normal provisioning code path.
	Provision(ctx context.Context, namespace, gatewayID string) error
	Load(ctx context.Context, gatewayID string, dump *gatewaydb.Dump) error
}

// Vault manages the gateway's per-tenant Vault mount.
type Vault interface {
	MountExists(ctx context.Context, namespace string) (bool, error)
	// EnsureMount creates the mount and mirrors the Vault serving CA into the
	// namespace for the backup agent.
	EnsureMount(ctx context.Context, namespace string) error
}

// Agent runs the backup agent Job (GTW-BKP-06).
type Agent interface {
	Run(ctx context.Context, req agentjob.Request) (*backup.AgentReport, error)
}

// GatewayAPI is a session with one gateway's OpenShell API as its bootstrap
// admin.
type GatewayAPI interface {
	ListWorkspaceMembers(ctx context.Context) ([]defaultworkspace.WorkspaceMember, error)
	AddWorkspaceMember(ctx context.Context, workspace, subject string, role openshellv1.WorkspaceRole) error
	RemoveWorkspaceMember(ctx context.Context, workspace, subject string) error
	GetSandbox(ctx context.Context, workspace, name string) (*openshellv1.Sandbox, error)
	DeleteSandbox(ctx context.Context, workspace, name string) error
	CreateSandbox(ctx context.Context, request *openshellv1.CreateSandboxRequest) error
	Close() error
}

// Workspaces opens gateway API sessions.
type Workspaces interface {
	Open(ctx context.Context, spec defaultworkspace.AdminSpec) (GatewayAPI, error)
}

// GatewayQueue re-drives a reactivated gateway through gateway
// reconciliation (GTW-DEL-12).
type GatewayQueue interface {
	Reactivate(gw *pb.Gateway) bool
}

// Hold is the provisioning hold (GTW-BKP-11).
type Hold interface {
	Hold(gatewayID, restoreID string)
	Release(gatewayID, restoreID string)
}

// Settings are the controller facts both engines need.
type Settings struct {
	ClusterID   string
	ClusterName string
	// DeployedBundle is this controller's release bundle; a restored
	// gateway runs it (GTW-BKP-10 step 5).
	DeployedBundle string
	// PinnedMigration is the highest OpenShell migration this controller's
	// release ships.
	PinnedMigration int64
	// Store and KEK are nil when the controller has no backup store
	// (GTW-BKP-04).
	Store backup.ObjectStore
	KEK   backup.KEK
	// AgentKEKProvider is the backup.Config KEK provider; it selects how the
	// agent unwraps (informational for the controller).
	AgentKEKProvider string

	// Timeouts; zero uses the defaults below.
	ReadyTimeout   time.Duration
	ChecksTimeout  time.Duration
	PollInterval   time.Duration
	SandboxTimeout time.Duration
	// StepTimeout bounds the retries of one restore step on transient errors.
	StepTimeout time.Duration
	Now         func() time.Time
}

const (
	defaultReadyTimeout   = 20 * time.Minute
	defaultChecksTimeout  = 15 * time.Minute
	defaultPollInterval   = 10 * time.Second
	defaultSandboxTimeout = 2 * time.Minute
	// agentURLTTL bounds a pre-signed URL to the agent Job's
	// activeDeadlineSeconds: the URL is never valid longer than the Job may
	// run (GTW-BKP-06).
	agentURLTTL = time.Duration(agentjob.ActiveDeadline) * time.Second
)

func (s Settings) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s Settings) readyTimeout() time.Duration {
	if s.ReadyTimeout > 0 {
		return s.ReadyTimeout
	}
	return defaultReadyTimeout
}

func (s Settings) checksTimeout() time.Duration {
	if s.ChecksTimeout > 0 {
		return s.ChecksTimeout
	}
	return defaultChecksTimeout
}

func (s Settings) pollInterval() time.Duration {
	if s.PollInterval > 0 {
		return s.PollInterval
	}
	return defaultPollInterval
}

func (s Settings) stepTimeout() time.Duration {
	if s.StepTimeout > 0 {
		return s.StepTimeout
	}
	return defaultStepTimeout
}

func (s Settings) sandboxTimeout() time.Duration {
	if s.SandboxTimeout > 0 {
		return s.SandboxTimeout
	}
	return defaultSandboxTimeout
}

// storeNotConfigured is the GTW-BKP-04 message for a controller without a
// backup store.
func (s Settings) storeNotConfigured() string {
	name := s.ClusterName
	if name == "" {
		name = s.ClusterID
	}
	return "backup store not configured on cluster " + name
}

// sleep waits d or until ctx ends.
func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
