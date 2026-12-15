package apps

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
// on the direct path given the stored setting and the unmet gate or control,
// if any. It never reports enabled: the route reconcile reports enabled only
// after the application Gateway controls are confirmed (OSG-SVCX-25).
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
