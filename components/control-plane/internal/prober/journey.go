package prober

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"time"
)

// Journey names, the values of the journey metric label (OBS-PRB-13).
const (
	JourneyGatewayAccess          = "gateway_access"
	JourneyGatewayServiceAccounts = "gateway_service_accounts"
)

// gatewayPhaseRunning is the gateway phase a canary gateway must have
// (OBS-PRB-13, gateway-phase-vocabulary.spec.md).
const gatewayPhaseRunning = "Running"

// maxDrainBytes bounds how much of a journey response body the prober reads
// (and discards) so the connection can be reused. The body is never parsed,
// stored, or logged (OBS-PRB-13 privacy).
const maxDrainBytes = 1 << 20

// journey is one fixed, read-only API request that a user makes on a gateway
// (OBS-PRB-13).
type journey struct {
	name string
	// subresource is the gateway sub-resource collection the journey lists.
	subresource string
}

// journeys is the fixed set of journeys. Each one is a collection GET with the
// endpoint's default list parameters; no journey creates, changes, or deletes a
// resource.
var journeys = []journey{
	{name: JourneyGatewayAccess, subresource: "access"},
	{name: JourneyGatewayServiceAccounts, subresource: "service_accounts"},
}

// path returns the request path of the journey for one gateway.
func (j journey) path(gatewayID string) string {
	return gatewayPath(gatewayID) + "/" + j.subresource
}

// gatewayPath returns the API path of one gateway.
func gatewayPath(gatewayID string) string {
	return "/api/hypershell/v1/gateways/" + url.PathEscape(gatewayID)
}

// CanaryTarget is the canary gateway of one ManagedCluster: the target of the
// journey probes for that ManagedCluster (OBS-PRB-13).
type CanaryTarget struct {
	GatewayID      string
	ManagedCluster string
}

// CanaryGateways chooses one canary gateway per registered ManagedCluster
// (OBS-PRB-13): of the gateways attributed to the ManagedCluster whose phase is
// Running and that are not being deleted, the one with the oldest created_at,
// with the lowest gateway id breaking a tie. A ManagedCluster with no such
// gateway has no canary. A gateway whose cluster_id does not resolve to a
// registered ManagedCluster ("unknown") is never a canary, and neither is a
// gateway with no created_at, which cannot be ordered by age. The result is
// sorted by ManagedCluster name.
func CanaryGateways(gateways []Gateway, clusters []ManagedCluster) []CanaryTarget {
	names := make(map[string]string, len(clusters))
	for _, c := range clusters {
		if c.Name != "" {
			names[c.ID] = c.Name
		}
	}

	oldest := make(map[string]Gateway, len(names))
	for _, g := range gateways {
		if g.Phase != gatewayPhaseRunning {
			continue
		}
		if g.DeletedAt != nil && !g.DeletedAt.IsZero() {
			continue
		}
		if g.CreatedAt == nil {
			continue
		}
		name, ok := names[g.ClusterID]
		if !ok {
			continue // managed_cluster="unknown" has no canary
		}
		current, seen := oldest[name]
		if !seen || olderGateway(g, current) {
			oldest[name] = g
		}
	}

	canaries := make([]CanaryTarget, 0, len(oldest))
	for name, g := range oldest {
		canaries = append(canaries, CanaryTarget{GatewayID: g.ID, ManagedCluster: name})
	}
	sort.Slice(canaries, func(i, j int) bool { return canaries[i].ManagedCluster < canaries[j].ManagedCluster })
	return canaries
}

// olderGateway reports whether a is a better canary than b: created earlier, or
// created at the same time with a lower gateway id.
func olderGateway(a, b Gateway) bool {
	if !a.CreatedAt.Equal(*b.CreatedAt) {
		return a.CreatedAt.Before(*b.CreatedAt)
	}
	return a.ID < b.ID
}

// classifyJourney classifies a journey request (OBS-PRB-13) from its HTTP
// status. A 2xx is a success. Every other status, a transport failure, a
// timeout, or a missing token is a failure; 401 and 403 included, because the
// prober's identity is authorized for these reads (SEC-RBAC-29). A 404 is a
// failure here too: the caller turns it into skipped only after it confirms
// the canary gateway is gone (classifyJourneyNotFound).
func classifyJourney(status int, err error) Result {
	if err != nil {
		return ResultFailure
	}
	if status >= 200 && status < 300 {
		return ResultSuccess
	}
	return ResultFailure
}

// journeyCycle runs one journey probe cycle (OBS-PRB-13): it lists the
// gateways and the ManagedClusters, chooses the canary set again, prunes the
// series of gateways that are no longer canaries, and sends each journey once
// to each canary. When either list fails, it records no journey result for the
// cycle; the API availability probe (OBS-PRB-04) measures that outage.
func (p *Prober) journeyCycle(ctx context.Context) {
	listCtx, cancel := context.WithTimeout(ctx, p.cfg.Timeout)
	gateways, err := p.apiClient.ListGateways(listCtx)
	cancel()
	if err != nil {
		slog.WarnContext(ctx, "Prober could not list gateways, skipping journey cycle", "error", err)
		return
	}
	clustersCtx, cancelClusters := context.WithTimeout(ctx, p.cfg.Timeout)
	clusters, err := p.apiClient.ListManagedClusters(clustersCtx)
	cancelClusters()
	if err != nil {
		slog.WarnContext(ctx, "Prober could not list managed clusters, skipping journey cycle", "error", err)
		return
	}

	canaries := CanaryGateways(gateways, clusters)
	p.pruneJourneySeries(canaries)

	type journeyProbe struct {
		journey journey
		canary  CanaryTarget
	}
	probes := make([]journeyProbe, 0, len(canaries)*len(journeys))
	for _, c := range canaries {
		for _, j := range journeys {
			probes = append(probes, journeyProbe{journey: j, canary: c})
		}
	}
	probeAll(ctx, probes, p.cfg.Workers, func(ctx context.Context, jp journeyProbe) {
		p.runJourney(ctx, jp.journey, jp.canary)
	})
}

// pruneJourneySeries removes the journey counter series of every canary
// (gateway and ManagedCluster pair) that is no longer one and the duration series of every ManagedCluster that
// no longer has one, so the series count stays bounded by the ManagedCluster
// count (OBS-PRB-13.03). It runs only on the journey loop goroutine.
func (p *Prober) pruneJourneySeries(canaries []CanaryTarget) {
	canariesNow := make(map[CanaryTarget]struct{}, len(canaries))
	clustersNow := make(map[string]struct{}, len(canaries))
	for _, c := range canaries {
		canariesNow[c] = struct{}{}
		clustersNow[c.ManagedCluster] = struct{}{}
	}
	for c := range p.seenJourneyCanaries {
		if _, ok := canariesNow[c]; !ok {
			p.metrics.DeleteJourneyCanarySeries(c.GatewayID, c.ManagedCluster)
		}
	}
	for cluster := range p.seenJourneyClusters {
		if _, ok := clustersNow[cluster]; !ok {
			p.metrics.DeleteJourneyClusterSeries(cluster)
		}
	}
	p.seenJourneyCanaries = canariesNow
	p.seenJourneyClusters = clustersNow
}

// runJourney sends one journey request to one canary, classifies it, and
// records only the journey, the canary, the result, and the duration
// (OBS-PRB-13). A 404 becomes skipped only when a read of the gateway shows it
// is gone or being deleted; a skipped probe records no duration.
func (p *Prober) runJourney(ctx context.Context, j journey, c CanaryTarget) {
	probeCtx, cancel := context.WithTimeout(ctx, p.cfg.Timeout)
	defer cancel()

	status, elapsed, sent, err := p.apiClient.journeyStatus(probeCtx, j.path(c.GatewayID), p.cfg.Timeout)
	result := classifyJourney(status, err)
	if err == nil && status == http.StatusNotFound {
		result = p.classifyJourneyNotFound(ctx, c.GatewayID)
	}

	if err != nil {
		// The error carries the request path and the transport cause only; the
		// response body is never read into it.
		slog.DebugContext(ctx, "Journey probe failed", "journey", j.name, "managed_cluster", c.ManagedCluster, "gateway_id", c.GatewayID, "error", err)
	} else if result != ResultSuccess {
		slog.DebugContext(ctx, "Journey probe did not succeed", "journey", j.name, "managed_cluster", c.ManagedCluster, "gateway_id", c.GatewayID, "status", status, "result", result)
	}

	if sent && result != ResultSkipped {
		p.metrics.ObserveJourneyDuration(j.name, c.ManagedCluster, elapsed)
	}
	p.metrics.RecordJourney(j.name, c.ManagedCluster, c.GatewayID, result)
}

// classifyJourneyNotFound decides a journey that answered 404 (OBS-PRB-13): it
// reads the canary gateway once. When the gateway is gone (404) or being
// deleted, the journey is skipped. When it still exists, or the read fails, the
// journey is a failure, so a 404 that hides an authorization regression is not
// mistaken for a deleted canary.
func (p *Prober) classifyJourneyNotFound(ctx context.Context, gatewayID string) Result {
	readCtx, cancel := context.WithTimeout(ctx, p.cfg.Timeout)
	defer cancel()
	gone, err := p.apiClient.gatewayGone(readCtx, gatewayID)
	if err != nil {
		slog.DebugContext(ctx, "Journey canary re-read failed", "gateway_id", gatewayID, "error", err)
		return ResultFailure
	}
	if gone {
		return ResultSkipped
	}
	return ResultFailure
}

// journeyStatus sends one journey GET and returns its HTTP status, how long the
// request took, and whether it was sent. The response body is drained and
// discarded without parsing, so no part of it can reach a log, an error, a
// metric, or storage (OBS-PRB-13 privacy). A token acquisition failure returns
// an error with sent false: no request was sent, so no duration is recorded. A
// timeout records the per-probe timeout as the duration (OBS-PRB-13.07).
func (c *APIClient) journeyStatus(ctx context.Context, path string, timeout time.Duration) (status int, elapsed time.Duration, sent bool, err error) {
	req, err := c.newRequest(ctx, path)
	if err != nil {
		return 0, 0, false, err
	}

	start := time.Now()
	resp, err := c.httpClient.Do(req)
	elapsed = time.Since(start)
	if err != nil {
		if elapsed > timeout || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
			elapsed = timeout
		}
		return 0, elapsed, true, fmt.Errorf("GET %s: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	// Drain (bounded) so the connection can be reused; the bytes are discarded.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDrainBytes))
	if elapsed > timeout {
		elapsed = timeout
	}
	return resp.StatusCode, elapsed, true, nil
}

// gatewayGone reads one gateway and reports whether it no longer exists (404)
// or is being deleted (deleted_at set). Any other status is an error
// (OBS-PRB-13).
func (c *APIClient) gatewayGone(ctx context.Context, gatewayID string) (bool, error) {
	path := gatewayPath(gatewayID)
	resp, err := c.get(ctx, path)
	if err != nil {
		return false, err
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusNotFound:
		return true, nil
	case http.StatusOK:
		var g Gateway
		if err := json.NewDecoder(io.LimitReader(resp.Body, maxDrainBytes)).Decode(&g); err != nil {
			return false, fmt.Errorf("parse response from %s: %w", path, err)
		}
		return g.DeletedAt != nil && !g.DeletedAt.IsZero(), nil
	default:
		return false, fmt.Errorf("GET %s returned %d", path, resp.StatusCode)
	}
}
