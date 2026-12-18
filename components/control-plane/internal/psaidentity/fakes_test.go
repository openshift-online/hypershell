package psaidentity

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/serviceaccountkeycloak"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

type fakeClient struct {
	uuid, userID string
	enabled      bool
	imported     bool
}

// fakeKeycloak records the order of calls and keeps clients in memory.
type fakeKeycloak struct {
	mu      sync.Mutex
	calls   []string
	clients map[string]*fakeClient
	next    int
	// idpRefused makes converge fail like a client write that Keycloak refuses
	// with the identity-provider error: no client is created or changed.
	idpRefused bool
	listErr    error
	convErr    error
	deleteErr  error
	// kube and namespace let converge assert that the ServiceAccount exists.
	kube        kubernetes.Interface
	namespace   string
	saMissingAt []string
	// lifespans records the AccessTokenLifespanSeconds of each converge.
	lifespans []int
}

var _ serviceaccountkeycloak.ImportedIdentityKeycloak = (*fakeKeycloak)(nil)

func newFakeKeycloak() *fakeKeycloak {
	return &fakeKeycloak{clients: map[string]*fakeClient{}}
}

func (f *fakeKeycloak) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fakeKeycloak) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeKeycloak) Configured() bool { return true }

func (f *fakeKeycloak) EnsureTelemetryScope(context.Context) error {
	f.record("telemetry")
	return nil
}

func (f *fakeKeycloak) ListImportedClients(context.Context) ([]serviceaccountkeycloak.ImportedClient, error) {
	f.record("list")
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	var out []serviceaccountkeycloak.ImportedClient
	for id, c := range f.clients {
		if c.imported {
			out = append(out, serviceaccountkeycloak.ImportedClient{UUID: c.uuid, ClientID: NamePrefix + id, AccountID: id, Enabled: c.enabled})
		}
	}
	return out, nil
}

func (f *fakeKeycloak) ConvergeImportedClient(ctx context.Context, spec serviceaccountkeycloak.ImportedClientSpec) (*serviceaccountkeycloak.ImportedClientResult, error) {
	f.record(fmt.Sprintf("converge:%s:%t", spec.AccountID, spec.Enabled))
	if f.kube != nil {
		if _, err := f.kube.CoreV1().ServiceAccounts(f.namespace).Get(ctx, ServiceAccountName(spec.AccountID), metav1.GetOptions{}); err != nil {
			f.mu.Lock()
			f.saMissingAt = append(f.saMissingAt, spec.AccountID)
			f.mu.Unlock()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lifespans = append(f.lifespans, spec.AccessTokenLifespanSeconds)
	if f.idpRefused {
		return nil, fmt.Errorf("create client %s%s: %w", NamePrefix, spec.AccountID, serviceaccountkeycloak.ErrIdentityProviderMissing)
	}
	if f.convErr != nil {
		return nil, f.convErr
	}
	c, ok := f.clients[spec.AccountID]
	if ok && !c.imported {
		return nil, serviceaccountkeycloak.ErrOriginMismatch
	}
	result := &serviceaccountkeycloak.ImportedClientResult{ClientID: NamePrefix + spec.AccountID}
	if !ok {
		f.next++
		c = &fakeClient{uuid: fmt.Sprintf("uuid-%d", f.next), userID: fmt.Sprintf("user-%d", f.next), enabled: spec.Enabled, imported: true}
		f.clients[spec.AccountID] = c
		result.Created, result.Changed = true, true
	} else if c.enabled != spec.Enabled {
		c.enabled = spec.Enabled
		result.Changed = true
	}
	result.ClientUUID, result.ServiceAccountUserID, result.Username = c.uuid, c.userID, "service-account-"+NamePrefix+spec.AccountID
	return result, nil
}

func (f *fakeKeycloak) DeleteImportedClient(_ context.Context, accountID string) error {
	f.record("delete:" + accountID)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deleteErr != nil {
		return f.deleteErr
	}
	if c, ok := f.clients[accountID]; ok && c.imported {
		delete(f.clients, accountID)
	}
	return nil
}

func (f *fakeKeycloak) IsImportedClient(_ context.Context, _, accountID string) (bool, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.clients[accountID]
	if !ok {
		return false, false, nil
	}
	return c.imported, true, nil
}

func (f *fakeKeycloak) client(id string) *fakeClient {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c, ok := f.clients[id]; ok {
		copied := *c
		return &copied
	}
	return nil
}

// fakeAPI is an in-memory PlatformServiceAccountIdentityService client.
type fakeAPI struct {
	mu       sync.Mutex
	accounts map[string]*pb.ImportedPlatformServiceAccount
	order    []string
	listErr  error
	// onList runs at the start of each list call, before the snapshot is read.
	onList  func()
	reports []*pb.ReportPlatformServiceAccountIdentityRequest
	events  chan *pb.WatchImportedPlatformServiceAccountsResponse
	// watchMD is the outgoing metadata of the last watch call.
	watchMD metadata.MD
}

func newFakeAPI(accounts ...*pb.ImportedPlatformServiceAccount) *fakeAPI {
	f := &fakeAPI{accounts: map[string]*pb.ImportedPlatformServiceAccount{}, events: make(chan *pb.WatchImportedPlatformServiceAccountsResponse, 16)}
	for _, a := range accounts {
		f.put(a)
	}
	return f
}

func (f *fakeAPI) put(a *pb.ImportedPlatformServiceAccount) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.accounts[a.GetId()]; !ok {
		f.order = append(f.order, a.GetId())
	}
	f.accounts[a.GetId()] = a
}

func (f *fakeAPI) remove(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.accounts, id)
}

func (f *fakeAPI) get(id string) *pb.ImportedPlatformServiceAccount {
	f.mu.Lock()
	defer f.mu.Unlock()
	return proto.Clone(f.accounts[id]).(*pb.ImportedPlatformServiceAccount)
}

func (f *fakeAPI) WatchMetadata() metadata.MD {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.watchMD
}

func (f *fakeAPI) Reports() []*pb.ReportPlatformServiceAccountIdentityRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*pb.ReportPlatformServiceAccountIdentityRequest(nil), f.reports...)
}

func (f *fakeAPI) ListImportedPlatformServiceAccounts(_ context.Context, in *pb.ListImportedPlatformServiceAccountsRequest, _ ...grpc.CallOption) (*pb.ListImportedPlatformServiceAccountsResponse, error) {
	if f.onList != nil {
		f.onList()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	var all []*pb.ImportedPlatformServiceAccount
	for _, id := range f.order {
		if a, ok := f.accounts[id]; ok {
			all = append(all, proto.Clone(a).(*pb.ImportedPlatformServiceAccount))
		}
	}
	size := int(in.GetSize())
	start := (int(in.GetPage()) - 1) * size
	end := min(start+size, len(all))
	if start > len(all) {
		start = len(all)
	}
	return &pb.ListImportedPlatformServiceAccountsResponse{Items: all[start:end], Metadata: &pb.ListMeta{Total: int32(len(all))}}, nil
}

func (f *fakeAPI) WatchImportedPlatformServiceAccounts(ctx context.Context, _ *pb.WatchImportedPlatformServiceAccountsRequest, _ ...grpc.CallOption) (grpc.ServerStreamingClient[pb.WatchImportedPlatformServiceAccountsResponse], error) {
	md, _ := metadata.FromOutgoingContext(ctx)
	f.mu.Lock()
	f.watchMD = md
	f.mu.Unlock()
	return &fakeStream{ctx: ctx, events: f.events}, nil
}

func (f *fakeAPI) ReportPlatformServiceAccountIdentity(_ context.Context, in *pb.ReportPlatformServiceAccountIdentityRequest, _ ...grpc.CallOption) (*pb.ReportPlatformServiceAccountIdentityResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reports = append(f.reports, proto.Clone(in).(*pb.ReportPlatformServiceAccountIdentityRequest))
	a, ok := f.accounts[in.GetId()]
	if !ok {
		return nil, errors.New("not found")
	}
	a.Conditions = []*pb.PlatformServiceAccountCondition{in.GetCondition()}
	if in.KeycloakClientUuid != nil {
		a.KeycloakClientUuid, a.Subject = in.GetKeycloakClientUuid(), in.GetSubject()
	}
	return &pb.ReportPlatformServiceAccountIdentityResponse{Account: proto.Clone(a).(*pb.ImportedPlatformServiceAccount)}, nil
}

type fakeStream struct {
	grpc.ClientStream
	ctx    context.Context
	events chan *pb.WatchImportedPlatformServiceAccountsResponse
}

func (s *fakeStream) Recv() (*pb.WatchImportedPlatformServiceAccountsResponse, error) {
	select {
	case <-s.ctx.Done():
		return nil, io.EOF
	case e := <-s.events:
		return e, nil
	}
}

func (s *fakeStream) Header() (metadata.MD, error) { return nil, nil }
func (s *fakeStream) Trailer() metadata.MD         { return nil }
func (s *fakeStream) CloseSend() error             { return nil }
func (s *fakeStream) Context() context.Context     { return s.ctx }

// matches reports whether sa matches PLAT-PSA-29 for the account with no
// Secret reference (case 1). It makes no Kubernetes request.
func matches(sa *corev1.ServiceAccount, accountID string) bool {
	problems, err := (&ServiceAccounts{}).Check(context.Background(), sa, accountID)
	return err == nil && len(problems) == 0
}
