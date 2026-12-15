package psaidentity

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	authorizationv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	rbacv1 "k8s.io/api/rbac/v1"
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
	// allowed holds "user-or-group verb resource[/sub]" entries a
	// SubjectAccessReview allows, with " <name>" appended when a review names an object.
	// A review with a user is keyed by the user.
	allowed map[string]bool
	// sarErr fails every SubjectAccessReview.
	sarErr error
}

const testAPIServerUser = "system:serviceaccount:hypershell-system:hypershell-api-server"

// neededRules are the rights the control plane needs in the namespace.
func neededRules() []authorizationv1.ResourceRule {
	return []authorizationv1.ResourceRule{
		{APIGroups: []string{""}, Resources: []string{"serviceaccounts"}, Verbs: []string{"get", "list", "watch", "create", "patch", "delete"}},
		{APIGroups: []string{""}, Resources: []string{"resourcequotas"}, Verbs: []string{"get"}, ResourceNames: []string{ResourceQuotaName}},
		{APIGroups: []string{"networking.k8s.io"}, Resources: []string{"networkpolicies"}, Verbs: []string{"get"}},
		{APIGroups: []string{""}, Resources: []string{"secrets"}, Verbs: []string{"list"}},
		{APIGroups: []string{"authorization.k8s.io"}, Resources: []string{"selfsubjectrulesreviews", "selfsubjectaccessreviews"}, Verbs: []string{"create"}},
	}
}

// baseAllowed is a matching namespace: the API server can mint tokens, and
// nothing else is allowed.
func baseAllowed() map[string]bool {
	return map[string]bool{testAPIServerUser + " create serviceaccounts/token": true}
}

func quota(pods string) *corev1.ResourceQuota {
	return &corev1.ResourceQuota{ObjectMeta: metav1.ObjectMeta{Name: ResourceQuotaName, Namespace: testNamespace},
		Spec: corev1.ResourceQuotaSpec{Hard: corev1.ResourceList{corev1.ResourcePods: resource.MustParse(pods)}}}
}

func denyAll() *networkingv1.NetworkPolicy {
	return &networkingv1.NetworkPolicy{ObjectMeta: metav1.ObjectMeta{Name: NetworkPolicyName, Namespace: testNamespace},
		Spec: networkingv1.NetworkPolicySpec{PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress, networkingv1.PolicyTypeEgress}}}
}

func namespaceSelector() *admissionregistrationv1.MatchResources {
	return &admissionregistrationv1.MatchResources{NamespaceSelector: &metav1.LabelSelector{
		MatchLabels: map[string]string{"kubernetes.io/metadata.name": testNamespace}}}
}

func admissionPolicy(name string) *admissionregistrationv1.ValidatingAdmissionPolicy {
	fail := admissionregistrationv1.Fail
	match := namespaceSelector()
	rule := admissionregistrationv1.RuleWithOperations{
		Operations: []admissionregistrationv1.OperationType{admissionregistrationv1.Create, admissionregistrationv1.Update},
		Rule:       admissionregistrationv1.Rule{APIGroups: []string{""}, APIVersions: []string{"v1"}, Resources: []string{"secrets"}},
	}
	if name == RBACFromGitOpsPolicyName {
		rule = admissionregistrationv1.RuleWithOperations{
			Operations: []admissionregistrationv1.OperationType{admissionregistrationv1.Create, admissionregistrationv1.Update, admissionregistrationv1.Delete},
			Rule:       admissionregistrationv1.Rule{APIGroups: []string{"rbac.authorization.k8s.io"}, APIVersions: []string{"v1"}, Resources: []string{"roles", "rolebindings"}},
		}
	}
	match.ResourceRules = []admissionregistrationv1.NamedRuleWithOperations{{RuleWithOperations: rule}}
	return &admissionregistrationv1.ValidatingAdmissionPolicy{ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: admissionregistrationv1.ValidatingAdmissionPolicySpec{FailurePolicy: &fail, MatchConstraints: match}}
}

func admissionBinding(name string) *admissionregistrationv1.ValidatingAdmissionPolicyBinding {
	return &admissionregistrationv1.ValidatingAdmissionPolicyBinding{ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: admissionregistrationv1.ValidatingAdmissionPolicyBindingSpec{PolicyName: name,
			ValidationActions: []admissionregistrationv1.ValidationAction{admissionregistrationv1.Deny},
			MatchResources:    namespaceSelector()}}
}

// hardeningObjects are the namespace and its hardening objects of a matching
// namespace.
func hardeningObjects() []runtime.Object {
	objects := []runtime.Object{
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: testNamespace,
			Labels: map[string]string{"kubernetes.io/metadata.name": testNamespace}}},
		quota("0"), denyAll(),
	}
	for _, name := range AdmissionPolicyNames {
		objects = append(objects, admissionPolicy(name), admissionBinding(name))
	}
	return objects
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
		if attrs.Namespace != testNamespace {
			return true, nil, errors.New("unexpected namespace " + attrs.Namespace)
		}
		res := attrs.Resource
		if attrs.Subresource != "" {
			res += "/" + attrs.Subresource
		}
		if attrs.Name != "" {
			res += " " + attrs.Name
		}
		who := review.Spec.User
		if who == "" {
			who = review.Spec.Groups[0]
		} else {
			for _, group := range []string{"system:serviceaccounts", "system:serviceaccounts:hypershell-system", "system:authenticated"} {
				if !slices.Contains(review.Spec.Groups, group) {
					return true, nil, errors.New("a ServiceAccount review must carry the group " + group)
				}
			}
		}
		review.Status.Allowed = state.allowed[who+" "+attrs.Verb+" "+res]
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

func newChecker(kube *fake.Clientset, observer DriftObserver) *NamespaceChecker {
	return &NamespaceChecker{Kube: kube, Namespace: testNamespace, APIServerUser: testAPIServerUser, Observer: observer}
}

func newCheckerFixture(t *testing.T) (*fake.Clientset, *rbacState, *NamespaceChecker, *recordingObserver) {
	t.Helper()
	kube := fake.NewClientset(hardeningObjects()...)
	state := &rbacState{rules: neededRules(), allowed: baseAllowed()}
	installRBAC(kube, state)
	observer := &recordingObserver{}
	return kube, state, newChecker(kube, observer), observer
}

var forbiddenErr = apierrors.NewForbidden(schema.GroupResource{Group: "authorization.k8s.io", Resource: "subjectaccessreviews"}, "", errors.New("denied"))

// allow returns a drift step that allows one SubjectAccessReview entry, and
// its restore step.
func allow(entry string) (func(*testing.T, *fake.Clientset, *rbacState), func(*testing.T, *fake.Clientset, *rbacState)) {
	return func(_ *testing.T, _ *fake.Clientset, s *rbacState) { s.allowed[entry] = true },
		func(_ *testing.T, _ *fake.Clientset, s *rbacState) { s.allowed = baseAllowed() }
}

// createRBAC returns a drift step that creates RBAC objects, and the restore
// step that deletes them.
func createRBAC(objects ...runtime.Object) (func(*testing.T, *fake.Clientset, *rbacState), func(*testing.T, *fake.Clientset, *rbacState)) {
	apply := func(create bool) func(*testing.T, *fake.Clientset, *rbacState) {
		return func(t *testing.T, kube *fake.Clientset, _ *rbacState) {
			ctx := context.Background()
			rbac := kube.RbacV1()
			for _, obj := range objects {
				var err error
				switch o := obj.(type) {
				case *rbacv1.ClusterRole:
					if create {
						_, err = rbac.ClusterRoles().Create(ctx, o, metav1.CreateOptions{})
					} else {
						err = rbac.ClusterRoles().Delete(ctx, o.Name, metav1.DeleteOptions{})
					}
				case *rbacv1.ClusterRoleBinding:
					if create {
						_, err = rbac.ClusterRoleBindings().Create(ctx, o, metav1.CreateOptions{})
					} else {
						err = rbac.ClusterRoleBindings().Delete(ctx, o.Name, metav1.DeleteOptions{})
					}
				case *rbacv1.Role:
					if create {
						_, err = rbac.Roles(o.Namespace).Create(ctx, o, metav1.CreateOptions{})
					} else {
						err = rbac.Roles(o.Namespace).Delete(ctx, o.Name, metav1.DeleteOptions{})
					}
				case *rbacv1.RoleBinding:
					if create {
						_, err = rbac.RoleBindings(o.Namespace).Create(ctx, o, metav1.CreateOptions{})
					} else {
						err = rbac.RoleBindings(o.Namespace).Delete(ctx, o.Name, metav1.DeleteOptions{})
					}
				}
				must(t, err)
			}
		}
	}
	return apply(true), apply(false)
}

// namedClusterGrant is a ClusterRole limited to resourceNames and its
// ClusterRoleBinding to subject.
func namedClusterGrant(name string, subject rbacv1.Subject, rule rbacv1.PolicyRule) []runtime.Object {
	return []runtime.Object{
		&rbacv1.ClusterRole{ObjectMeta: metav1.ObjectMeta{Name: name}, Rules: []rbacv1.PolicyRule{rule}},
		&rbacv1.ClusterRoleBinding{ObjectMeta: metav1.ObjectMeta{Name: name}, Subjects: []rbacv1.Subject{subject},
			RoleRef: rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "ClusterRole", Name: name}},
	}
}

// replaceAdmission returns a drift step that replaces one cluster-scoped admission
// object, and the restore step that puts the matching object back.
func replaceAdmission(drifted, matching runtime.Object) (func(*testing.T, *fake.Clientset, *rbacState), func(*testing.T, *fake.Clientset, *rbacState)) {
	put := func(obj runtime.Object) func(*testing.T, *fake.Clientset, *rbacState) {
		return func(t *testing.T, kube *fake.Clientset, _ *rbacState) {
			ctx := context.Background()
			var err error
			switch o := obj.(type) {
			case *admissionregistrationv1.ValidatingAdmissionPolicy:
				_, err = kube.AdmissionregistrationV1().ValidatingAdmissionPolicies().Update(ctx, o, metav1.UpdateOptions{})
			case *admissionregistrationv1.ValidatingAdmissionPolicyBinding:
				_, err = kube.AdmissionregistrationV1().ValidatingAdmissionPolicyBindings().Update(ctx, o, metav1.UpdateOptions{})
			}
			must(t, err)
		}
	}
	return put(drifted), put(matching)
}

// Each drift fails closed with its reason and recovers when the namespace
// matches again.
// Verifies: PLAT-PSA-29.19
func TestNamespaceCheckDetectsDriftAndRecovers(t *testing.T) {
	type step = func(t *testing.T, kube *fake.Clientset, s *rbacState)
	type driftCase struct {
		name      string
		check     string
		reason    string
		detail    string
		drift     step
		restore   step
		ruleDrift []authorizationv1.ResourceRule
	}
	withAllow := func(name, check, detail, entry string) driftCase {
		d, r := allow(entry)
		return driftCase{name: name, check: check, reason: ReasonRBACDrift, detail: detail, drift: d, restore: r}
	}
	withRBAC := func(name, check, detail string, objects []runtime.Object) driftCase {
		d, r := createRBAC(objects...)
		return driftCase{name: name, check: check, reason: ReasonRBACDrift, detail: detail, drift: d, restore: r}
	}
	const account = "hs-psa-35gty7example"
	authenticated := rbacv1.Subject{Kind: rbacv1.GroupKind, APIGroup: rbacv1.GroupName, Name: "system:authenticated"}
	apiServerSA := rbacv1.Subject{Kind: rbacv1.ServiceAccountKind, Name: "hypershell-api-server", Namespace: "hypershell-system"}
	withAdmission := func(name, detail string, drifted, matching runtime.Object) driftCase {
		d, r := replaceAdmission(drifted, matching)
		return driftCase{name: name, check: CheckAdmissionPolicies, reason: ReasonNamespaceHardeningDrift, detail: detail, drift: d, restore: r}
	}
	auditOnly := admissionBinding(NoTokenSecretsPolicyName)
	auditOnly.Spec.ValidationActions = []admissionregistrationv1.ValidationAction{admissionregistrationv1.Audit}
	otherPolicy := admissionBinding(RBACFromGitOpsPolicyName)
	otherPolicy.Spec.PolicyName = NoTokenSecretsPolicyName
	otherNamespace := admissionBinding(NoTokenSecretsPolicyName)
	otherNamespace.Spec.MatchResources.NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"] = "elsewhere"
	excluding := admissionBinding(NoTokenSecretsPolicyName)
	excluding.Spec.MatchResources.ExcludeResourceRules = []admissionregistrationv1.NamedRuleWithOperations{{}}
	objectSelector := admissionBinding(RBACFromGitOpsPolicyName)
	objectSelector.Spec.MatchResources.ObjectSelector = &metav1.LabelSelector{MatchLabels: map[string]string{"never": "set"}}
	narrowBinding := admissionBinding(RBACFromGitOpsPolicyName)
	narrowBinding.Spec.MatchResources.ResourceRules = []admissionregistrationv1.NamedRuleWithOperations{{RuleWithOperations: admissionregistrationv1.RuleWithOperations{
		Operations: []admissionregistrationv1.OperationType{admissionregistrationv1.OperationAll},
		Rule:       admissionregistrationv1.Rule{APIGroups: []string{"*"}, APIVersions: []string{"*"}, Resources: []string{"roles"}},
	}}}
	noDelete := admissionPolicy(RBACFromGitOpsPolicyName)
	noDelete.Spec.MatchConstraints.ResourceRules[0].Operations = []admissionregistrationv1.OperationType{admissionregistrationv1.Create, admissionregistrationv1.Update}
	configMaps := admissionPolicy(NoTokenSecretsPolicyName)
	configMaps.Spec.MatchConstraints.ResourceRules[0].Resources = []string{"configmaps"}
	ignore := admissionregistrationv1.Ignore
	failOpen := admissionPolicy(RBACFromGitOpsPolicyName)
	failOpen.Spec.FailurePolicy = &ignore
	cases := []driftCase{
		{name: "missing verb", check: CheckSelfRules, reason: ReasonRBACDrift, detail: "the control plane is missing delete serviceaccounts",
			ruleDrift: []authorizationv1.ResourceRule{
				{APIGroups: []string{""}, Resources: []string{"serviceaccounts"}, Verbs: []string{"get", "list", "watch", "create", "patch"}},
				neededRules()[1], neededRules()[2]}},
		{name: "missing quota right", check: CheckSelfRules, reason: ReasonRBACDrift, detail: "get resourcequotas",
			ruleDrift: []authorizationv1.ResourceRule{neededRules()[0], neededRules()[2]}},
		{name: "quota right for another object", check: CheckSelfRules, reason: ReasonRBACDrift, detail: "get resourcequotas",
			ruleDrift: []authorizationv1.ResourceRule{neededRules()[0], neededRules()[2],
				{APIGroups: []string{""}, Resources: []string{"resourcequotas"}, Verbs: []string{"get"}, ResourceNames: []string{"other"}}}},
		{name: "missing network policy right", check: CheckSelfRules, reason: ReasonRBACDrift, detail: "get networkpolicies.networking.k8s.io",
			ruleDrift: []authorizationv1.ResourceRule{neededRules()[0], neededRules()[1], neededRules()[3]}},
		// PLAT-PSA-29.27: the metadata-only check of a registry pull secret
		// needs list on secrets; get or watch does not replace it.
		{name: "missing secrets list right", check: CheckSelfRules, reason: ReasonRBACDrift, detail: "the control plane is missing list secrets",
			ruleDrift: []authorizationv1.ResourceRule{neededRules()[0], neededRules()[1], neededRules()[2],
				{APIGroups: []string{""}, Resources: []string{"secrets"}, Verbs: []string{"get", "watch"}}}},
		{name: "rules review forbidden", check: CheckSelfRules, reason: ReasonRBACDrift, detail: "SelfSubjectRulesReview is forbidden",
			drift:   func(_ *testing.T, _ *fake.Clientset, s *rbacState) { s.rulesErr = forbiddenErr },
			restore: func(_ *testing.T, _ *fake.Clientset, s *rbacState) { s.rulesErr = nil }},
		{name: "API server cannot mint tokens", check: CheckAPIServerRights, reason: ReasonRBACDrift,
			detail:  "the API server " + testAPIServerUser + " cannot create serviceaccounts/token",
			drift:   func(_ *testing.T, _ *fake.Clientset, s *rbacState) { s.allowed = map[string]bool{} },
			restore: func(_ *testing.T, _ *fake.Clientset, s *rbacState) { s.allowed = baseAllowed() }},
		withAllow("API server can create pods", CheckAPIServerRights, "can create pods", testAPIServerUser+" create pods"),
		withAllow("API server can create secrets", CheckAPIServerRights, "can create secrets", testAPIServerUser+" create secrets"),
		withAllow("API server can read secrets", CheckAPIServerRights, "can get secrets", testAPIServerUser+" get secrets"),
		withAllow("API server can list secrets", CheckAPIServerRights, "can list secrets", testAPIServerUser+" list secrets"),
		withAllow("API server can create roles", CheckAPIServerRights, "can create roles.rbac.authorization.k8s.io", testAPIServerUser+" create roles"),
		withAllow("API server can create rolebindings", CheckAPIServerRights, "can create rolebindings.rbac.authorization.k8s.io", testAPIServerUser+" create rolebindings"),
		withAllow("API server can update accounts", CheckAPIServerRights, "can update serviceaccounts", testAPIServerUser+" update serviceaccounts"),
		withAllow("API server can patch accounts", CheckAPIServerRights, "can patch serviceaccounts", testAPIServerUser+" patch serviceaccounts"),
		withRBAC("broad group can mint a token for one account", CheckGroupAccess,
			"group system:authenticated can create serviceaccounts/token "+account+" (ClusterRoleBinding named-token)",
			namedClusterGrant("named-token", authenticated, rbacv1.PolicyRule{APIGroups: []string{""}, Resources: []string{"serviceaccounts/token"},
				Verbs: []string{"create"}, ResourceNames: []string{account}})),
		withRBAC("broad group can patch one account by wildcard", CheckGroupAccess,
			"group system:unauthenticated can patch serviceaccounts "+account,
			namedClusterGrant("named-patch", rbacv1.Subject{Kind: rbacv1.GroupKind, Name: "system:unauthenticated"},
				rbacv1.PolicyRule{APIGroups: []string{"*"}, Resources: []string{"*"}, Verbs: []string{"*"}, ResourceNames: []string{account}})),
		withRBAC("API server can patch one account", CheckAPIServerRights,
			"the API server "+testAPIServerUser+" can patch serviceaccounts "+account+" (RoleBinding "+testNamespace+"/named-patch)",
			[]runtime.Object{
				&rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: "named-patch", Namespace: testNamespace}, Rules: []rbacv1.PolicyRule{{
					APIGroups: []string{""}, Resources: []string{"serviceaccounts"}, Verbs: []string{"patch"}, ResourceNames: []string{account}}}},
				&rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: "named-patch", Namespace: testNamespace}, Subjects: []rbacv1.Subject{apiServerSA},
					RoleRef: rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: "named-patch"}},
			}),
		withAllow("broad group can mint tokens", CheckGroupAccess, "group system:authenticated can create serviceaccounts/token", "system:authenticated create serviceaccounts/token"),
		withAllow("broad group can create accounts", CheckGroupAccess, "group system:unauthenticated can create serviceaccounts", "system:unauthenticated create serviceaccounts"),
		withAllow("broad group can patch accounts", CheckGroupAccess, "group system:serviceaccounts can patch serviceaccounts", "system:serviceaccounts patch serviceaccounts"),
		withAllow("broad group can create secrets", CheckGroupAccess, "group system:authenticated can create secrets", "system:authenticated create secrets"),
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
		{name: "missing admission policy", check: CheckAdmissionPolicies, reason: ReasonNamespaceHardeningDrift,
			detail: "ValidatingAdmissionPolicy " + NoTokenSecretsPolicyName + " is missing",
			drift: func(t *testing.T, kube *fake.Clientset, _ *rbacState) {
				must(t, kube.AdmissionregistrationV1().ValidatingAdmissionPolicies().Delete(context.Background(), NoTokenSecretsPolicyName, metav1.DeleteOptions{}))
			},
			restore: func(t *testing.T, kube *fake.Clientset, _ *rbacState) {
				_, err := kube.AdmissionregistrationV1().ValidatingAdmissionPolicies().Create(context.Background(), admissionPolicy(NoTokenSecretsPolicyName), metav1.CreateOptions{})
				must(t, err)
			}},
		{name: "missing admission binding", check: CheckAdmissionPolicies, reason: ReasonNamespaceHardeningDrift,
			detail: "ValidatingAdmissionPolicyBinding " + RBACFromGitOpsPolicyName + " is missing",
			drift: func(t *testing.T, kube *fake.Clientset, _ *rbacState) {
				must(t, kube.AdmissionregistrationV1().ValidatingAdmissionPolicyBindings().Delete(context.Background(), RBACFromGitOpsPolicyName, metav1.DeleteOptions{}))
			},
			restore: func(t *testing.T, kube *fake.Clientset, _ *rbacState) {
				_, err := kube.AdmissionregistrationV1().ValidatingAdmissionPolicyBindings().Create(context.Background(), admissionBinding(RBACFromGitOpsPolicyName), metav1.CreateOptions{})
				must(t, err)
			}},
		withAdmission("binding only audits", "does not deny", auditOnly, admissionBinding(NoTokenSecretsPolicyName)),
		withAdmission("binding binds another policy", "does not bind policy "+RBACFromGitOpsPolicyName, otherPolicy, admissionBinding(RBACFromGitOpsPolicyName)),
		withAdmission("binding selects another namespace", "does not select namespace "+testNamespace, otherNamespace, admissionBinding(NoTokenSecretsPolicyName)),
		withAdmission("policy fails open", "does not fail closed", failOpen, admissionPolicy(RBACFromGitOpsPolicyName)),
		withAdmission("binding excludes resources", "excludes resources", excluding, admissionBinding(NoTokenSecretsPolicyName)),
		withAdmission("binding has an object selector", "object selector", objectSelector, admissionBinding(RBACFromGitOpsPolicyName)),
		withAdmission("binding narrows the resources", "does not match CREATE of rolebindings", narrowBinding, admissionBinding(RBACFromGitOpsPolicyName)),
		withAdmission("policy does not match delete", "does not match DELETE of roles", noDelete, admissionPolicy(RBACFromGitOpsPolicyName)),
		withAdmission("policy matches another resource", "does not match CREATE of secrets", configMaps, admissionPolicy(NoTokenSecretsPolicyName)),
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kube, state, checker, observer := newCheckerFixture(t)
			if tc.ruleDrift != nil {
				state.rules = tc.ruleDrift
				tc.restore = func(_ *testing.T, _ *fake.Clientset, s *rbacState) { s.rules = neededRules() }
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

// The control plane's extra rights, including the cluster-wide rights of its
// base ClusterRole, are a documented trust root and not drift.
// Verifies: PLAT-PSA-29.19
func TestNamespaceCheckIgnoresExtraControlPlaneRights(t *testing.T) {
	kube, state, checker, _ := newCheckerFixture(t)
	state.rules = append(neededRules(),
		authorizationv1.ResourceRule{APIGroups: []string{""}, Resources: []string{"namespaces", "secrets", "serviceaccounts", "pods"}, Verbs: []string{"get", "list", "watch", "create", "update", "patch", "delete"}},
		authorizationv1.ResourceRule{APIGroups: []string{""}, Resources: []string{"serviceaccounts/token"}, Verbs: []string{"create"}, ResourceNames: []string{"hypershell-controller"}},
		authorizationv1.ResourceRule{APIGroups: []string{"rbac.authorization.k8s.io"}, Resources: []string{"roles", "rolebindings"}, Verbs: []string{"*"}})
	// A grant limited to names that are not account ServiceAccounts, such as
	// the base ClusterRole's token right for two named accounts, is not drift.
	create, _ := createRBAC(namedClusterGrant("vault-tokens", rbacv1.Subject{Kind: rbacv1.GroupKind, Name: "system:authenticated"},
		rbacv1.PolicyRule{APIGroups: []string{""}, Resources: []string{"serviceaccounts/token"}, Verbs: []string{"create"},
			ResourceNames: []string{"openshell-gateway", "hypershell-controller"}})...)
	create(t, kube, state)
	result, err := checker.Check(context.Background())
	if err != nil || !result.OK() {
		t.Fatalf("result = %+v %v, want no drift", result, err)
	}
}

// A Forbidden list of the RBAC bindings fails closed for both rights checks.
// Verifies: PLAT-PSA-29.19
func TestNamedGrantScanForbiddenIsDrift(t *testing.T) {
	kube, _, checker, observer := newCheckerFixture(t)
	kube.PrependReactor("list", "clusterrolebindings", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Group: "rbac.authorization.k8s.io", Resource: "clusterrolebindings"}, "", errors.New("denied"))
	})
	result, err := checker.Check(context.Background())
	if err != nil || result.Reason != ReasonRBACDrift || !strings.Contains(result.Message, "list ClusterRoleBindings is forbidden") {
		t.Fatalf("result = %+v %v, want RBACDrift", result, err)
	}
	if facts := observer.last(); !facts[CheckAPIServerRights] || !facts[CheckGroupAccess] {
		t.Fatalf("facts = %v", facts)
	}
}

// NotFound and Forbidden on the namespace both report NamespaceUnavailable,
// and the other checks are not run (#1294 Decision 24 amendment, item 4).
// Verifies: PLAT-PSA-29.11
func TestNamespaceCheckUnavailableNamespace(t *testing.T) {
	notFound := func(t *testing.T, kube *fake.Clientset) {
		must(t, kube.CoreV1().Namespaces().Delete(context.Background(), testNamespace, metav1.DeleteOptions{}))
	}
	forbidden := func(_ *testing.T, kube *fake.Clientset) {
		deny := func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "namespaces"}, testNamespace, errors.New("denied"))
		}
		kube.PrependReactor("get", "namespaces", deny)
		kube.PrependReactor("list", "serviceaccounts", deny)
	}
	for name, makeUnavailable := range map[string]func(*testing.T, *fake.Clientset){"not found": notFound, "forbidden": forbidden} {
		t.Run(name, func(t *testing.T) {
			kube, _, checker, observer := newCheckerFixture(t)
			makeUnavailable(t, kube)
			result, err := checker.Check(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if result.Reason != ReasonNamespaceUnavailable || !strings.Contains(result.Message, "missing, or the control plane has no rights in it") {
				t.Fatalf("result = %+v, want NamespaceUnavailable", result)
			}
			if facts := observer.last(); len(facts) != 1 || !facts[CheckNamespace] {
				t.Fatalf("facts = %v, want only the namespace fact", facts)
			}
		})
	}
	// A Forbidden namespace read with rights in the namespace (only the
	// namespace Role) is available.
	t.Run("namespace read forbidden, rights in it", func(t *testing.T) {
		kube, _, checker, _ := newCheckerFixture(t)
		kube.PrependReactor("get", "namespaces", func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "namespaces"}, testNamespace, errors.New("denied"))
		})
		result, err := checker.Check(context.Background())
		if err != nil || !result.OK() {
			t.Fatalf("result = %+v %v, want no drift", result, err)
		}
		// The selection is still checked, by the kubernetes.io/metadata.name
		// label that Kubernetes sets on every namespace.
		other := admissionBinding(NoTokenSecretsPolicyName)
		other.Spec.MatchResources.NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"] = "elsewhere"
		_, err = kube.AdmissionregistrationV1().ValidatingAdmissionPolicyBindings().Update(context.Background(), other, metav1.UpdateOptions{})
		must(t, err)
		result, err = checker.Check(context.Background())
		if err != nil || result.Reason != ReasonNamespaceHardeningDrift || !strings.Contains(result.Message, "does not select namespace") {
			t.Fatalf("result = %+v %v, want NamespaceHardeningDrift on the selection", result, err)
		}
	})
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
// reason and its client stays enabled; after the namespace matches again the accounts report Ready.
// Before the first complete check no condition is written.
// Verifies: PLAT-PSA-29.19
func TestReconcilerReportsNamespaceDrift(t *testing.T) {
	h := newHarness(t, false, hardeningObjects(), account(testID, 1), account("Second", 1))
	state := &rbacState{rules: neededRules(), allowed: baseAllowed()}
	installRBAC(h.kube, state)
	observer := &recordingObserver{}
	h.r.guard = &namespaceGuard{checker: newChecker(h.kube, observer), logger: slog.Default()}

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
		// Drift only reports IdentityReady=False; it does not disable the
		// client (#1294 Decision 24 amendment, item 3).
		if c := h.kc.client(id); c == nil || !c.enabled {
			t.Fatalf("%s client was disabled on drift", id)
		}
	}

	state.allowed = baseAllowed()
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

// Wildcards, subresource wildcards, and resource names count as the rights
// they cover. Only missing rights are drift.
func TestEvaluateRulesWildcards(t *testing.T) {
	sa := authorizationv1.ResourceRule{APIGroups: []string{""}, Resources: []string{"serviceaccounts"}, Verbs: []string{"*"}}
	cases := []struct {
		name  string
		rules []authorizationv1.ResourceRule
		want  string
	}{
		{"wildcard everything", []authorizationv1.ResourceRule{{APIGroups: []string{"*"}, Resources: []string{"*"}, Verbs: []string{"*"}}}, ""},
		{"wildcard verb on serviceaccounts", []authorizationv1.ResourceRule{sa, neededRules()[1], neededRules()[2], neededRules()[3]}, ""},
		{"no secrets list right", []authorizationv1.ResourceRule{sa, neededRules()[1], neededRules()[2]}, "list secrets"},
		{"secrets list right limited to one name", []authorizationv1.ResourceRule{sa, neededRules()[1], neededRules()[2],
			{APIGroups: []string{""}, Resources: []string{"secrets"}, Verbs: []string{"list"}, ResourceNames: []string{"one"}}}, "list secrets"},
		{"wildcard verb, no quota", []authorizationv1.ResourceRule{sa, neededRules()[2]}, "get resourcequotas"},
		{"subresource wildcard is not the parent", []authorizationv1.ResourceRule{
			{APIGroups: []string{""}, Resources: []string{"serviceaccounts/*"}, Verbs: []string{"*"}}, neededRules()[1], neededRules()[2]}, "get serviceaccounts"},
		{"network policy right in the core group", []authorizationv1.ResourceRule{neededRules()[0], neededRules()[1],
			{APIGroups: []string{""}, Resources: []string{"networkpolicies"}, Verbs: []string{"get"}}}, "get networkpolicies.networking.k8s.io"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := strings.Join(EvaluateRules(authorizationv1.SubjectRulesReviewStatus{ResourceRules: tc.rules}), "; ")
			if tc.want == "" && got != "" || !strings.Contains(got, tc.want) {
				t.Fatalf("problems = %q, want %q", got, tc.want)
			}
		})
	}
	token := right{verb: "create", resource: "serviceaccounts", subresource: "token"}
	if !ruleGrants(authorizationv1.ResourceRule{APIGroups: []string{""}, Resources: []string{"*/token"}, Verbs: []string{"create"}}, token) {
		t.Fatal("*/token grants serviceaccounts/token in Kubernetes RBAC")
	}
	if ruleGrants(authorizationv1.ResourceRule{APIGroups: []string{""}, Resources: []string{"serviceaccounts/*"}, Verbs: []string{"create"}}, token) {
		t.Fatal("serviceaccounts/* does not grant serviceaccounts/token in Kubernetes RBAC")
	}
	if got := EvaluateRules(authorizationv1.SubjectRulesReviewStatus{ResourceRules: neededRules(), Incomplete: true}); len(got) != 0 {
		t.Fatalf("an incomplete review that grants every needed right reported %v", got)
	}
	got := EvaluateRules(authorizationv1.SubjectRulesReviewStatus{ResourceRules: neededRules()[:1], Incomplete: true})
	if !strings.Contains(strings.Join(got, "; "), "incomplete") {
		t.Fatalf("an incomplete review with missing rights must say so: %v", got)
	}
}

// A failed first self-check is retried by the account retries, not only by
// the next full pass, and no account converges while the state is unknown.
// Verifies: PLAT-PSA-29.19
func TestFailedFirstSelfCheckIsRetriedBeforeTheNextPass(t *testing.T) {
	h := newHarness(t, false, hardeningObjects(), account(testID, 1))
	state := &rbacState{rules: neededRules(), allowed: baseAllowed(), rulesErr: errors.New("apiserver unavailable")}
	installRBAC(h.kube, state)
	h.r.guard = &namespaceGuard{checker: newChecker(h.kube, nil), logger: slog.Default(), retryAfter: time.Nanosecond}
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
