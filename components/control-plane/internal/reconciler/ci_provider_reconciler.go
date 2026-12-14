package reconciler

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/keycloak"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// CIProviderReconciler reconciles CIProvider resources into Keycloak as
// validation-only identity providers. Each CIProvider maps to one Keycloak IdP
// whose only purpose is to validate CI OIDC tokens from the registered issuer;
// no user login flow is attached.
//
// On upsert: ensure the Keycloak IdP exists with the provider's issuer, JWKS
// URL, and audience, run the broker-only exchange check (PLAT-CITR-21), then
// write back status.idp_alias and the BrokerOnlyExchange condition when either
// changed. On delete: remove the Keycloak IdP.
type CIProviderReconciler struct {
	keycloakClient *keycloak.Client
	ciProviderSvc  pb.CIProviderServiceClient

	// exchangeReader reads the token-exchange permissions for the broker-only
	// exchange check (PLAT-CITR-21). It is nil only when the reconciler runs
	// without Keycloak (unit tests); main starts this reconciler only with a
	// Keycloak client, so production always runs the check.
	exchangeReader ciExchangeReader
	// tokenExchangeMode is the configured authorization mode (PLAT-CITR-08,
	// HYPERSHELL_CI_TOKEN_EXCHANGE_MODE); the check reads that mode's grants.
	tokenExchangeMode keycloak.TokenExchangeMode
	// federationClientID is the federation requester client (PLAT-CITR-11), the
	// only client the check allows to exchange.
	federationClientID string

	// probe publishes the broker-only exchange fact and gauge (PLAT-CITR-21).
	// It is nil only in unit tests that do not observe it.
	probe BrokerOnlyExchangeProbe

	// gaugeNames maps a CIProvider ID to the provider name its gauge series
	// carries. A delete watch event has only the ID (the API server sends no
	// payload for a delete), so the reconciler must remember the name to
	// remove the series of a deleted provider (PLAT-CITR-21).
	gaugeMu    sync.Mutex
	gaugeNames map[string]string
	// deletedIDs holds the IDs of providers known to be deleted: by a delete
	// event, a confirmed prune, or a status write that answered NotFound. A
	// stale upsert of such an ID, for example from a resync LIST that raced
	// the delete, publishes no gauge, so the removed series is not added
	// again (PLAT-CITR-21.07). IDs are never reused, so an entry stays true;
	// deletedOrder caps the set at maxDeletedIDs, oldest first.
	deletedIDs   map[string]struct{}
	deletedOrder []string
}

// maxDeletedIDs caps the remembered deleted provider IDs. A stale upsert
// arrives within one resync of its delete, long before this many later
// deletes.
const maxDeletedIDs = 1024

// The reconciler prunes the gauge series of providers that a resync shows are
// gone (PLAT-CITR-21).
var _ watcher.CIProviderPruner = (*CIProviderReconciler)(nil)

// SetBrokerOnlyExchangeProbe sets the domain probe that receives the result of
// each broker-only exchange check.
func (r *CIProviderReconciler) SetBrokerOnlyExchangeProbe(probe BrokerOnlyExchangeProbe) {
	r.probe = probe
}

func NewCIProviderReconciler(kc *keycloak.Client, conn *grpc.ClientConn, tokenExchangeMode keycloak.TokenExchangeMode) *CIProviderReconciler {
	r := &CIProviderReconciler{
		keycloakClient:     kc,
		ciProviderSvc:      pb.NewCIProviderServiceClient(conn),
		tokenExchangeMode:  tokenExchangeMode,
		federationClientID: defaultCIFederationClientID,
	}
	// A typed-nil *keycloak.Client stored in an interface is non-nil; only wrap
	// a real client.
	if kc != nil {
		r.exchangeReader = kc
	}
	return r
}

// deriveIdpAlias produces a stable, human-readable Keycloak IdP alias from the
// provider's forge and issuer URL. The alias is deterministic so repeated
// reconciles converge to the same IdP rather than creating duplicates.
func deriveIdpAlias(forge, issuer string) string {
	host := issuer
	if idx := strings.Index(issuer, "://"); idx >= 0 {
		host = issuer[idx+3:]
	}
	host = strings.TrimRight(host, "/")
	host = strings.ReplaceAll(host, "/", "-")
	host = strings.ReplaceAll(host, ".", "-")
	return fmt.Sprintf("ci-%s-%s", forge, host)
}

func (r *CIProviderReconciler) Handle(ctx context.Context, event watcher.Event[*pb.CIProvider]) error {
	provider := event.Resource
	id := event.ResourceID

	// A delete event carries only the resource ID: WatchCIProviders sends no
	// payload for a delete, and the reconcile queue keeps that nil payload.
	// The delete must still run so the gauge series is removed.
	if event.Type == watcher.EventDeleted {
		return r.handleDelete(ctx, id, provider)
	}
	if provider == nil {
		return nil
	}
	return r.handleUpsert(ctx, id, provider)
}

// recordGauge publishes the broker-only exchange fact of a provider and
// records the series name its ID uses. When the provider was renamed, the
// series of the old name is removed first, unless another tracked provider
// still uses that name. The probe calls run under gaugeMu, so a delete and a
// same-name upsert of two different IDs on two queue workers cannot
// interleave and remove the live series.
func (r *CIProviderReconciler) recordGauge(ctx context.Context, id string, fact BrokerOnlyExchangeFact) {
	r.gaugeMu.Lock()
	defer r.gaugeMu.Unlock()
	if _, deleted := r.deletedIDs[id]; deleted {
		return
	}
	if r.gaugeNames == nil {
		r.gaugeNames = map[string]string{}
	}
	prev, had := r.gaugeNames[id]
	r.gaugeNames[id] = fact.Provider
	if had && prev != fact.Provider && !r.gaugeNameInUseLocked(prev) {
		r.probe.BrokerOnlyExchangeRemoved(ctx, prev)
	}
	r.probe.BrokerOnlyExchange(ctx, fact)
}

// removeGauge forgets a deleted provider and removes its series, unless
// another tracked provider still uses that name. fallback is the name from
// a delete payload, used when the ID was never tracked (production deletes
// carry no payload, but one is accepted). The probe call runs under gaugeMu
// (see recordGauge).
func (r *CIProviderReconciler) removeGauge(ctx context.Context, id, fallback string) {
	r.gaugeMu.Lock()
	defer r.gaugeMu.Unlock()
	r.markDeletedLocked(id)
	name, had := r.gaugeNames[id]
	delete(r.gaugeNames, id)
	if !had {
		name = fallback
	}
	if name == "" || r.gaugeNameInUseLocked(name) {
		return
	}
	r.probe.BrokerOnlyExchangeRemoved(ctx, name)
}

// markDeletedLocked remembers that provider id is deleted. The caller holds
// gaugeMu.
func (r *CIProviderReconciler) markDeletedLocked(id string) {
	if _, ok := r.deletedIDs[id]; ok {
		return
	}
	if r.deletedIDs == nil {
		r.deletedIDs = map[string]struct{}{}
	}
	if len(r.deletedOrder) >= maxDeletedIDs {
		delete(r.deletedIDs, r.deletedOrder[0])
		r.deletedOrder = r.deletedOrder[1:]
	}
	r.deletedIDs[id] = struct{}{}
	r.deletedOrder = append(r.deletedOrder, id)
}

func (r *CIProviderReconciler) gaugeNameInUseLocked(name string) bool {
	for _, n := range r.gaugeNames {
		if n == name {
			return true
		}
	}
	return false
}

// PruneCIProviders removes the gauge series of tracked providers that a
// complete ListCIProviders seed did not return and that a point read confirms
// are gone (PLAT-CITR-21). It closes the gap left by a delete event that the
// watch missed while it was disconnected. The point read guards against a
// provider created after the LIST started: absence from the list alone is
// not proof of deletion. A read error other than NotFound keeps the series;
// a later resync checks again.
func (r *CIProviderReconciler) PruneCIProviders(ctx context.Context, present map[string]struct{}) {
	if r.probe == nil {
		return
	}
	r.gaugeMu.Lock()
	var absent []string
	for id := range r.gaugeNames {
		if _, ok := present[id]; !ok {
			absent = append(absent, id)
		}
	}
	r.gaugeMu.Unlock()

	for _, id := range absent {
		_, err := r.ciProviderSvc.GetCIProvider(ctx, &pb.GetCIProviderRequest{Id: id})
		if err == nil {
			continue
		}
		if status.Code(err) != codes.NotFound {
			slog.WarnContext(ctx, "Could not confirm CI provider absence, keeping its gauge series", "ci_provider_id", id, "error", err)
			continue
		}
		r.removeGauge(ctx, id, "")
	}
}

// resolveIdpAlias selects the Keycloak IdP alias the control plane adopts for a
// provider: the explicit spec idp_alias (PLAT-DATA-24, PLAT-CITR-01) when set - the
// single declarative source of truth shared with the terraform federation so the
// control plane adopts exactly the IdP terraform provisioned - and otherwise the
// alias derived from forge and issuer.
func resolveIdpAlias(provider *pb.CIProvider) string {
	if alias := provider.GetIdpAlias(); alias != "" {
		return alias
	}
	return deriveIdpAlias(provider.GetForge(), provider.GetIssuer())
}

func (r *CIProviderReconciler) handleUpsert(ctx context.Context, id string, provider *pb.CIProvider) error {
	alias := resolveIdpAlias(provider)

	// TODO(PLAT-DATA-24): create or update the validation-only Keycloak IdP:
	//   - IdP alias: alias
	//   - Issuer: provider.GetIssuer()
	//   - JWKS URL: provider.GetJwksUrl()
	//   - Audience: provider.GetAudience()
	//   - No user login flow (validation-only)
	slog.InfoContext(ctx, "CIProvider would ensure Keycloak IdP (Keycloak integration pending)",
		"ci_provider_id", id,
		"idp_alias", alias,
		"issuer", provider.GetIssuer())

	req := &pb.UpdateCIProviderRequest{Id: id}
	write := false

	// Write status only when it changed. Every write emits a watch event that
	// reconciles this provider again, so an unconditional write loops forever
	// (STD-RCON-02.01). The Keycloak IdP step above still runs on every pass.
	if provider.GetStatusIdpAlias() != alias {
		statusIdpAlias := alias
		req.StatusIdpAlias = &statusIdpAlias
		write = true
	}

	// Broker-only exchange check (PLAT-CITR-21). It reads the identity provider
	// that status.idp_alias names after this pass (the alias written above). It
	// reports only: it never changes Ready or status.idp_alias, never fails the
	// reconcile, and never removes a permission. The condition is written only
	// when its status, reason, or message changed.
	var fact *BrokerOnlyExchangeFact
	if r.exchangeReader != nil {
		cond, extra := brokerOnlyExchangeCondition(ctx, r.exchangeReader, r.tokenExchangeMode, r.federationClientID, alias)
		fact = &BrokerOnlyExchangeFact{
			Provider:       provider.GetName(),
			Status:         cond.GetStatus(),
			Reason:         cond.GetReason(),
			ExtraClientIDs: extra,
		}
		if conditionChanged(provider.GetConditions(), cond) {
			req.Conditions = []*pb.CIProviderCondition{cond}
			write = true
		}
	}
	// The gauge is published after the status write, so that a stale upsert
	// of a deleted provider (the write answers NotFound) does not add its
	// series again after the delete or PruneCIProviders removed it. When no
	// write is needed, recordGauge skips an ID already known to be deleted.
	publish := func() {
		if fact != nil && r.probe != nil {
			r.recordGauge(ctx, id, *fact)
		}
	}

	if !write {
		publish()
		slog.DebugContext(ctx, "CIProvider status already current", "ci_provider_id", id, "idp_alias", alias)
		return nil
	}

	if _, err := r.ciProviderSvc.UpdateCIProvider(ctx, req); err != nil {
		if status.Code(err) == codes.NotFound {
			// The provider is gone: its delete runs, or ran, the cleanup.
			// Remove any series this ID still has and do not retry.
			if r.probe != nil {
				r.removeGauge(ctx, id, "")
			}
			slog.InfoContext(ctx, "CIProvider deleted before its status write, skipping", "ci_provider_id", id)
			return nil
		}
		publish()
		return fmt.Errorf("updating CI provider %s status: %w", id, err)
	}
	publish()

	slog.InfoContext(ctx, "CIProvider reconciled", "ci_provider_id", id, "idp_alias", alias)
	return nil
}

// handleDelete runs for every delete event. provider is nil in production:
// the delete event carries only the ID.
func (r *CIProviderReconciler) handleDelete(ctx context.Context, id string, provider *pb.CIProvider) error {
	// The gauge series of a deleted provider is removed (PLAT-CITR-21). The
	// series name comes from the last upsert of this ID.
	if r.probe != nil {
		r.removeGauge(ctx, id, provider.GetName())
	}

	if provider == nil {
		slog.InfoContext(ctx, "CIProvider deleted", "ci_provider_id", id)
		return nil
	}
	alias := provider.GetStatusIdpAlias()
	if alias == "" {
		alias = resolveIdpAlias(provider)
	}

	// TODO(PLAT-DATA-24): delete the Keycloak IdP by alias
	slog.InfoContext(ctx, "CIProvider would delete Keycloak IdP (Keycloak integration pending)", "ci_provider_id", id, "idp_alias", alias)

	return nil
}
