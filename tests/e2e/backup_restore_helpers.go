package e2e

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	authenticationv1 "k8s.io/api/authentication/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
)

// Helpers for the gateway backup and restore step (P2.14, GTW-BKP-18). They
// reach the backup store, the gateway-provider Vault and the gateway database
// server of the environment the way an operator would, through the shared
// Kubernetes clients (port-forward and pod exec), never through kubectl.

// Controller settings and Secrets the backup step reads (GTW-BKP-04). They
// mirror the control-plane names, duplicated because that package is internal.
const (
	envBackupStoreBucket     = "HYPERSHELL_BACKUP_STORE_BUCKET"
	envBackupStoreEndpoint   = "HYPERSHELL_BACKUP_STORE_ENDPOINT"
	envBackupStoreRegion     = "HYPERSHELL_BACKUP_STORE_REGION"
	backupStoreSecretName    = "hypershell-backup-store"
	gatewayDBAdminSecretName = "hypershell-gateway-database-admin"
	gatewayJWTKeysSecretName = "openshell-gateway-jwt-keys"
)

// The per-cluster gateway-provider Vault (scripts/cluster/vault.sh): Service
// openshell-gateway-vault in openshell-vault, TLS serving CA in Secret
// openshell-gateway-vault-tls, the gateway role openshell-gateway bound to the
// gateway's own ServiceAccount openshell-gateway.
const (
	gatewayVaultService        = "openshell-gateway-vault"
	gatewayVaultPort           = 8200
	gatewayVaultTLSSecret      = "openshell-gateway-vault-tls"
	gatewayVaultRole           = "openshell-gateway"
	gatewayVaultServiceAccount = "openshell-gateway"
	providerCredentialsPrefix  = "openshell/provider-credentials/"
)

// controllerEnv returns the controller container's literal environment.
func (s *E2ESuite) controllerEnv(ctx context.Context) (map[string]string, error) {
	ns := s.driver.PlatformNamespace()
	dep, err := s.clients.Kube.AppsV1().Deployments(ns).Get(ctx, controllerDeploymentName, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("get controller Deployment %s/%s: %w", ns, controllerDeploymentName, err)
	}
	env := map[string]string{}
	for _, c := range dep.Spec.Template.Spec.Containers {
		if c.Name != controllerContainerName {
			continue
		}
		for _, e := range c.Env {
			if e.ValueFrom == nil {
				env[e.Name] = e.Value
			}
		}
	}
	return env, nil
}

// serviceRef is an in-cluster Service named by a URL host
// (<service>.<namespace>.svc[.cluster.local]) and port.
type serviceRef struct {
	Namespace string
	Name      string
	Port      int32
}

// parseServiceURL resolves an in-cluster service URL into its Service and port.
func parseServiceURL(raw string) (serviceRef, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return serviceRef{}, fmt.Errorf("%q is not a URL", raw)
	}
	parts := strings.Split(u.Hostname(), ".")
	if len(parts) < 3 || parts[2] != "svc" {
		return serviceRef{}, fmt.Errorf("%q is not an in-cluster service URL", raw)
	}
	port := 443
	if u.Scheme == "http" {
		port = 80
	}
	if p := u.Port(); p != "" {
		if port, err = strconv.Atoi(p); err != nil {
			return serviceRef{}, fmt.Errorf("%q has an invalid port", raw)
		}
	}
	return serviceRef{Namespace: parts[1], Name: parts[0], Port: int32(port)}, nil
}

// servicePod returns a running, ready pod behind a Service and the container
// port its service port targets.
func (s *E2ESuite) servicePod(ctx context.Context, ref serviceRef) (*corev1.Pod, int, error) {
	svc, err := s.clients.Kube.CoreV1().Services(ref.Namespace).Get(ctx, ref.Name, metav1.GetOptions{})
	if err != nil {
		return nil, 0, fmt.Errorf("get Service %s/%s: %w", ref.Namespace, ref.Name, err)
	}
	target := 0
	for _, sp := range svc.Spec.Ports {
		if sp.Port != ref.Port {
			continue
		}
		target = sp.TargetPort.IntValue()
		if target == 0 && sp.TargetPort.StrVal == "" {
			target = int(sp.Port)
		}
	}
	if target == 0 {
		return nil, 0, fmt.Errorf("service %s/%s has no numeric target for port %d", ref.Namespace, ref.Name, ref.Port)
	}
	if len(svc.Spec.Selector) == 0 {
		return nil, 0, fmt.Errorf("service %s/%s has no selector", ref.Namespace, ref.Name)
	}
	pods, err := s.clients.Kube.CoreV1().Pods(ref.Namespace).List(ctx, metav1.ListOptions{
		LabelSelector: labels.SelectorFromSet(svc.Spec.Selector).String(),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list pods of Service %s/%s: %w", ref.Namespace, ref.Name, err)
	}
	for i := range pods.Items {
		p := &pods.Items[i]
		if p.Status.Phase != corev1.PodRunning || p.DeletionTimestamp != nil {
			continue
		}
		for _, c := range p.Status.Conditions {
			if c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue {
				return p, target, nil
			}
		}
	}
	return nil, 0, fmt.Errorf("service %s/%s has no ready pod", ref.Namespace, ref.Name)
}

// portForwardService opens a loopback port-forward to a ready pod behind a
// Service port and returns the local address and its close function.
func (s *E2ESuite) portForwardService(ctx context.Context, ref serviceRef) (string, func(), error) {
	pod, target, err := s.servicePod(ctx, ref)
	if err != nil {
		return "", nil, err
	}
	return s.clients.PortForwardPod(ctx, ref.Namespace, pod.Name, target)
}

// --- Backup store (S3-compatible, SigV4) ---

// backupStoreClient reads and writes objects of the controller's backup store
// with the controller's own HMAC credentials, over a port-forward to the
// in-cluster store. The suite uses it only to alter one stored object, the way
// an attacker or a storage fault would (GTW-BKP-10.01).
type backupStoreClient struct {
	baseURL   string // http://127.0.0.1:<port>
	bucket    string
	region    string
	accessKey string
	secretKey string
	http      *http.Client
	now       func() time.Time
}

// openBackupStore resolves the controller's backup store and opens a client
// for it. The returned close function stops the port-forward.
func (s *E2ESuite) openBackupStore(ctx context.Context) (*backupStoreClient, func(), error) {
	env, err := s.controllerEnv(ctx)
	if err != nil {
		return nil, nil, err
	}
	bucket, endpoint, region := env[envBackupStoreBucket], env[envBackupStoreEndpoint], env[envBackupStoreRegion]
	if bucket == "" || endpoint == "" || region == "" {
		return nil, nil, fmt.Errorf("controller has no backup store settings (%s=%q %s=%q %s=%q)",
			envBackupStoreBucket, bucket, envBackupStoreEndpoint, endpoint, envBackupStoreRegion, region)
	}
	ref, err := parseServiceURL(endpoint)
	if err != nil {
		return nil, nil, fmt.Errorf("backup store endpoint: %w", err)
	}
	secret, err := s.clients.Kube.CoreV1().Secrets(s.driver.PlatformNamespace()).Get(ctx, backupStoreSecretName, metav1.GetOptions{})
	if err != nil {
		return nil, nil, fmt.Errorf("read Secret %s: %w", backupStoreSecretName, err)
	}
	address, closeForward, err := s.portForwardService(ctx, ref)
	if err != nil {
		return nil, nil, fmt.Errorf("port-forward to the backup store: %w", err)
	}
	return &backupStoreClient{
		baseURL:   "http://" + address,
		bucket:    bucket,
		region:    region,
		accessKey: strings.TrimSpace(string(secret.Data["access_key_id"])),
		secretKey: strings.TrimSpace(string(secret.Data["secret_access_key"])),
		http:      &http.Client{Timeout: 60 * time.Second},
		now:       time.Now,
	}, closeForward, nil
}

// s3EscapePath escapes an object path the way SigV4 canonicalizes it: every
// byte except unreserved characters and the path separator is percent-encoded.
func s3EscapePath(p string) string {
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		c := p[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9',
			c == '-', c == '_', c == '.', c == '~', c == '/':
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

// sigV4Authorization returns the Authorization header of an S3 request signed
// with AWS Signature Version 4 over the host, x-amz-content-sha256 and
// x-amz-date headers.
func sigV4Authorization(method, escapedPath, host, payloadHash, region, accessKey, secretKey string, t time.Time) (amzDate, authorization string) {
	amzDate = t.UTC().Format("20060102T150405Z")
	day := amzDate[:8]
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonical := strings.Join([]string{
		method,
		escapedPath,
		"",
		"host:" + host,
		"x-amz-content-sha256:" + payloadHash,
		"x-amz-date:" + amzDate,
		"",
		signedHeaders,
		payloadHash,
	}, "\n")
	scope := day + "/" + region + "/s3/aws4_request"
	sum := sha256.Sum256([]byte(canonical))
	toSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + hex.EncodeToString(sum[:])
	key := hmacSHA256([]byte("AWS4"+secretKey), day)
	key = hmacSHA256(key, region)
	key = hmacSHA256(key, "s3")
	key = hmacSHA256(key, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(key, toSign))
	authorization = "AWS4-HMAC-SHA256 Credential=" + accessKey + "/" + scope +
		", SignedHeaders=" + signedHeaders + ", Signature=" + signature
	return amzDate, authorization
}

func (c *backupStoreClient) do(ctx context.Context, method, key string, body []byte) ([]byte, error) {
	escaped := "/" + s3EscapePath(c.bucket) + "/" + s3EscapePath(key)
	sum := sha256.Sum256(body)
	payloadHash := hex.EncodeToString(sum[:])
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return nil, err
	}
	amzDate, authorization := sigV4Authorization(method, escaped, u.Host, payloadHash, c.region, c.accessKey, c.secretKey, c.now())
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+escaped, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.ContentLength = int64(len(body))
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	req.Header.Set("Authorization", authorization)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", method, key, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<30))
	if err != nil {
		return nil, fmt.Errorf("%s %s: read body: %w", method, key, err)
	}
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("%s %s: HTTP %d", method, key, resp.StatusCode)
	}
	return data, nil
}

func (c *backupStoreClient) Get(ctx context.Context, key string) ([]byte, error) {
	return c.do(ctx, http.MethodGet, key, nil)
}

func (c *backupStoreClient) Put(ctx context.Context, key string, data []byte) error {
	_, err := c.do(ctx, http.MethodPut, key, data)
	return err
}

// corruptCiphertext returns a copy of data with one byte in the middle
// flipped: same size, different sha256, so only the checksum check catches it.
func corruptCiphertext(data []byte) []byte {
	out := append([]byte(nil), data...)
	if len(out) > 0 {
		out[len(out)/2] ^= 0xff
	}
	return out
}

// --- Gateway-provider Vault, as the gateway's own ServiceAccount ---

// gatewayVaultClient writes and reads provider-credential entries in one
// gateway's Vault mount openshell-gw/<namespace>, logged in through the
// gateway role with a token of the gateway's own ServiceAccount: exactly the
// access the gateway itself has, and no more.
type gatewayVaultClient struct {
	baseURL string
	mount   string
	token   string
	http    *http.Client
}

// openGatewayVault logs in to the gateway-provider Vault as the gateway
// ServiceAccount of namespace ns.
func (s *E2ESuite) openGatewayVault(ctx context.Context, ns string) (*gatewayVaultClient, func(), error) {
	vaultNS := vaultCASharedNamespace
	tlsSecret, err := s.clients.Kube.CoreV1().Secrets(vaultNS).Get(ctx, gatewayVaultTLSSecret, metav1.GetOptions{})
	if err != nil {
		return nil, nil, fmt.Errorf("read Vault serving CA %s/%s: %w", vaultNS, gatewayVaultTLSSecret, err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(tlsSecret.Data[vaultCAKey]) {
		return nil, nil, fmt.Errorf("vault serving CA %s/%s holds no certificate", vaultNS, gatewayVaultTLSSecret)
	}
	exp := int64(600)
	tok, err := s.clients.Kube.CoreV1().ServiceAccounts(ns).CreateToken(ctx, gatewayVaultServiceAccount, &authenticationv1.TokenRequest{
		Spec: authenticationv1.TokenRequestSpec{Audiences: []string{"vault"}, ExpirationSeconds: &exp},
	}, metav1.CreateOptions{})
	if err != nil {
		return nil, nil, fmt.Errorf("mint a vault-audience token for %s/%s: %w", ns, gatewayVaultServiceAccount, err)
	}
	address, closeForward, err := s.portForwardService(ctx, serviceRef{Namespace: vaultNS, Name: gatewayVaultService, Port: gatewayVaultPort})
	if err != nil {
		return nil, nil, fmt.Errorf("port-forward to Vault: %w", err)
	}
	client := &gatewayVaultClient{
		baseURL: "https://" + address,
		mount:   "openshell-gw/" + ns,
		http: &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{
			RootCAs:    pool,
			ServerName: gatewayVaultService + "." + vaultNS + ".svc",
			MinVersion: tls.VersionTLS12,
		}}},
	}
	var login struct {
		Auth struct {
			ClientToken string `json:"client_token"`
		} `json:"auth"`
	}
	if err := client.call(ctx, http.MethodPost, "/v1/auth/kubernetes/login",
		map[string]string{"role": gatewayVaultRole, "jwt": tok.Status.Token}, &login); err != nil {
		closeForward()
		return nil, nil, fmt.Errorf("vault login as %s/%s: %w", ns, gatewayVaultServiceAccount, err)
	}
	if login.Auth.ClientToken == "" {
		closeForward()
		return nil, nil, errors.New("vault login returned no client token")
	}
	client.token = login.Auth.ClientToken
	return client, closeForward, nil
}

func (c *gatewayVaultClient) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return err
	}
	if c.token != "" {
		req.Header.Set("X-Vault-Token", c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		// Vault error bodies name the failure, never a secret value.
		return fmt.Errorf("%s %s: HTTP %d", method, path, resp.StatusCode)
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// WriteProviderSecret writes one KV v2 entry under provider-credentials/.
func (c *gatewayVaultClient) WriteProviderSecret(ctx context.Context, name string, data map[string]string) error {
	return c.call(ctx, http.MethodPost, "/v1/"+c.mount+"/data/"+providerCredentialsPrefix+name,
		map[string]any{"data": data}, nil)
}

// ReadProviderSecret reads the latest version of one entry.
func (c *gatewayVaultClient) ReadProviderSecret(ctx context.Context, name string) (map[string]string, error) {
	var out struct {
		Data struct {
			Data map[string]string `json:"data"`
		} `json:"data"`
	}
	if err := c.call(ctx, http.MethodGet, "/v1/"+c.mount+"/data/"+providerCredentialsPrefix+name, nil, &out); err != nil {
		return nil, err
	}
	return out.Data.Data, nil
}

// --- Gateway database, on the environment's gateway database server ---

// gatewayDatabase runs psql inside the pod of the gateway database server the
// controller uses (its hypershell-gateway-database-admin Secret names the
// host), so the step can put data into gw_<gatewayID> and read it back. It
// works where that server is an in-cluster stand-in (Kind, OpenShift dev).
type gatewayDatabase struct {
	s         *E2ESuite
	namespace string
	pod       string
	container string
	user      string
}

func (s *E2ESuite) openGatewayDatabaseServer(ctx context.Context) (*gatewayDatabase, error) {
	secret, err := s.clients.Kube.CoreV1().Secrets(s.driver.PlatformNamespace()).Get(ctx, gatewayDBAdminSecretName, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("read Secret %s: %w", gatewayDBAdminSecretName, err)
	}
	host := strings.TrimSpace(string(secret.Data["host"]))
	port := strings.TrimSpace(string(secret.Data["port"]))
	if port == "" {
		port = "5432"
	}
	ref, err := parseServiceURL("tcp://" + host + ":" + port)
	if err != nil {
		return nil, fmt.Errorf("gateway database host %q is not an in-cluster stand-in: %w", host, err)
	}
	pod, _, err := s.servicePod(ctx, ref)
	if err != nil {
		return nil, err
	}
	return &gatewayDatabase{
		s: s, namespace: pod.Namespace, pod: pod.Name, container: pod.Spec.Containers[0].Name,
		user: strings.TrimSpace(string(secret.Data["user"])),
	}, nil
}

// gatewayDatabaseName mirrors the control plane's gw_<lowercase gateway ID>,
// which is also the gateway's login role.
func gatewayDatabaseName(gatewayID string) string {
	return "gw_" + strings.ToLower(gatewayID)
}

// Query runs sql against database db through the server's local socket and
// returns the unaligned, tuples-only output.
func (d *gatewayDatabase) Query(ctx context.Context, db, sql string) (string, error) {
	stdout, stderr, err := d.s.clients.ExecPod(ctx, d.namespace, d.pod, d.container,
		[]string{"psql", "-U", d.user, "-d", db, "-v", "ON_ERROR_STOP=1", "-X", "-q", "-t", "-A", "-F", "|", "-c", sql})
	if err != nil {
		return stdout, fmt.Errorf("psql on %s: %w: %s", db, err, strings.TrimSpace(stderr))
	}
	return strings.TrimSpace(stdout), nil
}

// sortedLines splits psql output into sorted, non-empty lines.
func sortedLines(out string) []string {
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	sort.Strings(lines)
	return lines
}
