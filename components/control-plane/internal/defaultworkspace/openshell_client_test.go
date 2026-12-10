package defaultworkspace

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"testing"
	"time"

	"google.golang.org/grpc/connectivity"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestGRPCOpenShellClientTLSUsesGatewaySecret(t *testing.T) {
	secret := clientTLSSecret(t)
	client := NewGRPCOpenShellClient(fake.NewSimpleClientset(secret))

	certificate, rootCAs, _, err := client.clientTLS(t.Context(), "gateway-namespace")
	if err != nil {
		t.Fatalf("clientTLS() error = %v", err)
	}
	if len(certificate.Certificate) == 0 {
		t.Fatal("clientTLS() returned no client certificate")
	}
	expectedRootCAs := x509.NewCertPool()
	if !expectedRootCAs.AppendCertsFromPEM(secret.Data[corev1.ServiceAccountRootCAKey]) {
		t.Fatal("failed to parse expected gateway CA")
	}
	if !rootCAs.Equal(expectedRootCAs) {
		t.Fatal("clientTLS() did not trust the gateway CA")
	}
}

func TestBootstrapRequestIDIsStableForTheSameMembership(t *testing.T) {
	first := bootstrapRequestID("gateway-namespace", "subject-id", "user")
	second := bootstrapRequestID("gateway-namespace", "subject-id", "user")
	if first != second {
		t.Fatalf("bootstrapRequestID() = %q, want stable %q", first, second)
	}
	if first == bootstrapRequestID("gateway-namespace", "other-subject", "user") {
		t.Fatal("bootstrapRequestID() did not distinguish subjects")
	}
}

func TestGRPCOpenShellClientTLSFailsWithoutGatewayCA(t *testing.T) {
	secret := clientTLSSecret(t)
	delete(secret.Data, corev1.ServiceAccountRootCAKey)
	client := NewGRPCOpenShellClient(fake.NewSimpleClientset(secret))

	_, _, _, err := client.clientTLS(t.Context(), "gateway-namespace")
	if err == nil {
		t.Fatal("clientTLS() error = nil, want missing CA failure")
	}
}

func clientTLSSecret(t *testing.T) *corev1.Secret {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate CA key: %v", err)
	}
	caTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test-ca"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, caKey.Public(), caKey)
	if err != nil {
		t.Fatalf("create CA certificate: %v", err)
	}

	clientKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate client key: %v", err)
	}
	clientTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "openshell-client"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	clientDER, err := x509.CreateCertificate(rand.Reader, clientTemplate, caTemplate, clientKey.Public(), caKey)
	if err != nil {
		t.Fatalf("create client certificate: %v", err)
	}
	clientKeyDER, err := x509.MarshalECPrivateKey(clientKey)
	if err != nil {
		t.Fatalf("marshal client key: %v", err)
	}
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: clientTLSSecretName, Namespace: "gateway-namespace"},
		Type:       corev1.SecretTypeTLS,
		Data: map[string][]byte{
			corev1.TLSCertKey:              pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: clientDER}),
			corev1.TLSPrivateKeyKey:        pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: clientKeyDER}),
			corev1.ServiceAccountRootCAKey: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}),
		},
	}
}

func TestPublicGatewayTargetUsesSystemTrustWithoutReadingSecrets(t *testing.T) {
	client := NewGRPCOpenShellClient(fake.NewSimpleClientset())

	target, credentials, _, err := client.grpcTarget(t.Context(), GatewayTarget{
		Endpoint: "https://gw-1.apps.aws.example.com", Namespace: "gateway-namespace", Public: true,
	})
	if err != nil {
		t.Fatalf("grpcTarget() error = %v", err)
	}
	if target != "passthrough:///gw-1.apps.aws.example.com:443" {
		t.Fatalf("grpcTarget() target = %q", target)
	}
	if credentials.Info().SecurityProtocol != "tls" {
		t.Fatalf("grpcTarget() security protocol = %q, want tls", credentials.Info().SecurityProtocol)
	}
}

func TestPublicGatewayTargetRejectsPlaintext(t *testing.T) {
	client := NewGRPCOpenShellClient(fake.NewSimpleClientset())

	_, _, _, err := client.grpcTarget(t.Context(), GatewayTarget{
		Endpoint: "http://gw-1.apps.aws.example.com:80", Namespace: "gateway-namespace", Public: true,
	})
	if err == nil {
		t.Fatal("grpcTarget() error = nil, want plaintext public route rejected")
	}
}

func TestGRPCOpenShellClientReusesConnectionPerGateway(t *testing.T) {
	kube := fake.NewSimpleClientset(clientTLSSecret(t))
	client := NewGRPCOpenShellClient(kube)
	t.Cleanup(client.Close)
	gateway := GatewayTarget{Endpoint: clusterLocalGatewayEndpoint("gateway-namespace"), Namespace: "gateway-namespace"}

	first, err := client.connection(t.Context(), gateway)
	if err != nil {
		t.Fatalf("connection() error = %v", err)
	}
	second, err := client.connection(t.Context(), gateway)
	if err != nil {
		t.Fatalf("connection() error = %v", err)
	}
	if first != second {
		t.Fatal("connection() dialed a new connection for an unchanged gateway; want the shared one")
	}
}

func TestGRPCOpenShellClientRedialsWhenClientCertificateRotates(t *testing.T) {
	kube := fake.NewSimpleClientset(clientTLSSecret(t))
	client := NewGRPCOpenShellClient(kube)
	t.Cleanup(client.Close)
	gateway := GatewayTarget{Endpoint: clusterLocalGatewayEndpoint("gateway-namespace"), Namespace: "gateway-namespace"}

	first, err := client.connection(t.Context(), gateway)
	if err != nil {
		t.Fatalf("connection() error = %v", err)
	}
	if _, err := kube.CoreV1().Secrets("gateway-namespace").Update(t.Context(), clientTLSSecret(t), metav1.UpdateOptions{}); err != nil {
		t.Fatalf("rotate client TLS secret: %v", err)
	}
	second, err := client.connection(t.Context(), gateway)
	if err != nil {
		t.Fatalf("connection() error = %v", err)
	}
	if first == second {
		t.Fatal("connection() reused a connection after the client certificate rotated")
	}
	if state := first.GetState(); state != connectivity.Shutdown {
		t.Fatalf("replaced connection state = %v, want %v", state, connectivity.Shutdown)
	}
}

func TestGRPCOpenShellClientCloseShutsDownSharedConnections(t *testing.T) {
	client := NewGRPCOpenShellClient(fake.NewSimpleClientset())
	public := GatewayTarget{Endpoint: "https://gw-1.apps.aws.example.com", Namespace: "gateway-namespace", Public: true}
	plain := GatewayTarget{Endpoint: "http://openshell-gateway.gateway-namespace.svc.cluster.local:8080", Namespace: "gateway-namespace"}

	publicConn, err := client.connection(t.Context(), public)
	if err != nil {
		t.Fatalf("connection(public) error = %v", err)
	}
	again, err := client.connection(t.Context(), public)
	if err != nil || again != publicConn {
		t.Fatalf("connection(public) did not reuse the shared connection: err = %v", err)
	}
	plainConn, err := client.connection(t.Context(), plain)
	if err != nil {
		t.Fatalf("connection(plain) error = %v", err)
	}

	client.Close()
	for name, conn := range map[string]interface{ GetState() connectivity.State }{"public": publicConn, "plain": plainConn} {
		if state := conn.GetState(); state != connectivity.Shutdown {
			t.Fatalf("%s connection state after Close = %v, want %v", name, state, connectivity.Shutdown)
		}
	}
}

func TestGRPCOpenShellClientCallsFailWithoutDialingOnBadTarget(t *testing.T) {
	client := NewGRPCOpenShellClient(fake.NewSimpleClientset())
	t.Cleanup(client.Close)
	invalid := GatewayTarget{Endpoint: "://", Namespace: "gateway-namespace"}
	missingSecret := GatewayTarget{Endpoint: clusterLocalGatewayEndpoint("gateway-namespace"), Namespace: "gateway-namespace"}

	for name, gateway := range map[string]GatewayTarget{"invalid endpoint": invalid, "missing TLS secret": missingSecret} {
		if err := client.AddMember(t.Context(), gateway, "token", "default", "subject", "user"); err == nil {
			t.Fatalf("%s: AddMember() error = nil", name)
		}
		if _, err := client.HasWorkspaceMember(t.Context(), gateway, "token", "default", "subject"); err == nil {
			t.Fatalf("%s: HasWorkspaceMember() error = nil", name)
		}
		if _, err := client.ListWorkspaceVisibility(t.Context(), gateway, "token"); err == nil {
			t.Fatalf("%s: ListWorkspaceVisibility() error = nil", name)
		}
	}
	if got := len(client.conns); got != 0 {
		t.Fatalf("client kept %d connections after failed target resolution, want 0", got)
	}
}
