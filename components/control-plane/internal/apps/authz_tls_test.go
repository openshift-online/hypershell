package apps

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/yaml"

	"github.com/openshift-online/hypershell/components/control-plane/internal/gateway"
)

// testAuthz publishes fixed authorization material.
func testAuthz(ca string) func() (authzPublication, error) {
	return func() (authzPublication, error) {
		return authzPublication{CA: ca, ClientCert: []byte("client-cert"), ClientKey: []byte("client-key")}, nil
	}
}

type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	pem  []byte
}

func newTestCA(t *testing.T, name string) testCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return testCA{cert: cert, key: key, pem: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})}
}

// issue returns the PEM certificate and key of a leaf that ca signs.
func (ca testCA) issue(t *testing.T, dns string, usage x509.ExtKeyUsage) ([]byte, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: dns}, DNSNames: []string{dns},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{usage},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
}

func writeFiles(t *testing.T, dir string, files map[string][]byte) {
	t.Helper()
	for name, b := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

const testAuthzHost = "hypershell-service-authz.hypershell-system.svc.cluster.local"

// writeAuthzDir lays out the mounted authorization material: the serving
// certificate and its root, and Envoy's client certificate and its root.
func writeAuthzDir(t *testing.T, dir string, serverCA, clientCA testCA) {
	t.Helper()
	serverCert, serverKey := serverCA.issue(t, testAuthzHost, x509.ExtKeyUsageServerAuth)
	clientCert, clientKey := clientCA.issue(t, "application-gateway", x509.ExtKeyUsageClientAuth)
	writeFiles(t, dir, map[string][]byte{
		"tls.crt": serverCert, "tls.key": serverKey, "ca.crt": serverCA.pem,
		"client/tls.crt": clientCert, "client/tls.key": clientKey, "client/ca.crt": clientCA.pem,
	})
}

// handshake connects a client that presents certs and returns the server's
// handshake result.
func handshake(t *testing.T, ln net.Listener, roots *x509.CertPool, certs []tls.Certificate) error {
	t.Helper()
	result := make(chan error, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			result <- err
			return
		}
		defer func() { _ = c.Close() }()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		result <- c.(*tls.Conn).Handshake()
	}()
	client, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots, ServerName: testAuthzHost, Certificates: certs})
	if err == nil {
		// TLS 1.3 clients finish before the server checks their certificate;
		// read so that the server's alert or close is observed.
		_ = client.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, _ = client.Read(make([]byte, 1))
		_ = client.Close()
	}
	return <-result
}

// Verifies: OSG-SVCX-24
func TestAuthorizationListenerRequiresClientCertificate(t *testing.T) {
	serverCA, clientCA, otherCA := newTestCA(t, "server-ca"), newTestCA(t, "client-ca"), newTestCA(t, "other-ca")
	dir := t.TempDir()
	writeAuthzDir(t, dir, serverCA, clientCA)
	tc, src, err := authorizationTLS(dir)
	if err != nil {
		t.Fatal(err)
	}
	if tc.ClientAuth != tls.RequireAndVerifyClientCert || tc.MinVersion != tls.VersionTLS13 || tc.CurvePreferences != nil || tc.CipherSuites != nil || tc.VerifyConnection == nil {
		t.Fatalf("authorization listener TLS policy: %+v", tc)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", tc)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(serverCA.pem)
	pair := func(ca testCA) []tls.Certificate {
		cert, key := ca.issue(t, "application-gateway", x509.ExtKeyUsageClientAuth)
		kp, err := tls.X509KeyPair(cert, key)
		if err != nil {
			t.Fatal(err)
		}
		return []tls.Certificate{kp}
	}

	if err := handshake(t, ln, roots, nil); err == nil {
		t.Fatal("a client without a certificate was accepted")
	}
	if err := handshake(t, ln, roots, pair(otherCA)); err == nil {
		t.Fatal("a client certificate from another CA was accepted")
	}
	if err := handshake(t, ln, roots, pair(serverCA)); err == nil {
		t.Fatal("a client certificate from the serving CA was accepted")
	}
	if err := handshake(t, ln, roots, pair(clientCA)); err != nil {
		t.Fatalf("the application Gateway client certificate was rejected: %v", err)
	}

	// The published material is what the controller copies to the
	// application Gateway, and renewals take effect without a restart.
	pub, err := src.publication()
	if err != nil || pub.CA != string(serverCA.pem) || !strings.Contains(string(pub.ClientCert), "CERTIFICATE") || !strings.Contains(string(pub.ClientKey), "PRIVATE KEY") {
		t.Fatalf("publication %v: %v", pub, err)
	}
	renewed := newTestCA(t, "client-ca-renewed")
	writeAuthzDir(t, dir, serverCA, renewed)
	src.mu.Lock()
	src.loaded = time.Time{}
	src.mu.Unlock()
	if err := handshake(t, ln, roots, pair(clientCA)); err == nil {
		t.Fatal("a client certificate from the replaced client CA was accepted after reload")
	}
	if err := handshake(t, ln, roots, pair(renewed)); err != nil {
		t.Fatalf("the renewed client certificate was rejected: %v", err)
	}
}

// Verifies: OSG-SVCX-24
func TestAuthorizationTLSNeedsClientMaterial(t *testing.T) {
	serverCA := newTestCA(t, "server-ca")
	dir := t.TempDir()
	cert, key := serverCA.issue(t, testAuthzHost, x509.ExtKeyUsageServerAuth)
	writeFiles(t, dir, map[string][]byte{"tls.crt": cert, "tls.key": key, "ca.crt": serverCA.pem})
	if _, _, err := authorizationTLS(dir); err == nil || !strings.Contains(err.Error(), "client/") {
		t.Fatalf("listener without client material: %v", err)
	}
	writeFiles(t, dir, map[string][]byte{"client/tls.crt": cert, "client/tls.key": key, "client/ca.crt": []byte("not a certificate")})
	if _, _, err := authorizationTLS(dir); err == nil {
		t.Fatal("listener accepted a client CA without a certificate")
	}
}

// Verifies: OSG-SVCX-24
func TestClusterControlsPublishEnvoyClientCertificate(t *testing.T) {
	cfg := testConfig()
	filter := buildClusterEnvoyFilter(cfg)
	found := false
	for _, p := range entries(filter.Object, "spec", "configPatches") {
		if nested(p, "applyTo") != "CLUSTER" {
			continue
		}
		sds := entries(nested(p, "patch", "value"), "transport_socket", "typed_config", "common_tls_context", "tls_certificate_sds_secret_configs")
		found = len(sds) == 1 && nested(sds[0], "name") == authzClientSecret(cfg)
	}
	if !found {
		t.Fatal("authorization cluster presents no client certificate")
	}

	k := newCluster(t)
	in := &ingress{cfg: cfg, d: k, authz: testAuthz("ca"), confirm: &fakeConfirmer{state: EnvoyState{Client: true}}}
	if reason, err := in.ensureCluster(t.Context()); reason != "" || err != nil {
		t.Fatalf("reason %q: %v", reason, err)
	}
	secret, err := k.Resource(gvrSecret).Namespace(cfg.GatewayNamespace).Get(t.Context(), authzClientSecret(cfg), meta.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(secretBytes(secret, "sds.json"), &response); err != nil {
		t.Fatal(err)
	}
	resource := only(response, "resources")
	cert := nested(resource, "tls_certificate")
	if nested(resource, "name") != authzClientSecret(cfg) || nested(cert, "certificate_chain", "inline_bytes") != base64.StdEncoding.EncodeToString([]byte("client-cert")) || nested(cert, "private_key", "inline_bytes") != base64.StdEncoding.EncodeToString([]byte("client-key")) || len(secretBytes(secret, "ca.crt")) != 0 {
		t.Fatal("invalid authorization client SDS document")
	}
	if err := in.withdrawAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Resource(gvrSecret).Namespace(cfg.GatewayNamespace).Get(t.Context(), authzClientSecret(cfg), meta.GetOptions{}); err == nil {
		t.Fatal("withdrawal kept the Envoy client certificate")
	}

	missing := &ingress{cfg: cfg, d: newCluster(t), authz: func() (authzPublication, error) { return authzPublication{CA: "ca"}, nil }}
	if reason, _ := missing.ensureCluster(t.Context()); reason != ReasonAuthorizationUnavailable {
		t.Fatalf("missing client certificate: reason %q", reason)
	}
}

// Verifies: OSG-SVCX-21.03
func TestRouteAdmissionGate(t *testing.T) {
	now := time.Now()
	valid := testCertificate(t, "*."+testDomain, now.Add(24*time.Hour))
	httpRoute := []any{map[string]any{"group": "gateway.networking.k8s.io", "kind": "HTTPRoute"}}
	selector := func(s map[string]any) map[string]any {
		return map[string]any{"from": "Selector", "selector": s}
	}
	pinned := map[string]any{"matchLabels": map[string]any{"hypershell.redhat.io/managed": "true"}}
	expr := func(op string, values ...any) map[string]any {
		e := map[string]any{"key": "hypershell.redhat.io/managed", "operator": op}
		if values != nil {
			e["values"] = values
		}
		return map[string]any{"matchExpressions": []any{e}}
	}
	for name, tc := range map[string]struct {
		admission map[string]any
		met       bool
	}{
		"matchLabels pins the management label":   {map[string]any{"namespaces": selector(pinned), "kinds": httpRoute}, true},
		"In with only true pins the label":        {map[string]any{"namespaces": selector(expr("In", "true")), "kinds": httpRoute}, true},
		"kind without group defaults to the API":  {map[string]any{"namespaces": selector(pinned), "kinds": []any{map[string]any{"kind": "HTTPRoute"}}}, true},
		"extra requirements only narrow":          {map[string]any{"namespaces": selector(map[string]any{"matchLabels": map[string]any{"hypershell.redhat.io/managed": "true", "team": "a"}}), "kinds": httpRoute}, true},
		"empty selector":                          {map[string]any{"namespaces": selector(map[string]any{}), "kinds": httpRoute}, false},
		"no selector":                             {map[string]any{"namespaces": map[string]any{"from": "Selector"}, "kinds": httpRoute}, false},
		"selector without the management label":   {map[string]any{"namespaces": selector(map[string]any{"matchLabels": map[string]any{"team": "a"}}), "kinds": httpRoute}, false},
		"management label with another value":     {map[string]any{"namespaces": selector(map[string]any{"matchLabels": map[string]any{"hypershell.redhat.io/managed": "false"}}), "kinds": httpRoute}, false},
		"NotIn does not pin":                      {map[string]any{"namespaces": selector(expr("NotIn", "false")), "kinds": httpRoute}, false},
		"Exists does not pin":                     {map[string]any{"namespaces": selector(expr("Exists")), "kinds": httpRoute}, false},
		"DoesNotExist does not pin":               {map[string]any{"namespaces": selector(expr("DoesNotExist")), "kinds": httpRoute}, false},
		"In with another value does not pin":      {map[string]any{"namespaces": selector(expr("In", "true", "false")), "kinds": httpRoute}, false},
		"empty kinds admit GRPCRoute":             {map[string]any{"namespaces": selector(pinned)}, false},
		"GRPCRoute admitted":                      {map[string]any{"namespaces": selector(pinned), "kinds": append([]any{map[string]any{"group": "gateway.networking.k8s.io", "kind": "GRPCRoute"}}, httpRoute...)}, false},
		"HTTPRoute of another group":              {map[string]any{"namespaces": selector(pinned), "kinds": []any{map[string]any{"group": "", "kind": "HTTPRoute"}}}, false},
		"all namespaces":                          {map[string]any{"namespaces": map[string]any{"from": "All"}, "kinds": httpRoute}, false},
		"same namespace":                          {map[string]any{"namespaces": map[string]any{"from": "Same"}, "kinds": httpRoute}, false},
		"no allowedRoutes defaults to Same":       {map[string]any{}, false},
		"selector pinned but from All":            {map[string]any{"namespaces": map[string]any{"from": "All", "selector": pinned}, "kinds": httpRoute}, false},
		"matchExpressions not a list is rejected": {map[string]any{"namespaces": selector(map[string]any{"matchExpressions": "hypershell.redhat.io/managed"}), "kinds": httpRoute}, false},
	} {
		objs := []runtime.Object{applicationGatewayAdmitting(tc.admission), wildcardSecret(valid), envoyDeployment(istioRevision)}
		got := clusterGate(t.Context(), newCluster(t, objs...), testConfig(), now)
		if tc.met && got != "" || !tc.met && got != ReasonListenerRouteAdmission {
			t.Errorf("%s: got %q", name, got)
		}
	}
	// The gate pins a label the control plane stamps on gateway namespaces.
	if gateway.ManagedNamespaceLabels("hypershell-system")["hypershell.redhat.io/managed"] != "true" {
		t.Fatal("management label drifted from the gateway namespace labels")
	}
}

func readObjects(t *testing.T, path string) []map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for _, doc := range strings.Split(string(data), "\n---\n") {
		var m map[string]any
		if err := yaml.Unmarshal([]byte(doc), &m); err != nil {
			t.Fatal(err)
		}
		if m != nil {
			out = append(out, m)
		}
	}
	return out
}

// The component ships the Service that Envoy calls, a NetworkPolicy that
// admits only the application Gateway's Envoy pods to the port, and the
// certificate material at the paths the listener reads.
// Verifies: OSG-SVCX-24
func TestDeploymentShipsAuthorizationListener(t *testing.T) {
	const dir = "../../../../deploy/components/sandbox-services/"
	byKind := map[string]map[string]any{}
	for _, o := range readObjects(t, dir+"authz.yaml") {
		byKind[o["kind"].(string)+"/"+nested(o, "metadata", "name").(string)] = o
	}
	svc := byKind["Service/"+authzService]
	port := only(svc, "spec", "ports")
	if svc == nil || nested(svc, "spec", "selector", "app") != "hypershell-controller" || nested(port, "port") != float64(authzPort) || nested(port, "targetPort") != float64(authzPort) {
		t.Fatalf("authorization Service: %v", svc)
	}
	np := byKind["NetworkPolicy/"+authzService]
	rule := only(np, "spec", "ingress")
	from := only(rule, "from")
	if np == nil || nested(np, "spec", "podSelector", "matchLabels", "app") != "hypershell-controller" || len(entries(rule, "ports")) != 1 || nested(only(rule, "ports"), "port") != float64(authzPort) ||
		nested(from, "namespaceSelector", "matchLabels", "kubernetes.io/metadata.name") != defaultApplicationNamespace || nested(from, "podSelector", "matchLabels", labelGatewayName) == nil {
		t.Fatalf("authorization NetworkPolicy: %v", np)
	}
	server := byKind["Certificate/hypershell-service-authz"]
	names := entries(server, "spec", "dnsNames")
	if server == nil || len(names) == 0 || names[0] != fqdn(authzService, "hypershell-system") {
		t.Fatalf("serving certificate: %v", server)
	}
	client := byKind["Certificate/hypershell-service-authz-client"]
	if client == nil || nested(client, "spec", "issuerRef", "name") != "hypershell-service-authz-client-ca" || nested(byKind["Issuer/hypershell-service-authz-client-ca"], "spec", "ca", "secretName") != "hypershell-service-authz-client-ca" {
		t.Fatalf("client certificate is not issued by the dedicated client CA: %v", client)
	}

	patch := readObjects(t, dir+"controller.yaml")[0]
	spec := nested(patch, "spec", "template", "spec")
	mounted := false
	for _, m := range entries(only(spec, "containers"), "volumeMounts") {
		mounted = mounted || (nested(m, "name") == "service-authz" && nested(m, "mountPath") == defaultAuthorizationTLSDir)
	}
	paths := map[string]string{}
	for _, v := range entries(spec, "volumes") {
		if nested(v, "name") != "service-authz" {
			continue
		}
		for _, src := range entries(v, "projected", "sources") {
			for _, item := range entries(src, "secret", "items") {
				paths[nested(item, "path").(string)] = nested(src, "secret", "name").(string)
			}
		}
	}
	for path, secret := range map[string]string{
		"tls.crt": "hypershell-service-authz", "tls.key": "hypershell-service-authz", "ca.crt": "hypershell-service-authz",
		"client/tls.crt": "hypershell-service-authz-client", "client/tls.key": "hypershell-service-authz-client", "client/ca.crt": "hypershell-service-authz-client",
	} {
		if paths[path] != secret {
			t.Errorf("mounted %s from %q, want %q", path, paths[path], secret)
		}
	}
	if !mounted {
		t.Fatal("authorization material not mounted at the listener's directory")
	}
}
