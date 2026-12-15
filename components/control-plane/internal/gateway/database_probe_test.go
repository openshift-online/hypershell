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

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestTenantDatabaseNeedsMigration(t *testing.T) {
	ctx := context.Background()
	client := fake.NewSimpleClientset()
	if need, err := TenantDatabaseNeedsMigration(ctx, client, "ns"); err != nil || !need {
		t.Fatalf("no Deployment: need=%v err=%v, want need", need, err)
	}
	dep := func(secret string) *appsv1.Deployment {
		return &appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{Name: "openshell-gateway", Namespace: "ns"},
			Spec: appsv1.DeploymentSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{
				Env: []corev1.EnvVar{{Name: "OPENSHELL_DB_URL", ValueFrom: &corev1.EnvVarSource{
					SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: secret}, Key: "uri"}}}},
			}}}}},
		}
	}
	if _, err := client.AppsV1().Deployments("ns").Create(ctx, dep(tenantGatewayDBSecretName), metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	if need, err := TenantDatabaseNeedsMigration(ctx, client, "ns"); err != nil || !need {
		t.Fatalf("legacy Secret deployed: need=%v err=%v, want need", need, err)
	}
	if _, err := client.AppsV1().Deployments("ns").Update(ctx, dep(tenantGatewayDBURISecretName), metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if need, err := TenantDatabaseNeedsMigration(ctx, client, "ns"); err != nil || need {
		t.Fatalf("verified Secret deployed: need=%v err=%v, want no migration", need, err)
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
	defer func() { _ = ln.Close() }()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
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
	_ = conn.Close()

	bad := tlsDialer{&tls.Config{RootCAs: x509.NewCertPool(), ServerName: "example.com"}}
	if conn, err := bad.Dial("tcp", ln.Addr().String()); err == nil {
		_ = conn.Close()
		t.Fatal("untrusted CA: dial succeeded, want a verification error")
	}
}
