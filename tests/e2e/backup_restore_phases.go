package e2e

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
	sdktypes "github.com/openshift-online/hypershell/components/sdk-go/types"
	"github.com/openshift-online/hypershell/tests/e2e/apiclient"
	"github.com/openshift-online/hypershell/tests/e2e/driver"
	"github.com/openshift-online/hypershell/tests/e2e/harness"
)

// Gateway backup and restore end-to-end coverage (P2.14,
// specs/platform/gateway-backup-restore.spec.md GTW-BKP-18).
//
// One gateway is given data of every kind a backup carries: rows in its
// database, three provider secrets in its Vault mount, a service account that
// is a member of the default workspace and owns a sandbox there, and a role
// binding of a second user. The step backs it up twice, deletes it, waits for
// the deletion to finalize, proves a corrupted backup is rejected without
// change, restores the intact backup onto the source cluster, and compares
// everything with the state before the backup. Callers without platform:admin
// are denied throughout. The step needs a controller with a backup store (the
// capability purpose/gateway-backup); on an environment without one it skips.

const (
	backupPhaseSucceeded  = "Succeeded"
	backupPhaseFailed     = "Failed"
	backupMarkerTable     = "e2e_backup_marker"
	backupWorkspace       = "default"
	backupProviderSecrets = 3
)

// apiFn returns an API client whose token is fresh.
type apiFn func() *apiclient.Client

// backupFixture is the state of the gateway before its backup.
type backupFixture struct {
	gateway        *sdktypes.Gateway
	ref            driver.GatewayRef
	clusterName    string
	jwtKID         string
	access         []string
	serviceAccount *sdktypes.OpenShellGatewayServiceAccountCreateResponse
	saWorkspaces   []string
	sandbox        string
	markerRows     []string
	providerData   map[string]map[string]string
	// consoleClient is whether the source gateway had a console client: the
	// environment deploys a console only when it has a console host.
	consoleClient bool
}

// p2_14GatewayBackupRestore runs the backup, delete, and restore round trip.
// Verifies: GTW-BKP-18.01, GTW-BKP-11.01, GTW-BKP-14.01, GTW-BKP-08.01
func (s *E2ESuite) p2_14GatewayBackupRestore(t *testing.T) {
	ctx := t.Context()
	source := s.requireBackupCapableCluster(t)

	s.Require().NoError(s.driver.AssignRealmRole(ctx, s.platformAdminCreds().Username, "platform:admin"), "grant platform:admin")
	// Access tokens last minutes and this step runs for many, so every client
	// re-acquires its token before it goes stale.
	padmin := s.refreshingClient(t, s.platformAdminCreds())
	devAPI := s.refreshingClient(t, s.devCreds())

	fx := s.prepareBackupFixture(t, source)

	// GTW-BKP-03.01: the gateway's owner without platform:admin cannot back it up.
	s.Run("non-admin-denied-before-backup", func() {
		s.assertBackupDenied(s.T(), devAPI, fx.gateway.ID, "")
	})

	var backups []*sdktypes.GatewayBackup
	var restores []string
	defer s.cleanupBackupRecords(padmin, &restores, &backups)

	intact := s.runBackup(t, padmin, fx)
	backups = append(backups, intact)
	corrupted := s.runBackup(t, padmin, fx)
	backups = append(backups, corrupted)

	s.Run("non-admin-denied-on-records", func() {
		s.assertBackupDenied(s.T(), devAPI, fx.gateway.ID, intact.ID)
	})

	// GTW-BKP-09.01: a backup cannot be restored while its gateway exists.
	s.Run("restore-rejected-while-gateway-exists", func() {
		status, body, err := padmin().RawJSON(s.T().Context(), http.MethodPost, "/gateway_restores",
			map[string]any{"backup_id": intact.ID, "target_cluster": fx.clusterName})
		s.Require().NoError(err, "create restore of a live gateway")
		s.Assert().Equalf(http.StatusConflict, status, "restore of a live gateway must be 409 (body: %s)", string(body))
		s.Assert().Containsf(string(body), "still exists", "409 names the live gateway (body: %s)", string(body))
	})

	s.deleteBackupGateway(t, fx.gateway.ID, fx.gateway.Namespace)

	s.Run("corrupted-backup-rejected", func() {
		restores = append(restores, s.assertCorruptedBackupRejected(s.T(), padmin, fx, corrupted))
	})

	restore := s.createRestoreWhenFinalized(t, padmin, intact.ID, fx.clusterName)
	restores = append(restores, restore.ID)
	restore = s.waitRestoreTerminal(t, padmin, restore.ID)
	s.Require().Equalf(backupPhaseSucceeded, restore.Phase, "restore %s: %s (checks %+v)", restore.ID, restore.Message, restore.Checks)

	s.Assert().Equal(fx.gateway.ID, restore.GatewayID, "the restore keeps the gateway ID")
	s.Assert().Equal(fx.gateway.ClusterID, restore.ClusterID, "the restore runs on the source cluster")
	s.Assert().True(restore.ProviderSecretsRestored, "provider_secrets_restored")
	for _, name := range []string{
		backupcontract.CheckDeployed, backupcontract.CheckHealthy, backupcontract.CheckDatabase,
		backupcontract.CheckGatewayClients, backupcontract.CheckProviderSecrets,
		backupcontract.CheckServiceAccounts, backupcontract.CheckSandboxesListed,
	} {
		s.Assert().Truef(restoreCheckPassed(restore, name), "restore check %s passed (checks %+v)", name, restore.Checks)
	}

	s.assertRestoredState(t, fx, restore)
	s.assertSandboxRebuild(t, padmin, fx, restore)
	s.Run("restore-to-second-cluster", func() {
		s.restoreToSecondCluster(s.T(), padmin, fx, intact, &restores)
	})
}

// requireBackupCapableCluster returns the suite's cluster when its controller
// has a backup store, and skips the step otherwise.
func (s *E2ESuite) requireBackupCapableCluster(t *testing.T) *sdktypes.ManagedCluster {
	clusterID := s.clusterID
	if s.matrixTarget != nil {
		clusterID = s.matrixTarget.ID
	}
	cluster, err := s.freshAdmin().ManagedClusters().Get(t.Context(), clusterID)
	s.Require().NoErrorf(err, "read ManagedCluster %s", clusterID)
	if !slices.Contains(cluster.Capabilities, backupcontract.CapabilityGatewayBackup) {
		t.Skipf("cluster %s does not advertise %s: its controller has no backup store, so backup and restore cannot run here (GTW-BKP-04)",
			cluster.Name, backupcontract.CapabilityGatewayBackup)
	}
	return cluster
}

// prepareBackupFixture creates the gateway and gives it the data a backup
// carries, then records the state the restore must reproduce.
func (s *E2ESuite) prepareBackupFixture(t *testing.T, source *sdktypes.ManagedCluster) *backupFixture {
	ctx := t.Context()
	s.freshAdmin()
	created := s.createGateway(t, "e2e-bkp-"+s.runID)
	s.trackGateway(created.ID)
	running := s.waitBackupGatewayReady(t, created.ID)
	s.Require().Equal(source.ID, running.ClusterID, "the backup gateway runs on the suite's cluster")
	fx := &backupFixture{
		gateway:     running,
		ref:         driver.GatewayRef{Name: running.Name, Namespace: running.Namespace, ID: running.ID, ClientID: s.requireGatewayClientID(running)},
		clusterName: source.Name,
	}

	// A role binding of a second user: the developer becomes an owner.
	s.Require().NoError(harness.Poll(ctx, 2*time.Second, 60*time.Second, func(ctx context.Context) (bool, error) {
		_, err := s.freshAdmin().GatewayAccesses().Create(ctx, running.ID, &sdktypes.GatewayAccessGrantRequest{
			Username: s.devCreds().Username,
			Role:     sdktypes.GatewayAccessRoleOwner,
		})
		return err == nil, nil
	}), "grant the developer owner on the backup gateway")
	fx.access = s.gatewayAccessSummary(t, running.ID)
	s.Require().Containsf(fx.access, s.devCreds().Username+"="+string(sdktypes.GatewayAccessRoleOwner), "access list %v", fx.access)

	// A service account that is a member of the default workspace.
	expires := time.Now().UTC().Add(2 * time.Hour)
	s.Require().NoError(harness.Poll(ctx, 2*time.Second, 90*time.Second, func(ctx context.Context) (bool, error) {
		account, err := s.freshAdmin().OpenShellGatewayServiceAccounts().Create(ctx, running.ID,
			&sdktypes.OpenShellGatewayServiceAccountCreateRequest{
				Name:           "e2e-bkp-sa-" + s.runID,
				Role:           sdktypes.OpenShellGatewayServiceAccountRoleOpenshellUser,
				CredentialType: "client_secret",
				ExpiresAt:      &expires,
			})
		if err != nil {
			var apiErr *sdktypes.APIError
			if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict && apiErr.Code == "gateway_not_ready" {
				return false, nil
			}
			return false, err
		}
		fx.serviceAccount = account
		return true, nil
	}), "create the backup gateway's service account")
	s.Require().Equal(sdktypes.OpenShellGatewayServiceAccountStatusReady, fx.serviceAccount.Status)

	// The service account creates a sandbox in its workspace: proof of its
	// membership before the backup, and a sandbox definition for GTW-BKP-13.
	local := s.registerServiceAccountCLI(t, fx, "bkp-before")
	fx.sandbox = fmt.Sprintf("bk-%06d", time.Now().UnixNano()%1000000)
	if out, err := s.cli(t, local, "sandbox", "create", "--from", s.sandboxImage, "--name", fx.sandbox); err != nil {
		s.Logf("service-account sandbox create returned an error (continuing to poll): %v\n%s", err, out)
	}
	s.Require().NoError(s.waitPodRunning(ctx,
		sandboxPodNamespace(running.WorkspaceMode, running.Namespace, backupWorkspace),
		sandboxPodName(running.WorkspaceMode, backupWorkspace, fx.sandbox),
		durationSecondsEnv("E2E_SANDBOX_TIMEOUT", 120*time.Second)),
		"the service account's sandbox runs before the backup")

	// Rows in the gateway database, in a table the gateway never touches, owned
	// by the gateway's own role so the backup reads it like any other table.
	db, err := s.openGatewayDatabaseServer(ctx)
	s.Require().NoError(err, "reach the gateway database server")
	dbName := gatewayDatabaseName(running.ID)
	_, err = db.Query(ctx, dbName, fmt.Sprintf(
		"SET ROLE %s; CREATE TABLE %s (id integer PRIMARY KEY, note text NOT NULL); "+
			"INSERT INTO %s VALUES (1, 'before-backup-%s'), (2, 'second row'), (3, 'third row');",
		dbName, backupMarkerTable, backupMarkerTable, s.runID))
	s.Require().NoError(err, "write rows into %s", dbName)
	fx.markerRows = s.readMarkerRows(t, db, dbName)
	s.Require().Len(fx.markerRows, 3, "marker rows written")

	// Three provider secrets in the gateway's Vault mount, written with the
	// gateway's own identity.
	vault, closeVault, err := s.openGatewayVault(ctx, running.Namespace)
	s.Require().NoError(err, "log in to Vault as the gateway")
	defer closeVault()
	fx.providerData = map[string]map[string]string{}
	for i := range backupProviderSecrets {
		name := fmt.Sprintf("e2e-backup-%s-%d", s.runID, i)
		data := map[string]string{"api_key": randomHex(t, 24), "endpoint": "https://provider-" + fmt.Sprint(i) + ".example"}
		s.Require().NoErrorf(vault.WriteProviderSecret(ctx, name, data), "write provider secret %d", i)
		fx.providerData[name] = data
	}

	account, err := s.freshAdmin().OpenShellGatewayServiceAccounts().Get(ctx, running.ID, fx.serviceAccount.ID)
	s.Require().NoError(err, "read the service account before the backup")
	fx.saWorkspaces = slices.Sorted(slices.Values(account.Workspaces))

	fx.jwtKID = s.gatewayJWTKID(t, running.Namespace)
	s.Require().NotEmpty(fx.jwtKID, "gateway JWT kid")

	exists, err := s.driver.KeycloakClientExists(ctx, fx.ref.ClientID)
	s.Require().NoError(err, "look up the gateway client")
	s.Require().True(exists, "the gateway client exists before the backup")
	fx.consoleClient, err = s.driver.KeycloakClientExists(ctx, consoleClientID(fx.ref.ClientID))
	s.Require().NoError(err, "look up the console client")
	s.Require().Containsf(fx.access, s.adminCreds().Username+"="+string(sdktypes.GatewayAccessRoleOwner), "the creator owns the gateway (access list %v)", fx.access)
	s.assertOwnersUseGateway(t, fx, "before")
	return fx
}

// consoleClientID is the console client ID provisioning derives from the
// gateway client ID.
func consoleClientID(gatewayClientID string) string {
	return gatewayClientID + "-console"
}

// assertOwnersUseGateway checks that both owners, the creator and the
// developer, get a gateway token carrying the owner roles from their role
// bindings and list sandboxes with it.
func (s *E2ESuite) assertOwnersUseGateway(t *testing.T, fx *backupFixture, suffix string) {
	ctx := t.Context()
	endpoint, err := gatewayEndpointFromRouteAddress(fx.gateway.RouteAddress)
	s.Require().NoError(err, "derive the gateway endpoint from route_address")
	for _, user := range []struct {
		label string
		creds driver.Credentials
	}{{"owner", s.adminCreds()}, {"developer", s.devCreds()}} {
		tok, err := s.driver.AcquireGatewayTokenWithRole(ctx, user.creds, fx.ref.ClientID, "openshell-admin")
		s.Require().NoErrorf(err, "%s gateway token carries openshell-admin (%s)", user.label, suffix)
		local := cliLocalName(fx.gateway.Namespace) + "-" + user.label + "-" + suffix
		s.registerGatewayCLI(t, cliGatewayMetadata{
			Name:            local,
			GatewayEndpoint: endpoint,
			IsRemote:        true,
			AuthMode:        "oidc",
			OIDCIssuer:      envOrDefault("E2E_OIDC_ISSUER", "https://keycloak.hypershell.localhost/realms/hypershell"),
			OIDCClientID:    fx.ref.ClientID,
			GatewayInsecure: gatewayTLSInsecure(s.driver.Name()),
		}, tok.AccessToken)
		s.Require().NoErrorf(pollNoCtx(2*time.Minute, 5*time.Second, func() bool {
			_, cliErr := s.cli(t, local, "sandbox", "list")
			return cliErr == nil
		}), "the %s lists sandboxes on the gateway (%s)", user.label, suffix)
	}
}

// registerServiceAccountCLI mints a token with the fixture service account's
// client ID and secret and registers the CLI under a new local name.
func (s *E2ESuite) registerServiceAccountCLI(t *testing.T, fx *backupFixture, suffix string) string {
	ctx := t.Context()
	var token string
	s.Require().NoError(harness.Poll(ctx, 2*time.Second, 90*time.Second, func(ctx context.Context) (bool, error) {
		tok, status, err := requestClientCredentialsToken(ctx, fx.serviceAccount.Credential)
		if err != nil || status != http.StatusOK {
			return false, nil
		}
		token = tok
		return true, nil
	}), "mint a token with the service account's client ID and secret")
	claims, err := decodeJWTClaims(token)
	s.Require().NoError(err, "decode service-account token")
	s.Require().Equal([]string{fx.ref.ClientID}, jwtAudiences(claims), "service-account token audience is the gateway client")

	endpoint, err := gatewayEndpointFromRouteAddress(fx.gateway.RouteAddress)
	s.Require().NoError(err, "derive the gateway endpoint from route_address")
	local := cliLocalName(fx.gateway.Namespace) + "-" + suffix
	s.registerGatewayCLI(t, cliGatewayMetadata{
		Name:            local,
		GatewayEndpoint: endpoint,
		IsRemote:        true,
		AuthMode:        "oidc",
		OIDCIssuer:      envOrDefault("E2E_OIDC_ISSUER", "https://keycloak.hypershell.localhost/realms/hypershell"),
		OIDCClientID:    fx.ref.ClientID,
		GatewayInsecure: gatewayTLSInsecure(s.driver.Name()),
	}, token)
	return local
}

func (s *E2ESuite) readMarkerRows(t *testing.T, db *gatewayDatabase, dbName string) []string {
	out, err := db.Query(t.Context(), dbName, "SELECT id, note FROM "+backupMarkerTable+" ORDER BY id")
	s.Require().NoErrorf(err, "read %s.%s", dbName, backupMarkerTable)
	return sortedLines(out)
}

func (s *E2ESuite) gatewayJWTKID(t *testing.T, ns string) string {
	secret, err := s.clients.Kube.CoreV1().Secrets(ns).Get(t.Context(), gatewayJWTKeysSecretName, metav1.GetOptions{})
	s.Require().NoErrorf(err, "read %s/%s", ns, gatewayJWTKeysSecretName)
	return strings.TrimSpace(string(secret.Data["kid"]))
}

// gatewayAccessSummary returns the gateway's role bindings as sorted
// username=role pairs.
func (s *E2ESuite) gatewayAccessSummary(t *testing.T, gatewayID string) []string {
	list, err := s.freshAdmin().GatewayAccesses().List(t.Context(), gatewayID, nil)
	s.Require().NoError(err, "list gateway access")
	out := make([]string, 0, len(list.Items))
	for _, item := range list.Items {
		out = append(out, item.Username+"="+string(item.Role))
	}
	slices.Sort(out)
	return out
}

// runBackup creates a GatewayBackup of the fixture gateway as platform:admin
// and waits for it to succeed.
func (s *E2ESuite) runBackup(t *testing.T, padmin apiFn, fx *backupFixture) *sdktypes.GatewayBackup {
	ctx := t.Context()
	s.runner.Show("POST %s/api/hypershell/v1/gateway_backups  # gateway_id=%s", s.apiHost, fx.gateway.ID)
	created, err := padmin().GatewayBackups().Create(ctx, &sdktypes.GatewayBackup{GatewayID: fx.gateway.ID})
	s.Require().NoError(err, "create GatewayBackup")
	s.Require().Equal(fx.gateway.ClusterID, created.ClusterID, "the backup runs on the gateway's cluster")
	s.Require().NotEmpty(created.CreatedBy, "created_by")

	var last *sdktypes.GatewayBackup
	err = harness.Poll(ctx, 5*time.Second, durationSecondsEnv("E2E_BACKUP_TIMEOUT", 10*time.Minute), func(ctx context.Context) (bool, error) {
		b, getErr := padmin().GatewayBackups().Get(ctx, created.ID)
		if getErr != nil {
			return false, nil
		}
		last = b
		return b.Phase == backupPhaseSucceeded || b.Phase == backupPhaseFailed, nil
	})
	s.Require().NoErrorf(err, "backup %s never finished (last %+v)", created.ID, last)
	s.Require().Equalf(backupPhaseSucceeded, last.Phase, "backup %s: %s", last.ID, last.Message)
	s.Require().NotNil(last.CompletedAt, "completed_at")
	s.Require().NotNil(last.Manifest, "manifest summary")

	items := map[string]sdktypes.GatewayBackupManifestItem{}
	for _, item := range last.Manifest.Items {
		items[item.Name] = item
	}
	for _, name := range []string{
		backupcontract.ItemRecord, backupcontract.ItemRoleBindings, backupcontract.ItemServiceAccounts,
		backupcontract.ItemDatabase, backupcontract.ItemProviderSecrets,
	} {
		item, ok := items[name]
		s.Require().Truef(ok, "manifest lists item %s (items %v)", name, last.Manifest.Items)
		s.Assert().NotEqualf(item.Sha256, item.CiphertextSha256, "item %s is stored as ciphertext", name)
	}
	_, hasJWTKey := items["jwt-key"]
	s.Assert().False(hasJWTKey, "the JWT signing key is not backed up")
	_, hasClients := items["keycloak-clients"]
	s.Assert().False(hasClients, "the gateway and console Keycloak clients are not backed up")
	// The mount may also hold entries the gateway wrote itself, so the count is
	// at least the entries this step wrote.
	s.Assert().GreaterOrEqual(items[backupcontract.ItemProviderSecrets].EntryCount, int64(backupProviderSecrets),
		"provider-secrets entry count covers the provider secrets written")
	return last
}

// assertBackupDenied checks that a caller without platform:admin cannot
// create, list, or read backups and restores.
// Verifies: GTW-BKP-03.01
func (s *E2ESuite) assertBackupDenied(t *testing.T, api apiFn, gatewayID, backupID string) {
	ctx := t.Context()
	type probe struct {
		method, path string
		body         any
	}
	probes := []probe{
		{http.MethodPost, "/gateway_backups", map[string]any{"gateway_id": gatewayID}},
		{http.MethodGet, "/gateway_backups", nil},
		{http.MethodGet, "/gateway_restores", nil},
	}
	if backupID != "" {
		probes = append(probes,
			probe{http.MethodGet, "/gateway_backups/" + backupID, nil},
			probe{http.MethodPost, "/gateway_restores", map[string]any{"backup_id": backupID}},
			probe{http.MethodDelete, "/gateway_backups/" + backupID, nil},
		)
	}
	for _, p := range probes {
		status, body, err := api().RawJSON(ctx, p.method, p.path, p.body)
		s.Require().NoErrorf(err, "%s %s as a gateway owner without platform:admin", p.method, p.path)
		s.Assert().Equalf(http.StatusForbidden, status, "%s %s without platform:admin must be 403 (body: %s)", p.method, p.path, string(body))
	}
}

// createRestoreWhenFinalized creates a restore of backupID onto targetCluster,
// retrying while the API reports that the gateway's deletion has not
// finalized yet (GTW-BKP-09).
func (s *E2ESuite) createRestoreWhenFinalized(t *testing.T, padmin apiFn, backupID, targetCluster string) *sdktypes.GatewayRestore {
	ctx := t.Context()
	s.runner.Show("POST %s/api/hypershell/v1/gateway_restores  # backup_id=%s target_cluster=%s", s.apiHost, backupID, targetCluster)
	var created sdktypes.GatewayRestore
	var lastStatus int
	var lastBody string
	err := harness.Poll(ctx, 5*time.Second, durationSecondsEnv("E2E_GC_TIMEOUT", 180*time.Second), func(ctx context.Context) (bool, error) {
		status, body, err := padmin().RawJSON(ctx, http.MethodPost, "/gateway_restores",
			map[string]any{"backup_id": backupID, "target_cluster": targetCluster})
		if err != nil {
			return false, err
		}
		lastStatus, lastBody = status, string(body)
		switch status {
		case http.StatusCreated, http.StatusOK:
			return true, json.Unmarshal(body, &created)
		case http.StatusConflict:
			if strings.Contains(lastBody, "not finalized") {
				return false, nil
			}
			return false, fmt.Errorf("restore rejected: %s", lastBody)
		default:
			return false, fmt.Errorf("create restore status %d: %s", status, lastBody)
		}
	})
	s.Require().NoErrorf(err, "create GatewayRestore of %s (last %d %s)", backupID, lastStatus, lastBody)
	s.Require().Equal("Pending", created.Phase, "a new restore starts Pending")
	s.Require().NotEmpty(created.ClusterID, "the API resolved the destination cluster")
	return &created
}

func (s *E2ESuite) waitRestoreTerminal(t *testing.T, padmin apiFn, id string) *sdktypes.GatewayRestore {
	var last *sdktypes.GatewayRestore
	phase := ""
	err := harness.Poll(t.Context(), 5*time.Second, durationSecondsEnv("E2E_RESTORE_TIMEOUT", 25*time.Minute), func(ctx context.Context) (bool, error) {
		r, err := padmin().GatewayRestores().Get(ctx, id)
		if err != nil {
			return false, nil
		}
		last = r
		if r.Phase != phase {
			phase = r.Phase
			s.Logf("restore %s phase %s: %s", id, r.Phase, r.Message)
		}
		return r.Phase == backupPhaseSucceeded || r.Phase == backupPhaseFailed, nil
	})
	s.Require().NoErrorf(err, "restore %s never finished (last %+v)", id, last)
	return last
}

func restoreCheckPassed(r *sdktypes.GatewayRestore, name string) bool {
	for _, c := range r.Checks {
		if c.Name == name {
			return c.Passed
		}
	}
	return false
}

// assertCorruptedBackupRejected alters the database object of a backup in the
// bucket and checks that its restore fails verification naming that item,
// while the deleted gateway stays deleted and nothing is created for it.
// Verifies: GTW-BKP-10.01
func (s *E2ESuite) assertCorruptedBackupRejected(t *testing.T, padmin apiFn, fx *backupFixture, backup *sdktypes.GatewayBackup) string {
	ctx := t.Context()
	store, closeStore, err := s.openBackupStore(ctx)
	s.Require().NoError(err, "open the backup store")
	defer closeStore()
	key := backupcontract.ItemKey(fx.gateway.ID, backup.ID, backupcontract.ItemDatabase)
	original, err := store.Get(ctx, key)
	s.Require().NoErrorf(err, "read %s", key)
	s.Require().NoErrorf(store.Put(ctx, key, corruptCiphertext(original)), "alter %s", key)

	restore := s.createRestoreWhenFinalized(t, padmin, backup.ID, fx.clusterName)
	restore = s.waitRestoreTerminal(t, padmin, restore.ID)
	s.Require().Equalf(backupPhaseFailed, restore.Phase, "a corrupted backup must fail verification (message %q)", restore.Message)
	s.Assert().Containsf(restore.Message, backupcontract.ItemDatabase, "the failure names the database item (message %q)", restore.Message)

	status, body, err := padmin().RawJSON(ctx, http.MethodGet, "/gateways/"+fx.gateway.ID, nil)
	s.Require().NoError(err, "read the deleted gateway")
	s.Assert().Equalf(http.StatusNotFound, status, "the gateway stays deleted (body: %s)", string(body))
	_, err = s.clients.Kube.CoreV1().Namespaces().Get(ctx, fx.gateway.Namespace, metav1.GetOptions{})
	s.Assert().Truef(apierrors.IsNotFound(err), "no namespace is created for a rejected restore (err %v)", err)
	if db, dbErr := s.openGatewayDatabaseServer(ctx); dbErr == nil {
		out, qErr := db.Query(ctx, "postgres", "SELECT count(*) FROM pg_database WHERE datname = '"+gatewayDatabaseName(fx.gateway.ID)+"'")
		s.Require().NoError(qErr, "look for the gateway database")
		s.Assert().Equal("0", out, "no database is created for a rejected restore")
	}
	return restore.ID
}

// assertRestoredState compares the restored gateway with the fixture.
// Verifies: GTW-BKP-12.01, GTW-BKP-11.04
func (s *E2ESuite) assertRestoredState(t *testing.T, fx *backupFixture, restore *sdktypes.GatewayRestore) {
	ctx := t.Context()
	running := s.waitBackupGatewayReady(t, fx.gateway.ID)
	s.Assert().Equal(fx.gateway.Namespace, running.Namespace, "same namespace")
	s.Assert().Equal(fx.gateway.RouteAddress, running.RouteAddress, "same hostname")
	s.Assert().Equal(fx.ref.ClientID, s.requireGatewayClientID(running), "same Keycloak client ID")
	// The gateway and console clients are not backed up: the restore creates
	// the gateway client and normal provisioning the console client, both with
	// the IDs derived from the gateway ID (GTW-BKP-05). The owners' roles come
	// back from their role bindings through the OIDC Role Bridge.
	exists, err := s.driver.KeycloakClientExists(ctx, fx.ref.ClientID)
	s.Require().NoError(err, "look up the restored gateway client")
	s.Assert().True(exists, "the gateway client exists with the derived ID")
	exists, err = s.driver.KeycloakClientExists(ctx, consoleClientID(fx.ref.ClientID))
	s.Require().NoError(err, "look up the restored console client")
	s.Assert().Equal(fx.consoleClient, exists, "the console client exists with the derived ID when the environment deploys a console")
	s.assertOwnersUseGateway(t, fx, "after")
	// The JWT signing key is not backed up: OpenShell's certificate generator
	// creates a new one for the restored gateway (GTW-BKP-05).
	restoredKID := s.gatewayJWTKID(t, running.Namespace)
	s.Assert().NotEmpty(restoredKID, "restored gateway JWT kid")
	s.Assert().NotEqual(fx.jwtKID, restoredKID, "the restored gateway signs with a new JWT key")
	s.Assert().Equal(fx.access, s.gatewayAccessSummary(t, running.ID), "same role bindings")

	db, err := s.openGatewayDatabaseServer(ctx)
	s.Require().NoError(err, "reach the gateway database server")
	s.Assert().Equal(fx.markerRows, s.readMarkerRows(t, db, gatewayDatabaseName(running.ID)), "same database rows")

	vault, closeVault, err := s.openGatewayVault(ctx, running.Namespace)
	s.Require().NoError(err, "log in to Vault as the restored gateway")
	defer closeVault()
	for name, want := range fx.providerData {
		got, readErr := vault.ReadProviderSecret(ctx, name)
		s.Require().NoErrorf(readErr, "read restored provider secret %s", name)
		s.Assert().Truef(mapsEqual(want, got), "provider secret %s equals the one before the backup", name)
	}

	account, err := s.freshAdmin().OpenShellGatewayServiceAccounts().Get(ctx, running.ID, fx.serviceAccount.ID)
	s.Require().NoError(err, "read the restored service account")
	s.Assert().Equal(fx.serviceAccount.ClientID, account.ClientID, "service account keeps its client ID")
	s.Assert().Equal(sdktypes.OpenShellGatewayServiceAccountStatusReady, account.Status, "restored service account is ready")
	s.Assert().Equal(fx.saWorkspaces, slices.Sorted(slices.Values(account.Workspaces)), "restored service account lists the same workspaces")
	s.Assert().Truef(restoreCheckPassed(restore, backupcontract.CheckServiceAccounts), "service-account grants moved to the new subject")
	if account.Subject != fx.serviceAccount.Subject {
		s.Logf("service account subject changed on restore (Keycloak assigns a new one); workspace grants were moved")
	}
}

// assertSandboxRebuild checks that the backed-up sandbox is listed, not
// started, and that a platform:admin rebuild brings it back; the restored
// service account then uses it with its original client ID and secret.
// Verifies: GTW-BKP-13.01, GTW-BKP-13.02
func (s *E2ESuite) assertSandboxRebuild(t *testing.T, padmin apiFn, fx *backupFixture, restore *sdktypes.GatewayRestore) {
	ctx := t.Context()
	entry := backupWorkspace + "/" + fx.sandbox
	state := restoreSandboxState(restore, backupWorkspace, fx.sandbox)
	s.Require().Equalf(backupcontract.RebuildPending, state, "sandbox %s is listed pending (sandboxes %+v)", entry, restore.Sandboxes)
	podNS := sandboxPodNamespace(fx.gateway.WorkspaceMode, fx.gateway.Namespace, backupWorkspace)
	podName := sandboxPodName(fx.gateway.WorkspaceMode, backupWorkspace, fx.sandbox)
	_, err := s.clients.Kube.CoreV1().Pods(podNS).Get(ctx, podName, metav1.GetOptions{})
	s.Assert().Truef(apierrors.IsNotFound(err), "sandbox %s is not running before a rebuild is requested (err %v)", entry, err)

	s.runner.Show("POST %s/api/hypershell/v1/gateway_restores/%s/rebuild_sandboxes  # %s", s.apiHost, restore.ID, entry)
	status, body, err := padmin().RawJSON(ctx, http.MethodPost, "/gateway_restores/"+restore.ID+"/rebuild_sandboxes",
		map[string]any{"sandboxes": []string{entry}})
	s.Require().NoError(err, "request a sandbox rebuild")
	s.Require().Equalf(http.StatusAccepted, status, "rebuild request accepted (body: %s)", string(body))

	var last *sdktypes.GatewayRestore
	err = harness.Poll(ctx, 5*time.Second, durationSecondsEnv("E2E_SANDBOX_TIMEOUT", 120*time.Second)+2*time.Minute, func(ctx context.Context) (bool, error) {
		r, getErr := padmin().GatewayRestores().Get(ctx, restore.ID)
		if getErr != nil {
			return false, nil
		}
		last = r
		switch restoreSandboxState(r, backupWorkspace, fx.sandbox) {
		case backupcontract.RebuildRebuilt:
			return true, nil
		case backupcontract.RebuildFailed:
			return false, fmt.Errorf("sandbox %s rebuild failed (sandboxes %+v)", entry, r.Sandboxes)
		}
		return false, nil
	})
	s.Require().NoErrorf(err, "sandbox %s rebuilt (last %+v)", entry, last)

	// The restored service account, with its original client ID and secret,
	// reaches the rebuilt sandbox in its workspace.
	local := s.registerServiceAccountCLI(t, fx, "bkp-after")
	s.Require().NoError(pollNoCtx(durationSecondsEnv("E2E_SANDBOX_TIMEOUT", 120*time.Second), 5*time.Second, func() bool {
		_, cliErr := s.cli(t, local, "sandbox", "exec", "-n", fx.sandbox, "--", "id", "-u")
		return cliErr == nil
	}), "the restored service account uses the rebuilt sandbox %s", entry)
}

func restoreSandboxState(r *sdktypes.GatewayRestore, workspace, name string) string {
	for _, sb := range r.Sandboxes {
		if sb.Workspace == workspace && sb.Name == name {
			return sb.RebuildState
		}
	}
	return ""
}

// restoreToSecondCluster restores the backup onto another ManagedCluster of
// the hub that has a backup store. The local Kind environment registers one
// ManagedCluster (local-kind), so there this case is skipped; it runs in
// multi-cluster environments.
// Verifies: GTW-BKP-11.02
func (s *E2ESuite) restoreToSecondCluster(t *testing.T, padmin apiFn, fx *backupFixture, backup *sdktypes.GatewayBackup, restores *[]string) {
	ctx := t.Context()
	list, err := s.freshAdmin().ManagedClusters().List(ctx, nil)
	s.Require().NoError(err, "list ManagedClusters")
	var target *sdktypes.ManagedCluster
	for i := range list.Items {
		c := &list.Items[i]
		if c.ID != fx.gateway.ClusterID && slices.Contains(c.Capabilities, backupcontract.CapabilityGatewayBackup) {
			target = c
			break
		}
	}
	if target == nil {
		t.Skipf("no second ManagedCluster advertises %s: restore onto another cluster with target_cluster runs only in multi-cluster environments (the local Kind environment registers only %s)",
			backupcontract.CapabilityGatewayBackup, fx.clusterName)
	}
	s.deleteBackupGateway(t, fx.gateway.ID, fx.gateway.Namespace)
	restore := s.createRestoreWhenFinalized(t, padmin, backup.ID, target.Name)
	*restores = append(*restores, restore.ID)
	s.Require().Equal(target.ID, restore.ClusterID, "target_cluster resolves to the named cluster")
	restore = s.waitRestoreTerminal(t, padmin, restore.ID)
	s.Require().Equalf(backupPhaseSucceeded, restore.Phase, "restore onto %s: %s (checks %+v)", target.Name, restore.Message, restore.Checks)
	gw, err := s.freshAdmin().Gateways().Get(ctx, fx.gateway.ID)
	s.Require().NoError(err, "read the gateway restored onto the second cluster")
	s.Assert().Equal(target.ID, gw.ClusterID, "the gateway lives on the second cluster")
	s.Assert().Equal(fx.gateway.Namespace, gw.Namespace, "same namespace on the second cluster")
}

// cleanupBackupRecords deletes the step's restores, then its backups (whose
// objects the controller then removes from the bucket, GTW-BKP-15).
func (s *E2ESuite) cleanupBackupRecords(padmin apiFn, restores *[]string, backups *[]*sdktypes.GatewayBackup) {
	if envOrDefault("E2E_SKIP_CLEANUP", "") == "1" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	for _, id := range *restores {
		if err := padmin().GatewayRestores().Delete(ctx, id); err != nil {
			s.Logf("delete GatewayRestore %s: %v", id, err)
		}
	}
	for _, b := range *backups {
		if err := padmin().GatewayBackups().Delete(ctx, b.ID); err != nil {
			s.Logf("delete GatewayBackup %s: %v", b.ID, err)
		}
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

func randomHex(t *testing.T, n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("random bytes: %v", err)
	}
	return hex.EncodeToString(buf)
}

// refreshingClient returns an apiFn for creds that re-acquires the token when
// it is older than two minutes; Keycloak access tokens last five.
func (s *E2ESuite) refreshingClient(t *testing.T, creds driver.Credentials) apiFn {
	var mu sync.Mutex
	var client *apiclient.Client
	var at time.Time
	return func() *apiclient.Client {
		mu.Lock()
		defer mu.Unlock()
		if client == nil || time.Since(at) > 2*time.Minute {
			tok, err := s.driver.AcquireOIDCToken(t.Context(), creds)
			if err == nil {
				var api *apiclient.Client
				if api, err = s.driver.APIClient(t.Context(), tok); err == nil {
					client, at = api, time.Now()
				}
			}
			if client == nil {
				s.Require().NoErrorf(err, "acquire an API client for %s", creds.Username)
			}
		}
		return client
	}
}

// freshAdmin re-acquires the suite admin's token when it is older than two
// minutes and returns the admin client.
func (s *E2ESuite) freshAdmin() *apiclient.Client {
	if time.Since(s.adminTokenAt) > 2*time.Minute {
		if err := s.refreshAdminToken(); err == nil {
			s.adminTokenAt = time.Now()
		}
	}
	return s.admin
}

// waitBackupGatewayReady waits, with a token that stays fresh, for one gateway
// response that passes primaryGatewayReadiness: Running, current generation
// observed, every provisioning condition Complete, route address published.
// Running alone is not enough: the health reconciler can promote the gateway
// before the provisioning pass has ensured the gateway bootstrap admin and
// published DefaultWorkspaceBootstrapReady, and a service account created in
// that window is not added to the default workspace (GTW-BOOT-01), so its
// sandbox create is denied with not_workspace_member.
func (s *E2ESuite) waitBackupGatewayReady(t *testing.T, id string) *sdktypes.Gateway {
	timeout := durationSecondsEnv("E2E_PROVISION_TIMEOUT", 180*time.Second) +
		durationSecondsEnv("E2E_CONDITIONS_SETTLE_TIMEOUT", 60*time.Second)
	ready, last, err := waitPrimaryGatewayReady(t.Context(), 5*time.Second, timeout, func(ctx context.Context) (*sdktypes.Gateway, error) {
		return s.freshAdmin().Gateways().Get(ctx, id)
	})
	if err != nil {
		s.dumpGatewayDiagnostics(t, id, last)
		s.Require().NoErrorf(err, "gateway %s never became ready", id)
	}
	return ready
}

// deleteBackupGateway is deleteGatewayAndWaitGC with a token that stays fresh.
func (s *E2ESuite) deleteBackupGateway(t *testing.T, id, ns string) {
	ctx := t.Context()
	s.runner.Show("DELETE /gateways/%s  # then expect namespace %s to be garbage-collected", id, ns)
	s.Require().NoError(harness.Poll(ctx, 2*time.Second, 60*time.Second, func(ctx context.Context) (bool, error) {
		status, body, err := s.freshAdmin().RawJSON(ctx, http.MethodDelete, "/gateways/"+id, nil)
		if err != nil {
			return false, err
		}
		switch status {
		case http.StatusNoContent, http.StatusOK, http.StatusAccepted:
			return true, nil
		case http.StatusServiceUnavailable:
			return false, nil
		default:
			return false, fmt.Errorf("delete gateway status %d: %s", status, body)
		}
	}), "delete gateway %s", id)
	gc := durationSecondsEnv("E2E_GC_TIMEOUT", 180*time.Second)
	s.Require().NoError(harness.Poll(ctx, time.Second, gc, func(ctx context.Context) (bool, error) {
		status, _, err := s.freshAdmin().RawJSON(ctx, http.MethodGet, "/gateways/"+id, nil)
		return err == nil && status == http.StatusNotFound, nil
	}), "deleted gateway %s reaches 404", id)
	s.Require().NoError(s.waitNamespaceGone(ctx, ns, gc), "namespace %s garbage-collected after delete", ns)
}
