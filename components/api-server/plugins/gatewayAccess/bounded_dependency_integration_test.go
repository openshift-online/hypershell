package gatewayAccess_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	. "github.com/onsi/gomega"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/plugins/defaultWorkspaceBootstrap"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gatewayAccess"
	psa "github.com/openshift-online/hypershell/components/api-server/plugins/platformServiceAccounts"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roles"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

// responseBound is the response time bound of GTW-ACC-17 with the default
// dependency deadline: the deadline plus one second.
const responseBound = 13 * time.Second

// kindRouteTimeout is the default route timeout of the Envoy proxy that serves
// the Kind Gateway API routes (deploy/kind/httproutes.yaml).
const kindRouteTimeout = 15 * time.Second

// testDependencyDeadline replaces the 12-second dependency deadline in these
// tests, so a blocked control-plane call ends quickly.
const testDependencyDeadline = 300 * time.Millisecond

// shortBound is the response time bound of GTW-ACC-17 for a request that runs
// with testDependencyDeadline: the deadline plus one second.
const shortBound = testDependencyDeadline + time.Second

// controlPlaneFake stands in for the control-plane provisioner behind the real
// default-workspace bootstrap service. When blocking is set, each call waits
// until its context ends and then fails the way gRPC does, with
// DeadlineExceeded. It counts every call (GTW-ACC-17 Verification).
type controlPlaneFake struct {
	blocking    atomic.Bool
	addMembers  atomic.Int32
	lookups     atomic.Int32
	memberships []defaultWorkspaceBootstrap.WorkspaceMembership
	// entered receives one value each time a blocking call starts waiting.
	entered chan struct{}
	// addMemberEntered receives one value each time a blocking AddMember call
	// starts waiting, so a test can wait for AddMember alone and not for a
	// workspace-visibility lookup of a list.
	addMemberEntered chan struct{}
	// release ends every waiting call with success.
	release chan struct{}
}

func newControlPlaneFake() *controlPlaneFake {
	return &controlPlaneFake{
		entered:          make(chan struct{}, 16),
		addMemberEntered: make(chan struct{}, 16),
		release:          make(chan struct{}),
	}
}

func (f *controlPlaneFake) Configured() bool { return true }

func (f *controlPlaneFake) wait(ctx context.Context, signals ...chan struct{}) error {
	if !f.blocking.Load() {
		return nil
	}
	f.entered <- struct{}{}
	for _, signal := range signals {
		signal <- struct{}{}
	}
	select {
	case <-ctx.Done():
		return status.Error(codes.DeadlineExceeded, "context deadline exceeded")
	case <-f.release:
		return nil
	}
}

func (f *controlPlaneFake) BootstrapDefaultWorkspace(ctx context.Context, _ defaultWorkspaceBootstrap.Input) error {
	f.addMembers.Add(1)
	return f.wait(ctx, f.addMemberEntered)
}

func (f *controlPlaneFake) ListWorkspaceMemberships(ctx context.Context, input defaultWorkspaceBootstrap.Input) ([]defaultWorkspaceBootstrap.WorkspaceMembership, error) {
	visibility, err := f.ListWorkspaceVisibility(ctx, input)
	return visibility.Memberships, err
}

func (f *controlPlaneFake) ListWorkspaceVisibility(ctx context.Context, _ defaultWorkspaceBootstrap.Input) (defaultWorkspaceBootstrap.WorkspaceVisibility, error) {
	f.lookups.Add(1)
	if err := f.wait(ctx); err != nil {
		return defaultWorkspaceBootstrap.WorkspaceVisibility{}, err
	}
	return defaultWorkspaceBootstrap.WorkspaceVisibility{Workspaces: []string{"default"}, Memberships: f.memberships}, nil
}

// directoryFake is a realm directory that counts subject resolutions and can
// block each call until its context ends.
type directoryFake struct {
	fakeDirectory
	blocking     atomic.Bool
	resolveMany  atomic.Int32
	resolves     atomic.Int32
	largestBatch atomic.Int32
}

func (f *directoryFake) Resolve(ctx context.Context, username string) (gatewayAccess.DirectoryUser, bool, error) {
	f.resolves.Add(1)
	if f.blocking.Load() {
		<-ctx.Done()
		return gatewayAccess.DirectoryUser{}, false, ctx.Err()
	}
	return f.fakeDirectory.Resolve(ctx, username)
}

func (f *directoryFake) ResolveMany(ctx context.Context, usernames []string) ([]gatewayAccess.DirectoryUser, error) {
	f.resolveMany.Add(1)
	for {
		largest := f.largestBatch.Load()
		if int32(len(usernames)) <= largest || f.largestBatch.CompareAndSwap(largest, int32(len(usernames))) {
			break
		}
	}
	if f.blocking.Load() {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return f.fakeDirectory.ResolveMany(ctx, usernames)
}

// withControlPlane installs the real bootstrap service on top of the fake
// control plane, a gateway with a completed DefaultWorkspaceBootstrapReady
// condition, and the short dependency deadline.
func withControlPlane(fake *controlPlaneFake) func() {
	sessionFactory := environments.Environment().Database.SessionFactory
	gatewayAccess.SetGatewayLookupForTest(fakeGatewayLookup{})
	gatewayAccess.SetDefaultWorkspaceBootstrapForTest(
		defaultWorkspaceBootstrap.NewService(defaultWorkspaceBootstrap.NewDao(&sessionFactory), fake),
	)
	restoreDeadline := gatewayAccess.SetDependencyDeadlineForTest(testDependencyDeadline)
	return func() {
		restoreDeadline()
		gatewayAccess.SetGatewayLookupForTest(nil)
		gatewayAccess.SetDefaultWorkspaceBootstrapForTest(nil)
	}
}

// statementCounter counts the database statements that run while it is
// active. With scoped set, it counts only statements whose context carries it.
type statementCounter struct {
	count  atomic.Int64
	scoped bool
}

type statementCounterKey struct{}

var activeStatementCounter atomic.Pointer[statementCounter]

// statementCounterCallback is the name of the gorm callbacks that count
// statements.
const statementCounterCallback = "hypershell:test_count_statements"

func countStatement(tx *gorm.DB) {
	counter := activeStatementCounter.Load()
	if counter == nil {
		return
	}
	if counter.scoped {
		if tx.Statement == nil || tx.Statement.Context == nil || tx.Statement.Context.Value(statementCounterKey{}) != counter {
			return
		}
	}
	counter.count.Add(1)
}

// startStatementCounter installs the gorm callbacks on the current database
// connection when it does not have them yet, and activates a new counter. The
// returned function deactivates it. A database reset can replace the
// connection (the container-free external database does), so the callbacks
// are checked on each call and not installed only once per process.
func startStatementCounter(t *testing.T, scoped bool) (*statementCounter, func()) {
	t.Helper()
	g := environments.Environment().Database.SessionFactory.New(context.Background())
	callbacks := g.Callback()
	if callbacks.Query().Get(statementCounterCallback) == nil {
		name := statementCounterCallback
		Expect(callbacks.Create().After("*").Register(name, countStatement)).To(Succeed())
		Expect(callbacks.Query().After("*").Register(name, countStatement)).To(Succeed())
		Expect(callbacks.Update().After("*").Register(name, countStatement)).To(Succeed())
		Expect(callbacks.Delete().After("*").Register(name, countStatement)).To(Succeed())
		Expect(callbacks.Row().After("*").Register(name, countStatement)).To(Succeed())
		Expect(callbacks.Raw().After("*").Register(name, countStatement)).To(Succeed())
	}
	counter := &statementCounter{scoped: scoped}
	activeStatementCounter.Store(counter)
	return counter, func() { activeStatementCounter.Store(nil) }
}

// accessCaller is one caller type of GTW-ACC-17: a person or a
// PlatformServiceAccount. setup makes the caller an owner of the gateway and
// returns its user ID.
type accessCaller struct {
	name  string
	setup func(t *testing.T, gatewayID string) string
}

func accessCallers() []accessCaller {
	return []accessCaller{
		{name: "person", setup: func(t *testing.T, gatewayID string) string {
			return seed(t, gatewayID, gatewayID+"-owner", roles.RoleGatewayOwner)
		}},
		{name: "platform service account", setup: func(t *testing.T, gatewayID string) string {
			creator := seed(t, gatewayID+"-team", gatewayID+"-creator", roles.RoleGatewayOwner)
			account := platformAccount(t, "fleet-bot", creator, psa.StatusReady)
			_, serr := rbService().SetGatewayRole(context.Background(), *account.UserID, gatewayID, roles.RoleGatewayOwner)
			Expect(serr).To(BeNil())
			return *account.UserID
		}},
	}
}

// inRequest runs fn in its own request transaction, the way the API server
// runs each request, and commits it.
func inRequest(fn func(ctx context.Context)) {
	ctx, err := db.NewContext(context.Background(), environments.Environment().Database.SessionFactory)
	Expect(err).NotTo(HaveOccurred())
	defer db.Resolve(ctx)
	fn(ctx)
}

// Verifies: GTW-ACC-17.01, GTW-ACC-17.03, GTW-BOOT-10
func TestBoundedAccess_ListAnswersWhenWorkspaceLookupDoesNot(t *testing.T) {
	for _, caller := range accessCallers() {
		t.Run(caller.name, func(t *testing.T) {
			test.RegisterIntegration(t)
			defer gatewayAccess.SetDirectoryResolver(nil)
			fake := newControlPlaneFake()
			defer withControlPlane(fake)()
			fake.blocking.Store(true)

			gw := "gw-bound-list"
			callerID := caller.setup(t, gw)
			seed(t, gw, "bound-list-viewer", roles.RoleGatewayViewer)
			svc := accessSvc(realm(gatewayAccess.DirectoryUser{Username: "bound-list-viewer", Subject: "viewer-subject"}))

			started := time.Now()
			items, workspaces, _, _, aerr := svc.List(context.Background(), gw, callerID, gatewayAccess.ListOptions{})
			Expect(time.Since(started)).To(BeNumerically("<", shortBound))
			Expect(aerr).To(BeNil())
			Expect(items).To(HaveLen(2), "every row is returned")
			Expect(workspaces.Visibility.Status).To(Equal(defaultWorkspaceBootstrap.VisibilityUnavailable))
			Expect(workspaces.Visibility.Code).To(Equal("workspace_visibility_unavailable"))
			Expect(workspaces.Visibility.Message).To(ContainSubstring("timed out"))

			// GTW-ACC-17.03: a filtered list cannot be answered without the
			// workspace data, so it fails fast with a retryable 503.
			started = time.Now()
			_, _, _, _, aerr = svc.List(context.Background(), gw, callerID, gatewayAccess.ListOptions{Workspace: "default"})
			Expect(time.Since(started)).To(BeNumerically("<", shortBound))
			Expect(aerr).NotTo(BeNil())
			Expect(aerr.Status).To(Equal(http.StatusServiceUnavailable))
		})
	}
}

// Verifies: GTW-ACC-17.01
func TestBoundedAccess_ListAnswersWhenDirectoryDoesNot(t *testing.T) {
	for _, caller := range accessCallers() {
		t.Run(caller.name, func(t *testing.T) {
			test.RegisterIntegration(t)
			defer gatewayAccess.SetDirectoryResolver(nil)
			fake := newControlPlaneFake()
			defer withControlPlane(fake)()

			gw := "gw-bound-directory"
			callerID := caller.setup(t, gw)
			seed(t, gw, "bound-directory-viewer", roles.RoleGatewayViewer)
			dir := &directoryFake{fakeDirectory: realm()}
			dir.blocking.Store(true)
			svc := accessSvc(dir)

			started := time.Now()
			items, workspaces, _, _, aerr := svc.List(context.Background(), gw, callerID, gatewayAccess.ListOptions{})
			Expect(time.Since(started)).To(BeNumerically("<", shortBound))
			Expect(aerr).To(BeNil())
			Expect(items).To(HaveLen(2))
			Expect(workspaces.Visibility.Status).To(Equal(defaultWorkspaceBootstrap.VisibilityUnavailable))
			Expect(workspaces.Visibility.Code).To(Equal("service-unavailable"))
		})
	}
}

// Verifies: GTW-ACC-17.02, GTW-ACC-19.01, GTW-ACC-19.03, GTW-ACC-19.04, GTW-BOOT-10
func TestBoundedAccess_GrantAnswersWhenAddMemberDoesNot(t *testing.T) {
	for _, caller := range accessCallers() {
		t.Run(caller.name, func(t *testing.T) {
			test.RegisterIntegration(t)
			defer gatewayAccess.SetDirectoryResolver(nil)
			fake := newControlPlaneFake()
			defer withControlPlane(fake)()
			defer gatewayAccess.SetDefaultWorkspaceAttemptTimeoutForTest(testDependencyDeadline)()
			fake.blocking.Store(true)

			gw := "gw-bound-grant"
			callerID := caller.setup(t, gw)
			svc := accessSvc(realm(gatewayAccess.DirectoryUser{Username: "bound-grant-b", Subject: "b-subject"}))

			// The gateway does not answer AddMember, and the grant answers at
			// once: it commits the RoleBinding and the pending membership.
			started := time.Now()
			var item gatewayAccess.GrantItem
			var aerr *gatewayAccess.APIError
			inRequest(func(ctx context.Context) {
				item, aerr = svc.Grant(ctx, gw, callerID, gatewayAccess.GrantInput{Username: "bound-grant-b", Role: gatewayAccess.TierUser})
			})
			Expect(time.Since(started)).To(BeNumerically("<", shortBound))
			Expect(aerr).To(BeNil())
			Expect(item.Role).To(Equal(gatewayAccess.TierUser))
			Expect(item.DefaultWorkspace).To(Equal(&gatewayAccess.DefaultWorkspaceState{Status: gatewayAccess.DefaultWorkspacePending}))
			Expect(fake.addMembers.Load()).To(BeZero(), "the grant does not call AddMember")
			userID := item.UserID

			// The worker's attempt ends at its timeout: failed, with the reason.
			Expect(reconcileDefaultWorkspacesOnce()).To(Equal(1))
			Expect(fake.addMembers.Load()).To(Equal(int32(1)))
			row, found := membershipOf(gw, userID)
			Expect(found).To(BeTrue())
			Expect(row.Status).To(Equal(gatewayAccess.DefaultWorkspaceFailed))
			Expect(row.ReasonCode).To(HaveValue(Equal("default_workspace_bootstrap_failed")))
			Expect(row.ReasonMessage).To(HaveValue(ContainSubstring("timed out")))
			Expect(row.Attempts).To(Equal(1))
			Expect(reconcileDefaultWorkspacesOnce()).To(BeZero(), "a failed membership waits for its backoff")
			fake.blocking.Store(false)
			failed := grantOf(t, svc, gw, callerID, "bound-grant-b")
			Expect(failed.DefaultWorkspace).NotTo(BeNil())
			Expect(failed.DefaultWorkspace.Status).To(Equal(gatewayAccess.DefaultWorkspaceFailed))
			Expect(failed.DefaultWorkspace.Reason).To(Equal("default_workspace_bootstrap_failed"))

			// The gateway answers again: the retry adds the member.
			makeDefaultWorkspacesDue()
			Expect(reconcileDefaultWorkspacesOnce()).To(Equal(1))
			row, _ = membershipOf(gw, userID)
			Expect(row.Status).To(Equal(gatewayAccess.DefaultWorkspaceReady))
			Expect(row.Attempts).To(Equal(2))
			Expect(grantOf(t, svc, gw, callerID, "bound-grant-b").DefaultWorkspace).To(
				Equal(&gatewayAccess.DefaultWorkspaceState{Status: gatewayAccess.DefaultWorkspaceReady}))
		})
	}
}

// Verifies: GTW-ACC-17
func TestBoundedAccess_GrantAnswersWhenRealmValidationDoesNot(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	fake := newControlPlaneFake()
	defer withControlPlane(fake)()

	gw := "gw-bound-realm"
	owner := seed(t, gw, "bound-realm-owner", roles.RoleGatewayOwner)
	dir := &directoryFake{fakeDirectory: realm(gatewayAccess.DirectoryUser{Username: "bound-realm-b", Subject: "b-subject"})}
	dir.blocking.Store(true)
	svc := accessSvc(dir)

	started := time.Now()
	var aerr *gatewayAccess.APIError
	inRequest(func(ctx context.Context) {
		_, aerr = svc.Grant(ctx, gw, owner, gatewayAccess.GrantInput{Username: "bound-realm-b", Role: gatewayAccess.TierAdmin})
	})
	Expect(time.Since(started)).To(BeNumerically("<", shortBound))
	Expect(aerr).NotTo(BeNil())
	Expect(aerr.Status).To(Equal(http.StatusServiceUnavailable))
	Expect(aerr.Code).To(Equal("service-unavailable"))
	Expect(dir.resolves.Load()).To(Equal(int32(1)), "a grant makes at most one realm validation")
	_, uerr := userService().GetByUsername(context.Background(), "bound-realm-b")
	Expect(uerr).NotTo(BeNil())
	Expect(uerr.Is404()).To(BeTrue(), "no User record is pre-provisioned")
	Expect(fake.addMembers.Load()).To(BeZero())
}

// Verifies: GTW-ACC-17.04, GTW-ACC-19.01
func TestBoundedAccess_WaitingAddMemberDoesNotDelayRequests(t *testing.T) {
	for _, caller := range accessCallers() {
		t.Run(caller.name, func(t *testing.T) {
			test.RegisterIntegration(t)
			defer gatewayAccess.SetDirectoryResolver(nil)
			fake := newControlPlaneFake()
			defer withControlPlane(fake)()
			// The worker's AddMember waits until the test releases it.
			defer gatewayAccess.SetDefaultWorkspaceAttemptTimeoutForTest(time.Minute)()

			gw := "gw-bound-concurrent"
			callerID := caller.setup(t, gw)
			lister := seed(t, gw, "bound-concurrent-admin", roles.RoleGatewayAdmin)
			svc := accessSvc(realm(
				gatewayAccess.DirectoryUser{Username: "bound-concurrent-b", Subject: "b-subject"},
				gatewayAccess.DirectoryUser{Username: "bound-concurrent-c", Subject: "c-subject"},
			))
			var b gatewayAccess.GrantItem
			var aerr *gatewayAccess.APIError
			inRequest(func(ctx context.Context) {
				b, aerr = svc.Grant(ctx, gw, callerID, gatewayAccess.GrantInput{Username: "bound-concurrent-b", Role: gatewayAccess.TierUser})
			})
			Expect(aerr).To(BeNil())

			fake.blocking.Store(true)
			passDone := make(chan error, 1)
			go func() {
				_, err := gatewayAccess.RunDefaultWorkspaceReconcileForTest(context.Background())
				passDone <- err
			}()
			Eventually(fake.addMemberEntered).WithTimeout(5*time.Second).Should(Receive(), "the worker waits for AddMember")
			fake.blocking.Store(false)

			// While the worker waits, a user grant and a list answer.
			others := make(chan error, 2)
			go func() {
				inRequest(func(ctx context.Context) {
					_, aerr := svc.Grant(ctx, gw, callerID, gatewayAccess.GrantInput{Username: "bound-concurrent-c", Role: gatewayAccess.TierUser})
					if aerr != nil {
						others <- aerr
						return
					}
					others <- nil
				})
			}()
			go func() {
				inRequest(func(ctx context.Context) {
					_, _, _, _, aerr := svc.List(ctx, gw, lister, gatewayAccess.ListOptions{})
					if aerr != nil {
						others <- aerr
						return
					}
					others <- nil
				})
			}()
			for range 2 {
				var err error
				Eventually(others).WithTimeout(5*time.Second).Should(Receive(&err), "a request waited for the worker's AddMember call")
				Expect(err).NotTo(HaveOccurred())
			}
			Expect(passDone).NotTo(Receive(), "the worker still waits for AddMember")

			close(fake.release)
			var passErr error
			Eventually(passDone).WithTimeout(5 * time.Second).Should(Receive(&passErr))
			Expect(passErr).NotTo(HaveOccurred())
			row, _ := membershipOf(gw, b.UserID)
			Expect(row.Status).To(Equal(gatewayAccess.DefaultWorkspaceReady))
			Expect(tierOf(t, svc, gw, callerID, "bound-concurrent-b")).To(Equal(gatewayAccess.TierUser))
			Expect(tierOf(t, svc, gw, callerID, "bound-concurrent-c")).To(Equal(gatewayAccess.TierUser))
		})
	}
}

// Verifies: GTW-ACC-17.06, GTW-ACC-19.02, GTW-ACC-19.04, GTW-ACC-19.05, GTW-BOOT-10
func TestBoundedAccess_RoleChangeAnswersWhenAddMemberDoesNot(t *testing.T) {
	for _, caller := range accessCallers() {
		t.Run(caller.name, func(t *testing.T) {
			test.RegisterIntegration(t)
			defer gatewayAccess.SetDirectoryResolver(nil)
			fake := newControlPlaneFake()
			defer withControlPlane(fake)()
			defer gatewayAccess.SetDefaultWorkspaceAttemptTimeoutForTest(testDependencyDeadline)()

			gw := "gw-bound-change"
			callerID := caller.setup(t, gw)
			target := seed(t, gw, "bound-change-b", roles.RoleGatewayAdmin)
			dir := &directoryFake{fakeDirectory: realm(gatewayAccess.DirectoryUser{Username: "bound-change-b", Subject: "b-subject"})}
			svc := accessSvc(dir)

			// Neither the directory nor the gateway answers, and the role
			// change answers at once: it makes no control-plane call.
			fake.blocking.Store(true)
			dir.blocking.Store(true)
			started := time.Now()
			var item gatewayAccess.GrantItem
			var aerr *gatewayAccess.APIError
			inRequest(func(ctx context.Context) {
				item, aerr = svc.ChangeRole(ctx, gw, callerID, target, gatewayAccess.TierUser)
			})
			Expect(time.Since(started)).To(BeNumerically("<", shortBound))
			Expect(aerr).To(BeNil())
			Expect(item.Role).To(Equal(gatewayAccess.TierUser))
			Expect(item.DefaultWorkspace).To(Equal(&gatewayAccess.DefaultWorkspaceState{Status: gatewayAccess.DefaultWorkspacePending}))
			Expect(fake.addMembers.Load()).To(BeZero(), "a role change does not call AddMember")
			Expect(dir.resolves.Load()).To(BeZero(), "a role change does not resolve the subject")

			// The worker cannot resolve the subject: failed, with the reason.
			Expect(reconcileDefaultWorkspacesOnce()).To(Equal(1))
			row, _ := membershipOf(gw, target)
			Expect(row.Status).To(Equal(gatewayAccess.DefaultWorkspaceFailed))
			Expect(row.ReasonCode).To(HaveValue(Equal("subject_unresolved")))
			Expect(fake.addMembers.Load()).To(BeZero())

			// The directory and the gateway answer again: the retry adds the
			// member.
			dir.blocking.Store(false)
			fake.blocking.Store(false)
			makeDefaultWorkspacesDue()
			Expect(reconcileDefaultWorkspacesOnce()).To(Equal(1))
			row, _ = membershipOf(gw, target)
			Expect(row.Status).To(Equal(gatewayAccess.DefaultWorkspaceReady))

			// A change away from the user tier stops tracking the membership.
			inRequest(func(ctx context.Context) {
				item, aerr = svc.ChangeRole(ctx, gw, callerID, target, gatewayAccess.TierAdmin)
			})
			Expect(aerr).To(BeNil())
			Expect(item.DefaultWorkspace).To(BeNil())
			_, found := membershipOf(gw, target)
			Expect(found).To(BeFalse())
		})
	}
}

// Verifies: GTW-ACC-17.05, PLAT-PSA-30.01
func TestBoundedAccess_DependencyCallsDoNotGrowWithGrants(t *testing.T) {
	statementsByCaller := map[string][2]int64{}
	for _, caller := range accessCallers() {
		t.Run(caller.name, func(t *testing.T) {
			test.RegisterIntegration(t)
			defer gatewayAccess.SetDirectoryResolver(nil)
			fake := newControlPlaneFake()
			defer withControlPlane(fake)()

			small, large := "gw-bound-small", "gw-bound-large"
			callerID := caller.setup(t, small)
			_, serr := rbService().SetGatewayRole(context.Background(), callerID, large, roles.RoleGatewayOwner)
			Expect(serr).To(BeNil())
			creator := seed(t, "gw-bound-accounts", "bound-account-creator", roles.RoleGatewayOwner)
			people := []gatewayAccess.DirectoryUser{}
			grantUsers := func(gatewayID string, count int) {
				for i := range count {
					username := fmt.Sprintf("%s-person-%02d", gatewayID, i)
					seed(t, gatewayID, username, roles.RoleGatewayViewer)
					people = append(people, gatewayAccess.DirectoryUser{Username: username, Subject: username + "-subject"})
					account := platformAccount(t, fmt.Sprintf("%s-bot-%02d", gatewayID, i), creator, psa.StatusReady)
					_, serr := rbService().SetGatewayRole(context.Background(), *account.UserID, gatewayID, roles.RoleGatewayViewer)
					Expect(serr).To(BeNil())
					fake.memberships = append(fake.memberships, defaultWorkspaceBootstrap.WorkspaceMembership{Workspace: "default", Subject: account.Subject})
				}
			}
			grantUsers(small, 1)
			grantUsers(large, 20)
			dir := &directoryFake{fakeDirectory: realm(people...)}
			svc := accessSvc(dir)

			var statements [2]int64
			for index, gw := range []string{small, large} {
				dir.resolveMany.Store(0)
				fake.lookups.Store(0)
				counter, stop := startStatementCounter(t, true)
				ctx := context.WithValue(context.Background(), statementCounterKey{}, counter)
				items, workspaces, _, _, aerr := svc.List(ctx, gw, callerID, gatewayAccess.ListOptions{})
				stop()
				Expect(aerr).To(BeNil())
				Expect(workspaces.Visibility.Status).NotTo(Equal(defaultWorkspaceBootstrap.VisibilityUnavailable))
				for _, item := range items {
					if item.ServiceAccountID != nil && item.UserID != callerID {
						Expect(item.Workspaces).To(Equal([]string{"default"}), "account rows get their workspaces")
					}
				}
				Expect(dir.resolveMany.Load()).To(Equal(int32(1)), "one directory subject resolution for all people")
				Expect(fake.lookups.Load()).To(Equal(int32(1)), "one workspace-visibility lookup")
				statements[index] = counter.count.Load()
			}
			Expect(statements[0]).To(BeNumerically(">", 0))
			Expect(statements[1]).To(Equal(statements[0]), "database statements of a list do not grow with the grants")
			statementsByCaller[caller.name] = statements
		})
	}
	// PLAT-PSA-30.01: an account caller costs the same as a person.
	Expect(statementsByCaller).To(HaveLen(2))
	Expect(statementsByCaller["platform service account"]).To(Equal(statementsByCaller["person"]))
}

// Verifies: GTW-ACC-19, GTW-ACC-19.05
func TestBoundedAccess_StaleAttemptDoesNotOverwriteNewerAccess(t *testing.T) {
	changes := map[string]struct {
		change func(svc gatewayAccess.Service, ctx context.Context, gatewayID, ownerID, targetID string) *gatewayAccess.APIError
		// tracked is whether the change leaves a tracked membership.
		tracked bool
	}{
		"revoke": {
			change: func(svc gatewayAccess.Service, ctx context.Context, gatewayID, ownerID, targetID string) *gatewayAccess.APIError {
				return svc.Revoke(ctx, gatewayID, ownerID, targetID)
			},
		},
		"role change away from user and back": {
			change: func(svc gatewayAccess.Service, ctx context.Context, gatewayID, ownerID, targetID string) *gatewayAccess.APIError {
				if _, aerr := svc.ChangeRole(ctx, gatewayID, ownerID, targetID, gatewayAccess.TierAdmin); aerr != nil {
					return aerr
				}
				_, aerr := svc.ChangeRole(ctx, gatewayID, ownerID, targetID, gatewayAccess.TierUser)
				return aerr
			},
			tracked: true,
		},
	}
	for name, tc := range changes {
		t.Run(name, func(t *testing.T) {
			test.RegisterIntegration(t)
			defer gatewayAccess.SetDirectoryResolver(nil)
			fake := newControlPlaneFake()
			defer withControlPlane(fake)()
			defer gatewayAccess.SetDefaultWorkspaceAttemptTimeoutForTest(time.Minute)()

			gw := "gw-bound-stale"
			owner := seed(t, gw, "stale-owner", roles.RoleGatewayOwner)
			svc := accessSvc(realm(gatewayAccess.DirectoryUser{Username: "stale-b", Subject: "stale-b-subject"}))
			var item gatewayAccess.GrantItem
			var aerr *gatewayAccess.APIError
			inRequest(func(ctx context.Context) {
				item, aerr = svc.Grant(ctx, gw, owner, gatewayAccess.GrantInput{Username: "stale-b", Role: gatewayAccess.TierUser})
			})
			Expect(aerr).To(BeNil())

			// The worker claims the membership and waits for AddMember.
			fake.blocking.Store(true)
			passDone := make(chan error, 1)
			go func() {
				_, err := gatewayAccess.RunDefaultWorkspaceReconcileForTest(context.Background())
				passDone <- err
			}()
			Eventually(fake.addMemberEntered).WithTimeout(5*time.Second).Should(Receive(), "the worker waits for AddMember")
			fake.blocking.Store(false)

			// Another pass, as on a second replica, does not take the claimed
			// membership.
			Expect(reconcileDefaultWorkspacesOnce()).To(BeZero())

			// A newer access change commits while the attempt waits.
			inRequest(func(ctx context.Context) {
				aerr = tc.change(svc, ctx, gw, owner, item.UserID)
			})
			Expect(aerr).To(BeNil())

			// The attempt ends; its result does not overwrite the newer state.
			close(fake.release)
			var passErr error
			Eventually(passDone).WithTimeout(5 * time.Second).Should(Receive(&passErr))
			Expect(passErr).NotTo(HaveOccurred())
			row, found := membershipOf(gw, item.UserID)
			Expect(found).To(Equal(tc.tracked))
			if tc.tracked {
				Expect(row.Status).To(Equal(gatewayAccess.DefaultWorkspacePending))
				Expect(row.Attempts).To(BeZero())
				// The newer membership gets its own attempt.
				Expect(reconcileDefaultWorkspacesOnce()).To(Equal(1))
				row, _ = membershipOf(gw, item.UserID)
				Expect(row.Status).To(Equal(gatewayAccess.DefaultWorkspaceReady))
			}
		})
	}
}

// grantOf returns the access list row of username on gatewayID.
func grantOf(t *testing.T, svc gatewayAccess.Service, gatewayID, callerID, username string) gatewayAccess.GrantItem {
	t.Helper()
	items, _, _, _, aerr := svc.List(context.Background(), gatewayID, callerID, gatewayAccess.ListOptions{Search: username})
	Expect(aerr).To(BeNil())
	for _, item := range items {
		if strings.EqualFold(item.Username, username) {
			return item
		}
	}
	t.Fatalf("no access row for %s", username)
	return gatewayAccess.GrantItem{}
}

// membershipRow is a tracked default-workspace membership as stored.
type membershipRow struct {
	Status        string  `gorm:"column:status"`
	ReasonCode    *string `gorm:"column:reason_code"`
	ReasonMessage *string `gorm:"column:reason_message"`
	Attempts      int     `gorm:"column:attempts"`
}

// membershipOf reads the tracked default-workspace membership of a grant.
func membershipOf(gatewayID, userID string) (membershipRow, bool) {
	rows := []membershipRow{}
	Expect(session().Raw(
		"SELECT status, reason_code, reason_message, attempts FROM default_workspace_memberships WHERE gateway_id = ? AND user_id = ?",
		gatewayID, userID,
	).Scan(&rows).Error).NotTo(HaveOccurred())
	if len(rows) == 0 {
		return membershipRow{}, false
	}
	return rows[0], true
}

// makeDefaultWorkspacesDue ends the backoff of every tracked membership.
func makeDefaultWorkspacesDue() {
	Expect(session().Exec("UPDATE default_workspace_memberships SET next_attempt_at = now()").Error).NotTo(HaveOccurred())
}

// reconcileDefaultWorkspacesOnce runs one worker pass and returns the number
// of memberships it attempted.
func reconcileDefaultWorkspacesOnce() int {
	claimed, err := gatewayAccess.RunDefaultWorkspaceReconcileForTest(context.Background())
	Expect(err).NotTo(HaveOccurred())
	return claimed
}

// tierOf returns the tier of username on gatewayID as the access list shows it.
func tierOf(t *testing.T, svc gatewayAccess.Service, gatewayID, callerID, username string) string {
	t.Helper()
	items, _, _, _, aerr := svc.List(context.Background(), gatewayID, callerID, gatewayAccess.ListOptions{Search: username})
	Expect(aerr).To(BeNil())
	for _, item := range items {
		if strings.EqualFold(item.Username, username) {
			return item.Role
		}
	}
	return ""
}

// Verifies: PLAT-PSA-30.01, PLAT-PSA-30.02, PLAT-PSA-30.03, GTW-ACC-17.05
func TestBoundedAccess_AccountCallerCostsTheSameAsAPerson(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	// Deferred calls run last first: the server restarts after the overrides
	// are cleared, so later tests get the real collaborators.
	defer h.RestartServer()
	defer gatewayAccess.SetDirectoryResolver(nil)
	fake := newControlPlaneFake()
	defer withControlPlane(fake)()
	accessSvc(realm(
		gatewayAccess.DirectoryUser{Username: "cost-viewer-1", Subject: "viewer-1-subject"},
		gatewayAccess.DirectoryUser{Username: "cost-viewer-2", Subject: "viewer-2-subject"},
		gatewayAccess.DirectoryUser{Username: "cost-creator", Subject: "creator-subject"},
	))
	// The HTTP handler takes the service when the routes are registered.
	h.RestartServer()

	person := "cost-owner"
	personGateway, accountGateway := "gw-cost-person", "gw-cost-account"
	seed(t, personGateway, person, roles.RoleGatewayOwner)
	seed(t, personGateway, "cost-viewer-1", roles.RoleGatewayViewer)
	seed(t, accountGateway, "cost-viewer-2", roles.RoleGatewayViewer)
	creator := seed(t, "gw-cost-team", "cost-creator", roles.RoleGatewayOwner)
	account := platformAccount(t, "fleet-bot", creator, psa.StatusReady)
	_, serr := rbService().SetGatewayRole(context.Background(), *account.UserID, accountGateway, roles.RoleGatewayOwner)
	Expect(serr).To(BeNil())
	_, serr = rbService().SetGatewayRole(context.Background(), creator, personGateway, roles.RoleGatewayViewer)
	Expect(serr).To(BeNil())
	_, serr = rbService().SetGatewayRole(context.Background(), creator, accountGateway, roles.RoleGatewayViewer)
	Expect(serr).To(BeNil())

	token := func(username string) context.Context {
		return context.WithValue(context.Background(), openapi.ContextAccessToken,
			h.CreateJWTStringWithClaims(h.NewAccount(username, username, ""), nil))
	}
	personCtx := token(person)
	// Keycloak sends the account user name in lower case, and the create
	// flow stores it that way.
	accountUser, uerr := userService().Get(context.Background(), *account.UserID)
	Expect(uerr).To(BeNil())
	accountUsername := strings.ToLower(accountUser.Username)
	Expect(session().Table("users").Where("id = ?", *account.UserID).Update("username", accountUsername).Error).NotTo(HaveOccurred())
	accountCtx := token(accountUsername)
	// The account check of PLAT-PSA-12 runs only while RBAC is enforced.
	rbac.SetEnforcementForTest(true)
	defer rbac.SetEnforcementForTest(false)

	// statements lists access over HTTP and returns the fewest statements of
	// three requests. Background work in the test server only adds
	// statements, so the minimum is the cost of the request.
	statements := func(ctx context.Context, gatewayID string) int64 {
		fewest := int64(-1)
		for range 3 {
			fake.lookups.Store(0)
			fake.addMembers.Store(0)
			counter, stop := startStatementCounter(t, false)
			list, _, err := client.DefaultAPI.ListGatewayAccess(ctx, gatewayID).Execute()
			stop()
			Expect(err).NotTo(HaveOccurred())
			Expect(list.Items).To(HaveLen(3))
			Expect(fake.lookups.Load()).To(Equal(int32(1)), "one workspace-visibility lookup and no other control-plane call")
			Expect(fake.addMembers.Load()).To(BeZero())
			if count := counter.count.Load(); fewest < 0 || count < fewest {
				fewest = count
			}
		}
		return fewest
	}

	// Warm the caches of the test server (first sign-in of the day, role
	// cache) for both callers before the costs are compared.
	statements(personCtx, personGateway)
	statements(accountCtx, accountGateway)
	accountCost := statements(accountCtx, accountGateway)
	personCost := statements(personCtx, personGateway)
	Expect(personCost).To(BeNumerically(">", 0))
	// PLAT-PSA-30.01: the account check (PLAT-PSA-12) adds one statement,
	// the read of the account state; everything else costs the same.
	Expect(accountCost).To(Equal(personCost+1), "an account caller costs a person's request plus the account-state read")

	// PLAT-PSA-30.02: the account then owns 25 gateways with 10 grants each.
	for g := range 25 {
		gatewayID := fmt.Sprintf("gw-cost-many-%02d", g)
		_, serr := rbService().SetGatewayRole(context.Background(), *account.UserID, gatewayID, roles.RoleGatewayOwner)
		Expect(serr).To(BeNil())
		for i := range 9 {
			seed(t, gatewayID, fmt.Sprintf("%s-viewer-%d", gatewayID, i), roles.RoleGatewayViewer)
		}
	}
	Expect(statements(accountCtx, accountGateway)).To(Equal(accountCost), "the cost does not grow with the account's gateways")

	// PLAT-PSA-30.03: account reconciliation holds the account lock while it
	// waits for a control-plane call that does not answer.
	locks := db.NewAdvisoryLockFactory(environments.Environment().Database.SessionFactory)
	owner, err := locks.NewAdvisoryLock(context.Background(), account.ID, db.LockType("platform-service-accounts"))
	Expect(err).NotTo(HaveOccurred())
	defer locks.Unlock(context.Background(), owner)
	started := time.Now()
	listCtx, cancel := context.WithTimeout(accountCtx, responseBound)
	defer cancel()
	list, _, err := client.DefaultAPI.ListGatewayAccess(listCtx, accountGateway).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(list.Items).To(HaveLen(3))
	Expect(time.Since(started)).To(BeNumerically("<", shortBound))
}

// Verifies: GTW-ACC-17
func TestBoundedAccess_DependencyDeadlineFitsTheResponseBound(t *testing.T) {
	RegisterTestingT(t)
	Expect(gatewayAccess.DefaultDependencyDeadline).To(Equal(12 * time.Second))
	Expect(gatewayAccess.DefaultDependencyDeadline + time.Second).To(BeNumerically("<=", responseBound))
	Expect(responseBound).To(BeNumerically("<", kindRouteTimeout), "a slow call answers 503 before the Kind route answers 504")
}

// holdAccessLock takes the gateway access lock in its own request transaction,
// the way a concurrent access change holds it. release commits that
// transaction, which ends the lock.
func holdAccessLock(gatewayID string) (context.Context, func()) {
	sessionFactory := environments.Environment().Database.SessionFactory
	ctx, err := db.NewContext(context.Background(), sessionFactory)
	Expect(err).NotTo(HaveOccurred())
	_, err = db.NewAdvisoryLockFactory(sessionFactory).NewAdvisoryLock(ctx, roleBindings.GatewayAccessLockID(gatewayID), roleBindings.GatewayAccessLockType)
	Expect(err).NotTo(HaveOccurred())
	var once sync.Once
	return ctx, func() { once.Do(func() { db.Resolve(ctx) }) }
}

// lockWaiters counts the requests that wait for an advisory lock.
func lockWaiters() int64 {
	var waiting int64
	Expect(session().Raw("SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted").Scan(&waiting).Error).NotTo(HaveOccurred())
	return waiting
}

// Verifies: GTW-ACC-17, GTW-ACC-19.01
func TestBoundedAccess_ConcurrentAccessChangeIsReadUnderTheLock(t *testing.T) {
	changes := map[string]func(svc gatewayAccess.Service, ctx context.Context, gatewayID, ownerID, targetID string) (gatewayAccess.GrantItem, *gatewayAccess.APIError){
		"grant": func(svc gatewayAccess.Service, ctx context.Context, gatewayID, ownerID, _ string) (gatewayAccess.GrantItem, *gatewayAccess.APIError) {
			return svc.Grant(ctx, gatewayID, ownerID, gatewayAccess.GrantInput{Username: "conflict-b", Role: gatewayAccess.TierUser})
		},
		"role change": func(svc gatewayAccess.Service, ctx context.Context, gatewayID, ownerID, targetID string) (gatewayAccess.GrantItem, *gatewayAccess.APIError) {
			return svc.ChangeRole(ctx, gatewayID, ownerID, targetID, gatewayAccess.TierUser)
		},
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			test.RegisterIntegration(t)
			defer gatewayAccess.SetDirectoryResolver(nil)
			fake := newControlPlaneFake()
			defer withControlPlane(fake)()

			gw := "gw-bound-conflict"
			owner := seed(t, gw, "conflict-owner", roles.RoleGatewayOwner)
			// B is at the user tier when the request starts.
			target := seed(t, gw, "conflict-b", roles.RoleGatewayViewer)
			svc := accessSvc(realm(gatewayAccess.DirectoryUser{Username: "conflict-b", Subject: "b-subject"}))

			holder, release := holdAccessLock(gw)
			defer release()
			type result struct {
				item gatewayAccess.GrantItem
				aerr *gatewayAccess.APIError
			}
			done := make(chan result, 1)
			go func() {
				inRequest(func(ctx context.Context) {
					item, aerr := change(svc, ctx, gw, owner, target)
					done <- result{item: item, aerr: aerr}
				})
			}()
			Eventually(lockWaiters).WithTimeout(5*time.Second).Should(BeNumerically(">", 0), "the request waits for the access lock")

			// While the request waits, another change makes B an admin.
			_, serr := rbService().SetGatewayRole(holder, target, gw, roles.RoleGatewayAdmin)
			Expect(serr).To(BeNil())
			release()

			// The request reads B's tier under the lock: the move from admin to
			// user records the membership as pending, with no AddMember call.
			var got result
			Eventually(done).WithTimeout(5 * time.Second).Should(Receive(&got))
			Expect(got.aerr).To(BeNil())
			Expect(got.item.Role).To(Equal(gatewayAccess.TierUser))
			Expect(got.item.DefaultWorkspace).To(Equal(&gatewayAccess.DefaultWorkspaceState{Status: gatewayAccess.DefaultWorkspacePending}))
			Expect(fake.addMembers.Load()).To(BeZero())
			Expect(tierOf(t, svc, gw, owner, "conflict-b")).To(Equal(gatewayAccess.TierUser))
		})
	}
}

// Verifies: GTW-ACC-17
func TestBoundedAccess_ListResolvesSubjectsInBatchesOfAHundred(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	fake := newControlPlaneFake()
	defer withControlPlane(fake)()

	gw := "gw-bound-batches"
	owner := seed(t, gw, "batches-owner", roles.RoleGatewayOwner)
	people := make([]gatewayAccess.DirectoryUser, 0, 150)
	for i := range 150 {
		username := fmt.Sprintf("batches-person-%03d", i)
		seed(t, gw, username, roles.RoleGatewayViewer)
		people = append(people, gatewayAccess.DirectoryUser{Username: username, Subject: username + "-subject"})
	}
	dir := &directoryFake{fakeDirectory: realm(people...)}
	svc := accessSvc(dir)

	_, workspaces, _, _, aerr := svc.List(context.Background(), gw, owner, gatewayAccess.ListOptions{})
	Expect(aerr).To(BeNil())
	Expect(workspaces.Visibility.Status).NotTo(Equal(defaultWorkspaceBootstrap.VisibilityUnavailable))
	Expect(dir.resolveMany.Load()).To(Equal(int32(2)), "150 people need two resolutions")
	Expect(dir.largestBatch.Load()).To(BeNumerically("<=", 100))
	Expect(fake.lookups.Load()).To(Equal(int32(1)))
}

// syncBuffer is a bytes.Buffer that the logger and the test can share.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// dependencyCallRecords returns the "Access dependency call" log records.
func dependencyCallRecords(logs string) []map[string]any {
	var records []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(logs), "\n") {
		var record map[string]any
		if json.Unmarshal([]byte(line), &record) != nil {
			continue
		}
		if record["msg"] == "Access dependency call" {
			records = append(records, record)
		}
	}
	return records
}

// Verifies: GTW-ACC-17.08, GTW-ACC-19.04
func TestBoundedAccess_EachDependencyCallIsLogged(t *testing.T) {
	for _, caller := range accessCallers() {
		t.Run(caller.name, func(t *testing.T) {
			test.RegisterIntegration(t)
			defer gatewayAccess.SetDirectoryResolver(nil)
			fake := newControlPlaneFake()
			defer withControlPlane(fake)()
			defer gatewayAccess.SetDefaultWorkspaceAttemptTimeoutForTest(testDependencyDeadline)()
			fake.blocking.Store(true)

			gw := "gw-bound-logged"
			callerID := caller.setup(t, gw)
			svc := accessSvc(realm(gatewayAccess.DirectoryUser{Username: "bound-logged-b", Subject: "logged-b-subject"}))

			logs := &syncBuffer{}
			prior := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelInfo})))
			t.Cleanup(func() { slog.SetDefault(prior) })
			var aerr *gatewayAccess.APIError
			inRequest(func(ctx context.Context) {
				_, aerr = svc.Grant(ctx, gw, callerID, gatewayAccess.GrantInput{Username: "bound-logged-b", Role: gatewayAccess.TierUser})
			})
			Expect(aerr).To(BeNil())
			records := dependencyCallRecords(logs.String())
			Expect(records).To(HaveLen(1), "the grant makes one control-plane call: "+logs.String())
			Expect(records[0]).To(HaveKeyWithValue("call", "realm_validation"))
			Expect(records[0]).To(HaveKeyWithValue("outcome", "ok"))

			// The worker's attempt logs its subject resolution and AddMember.
			Expect(reconcileDefaultWorkspacesOnce()).To(Equal(1))
			records = dependencyCallRecords(logs.String())
			Expect(records).To(HaveLen(3), logs.String())
			resolution, addMember := records[1], records[2]
			Expect(resolution).To(HaveKeyWithValue("call", "subject_resolution"))
			Expect(resolution).To(HaveKeyWithValue("outcome", "ok"))
			Expect(addMember).To(HaveKeyWithValue("level", "INFO"))
			Expect(addMember).To(HaveKeyWithValue("call", "add_member"))
			Expect(addMember).To(HaveKeyWithValue("gateway_id", gw))
			Expect(addMember).To(HaveKeyWithValue("outcome", "deadline_exceeded"))
			Expect(addMember["duration_ms"]).To(BeNumerically(">=", 0))
			Expect(addMember["budget_left_ms"]).To(BeNumerically("<=", testDependencyDeadline.Milliseconds()))
			for _, record := range records {
				line, err := json.Marshal(record)
				Expect(err).NotTo(HaveOccurred())
				Expect(string(line)).NotTo(ContainSubstring("bound-logged-b"), "no username in the record")
				Expect(string(line)).NotTo(ContainSubstring("logged-b-subject"), "no subject in the record")
			}
		})
	}
}
