package gateway

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestTenantDatabaseNeedsMigration(t *testing.T) {
	ctx := context.Background()
	client := fake.NewSimpleClientset()
	if need, err := TenantDatabaseNeedsMigration(ctx, client, "ns"); err != nil || !need {
		t.Fatalf("no uri Secret: need=%v err=%v, want need", need, err)
	}
	if err := reconcileTenantDatabaseURISecretForTest(ctx, client); err != nil {
		t.Fatal(err)
	}
	if need, err := TenantDatabaseNeedsMigration(ctx, client, "ns"); err != nil || need {
		t.Fatalf("uri Secret present: need=%v err=%v, want no migration", need, err)
	}
}

// TestTLSDialerVerifiesAgainstPool checks the probe dialer negotiates the
// Postgres SSLRequest and then verifies the server certificate against its pool.
func TestTLSDialerVerifiesAgainstPool(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.NotFoundHandler())
	srv.StartTLS()
	defer srv.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				if _, err := io.ReadFull(c, make([]byte, 8)); err != nil {
					return
				}
				_, _ = c.Write([]byte("S"))
				_ = tls.Server(c, srv.TLS).Handshake()
			}()
		}
	}()

	trusted := x509.NewCertPool()
	trusted.AddCert(srv.Certificate())
	good := tlsDialer{&tls.Config{RootCAs: trusted, ServerName: "example.com"}}
	conn, err := good.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("trusted CA: %v", err)
	}
	conn.Close()

	bad := tlsDialer{&tls.Config{RootCAs: x509.NewCertPool(), ServerName: "example.com"}}
	if conn, err := bad.Dial("tcp", ln.Addr().String()); err == nil {
		conn.Close()
		t.Fatal("untrusted CA: dial succeeded, want a verification error")
	}
}

func reconcileTenantDatabaseURISecretForTest(ctx context.Context, client *fake.Clientset) error {
	_, err := client.CoreV1().Secrets("ns").Create(ctx, &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: tenantGatewayDBURISecretName, Namespace: "ns"}}, metav1.CreateOptions{})
	return err
}
