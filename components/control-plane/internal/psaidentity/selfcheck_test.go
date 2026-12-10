package psaidentity

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

// rbacState is the authorization answer of the fake API server.
type rbacState struct {
	mu sync.Mutex
	// rules is the SelfSubjectRulesReview answer.
	rules []authorizationv1.ResourceRule
	// rulesErr fails the SelfSubjectRulesReview.
	rulesErr error
	// allowed holds "group verb resource[/sub]" entries a SubjectAccessReview allows.
	allowed map[string]bool
	// sarErr fails every SubjectAccessReview.
	sarErr error
}

func exactRules() []authorizationv1.ResourceRule {
	return []authorizationv1.ResourceRule{
		{APIGroups: []string{""}, Resources: []string{"serviceaccounts"}, Verbs: []string{"get", "list", "watch", "create", "patch", "delete"}},
		{APIGroups: []string{"authorization.k8s.io"}, Resources: []string{"selfsubjectrulesreviews", "selfsubjectaccessreviews"}, Verbs: []string{"create"}},
	}
}

func quota(pods string) *corev1.ResourceQuota {
	return &corev1.ResourceQuota{ObjectMeta: metav1.ObjectMeta{Name: ResourceQuotaName, Namespace: testNamespace},
		Spec: corev1.ResourceQuotaSpec{Hard: corev1.ResourceList{corev1.ResourcePods: resource.MustParse(pods)}}}
}

func denyAll() *networkingv1.NetworkPolicy {
	return &networkingv1.NetworkPolicy{ObjectMeta: metav1.ObjectMeta{Name: NetworkPolicyName, Namespace: testNamespace},
		Spec: networkingv1.NetworkPolicySpec{PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress, networkingv1.PolicyTypeEgress}}}
}

// installRBAC answers the authorization reviews of kube from state.
func installRBAC(kube *fake.Clientset, state *rbacState) {
	kube.PrependReactor("create", "selfsubjectrulesreviews", func(action k8stesting.Action) (bool, runtime.Object, error) {
		state.mu.Lock()
		defer state.mu.Unlock()
		if state.rulesErr != nil {
			return true, nil, state.rulesErr
		}
		review := action.(k8stesting.CreateAction).GetObject().(*authorizationv1.SelfSubjectRulesReview).DeepCopy()
		if review.Spec.Namespace != testNamespace {
			return true, nil, errors.New("unexpected namespace " + review.Spec.Namespace)
		}
		review.Status.ResourceRules = append([]authorizationv1.ResourceRule(nil), state.rules...)
		return true, review, nil
	})
	kube.PrependReactor("create", "subjectaccessreviews", func(action k8stesting.Action) (bool, runtime.Object, error) {
		state.mu.Lock()
		defer state.mu.Unlock()
		if state.sarErr != nil {
			return true, nil, state.sarErr
		}
		review := action.(k8stesting.CreateAction).GetObject().(*authorizationv1.SubjectAccessReview).DeepCopy()
		attrs := review.Spec.ResourceAttributes
		res := attrs.Resource
		if attrs.Subresource != "" {
			res += "/" + attrs.Subresource
		}
		review.Status.Allowed = state.allowed[review.Spec.Groups[0]+" "+attrs.Verb+" "+res]
		return true, review, nil
	})
}

type recordedFact struct {
	check string
	drift bool
}

type recordingObserver struct {
	mu    sync.Mutex
	facts []recordedFact
}

func (o *recordingObserver) NamespaceDrift(_ context.Context, check string, drift bool, _ string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.facts = append(o.facts, recordedFact{check, drift})
}

func (o *recordingObserver) last() map[string]bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := map[string]bool{}
	for _, f := range o.facts {
		out[f.check] = f.drift
	}
	return out
}

func newCheckerFixture(t *testing.T) (*fake.Clientset, *rbacState, *NamespaceChecker, *recordingObserver) {
	t.Helper()
	kube := fake.NewClientset(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: testNamespace}}, quota("0"), denyAll())
	state := &rbacState{rules: exactRules(), allowed: map[string]bool{}}
	installRBAC(kube, state)
	observer := &recordingObserver{}
	return kube, state, &NamespaceChecker{Kube: kube, Namespace: testNamespace, Observer: observer}, observer
}

var forbiddenErr = apierrors.NewForbidden(schema.GroupResource{Group: "authorization.k8s.io", Resource: "subjectaccessreviews"}, "", errors.New("denied"))

// Each drift fails closed with its reason and recovers when the namespace
// matches again.
// Verifies: PLAT-PSA-29.19
func TestNamespaceCheckDetectsDriftAndRecovers(t *testing.T) {
	cases := []struct {
		name      string
		check     string
		reason    string
		detail    string
		drift     func(t *testing.T, kube *fake.Clientset, s *rbacState)
		restore   func(t *testing.T, kube *fake.Clientset, s *rbacState)
		ruleDrift []authorizationv1.ResourceRule
	}{
		{name: "extra verb", check: CheckSelfRules, reason: ReasonRBACDrift, detail: "extra verbs on serviceaccounts: update",
			ruleDrift: append(exactRules(), authorizationv1.ResourceRule{APIGroups: []string{""}, Resources: []string{"serviceaccounts"}, Verbs: []string{"update"}})},
		{name: "missing verb", check: CheckSelfRules, reason: ReasonRBACDrift, detail: "missing verbs on serviceaccounts: delete",
			ruleDrift: []authorizationv1.ResourceRule{{APIGroups: []string{""}, Resources: []string{"serviceaccounts"}, Verbs: []string{"get", "list", "watch", "create", "patch"}}}},
		{name: "token right", check: CheckSelfRules, reason: ReasonRBACDrift, detail: "right on serviceaccounts/token",
			ruleDrift: append(exactRules(), authorizationv1.ResourceRule{APIGroups: []string{""}, Resources: []string{"serviceaccounts/token"}, Verbs: []string{"create"}, ResourceNames: []string{"other"}})},
		{name: "secrets right", check: CheckSelfRules, reason: ReasonRBACDrift, detail: "right on secrets",
			ruleDrift: append(exactRules(), authorizationv1.ResourceRule{APIGroups: []string{""}, Resources: []string{"secrets"}, Verbs: []string{"get"}})},
		{name: "rolebindings right", check: CheckSelfRules, reason: ReasonRBACDrift, detail: "right on rolebindings",
			ruleDrift: append(exactRules(), authorizationv1.ResourceRule{APIGroups: []string{"rbac.authorization.k8s.io"}, Resources: []string{"rolebindings"}, Verbs: []string{"create"}})},
		{name: "wildcard resource", check: CheckSelfRules, reason: ReasonRBACDrift, detail: "wildcard resource right",
			ruleDrift: append(exactRules(), authorizationv1.ResourceRule{APIGroups: []string{"*"}, Resources: []string{"*"}, Verbs: []string{"get"}})},
		{name: "broad group can mint tokens", check: CheckGroupAccess, reason: ReasonRBACDrift, detail: "group system:authenticated can create serviceaccounts/token",
			drift: func(_ *testing.T, _ *fake.Clientset, s *rbacState) {
				s.allowed["system:authenticated create serviceaccounts/token"] = true
			},
			restore: func(_ *testing.T, _ *fake.Clientset, s *rbacState) { s.allowed = map[string]bool{} }},
		{name: "broad group can patch accounts", check: CheckGroupAccess, reason: ReasonRBACDrift, detail: "group system:serviceaccounts can patch serviceaccounts",
			drift: func(_ *testing.T, _ *fake.Clientset, s *rbacState) {
				s.allowed["system:serviceaccounts patch serviceaccounts"] = true
			},
			restore: func(_ *testing.T, _ *fake.Clientset, s *rbacState) { s.allowed = map[string]bool{} }},
		{name: "SubjectAccessReview forbidden", check: CheckGroupAccess, reason: ReasonRBACDrift, detail: "create on subjectaccessreviews",
			drift:   func(_ *testing.T, _ *fake.Clientset, s *rbacState) { s.sarErr = forbiddenErr },
			restore: func(_ *testing.T, _ *fake.Clientset, s *rbacState) { s.sarErr = nil }},
		{name: "missing quota", check: CheckResourceQuota, reason: ReasonNamespaceHardeningDrift, detail: "ResourceQuota no-pods is missing",
			drift: func(t *testing.T, kube *fake.Clientset, _ *rbacState) {
				must(t, kube.CoreV1().ResourceQuotas(testNamespace).Delete(context.Background(), ResourceQuotaName, metav1.DeleteOptions{}))
			},
			restore: func(t *testing.T, kube *fake.Clientset, _ *rbacState) {
				_, err := kube.CoreV1().ResourceQuotas(testNamespace).Create(context.Background(), quota("0"), metav1.CreateOptions{})
				must(t, err)
			}},
		{name: "quota allows pods", check: CheckResourceQuota, reason: ReasonNamespaceHardeningDrift, detail: "does not set pods to 0",
			drift: func(t *testing.T, kube *fake.Clientset, _ *rbacState) {
				_, err := kube.CoreV1().ResourceQuotas(testNamespace).Update(context.Background(), quota("1"), metav1.UpdateOptions{})
				must(t, err)
			},
			restore: func(t *testing.T, kube *fake.Clientset, _ *rbacState) {
				_, err := kube.CoreV1().ResourceQuotas(testNamespace).Update(context.Background(), quota("0"), metav1.UpdateOptions{})
				must(t, err)
			}},
		{name: "missing network policy", check: CheckNetworkPolicy, reason: ReasonNamespaceHardeningDrift, detail: "NetworkPolicy default-deny is missing",
			drift: func(t *testing.T, kube *fake.Clientset, _ *rbacState) {
				must(t, kube.NetworkingV1().NetworkPolicies(testNamespace).Delete(context.Background(), NetworkPolicyName, metav1.DeleteOptions{}))
			},
			restore: func(t *testing.T, kube *fake.Clientset, _ *rbacState) {
				_, err := kube.NetworkingV1().NetworkPolicies(testNamespace).Create(context.Background(), denyAll(), metav1.CreateOptions{})
				must(t, err)
			}},
		{name: "network policy allows ingress", check: CheckNetworkPolicy, reason: ReasonNamespaceHardeningDrift, detail: "is not default deny",
			drift: func(t *testing.T, kube *fake.Clientset, _ *rbacState) {
				p := denyAll()
				p.Spec.Ingress = []networkingv1.NetworkPolicyIngressRule{{}}
				_, err := kube.NetworkingV1().NetworkPolicies(testNamespace).Update(context.Background(), p, metav1.UpdateOptions{})
				must(t, err)
			},
			restore: func(t *testing.T, kube *fake.Clientset, _ *rbacState) {
				_, err := kube.NetworkingV1().NetworkPolicies(testNamespace).Update(context.Background(), denyAll(), metav1.UpdateOptions{})
				must(t, err)
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kube, state, checker, observer := newCheckerFixture(t)
			if tc.ruleDrift != nil {
				state.rules = tc.ruleDrift
				tc.restore = func(_ *testing.T, _ *fake.Clientset, s *rbacState) { s.rules = exactRules() }
			} else {
				tc.drift(t, kube, state)
			}
			result, err := checker.Check(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if result.Reason != tc.reason || !strings.Contains(result.Message, tc.detail) {
				t.Fatalf("result = %q %q, want %s containing %q", result.Reason, result.Message, tc.reason, tc.detail)
			}
			if facts := observer.last(); !facts[tc.check] || len(facts) != len(AllChecks) {
				t.Fatalf("facts = %v, want drift on %s and a fact for every check", facts, tc.check)
			}
			tc.restore(t, kube, state)
			result, err = checker.Check(context.Background())
			if err != nil || !result.OK() {
				t.Fatalf("after restore: %+v %v", result, err)
			}
			for check, drift := range observer.last() {
				if drift {
					t.Fatalf("check %s still reports drift after restore", check)
				}
			}
		})
	}
}

// A failed review or read is unknown, not drift: Check returns an error and
// the guard keeps the last result (STD-RCON-08).
// Verifies: PLAT-PSA-29.19
func TestNamespaceCheckFailedReadKeepsLastResult(t *testing.T) {
	_, state, checker, _ := newCheckerFixture(t)
	guard := &namespaceGuard{checker: checker, logger: slog.Default()}
	state.rulesErr = errors.New("apiserver unavailable")
	guard.refresh(context.Background())
	if _, known := guard.state(); known {
		t.Fatal("a failed check produced a result")
	}
	state.rulesErr = nil
	state.rules = nil
	guard.refresh(context.Background())
	if result, known := guard.state(); !known || result.Reason != ReasonRBACDrift {
		t.Fatalf("state = %+v %v", result, known)
	}
	state.rulesErr = errors.New("apiserver unavailable")
	guard.refresh(context.Background())
	if result, _ := guard.state(); result.Reason != ReasonRBACDrift {
		t.Fatal("a failed check cleared the last drift")
	}
}

// On drift every desired account reports IdentityReady=False with the drift
// reason; after the namespace matches again the accounts report Ready.
// Before the first complete check no condition is written.
// Verifies: PLAT-PSA-29.19
func TestReconcilerReportsNamespaceDrift(t *testing.T) {
	h := newHarness(t, true, []runtime.Object{quota("0"), denyAll()}, account(testID, 1), account("Second", 1))
	state := &rbacState{rules: exactRules(), allowed: map[string]bool{}}
	installRBAC(h.kube, state)
	observer := &recordingObserver{}
	h.r.guard = &namespaceGuard{checker: &NamespaceChecker{Kube: h.kube, Namespace: testNamespace, Observer: observer}, logger: slog.Default()}

	state.rulesErr = errors.New("apiserver unavailable")
	h.pass()
	if len(h.api.Reports()) != 0 {
		t.Fatal("a condition was written before the first complete self-check")
	}
	if len(h.errs) == 0 {
		t.Fatal("accounts must retry until the self-check completes")
	}

	state.rulesErr = nil
	state.allowed["system:unauthenticated create serviceaccounts"] = true
	h.pass()
	for _, id := range []string{testID, "Second"} {
		if c := lastCondition(t, h.api, id); c.GetStatus() != "False" || c.GetReason() != ReasonRBACDrift {
			t.Fatalf("%s condition = %s/%s, want False/RBACDrift", id, c.GetStatus(), c.GetReason())
		}
	}

	state.allowed = map[string]bool{}
	must(t, h.kube.NetworkingV1().NetworkPolicies(testNamespace).Delete(h.ctx, NetworkPolicyName, metav1.DeleteOptions{}))
	h.pass()
	if c := lastCondition(t, h.api, testID); c.GetReason() != ReasonNamespaceHardeningDrift {
		t.Fatalf("condition = %s, want NamespaceHardeningDrift", c.GetReason())
	}

	_, err := h.kube.NetworkingV1().NetworkPolicies(testNamespace).Create(h.ctx, denyAll(), metav1.CreateOptions{})
	must(t, err)
	h.pass()
	for _, id := range []string{testID, "Second"} {
		if c := lastCondition(t, h.api, id); c.GetStatus() != "True" || c.GetReason() != ReasonReady {
			t.Fatalf("%s condition = %s/%s, want True/Ready", id, c.GetStatus(), c.GetReason())
		}
	}
}

// ProbeObserver emits the gauge value for each check.
func TestProbeObserverRecordsGauge(t *testing.T) {
	got := map[string]bool{}
	observer := ProbeObserver{Record: func(_ context.Context, check string, drift bool) { got[check] = drift }}
	observer.NamespaceDrift(context.Background(), CheckResourceQuota, true, "missing")
	observer.NamespaceDrift(context.Background(), CheckSelfRules, false, "")
	if !got[CheckResourceQuota] || got[CheckSelfRules] || len(got) != 2 {
		t.Fatalf("gauge = %v", got)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Wildcards and subresource wildcards count as the rights they cover.
func TestEvaluateRulesWildcards(t *testing.T) {
	cases := []struct {
		name  string
		rules []authorizationv1.ResourceRule
		want  string
	}{
		{"wildcard verb on serviceaccounts", []authorizationv1.ResourceRule{{APIGroups: []string{""}, Resources: []string{"serviceaccounts"}, Verbs: []string{"*"}}}, "extra verbs on serviceaccounts: *"},
		{"subresource wildcard", append(exactRules(), authorizationv1.ResourceRule{APIGroups: []string{""}, Resources: []string{"serviceaccounts/*"}, Verbs: []string{"create"}}), "right on serviceaccounts/token"},
		{"wildcard group on pods", append(exactRules(), authorizationv1.ResourceRule{APIGroups: []string{"*"}, Resources: []string{"pods"}, Verbs: []string{"list"}}), "right on pods"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := strings.Join(EvaluateRules(authorizationv1.SubjectRulesReviewStatus{ResourceRules: tc.rules}), "; ")
			if !strings.Contains(got, tc.want) {
				t.Fatalf("problems = %q, want %q", got, tc.want)
			}
		})
	}
	if got := EvaluateRules(authorizationv1.SubjectRulesReviewStatus{ResourceRules: exactRules()}); len(got) != 0 {
		t.Fatalf("exact rules reported %v", got)
	}
	if got := EvaluateRules(authorizationv1.SubjectRulesReviewStatus{ResourceRules: exactRules(), Incomplete: true}); len(got) == 0 {
		t.Fatal("an incomplete review must fail closed")
	}
}

// A failed first self-check is retried by the account retries, not only by
// the next full pass, and no account converges while the state is unknown.
// Verifies: PLAT-PSA-29.19
func TestFailedFirstSelfCheckIsRetriedBeforeTheNextPass(t *testing.T) {
	h := newHarness(t, true, []runtime.Object{quota("0"), denyAll()}, account(testID, 1))
	state := &rbacState{rules: exactRules(), allowed: map[string]bool{}, rulesErr: errors.New("apiserver unavailable")}
	installRBAC(h.kube, state)
	h.r.guard = &namespaceGuard{checker: &NamespaceChecker{Kube: h.kube, Namespace: testNamespace}, logger: slog.Default(), retryAfter: time.Nanosecond}
	h.pass()
	if indexOf(h.kc.Calls(), "converge:") >= 0 || h.sa(testID) != nil {
		t.Fatal("the account converged before the first complete self-check")
	}
	state.mu.Lock()
	state.rulesErr = nil
	state.mu.Unlock()
	// One account retry, without a full pass.
	if _, err := h.r.reconcileKey(h.ctx, key{AccountID: testID}); err != nil {
		t.Fatal(err)
	}
	if c := lastCondition(t, h.api, testID); c.GetReason() != ReasonReady {
		t.Fatalf("condition = %s, want Ready", c.GetReason())
	}
}
