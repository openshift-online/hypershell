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

// KubernetesAPI is the broker's Kubernetes adapter: the TokenRequest API
// (PLAT-PSA-25) and the namespace self-check (PLAT-CITR-25).
type KubernetesAPI interface {
	ServiceAccountTokens
	RulesReviewer
}

// tokenRequestClient is the KubernetesAPI adapter. It calls the Kubernetes
// TokenRequest and SelfSubjectRulesReview APIs with the API server's own
// in-cluster credentials; it makes no other Kubernetes request
// (PLAT-CITR-19).
type tokenRequestClient struct {
	baseURL   string
	tokenFile string
	client    *http.Client
}

// NewInClusterTokenRequestClient builds the TokenRequest client from the
// in-cluster environment.
func NewInClusterTokenRequestClient() (KubernetesAPI, error) {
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

type rulesReview struct {
	APIVersion string          `json:"apiVersion"`
	Kind       string          `json:"kind"`
	Spec       rulesReviewSpec `json:"spec"`
}

type rulesReviewSpec struct {
	Namespace string `json:"namespace"`
}

// RulesReview sends a SelfSubjectRulesReview for namespace (PLAT-CITR-25).
// A 403 answer is ErrRulesReviewForbidden.
func (c *tokenRequestClient) RulesReview(ctx context.Context, namespace string) ([]ResourceRule, bool, error) {
	credential, err := os.ReadFile(c.tokenFile)
	if err != nil {
		return nil, false, fmt.Errorf("reading the API server service-account token: %w", err)
	}
	body, err := json.Marshal(rulesReview{
		APIVersion: "authorization.k8s.io/v1",
		Kind:       "SelfSubjectRulesReview",
		Spec:       rulesReviewSpec{Namespace: namespace},
	})
	if err != nil {
		return nil, false, fmt.Errorf("encoding SelfSubjectRulesReview: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/apis/authorization.k8s.io/v1/selfsubjectrulesreviews", bytes.NewReader(body))
	if err != nil {
		return nil, false, fmt.Errorf("building SelfSubjectRulesReview: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(credential)))
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, false, fmt.Errorf("SelfSubjectRulesReview failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, false, fmt.Errorf("reading SelfSubjectRulesReview response: %w", err)
	}
	if resp.StatusCode == http.StatusForbidden {
		return nil, false, ErrRulesReviewForbidden
	}
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("SelfSubjectRulesReview for %s answered %d", namespace, resp.StatusCode)
	}
	var parsed struct {
		Status struct {
			ResourceRules []ResourceRule `json:"resourceRules"`
			Incomplete    bool           `json:"incomplete"`
		} `json:"status"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, false, fmt.Errorf("decoding SelfSubjectRulesReview response: %w", err)
	}
	return parsed.Status.ResourceRules, parsed.Status.Incomplete, nil
}
