package watcher

import (
	"context"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// fakeBackupLister serves live and soft-deleted GatewayBackups. With
// ignoresDeletedOnly it behaves like an API server that predates deleted_only.
type fakeBackupLister struct {
	pb.GatewayBackupServiceClient
	live, deleted      []*pb.GatewayBackup
	ignoresDeletedOnly bool
	requests           []*pb.ListGatewayBackupsRequest
}

func (f *fakeBackupLister) ListGatewayBackups(_ context.Context, in *pb.ListGatewayBackupsRequest, _ ...grpc.CallOption) (*pb.ListGatewayBackupsResponse, error) {
	f.requests = append(f.requests, in)
	items := f.live
	if in.GetDeletedOnly() && !f.ignoresDeletedOnly {
		items = f.deleted
	}
	return &pb.ListGatewayBackupsResponse{Items: items, Metadata: &pb.ListMeta{Total: int32(len(items))}}, nil
}

func (f *fakeBackupLister) GetGatewayBackup(_ context.Context, in *pb.GetGatewayBackupRequest, _ ...grpc.CallOption) (*pb.GetGatewayBackupResponse, error) {
	for _, b := range f.live {
		if b.GetMetadata().GetId() == in.GetId() {
			return &pb.GetGatewayBackupResponse{GatewayBackup: b}, nil
		}
	}
	return nil, status.Error(codes.NotFound, "not found")
}

type recordingBackupSink struct {
	events []Event[*pb.GatewayBackup]
}

func (s *recordingBackupSink) enqueue(ev Event[*pb.GatewayBackup]) { s.events = append(s.events, ev) }

func backupWithID(id string) *pb.GatewayBackup {
	return &pb.GatewayBackup{Metadata: &pb.ObjectReference{Id: id}, GatewayId: "gw-" + id, ClusterId: "cluster-a"}
}

// Verifies: GTW-BKP-15.02
// After a restart the controller lists its cluster's deleted backups and
// enqueues a delete for each, with the payload that names the object prefix.
func TestSeedDeletedGatewayBackupsEnqueuesDeletes(t *testing.T) {
	lister := &fakeBackupLister{live: []*pb.GatewayBackup{backupWithID("live")}, deleted: []*pb.GatewayBackup{backupWithID("gone-1"), backupWithID("gone-2")}}
	sink := &recordingBackupSink{}
	cluster := "cluster-a"
	if err := seedDeletedGatewayBackups(context.Background(), lister, sink, &cluster); err != nil {
		t.Fatal(err)
	}
	if len(sink.events) != 2 {
		t.Fatalf("enqueued %d events, want 2", len(sink.events))
	}
	for i, id := range []string{"gone-1", "gone-2"} {
		ev := sink.events[i]
		if ev.Type != EventDeleted || ev.ResourceID != id || ev.Resource.GetGatewayId() != "gw-"+id {
			t.Fatalf("event %d = %+v, want a delete of %s with its payload", i, ev, id)
		}
	}
	if req := lister.requests[0]; !req.GetDeletedOnly() || req.GetClusterId() != cluster {
		t.Fatalf("list request = %v, want deleted_only for the own cluster", req)
	}
}

// An API server that ignores deleted_only lists live backups; the controller
// must not take them for deleted ones and delete their objects.
func TestSeedDeletedGatewayBackupsSkipsLiveBackups(t *testing.T) {
	lister := &fakeBackupLister{live: []*pb.GatewayBackup{backupWithID("live")}, ignoresDeletedOnly: true}
	sink := &recordingBackupSink{}
	cluster := "cluster-a"
	if err := seedDeletedGatewayBackups(context.Background(), lister, sink, &cluster); err != nil {
		t.Fatal(err)
	}
	if len(sink.events) != 0 {
		t.Fatalf("a live backup was enqueued for deletion: %+v", sink.events)
	}
}
