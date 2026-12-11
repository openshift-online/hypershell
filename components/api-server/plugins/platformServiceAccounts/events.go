package platformServiceAccounts

import (
	"context"
	"fmt"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	trexerrors "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

// EventSource is the api.Event source of a change of an imported account.
// WatchImportedPlatformServiceAccounts streams these events (PLAT-PSA-29).
const EventSource = "PlatformServiceAccounts"

// EventPublisher records a change event. services.EventService implements
// it; the event table's notification feeds the gRPC event broker.
type EventPublisher interface {
	Create(ctx context.Context, event *api.Event) (*api.Event, *trexerrors.ServiceError)
}

// publishImported records a change event of an imported account. A
// REST-created account has no identity reconciler, so its writes record no
// event. A failed event write fails the request. Inside a request transaction
// the change and its event commit together; outside one (the background
// reconcile loop) the change may commit without its event, and the next full
// pass of the identity reconciler repairs the missed event.
func publishImported(ctx context.Context, events EventPublisher, account *PlatformServiceAccount, eventType api.EventType) error {
	if events == nil || account == nil || !account.IsImported() {
		return nil
	}
	if _, svcErr := events.Create(ctx, &api.Event{Source: EventSource, SourceID: account.ID, EventType: eventType}); svcErr != nil {
		err := fmt.Errorf("record %s event of platform service account %s: %w", eventType, account.ID, svcErr)
		db.MarkForRollback(ctx, err)
		return err
	}
	return nil
}
