package reconciler

import (
	"context"
	"reflect"
	"strings"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
)

// eventsWriter returns an import writer over one owned gateway and the
// github-actions provider, with the given owned CITrusts.
func eventsWriter(owned ...*pb.CITrust) (*grpcImportWriter, *fakeCITrustClient) {
	gwc := &importFakeGatewayClient{owned: []*pb.Gateway{importGw("gw-id", "agents-gateway", "repo-1", "c1")}}
	cpc := &fakeCIProviderClient{items: []*pb.CIProvider{ciProvider("cp-id", "github-actions")}}
	ctc := &fakeCITrustClient{owned: owned}
	return &grpcImportWriter{gateways: gwc, ciProviders: cpc, ciTrusts: ctc, pageSize: 100}, ctc
}

func citrustSpecWithEvents(events ...interface{}) map[string]interface{} {
	spec := citrustSpec()
	spec["subject"].(map[string]interface{})["events"] = events
	return spec
}

// storedImportTrust is the stored form of citrustSpec, with the given events.
func storedImportTrust(events *pb.CISubjectEvents) *pb.CITrust {
	existing := importCITrust("ct-id", "ct-1", "repo-1")
	existing.CiProviderId = "cp-id"
	existing.GatewayId = "gw-id"
	existing.Role = "openshell-user"
	existing.SubjectRepository = strptr("acme/repo")
	rp := true
	existing.SubjectRefProtected = &rp
	existing.SubjectEvents = events
	return existing
}

// Import create sends spec.subject.events.
// Verifies: PLAT-CITR-10, PLAT-DATA-25
func TestUpsertCITrust_CreateSendsEvents(t *testing.T) {
	w, ctc := eventsWriter()
	res := RenderedResource{Kind: "CITrust", Name: "ct-1", Spec: citrustSpecWithEvents("workflow_run", "issues")}
	if err := w.Upsert(context.Background(), "repo-1", res); err != nil {
		t.Fatalf("Upsert error = %v", err)
	}
	if len(ctc.created) != 1 {
		t.Fatalf("created = %+v, want one create", ctc.created)
	}
	if got := ctc.created[0].GetSubjectEvents().GetNames(); !reflect.DeepEqual(got, []string{"workflow_run", "issues"}) {
		t.Errorf("subject_events = %v, want the manifest list", got)
	}
}

// A manifest without events sends no event list on create, so the trust uses
// the default list (PLAT-DATA-25).
func TestUpsertCITrust_CreateWithoutEventsSendsNone(t *testing.T) {
	w, ctc := eventsWriter()
	res := RenderedResource{Kind: "CITrust", Name: "ct-1", Spec: citrustSpec()}
	if err := w.Upsert(context.Background(), "repo-1", res); err != nil {
		t.Fatalf("Upsert error = %v", err)
	}
	if len(ctc.created) != 1 || ctc.created[0].SubjectEvents != nil {
		t.Fatalf("created = %+v, want one create without subject_events", ctc.created)
	}
}

// Re-importing the same event set in another order is a no-op: the server
// stores the list sorted (PLAT-DATA-25, CTRL-CORE-06).
func TestUpsertCITrust_SameEventsOtherOrderIsNoOp(t *testing.T) {
	w, ctc := eventsWriter(storedImportTrust(&pb.CISubjectEvents{Names: []string{"issues", "workflow_run"}}))
	res := RenderedResource{Kind: "CITrust", Name: "ct-1", Spec: citrustSpecWithEvents("workflow_run", "issues")}
	if err := w.Upsert(context.Background(), "repo-1", res); err != nil {
		t.Fatalf("Upsert error = %v", err)
	}
	if len(ctc.created) != 0 || len(ctc.updated) != 0 {
		t.Fatalf("unchanged events caused writes: created=%+v updated=%+v", ctc.created, ctc.updated)
	}
}

// A changed event list is sent as a replacement, without the clear flag.
func TestUpsertCITrust_ChangedEventsUpdates(t *testing.T) {
	w, ctc := eventsWriter(storedImportTrust(&pb.CISubjectEvents{Names: []string{"issues"}}))
	res := RenderedResource{Kind: "CITrust", Name: "ct-1", Spec: citrustSpecWithEvents("issues", "push")}
	if err := w.Upsert(context.Background(), "repo-1", res); err != nil {
		t.Fatalf("Upsert error = %v", err)
	}
	if len(ctc.updated) != 1 {
		t.Fatalf("updated = %+v, want one update", ctc.updated)
	}
	u := ctc.updated[0]
	if got := u.GetSubjectEvents().GetNames(); !reflect.DeepEqual(got, []string{"issues", "push"}) || u.GetClearSubjectEvents() {
		t.Errorf("update subject_events = %v clear = %v, want [issues push] without clear", got, u.GetClearSubjectEvents())
	}
}

// An import update replaces the whole subject, so a
// manifest that omits events clears the stored list.
// Verifies: PLAT-CITR-10
func TestUpsertCITrust_OmittedEventsClearsStoredList(t *testing.T) {
	w, ctc := eventsWriter(storedImportTrust(&pb.CISubjectEvents{Names: []string{"issues"}}))
	res := RenderedResource{Kind: "CITrust", Name: "ct-1", Spec: citrustSpec()}
	if err := w.Upsert(context.Background(), "repo-1", res); err != nil {
		t.Fatalf("Upsert error = %v", err)
	}
	if len(ctc.updated) != 1 {
		t.Fatalf("updated = %+v, want one update that clears events", ctc.updated)
	}
	u := ctc.updated[0]
	if !u.GetClearSubjectEvents() || u.SubjectEvents != nil {
		t.Errorf("update clear_subject_events = %v subject_events = %v, want clear and no list", u.GetClearSubjectEvents(), u.GetSubjectEvents())
	}
}

// A malformed events value fails the trust's import with a cause; it is never
// silently dropped.
func TestUpsertCITrust_MalformedEventsIsError(t *testing.T) {
	for name, spec := range map[string]map[string]interface{}{
		"not a list": func() map[string]interface{} {
			s := citrustSpec()
			s["subject"].(map[string]interface{})["events"] = "push"
			return s
		}(),
		"not a string": citrustSpecWithEvents("push", 3),
	} {
		t.Run(name, func(t *testing.T) {
			w, ctc := eventsWriter()
			err := w.Upsert(context.Background(), "repo-1", RenderedResource{Kind: "CITrust", Name: "ct-1", Spec: spec})
			if err == nil || !strings.Contains(err.Error(), "subject.events") {
				t.Fatalf("Upsert error = %v, want a subject.events error", err)
			}
			if len(ctc.created) != 0 {
				t.Fatalf("malformed events caused a create: %+v", ctc.created)
			}
		})
	}
}
