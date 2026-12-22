package apps

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"strings"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/hybridtls"

	"github.com/openshift-online/hypershell/components/control-plane/internal/keycloak"
	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

const proxy = "hypershell-service-auth"
const reader = "hypershell-service-discovery"
const listener = "hypershell-service-listener"

// The discovery reader certificate is short-lived (OSG-SVCX-06): a deleted
// copy reads routes for at most a day. The discovery watch reopens every
// 45 seconds and reloads the renewed certificate, so the renewal window only
// needs to outlast a cert-manager outage of a few hours.
const (
	readerCertificateDuration    = "24h"
	readerCertificateRenewBefore = "8h"
)

type object = map[string]any

// provisioner lives only as long as the gateway. Retain no secret payloads
// and compare live resource versions so external edits invalidate the memo.
type provisioner struct {
	dynamic.Interface
	writes writeMemo
}

func apply(ctx context.Context, d *provisioner, ns, group, resource, kind, name string, spec object) error {
	version := "v1"
	if group != "" {
		version = group + "/v1"
	}
	body, err := json.Marshal(object{"apiVersion": version, "kind": kind, "metadata": object{"name": name, "namespace": ns, "labels": object{"app.kubernetes.io/managed-by": "hypershell-services"}}, "spec": spec})
	if err != nil {
		return err
	}
	r := d.Resource(schema.GroupVersionResource{Group: group, Version: "v1", Resource: resource}).Namespace(ns)
	key := group + "/" + resource + "/" + ns + "/" + name
	live, err := r.Get(ctx, name, meta.GetOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("read %s %s/%s: %w", resource, ns, name, err)
	}
	if err == nil {
		if resource == "networkpolicies" && name == appManagedBy && live.GetLabels()[labelManagedBy] != appManagedBy {
			return errors.New("unexpected supervisor isolation policy owner")
		}
		if live.GetDeletionTimestamp() != nil {
			return fmt.Errorf("waiting for %s %s/%s deletion", resource, ns, name)
		}
		if d.writes.unchanged(key, body, live.GetResourceVersion()) {
			return nil
		}
	}
	applied, err := r.Patch(ctx, name, types.ApplyPatchType, body, meta.PatchOptions{FieldManager: "hypershell-services"})
	if err == nil {
		d.writes.remember(key, body, applied.GetResourceVersion())
	}
	return err
}

func certificate(ctx context.Context, k kubernetes.Interface, d *provisioner, ns, name, dns string) (*core.Secret, error) {
	spec := object{"secretName": name, "issuerRef": object{"kind": "Issuer", "name": "openshell-gateway-ca-issuer"}, "privateKey": object{"algorithm": "ECDSA", "size": 256, "rotationPolicy": "Always"}}
	if dns == "" {
		spec["commonName"] = reader
		spec["subject"] = object{"organizationalUnits": []string{"discovery"}}
		spec["usages"] = []string{"client auth", "digital signature"}
		spec["duration"] = readerCertificateDuration
		spec["renewBefore"] = readerCertificateRenewBefore
	} else {
		spec["dnsNames"] = []string{dns}
		spec["usages"] = []string{"server auth", "digital signature"}
	}
	if name == listener {
		// Running supervisors keep the leaf they loaded at start. Overlap
		// old and new leaves so owners can restart before expiry (OSG-SVCX-26).
		spec["duration"] = listenerCertificateDuration
		spec["renewBefore"] = listenerCertificateRenewBefore
	}
	if err := apply(ctx, d, ns, "cert-manager.io", "certificates", "Certificate", name, spec); err != nil {
		return nil, err
	}
	return k.CoreV1().Secrets(ns).Get(ctx, name, meta.GetOptions{})
}

const workspaceTLSSecret = "openshell-app-tls"

func writeSecret(ctx context.Context, k kubernetes.Interface, ns, name string, data map[string][]byte) error {
	live, err := k.CoreV1().Secrets(ns).Get(ctx, name, meta.GetOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("read managed secret: %w", err)
	}
	if err == nil {
		if name == workspaceTLSSecret && live.Labels[labelManagedBy] != appManagedBy {
			return errors.New("unexpected workspace listener secret owner")
		}
		if live.DeletionTimestamp != nil {
			return fmt.Errorf("waiting for managed secret deletion")
		}
		if live.Labels["app.kubernetes.io/managed-by"] == "hypershell-services" && reflect.DeepEqual(live.Data, data) {
			return nil
		}
	}
	a := &core.Secret{ObjectMeta: meta.ObjectMeta{Name: name, Namespace: ns, Labels: map[string]string{"app.kubernetes.io/managed-by": "hypershell-services"}}, Data: data}
	// An unowned Secret must never acquire the gateway key, including a
	// replacement racing this write. Retry AlreadyExists or Conflict on the
	// next pass and verify ownership from scratch.
	if name == workspaceTLSSecret {
		if apierrors.IsNotFound(err) {
			_, err = k.CoreV1().Secrets(ns).Create(ctx, a, meta.CreateOptions{FieldManager: appManagedBy})
		} else {
			replacement := live.DeepCopy()
			replacement.Data = data
			_, err = k.CoreV1().Secrets(ns).Update(ctx, replacement, meta.UpdateOptions{FieldManager: appManagedBy})
		}
		if err != nil {
			return fmt.Errorf("write workspace listener: %w", err)
		}
		return nil
	}
	raw, err := json.Marshal(a)
	if err != nil {
		return err
	}
	var obj unstructured.Unstructured
	if err = json.Unmarshal(raw, &obj.Object); err != nil {
		return err
	}
	obj.SetAPIVersion("v1")
	obj.SetKind("Secret")
	raw, err = json.Marshal(obj.Object)
	if err != nil {
		return err
	}
	_, err = k.CoreV1().Secrets(ns).Patch(ctx, name, types.ApplyPatchType, raw, meta.PatchOptions{FieldManager: "hypershell-services"})
	return err
}

// The gateway trusts the reader through the CA in the reader Secret and
// never mounts the reader's private key. grants.json is read only by a
// gateway in the grant file form (OSG-SVXT-07), which mounts it; a gateway in
// the discovery certificate form (OSG-SVCX-06) ignores it.
func prepare(ctx context.Context, k kubernetes.Interface, d *provisioner, g Gateway) error {
	ns := g.GatewayNamespace
	secret, err := certificate(ctx, k, d, ns, reader, "")
	if err != nil {
		return err
	}
	crt, _ := pem.Decode(secret.Data["tls.crt"])
	if crt == nil {
		return errors.New("discovery certificate unavailable")
	}
	fingerprint := sha256.Sum256(crt.Bytes)
	grants := fmt.Sprintf(`{"readers":[{"certificate_sha256":"%x","all_workspaces":true}]}`, fingerprint)
	return reconcileReader(ctx, k, ns, secret.Data["ca.crt"], grants)
}

func (c *controller) workspace(ctx context.Context, d *provisioner, g Gateway) error {
	s, err := certificate(ctx, c.kube, d, g.GatewayNamespace, listener, "*."+c.domain)
	if err != nil {
		return err
	}
	return c.provisionWorkspaces(ctx, d, g, s)
}

// A complete namespace list can contain individual failures. Retry those
// without suspending the shared discovery stream or proxy.
type workspaceFailures struct{ error }

// The baseline deny policy and mounted TLS key live with the workspace.
// On disable, remove the route and its allow policy independently. Removing
// isolation here would open the still-running listener. Removing the mounted
// key could prevent a supervisor restart. Namespace deletion reclaims both.
func (c *controller) provisionWorkspaces(ctx context.Context, d *provisioner, g Gateway, s *core.Secret) error {
	if !gatewayNamespace.MatchString(g.GatewayNamespace) {
		return errors.New("invalid gateway namespace")
	}
	if len(s.Data["tls.key"]) == 0 || len(s.Data["tls.crt"]) == 0 {
		return errors.New("listener material unavailable")
	}
	selector := "openshell.ai/managed-by=openshell,openshell.ai/gateway-id=" + strings.TrimPrefix(g.GatewayNamespace, "openshell-") + ",openshell.ai/sandbox-workspace"
	workspaces, err := c.kube.CoreV1().Namespaces().List(ctx, meta.ListOptions{LabelSelector: selector})
	if err != nil {
		return fmt.Errorf("list managed service workspaces: %w", err)
	}
	ready := make(map[string]types.UID)
	var errs []error
	for i := range workspaces.Items {
		ns := &workspaces.Items[i]
		scope, ok := workspaceGateway(g, ns.Labels["openshell.ai/sandbox-workspace"])
		if !ok || !ownsWorkspace(scope, ns) {
			continue
		}
		if err := c.provisionWorkspace(ctx, d, scope, ns, s); err != nil {
			errs = append(errs, fmt.Errorf("prepare service workspace %s: %w", ns.Name, err))
		} else {
			ready[scope.Namespace] = ns.UID
		}
		if ctx.Err() != nil {
			return errors.Join(ctx.Err(), errors.Join(errs...))
		}
	}
	// Publish only successful preparations, bound to namespace incarnation.
	// Reindex immediately so a failed repair also withdraws an existing host.
	c.mu.Lock()
	if !maps.Equal(c.readyWorkspaces[g.Name], ready) {
		if c.readyWorkspaces == nil {
			c.readyWorkspaces = make(map[string]map[string]types.UID)
		}
		c.readyWorkspaces[g.Name] = ready
		c.reindexLocked(time.Now())
	}
	c.mu.Unlock()
	if err := errors.Join(errs...); err != nil {
		return workspaceFailures{err}
	}
	return nil
}

func (c *controller) provisionWorkspace(ctx context.Context, d *provisioner, scope Gateway, ns *core.Namespace, s *core.Secret) error {
	// Kubernetes policies are additive. Establish isolation before exposing
	// the key. Verify namespace identity again after waiting on the API.
	if err := isolateSupervisor(ctx, d, ns.Name); err != nil {
		return err
	}
	live, err := c.kube.CoreV1().Namespaces().Get(ctx, ns.Name, meta.GetOptions{})
	if err != nil {
		return fmt.Errorf("confirm service workspace ownership: %w", err)
	}
	if live.UID != ns.UID || !ownsWorkspace(scope, live) {
		return errors.New("service workspace ownership changed")
	}
	return writeSecret(ctx, c.kube, ns.Name, workspaceTLSSecret, map[string][]byte{"tls.key": s.Data["tls.key"], "tls.crt": s.Data["tls.crt"]})
}

func isolateSupervisor(ctx context.Context, d *provisioner, namespace string) error {
	return apply(ctx, d, namespace, "networking.k8s.io", "networkpolicies", "NetworkPolicy", "hypershell-services", object{
		"podSelector": match("openshell.ai/boundary-role", "supervisor"), "policyTypes": []string{"Ingress"}, "ingress": []object{},
	})
}

func match(k, v string) object { return object{"matchLabels": object{k: v}} }

func readerTLS(ctx context.Context, k kubernetes.Interface, ns string) (tls.Certificate, *x509.CertPool, error) {
	s, err := k.CoreV1().Secrets(ns).Get(ctx, reader, meta.GetOptions{})
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	ca := x509.NewCertPool()
	if !ca.AppendCertsFromPEM(s.Data["ca.crt"]) {
		return tls.Certificate{}, nil, errors.New("missing gateway trust root")
	}
	cert, err := tls.X509KeyPair(s.Data["tls.crt"], s.Data["tls.key"])
	return cert, ca, err
}

func (c *controller) proxy(ctx context.Context, d *provisioner, admin *keycloak.Client, cfg Config, g *Gateway) error {
	ns := g.GatewayNamespace
	host := proxy + "." + ns + ".svc"
	s, err := certificate(ctx, c.kube, d, ns, proxy+"-tls", host)
	if err != nil {
		return err
	}
	ca := x509.NewCertPool()
	if !ca.AppendCertsFromPEM(s.Data["ca.crt"]) {
		return errors.New("missing proxy trust root")
	}
	g.InlineCA = string(s.Data["ca.crt"])
	if err := trackClient(ctx, c.kube, cfg.SystemNamespace, ns); err != nil {
		return err
	}
	key, err := admin.EnsureAppClient(ctx, g.ClientID, g.Name)
	if err != nil {
		return errors.New("could not configure Keycloak client")
	}
	issuerCA, err := os.ReadFile(cfg.IssuerCA)
	if err != nil {
		return err
	}
	cookie := make([]byte, 32)
	rand.Read(cookie)
	existing, err := c.kube.CoreV1().Secrets(ns).Get(ctx, proxy, meta.GetOptions{})
	if err == nil && len(existing.Data["cookie"]) == 32 {
		cookie = existing.Data["cookie"]
	} else if err != nil && !apierrors.IsNotFound(err) {
		return err
	} else {
		cookie = []byte(fmt.Sprintf("%x", cookie[:16]))
	}
	creds := map[string][]byte{"client": []byte(key), "cookie": cookie, "issuer.crt": issuerCA}
	if err = writeSecret(ctx, c.kube, ns, proxy, creds); err != nil {
		return err
	}
	labels := object{"app": proxy}
	if err = apply(ctx, d, ns, "", "services", "Service", proxy, object{"selector": labels, "ports": []object{{"port": 4443, "targetPort": 4443}}}); err != nil {
		return err
	}
	svc, err := c.kube.CoreV1().Services(ns).Get(ctx, proxy, meta.GetOptions{})
	if err != nil {
		return err
	}
	g.AuthIP = svc.Spec.ClusterIP
	g.AuthName = host
	g.AuthPort = 4443
	g.AuthClient = &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: ca, ServerName: host, VerifyConnection: hybridtls.Verify}}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	from := []object{{"namespaceSelector": match("kubernetes.io/metadata.name", cfg.SystemNamespace), "podSelector": match("app", "hypershell-controller")}}
	if cfg.GatewayName != "" {
		// The application Gateway forwards the sign-in and callback paths
		// of each host to the proxy (OSG-SVCX-24).
		from = append(from, object{"namespaceSelector": match("kubernetes.io/metadata.name", cfg.GatewayNamespace), "podSelector": match(labelGatewayName, cfg.GatewayName)})
	}
	if err = apply(ctx, d, ns, "networking.k8s.io", "networkpolicies", "NetworkPolicy", proxy, object{"podSelector": match("app", proxy), "policyTypes": []string{"Ingress"}, "ingress": []object{{"ports": []object{{"port": 4443}}, "from": from}}}); err != nil {
		return err
	}
	issuer := cfg.Issuer
	args := []string{"--provider=oidc", "--oidc-issuer-url=" + issuer, "--client-id=" + g.ClientID, "--provider-ca-file=/config/issuer.crt", "--https-address=:4443", "--http-address=127.0.0.1:4180", "--tls-cert-file=/tls/tls.crt", "--tls-key-file=/tls/tls.key", "--tls-min-version=TLS1.3", "--cookie-name=__Host-hs-" + g.Name, "--cookie-secure=true", "--cookie-httponly=true", "--cookie-samesite=lax", "--cookie-expire=5m", "--cookie-path=/", "--email-domain=*", "--code-challenge-method=S256", "--set-authorization-header", "--scope=openid profile email", "--upstream=static://202", "--reverse-proxy=true", "--trusted-proxy-ip=" + cfg.PodCIDR, "--request-logging=false", "--auth-logging=false", "--standard-logging=false"}
	env := func(n, v string) object {
		return object{"name": n, "valueFrom": object{"secretKeyRef": object{"name": proxy, "key": v}}}
	}
	container := object{"name": "oauth2-proxy", "image": cfg.ProxyImage, "args": args, "env": []object{env("OAUTH2_PROXY_CLIENT_SECRET", "client"), env("OAUTH2_PROXY_COOKIE_SECRET", "cookie")}, "volumeMounts": []object{{"name": "tls", "mountPath": "/tls", "readOnly": true}, {"name": "config", "mountPath": "/config", "readOnly": true}}, "securityContext": object{"runAsNonRoot": true, "allowPrivilegeEscalation": false, "readOnlyRootFilesystem": true, "capabilities": object{"drop": []string{"ALL"}}, "seccompProfile": object{"type": "RuntimeDefault"}}, "readinessProbe": object{"tcpSocket": object{"port": 4443}, "periodSeconds": 2}, "resources": object{"requests": object{"cpu": "10m", "memory": "32Mi"}, "limits": object{"cpu": "200m", "memory": "128Mi"}}}
	pod := object{"automountServiceAccountToken": false, "containers": []object{container}, "volumes": []object{{"name": "tls", "secret": object{"secretName": proxy + "-tls"}}, {"name": "config", "secret": object{"secretName": proxy, "items": []object{{"key": "issuer.crt", "path": "issuer.crt"}}}}}}
	if cfg.IssuerIP != "" {
		u, _ := url.Parse(issuer)
		pod["hostAliases"] = []object{{"ip": cfg.IssuerIP, "hostnames": []string{u.Hostname()}}}
	}
	digest := sha256.Sum256(append(append([]byte(key), cookie...), s.Data["tls.crt"]...))
	return apply(ctx, d, ns, "apps", "deployments", "Deployment", proxy, object{"replicas": 1, "selector": match("app", proxy), "template": object{"metadata": object{"labels": labels, "annotations": object{"hypershell.io/config": fmt.Sprintf("%x", digest)}}, "spec": pod}})
}

// The certificate is the first object created, before contacting Keycloak.
// Stop issuance before deleting the generated key or cert-manager can race
// cleanup. On restart, also check for an orphaned TLS Secret.
func removeProxy(ctx context.Context, d dynamic.Interface, admin *keycloak.Client, g Gateway, stillIdle func() bool) error {
	resource := func(group, name string) dynamic.ResourceInterface {
		return d.Resource(schema.GroupVersionResource{Group: group, Version: "v1", Resource: name}).Namespace(g.GatewayNamespace)
	}
	certs := resource("cert-manager.io", "certificates")
	cert, err := certs.Get(ctx, proxy+"-tls", meta.GetOptions{})
	type target struct {
		r    dynamic.ResourceInterface
		name string
	}
	var targets []target
	if err == nil {
		if cert.GetLabels()["app.kubernetes.io/managed-by"] != "hypershell-services" {
			return errors.New("unexpected proxy certificate owner")
		}
		// A fresh snapshot can arrive while the certificate is read.
		if !stillIdle() {
			return nil
		}
		if err = admin.DeleteAppClient(ctx, g.ClientID, g.Name); err != nil {
			return err
		}
		targets = []target{
			{resource("apps", "deployments"), proxy},
			{resource("", "services"), proxy},
			{resource("networking.k8s.io", "networkpolicies"), proxy},
			{resource("", "secrets"), proxy},
			{certs, proxy + "-tls"},
		}
	} else if !apierrors.IsNotFound(err) {
		return err
	}
	targets = append(targets, target{resource("", "secrets"), proxy + "-tls"})
	for _, item := range targets {
		o, err := item.r.Get(ctx, item.name, meta.GetOptions{})
		if apierrors.IsNotFound(err) {
			continue
		}
		if err != nil {
			return err
		}
		certificate := item.name == proxy+"-tls" && o.GetAnnotations()["cert-manager.io/certificate-name"] == item.name
		if o.GetLabels()["app.kubernetes.io/managed-by"] != "hypershell-services" && !certificate {
			return errors.New("unexpected proxy resource owner")
		}
		if !stillIdle() {
			return nil
		}
		uid := o.GetUID()
		if err = item.r.Delete(ctx, item.name, meta.DeleteOptions{Preconditions: &meta.Preconditions{UID: &uid}}); err != nil && !apierrors.IsNotFound(err) {
			return err
		}
	}
	return nil
}

// revokeReader revokes the discovery reader (OSG-SVCX-06). It deletes the
// reader Certificate first, so cert-manager stops renewing it and cannot
// reissue the key, and then the Secret with the reader's private key and
// certificate. A copy of the deleted certificate expires within its lifetime.
// For a gateway in the grant file form (OSG-SVXT-07) it also replaces the
// fingerprint grant with an empty list, which OpenShell rereads without a
// restart. The reader Secret keeps the CA the gateway trusts and the mounted
// file: deleting it could prevent an otherwise healthy gateway from starting
// when the configuration-only Helm proof is unavailable.
func revokeReader(ctx context.Context, k kubernetes.Interface, d dynamic.Interface, namespace string) error {
	certs := d.Resource(schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}).Namespace(namespace)
	cert, err := certs.Get(ctx, reader, meta.GetOptions{})
	switch {
	case err == nil:
		if cert.GetLabels()["app.kubernetes.io/managed-by"] != "hypershell-services" {
			return errors.New("unexpected discovery certificate owner")
		}
		uid := cert.GetUID()
		if err := certs.Delete(ctx, reader, meta.DeleteOptions{Preconditions: &meta.Preconditions{UID: &uid}}); err != nil && !apierrors.IsNotFound(err) {
			return fmt.Errorf("delete discovery certificate: %w", err)
		}
	case !apierrors.IsNotFound(err):
		return fmt.Errorf("read discovery certificate: %w", err)
	}
	secrets := k.CoreV1().Secrets(namespace)
	key, err := secrets.Get(ctx, reader, meta.GetOptions{})
	switch {
	case err == nil:
		issued := key.Annotations["cert-manager.io/certificate-name"] == reader
		if key.Labels["app.kubernetes.io/managed-by"] != "hypershell-services" && !issued {
			return errors.New("unexpected discovery key owner")
		}
		uid := key.UID
		if err := secrets.Delete(ctx, reader, meta.DeleteOptions{Preconditions: &meta.Preconditions{UID: &uid}}); err != nil && !apierrors.IsNotFound(err) {
			return fmt.Errorf("delete discovery key: %w", err)
		}
	case !apierrors.IsNotFound(err):
		return fmt.Errorf("read discovery key: %w", err)
	}
	return reconcileReader(ctx, k, namespace, nil, "")
}

// Use the same conditional merge for grants and revocations. Switching from
// merge back to server-side apply conflicts with the prior revocation owner.
// An empty desired grant revokes access without removing the mounted file.
func reconcileReader(ctx context.Context, k kubernetes.Interface, namespace string, ca []byte, desired string) error {
	const name = "hypershell-service-reader"
	const manager = "hypershell-services"
	data := map[string][]byte{"grants.json": []byte(desired)}
	if desired == "" {
		data["grants.json"] = []byte(`{"readers":[]}`)
	} else {
		if len(ca) == 0 {
			return errors.New("missing reader CA")
		}
		data["ca.crt"] = ca
	}
	secrets := k.CoreV1().Secrets(namespace)
	grant, err := secrets.Get(ctx, name, meta.GetOptions{})
	if apierrors.IsNotFound(err) {
		if desired == "" {
			return nil
		}
		_, err = secrets.Create(ctx, &core.Secret{ObjectMeta: meta.ObjectMeta{Name: name, Namespace: namespace, Labels: map[string]string{"app.kubernetes.io/managed-by": manager}}, Data: data}, meta.CreateOptions{})
		return err
	}
	if err != nil {
		return err
	}
	if grant.Labels["app.kubernetes.io/managed-by"] != manager {
		return errors.New("unexpected reader grant owner")
	}
	if bytes.Equal(grant.Data["grants.json"], data["grants.json"]) && (desired == "" || bytes.Equal(grant.Data["ca.crt"], ca)) {
		return nil
	}
	patch, err := json.Marshal(object{"metadata": object{"resourceVersion": grant.ResourceVersion}, "data": data})
	if err != nil {
		return err
	}
	_, err = secrets.Patch(ctx, grant.Name, types.MergePatchType, patch, meta.PatchOptions{FieldManager: manager})
	return err
}
