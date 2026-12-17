package apiclient

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testToken(exp time.Time) string {
	return "e30." + base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d}`, exp.Unix()))) + ".sig"
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRenewalConcurrentTypedAndRaw(t *testing.T) {
	fresh := testToken(time.Now().Add(time.Hour))
	var calls atomic.Int32
	httpClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "Bearer "+fresh {
			t.Error("request did not use renewed token")
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"items":[]}`))}, nil
	})}
	old := testToken(time.Now().Add(-time.Minute))
	client, err := New("https://example.test", old, httpClient)
	if err != nil {
		t.Fatal(err)
	}
	client, err = client.WithRenewal(old, func(context.Context) (string, error) { calls.Add(1); return fresh, nil })
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i%2 == 0 {
				_, err := client.Gateways().List(context.Background(), nil)
				if err != nil {
					t.Error(err)
				}
			} else {
				_, _, err := client.RawJSON(context.Background(), http.MethodGet, "/gateways", nil)
				if err != nil {
					t.Error(err)
				}
			}
		}(i)
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("got %d renewals, want 1", calls.Load())
	}
}

func TestRenewalFailureIsReportedAndRetried(t *testing.T) {
	httpClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})}
	old := testToken(time.Now().Add(-time.Minute))
	client, err := New("https://example.test", old, httpClient)
	if err != nil {
		t.Fatal(err)
	}
	var calls int
	client, err = client.WithRenewal(old, func(context.Context) (string, error) {
		calls++
		if calls == 1 {
			return "", fmt.Errorf("issuer unavailable")
		}
		return testToken(time.Now().Add(time.Hour)), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = client.RawJSON(context.Background(), http.MethodGet, "/gateways", nil)
	if err == nil || !strings.Contains(err.Error(), "issuer unavailable") {
		t.Fatalf("missing renewal error: %v", err)
	}
	_, _, err = client.RawJSON(context.Background(), http.MethodGet, "/gateways", nil)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("got %d calls", calls)
	}
}
