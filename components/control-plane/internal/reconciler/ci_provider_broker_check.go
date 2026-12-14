package reconciler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/keycloak"
)

// BrokerOnlyExchange condition (PLAT-CITR-21).
const (
	conditionBrokerOnlyExchange = "BrokerOnlyExchange"

	conditionStatusTrue    = "True"
	conditionStatusFalse   = "False"
	conditionStatusUnknown = "Unknown"

	reasonRestricted       = "Restricted"
	reasonPublicRequester  = "PublicRequester"
	reasonExtraRequester   = "ExtraRequester"
	reasonMissingRequester = "MissingRequester"
	reasonCheckFailed      = "CheckFailed"
)

// ciExchangeReader is the Keycloak read the broker-only exchange check needs;
// *keycloak.Client implements it.
type ciExchangeReader interface {
	ReadCIExchangeRequesters(ctx context.Context, mode keycloak.TokenExchangeMode, idpAlias, federationClientID string) (keycloak.CIExchangeRequesters, error)
}

// brokerOnlyExchangeCondition computes the BrokerOnlyExchange condition
// (PLAT-CITR-21) for the identity provider idpAlias. The check passes only when
// the set of clients that can exchange is exactly the federation client and the
// federation client is confidential. When more than one False case holds, the
// reason is the first of PublicRequester, ExtraRequester, and MissingRequester
// and the message describes every case. An empty alias or a failed read gives
// Unknown/CheckFailed, never False (STD-RCON-08). It only reads Keycloak.
//
// It also returns the IDs of the other clients that can exchange, for the
// broker-only exchange fact.
func brokerOnlyExchangeCondition(ctx context.Context, reader ciExchangeReader, mode keycloak.TokenExchangeMode, federationClientID, idpAlias string) (*pb.CIProviderCondition, []string) {
	if idpAlias == "" {
		return &pb.CIProviderCondition{
			Type:    conditionBrokerOnlyExchange,
			Status:  conditionStatusUnknown,
			Reason:  reasonCheckFailed,
			Message: "The identity provider alias is not resolved, so the token-exchange permissions cannot be read.",
		}, nil
	}
	got, err := reader.ReadCIExchangeRequesters(ctx, mode, idpAlias, federationClientID)
	if err != nil {
		slog.WarnContext(ctx, "Broker-only exchange check could not read Keycloak", "idp_alias", idpAlias, "error", err)
		read := fmt.Sprintf("token-exchange configuration of identity provider %q", idpAlias)
		var readErr *keycloak.CIExchangeReadError
		if errors.As(err, &readErr) {
			read = readErr.Read
		}
		return &pb.CIProviderCondition{
			Type:    conditionBrokerOnlyExchange,
			Status:  conditionStatusUnknown,
			Reason:  reasonCheckFailed,
			Message: fmt.Sprintf("Could not read the %s from Keycloak.", read),
		}, nil
	}

	var extra []string
	federationCanExchange := false
	for _, id := range got.ClientIDs {
		if id == federationClientID {
			federationCanExchange = true
			continue
		}
		extra = append(extra, id)
	}

	var reasons, messages []string
	if got.FederationClientExists && got.FederationClientPublic {
		reasons = append(reasons, reasonPublicRequester)
		messages = append(messages, fmt.Sprintf("The federation client %q is public.", federationClientID))
	}
	if len(extra) > 0 {
		reasons = append(reasons, reasonExtraRequester)
		messages = append(messages, fmt.Sprintf("Other clients can exchange tokens from identity provider %q: %s.", idpAlias, strings.Join(extra, ", ")))
	}
	switch {
	case !got.FederationClientExists:
		reasons = append(reasons, reasonMissingRequester)
		messages = append(messages, fmt.Sprintf("The federation client %q does not exist in the realm.", federationClientID))
	case !federationCanExchange:
		reasons = append(reasons, reasonMissingRequester)
		messages = append(messages, fmt.Sprintf("The federation client %q cannot exchange tokens from identity provider %q.", federationClientID, idpAlias))
	}

	if len(reasons) == 0 {
		return &pb.CIProviderCondition{
			Type:    conditionBrokerOnlyExchange,
			Status:  conditionStatusTrue,
			Reason:  reasonRestricted,
			Message: fmt.Sprintf("Only the confidential federation client %q can exchange tokens from identity provider %q.", federationClientID, idpAlias),
		}, nil
	}
	return &pb.CIProviderCondition{
		Type:    conditionBrokerOnlyExchange,
		Status:  conditionStatusFalse,
		Reason:  reasons[0],
		Message: strings.Join(messages, " "),
	}, extra
}

// conditionChanged reports whether want differs in status, reason, or message
// from the condition of the same type in current. The condition is written
// only when it changed (PLAT-CITR-21, STD-RCON-02.01).
func conditionChanged(current []*pb.CIProviderCondition, want *pb.CIProviderCondition) bool {
	for _, c := range current {
		if c.GetType() != want.GetType() {
			continue
		}
		return c.GetStatus() != want.GetStatus() || c.GetReason() != want.GetReason() || c.GetMessage() != want.GetMessage()
	}
	return true
}

// BrokerOnlyExchangeFact is the typed result of one broker-only exchange check
// (PLAT-CITR-21): the CIProvider name, the condition status and reason, and
// the IDs of the other clients that can exchange. It carries no token.
type BrokerOnlyExchangeFact struct {
	Provider       string
	Status         string
	Reason         string
	ExtraClientIDs []string
}

// BrokerOnlyExchangeProbe is the domain probe port of the broker-only exchange
// check. Exchange publishes the result of each check; Removed drops the
// result of a deleted CIProvider.
type BrokerOnlyExchangeProbe interface {
	BrokerOnlyExchange(ctx context.Context, fact BrokerOnlyExchangeFact)
	BrokerOnlyExchangeRemoved(ctx context.Context, provider string)
}

// BrokerOnlyExchangeEvent is the structured log event of the fact.
const BrokerOnlyExchangeEvent = "ci.broker_only_exchange"

// BrokerOnlyExchangeObserver publishes the fact as one structured log record
// and sets the gauge hypershell_ci_broker_only_exchange{provider} through
// Record (1 when the condition is True, 0 otherwise). Remove drops the gauge
// series of a deleted provider. A nil function disables that output.
type BrokerOnlyExchangeObserver struct {
	Logger *slog.Logger
	Record func(provider string, restricted bool)
	Remove func(provider string)
}

// BrokerOnlyExchange implements BrokerOnlyExchangeProbe.
func (o BrokerOnlyExchangeObserver) BrokerOnlyExchange(ctx context.Context, fact BrokerOnlyExchangeFact) {
	if fact.Provider == "" {
		return
	}
	if o.Record != nil {
		o.Record(fact.Provider, fact.Status == conditionStatusTrue)
	}
	logger := o.Logger
	if logger == nil {
		logger = slog.Default()
	}
	extra := fact.ExtraClientIDs
	if extra == nil {
		extra = []string{}
	}
	attrs := []any{"event", BrokerOnlyExchangeEvent, "provider", fact.Provider, "status", fact.Status, "reason", fact.Reason, "extra_client_ids", extra}
	if fact.Status == conditionStatusTrue {
		logger.InfoContext(ctx, "CI broker-only exchange check passed", attrs...)
		return
	}
	logger.WarnContext(ctx, "CI broker-only exchange check did not pass", attrs...)
}

// BrokerOnlyExchangeRemoved implements BrokerOnlyExchangeProbe.
func (o BrokerOnlyExchangeObserver) BrokerOnlyExchangeRemoved(_ context.Context, provider string) {
	if o.Remove != nil && provider != "" {
		o.Remove(provider)
	}
}
