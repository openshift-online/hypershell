package ciBroker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// PLAT-CITR-24: a CI token is accepted once; a replay gets the one 403 body
// with no Keycloak and no Kubernetes call, on both paths.
//
// Verifies: PLAT-CITR-24
func TestReplayIsRejected(t *testing.T) {
	for _, path := range []string{pathCITrust, pathServiceAccount} {
		t.Run(path, func(t *testing.T) {
			h := newHarness(t)
			tok := h.token(githubClaims())
			body := reqBody("github-actions", tok, "gw-1", "")
			if path == pathServiceAccount {
				body = reqBody("github-actions", tok, AudienceManagement, "ci-bot")
			}
			if rec := h.post(body); rec.Code != http.StatusOK {
				t.Fatalf("first use: status %d", rec.Code)
			}
			calls, k8s := len(h.keycloak.forms), len(h.k8s.calls)
			rec := h.post(body)
			if rec.Code != http.StatusForbidden || rec.Body.String() != rejectedBody {
				t.Fatalf("replay: status %d body %q", rec.Code, rec.Body)
			}
			if len(h.keycloak.forms) != calls || len(h.k8s.calls) != k8s {
				t.Fatal("a replay called Keycloak or Kubernetes")
			}
			if f := h.lastFact(); f.Outcome != outcomeDenied || f.Reason != reasonTokenReplayed || f.MatchedID != "" {
				t.Fatalf("fact = %+v", f)
			}
		})
	}
}

// PLAT-CITR-24: concurrent requests with one CI token get one token.
func TestConcurrentReplayGetsOneToken(t *testing.T) {
	h := newHarness(t)
	tok := h.token(githubClaims())
	const n = 8
	var wg sync.WaitGroup
	codes := make(chan int, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := h.broker.Exchange(context.Background(), Request{Provider: "github-actions", SubjectToken: tok, Audience: "gw-1"})
			codes <- outcomeStatus[r.Fact.Outcome]
		}()
	}
	wg.Wait()
	close(codes)
	ok := 0
	for c := range codes {
		switch c {
		case http.StatusOK:
			ok++
		case http.StatusForbidden:
		default:
			t.Errorf("status %d", c)
		}
	}
	if ok != 1 {
		t.Fatalf("%d requests got a token, want 1", ok)
	}
}

// PLAT-CITR-24: every 502 after the insert releases the row, so the caller
// can retry with the same CI token; a failed release is logged.
func TestFailureReleasesTheToken(t *testing.T) {
	t.Run("Keycloak error then retry", func(t *testing.T) {
		h := newHarness(t)
		h.keycloak.responses = []func(url.Values) (TokenResponse, error){func(url.Values) (TokenResponse, error) {
			return TokenResponse{}, &OAuthError{Status: 500, Code: "server_error"}
		}}
		body := reqBody("github-actions", h.token(githubClaims()), "gw-1", "")
		if rec := h.post(body); rec.Code != http.StatusBadGateway {
			t.Fatalf("status %d", rec.Code)
		}
		if h.used.count() != 0 {
			t.Fatal("the failed request kept its row")
		}
		if rec := h.post(body); rec.Code != http.StatusOK {
			t.Fatalf("retry: status %d", rec.Code)
		}
	})
	t.Run("TokenRequest error", func(t *testing.T) {
		h := newHarness(t)
		h.k8s.err = errors.New("boom")
		if rec := h.post(reqBody("github-actions", h.token(githubClaims()), AudienceManagement, "ci-bot")); rec.Code != http.StatusBadGateway {
			t.Fatalf("status %d", rec.Code)
		}
		if h.used.count() != 0 || h.used.releases != 1 {
			t.Fatalf("rows %d releases %d", h.used.count(), h.used.releases)
		}
	})
	t.Run("failed release is logged", func(t *testing.T) {
		h := newHarness(t)
		h.used.releaseErr = errors.New("database is read-only")
		h.k8s.err = errors.New("boom")
		if rec := h.post(reqBody("github-actions", h.token(githubClaims()), AudienceManagement, "ci-bot")); rec.Code != http.StatusBadGateway {
			t.Fatalf("status %d", rec.Code)
		}
		if logs := h.logs.String(); !strings.Contains(logs, "database is read-only") || !strings.Contains(logs, "boom") {
			t.Fatalf("logs do not carry both errors: %s", logs)
		}
	})
	t.Run("insert error is 502 store_error", func(t *testing.T) {
		h := newHarness(t)
		h.used.acceptErr = errors.New("deadlock detected")
		if rec := h.post(reqBody("github-actions", h.token(githubClaims()), "gw-1", "")); rec.Code != http.StatusBadGateway {
			t.Fatalf("status %d", rec.Code)
		}
		if f := h.lastFact(); f.Outcome != outcomeFailed || f.Reason != reasonStoreError || len(h.keycloak.forms) != 0 {
			t.Fatalf("fact %+v keycloak %d", f, len(h.keycloak.forms))
		}
	})
}

// PLAT-CITR-24: a Keycloak token that lives more than 180 seconds, or whose
// lifetime cannot be read, is never returned.
func TestLifetimeCap(t *testing.T) {
	now := testNow.Unix()
	for name, resp := range map[string]TokenResponse{
		"expires_in 300":    {AccessToken: issuedToken, ExpiresIn: 300, HasExpiresIn: true},
		"no expires_in":     {AccessToken: issuedToken},
		"exp minus iat 600": {AccessToken: accessToken(fmt.Sprintf(`{"iat":%d,"exp":%d}`, now, now+600)), ExpiresIn: 180, HasExpiresIn: true},
		"string exp":        {AccessToken: accessToken(fmt.Sprintf(`{"iat":%d,"exp":"%d"}`, now, now+60)), ExpiresIn: 60, HasExpiresIn: true},
		"no iat":            {AccessToken: accessToken(fmt.Sprintf(`{"exp":%d}`, now+60)), ExpiresIn: 60, HasExpiresIn: true},
		"opaque token":      {AccessToken: "opaque", ExpiresIn: 60, HasExpiresIn: true},
		"zero expires_in":   {AccessToken: issuedToken, ExpiresIn: 0, HasExpiresIn: true},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.keycloak.responses = []func(url.Values) (TokenResponse, error){func(url.Values) (TokenResponse, error) { return resp, nil }}
			rec := h.post(reqBody("github-actions", h.token(githubClaims()), "gw-1", ""))
			if rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), "access_token") {
				t.Fatalf("status %d body %s", rec.Code, rec.Body)
			}
			if f := h.lastFact(); f.Outcome != outcomeFailed || f.Reason != reasonTokenLifetimeExceeded {
				t.Fatalf("fact %+v", f)
			}
			if h.used.count() != 0 {
				t.Fatal("the row was not released")
			}
		})
	}
}

// PLAT-CITR-24: the purge deletes rows whose exp is more than 60 seconds
// past, by the store's clock (the fake store's clock is testNow).
func TestRunPurge(t *testing.T) {
	used := newFakeUsedTokens()
	_, _ = used.Accept(context.Background(), "p", "old", testNow.Add(-61*time.Second))
	_, _ = used.Accept(context.Background(), "p", "recent", testNow.Add(-59*time.Second))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	RunPurge(ctx, used, time.Hour)
	if used.count() != 1 {
		t.Fatalf("rows = %d, want 1", used.count())
	}
	if replayed, _ := used.Accept(context.Background(), "p", "recent", testNow); !replayed {
		t.Fatal("the recent row was purged")
	}
}

// PLAT-DATA-42 "Broker", PLAT-PSA-25: in observe mode the forge identity
// binding applies only when the Repository has a recorded identity;
// otherwise the subject alone matches.
func TestObserveMode(t *testing.T) {
	for _, path := range []string{pathCITrust, pathServiceAccount} {
		t.Run(path+"/no recorded identity matches by subject", func(t *testing.T) {
			h := newHarness(t)
			h.enforce = false
			h.store.trusts[0].Registered = nil
			h.store.accounts["ci-bot"].Repository = nil
			c := githubClaims()
			c["repository_id"] = "999"
			body := reqBody("github-actions", h.token(c), "gw-1", "")
			if path == pathServiceAccount {
				body = reqBody("github-actions", h.token(c), AudienceManagement, "ci-bot")
			}
			if rec := h.post(body); rec.Code != http.StatusOK {
				t.Fatalf("status %d", rec.Code)
			}
		})
		t.Run(path+"/recorded identity still binds", func(t *testing.T) {
			h := newHarness(t)
			h.enforce = false
			pending := &RepositoryRef{ID: "repo-gh", State: "Pending", ForgeRepositoryID: "111", ForgeOwnerID: "222"}
			h.store.trusts[0].Registered = pending
			h.store.accounts["ci-bot"].Repository = pending
			c := githubClaims()
			c["repository_id"] = "999"
			body := reqBody("github-actions", h.token(c), "gw-1", "")
			if path == pathServiceAccount {
				body = reqBody("github-actions", h.token(c), AudienceManagement, "ci-bot")
			}
			if rec := h.post(body); rec.Code != http.StatusForbidden {
				t.Fatalf("status %d", rec.Code)
			}
			if f := h.lastFact(); f.Reason != reasonForgeIdentityMismatch {
				t.Fatalf("fact %+v", f)
			}
		})
	}
}

func TestGatewayClientID(t *testing.T) {
	s := func(v string) *string { return &v }
	for _, c := range []struct {
		oidc *string
		want string
	}{
		{nil, "gw-1"},
		{s(""), "gw-1"},
		{s(`{"client_id":"kc-client"}`), "kc-client"},
		{s(`{"client_id":""}`), "gw-1"},
		{s(`not json`), "gw-1"},
	} {
		if got := gatewayClientID("gw-1", c.oidc); got != c.want {
			t.Errorf("oidc %v: %q, want %q", c.oidc, got, c.want)
		}
	}
}

// PLAT-CITR-24: the single-use insert does not stop when the client
// disconnects, so a committed row is never left behind a 502 with no
// release.
//
// Verifies: PLAT-CITR-24
func TestAcceptIgnoresCallerCancellation(t *testing.T) {
	h := newHarness(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h.used.onAccept = cancel
	data, err := json.Marshal(reqBody("github-actions", h.token(githubClaims()), "gw-1", ""))
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, Path, bytes.NewReader(data)).WithContext(ctx)
	h.handler.ServeHTTP(httptest.NewRecorder(), req)
	if ctx.Err() == nil {
		t.Fatal("the broker did not reach the single-use insert")
	}
	if h.used.acceptCtxErr != nil {
		t.Fatalf("the single-use insert saw the caller's cancellation: %v", h.used.acceptCtxErr)
	}
}

// PLAT-CITR-24: the lifetime check has no tolerance. On both paths a token
// with exp - iat of 181 seconds is withheld and its row released, and a token
// within the cap, such as one from a client with the default lifespan of 175
// that crossed a second boundary (176), is returned.
// Verifies: PLAT-CITR-24.08, PLAT-PSA-29.28
func TestLifetimeCapHasNoTolerance(t *testing.T) {
	now := testNow.Unix()
	paths := map[string]struct{ audience, account string }{
		"citrust":         {"gw-1", ""},
		"service account": {AudienceManagement, "ci-bot"},
	}
	for pathName, path := range paths {
		for _, life := range []int64{176, 180, 181} {
			t.Run(fmt.Sprintf("%s exp minus iat %d", pathName, life), func(t *testing.T) {
				h := newHarness(t)
				tok := accessToken(fmt.Sprintf(`{"iat":%d,"exp":%d}`, now, now+life))
				h.keycloak.responses = []func(url.Values) (TokenResponse, error){func(url.Values) (TokenResponse, error) {
					return TokenResponse{AccessToken: tok, ExpiresIn: 180, HasExpiresIn: true}, nil
				}}
				rec := h.post(reqBody("github-actions", h.token(githubClaims()), path.audience, path.account))
				if life <= MaxTokenLifetimeSeconds {
					if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tok) {
						t.Fatalf("status %d body %s, want the token", rec.Code, rec.Body)
					}
					return
				}
				if rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), "access_token") ||
					!strings.Contains(rec.Body.String(), "ci_exchange_failed") {
					t.Fatalf("status %d body %s", rec.Code, rec.Body)
				}
				if f := h.lastFact(); f.Outcome != outcomeFailed || f.Reason != reasonTokenLifetimeExceeded {
					t.Fatalf("fact %+v", f)
				}
				if h.used.count() != 0 {
					t.Fatal("the row was not released")
				}
			})
		}
	}
}
