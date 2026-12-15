package apps

import (
	"context"
	"log/slog"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"google.golang.org/grpc"
)

// Stable exposure reason codes (OSG-SVCX-02, OSG-SVCX-21).
const (
	ReasonIngressNotConfigured  = "application_ingress_not_configured"
	ReasonGatewayNotConfigured  = "application_gateway_not_configured"
	ReasonTLSNotApproved        = "tls_enforcement_not_approved"
	ReasonRoutesPending         = "application_routes_pending"
	ReasonEvaluationPending     = "evaluation_pending"
	defaultApplicationNamespace = "openshift-ingress"
	defaultApplicationListener  = "https"
)

// IngressGate checks the OSG-SVCX-21 configuration gates and returns the
// reason code of the first unmet gate, or "" when every configured gate is
// met. Exposure stays unavailable and no application resource is created
// while a gate is unmet; an empty support approval for the custom TLS
// enforcement configuration is an unmet gate (OSG-SVCX-21.02).
func IngressGate(cfg Config) string {
	switch {
	case cfg.Domain == "":
		return ReasonIngressNotConfigured
	case cfg.GatewayName == "":
		return ReasonGatewayNotConfigured
	case cfg.TLSEnforcementApproval == "":
		return ReasonTLSNotApproved
	}
	return ""
}

func (cfg *Config) applyIngressDefaults() {
	if cfg.GatewayNamespace == "" {
		cfg.GatewayNamespace = defaultApplicationNamespace
	}
	if cfg.ListenerName == "" {
		cfg.ListenerName = defaultApplicationListener
	}
}

// exposureObservation is the state the controller reports for one gateway
// given the stored setting and the unmet gate, if any. It never reports
// enabled: routes are served only through the application Gateway once its
// controls are verified (OSG-SVCX-25).
func exposureObservation(desired *bool, gate string) (string, string) {
	switch {
	case desired == nil && gate != "":
		return "not_evaluated", gate
	case desired == nil:
		return "not_evaluated", ReasonEvaluationPending
	case !*desired:
		return "disabled", ""
	case gate != "":
		return "unavailable", gate
	}
	return "enabling", ReasonRoutesPending
}

// report keeps every managed gateway on this cluster informed of its
// exposure state: unavailable while an ingress gate is unmet, otherwise
// pending application routes. It discovers nothing, creates no Kubernetes or
// identity-provider resource, and acknowledges each exposure generation it
// has evaluated.
func report(ctx context.Context, conn grpc.ClientConnInterface, clusterID, gate string) error {
	client := pb.NewGatewayServiceClient(conn)
	tick := time.NewTicker(8 * time.Second)
	defer tick.Stop()
	if gate != "" {
		slog.InfoContext(ctx, "Sandbox service exposure unavailable", "reason", gate)
	} else {
		slog.InfoContext(ctx, "Sandbox service exposure waiting for application routes", "reason", ReasonRoutesPending)
	}
	for {
		for page := int32(1); ctx.Err() == nil; page++ {
			call, cancel := context.WithTimeout(ctx, 8*time.Second)
			list, err := client.ListGateways(call, &pb.ListGatewaysRequest{Page: page, Size: 100, ClusterId: &clusterID})
			cancel()
			if err != nil {
				slog.WarnContext(ctx, "List gateways for service exposure failed", "error", err)
				break
			}
			for _, gw := range list.Items {
				if gw.GetClusterId() != clusterID || gw.GetWorkspaceMode() != "managed" {
					continue
				}
				// The API server latches the acknowledged generation, so a
				// list read that is older than a concurrent change only
				// leaves that change pending.
				req := &pb.SyncServicesRequest{Namespace: gw.GetNamespace(), ObservedExposureGeneration: gw.GetServiceExposureGeneration()}
				req.ExposureState, req.ExposureReason = exposureObservation(gw.ServiceDiscoveryEnabled, gate)
				call, cancel := context.WithTimeout(ctx, 4*time.Second)
				_, err := client.SyncServices(call, req)
				cancel()
				if err != nil {
					slog.WarnContext(ctx, "Service exposure report failed", "namespace", gw.GetNamespace(), "error", err)
				}
			}
			if len(list.Items) < 100 {
				break
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}
