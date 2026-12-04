package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	maxObjectSize    = 1 << 30
	maxErrorBodySize = 1 << 20
)

// S3Store is the S3-compatible backup store adapter (GTW-BKP-04). It uses
// path-style addressing and re-reads the mounted HMAC credentials on every
// call, so a rotated credential is used without a restart.
type S3Store struct {
	endpoint       *url.URL
	region         string
	bucket         string
	credentialsDir string
	client         *http.Client
	now            func() time.Time
}

// NewS3Store returns a store for bucket at endpoint.
func NewS3Store(endpoint, region, bucket, credentialsDir string, httpClient *http.Client) (*S3Store, error) {
	u, err := url.Parse(strings.TrimRight(endpoint, "/"))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("backup store endpoint must be an absolute http or https URL")
	}
	if region == "" || bucket == "" {
		return nil, errors.New("backup store region and bucket are required")
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 60 * time.Second}
	}
	return &S3Store{endpoint: u, region: region, bucket: bucket, credentialsDir: credentialsDir, client: httpClient, now: time.Now}, nil
}

var _ ObjectStore = (*S3Store)(nil)

func (s *S3Store) credentials() (s3Credentials, error) {
	read := func(name string) (string, error) {
		raw, err := os.ReadFile(filepath.Join(s.credentialsDir, name))
		if err != nil {
			return "", fmt.Errorf("read backup store credential %s", name)
		}
		v := strings.TrimSpace(string(raw))
		if v == "" {
			return "", fmt.Errorf("backup store credential %s is empty", name)
		}
		return v, nil
	}
	id, err := read(StoreAccessKeyIDFile)
	if err != nil {
		return s3Credentials{}, err
	}
	secret, err := read(StoreSecretAccessKeyFile)
	if err != nil {
		return s3Credentials{}, err
	}
	return s3Credentials{accessKeyID: id, secretAccessKey: secret}, nil
}

// objectPath returns the escaped path of key (or of the bucket when key is
// empty), including any endpoint path prefix.
func (s *S3Store) objectPath(key string) string {
	p := strings.TrimRight(s.endpoint.EscapedPath(), "/") + "/" + awsEscape(s.bucket, false)
	if key != "" {
		p += "/" + awsEscape(key, true)
	}
	return p
}

func (s *S3Store) do(ctx context.Context, method, key string, query url.Values, body []byte) (*http.Response, error) {
	creds, err := s.credentials()
	if err != nil {
		return nil, err
	}
	escapedPath := s.objectPath(key)
	payloadHash := emptyPayloadHash
	if body != nil {
		sum := sha256.Sum256(body)
		payloadHash = hex.EncodeToString(sum[:])
	}
	t := s.now().UTC()
	headers := map[string]string{
		"host":                 s.endpoint.Host,
		"x-amz-date":           t.Format(sigV4TimeFormat),
		"x-amz-content-sha256": payloadHash,
	}
	u := *s.endpoint
	u.Path, _ = url.PathUnescape(escapedPath)
	u.RawPath = escapedPath
	u.RawQuery = canonicalQuery(query)
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), rdr)
	if err != nil {
		return nil, fmt.Errorf("build backup store request")
	}
	if body != nil {
		req.ContentLength = int64(len(body))
	}
	req.Header.Set("X-Amz-Date", headers["x-amz-date"])
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	req.Header.Set("Authorization", authorizationHeader(creds, t, s.region, method, escapedPath, query, headers, payloadHash))
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("backup store %s request failed: %w", method, scrubURLError(err))
	}
	return resp, nil
}

// scrubURLError drops the URL from a transport error.
func scrubURLError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

func statusErr(op, key string, resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodySize))
	var e struct {
		Code string `xml:"Code"`
	}
	_ = xml.Unmarshal(body, &e)
	if e.Code != "" {
		return fmt.Errorf("backup store %s %s: status %d (%s)", op, key, resp.StatusCode, e.Code)
	}
	return fmt.Errorf("backup store %s %s: status %d", op, key, resp.StatusCode)
}

// Put writes data at key.
func (s *S3Store) Put(ctx context.Context, key string, data []byte) error {
	if data == nil {
		data = []byte{}
	}
	resp, err := s.do(ctx, http.MethodPut, key, nil, data)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return statusErr("put", key, resp)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxErrorBodySize))
	return nil
}

// Get returns the object at key.
func (s *S3Store) Get(ctx context.Context, key string) ([]byte, error) {
	resp, err := s.do(ctx, http.MethodGet, key, nil, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxErrorBodySize))
		return nil, fmt.Errorf("get %s: %w", key, ErrObjectNotFound)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, statusErr("get", key, resp)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxObjectSize+1))
	if err != nil {
		return nil, fmt.Errorf("read backup object %s: %w", key, err)
	}
	if len(data) > maxObjectSize {
		return nil, fmt.Errorf("backup object %s exceeds %d bytes", key, maxObjectSize)
	}
	return data, nil
}

// Head returns the size of the object at key.
func (s *S3Store) Head(ctx context.Context, key string) (ObjectInfo, error) {
	resp, err := s.do(ctx, http.MethodHead, key, nil, nil)
	if err != nil {
		return ObjectInfo{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return ObjectInfo{}, fmt.Errorf("head %s: %w", key, ErrObjectNotFound)
	}
	if resp.StatusCode != http.StatusOK {
		return ObjectInfo{}, fmt.Errorf("backup store head %s: status %d", key, resp.StatusCode)
	}
	return ObjectInfo{Size: resp.ContentLength}, nil
}

// Delete removes the object at key; an absent object is not an error.
func (s *S3Store) Delete(ctx context.Context, key string) error {
	resp, err := s.do(ctx, http.MethodDelete, key, nil, nil)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK, http.StatusNoContent, http.StatusNotFound:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxErrorBodySize))
		return nil
	default:
		return statusErr("delete", key, resp)
	}
}

type listBucketResult struct {
	Contents []struct {
		Key string `xml:"Key"`
	} `xml:"Contents"`
	IsTruncated           bool   `xml:"IsTruncated"`
	NextContinuationToken string `xml:"NextContinuationToken"`
}

// List returns every key under prefix.
func (s *S3Store) List(ctx context.Context, prefix string) ([]string, error) {
	var keys []string
	token := ""
	for page := 0; page < 10000; page++ {
		q := url.Values{"list-type": {"2"}, "prefix": {prefix}}
		if token != "" {
			q.Set("continuation-token", token)
		}
		resp, err := s.do(ctx, http.MethodGet, "", q, nil)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			err := statusErr("list", prefix, resp)
			_ = resp.Body.Close()
			return nil, err
		}
		var out listBucketResult
		decErr := xml.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(&out)
		_ = resp.Body.Close()
		if decErr != nil {
			return nil, fmt.Errorf("backup store list %s: unparseable response", prefix)
		}
		for _, c := range out.Contents {
			keys = append(keys, c.Key)
		}
		if !out.IsTruncated || out.NextContinuationToken == "" {
			return keys, nil
		}
		token = out.NextContinuationToken
	}
	return nil, fmt.Errorf("backup store list %s: too many pages", prefix)
}

// PresignGet returns a URL that allows GET of exactly key for ttl.
func (s *S3Store) PresignGet(_ context.Context, key string, ttl time.Duration) (string, error) {
	return s.presign(http.MethodGet, key, ttl)
}

// PresignPut returns a URL that allows PUT of exactly key for ttl.
func (s *S3Store) PresignPut(_ context.Context, key string, ttl time.Duration) (string, error) {
	return s.presign(http.MethodPut, key, ttl)
}

func (s *S3Store) presign(method, key string, ttl time.Duration) (string, error) {
	if key == "" {
		return "", errors.New("presign requires an object key")
	}
	if ttl <= 0 || ttl > MaxPresignTTL {
		return "", fmt.Errorf("presign ttl must be between 1s and %s", MaxPresignTTL)
	}
	creds, err := s.credentials()
	if err != nil {
		return "", err
	}
	escapedPath := s.objectPath(key)
	query := presignQuery(creds, s.now(), s.region, method, s.endpoint.Host, escapedPath, int64(ttl/time.Second))
	return s.endpoint.Scheme + "://" + s.endpoint.Host + escapedPath + "?" + query, nil
}
