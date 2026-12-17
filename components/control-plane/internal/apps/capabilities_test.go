package apps

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"testing"
	"time"

	pb "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/openshellv1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/reflection"
	reflectionv1 "google.golang.org/grpc/reflection/grpc_reflection_v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoregistry"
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

// reflectingGateway serves gRPC over TLS 1.3 with a certificate for
// 127.0.0.1 and returns its address and the CA that verifies it. register
// adds the services the gateway serves.
func reflectingGateway(t *testing.T, register func(*grpc.Server)) (string, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "openshell-gateway"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:             time.Now().Add(-time.Minute),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	creds := credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}})
	srv := grpc.NewServer(grpc.Creds(creds))
	register(srv)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(srv.Stop)
	return ln.Addr().String(), pool
}

type discoveryServer struct {
	pb.UnimplementedServiceDiscoveryServer
}

// Verifies: OSG-SVCX-01.02
func TestReflectDiscoveryReadsTheDeployedGateway(t *testing.T) {
	discovery := func(s *grpc.Server) {
		pb.RegisterServiceDiscoveryServer(s, &discoveryServer{})
		reflection.RegisterV1(s)
	}
	// The gateway's reflection knows nothing about service discovery.
	withoutDiscovery := func(s *grpc.Server) {
		reflectionv1.RegisterServerReflectionServer(s, reflection.NewServerV1(reflection.ServerOptions{Services: s, DescriptorResolver: new(protoregistry.Files)}))
	}
	cases := []struct {
		name     string
		register func(*grpc.Server)
		want     bool
	}{
		{name: "gateway advertises WatchServiceRoutes", register: discovery, want: true},
		{name: "gateway reflection lacks service discovery", register: withoutDiscovery, want: false},
		{name: "gateway serves no reflection", register: func(*grpc.Server) {}, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			addr, ca := reflectingGateway(t, tc.register)
			got, err := reflectDiscovery(t.Context(), addr, ca)
			if err != nil || got != tc.want {
				t.Fatalf("advertised=%t, error=%v, want %t", got, err, tc.want)
			}
		})
	}
	t.Run("untrusted gateway is a read failure", func(t *testing.T) {
		addr, _ := reflectingGateway(t, discovery)
		if got, err := reflectDiscovery(t.Context(), addr, x509.NewCertPool()); err == nil || got {
			t.Fatalf("advertised=%t, error=%v, want a read failure", got, err)
		}
	})
}
