package psaidentity

import (
	"context"
	"errors"
	"fmt"

	"github.com/openshift-online/hypershell/components/control-plane/internal/serviceaccountkeycloak"
)

// Condition reasons of IdentityReady, in the order of the PLAT-PSA-29 table.
const (
	ConditionType                 = "IdentityReady"
	ReasonNamespaceUnavailable    = "NamespaceUnavailable"
	ReasonServiceAccountConflict  = "ServiceAccountConflict"
	ReasonServiceAccountPending   = "ServiceAccountPending"
	ReasonIdentityProviderMissing = "IdentityProviderMissing"
	ReasonKeycloakClientPending   = "KeycloakClientPending"
	ReasonDisabled                = "Disabled"
	ReasonReady                   = "Ready"
)

// ErrUnknown marks a failed read: the state is unknown, not absent. The
// reconciler changes no condition and deletes nothing for it (STD-RCON-08).
var ErrUnknown = errors.New("state unknown after a failed read")

// StepError is the outcome of a failed step for one account. Reason is the
// IdentityReady reason it maps to; it is empty when the state is unknown.
type StepError struct {
	Reason  string
	Message string
	Err     error
}

func (e *StepError) Error() string {
	if e.Err != nil {
		return e.Message + ": " + e.Err.Error()
	}
	return e.Message
}

func (e *StepError) Unwrap() error { return e.Err }

// Account is the desired identity of one imported account. The account name is
// deliberately absent: the ID selects every object, and the provisioner and the
// reconciler must give the client the same name (its client ID), so that they
// converge without alternating writes.
type Account struct {
	ID             string
	Enabled        bool
	ExpectedIssuer string
	// DetachedCleanup lets the cleanup of a partial client outlive a cancelled
	// context. The provisioner sets it, so that no partial client stays after a
	// cancelled request (PLAT-PSA-03.02). The reconciler leaves it unset: a
	// replica that lost the lease makes no further write, and the new leader
	// collects the partial client as an orphan (PLAT-PSA-29).
	DetachedCleanup bool
}

// Identity runs the per-account steps that the provisioner and the reconciler
// share, so both converge on one ServiceAccount and one client.
type Identity struct {
	ServiceAccounts *ServiceAccounts
	Keycloak        serviceaccountkeycloak.ImportedIdentityKeycloak
	// ExpectedIssuer is the realm issuer used when Account.ExpectedIssuer is
	// empty (the reconciler path).
	ExpectedIssuer string
	// AccessTokenLifespanSeconds is the access.token.lifespan of the client of
	// every imported account, on the provision and the pass paths. Zero means
	// the default (HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_ACCESS_TOKEN_LIFESPAN_SECONDS,
	// PLAT-PSA-29).
	AccessTokenLifespanSeconds int
}

// Namespace is the namespace of the account ServiceAccounts.
func (i *Identity) Namespace() string { return i.ServiceAccounts.Namespace }

// Ensure applies the ServiceAccount, and only after Kubernetes confirms it
// creates or converges the client. It makes no request to an identity-provider
// endpoint of the Keycloak admin API (PLAT-PSA-29). It returns the converged
// client, or a *StepError.
func (i *Identity) Ensure(ctx context.Context, account Account) (*serviceaccountkeycloak.ImportedClientResult, error) {
	ns := i.Namespace()
	name := ServiceAccountName(account.ID)
	if _, err := i.ServiceAccounts.Ensure(ctx, account.ID); err != nil {
		var conflict *ConflictError
		var mismatch *MismatchError
		switch {
		case errors.As(err, &conflict):
			return nil, &StepError{Reason: ReasonServiceAccountConflict, Message: conflict.Error(), Err: err}
		case errors.As(err, &mismatch):
			// The message names the ServiceAccount and each check that fails,
			// and holds no Secret data (PLAT-PSA-29, ServiceAccountPending). Err
			// stays nil, because the message already is the mismatch.
			return nil, &StepError{Reason: ReasonServiceAccountPending, Message: mismatch.Error()}
		case errors.Is(err, ErrNamespaceUnavailable):
			return nil, &StepError{Reason: ReasonNamespaceUnavailable,
				Message: fmt.Sprintf("namespace %s is missing, or the control plane has no rights in it", ns), Err: err}
		case ctx.Err() != nil, errors.Is(err, ErrUnknown):
			// A failed read leaves the state unknown, not pending.
			return nil, &StepError{Message: "apply ServiceAccount " + ns + "/" + name, Err: errors.Join(ErrUnknown, err)}
		default:
			return nil, &StepError{Reason: ReasonServiceAccountPending,
				Message: fmt.Sprintf("apply ServiceAccount %s/%s failed", ns, name), Err: err}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, &StepError{Message: "converge client " + clientID(account.ID), Err: errors.Join(ErrUnknown, err)}
	}
	// ConvergeImportedClient returns ErrIdentityProviderMissing when Keycloak
	// refuses the client write with an error that names the kubernetes identity
	// provider. It runs after the ServiceAccount step, so that the IdentityReady
	// reason is the first row of the PLAT-PSA-29 table that holds.
	issuer := account.ExpectedIssuer
	if issuer == "" {
		issuer = i.ExpectedIssuer
	}
	result, err := i.Keycloak.ConvergeImportedClient(ctx, serviceaccountkeycloak.ImportedClientSpec{
		AccountID: account.ID, DisplayName: clientID(account.ID), Subject: Subject(ns, account.ID),
		Enabled: account.Enabled, ExpectedIssuer: issuer, DetachedCleanup: account.DetachedCleanup,
		AccessTokenLifespanSeconds: i.AccessTokenLifespanSeconds,
	})
	var remain *serviceaccountkeycloak.DefaultScopesRemainError
	switch {
	case err == nil && result != nil:
		return result, nil
	case err == nil:
		return nil, &StepError{Reason: ReasonKeycloakClientPending,
			Message: "converge client " + clientID(account.ID) + " returned no client"}
	case errors.Is(err, serviceaccountkeycloak.ErrIdentityProviderMissing):
		return nil, &StepError{Reason: ReasonIdentityProviderMissing, Message: IdentityProviderMissingMessage(account.ID), Err: err}
	case errors.Is(err, serviceaccountkeycloak.ErrOriginMismatch):
		return nil, &StepError{Reason: ReasonKeycloakClientPending,
			Message: "client " + clientID(account.ID) + " exists without the imported origin marker", Err: err}
	case errors.As(err, &remain):
		// The scope names are realm configuration, so the message names them
		// (PLAT-PSA-29, Default client scopes).
		return nil, &StepError{Reason: ReasonKeycloakClientPending,
			Message: "converge client " + clientID(account.ID) + " failed: " + remain.Error(), Err: err}
	case errors.Is(err, serviceaccountkeycloak.ErrImportedClientWrite):
		return nil, &StepError{Reason: ReasonKeycloakClientPending,
			Message: "converge client " + clientID(account.ID) + " failed", Err: err}
	default:
		// A failure before any write is a failed read: an unknown state.
		return nil, &StepError{Message: "converge client " + clientID(account.ID), Err: errors.Join(ErrUnknown, err)}
	}
}

// Remove deletes the client, which confirms that it is absent, and only then
// deletes the ServiceAccount. When the client delete fails, the ServiceAccount
// stays.
func (i *Identity) Remove(ctx context.Context, accountID string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("delete client %s: %w", clientID(accountID), err)
	}
	if err := i.Keycloak.DeleteImportedClient(ctx, accountID); err != nil {
		return fmt.Errorf("delete client %s: %w", clientID(accountID), err)
	}
	if err := i.ServiceAccounts.Delete(ctx, accountID); err != nil {
		return err
	}
	return nil
}

func clientID(accountID string) string { return NamePrefix + accountID }

// IdentityProviderMissingMessage is the IdentityReady message of
// IdentityProviderMissing. It names the alias of the realm identity provider.
func IdentityProviderMissingMessage(accountID string) string {
	return "Keycloak refused client " + clientID(accountID) + ": the realm identity provider \"" +
		serviceaccountkeycloak.KubernetesIdentityProviderAlias + "\" (jwt.credential.issuer) is missing or invalid"
}
