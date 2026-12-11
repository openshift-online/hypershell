package reconciler

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/keycloak"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
	"google.golang.org/grpc"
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
}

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
	if provider == nil {
		return nil
	}
	id := event.ResourceID

	switch event.Type {
	case watcher.EventDeleted:
		return r.handleDelete(ctx, id, provider)
	default:
		return r.handleUpsert(ctx, id, provider)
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
	if r.exchangeReader != nil {
		cond, extra := brokerOnlyExchangeCondition(ctx, r.exchangeReader, r.tokenExchangeMode, r.federationClientID, alias)
		if r.probe != nil {
			r.probe.BrokerOnlyExchange(ctx, BrokerOnlyExchangeFact{
				Provider:       provider.GetName(),
				Status:         cond.GetStatus(),
				Reason:         cond.GetReason(),
				ExtraClientIDs: extra,
			})
		}
		if conditionChanged(provider.GetConditions(), cond) {
			req.Conditions = []*pb.CIProviderCondition{cond}
			write = true
		}
	}

	if !write {
		slog.DebugContext(ctx, "CIProvider status already current", "ci_provider_id", id, "idp_alias", alias)
		return nil
	}

	if _, err := r.ciProviderSvc.UpdateCIProvider(ctx, req); err != nil {
		return fmt.Errorf("updating CI provider %s status: %w", id, err)
	}

	slog.InfoContext(ctx, "CIProvider reconciled", "ci_provider_id", id, "idp_alias", alias)
	return nil
}

func (r *CIProviderReconciler) handleDelete(ctx context.Context, id string, provider *pb.CIProvider) error {
	alias := provider.GetStatusIdpAlias()
	if alias == "" {
		alias = resolveIdpAlias(provider)
	}

	// The gauge series of a deleted provider is removed (PLAT-CITR-21).
	if r.probe != nil {
		r.probe.BrokerOnlyExchangeRemoved(ctx, provider.GetName())
	}

	// TODO(PLAT-DATA-24): delete the Keycloak IdP by alias
	slog.InfoContext(ctx, "CIProvider would delete Keycloak IdP (Keycloak integration pending)", "ci_provider_id", id, "idp_alias", alias)

	return nil
}
