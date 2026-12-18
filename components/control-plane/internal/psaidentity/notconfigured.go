package psaidentity

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watchframe"
)

// NotConfiguredMessage is the IdentityReady message of every imported account
// while HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE is unset.
const NotConfiguredMessage = "the account identity is not configured: " + NamespaceSetting + " is unset on the control plane"

// NotConfiguredReporter reports IdentityReady=False with reason NotConfigured
// for every imported account when the account namespace is unset (#1294
// Decision 25). It makes no Keycloak or Kubernetes call and writes only the
// condition, only when it differs, so it needs no leader election: every
// replica writes the same value. It never replaces a condition with another
// reason: that condition comes from a control plane that has the namespace
// setting (the hub), and replacing it would make the two writers flip the
// condition forever.
type NotConfiguredReporter struct {
	API    IdentityAPI
	Resync time.Duration
	Logger *slog.Logger
	// Retry is the initial backoff of a broken watch stream.
	Retry time.Duration
}

// Run lists and watches the imported accounts until ctx ends.
func (n *NotConfiguredReporter) Run(ctx context.Context) {
	logger := n.Logger
	if logger == nil {
		logger = slog.Default()
	}
	resync, retry := n.Resync, n.Retry
	if resync <= 0 {
		resync = 10 * time.Minute
	}
	if retry <= 0 {
		retry = time.Second
	}
	go func() {
		ticker := time.NewTicker(resync)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := n.Pass(ctx); err != nil && ctx.Err() == nil {
					logger.WarnContext(ctx, "Platform service-account identity: NotConfigured pass failed", "error", err)
				}
			}
		}
	}()
	backoff := retry
	for ctx.Err() == nil {
		err := n.watchOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		logger.WarnContext(ctx, "Platform service-account identity: NotConfigured watch ended; re-establishing", "error", err, "backoff", backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < time.Minute {
			backoff *= 2
		}
	}
}

func (n *NotConfiguredReporter) watchOnce(ctx context.Context) error {
	stream, err := n.API.WatchImportedPlatformServiceAccounts(watchframe.OptIn(ctx), &pb.WatchImportedPlatformServiceAccountsRequest{})
	if err != nil {
		return fmt.Errorf("open watch: %w", err)
	}
	if err := n.Pass(ctx); err != nil {
		return err
	}
	for {
		event, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return errors.New("watch stream closed")
		}
		if err != nil {
			return fmt.Errorf("receive watch event: %w", err)
		}
		// A heartbeat or an unknown frame reports nothing (CTRL-WHB-07, CTRL-WHB-08).
		if !watchframe.Admit(ctx, n.Logger, "ImportedPlatformServiceAccount", event.GetType(), event.GetResourceId()) {
			continue
		}
		if event.GetType() == pb.EventType_EVENT_TYPE_DELETED {
			continue
		}
		if err := n.report(ctx, event.GetAccount()); err != nil {
			return err
		}
	}
}

// Pass reports every listed account whose condition differs. It collects the
// failure of each account and returns them together.
func (n *NotConfiguredReporter) Pass(ctx context.Context) error {
	var errs []error
	for page := int32(1); ; page++ {
		resp, err := n.API.ListImportedPlatformServiceAccounts(ctx, &pb.ListImportedPlatformServiceAccountsRequest{Page: page, Size: listPageSize})
		if err != nil {
			return errors.Join(append(errs, fmt.Errorf("list imported platform service accounts page %d: %w", page, err))...)
		}
		for _, account := range resp.GetItems() {
			if err := n.report(ctx, account); err != nil {
				errs = append(errs, err)
			}
		}
		total := resp.GetMetadata().GetTotal()
		if len(resp.GetItems()) == 0 || len(resp.GetItems()) < listPageSize || (total > 0 && int64(page)*listPageSize >= int64(total)) {
			return errors.Join(errs...)
		}
	}
}

func (n *NotConfiguredReporter) report(ctx context.Context, account *pb.ImportedPlatformServiceAccount) error {
	if account == nil || account.GetId() == "" || account.GetStatus() == statusDeleting {
		return nil
	}
	condition := newCondition("False", ReasonNotConfigured, NotConfiguredMessage, account.GetGeneration())
	if !conditionChanged(account, condition) || ownedByAnotherWriter(account) {
		return nil
	}
	if _, err := n.API.ReportPlatformServiceAccountIdentity(ctx, &pb.ReportPlatformServiceAccountIdentityRequest{
		Id: account.GetId(), Condition: condition,
	}); err != nil {
		return fmt.Errorf("report NotConfigured for %s: %w", account.GetId(), err)
	}
	return nil
}

// ownedByAnotherWriter reports whether the account carries an IdentityReady
// condition with a reason other than NotConfigured.
func ownedByAnotherWriter(account *pb.ImportedPlatformServiceAccount) bool {
	for _, c := range account.GetConditions() {
		if c.GetType() == ConditionType {
			return c.GetReason() != ReasonNotConfigured
		}
	}
	return false
}
