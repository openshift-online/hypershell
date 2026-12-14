package platformServiceAccounts_test

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"
	"testing"
	"time"

	. "github.com/onsi/gomega"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/directory"
	psa "github.com/openshift-online/hypershell/components/api-server/plugins/platformServiceAccounts"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	pkgserver "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"
	"github.com/openshift-online/rh-trex-ai/components/api-server/plugins/events"
)

// identityWatchStream is an in-process server stream of
// WatchImportedPlatformServiceAccounts.
type identityWatchStream struct {
	grpc.ServerStream
	ctx    context.Context
	ready  chan struct{}
	events chan *pb.WatchImportedPlatformServiceAccountsResponse
}

func newIdentityWatchStream(ctx context.Context) *identityWatchStream {
	return &identityWatchStream{ctx: ctx, ready: make(chan struct{}), events: make(chan *pb.WatchImportedPlatformServiceAccountsResponse, 16)}
}

func (s *identityWatchStream) Context() context.Context     { return s.ctx }
func (s *identityWatchStream) SetHeader(metadata.MD) error  { return nil }
func (s *identityWatchStream) SetTrailer(metadata.MD)       {}
func (s *identityWatchStream) SendMsg(any) error            { return nil }
func (s *identityWatchStream) RecvMsg(any) error            { return nil }
func (s *identityWatchStream) SendHeader(metadata.MD) error { close(s.ready); return nil }
func (s *identityWatchStream) Send(event *pb.WatchImportedPlatformServiceAccountsResponse) error {
	s.events <- event
	return nil
}

// randomUUID returns a random version-4 UUID, the form of Keycloak object IDs.
func randomUUID(t *testing.T) string {
	t.Helper()
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatalf("read random bytes: %v", err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func identityReady(observed int64, uuid, subject *string) *pb.ReportPlatformServiceAccountIdentityRequest {
	return &pb.ReportPlatformServiceAccountIdentityRequest{
		Condition: &pb.PlatformServiceAccountCondition{
			Type: psa.ConditionIdentityReady, Status: psa.ConditionTrue, Reason: "Reconciled", Message: "client and ServiceAccount match",
			ObservedGeneration: observed,
		},
		KeycloakClientUuid: uuid, Subject: subject,
	}
}

func eventsOf(t *testing.T, w *world, id string) []api.Event {
	t.Helper()
	var found []api.Event
	Expect(w.session().Where("source = ? AND source_id = ?", psa.EventSource, id).Order("created_at ASC").Find(&found).Error).To(Succeed())
	return found
}

// Verifies: PLAT-PSA-29
func TestIdentityServiceOnTheRealDatabase(t *testing.T) {
	w := newWorld(t)
	env := environments.Environment()
	database := env.Database
	eventService := events.Service(&env.Services)
	provisioner := &importProvisioner{}
	w.service = psa.NewService(psa.NewDaoWithEvents(&database.SessionFactory, eventService), w.bindings, w.users, provisioner, w.directory,
		db.NewAdvisoryLockFactory(database.SessionFactory), "https://keycloak.example/realms/hypershell")
	broker := pkgserver.NewEventBroker(16, eventService)
	importHandler := psa.NewImportGRPCHandlerForTest(w.service)
	handler := psa.NewIdentityGRPCHandlerForTest(w.service, func() *pkgserver.EventBroker { return broker })

	suffix := strings.ToLower(api.NewID())[:8]
	owner := "idn-owner-" + suffix
	w.directory.users = append(w.directory.users, directory.User{Username: owner})
	providerID := githubProvider(t, w.session())
	repoID := repository(t, w.session(), "https://github.com/idn-"+suffix+"/app")
	ctx := importContext(repoID)
	trusted := "idn-" + suffix + "/app"

	created, err := importHandler.CreatePlatformServiceAccount(ctx, &pb.CreatePlatformServiceAccountRequest{
		Name: "idn-hosted-" + suffix, Owners: []string{owner},
		FederatedCredentials: []*pb.PlatformServiceAccountFederatedCredential{credential(providerID, "main", trusted)},
	})
	Expect(err).NotTo(HaveOccurred())
	importedID := created.GetPlatformServiceAccount().GetId()
	creator := w.human("idn-creator-"+suffix, true)
	rest, problem := w.service.Create(context.Background(), creator, psa.CreateInput{Name: "idn-rest-" + suffix})
	Expect(problem).To(BeNil())
	Expect(eventsOf(t, w, rest.Account.ID)).To(BeEmpty())

	// List returns imported accounts only, with generation 1 and no conditions.
	list, err := handler.ListImportedPlatformServiceAccounts(context.Background(), &pb.ListImportedPlatformServiceAccountsRequest{Size: 100})
	Expect(err).NotTo(HaveOccurred())
	listed := map[string]*pb.ImportedPlatformServiceAccount{}
	for _, item := range list.GetItems() {
		listed[item.GetId()] = item
	}
	Expect(listed).To(HaveKey(importedID))
	Expect(listed).NotTo(HaveKey(rest.Account.ID))
	Expect(listed[importedID].GetGeneration()).To(Equal(int64(1)))
	Expect(listed[importedID].GetConditions()).To(BeEmpty())

	// Refusals.
	_, err = handler.ReportPlatformServiceAccountIdentity(context.Background(), &pb.ReportPlatformServiceAccountIdentityRequest{Id: importedID})
	Expect(status.Code(err)).To(Equal(codes.InvalidArgument))
	wrongType := identityReady(1, nil, nil)
	wrongType.Id, wrongType.Condition.Type = importedID, "Ready"
	_, err = handler.ReportPlatformServiceAccountIdentity(context.Background(), wrongType)
	Expect(status.Code(err)).To(Equal(codes.InvalidArgument))
	missing := identityReady(1, nil, nil)
	missing.Id = "missing-" + suffix
	_, err = handler.ReportPlatformServiceAccountIdentity(context.Background(), missing)
	Expect(status.Code(err)).To(Equal(codes.NotFound))
	restReport := identityReady(1, nil, nil)
	restReport.Id = rest.Account.ID
	_, err = handler.ReportPlatformServiceAccountIdentity(context.Background(), restReport)
	Expect(status.Code(err)).To(Equal(codes.FailedPrecondition))

	// A report writes the condition and changes neither generation nor
	// updated_at.
	var before psa.PlatformServiceAccount
	Expect(w.session().Where("id = ?", importedID).Take(&before).Error).To(Succeed())
	first := identityReady(1, nil, nil)
	first.Id = importedID
	reported, err := handler.ReportPlatformServiceAccountIdentity(context.Background(), first)
	Expect(err).NotTo(HaveOccurred())
	Expect(reported.GetAccount().GetConditions()).To(HaveLen(1))
	transition := reported.GetAccount().GetConditions()[0].GetLastTransitionTime().AsTime()
	var after psa.PlatformServiceAccount
	Expect(w.session().Where("id = ?", importedID).Take(&after).Error).To(Succeed())
	Expect(after.Generation).To(Equal(before.Generation))
	Expect(after.UpdatedAt).To(BeTemporally("==", before.UpdatedAt))
	Expect(after.Status).To(Equal(before.Status))
	Expect(after.Conditions).To(HaveLen(1))

	// A report equal to the stored state makes no write: no event, the same
	// transition time.
	eventCount := len(eventsOf(t, w, importedID))
	again, err := handler.ReportPlatformServiceAccountIdentity(context.Background(), first)
	Expect(err).NotTo(HaveOccurred())
	Expect(again.GetAccount().GetConditions()[0].GetLastTransitionTime().AsTime()).To(Equal(transition))
	Expect(eventsOf(t, w, importedID)).To(HaveLen(eventCount))

	// A declared-field change increments generation; observed_generation must
	// stay within [stored observed_generation, generation].
	description := "hosted runs"
	_, err = importHandler.UpdatePlatformServiceAccount(ctx, &pb.UpdatePlatformServiceAccountRequest{
		Id: importedID, Owners: []string{owner}, Description: &description,
		FederatedCredentials: []*pb.PlatformServiceAccountFederatedCredential{credential(providerID, "main", trusted)},
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(w.session().Where("id = ?", importedID).Take(&after).Error).To(Succeed())
	Expect(after.Generation).To(Equal(before.Generation + 1))
	ahead := identityReady(after.Generation+1, nil, nil)
	ahead.Id = importedID
	_, err = handler.ReportPlatformServiceAccountIdentity(context.Background(), ahead)
	Expect(status.Code(err)).To(Equal(codes.FailedPrecondition))
	current := identityReady(after.Generation, nil, nil)
	current.Id = importedID
	_, err = handler.ReportPlatformServiceAccountIdentity(context.Background(), current)
	Expect(err).NotTo(HaveOccurred())
	stale := identityReady(after.Generation-1, nil, nil)
	stale.Id = importedID
	_, err = handler.ReportPlatformServiceAccountIdentity(context.Background(), stale)
	Expect(status.Code(err)).To(Equal(codes.FailedPrecondition))

	// After a recreate the report writes the new client UUID and subject.
	uuid, subject := randomUUID(t), randomUUID(t)
	recreated := identityReady(after.Generation, &uuid, &subject)
	recreated.Id = importedID
	repaired, err := handler.ReportPlatformServiceAccountIdentity(context.Background(), recreated)
	Expect(err).NotTo(HaveOccurred())
	Expect(repaired.GetAccount().GetKeycloakClientUuid()).To(Equal(uuid))
	Expect(repaired.GetAccount().GetSubject()).To(Equal(subject))
	var repairedRow psa.PlatformServiceAccount
	Expect(w.session().Where("id = ?", importedID).Take(&repairedRow).Error).To(Succeed())
	Expect(repairedRow.KeycloakClientUUID).To(Equal(uuid))
	Expect(repairedRow.Subject).To(Equal(subject))
	Expect(repairedRow.Generation).To(Equal(after.Generation))
	Expect(repairedRow.UpdatedAt).To(BeTemporally("==", after.UpdatedAt))

	// Watch carries imported accounts only, and a delete event carries the
	// account as it was before the delete.
	watchCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	stream := newIdentityWatchStream(watchCtx)
	done := make(chan error, 1)
	go func() {
		done <- handler.WatchImportedPlatformServiceAccounts(&pb.WatchImportedPlatformServiceAccountsRequest{}, stream)
	}()
	Eventually(stream.ready, 10*time.Second).Should(BeClosed())

	restEvent, svcErr := eventService.Create(context.Background(), &api.Event{Source: psa.EventSource, SourceID: rest.Account.ID, EventType: api.UpdateEventType})
	Expect(svcErr).To(BeNil())
	broker.Publish(restEvent.ID)

	_, err = importHandler.DeletePlatformServiceAccount(ctx, &pb.DeletePlatformServiceAccountRequest{Id: importedID})
	Expect(err).NotTo(HaveOccurred())
	var deleteEvent *api.Event
	for _, event := range eventsOf(t, w, importedID) {
		if event.EventType == api.DeleteEventType {
			deleteEvent = &event
		}
	}
	Expect(deleteEvent).NotTo(BeNil())
	broker.Publish(deleteEvent.ID)

	var received *pb.WatchImportedPlatformServiceAccountsResponse
	Eventually(stream.events, 10*time.Second).Should(Receive(&received))
	Expect(received.GetResourceId()).To(Equal(importedID))
	Expect(received.GetType()).To(Equal(pb.EventType_EVENT_TYPE_DELETED))
	Expect(received.GetAccount().GetId()).To(Equal(importedID))
	Expect(received.GetAccount().GetStatus()).To(Equal(psa.StatusDeleting))
	Expect(received.GetAccount().GetGeneration()).To(Equal(repairedRow.Generation + 1))
	Expect(received.GetAccount().GetKeycloakClientUuid()).To(Equal(uuid))
	Consistently(stream.events, 500*time.Millisecond).ShouldNot(Receive())

	cancel()
	Eventually(done, 10*time.Second).Should(Receive(BeNil()))

	// A deleted account is not listed and cannot be reported.
	list, err = handler.ListImportedPlatformServiceAccounts(context.Background(), &pb.ListImportedPlatformServiceAccountsRequest{Size: 100})
	Expect(err).NotTo(HaveOccurred())
	for _, item := range list.GetItems() {
		Expect(item.GetId()).NotTo(Equal(importedID))
	}
	_, err = handler.ReportPlatformServiceAccountIdentity(context.Background(), recreated)
	Expect(status.Code(err)).To(Equal(codes.NotFound))
}
