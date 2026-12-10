package ciBroker

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	inClusterTokenFile = "/var/run/secrets/kubernetes.io/serviceaccount/token"
	inClusterCAFile    = "/var/run/secrets/kubernetes.io/serviceaccount/ca.crt"
)

// tokenRequestClient is the ServiceAccountTokens adapter. It calls the
// Kubernetes TokenRequest API with the API server's own in-cluster
// credentials; it makes no other Kubernetes request (PLAT-CITR-19).
type tokenRequestClient struct {
	baseURL   string
	tokenFile string
	client    *http.Client
}

// NewInClusterTokenRequestClient builds the TokenRequest client from the
// in-cluster environment.
func NewInClusterTokenRequestClient() (ServiceAccountTokens, error) {
	host, port := os.Getenv("KUBERNETES_SERVICE_HOST"), os.Getenv("KUBERNETES_SERVICE_PORT")
	if host == "" || port == "" {
		return nil, errors.New("KUBERNETES_SERVICE_HOST and KUBERNETES_SERVICE_PORT are not set; the API server is not running in a cluster")
	}
	ca, err := os.ReadFile(inClusterCAFile)
	if err != nil {
		return nil, fmt.Errorf("reading the in-cluster CA: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		return nil, errors.New("the in-cluster CA file has no certificate")
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}
	return &tokenRequestClient{
		baseURL:   "https://" + net.JoinHostPort(host, port),
		tokenFile: inClusterTokenFile,
		client:    &http.Client{Timeout: 10 * time.Second, Transport: transport},
	}, nil
}

type tokenRequest struct {
	APIVersion string           `json:"apiVersion"`
	Kind       string           `json:"kind"`
	Spec       tokenRequestSpec `json:"spec"`
}

type tokenRequestSpec struct {
	Audiences         []string `json:"audiences"`
	ExpirationSeconds int64    `json:"expirationSeconds"`
}

func (c *tokenRequestClient) CreateToken(ctx context.Context, namespace, name string, audiences []string, expirationSeconds int64) (string, error) {
	credential, err := os.ReadFile(c.tokenFile)
	if err != nil {
		return "", fmt.Errorf("reading the API server service-account token: %w", err)
	}
	body, err := json.Marshal(tokenRequest{
		APIVersion: "authentication.k8s.io/v1",
		Kind:       "TokenRequest",
		Spec:       tokenRequestSpec{Audiences: audiences, ExpirationSeconds: expirationSeconds},
	})
	if err != nil {
		return "", fmt.Errorf("encoding TokenRequest: %w", err)
	}
	endpoint := fmt.Sprintf("%s/api/v1/namespaces/%s/serviceaccounts/%s/token",
		c.baseURL, url.PathEscape(namespace), url.PathEscape(name))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("building TokenRequest: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(credential)))
	resp, err := c.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("TokenRequest failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("reading TokenRequest response: %w", err)
	}
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("TokenRequest for %s/%s answered %d", namespace, name, resp.StatusCode)
	}
	var parsed struct {
		Status struct {
			Token string `json:"token"`
		} `json:"status"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil || parsed.Status.Token == "" {
		return "", fmt.Errorf("TokenRequest for %s/%s returned no token", namespace, name)
	}
	return parsed.Status.Token, nil
}
