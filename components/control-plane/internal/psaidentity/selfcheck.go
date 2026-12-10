package psaidentity

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// Reasons of the namespace self-check (#1294 Decision 24). They come before
// every per-account reason except NamespaceMissing in the IdentityReady table.
const (
	ReasonRBACDrift               = "RBACDrift"
	ReasonNamespaceHardeningDrift = "NamespaceHardeningDrift"
	// ReasonNotConfigured is reported when
	// HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE is unset (#1294 Decision 25).
	ReasonNotConfigured = "NotConfigured"
)

// Names of the namespace hardening objects that the deployment configuration
// provides (PLAT-PSA-29, "Deployment configuration").
const (
	ResourceQuotaName = "no-pods"
	NetworkPolicyName = "default-deny"
)

// Check names of the hypershell_psa_namespace_drift{check} metric.
const (
	CheckSelfRules     = "self_rules"
	CheckGroupAccess   = "group_access"
	CheckResourceQuota = "resource_quota"
	CheckNetworkPolicy = "network_policy"
)

// AllChecks lists every check, in evaluation order.
var AllChecks = []string{CheckSelfRules, CheckGroupAccess, CheckResourceQuota, CheckNetworkPolicy}

// requiredServiceAccountVerbs are exactly the rights the control plane needs on
// serviceaccounts in the namespace.
var requiredServiceAccountVerbs = []string{"create", "delete", "get", "list", "patch", "watch"}

// forbiddenResources are resources on which the control plane must have no
// right in the namespace, with their API group.
var forbiddenResources = []struct{ group, resource string }{
	{"", "serviceaccounts/token"},
	{"", "secrets"},
	{"", "pods"},
	{"rbac.authorization.k8s.io", "roles"},
	{"rbac.authorization.k8s.io", "rolebindings"},
}

// broadGroups must not be able to mint tokens or write ServiceAccounts in the
// namespace.
var broadGroups = []string{"system:authenticated", "system:unauthenticated", "system:serviceaccounts"}

// groupActions are the actions that no broad group may hold.
var groupActions = []struct{ verb, resource, subresource string }{
	{"create", "serviceaccounts", "token"},
	{"create", "serviceaccounts", ""},
	{"patch", "serviceaccounts", ""},
}

// DriftResult is the outcome of one complete namespace self-check.
type DriftResult struct {
	// Reason is empty when every check passed, else ReasonRBACDrift or
	// ReasonNamespaceHardeningDrift (RBAC drift wins when both hold).
	Reason string
	// Message names each right or object that does not match.
	Message string
	// Drift has one entry per check: true when that check found drift.
	Drift map[string]bool
}

// OK reports whether every check passed.
func (r DriftResult) OK() bool { return r.Reason == "" }

// DriftObserver receives the typed facts of the namespace self-check: one call
// per check and pass. Implementations publish the domain-probe fact and the
// hypershell_psa_namespace_drift{check} metric.
type DriftObserver interface {
	NamespaceDrift(ctx context.Context, check string, drift bool, message string)
}

// NamespaceChecker runs the self-check of the account namespace: a
// SelfSubjectRulesReview for the exact rights of the control plane,
// SubjectAccessReviews for the broad groups, and a get of the quota and the
// network policy (#1294 Decision 24, PLAT-PSA-29).
type NamespaceChecker struct {
	Kube      kubernetes.Interface
	Namespace string
	Observer  DriftObserver
}

// Check runs every check once. An error means at least one check could not be
// evaluated (a failed read, STD-RCON-08): the caller keeps the last result. A
// Forbidden answer is not an error: a right that the check needs and does not
// have is drift, so the check fails closed.
func (c *NamespaceChecker) Check(ctx context.Context) (DriftResult, error) {
	result := DriftResult{Drift: map[string]bool{}}
	var rbac, hardening []string
	var errs []error
	record := func(check string, problems []string, err error) {
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", check, err))
			return
		}
		result.Drift[check] = len(problems) > 0
		if c.Observer != nil {
			c.Observer.NamespaceDrift(ctx, check, len(problems) > 0, strings.Join(problems, "; "))
		}
	}
	problems, err := c.checkSelfRules(ctx)
	record(CheckSelfRules, problems, err)
	rbac = append(rbac, problems...)
	problems, err = c.checkGroups(ctx)
	record(CheckGroupAccess, problems, err)
	rbac = append(rbac, problems...)
	problems, err = c.checkQuota(ctx)
	record(CheckResourceQuota, problems, err)
	hardening = append(hardening, problems...)
	problems, err = c.checkNetworkPolicy(ctx)
	record(CheckNetworkPolicy, problems, err)
	hardening = append(hardening, problems...)
	if len(errs) > 0 {
		return DriftResult{}, errors.Join(errs...)
	}
	switch {
	case len(rbac) > 0:
		result.Reason = ReasonRBACDrift
		result.Message = fmt.Sprintf("RBAC drift in namespace %s: %s", c.Namespace, strings.Join(rbac, "; "))
	case len(hardening) > 0:
		result.Reason = ReasonNamespaceHardeningDrift
		result.Message = fmt.Sprintf("namespace hardening drift in %s: %s", c.Namespace, strings.Join(hardening, "; "))
	}
	return result, nil
}

// checkSelfRules compares the control plane's own rights in the namespace with
// the exact set: serviceaccounts get, list, watch, create, patch, delete, and no
// right on serviceaccounts/token, secrets, pods, roles, rolebindings, or *.
func (c *NamespaceChecker) checkSelfRules(ctx context.Context) ([]string, error) {
	review, err := c.Kube.AuthorizationV1().SelfSubjectRulesReviews().Create(ctx, &authorizationv1.SelfSubjectRulesReview{
		Spec: authorizationv1.SelfSubjectRulesReviewSpec{Namespace: c.Namespace},
	}, metav1.CreateOptions{})
	if apierrors.IsForbidden(err) {
		return []string{"SelfSubjectRulesReview is forbidden"}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("SelfSubjectRulesReview: %w", err)
	}
	return EvaluateRules(review.Status), nil
}

// EvaluateRules returns one problem for each right in status that differs from
// the exact set. An incomplete review cannot prove the exact set, so it fails
// closed.
func EvaluateRules(status authorizationv1.SubjectRulesReviewStatus) []string {
	var problems []string
	if status.Incomplete {
		problems = append(problems, "the rules review is incomplete: "+status.EvaluationError)
	}
	verbs := map[string]bool{}
	forbidden := map[string]bool{}
	for _, rule := range status.ResourceRules {
		if slices.Contains(rule.Resources, "*") {
			problems = append(problems, fmt.Sprintf("wildcard resource right %v on groups %v", rule.Verbs, rule.APIGroups))
		}
		// A "*" verb on serviceaccounts is reported as an extra verb below,
		// and any verb on a forbidden resource as a right on it.
		if ruleMatches(rule, "", "serviceaccounts") {
			for _, verb := range rule.Verbs {
				verbs[verb] = true
			}
		}
		for _, f := range forbiddenResources {
			if ruleMatches(rule, f.group, f.resource) {
				forbidden[f.resource] = true
			}
		}
	}
	for _, f := range forbiddenResources {
		if forbidden[f.resource] {
			problems = append(problems, "right on "+f.resource)
		}
	}
	var extra, missing []string
	for verb := range verbs {
		if !slices.Contains(requiredServiceAccountVerbs, verb) {
			extra = append(extra, verb)
		}
	}
	for _, verb := range requiredServiceAccountVerbs {
		if !verbs[verb] && !verbs["*"] {
			missing = append(missing, verb)
		}
	}
	sort.Strings(extra)
	if len(extra) > 0 {
		problems = append(problems, "extra verbs on serviceaccounts: "+strings.Join(extra, ","))
	}
	if len(missing) > 0 {
		problems = append(problems, "missing verbs on serviceaccounts: "+strings.Join(missing, ","))
	}
	return dedupe(problems)
}

// ruleMatches reports whether rule grants something on resource in group.
func ruleMatches(rule authorizationv1.ResourceRule, group, resource string) bool {
	groupOK := slices.Contains(rule.APIGroups, group) || slices.Contains(rule.APIGroups, "*")
	resourceOK := slices.Contains(rule.Resources, resource) || slices.Contains(rule.Resources, "*")
	if !resourceOK && strings.Contains(resource, "/") {
		// serviceaccounts/* also covers serviceaccounts/token.
		parent := strings.SplitN(resource, "/", 2)[0]
		resourceOK = slices.Contains(rule.Resources, parent+"/*")
	}
	return groupOK && resourceOK && len(rule.Verbs) > 0
}

// checkGroups runs one SubjectAccessReview per broad group and action. Any
// allowed action is drift.
func (c *NamespaceChecker) checkGroups(ctx context.Context) ([]string, error) {
	var problems []string
	for _, group := range broadGroups {
		for _, action := range groupActions {
			review, err := c.Kube.AuthorizationV1().SubjectAccessReviews().Create(ctx, &authorizationv1.SubjectAccessReview{
				Spec: authorizationv1.SubjectAccessReviewSpec{
					Groups: []string{group},
					ResourceAttributes: &authorizationv1.ResourceAttributes{
						Namespace: c.Namespace, Verb: action.verb, Resource: action.resource, Subresource: action.subresource,
					},
				},
			}, metav1.CreateOptions{})
			if apierrors.IsForbidden(err) {
				return []string{"SubjectAccessReview is forbidden: the control plane needs create on subjectaccessreviews"}, nil
			}
			if err != nil {
				return nil, fmt.Errorf("SubjectAccessReview for %s: %w", group, err)
			}
			if review.Status.Allowed {
				resource := action.resource
				if action.subresource != "" {
					resource += "/" + action.subresource
				}
				problems = append(problems, fmt.Sprintf("group %s can %s %s", group, action.verb, resource))
			}
		}
	}
	return problems, nil
}

// checkQuota requires the ResourceQuota no-pods with a hard pods limit of 0.
func (c *NamespaceChecker) checkQuota(ctx context.Context) ([]string, error) {
	quota, err := c.Kube.CoreV1().ResourceQuotas(c.Namespace).Get(ctx, ResourceQuotaName, metav1.GetOptions{})
	switch {
	case apierrors.IsNotFound(err):
		return []string{"ResourceQuota " + ResourceQuotaName + " is missing"}, nil
	case apierrors.IsForbidden(err):
		return []string{"get ResourceQuota " + ResourceQuotaName + " is forbidden"}, nil
	case err != nil:
		return nil, fmt.Errorf("get ResourceQuota %s: %w", ResourceQuotaName, err)
	}
	pods, ok := quota.Spec.Hard[corev1.ResourcePods]
	if !ok || pods.Cmp(resource.MustParse("0")) != 0 {
		return []string{"ResourceQuota " + ResourceQuotaName + " does not set pods to 0"}, nil
	}
	return nil, nil
}

// checkNetworkPolicy requires the NetworkPolicy default-deny: an empty pod
// selector, the Ingress and Egress policy types, and no rule.
func (c *NamespaceChecker) checkNetworkPolicy(ctx context.Context) ([]string, error) {
	policy, err := c.Kube.NetworkingV1().NetworkPolicies(c.Namespace).Get(ctx, NetworkPolicyName, metav1.GetOptions{})
	switch {
	case apierrors.IsNotFound(err):
		return []string{"NetworkPolicy " + NetworkPolicyName + " is missing"}, nil
	case apierrors.IsForbidden(err):
		return []string{"get NetworkPolicy " + NetworkPolicyName + " is forbidden"}, nil
	case err != nil:
		return nil, fmt.Errorf("get NetworkPolicy %s: %w", NetworkPolicyName, err)
	}
	if !DefaultDeny(policy) {
		return []string{"NetworkPolicy " + NetworkPolicyName + " is not default deny"}, nil
	}
	return nil, nil
}

// DefaultDeny reports whether policy selects every pod and denies all ingress
// and egress.
func DefaultDeny(policy *networkingv1.NetworkPolicy) bool {
	if len(policy.Spec.PodSelector.MatchLabels) > 0 || len(policy.Spec.PodSelector.MatchExpressions) > 0 {
		return false
	}
	if len(policy.Spec.Ingress) > 0 || len(policy.Spec.Egress) > 0 {
		return false
	}
	return slices.Contains(policy.Spec.PolicyTypes, networkingv1.PolicyTypeIngress) &&
		slices.Contains(policy.Spec.PolicyTypes, networkingv1.PolicyTypeEgress)
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	out := in[:0]
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// namespaceGuard holds the last complete self-check result. Before the first
// complete check the state is unknown, and no account is reported Ready.
type namespaceGuard struct {
	mu      sync.Mutex
	checker *NamespaceChecker
	known   bool
	result  DriftResult
	logger  *slog.Logger
	// lastTry is when a check last started; retryAfter throttles the checks
	// that knownOrRefresh runs before the first complete check.
	lastTry    time.Time
	retryAfter time.Duration
	refreshMu  sync.Mutex
}

// knownOrRefresh returns the last complete result. Before the first complete
// check it runs the check again, at most once per retry interval, so a failed
// check at start does not wait for the next full pass.
func (g *namespaceGuard) knownOrRefresh(ctx context.Context) (DriftResult, bool) {
	if result, known := g.state(); known {
		return result, true
	}
	g.refreshMu.Lock()
	defer g.refreshMu.Unlock()
	if result, known := g.state(); known {
		return result, true
	}
	g.mu.Lock()
	retry := g.retryAfter
	if retry == 0 {
		retry = 5 * time.Second
	}
	due := time.Since(g.lastTry) >= retry
	g.mu.Unlock()
	if due {
		g.refresh(ctx)
	}
	return g.state()
}

// refresh runs the check. A failed check keeps the last result (STD-RCON-08).
// It returns true when the result changed.
func (g *namespaceGuard) refresh(ctx context.Context) bool {
	g.mu.Lock()
	g.lastTry = time.Now()
	g.mu.Unlock()
	result, err := g.checker.Check(ctx)
	if err != nil {
		g.logger.WarnContext(ctx, "Platform service-account namespace self-check failed; keeping the last result", "error", err)
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	changed := !g.known || g.result.Reason != result.Reason || g.result.Message != result.Message
	g.known, g.result = true, result
	return changed
}

// state returns the last complete result and whether one exists.
func (g *namespaceGuard) state() (DriftResult, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.result, g.known
}

// ProbeObserver publishes each self-check fact as a structured log record
// (event psa.namespace_drift) and as the hypershell_psa_namespace_drift{check}
// gauge.
type ProbeObserver struct {
	Logger *slog.Logger
	// Record emits the gauge; nil disables it.
	Record func(ctx context.Context, check string, drift bool)
}

// NamespaceDrift implements DriftObserver.
func (p ProbeObserver) NamespaceDrift(ctx context.Context, check string, drift bool, message string) {
	if p.Record != nil {
		p.Record(ctx, check, drift)
	}
	logger := p.Logger
	if logger == nil {
		logger = slog.Default()
	}
	if drift {
		logger.WarnContext(ctx, "Platform service-account namespace drift", "event", "psa.namespace_drift", "check", check, "drift", true, "detail", message)
		return
	}
	logger.DebugContext(ctx, "Platform service-account namespace check passed", "event", "psa.namespace_drift", "check", check, "drift", false)
}
