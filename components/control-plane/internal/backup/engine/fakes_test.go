package engine

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
	"github.com/openshift-online/hypershell/components/control-plane/internal/backup"
	"github.com/openshift-online/hypershell/components/control-plane/internal/backup/agentjob"
	"github.com/openshift-online/hypershell/components/control-plane/internal/backup/backupfake"
	"github.com/openshift-online/hypershell/components/control-plane/internal/backup/gatewaydb"
	"github.com/openshift-online/hypershell/components/control-plane/internal/defaultworkspace"
	datamodelv1 "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/datamodelv1"
	openshellv1 "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/openshellv1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/restorehold"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

const (
	testGatewayID = "2abcGATEWAY"
	testNamespace = "openshell-0011223344"
	testBackupID  = "2abcBACKUP"
	testRestoreID = "2abcRESTORE"
	testClusterA  = "cluster-a"
	testClusterB  = "cluster-b"

	secretConsole = "console-secret-value"
	// newConsoleSecret is the secret normal provisioning gives the console
	// client it creates for a restored gateway.
	newConsoleSecret = "new-console-secret-value"
	secretAccount    = "account-secret-value"
	secretRowValue   = "row-secret-value"
	secretProviderV  = "provider-secret-value"
)

// --- API fakes ---

type fakeBackups struct {
	pb.GatewayBackupServiceClient
	mu        sync.Mutex
	record    *pb.GatewayBackup
	updates   []*pb.UpdateGatewayBackupStatusRequest
	snapshot  *pb.GetGatewayBackupSnapshotResponse
	snapErr   error
	getErr    error
	notFound  bool
	getCalled int
}

func (f *fakeBackups) GetGatewayBackup(_ context.Context, in *pb.GetGatewayBackupRequest, _ ...grpc.CallOption) (*pb.GetGatewayBackupResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.getCalled++
	if f.getErr != nil {
		return nil, f.getErr
	}
	if f.notFound || f.record == nil {
		return nil, status.Error(codes.NotFound, "not found")
	}
	return &pb.GetGatewayBackupResponse{GatewayBackup: proto.Clone(f.record).(*pb.GatewayBackup)}, nil
}

func (f *fakeBackups) UpdateGatewayBackupStatus(_ context.Context, in *pb.UpdateGatewayBackupStatusRequest, _ ...grpc.CallOption) (*pb.UpdateGatewayBackupStatusResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updates = append(f.updates, proto.Clone(in).(*pb.UpdateGatewayBackupStatusRequest))
	if f.record != nil {
		f.record.Phase, f.record.Message = in.GetPhase(), in.GetMessage()
		if in.ManifestJson != nil {
			f.record.ManifestJson = in.GetManifestJson()
		}
		f.record.StartedAt, f.record.CompletedAt = in.GetStartedAt(), in.GetCompletedAt()
	}
	return &pb.UpdateGatewayBackupStatusResponse{GatewayBackup: f.record}, nil
}

func (f *fakeBackups) GetGatewayBackupSnapshot(context.Context, *pb.GetGatewayBackupSnapshotRequest, ...grpc.CallOption) (*pb.GetGatewayBackupSnapshotResponse, error) {
	if f.snapErr != nil {
		return nil, f.snapErr
	}
	return f.snapshot, nil
}

type fakeGateways struct {
	pb.GatewayServiceClient
	mu        sync.Mutex
	gw        *pb.Gateway
	notFound  bool
	statusSet []string
}

func (f *fakeGateways) GetGateway(_ context.Context, in *pb.GetGatewayRequest, _ ...grpc.CallOption) (*pb.GetGatewayResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.notFound || f.gw == nil {
		return nil, status.Error(codes.NotFound, "gateway not found")
	}
	return &pb.GetGatewayResponse{Gateway: proto.Clone(f.gw).(*pb.Gateway)}, nil
}

func (f *fakeGateways) UpdateGateway(_ context.Context, in *pb.UpdateGatewayRequest, _ ...grpc.CallOption) (*pb.UpdateGatewayResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if in.Status != nil {
		f.statusSet = append(f.statusSet, in.GetStatus())
	}
	return &pb.UpdateGatewayResponse{Gateway: f.gw}, nil
}

type fakeRestores struct {
	pb.GatewayRestoreServiceClient
	mu         sync.Mutex
	record     *pb.GatewayRestore
	updates    []*pb.UpdateGatewayRestoreStatusRequest
	reactivate []*pb.ReactivateGatewayRequest
	restoreSA  []*pb.RestoreServiceAccountClientsRequest
	complete   []*pb.CompleteRestoredServiceAccountsRequest
	accounts   []*pb.RestoredServiceAccount
	onReact    func()
	// onRestore stands in for the API server's service-account provisioner;
	// returning false reports every account in error.
	onRestore func() bool
	reactErr  error
}

func (f *fakeRestores) GetGatewayRestore(context.Context, *pb.GetGatewayRestoreRequest, ...grpc.CallOption) (*pb.GetGatewayRestoreResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.record == nil {
		return nil, status.Error(codes.NotFound, "not found")
	}
	return &pb.GetGatewayRestoreResponse{GatewayRestore: proto.Clone(f.record).(*pb.GatewayRestore)}, nil
}

func (f *fakeRestores) UpdateGatewayRestoreStatus(_ context.Context, in *pb.UpdateGatewayRestoreStatusRequest, _ ...grpc.CallOption) (*pb.UpdateGatewayRestoreStatusResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updates = append(f.updates, proto.Clone(in).(*pb.UpdateGatewayRestoreStatusRequest))
	r := f.record
	r.Phase, r.Message = in.GetPhase(), in.GetMessage()
	r.StartedAt, r.CompletedAt = in.GetStartedAt(), in.GetCompletedAt()
	if in.ChecksJson != nil {
		r.ChecksJson = in.GetChecksJson()
	}
	if in.SandboxesJson != nil {
		// The API server's merge: a stored requested entry stays requested
		// when the write shows it pending or failed.
		next := parseSandboxes(in.GetSandboxesJson())
		backupcontract.KeepRequested(parseSandboxes(r.GetSandboxesJson()), next)
		merged, err := json.Marshal(next)
		if err != nil {
			return nil, err
		}
		r.SandboxesJson = string(merged)
	}
	if in.ProviderSecretsRestored != nil {
		r.ProviderSecretsRestored = in.GetProviderSecretsRestored()
	}
	if in.CompletedSteps != nil {
		r.CompletedSteps = in.GetCompletedSteps()
	}
	if in.CheckingStartedAt != nil {
		r.CheckingStartedAt = in.GetCheckingStartedAt()
	}
	if in.HoldsGateway != nil {
		r.HoldsGateway = in.GetHoldsGateway()
	}
	return &pb.UpdateGatewayRestoreStatusResponse{GatewayRestore: proto.Clone(r).(*pb.GatewayRestore)}, nil
}

func (f *fakeRestores) ReactivateGateway(_ context.Context, in *pb.ReactivateGatewayRequest, _ ...grpc.CallOption) (*pb.ReactivateGatewayResponse, error) {
	f.mu.Lock()
	f.reactivate = append(f.reactivate, proto.Clone(in).(*pb.ReactivateGatewayRequest))
	hook, reactErr := f.onReact, f.reactErr
	f.mu.Unlock()
	if reactErr != nil {
		return nil, reactErr
	}
	if hook != nil {
		hook()
	}
	return &pb.ReactivateGatewayResponse{GatewayId: testGatewayID}, nil
}

func (f *fakeRestores) RestoreServiceAccountClients(_ context.Context, in *pb.RestoreServiceAccountClientsRequest, _ ...grpc.CallOption) (*pb.RestoreServiceAccountClientsResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.restoreSA = append(f.restoreSA, proto.Clone(in).(*pb.RestoreServiceAccountClientsRequest))
	if f.onRestore != nil && !f.onRestore() {
		failed := make([]*pb.RestoredServiceAccount, 0, len(f.accounts))
		for _, a := range f.accounts {
			failed = append(failed, &pb.RestoredServiceAccount{Id: a.GetId(), OldSubject: a.GetOldSubject(), Status: accountError})
		}
		return &pb.RestoreServiceAccountClientsResponse{ServiceAccounts: failed}, nil
	}
	return &pb.RestoreServiceAccountClientsResponse{ServiceAccounts: f.accounts}, nil
}

func (f *fakeRestores) CompleteRestoredServiceAccounts(_ context.Context, in *pb.CompleteRestoredServiceAccountsRequest, _ ...grpc.CallOption) (*pb.CompleteRestoredServiceAccountsResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	// Like the API server, accept the outcomes only while Restoring.
	if f.record.GetPhase() != RestorePhaseRestoring {
		return nil, status.Error(codes.PermissionDenied, "the restore is not Restoring")
	}
	f.complete = append(f.complete, proto.Clone(in).(*pb.CompleteRestoredServiceAccountsRequest))
	return &pb.CompleteRestoredServiceAccountsResponse{}, nil
}

func (f *fakeRestores) last() *pb.GatewayRestore {
	f.mu.Lock()
	defer f.mu.Unlock()
	return proto.Clone(f.record).(*pb.GatewayRestore)
}

// --- port fakes ---

type fakeCluster struct {
	mu         sync.Mutex
	namespaces map[string]bool
	ensured    []string
}

func newFakeCluster() *fakeCluster {
	return &fakeCluster{namespaces: map[string]bool{}}
}

func (c *fakeCluster) NamespaceExists(_ context.Context, ns string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.namespaces[ns], nil
}

func (c *fakeCluster) EnsureNamespace(_ context.Context, ns string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.namespaces[ns] = true
	c.ensured = append(c.ensured, ns)
	return nil
}

type fakeKeycloak struct {
	mu       sync.Mutex
	clients  map[string]string // clientID -> secret
	subjects map[string]string
	created  []string
}

func newFakeKeycloak() *fakeKeycloak { return &fakeKeycloak{clients: map[string]string{}} }

func (k *fakeKeycloak) ClientExists(_ context.Context, id string) (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	_, ok := k.clients[id]
	return ok, nil
}

func (k *fakeKeycloak) ServiceAccountClientSecret(_ context.Context, _, id string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	s, ok := k.clients[id]
	if !ok {
		return "", fmt.Errorf("client %s missing", id)
	}
	return s, nil
}

func (k *fakeKeycloak) EnsureGatewayClient(_ context.Context, id string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, ok := k.clients[id]; !ok {
		k.clients[id] = ""
		k.created = append(k.created, id)
	}
	return nil
}

func (k *fakeKeycloak) ServiceAccountSubject(_ context.Context, id string) (string, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, ok := k.clients[id]; !ok {
		return "", false, nil
	}
	if s, ok := k.subjects[id]; ok {
		return s, true, nil
	}
	return "new-subject", true, nil
}

type fakeDatabase struct {
	mu          sync.Mutex
	dump        *gatewaydb.Dump
	dumpErr     error
	exists      map[string]bool
	provisioned []string
	loaded      *gatewaydb.Dump
	loadErr     error
	// loadErrs fail the next Load calls in order before loadErr applies.
	loadErrs    []error
	loadCalls   int
	dumpCalls   int
	onProvision func()
}

func (d *fakeDatabase) Dump(context.Context, string) (*gatewaydb.Dump, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.dumpCalls++
	if d.dumpErr != nil {
		return nil, d.dumpErr
	}
	return d.dump, nil
}

func (d *fakeDatabase) Exists(_ context.Context, id string) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.exists[id], nil
}

func (d *fakeDatabase) Provision(_ context.Context, _, id string) error {
	d.mu.Lock()
	hook := d.onProvision
	d.provisioned = append(d.provisioned, id)
	d.mu.Unlock()
	if hook != nil {
		hook()
	}
	return nil
}

func (d *fakeDatabase) Load(_ context.Context, _ string, dump *gatewaydb.Dump) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.loadCalls++
	if len(d.loadErrs) > 0 {
		err := d.loadErrs[0]
		d.loadErrs = d.loadErrs[1:]
		return err
	}
	if d.loadErr != nil {
		return d.loadErr
	}
	d.loaded = dump
	return nil
}

type fakeVault struct {
	mu      sync.Mutex
	mounts  map[string]bool
	ensured []string
}

func (v *fakeVault) MountExists(_ context.Context, ns string) (bool, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.mounts[ns], nil
}

func (v *fakeVault) EnsureMount(_ context.Context, ns string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.ensured = append(v.ensured, ns)
	return nil
}

// fakeAgent seals provider secrets like the real agent, under its own KEK,
// and uploads them to the fake store; in restore mode it verifies like the
// real agent before reporting entries written.
type fakeAgent struct {
	mu       sync.Mutex
	store    *backupfake.Store
	kek      backup.KEK
	entries  []backupcontract.ProviderSecretEntry
	requests []agentjob.Request
	written  []backupcontract.ProviderSecretEntry
	err      error
}

func (a *fakeAgent) Run(ctx context.Context, req agentjob.Request) (*backup.AgentReport, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.requests = append(a.requests, req)
	if a.err != nil {
		return nil, a.err
	}
	key := keyFromURL(req.ObjectURL)
	if req.Mode == backup.AgentModeBackup {
		plain, _ := json.Marshal(a.entries)
		dk, _ := backup.NewDataKey()
		sealed, _ := backup.Seal(dk, plain, req.Binding.AAD())
		wrapped, err := a.kek.Wrap(ctx, dk, req.Binding.AAD())
		if err != nil {
			return nil, err
		}
		if err := a.store.Put(ctx, key, sealed.Ciphertext); err != nil {
			return nil, err
		}
		return &backup.AgentReport{Mode: req.Mode, EntryCount: int64(len(a.entries)), Size: sealed.Size, SHA256: sealed.SHA256,
			CiphertextSize: sealed.CiphertextSize, CiphertextSHA256: sealed.CiphertextSHA256, WrappedKey: wrapped}, nil
	}
	data, err := a.store.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	exp := req.Expect
	if err := backup.VerifyDigest("ciphertext", data, exp.CiphertextSize, exp.CiphertextSHA256); err != nil {
		return &backup.AgentReport{FailedCheck: "ciphertext sha256"}, err
	}
	dk, err := a.kek.Unwrap(ctx, exp.WrappedKey, req.Binding.AAD())
	if err != nil {
		return nil, err
	}
	plain, err := backup.Open(dk, data, req.Binding.AAD())
	if err != nil {
		return nil, err
	}
	var entries []backupcontract.ProviderSecretEntry
	_ = json.Unmarshal(plain, &entries)
	a.written = entries
	return &backup.AgentReport{Mode: req.Mode, EntryCount: int64(len(entries)), EntriesWritten: int64(len(entries))}, nil
}

func keyFromURL(u string) string {
	const prefix = "https://store.test/"
	rest := u[len(prefix):]
	for i := 0; i < len(rest); i++ {
		if rest[i] == '?' {
			return rest[:i]
		}
	}
	return rest
}

type fakeSession struct {
	mu        sync.Mutex
	members   []defaultworkspace.WorkspaceMember
	sandboxes map[string]*openshellv1.Sandbox
	created   []*openshellv1.CreateSandboxRequest
	deleted   []string
	createErr error
}

func (s *fakeSession) ListWorkspaceMembers(context.Context) ([]defaultworkspace.WorkspaceMember, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]defaultworkspace.WorkspaceMember(nil), s.members...), nil
}

func (s *fakeSession) AddWorkspaceMember(_ context.Context, ws, subject string, role openshellv1.WorkspaceRole) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.members {
		if m.Workspace == ws && m.Subject == subject {
			return nil
		}
	}
	s.members = append(s.members, defaultworkspace.WorkspaceMember{Workspace: ws, Subject: subject, Role: role})
	return nil
}

func (s *fakeSession) RemoveWorkspaceMember(_ context.Context, ws, subject string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.members[:0]
	for _, m := range s.members {
		if m.Workspace == ws && m.Subject == subject {
			continue
		}
		out = append(out, m)
	}
	s.members = out
	return nil
}

func (s *fakeSession) GetSandbox(_ context.Context, ws, name string) (*openshellv1.Sandbox, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sandboxes[ws+"/"+name], nil
}

func (s *fakeSession) DeleteSandbox(_ context.Context, ws, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sandboxes, ws+"/"+name)
	s.deleted = append(s.deleted, ws+"/"+name)
	return nil
}

func (s *fakeSession) CreateSandbox(_ context.Context, req *openshellv1.CreateSandboxRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.createErr != nil {
		return s.createErr
	}
	s.created = append(s.created, req)
	return nil
}

func (s *fakeSession) Close() error { return nil }

type fakeWorkspaces struct{ session *fakeSession }

func (w *fakeWorkspaces) Open(context.Context, defaultworkspace.AdminSpec) (GatewayAPI, error) {
	return w.session, nil
}

type fakeQueue struct {
	mu          sync.Mutex
	reactivated int
	onReact     func()
}

func (q *fakeQueue) Reactivate(*pb.Gateway) bool {
	q.mu.Lock()
	q.reactivated++
	hook := q.onReact
	q.mu.Unlock()
	if hook != nil {
		hook()
	}
	return true
}

// fakeRoleBindings records the gateways whose RoleBindings the restore
// re-drove through the Role Bridge queue.
type fakeRoleBindings struct {
	mu          sync.Mutex
	reactivated []string
	onReact     func() error
}

func (b *fakeRoleBindings) ReactivateGateway(_ context.Context, gatewayID string) error {
	b.mu.Lock()
	b.reactivated = append(b.reactivated, gatewayID)
	hook := b.onReact
	b.mu.Unlock()
	if hook != nil {
		return hook()
	}
	return nil
}

// --- fixtures ---

func ptr[T any](v T) *T { return &v }

func testGateway(phase string) *pb.Gateway {
	oidc := `{"client_id":"` + testGatewayID + `","audience":"` + testGatewayID + `","issuer":"https://kc.test/realms/hypershell"}`
	return &pb.Gateway{
		Metadata:  &pb.ObjectReference{Id: testGatewayID},
		Name:      "gw",
		Namespace: testNamespace,
		Oidc:      &oidc,
		Phase:     &phase,
		ProvisioningConditions: []*pb.ProvisioningCondition{{
			Type: "GatewayDeployed", ConditionStatus: pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_COMPLETE,
		}},
	}
}

func recordJSON(targetBundle string) string {
	rec := map[string]any{
		"id": testGatewayID, "name": "gw", "namespace": testNamespace,
		"oidc":            `{"client_id":"` + testGatewayID + `","audience":"` + testGatewayID + `","issuer":"https://kc.test/realms/hypershell"}`,
		"deployed_bundle": "bundle-1",
	}
	if targetBundle != "" {
		rec["target_bundle"] = targetBundle
	}
	b, _ := json.Marshal(rec)
	return string(b)
}

func sandboxRow(id, workspace, name string, sb *openshellv1.Sandbox) []*string {
	payload, _ := proto.Marshal(sb)
	return []*string{ptr(id), ptr("sandbox"), ptr(name), ptr(workspace), ptr(`\x` + hex.EncodeToString(payload))}
}

func testDump(migration int64) *gatewaydb.Dump {
	sb1 := &openshellv1.Sandbox{
		Metadata: &datamodelv1.ObjectMeta{Id: "sb-1", Name: "agent-1", Labels: map[string]string{"team": "a"},
			Annotations: map[string]string{"note": "keep", "internal.openshell.ai/owner": "gateway"}},
		Spec: &openshellv1.SandboxSpec{LogLevel: "info", ProviderAttachmentEpoch: "epoch-7", Environment: map[string]string{"K": secretRowValue}},
	}
	sb2 := &openshellv1.Sandbox{Metadata: &datamodelv1.ObjectMeta{Id: "sb-2", Name: "agent-2"}, Spec: &openshellv1.SandboxSpec{}}
	return &gatewaydb.Dump{
		Tables: []gatewaydb.Table{{Name: "objects"}},
		Data: map[string]*gatewaydb.TableData{
			"objects": {
				Columns: []string{"id", "object_type", "name", "workspace", "payload"},
				Rows: [][]*string{
					sandboxRow("sb-1", "dev", "agent-1", sb1),
					sandboxRow("sb-2", "ci", "agent-2", sb2),
				},
			},
		},
		OpenShellMigration: migration,
	}
}

type harness struct {
	store     *backupfake.Store
	kek       backup.KEK
	agentKEK  backup.KEK
	backups   *fakeBackups
	restores  *fakeRestores
	gateways  *fakeGateways
	cluster   *fakeCluster
	keycloak  *fakeKeycloak
	db        *fakeDatabase
	vault     *fakeVault
	agent     *fakeAgent
	session   *fakeSession
	queue     *fakeQueue
	bindings  *fakeRoleBindings
	hold      *restorehold.Registry
	settings  Settings
	now       time.Time
	backupEng *BackupEngine
	restore   *RestoreEngine
}

func newHarness() *harness {
	h := &harness{
		store:    backupfake.NewStore(),
		kek:      backupfake.KEK(1),
		agentKEK: backupfake.KEK(100),
		cluster:  newFakeCluster(),
		keycloak: newFakeKeycloak(),
		db:       &fakeDatabase{dump: testDump(10), exists: map[string]bool{}},
		vault:    &fakeVault{mounts: map[string]bool{}},
		session:  &fakeSession{sandboxes: map[string]*openshellv1.Sandbox{}},
		queue:    &fakeQueue{},
		bindings: &fakeRoleBindings{},
		hold:     restorehold.New(nil),
		gateways: &fakeGateways{gw: testGateway("Running")},
		now:      time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC),
	}
	h.agent = &fakeAgent{store: h.store, kek: h.agentKEK, entries: []backupcontract.ProviderSecretEntry{
		{Path: "openshell/provider-credentials/a", Data: map[string]string{"token": secretProviderV}},
		{Path: "openshell/provider-credentials/b", Data: map[string]string{"token": "two"}},
		{Path: "openshell/provider-credentials/c", Data: map[string]string{"token": "three"}},
	}}
	h.cluster.namespaces[testNamespace] = true
	h.keycloak.clients[testGatewayID] = ""
	h.keycloak.clients[testGatewayID+"-console"] = secretConsole
	h.keycloak.clients["hs-sa-1"] = secretAccount
	h.backups = &fakeBackups{
		record: &pb.GatewayBackup{Metadata: &pb.ObjectReference{Id: testBackupID}, GatewayId: testGatewayID, ClusterId: testClusterA, Phase: PhasePending, CreatedBy: "admin"},
		snapshot: &pb.GetGatewayBackupSnapshotResponse{
			RecordJson:          recordJSON(""),
			RoleBindingsJson:    `[{"id":"rb-1","subject":"user-1","role":"gateway:user"}]`,
			ServiceAccountsJson: `[{"id":"sa-1","name":"bot","role":"openshell-user","keycloak_client_id":"hs-sa-1","subject":"old-subject","status":"ready","expires_at":"2027-01-01T00:00:00Z"},{"id":"sa-2","name":"gone","keycloak_client_id":"hs-sa-2","status":"revoked"}]`,
		},
	}
	h.settings = Settings{
		ClusterID: testClusterA, ClusterName: "hyp0-spoke1", DeployedBundle: "bundle-1", PinnedMigration: 10,
		Store: h.store, KEK: h.kek, PollInterval: time.Millisecond, ReadyTimeout: time.Second, ChecksTimeout: time.Second,
		SandboxTimeout: time.Second, StepTimeout: 100 * time.Millisecond, Now: func() time.Time { h.now = h.now.Add(10 * time.Millisecond); return h.now },
	}
	h.backupEng = &BackupEngine{Settings: h.settings, Backups: h.backups, Gateways: h.gateways, Cluster: h.cluster, Keycloak: h.keycloak, Database: h.db, Agent: h.agent}
	return h
}

// destroyGateway simulates deletion and finalization: the gateway's
// namespace, database, Vault mount, and clients are gone.
func (h *harness) destroyGateway() {
	delete(h.cluster.namespaces, testNamespace)
	h.keycloak.clients = map[string]string{}
	h.gateways.gw = nil
}

func (h *harness) restoreEngine(cluster string) *RestoreEngine {
	h.restores = &fakeRestores{
		record: &pb.GatewayRestore{Metadata: &pb.ObjectReference{Id: testRestoreID}, BackupId: testBackupID, GatewayId: testGatewayID,
			ClusterId: cluster, Phase: RestorePhasePending, CreatedBy: "admin", RebuildSandboxes: "none"},
		accounts: []*pb.RestoredServiceAccount{{Id: "sa-1", OldSubject: "old-subject", NewSubject: "new-subject", Status: "restoring"}},
	}
	s := h.settings
	s.ClusterID = cluster
	// ReactivateGateway makes the gateway live again.
	h.restores.onReact = func() {
		h.gateways.mu.Lock()
		h.gateways.gw = testGateway("Running")
		h.gateways.mu.Unlock()
	}
	// The API server's provisioner recreates the service-account clients. Like
	// the real provisioner, it needs the gateway client and its roles.
	h.restores.onRestore = func() bool {
		h.keycloak.mu.Lock()
		defer h.keycloak.mu.Unlock()
		if _, ok := h.keycloak.clients[testGatewayID]; !ok {
			return false
		}
		h.keycloak.clients["hs-sa-1"] = secretAccount
		return true
	}
	// Normal provisioning of the released gateway creates the console client
	// with a new secret when it is missing.
	h.queue.onReact = func() {
		if _, held, _ := h.hold.Held(context.Background(), testGatewayID); held {
			return
		}
		h.keycloak.mu.Lock()
		defer h.keycloak.mu.Unlock()
		if _, ok := h.keycloak.clients[testGatewayID+"-console"]; !ok {
			h.keycloak.clients[testGatewayID+"-console"] = newConsoleSecret
			h.keycloak.created = append(h.keycloak.created, testGatewayID+"-console")
		}
	}
	h.agent.requests = nil
	h.session.members = []defaultworkspace.WorkspaceMember{
		{Workspace: "dev", Subject: "old-subject", Role: openshellv1.WorkspaceRole_WORKSPACE_ROLE_USER},
		{Workspace: "ci", Subject: "old-subject", Role: openshellv1.WorkspaceRole_WORKSPACE_ROLE_USER},
		{Workspace: "dev", Subject: "human", Role: openshellv1.WorkspaceRole_WORKSPACE_ROLE_ADMIN},
	}
	h.restore = &RestoreEngine{
		Settings: s, Restores: h.restores, Gateways: h.gateways, Cluster: h.cluster, Keycloak: h.keycloak,
		Database: h.db, Vault: h.vault, Agent: h.agent, Workspaces: &fakeWorkspaces{session: h.session}, Queue: h.queue,
		RoleBindings: h.bindings, Hold: h.hold,
	}
	return h.restore
}
