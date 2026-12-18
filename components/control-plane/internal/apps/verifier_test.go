package apps

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/appsverifier"

	core "k8s.io/api/core/v1"
)

// Verifies: OSG-SVCX-31.01, OSG-SVCX-22.05, OSG-SVCX-24.02, OSG-SVCX-28.05
func TestVerifierStagedAuthority(t *testing.T) {
	for _, tc := range []struct {
		mode                                              string
		verifierFails, legacy, verifier, client, rejected bool
	}{
		{"", false, true, false, true, false},
		{"shadow", false, true, true, true, false},
		{"shadow", true, true, true, true, false},
		{"enforce", false, false, true, false, false},
		{"enforce", true, false, true, false, true},
		{"unknown", false, false, false, false, true},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			var legacy, verifier atomic.Bool
			cfg := testConfig()
			p := &core.Pod{}
			i := activeConfirmer{mode: tc.mode,
				read: func(context.Context, *core.Pod, Config) (EnvoyState, error) {
					legacy.Store(true)
					return EnvoyState{Client: true}, nil
				},
				verifier: func(_ context.Context, got *core.Pod, scope appsverifier.EnvoyScope) (appsverifier.EnvoyEvidence, error) {
					verifier.Store(true)
					if p != got || scope != envoyScope(cfg) {
						t.Error("wrong replica or installation")
					}
					if tc.verifierFails {
						return appsverifier.EnvoyEvidence{}, errors.New("sensitive response")
					}
					return appsverifier.EnvoyEvidence{Client: false, Routes: []string{}, Upstreams: []string{}}, nil
				}}
			state, err := i.inspectPod(t.Context(), p, cfg)
			if (err != nil) != tc.rejected || state.Client != tc.client || legacy.Load() != tc.legacy || verifier.Load() != tc.verifier || err != nil && strings.Contains(err.Error(), "sensitive") {
				t.Fatalf("unexpected authority or disclosure legacy=%v verifier=%v client=%v err=%v", legacy.Load(), verifier.Load(), state.Client, err)
			}
		})
	}
}

// Verifies: OSG-SVCX-28.04, OSG-SVCX-28.05
func TestVerifierInterruptionsNeedAuthenticatedClassification(t *testing.T) {
	for _, tc := range []struct {
		err    error
		retain bool
	}{
		{appsverifier.ErrInterrupted, true},
		{io.EOF, false},
		{errors.New("unauthorized"), false},
		{nil, false}, // missing arrays cannot confirm withdrawal
	} {
		i, r, _, good := inspectionFixture(t)
		i.mode = "enforce"
		ok := true
		i.verifier = func(_ context.Context, p *core.Pod, scope appsverifier.EnvoyScope) (appsverifier.EnvoyEvidence, error) {
			if !ok && p.Name == "one" {
				return appsverifier.EnvoyEvidence{}, tc.err
			}
			return appsverifier.EnvoyEvidence{Client: good.Client, Routes: []string{r.Host}, Upstreams: []string{
				upstreamCluster(proxy, r.Gateway.GatewayNamespace, 4443),
				upstreamCluster(serviceObjectName(r.Host), r.Gateway.GatewayNamespace, supervisorPort),
			}}, nil
		}
		cfg := testConfig()
		if _, err := i.Confirm(t.Context(), cfg); err != nil || !i.permits(r, time.Now()) {
			t.Fatalf("unverified setup: %v", err)
		}
		until := i.latest.Load().until
		ok = false
		state, err := i.Confirm(t.Context(), cfg)
		if (err == nil) != tc.retain || i.permits(r, time.Now()) != tc.retain || state.retained != tc.retain || tc.retain && i.latest.Load().until != until {
			t.Fatalf("retention for %v: %v %v", tc.err, state.retained, err)
		}
	}
}
