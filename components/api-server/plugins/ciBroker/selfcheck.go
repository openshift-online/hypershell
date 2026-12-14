package ciBroker

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"
)

// ResourceRule is one resource rule of a SelfSubjectRulesReview answer.
type ResourceRule struct {
	Verbs         []string `json:"verbs"`
	APIGroups     []string `json:"apiGroups"`
	Resources     []string `json:"resources"`
	ResourceNames []string `json:"resourceNames"`
}

// RulesReviewer sends a SelfSubjectRulesReview (PLAT-CITR-25). incomplete
// is the review's status.incomplete.
type RulesReviewer interface {
	RulesReview(ctx context.Context, namespace string) (rules []ResourceRule, incomplete bool, err error)
}

// ErrRulesReviewForbidden is a Forbidden answer to the review, which is
// drift (PLAT-CITR-25).
var ErrRulesReviewForbidden = errors.New("SelfSubjectRulesReview answered 403 Forbidden")

// Results of the namespace self-check (PLAT-CITR-25).
const (
	RightsMatch   = "match"
	RightsDrift   = "drift"
	RightsUnknown = "unknown"
)

// RightsFact is the fact of one namespace self-check. It never carries a
// token.
type RightsFact struct {
	Namespace  string
	Result     string
	Missing    []string
	Forbidden  []string
	Incomplete bool
}

// RightsProbe receives one fact for each namespace self-check.
type RightsProbe interface {
	NamespaceRights(ctx context.Context, fact RightsFact)
}

type right struct {
	verb, group, resource string
}

func (r right) String() string { return r.verb + " " + r.resource }

var (
	requiredRight   = right{"create", "", "serviceaccounts/token"}
	forbiddenRights = []right{
		{"create", "", "pods"},
		{"create", "", "secrets"},
		{"create", "rbac.authorization.k8s.io", "roles"},
		{"create", "rbac.authorization.k8s.io", "rolebindings"},
		{"get", "", "secrets"},
		{"list", "", "secrets"},
		{"update", "", "serviceaccounts"},
		{"patch", "", "serviceaccounts"},
	}
)

func covers(values []string, want string) bool {
	for _, v := range values {
		if v == "*" || v == want {
			return true
		}
	}
	return false
}

// coversResource follows the Kubernetes RBAC resource match: "*", the exact
// resource, or "*/<subresource>" for a subresource.
func coversResource(resources []string, want string) bool {
	_, sub, hasSub := strings.Cut(want, "/")
	for _, r := range resources {
		if r == "*" || r == want || (hasSub && r == "*/"+sub) {
			return true
		}
	}
	return false
}

func (r right) allowedBy(rule ResourceRule) bool {
	return covers(rule.Verbs, r.verb) && covers(rule.APIGroups, r.group) && coversResource(rule.Resources, r.resource)
}

// EvaluateRights returns the missing required right and each forbidden right
// that the rules allow (PLAT-CITR-25). Both empty is a match.
func EvaluateRights(rules []ResourceRule) (missing, forbidden []string) {
	hasRequired := false
	for _, rule := range rules {
		if len(rule.ResourceNames) == 0 && requiredRight.allowedBy(rule) {
			hasRequired = true
			break
		}
	}
	if !hasRequired {
		missing = append(missing, requiredRight.String())
	}
	for _, f := range forbiddenRights {
		for _, rule := range rules {
			if f.allowedBy(rule) {
				forbidden = append(forbidden, f.String())
				break
			}
		}
	}
	return missing, forbidden
}

// Default intervals of the self-check loop (PLAT-CITR-25).
const (
	RightsCheckInterval = time.Hour
	RightsRetryMin      = time.Minute
)

// RightsCheck is the namespace self-check. It implements AccountRights:
// Passing is false until the first check completes and while the last
// completed check is drift.
type RightsCheck struct {
	Namespace string
	Reviewer  RulesReviewer
	Probe     RightsProbe
	// Logger records a failed review; nil uses slog.Default().
	Logger  *slog.Logger
	passing atomic.Bool
}

// Passing implements AccountRights.
func (c *RightsCheck) Passing() bool { return c != nil && c.passing.Load() }

// CheckOnce runs one review and returns its result. A failed review other
// than Forbidden keeps the last result.
func (c *RightsCheck) CheckOnce(ctx context.Context) string {
	fact := RightsFact{Namespace: c.Namespace}
	rules, incomplete, err := c.Reviewer.RulesReview(ctx, c.Namespace)
	switch {
	case errors.Is(err, ErrRulesReviewForbidden):
		fact.Result = RightsDrift
		fact.Missing = []string{requiredRight.String()}
	case err != nil:
		fact.Result = RightsUnknown
		logger := c.Logger
		if logger == nil {
			logger = slog.Default()
		}
		logger.WarnContext(ctx, "CI token broker namespace self-check failed; keeping the last result",
			"namespace", c.Namespace, "error", err.Error())
	default:
		fact.Incomplete = incomplete
		fact.Missing, fact.Forbidden = EvaluateRights(rules)
		fact.Result = RightsMatch
		if len(fact.Missing) > 0 || len(fact.Forbidden) > 0 {
			fact.Result = RightsDrift
		}
	}
	switch fact.Result {
	case RightsMatch:
		c.passing.Store(true)
	case RightsDrift:
		c.passing.Store(false)
	}
	if c.Probe != nil {
		c.Probe.NamespaceRights(ctx, fact)
	}
	return fact.Result
}

// Run checks at once, then every interval. After a failed review it retries
// with backoff from retryMin, never more than once per retryMin, up to
// interval. It returns when ctx ends.
func (c *RightsCheck) Run(ctx context.Context, interval, retryMin time.Duration) {
	backoff := retryMin
	for {
		wait := interval
		if c.CheckOnce(ctx) == RightsUnknown {
			wait = backoff
			backoff = min(backoff*2, interval)
		} else {
			backoff = retryMin
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
