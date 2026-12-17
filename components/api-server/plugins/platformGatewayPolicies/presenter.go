package platformGatewayPolicies

import (
	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/pkg/cedar"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api/presenters"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

func presentTarget(t Target) *openapi.PlatformGatewayPolicyTarget {
	out := &openapi.PlatformGatewayPolicyTarget{All: openapi.PtrBool(t.All)}
	if len(t.GatewayIDs) > 0 {
		out.GatewayIds = append([]string{}, t.GatewayIDs...)
	}
	if len(t.Exclude) > 0 {
		out.Exclude = append([]string{}, t.Exclude...)
	}
	return out
}

// convertTarget maps the API target to the model. An absent target or one with
// neither all nor gateway ids means all gateways.
func convertTarget(t *openapi.PlatformGatewayPolicyTarget) Target {
	if t == nil {
		return Target{All: true}
	}
	out := Target{GatewayIDs: t.GatewayIds, Exclude: t.Exclude}
	if t.All != nil {
		out.All = *t.All
	} else {
		out.All = len(t.GatewayIds) == 0
	}
	return out
}

func presentRendered(cedarText string) []openapi.PolicyRenderedRule {
	rules, err := cedar.RenderPolicy(cedarText)
	if err != nil {
		return nil
	}
	out := make([]openapi.PolicyRenderedRule, 0, len(rules))
	for _, r := range rules {
		item := openapi.PolicyRenderedRule{
			Recognized: openapi.PtrBool(r.Recognized),
			Cedar:      openapi.PtrString(r.Cedar),
		}
		if len(r.Summary) > 0 {
			item.Summary = append([]string{}, r.Summary...)
		}
		for _, b := range r.Bounds {
			item.Bounds = append(item.Bounds, openapi.PolicyBound{
				Field:   openapi.PtrString(b.Field),
				Label:   openapi.PtrString(b.Label),
				Op:      openapi.PtrString(b.Op),
				Value:   openapi.PtrInt64(b.Value),
				Display: openapi.PtrString(b.Display),
				Text:    openapi.PtrString(b.Text),
			})
		}
		out = append(out, item)
	}
	return out
}

func presentDiagnostics(ve *cedar.ValidationError) []openapi.PolicyDiagnostic {
	if ve == nil {
		return nil
	}
	out := make([]openapi.PolicyDiagnostic, 0, len(ve.Details))
	for _, d := range ve.Details {
		item := openapi.PolicyDiagnostic{
			Line:      openapi.PtrInt32(int32(d.Line)),
			Statement: openapi.PtrInt32(int32(d.Statement)),
			Message:   openapi.PtrString(d.Message),
		}
		if d.Suggestion != "" {
			item.Suggestion = openapi.PtrString(d.Suggestion)
		}
		out = append(out, item)
	}
	return out
}

// PresentFleetDefaults maps the configured defaults to the API shape.
func PresentFleetDefaults(d FleetDefaults) *openapi.FleetDefaults {
	return &openapi.FleetDefaults{
		CpuRequest:         openapi.PtrString(d.CPURequest),
		CpuLimit:           openapi.PtrString(d.CPULimit),
		MemoryRequest:      openapi.PtrString(d.MemoryRequest),
		MemoryLimit:        openapi.PtrString(d.MemoryLimit),
		CpuRequestMillis:   openapi.PtrInt64(d.Normalized.CPURequestMillis),
		CpuLimitMillis:     openapi.PtrInt64(d.Normalized.CPULimitMillis),
		MemoryRequestBytes: openapi.PtrInt64(d.Normalized.MemoryRequestBytes),
		MemoryLimitBytes:   openapi.PtrInt64(d.Normalized.MemoryLimitBytes),
	}
}

func presentCounts(c FindingCounts) *openapi.PolicyFindingCounts {
	return &openapi.PolicyFindingCounts{
		WouldReject:      openapi.PtrInt32(c.WouldReject),
		WouldAddDefaults: openapi.PtrInt32(c.WouldAddDefaults),
	}
}

// policyView carries the read-time facts a presented policy needs.
type policyView struct {
	globalMode    string
	validation    *cedar.ValidationError
	counts24h     FindingCounts
	rollout       *RolloutCounts
	includeTarget bool
}

// PresentPolicy maps a stored policy to the API shape with its effective mode,
// rendered rules, validation result, rollout counts, and 24-hour counts.
func PresentPolicy(p *PlatformGatewayPolicy, v policyView) openapi.PlatformGatewayPolicy {
	reference := presenters.PresentReference(p.ID, p)
	out := openapi.PlatformGatewayPolicy{
		Id:               reference.Id,
		Kind:             reference.Kind,
		Href:             reference.Href,
		CreatedAt:        openapi.PtrTime(p.CreatedAt),
		UpdatedAt:        openapi.PtrTime(p.UpdatedAt),
		Name:             p.Name,
		Description:      openapi.PtrString(p.Description),
		EnforcementMode:  openapi.PtrString(p.EnforcementMode),
		EffectiveMode:    openapi.PtrString(EffectiveMode(v.globalMode, p.EnforcementMode)),
		UserMessage:      openapi.PtrString(p.UserMessage),
		DocumentationUrl: openapi.PtrString(p.DocumentationUrl),
		Cedar:            p.Cedar,
		BuiltIn:          openapi.PtrBool(p.BuiltIn),
		Rendered:         presentRendered(p.Cedar),
	}
	if v.includeTarget {
		if t, err := DecodeTarget(p.Target); err == nil {
			out.Target = presentTarget(t)
		}
	}
	status := &openapi.PlatformGatewayPolicyStatus{
		Validation: &openapi.PlatformGatewayPolicyValidation{
			Valid:         openapi.PtrBool(v.validation == nil),
			SchemaVersion: openapi.PtrString(cedar.SchemaVersion),
			Diagnostics:   presentDiagnostics(v.validation),
		},
		FindingsLast24h: presentCounts(v.counts24h),
	}
	if v.rollout != nil {
		// Server-computed counts over live gateways; the representation
		// carries no per-gateway entries (PLAT-PGP-01.03, STD-API-01).
		status.Rollout = &openapi.PlatformGatewayPolicyStatusRollout{
			Applied:     openapi.PtrInt32(v.rollout.Applied),
			Pending:     openapi.PtrInt32(v.rollout.Pending),
			Unsupported: openapi.PtrInt32(v.rollout.Unsupported),
			Total:       openapi.PtrInt32(v.rollout.Total()),
		}
	}
	out.Status = status
	return out
}

// presentGatewayStatus maps one rollout entry to a row of the policy gateways
// sub-collection (PLAT-PGP-23). gateway_name is present only when the caller
// may read the gateway (SEC-RBAC-30).
func presentGatewayStatus(g GatewayStatus) openapi.PlatformGatewayPolicyGatewayStatus {
	out := openapi.PlatformGatewayPolicyGatewayStatus{
		GatewayId:                openapi.PtrString(g.GatewayID),
		Condition:                openapi.PtrString(g.Condition),
		WouldReject24h:           openapi.PtrInt32(g.WouldReject24h),
		NonCompliantSandboxCount: openapi.PtrInt32(g.NonCompliantSandboxCount),
	}
	if g.GatewayName != nil {
		out.GatewayName = openapi.PtrString(*g.GatewayName)
	}
	if g.UpdatedAt != nil {
		out.UpdatedAt = openapi.PtrTime(g.UpdatedAt.UTC())
	}
	if g.Revision != "" {
		out.Revision = openapi.PtrString(g.Revision)
	}
	if g.AppliedRevision != "" {
		out.AppliedRevision = openapi.PtrString(g.AppliedRevision)
	}
	if g.EffectiveMode != "" {
		out.EffectiveMode = openapi.PtrString(g.EffectiveMode)
	}
	if g.Message != "" {
		out.Message = openapi.PtrString(g.Message)
	}
	if len(g.NonCompliantSandboxes) > 0 {
		out.NonCompliantSandboxes = append([]string{}, g.NonCompliantSandboxes...)
	}
	if g.ObservedAt != nil {
		out.ObservedAt = openapi.PtrTime(g.ObservedAt.UTC())
	}
	return out
}

func presentGatewayList(items []GatewayStatus, page int, total int64) openapi.PlatformGatewayPolicyGatewayList {
	kind := "PlatformGatewayPolicyGatewayList"
	out := openapi.PlatformGatewayPolicyGatewayList{
		Kind:  &kind,
		Page:  openapi.PtrInt32(int32(page)),
		Size:  openapi.PtrInt32(int32(len(items))),
		Total: openapi.PtrInt32(int32(total)),
		Items: []openapi.PlatformGatewayPolicyGatewayStatus{},
	}
	for _, g := range items {
		out.Items = append(out.Items, presentGatewayStatus(g))
	}
	return out
}

// presentImpact maps the enforcement impact summary (PLAT-PGP-24).
func presentImpact(e EnforcementImpact) openapi.PolicyEnforcementImpact {
	out := openapi.PolicyEnforcementImpact{
		Kind:                openapi.PtrString("PolicyEnforcementImpact"),
		Gateways:            openapi.PtrInt32(e.Gateways),
		AffectedGateways:    openapi.PtrInt32(e.AffectedGateways),
		PendingGateways:     openapi.PtrInt32(e.PendingGateways),
		UnsupportedGateways: openapi.PtrInt32(e.UnsupportedGateways),
		WouldReject24h:      openapi.PtrInt32(e.WouldReject24h),
		WouldAddDefaults24h: openapi.PtrInt32(e.WouldAddDefaults24h),
		TopGateways:         []openapi.PolicyImpactGateway{},
	}
	for _, g := range e.TopGateways {
		item := openapi.PolicyImpactGateway{
			GatewayId:      openapi.PtrString(g.GatewayID),
			WouldReject24h: openapi.PtrInt32(g.WouldReject24h),
		}
		if g.GatewayName != nil {
			item.GatewayName = openapi.PtrString(*g.GatewayName)
		}
		if g.Condition != "" {
			item.Condition = openapi.PtrString(g.Condition)
		}
		if g.Message != "" {
			item.Message = openapi.PtrString(g.Message)
		}
		out.TopGateways = append(out.TopGateways, item)
	}
	return out
}

// PresentFinding maps a stored finding to the API shape.
func PresentFinding(f Finding) openapi.PolicyAuditFinding {
	out := openapi.PolicyAuditFinding{
		Id:               openapi.PtrString(f.ID),
		OccurredAt:       openapi.PtrTime(f.OccurredAt),
		GatewayId:        openapi.PtrString(f.GatewayID),
		PolicyNames:      append([]string{}, f.PolicyNames...),
		BundleRevision:   openapi.PtrString(f.BundleRevision),
		PrincipalSubject: openapi.PtrString(f.PrincipalSubject),
		Operation:        openapi.PtrString(f.Operation),
		Outcome:          openapi.PtrString(f.Outcome),
	}
	if f.RequestSummary != nil {
		summary := make(map[string]int64, len(f.RequestSummary))
		for k, v := range f.RequestSummary {
			summary[k] = v
		}
		out.RequestSummary = &summary
	}
	return out
}

// PresentSettings maps the settings singleton, including the accepted fleet
// defaults and the refusal reason, which are server-populated (PLAT-PGP-08).
func PresentSettings(s *PolicySettings) (openapi.PlatformPolicySettings, *errors.ServiceError) {
	out := openapi.PlatformPolicySettings{
		Kind:          openapi.PtrString("PlatformPolicySettings"),
		Mode:          openapi.PtrString(s.Mode),
		SchemaVersion: openapi.PtrString(cedar.SchemaVersion),
	}
	if d, ok := s.AcceptedDefaults(); ok {
		normalized, err := cedar.ParseDefaults(d.CPURequest, d.CPULimit, d.MemoryRequest, d.MemoryLimit)
		if err != nil {
			return openapi.PlatformPolicySettings{}, errors.GeneralError("stored fleet defaults are invalid: %s", err)
		}
		d.Normalized = normalized
		out.Defaults = presentSettingsDefaults(d)
	}
	if s.DefaultsAcceptedAt != nil {
		out.DefaultsAcceptedAt = openapi.PtrTime(*s.DefaultsAcceptedAt)
	}
	if s.DefaultsRefusal != "" {
		out.DefaultsRefusal = openapi.PtrString(s.DefaultsRefusal)
	}
	if !s.UpdatedAt.IsZero() {
		out.UpdatedAt = openapi.PtrTime(s.UpdatedAt)
	}
	if s.UpdatedBy != "" {
		out.UpdatedBy = openapi.PtrString(s.UpdatedBy)
	}
	return out, nil
}

func presentSettingsDefaults(d FleetDefaults) *openapi.PlatformPolicySettingsDefaults {
	f := PresentFleetDefaults(d)
	return &openapi.PlatformPolicySettingsDefaults{
		CpuRequest:         f.CpuRequest,
		CpuLimit:           f.CpuLimit,
		MemoryRequest:      f.MemoryRequest,
		MemoryLimit:        f.MemoryLimit,
		CpuRequestMillis:   f.CpuRequestMillis,
		CpuLimitMillis:     f.CpuLimitMillis,
		MemoryRequestBytes: f.MemoryRequestBytes,
		MemoryLimitBytes:   f.MemoryLimitBytes,
	}
}
