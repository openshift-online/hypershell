package apps

import (
	"encoding/json"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	clienttesting "k8s.io/client-go/testing"

	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

var certificatesResource = schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}

// newCertificateClient returns a dynamic client that serves cert-manager
// Certificates, holding the given ones.
func newCertificateClient(t *testing.T, certs ...*unstructured.Unstructured) *dynamicfake.FakeDynamicClient {
	t.Helper()
	d := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{certificatesResource: "CertificateList"})
	for _, c := range certs {
		if err := d.Tracker().Create(certificatesResource, c, c.GetNamespace()); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

// readerCertificate is the discovery reader Certificate the controller
// applies, labelled with owner.
func readerCertificate(ns, owner string) *unstructured.Unstructured {
	c := &unstructured.Unstructured{}
	c.SetAPIVersion("cert-manager.io/v1")
	c.SetKind("Certificate")
	c.SetName(reader)
	c.SetNamespace(ns)
	c.SetUID("reader-cert")
	if owner != "" {
		c.SetLabels(map[string]string{"app.kubernetes.io/managed-by": owner})
	}
	return c
}

// Revocation empties the grant of a gateway in the grant file form and keeps
// the CA the gateway trusts.
// Verifies: OSG-SVCX-05.01
func TestRevokeReader(t *testing.T) {
	k := fake.NewSimpleClientset()
	d := newCertificateClient(t)
	ctx := t.Context()
	const ns = "openshell-0123456789abcdef"
	if err := revokeReader(ctx, k, d, ns); err != nil {
		t.Fatal(err)
	}
	grants := k.CoreV1().Secrets(ns)
	grant, err := grants.Create(ctx, &core.Secret{ObjectMeta: meta.ObjectMeta{Name: "hypershell-service-reader", ResourceVersion: "1"}, Data: map[string][]byte{"ca.crt": []byte("untouched"), "grants.json": []byte("prior")}}, meta.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if revokeReader(ctx, k, d, ns) == nil {
		t.Fatal("accepted unowned reader")
	}
	grant.Labels = map[string]string{"app.kubernetes.io/managed-by": "hypershell-services"}
	if _, err := grants.Update(ctx, grant, meta.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := revokeReader(ctx, k, d, ns); err != nil {
			t.Fatal(err)
		}
	}
	got, err := grants.Get(ctx, grant.Name, meta.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if string(got.Data["ca.crt"]) != "untouched" || string(got.Data["grants.json"]) != `{"readers":[]}` {
		t.Fatal("incorrect grant revocation")
	}
	patches := 0
	for _, a := range k.Actions() {
		if a.GetVerb() == "patch" {
			patches++
		}
	}
	if patches != 1 {
		t.Fatalf("got %d writes, want one", patches)
	}
}

// Revocation deletes the reader's Certificate, so cert-manager stops renewing
// it, and the Secret with its private key and certificate. It never touches
// a Helm release: it needs only the Kubernetes and cert-manager APIs.
// Verifies: OSG-SVCX-06.06
func TestRevokeReaderDeletesKeyAndCertificate(t *testing.T) {
	ctx := t.Context()
	const ns = "openshell-0123456789abcdef"
	key := &core.Secret{ObjectMeta: meta.ObjectMeta{Name: reader, Namespace: ns, UID: "reader-key", Annotations: map[string]string{"cert-manager.io/certificate-name": reader}}, Data: map[string][]byte{"tls.key": []byte("k"), "tls.crt": []byte("c"), "ca.crt": []byte("ca")}}
	grant := &core.Secret{ObjectMeta: meta.ObjectMeta{Name: "hypershell-service-reader", Namespace: ns, Labels: map[string]string{"app.kubernetes.io/managed-by": "hypershell-services"}}, Data: map[string][]byte{"ca.crt": []byte("ca"), "grants.json": []byte(`{"readers":[{"certificate_sha256":"ab","all_workspaces":true}]}`)}}
	k := fake.NewSimpleClientset(key, grant)
	d := newCertificateClient(t, readerCertificate(ns, "hypershell-services"))
	// The Certificate is deleted before the key, so cert-manager cannot
	// reissue the key it would otherwise renew.
	deletes := 0
	k.PrependReactor("delete", "secrets", func(clienttesting.Action) (bool, runtime.Object, error) {
		deletes++
		if _, err := d.Resource(certificatesResource).Namespace(ns).Get(ctx, reader, meta.GetOptions{}); !apierrors.IsNotFound(err) {
			t.Errorf("key Secret deleted while the Certificate exists: %v", err)
		}
		return false, nil, nil
	})
	for range 2 {
		if err := revokeReader(ctx, k, d, ns); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Resource(certificatesResource).Namespace(ns).Get(ctx, reader, meta.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("reader Certificate still exists: %v", err)
	}
	if _, err := k.CoreV1().Secrets(ns).Get(ctx, reader, meta.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("reader key Secret still exists: %v", err)
	}
	got, err := k.CoreV1().Secrets(ns).Get(ctx, grant.Name, meta.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if string(got.Data["ca.crt"]) != "ca" || string(got.Data["grants.json"]) != `{"readers":[]}` {
		t.Fatalf("reader Secret = %q, want the CA kept and an empty grant", got.Data)
	}
	if deletes != 1 {
		t.Fatalf("key Secret deleted %d times, want once", deletes)
	}
}

// Revocation never deletes a Certificate or key Secret that HyperShell does
// not own.
// Verifies: OSG-SVCX-06.06
func TestRevokeReaderRejectsUnownedCredentials(t *testing.T) {
	ctx := t.Context()
	const ns = "openshell-0123456789abcdef"
	if err := revokeReader(ctx, fake.NewSimpleClientset(), newCertificateClient(t, readerCertificate(ns, "someone-else")), ns); err == nil {
		t.Fatal("deleted an unowned Certificate")
	}
	key := &core.Secret{ObjectMeta: meta.ObjectMeta{Name: reader, Namespace: ns}}
	k := fake.NewSimpleClientset(key)
	if err := revokeReader(ctx, k, newCertificateClient(t), ns); err == nil {
		t.Fatal("deleted an unowned key Secret")
	}
	if _, err := k.CoreV1().Secrets(ns).Get(ctx, reader, meta.GetOptions{}); err != nil {
		t.Fatalf("unowned key Secret removed: %v", err)
	}
}

// The reader certificate lives at most 24 hours and renews well before it
// expires.
// Verifies: OSG-SVCX-06.06
func TestReaderCertificateLifetime(t *testing.T) {
	d, err := time.ParseDuration(readerCertificateDuration)
	if err != nil {
		t.Fatal(err)
	}
	renew, err := time.ParseDuration(readerCertificateRenewBefore)
	if err != nil {
		t.Fatal(err)
	}
	if d > 24*time.Hour || d < time.Hour {
		t.Fatalf("reader duration %s, want at most 24h and at least cert-manager's 1h minimum", d)
	}
	if renew <= 0 || renew >= d {
		t.Fatalf("renewBefore %s must fall inside duration %s", renew, d)
	}
	// The applied Certificate carries the lifetime for the reader only.
	const ns = "openshell-0123456789abcdef"
	specs := map[string]map[string]interface{}{}
	client := newCertificateClient(t)
	client.PrependReactor("patch", "certificates", func(a clienttesting.Action) (bool, runtime.Object, error) {
		p := a.(clienttesting.PatchAction)
		var body struct {
			Spec map[string]interface{} `json:"spec"`
		}
		if err := json.Unmarshal(p.GetPatch(), &body); err != nil {
			t.Fatal(err)
		}
		specs[p.GetName()] = body.Spec
		return true, readerCertificate(ns, appManagedBy), nil
	})
	k := fake.NewSimpleClientset()
	for _, tc := range []struct{ name, dns string }{{reader, ""}, {proxy + "-tls", proxy + "." + ns + ".svc"}} {
		if _, err := certificate(t.Context(), k, &provisioner{Interface: client}, ns, tc.name, tc.dns); err != nil && !apierrors.IsNotFound(err) {
			t.Fatal(err)
		}
	}
	if got := specs[reader]; got["duration"] != readerCertificateDuration || got["renewBefore"] != readerCertificateRenewBefore {
		t.Errorf("reader Certificate spec %v, want duration %s and renewBefore %s", got, readerCertificateDuration, readerCertificateRenewBefore)
	}
	if got := specs[proxy+"-tls"]; got == nil || got["duration"] != nil || got["renewBefore"] != nil {
		t.Errorf("server Certificate spec %v, want the cert-manager default lifetime", got)
	}
}

// Verifies: OSG-SVCX-05.03
func TestReaderReenableAfterRevocation(t *testing.T) {
	k := fake.NewSimpleClientset()
	ctx := t.Context()
	const ns = "openshell-0123456789abcdef"
	for _, value := range []string{"first", "", "", "second", "second"} {
		var err error
		if value == "" {
			err = revokeReader(ctx, k, newCertificateClient(t), ns)
		} else {
			err = reconcileReader(ctx, k, ns, []byte("test-ca"), value)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	got, err := k.CoreV1().Secrets(ns).Get(ctx, "hypershell-service-reader", meta.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if string(got.Data["ca.crt"]) != "test-ca" || string(got.Data["grants.json"]) != "second" {
		t.Fatal("reader did not recover")
	}
	patches := 0
	for _, a := range k.Actions() {
		if a.GetVerb() == "patch" {
			patches++
			if a.(clienttesting.PatchAction).GetPatchType() != types.MergePatchType {
				t.Fatal("mixing apply with merge causes field ownership conflict")
			}
		}
	}
	if patches != 2 {
		t.Fatalf("got %d writes after creation, want revocation and restoration", patches)
	}
}

// Verifies: OSG-SVCX-05.03
func TestReenableWaitsForDiscovery(t *testing.T) {
	c := controller{exposure: map[string][2]string{"g": {"enabled", ""}}, connected: map[string]bool{}}
	if state, reason, ok := c.observation("g"); !ok || state != "enabling" || reason != ReasonRoutesPending {
		t.Fatal("reported enabled before discovery connected")
	}
	c.connected["g"] = true
	if state, _, ok := c.observation("g"); !ok || state != "enabled" {
		t.Fatal("live discovery did not restore enabled state")
	}
}

// Verifies: OSG-SVCX-05.03
func TestSettingTransitionObservation(t *testing.T) {
	for state, want := range map[string]bool{"enabled": true, "enabling": true, "disabled": false, "disabling": false} {
		stale := !want
		if matchesSetting(&stale, state) || !matchesSetting(&want, state) || !matchesSetting(nil, state) {
			t.Errorf("wrong generation acknowledgement for %s", state)
		}
	}
}

// Verifies: OSG-SVCX-05.03
func TestReenableWaitsForLazyProxy(t *testing.T) {
	now := time.Now()
	c := controller{connected: map[string]bool{"g": true}, views: map[string][]route{"g": {{Host: "a", Until: now.Add(time.Minute)}, {Host: "b", Until: now.Add(time.Minute)}}}}
	if c.discoveryReadyLocked("g", now) {
		t.Fatal("ready before the proxy exists")
	}
	c.served = map[string]bool{"a": true}
	c.servedBy = map[string]string{"a": "other"}
	if c.discoveryReadyLocked("g", now) {
		t.Fatal("another gateway satisfied readiness")
	}
	c.servedBy["a"] = "g"
	if !c.discoveryReadyLocked("g", now) {
		t.Fatal("withheld sibling hid an active route")
	}
	delete(c.served, "a")
	if !c.discoveryReadyLocked("g", now.Add(time.Hour)) {
		t.Fatal("expired demand prevented idle readiness")
	}
}
