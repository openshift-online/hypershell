package apps

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/hybridtls"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	reflection "google.golang.org/grpc/reflection/grpc_reflection_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// AdvertisesDiscovery checks the deployed gateway before provisioning a
// discovery reader. Reflection only needs the gateway CA, no client identity.
func AdvertisesDiscovery(ctx context.Context, kube kubernetes.Interface, namespace string) (bool, error) {
	g, ok := discoveryGateway(namespace, "managed")
	if !ok {
		return false, errors.New("invalid managed gateway namespace")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	secret, err := kube.CoreV1().Secrets(namespace).Get(ctx, "openshell-server-tls", metav1.GetOptions{})
	if err != nil {
		return false, fmt.Errorf("read gateway trust: %w", err)
	}
	ca := x509.NewCertPool()
	if !ca.AppendCertsFromPEM(secret.Data["ca.crt"]) {
		return false, errors.New("missing gateway CA")
	}
	return reflectDiscovery(ctx, g.Endpoint, ca)
}

func reflectDiscovery(ctx context.Context, endpoint string, ca *x509.CertPool) (bool, error) {
	tc := &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: ca, VerifyConnection: hybridtls.Verify}
	conn, err := grpc.NewClient(endpoint, grpc.WithTransportCredentials(credentials.NewTLS(tc)))
	if err != nil {
		return false, err
	}
	defer func() { _ = conn.Close() }()
	s, err := reflection.NewServerReflectionClient(conn).ServerReflectionInfo(ctx)
	if err != nil {
		return false, err
	}
	err = s.Send(&reflection.ServerReflectionRequest{MessageRequest: &reflection.ServerReflectionRequest_FileContainingSymbol{FileContainingSymbol: "openshell.v1.ServiceDiscovery"}})
	// A server without reflection may close the stream before Send returns.
	// In that case gRPC reports EOF on Send and the final status on Recv.
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	res, err := s.Recv()
	if status.Code(err) == codes.Unimplemented {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if e := res.GetErrorResponse(); e != nil {
		if e.GetErrorCode() == int32(codes.NotFound) {
			return false, nil
		}
		return false, fmt.Errorf("gateway reflection failed with code %d", e.GetErrorCode())
	}
	return watchDescriptor(res.GetFileDescriptorResponse().GetFileDescriptorProto())
}

func watchDescriptor(files [][]byte) (bool, error) {
	for _, raw := range files {
		var f descriptorpb.FileDescriptorProto
		if err := proto.Unmarshal(raw, &f); err != nil {
			return false, err
		}
		if f.GetPackage() != "openshell.v1" {
			continue
		}
		for _, svc := range f.GetService() {
			if svc.GetName() != "ServiceDiscovery" {
				continue
			}
			for _, m := range svc.GetMethod() {
				if m.GetName() == "WatchServiceRoutes" {
					return m.GetServerStreaming() && !m.GetClientStreaming() && m.GetInputType() == ".openshell.v1.WatchServiceRoutesRequest" && m.GetOutputType() == ".openshell.v1.WatchServiceRoutesResponse", nil
				}
			}
			return false, nil
		}
	}
	return false, errors.New("incomplete gateway reflection response")
}
