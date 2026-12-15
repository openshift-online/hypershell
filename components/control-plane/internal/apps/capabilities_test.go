package apps

import (
	"testing"

	pb "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/openshellv1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
)

// Verifies: OSG-SVCX-01.02
func TestWatchDescriptor(t *testing.T) {
	f := protodesc.ToFileDescriptorProto(pb.File_discovery_proto)
	check := func(want bool) {
		t.Helper()
		b, err := proto.Marshal(f)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := watchDescriptor([][]byte{b}); err != nil || got != want {
			t.Fatalf("advertised=%t, error=%v, want %t", got, err, want)
		}
	}
	check(true)
	for _, m := range f.Service[0].Method {
		if m.GetName() == "WatchServiceRoutes" {
			m.ServerStreaming = proto.Bool(false)
			check(false)
			m.ServerStreaming = proto.Bool(true)
			m.OutputType = proto.String(".openshell.v1.WrongResponse")
			check(false)
		}
	}
	f.Service[0].Method = nil
	check(false)
	for _, files := range [][][]byte{nil, {{0xff}}} {
		if ok, err := watchDescriptor(files); err == nil || ok {
			t.Fatal("malformed reflection should retry")
		}
	}
}
