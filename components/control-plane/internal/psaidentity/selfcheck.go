package psaidentity

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	authorizationv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/kubernetes"
)

// Reasons of the namespace self-check (#1294 Decision 24 and its amendment).
// In the IdentityReady table they come after NotConfigured and
// NamespaceUnavailable, and before every per-account reason.
const (
	ReasonRBACDrift               = "RBACDrift"
	ReasonNamespaceHardeningDrift = "NamespaceHardeningDrift"
	// ReasonNotConfigured is reported when
	// HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE is unset (#1294 Decision 25).
	ReasonNotConfigured = "NotConfigured"
)

// Names of the namespace hardening objects that the deployment configuration
// provides (PLAT-PSA-29, "Deployment configuration"). The two
// ValidatingAdmissionPolicy objects are cluster-scoped, and each has a
// ValidatingAdmissionPolicyBinding of the same name.
const (
	ResourceQuotaName = "no-pods"
	NetworkPolicyName = "default-deny"
	// NoTokenSecretsPolicyName denies create and update of a Secret of type
	// kubernetes.io/service-account-token in the account namespace.
	NoTokenSecretsPolicyName = "hypershell-psa-no-token-secrets"
	// RBACFromGitOpsPolicyName denies create, update, and delete of a Role or
	// RoleBinding in the account namespace by anyone but the Argo CD
	// application controller.
	RBACFromGitOpsPolicyName = "hypershell-psa-rbac-from-gitops"
)

// AdmissionPolicyNames lists both admission policies, in check order.
var AdmissionPolicyNames = []string{NoTokenSecretsPolicyName, RBACFromGitOpsPolicyName}

// Check names of the hypershell_psa_namespace_drift{check} metric.
const (
	CheckNamespace         = "namespace"
	CheckSelfRules         = "self_rules"
	CheckAPIServerRights   = "api_server_rights"
	CheckGroupAccess       = "group_access"
	CheckResourceQuota     = "resource_quota"
	CheckNetworkPolicy     = "network_policy"
	CheckAdmissionPolicies = "admission_policies"
)

// AllChecks lists every check, in evaluation order.
var AllChecks = []string{
	CheckNamespace, CheckSelfRules, CheckAPIServerRights, CheckGroupAccess,
	CheckResourceQuota, CheckNetworkPolicy, CheckAdmissionPolicies,
}

// right is one action on a resource in the namespace.
type right struct {
	verb, group, resource, subresource string
	// name is the object name when only one object needs the right.
	name string
}

func (r right) String() string {
	resource := r.resource
	if r.subresource != "" {
		resource += "/" + r.subresource
	}
	if r.group != "" {
		resource += "." + r.group
	}
	if r.name != "" {
		resource += " " + r.name
	}
	return r.verb + " " + resource
}

// requiredSelfRights are the rights the control plane needs in the namespace.
// Its cluster-wide rights also cover the namespace; they are a documented
// trust root, not drift (#1294 Decision 24 amendment, item 2).
var requiredSelfRights = []right{
	{verb: "get", resource: "serviceaccounts"},
	{verb: "list", resource: "serviceaccounts"},
	{verb: "watch", resource: "serviceaccounts"},
	{verb: "create", resource: "serviceaccounts"},
	{verb: "patch", resource: "serviceaccounts"},
	{verb: "delete", resource: "serviceaccounts"},
	// The metadata-only check of an OpenShift registry pull secret (PLAT-PSA-29,
	// Account ServiceAccount match). No get or watch of a Secret is needed.
	{verb: "list", resource: "secrets"},
	{verb: "get", resource: "resourcequotas", name: ResourceQuotaName},
	{verb: "get", group: "networking.k8s.io", resource: "networkpolicies", name: NetworkPolicyName},
}

// apiServerRequiredRights are the rights the API server (the token minter)
// SHALL have in the namespace.
var apiServerRequiredRights = []right{
	{verb: "create", resource: "serviceaccounts", subresource: "token"},
}

// apiServerForbiddenRights are the rights the API server SHALL NOT have in the
// namespace.
var apiServerForbiddenRights = []right{
	{verb: "create", resource: "pods"},
	{verb: "create", resource: "secrets"},
	{verb: "create", group: "rbac.authorization.k8s.io", resource: "roles"},
	{verb: "create", group: "rbac.authorization.k8s.io", resource: "rolebindings"},
	{verb: "get", resource: "secrets"},
	{verb: "list", resource: "secrets"},
	{verb: "update", resource: "serviceaccounts"},
	{verb: "patch", resource: "serviceaccounts"},
}

// broadGroups must not be able to mint tokens, write ServiceAccounts, or create
// Secrets in the namespace.
var broadGroups = []string{"system:authenticated", "system:unauthenticated", "system:serviceaccounts"}

// groupForbiddenRights are the rights that no broad group may hold.
var groupForbiddenRights = []right{
	{verb: "create", resource: "serviceaccounts", subresource: "token"},
	{verb: "create", resource: "serviceaccounts"},
	{verb: "patch", resource: "serviceaccounts"},
	{verb: "create", resource: "secrets"},
}

// A SubjectAccessReview without an object name does not see a grant that RBAC
// limits to resourceNames. The self-check finds such grants with a scan of the
// RBAC bindings instead of a review per account, so its cost does not grow
// with the number of accounts. Kubernetes cannot limit create of a new object
// by name, so only these rights need the scan.
var (
	apiServerNamedRights = []right{
		{verb: "update", resource: "serviceaccounts"},
		{verb: "patch", resource: "serviceaccounts"},
	}
	groupNamedRights = []right{
		{verb: "create", resource: "serviceaccounts", subresource: "token"},
		{verb: "patch", resource: "serviceaccounts"},
	}
)

// DriftResult is the outcome of one complete namespace self-check.
type DriftResult struct {
	// Reason is empty when every check passed, else
	// ReasonNamespaceUnavailable, ReasonRBACDrift, or
	// ReasonNamespaceHardeningDrift, in that order of precedence.
	Reason string
	// Message names each right or object that does not match.
	Message string
	// Drift has one entry per evaluated check: true when that check found
	// drift.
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

// NamespaceChecker runs the self-check of the account namespace (#1294
// Decision 24 and its amendment, PLAT-PSA-29). It compares what matters, not
// exact sets:
//
//   - the namespace is available to the control plane;
//   - the control plane has the rights it needs (SelfSubjectRulesReview);
//   - the API server can mint tokens and has none of the forbidden rights
//     (SubjectAccessReview);
//   - no broad group can mint tokens, write ServiceAccounts, or create Secrets
//     (SubjectAccessReview);
//   - the quota, the network policy, and both admission policies with their
//     bindings exist and hold.
type NamespaceChecker struct {
	Kube      kubernetes.Interface
	Namespace string
	// APIServerUser is the Kubernetes user of the API server, the token
	// minter: system:serviceaccount:<namespace>:<name>.
	APIServerUser string
	Observer      DriftObserver
}

// Check runs every check once. An error means at least one check could not be
// evaluated (a failed read, STD-RCON-08): the caller keeps the last result. A
// Forbidden answer is not an error: a right that the check needs and does not
// have is drift, so the check fails closed. When the namespace is unavailable,
// the other checks are not run: they would only repeat that fact.
func (c *NamespaceChecker) Check(ctx context.Context) (DriftResult, error) {
	result := DriftResult{Drift: map[string]bool{}}
	var errs []error
	record := func(check string, problems []string, err error) []string {
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", check, err))
			return nil
		}
		result.Drift[check] = len(problems) > 0
		if c.Observer != nil {
			c.Observer.NamespaceDrift(ctx, check, len(problems) > 0, strings.Join(problems, "; "))
		}
		return problems
	}
	namespace, unavailable, err := c.checkNamespace(ctx)
	unavailableProblems := record(CheckNamespace, unavailable, err)
	if err != nil {
		return DriftResult{}, errors.Join(errs...)
	}
	if len(unavailableProblems) > 0 {
		result.Reason = ReasonNamespaceUnavailable
		result.Message = fmt.Sprintf("namespace %s is missing, or the control plane has no rights in it: %s",
			c.Namespace, strings.Join(unavailableProblems, "; "))
		return result, nil
	}
	var rbac, hardening []string
	problems, err := c.checkSelfRules(ctx)
	rbac = append(rbac, record(CheckSelfRules, problems, err)...)
	if apiNamed, groupNamed, scanErr := c.namedGrants(ctx); scanErr != nil {
		record(CheckAPIServerRights, nil, scanErr)
		record(CheckGroupAccess, nil, scanErr)
	} else {
		problems, err = c.checkAPIServerRights(ctx)
		rbac = append(rbac, record(CheckAPIServerRights, append(problems, apiNamed...), err)...)
		problems, err = c.checkGroups(ctx)
		rbac = append(rbac, record(CheckGroupAccess, append(problems, groupNamed...), err)...)
	}
	problems, err = c.checkQuota(ctx)
	hardening = append(hardening, record(CheckResourceQuota, problems, err)...)
	problems, err = c.checkNetworkPolicy(ctx)
	hardening = append(hardening, record(CheckNetworkPolicy, problems, err)...)
	problems, err = c.checkAdmissionPolicies(ctx, namespace)
	hardening = append(hardening, record(CheckAdmissionPolicies, problems, err)...)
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

// checkNamespace reports the namespace unavailable when Kubernetes answers
// NotFound or Forbidden for it. With only the namespace Role, a missing
// namespace answers Forbidden, so both mean the same (#1294 Decision 24
// amendment, item 4). It returns the namespace when the control plane can read
// it, for the scope check of the admission policies.
func (c *NamespaceChecker) checkNamespace(ctx context.Context) (*corev1.Namespace, []string, error) {
	namespace, err := c.Kube.CoreV1().Namespaces().Get(ctx, c.Namespace, metav1.GetOptions{})
	switch {
	case err == nil:
		return namespace, nil, nil
	case apierrors.IsNotFound(err):
		return nil, []string{"namespace " + c.Namespace + " does not exist"}, nil
	case !apierrors.IsForbidden(err):
		return nil, nil, fmt.Errorf("get namespace %s: %w", c.Namespace, err)
	}
	// The control plane may hold only the namespace Role. A list of the
	// account ServiceAccounts then shows whether it has rights in the
	// namespace.
	_, err = c.Kube.CoreV1().ServiceAccounts(c.Namespace).List(ctx, metav1.ListOptions{Limit: 1})
	switch {
	case err == nil:
		return nil, nil, nil
	case apierrors.IsNotFound(err), apierrors.IsForbidden(err):
		return nil, []string{"list serviceaccounts in " + c.Namespace + " is " + strings.ToLower(string(apierrors.ReasonForError(err)))}, nil
	default:
		return nil, nil, fmt.Errorf("list serviceaccounts in %s: %w", c.Namespace, err)
	}
}

// checkSelfRules requires the rights the control plane needs in the namespace.
// Extra rights are not drift: the control plane's cluster-wide rights are a
// documented trust root.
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

// EvaluateRules returns one problem for each right that the control plane
// needs and that status does not grant. A right the review does not show is
// missing; when the review is incomplete, the problem says so, because the
// right may exist in a rule the review could not evaluate.
func EvaluateRules(status authorizationv1.SubjectRulesReviewStatus) []string {
	var missing []string
	for _, need := range requiredSelfRights {
		if !slices.ContainsFunc(status.ResourceRules, func(rule authorizationv1.ResourceRule) bool { return ruleGrants(rule, need) }) {
			missing = append(missing, need.String())
		}
	}
	if len(missing) == 0 {
		return nil
	}
	problems := []string{"the control plane is missing " + strings.Join(missing, ", ")}
	if status.Incomplete {
		problems = append(problems, "the rules review is incomplete: "+status.EvaluationError)
	}
	return problems
}

// ruleGrants reports whether rule grants need. A rule limited to resource
// names grants need only when need names one of those objects.
func ruleGrants(rule authorizationv1.ResourceRule, need right) bool {
	if !slices.Contains(rule.Verbs, need.verb) && !slices.Contains(rule.Verbs, "*") {
		return false
	}
	if !slices.Contains(rule.APIGroups, need.group) && !slices.Contains(rule.APIGroups, "*") {
		return false
	}
	resource := need.resource
	if need.subresource != "" {
		resource += "/" + need.subresource
	}
	// The RBAC matching of Kubernetes: "*", the exact resource, or
	// "*/<subresource>" for a subresource.
	resourceOK := slices.Contains(rule.Resources, resource) || slices.Contains(rule.Resources, "*")
	if !resourceOK && need.subresource != "" {
		resourceOK = slices.Contains(rule.Resources, "*/"+need.subresource)
	}
	if !resourceOK {
		return false
	}
	if len(rule.ResourceNames) > 0 {
		return need.name != "" && slices.Contains(rule.ResourceNames, need.name)
	}
	return true
}

// checkAPIServerRights runs one SubjectAccessReview per right of the API
// server: it SHALL be able to mint tokens, and SHALL hold no forbidden right.
func (c *NamespaceChecker) checkAPIServerRights(ctx context.Context) ([]string, error) {
	groups, err := serviceAccountGroups(c.APIServerUser)
	if err != nil {
		return []string{err.Error()}, nil
	}
	var problems []string
	for _, need := range apiServerRequiredRights {
		allowed, err := c.access(ctx, c.APIServerUser, groups, need)
		if err != nil {
			return nil, err
		}
		if allowed == nil {
			return []string{sarForbidden}, nil
		}
		if !*allowed {
			problems = append(problems, fmt.Sprintf("the API server %s cannot %s", c.APIServerUser, need))
		}
	}
	for _, forbidden := range apiServerForbiddenRights {
		allowed, err := c.access(ctx, c.APIServerUser, groups, forbidden)
		if err != nil {
			return nil, err
		}
		if allowed == nil {
			return []string{sarForbidden}, nil
		}
		if *allowed {
			problems = append(problems, fmt.Sprintf("the API server %s can %s", c.APIServerUser, forbidden))
		}
	}
	return problems, nil
}

// serviceAccountGroups returns the groups Kubernetes gives the ServiceAccount
// user, so that a review also sees the rights granted to those groups.
func serviceAccountGroups(user string) ([]string, error) {
	parts := strings.Split(user, ":")
	if len(parts) != 4 || parts[0] != "system" || parts[1] != "serviceaccount" || parts[2] == "" || parts[3] == "" {
		return nil, fmt.Errorf("the API server user %q is not system:serviceaccount:<namespace>:<name>", user)
	}
	return []string{"system:serviceaccounts", "system:serviceaccounts:" + parts[2], "system:authenticated"}, nil
}

const sarForbidden = "SubjectAccessReview is forbidden: the control plane needs create on subjectaccessreviews"

// access runs one SubjectAccessReview in the namespace. It returns nil when
// the review itself is forbidden.
func (c *NamespaceChecker) access(ctx context.Context, user string, groups []string, r right) (*bool, error) {
	review, err := c.Kube.AuthorizationV1().SubjectAccessReviews().Create(ctx, &authorizationv1.SubjectAccessReview{
		Spec: authorizationv1.SubjectAccessReviewSpec{
			User:   user,
			Groups: groups,
			ResourceAttributes: &authorizationv1.ResourceAttributes{
				Namespace: c.Namespace, Verb: r.verb, Group: r.group, Resource: r.resource, Subresource: r.subresource,
			},
		},
	}, metav1.CreateOptions{})
	if apierrors.IsForbidden(err) {
		return nil, nil
	}
	if err != nil {
		who := user
		if who == "" {
			who = strings.Join(groups, ",")
		}
		return nil, fmt.Errorf("SubjectAccessReview for %s %s: %w", who, r, err)
	}
	allowed := review.Status.Allowed
	return &allowed, nil
}

// checkGroups runs one SubjectAccessReview per broad group and right. Any
// allowed right is drift.
func (c *NamespaceChecker) checkGroups(ctx context.Context) ([]string, error) {
	var problems []string
	for _, group := range broadGroups {
		for _, forbidden := range groupForbiddenRights {
			allowed, err := c.access(ctx, "", []string{group}, forbidden)
			if err != nil {
				return nil, err
			}
			if allowed == nil {
				return []string{sarForbidden}, nil
			}
			if *allowed {
				problems = append(problems, fmt.Sprintf("group %s can %s", group, forbidden))
			}
		}
	}
	return problems, nil
}

// namedGrants scans the ClusterRoleBindings and the RoleBindings of the
// namespace for a rule limited to account ServiceAccount names (NamePrefix)
// that gives the API server or a broad group a forbidden right. It makes four
// paged lists per pass, whatever the number of accounts. A Forbidden list is
// drift of both checks; another failed list is unknown.
func (c *NamespaceChecker) namedGrants(ctx context.Context) (apiServer, groups []string, err error) {
	rbacClient := c.Kube.RbacV1()
	var clusterRoleBindings []rbacv1.ClusterRoleBinding
	var roleBindings []rbacv1.RoleBinding
	clusterRoles := map[string][]rbacv1.PolicyRule{}
	roles := map[string][]rbacv1.PolicyRule{}
	lists := []struct {
		what string
		list func(metav1.ListOptions) (string, error)
	}{
		{"ClusterRoleBindings", func(o metav1.ListOptions) (string, error) {
			l, err := rbacClient.ClusterRoleBindings().List(ctx, o)
			if err != nil {
				return "", err
			}
			clusterRoleBindings = append(clusterRoleBindings, l.Items...)
			return l.Continue, nil
		}},
		{"ClusterRoles", func(o metav1.ListOptions) (string, error) {
			l, err := rbacClient.ClusterRoles().List(ctx, o)
			if err != nil {
				return "", err
			}
			for i := range l.Items {
				clusterRoles[l.Items[i].Name] = l.Items[i].Rules
			}
			return l.Continue, nil
		}},
		{"RoleBindings in " + c.Namespace, func(o metav1.ListOptions) (string, error) {
			l, err := rbacClient.RoleBindings(c.Namespace).List(ctx, o)
			if err != nil {
				return "", err
			}
			roleBindings = append(roleBindings, l.Items...)
			return l.Continue, nil
		}},
		{"Roles in " + c.Namespace, func(o metav1.ListOptions) (string, error) {
			l, err := rbacClient.Roles(c.Namespace).List(ctx, o)
			if err != nil {
				return "", err
			}
			for i := range l.Items {
				roles[l.Items[i].Name] = l.Items[i].Rules
			}
			return l.Continue, nil
		}},
	}
	for _, l := range lists {
		options := metav1.ListOptions{Limit: 500}
		for {
			next, err := l.list(options)
			if apierrors.IsForbidden(err) {
				problem := "list " + l.what + " is forbidden: named grants cannot be checked"
				return []string{problem}, []string{problem}, nil
			}
			if err != nil {
				return nil, nil, fmt.Errorf("list %s: %w", l.what, err)
			}
			if next == "" {
				break
			}
			options.Continue = next
		}
	}
	// An invalid API server user is reported by checkAPIServerRights; the
	// scan then matches only its exact user and ServiceAccount subjects.
	apiGroups, _ := serviceAccountGroups(c.APIServerUser)
	check := func(binding string, subjects []rbacv1.Subject, rules []rbacv1.PolicyRule) {
		for _, subject := range subjects {
			if subject.Kind == rbacv1.GroupKind && slices.Contains(broadGroups, subject.Name) {
				for _, need := range groupNamedRights {
					if names := namedGrant(rules, need); len(names) > 0 {
						groups = append(groups, fmt.Sprintf("group %s can %s %s (%s)", subject.Name, need, strings.Join(names, ","), binding))
					}
				}
			}
			if c.isAPIServer(subject, apiGroups) {
				for _, need := range apiServerNamedRights {
					if names := namedGrant(rules, need); len(names) > 0 {
						apiServer = append(apiServer, fmt.Sprintf("the API server %s can %s %s (%s)", c.APIServerUser, need, strings.Join(names, ","), binding))
					}
				}
			}
		}
	}
	for i := range clusterRoleBindings {
		b := &clusterRoleBindings[i]
		if b.RoleRef.Kind == "ClusterRole" {
			check("ClusterRoleBinding "+b.Name, b.Subjects, clusterRoles[b.RoleRef.Name])
		}
	}
	for i := range roleBindings {
		b := &roleBindings[i]
		rules := roles[b.RoleRef.Name]
		if b.RoleRef.Kind == "ClusterRole" {
			rules = clusterRoles[b.RoleRef.Name]
		}
		check("RoleBinding "+c.Namespace+"/"+b.Name, b.Subjects, rules)
	}
	return apiServer, groups, nil
}

// isAPIServer reports whether subject names the API server: its
// ServiceAccount, its user, or one of the groups Kubernetes gives it.
func (c *NamespaceChecker) isAPIServer(subject rbacv1.Subject, groups []string) bool {
	switch subject.Kind {
	case rbacv1.ServiceAccountKind:
		return "system:serviceaccount:"+subject.Namespace+":"+subject.Name == c.APIServerUser
	case rbacv1.UserKind:
		return subject.Name == c.APIServerUser
	case rbacv1.GroupKind:
		return slices.Contains(groups, subject.Name)
	}
	return false
}

// namedGrant returns the account ServiceAccount names (NamePrefix) for which
// a rule limited to resource names grants need. Rules without resource names
// are covered by the SubjectAccessReviews.
func namedGrant(rules []rbacv1.PolicyRule, need right) []string {
	var names []string
	for _, rule := range rules {
		if len(rule.ResourceNames) == 0 {
			continue
		}
		grants := ruleGrants(authorizationv1.ResourceRule{
			Verbs: rule.Verbs, APIGroups: rule.APIGroups, Resources: rule.Resources,
		}, need)
		if !grants {
			continue
		}
		for _, name := range rule.ResourceNames {
			if strings.HasPrefix(name, NamePrefix) && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	return names
}

// checkQuota requires the ResourceQuota no-pods with a hard pods limit of 0.
func (c *NamespaceChecker) checkQuota(ctx context.Context) ([]string, error) {
	quota, err := c.Kube.CoreV1().ResourceQuotas(c.Namespace).Get(ctx, ResourceQuotaName, metav1.GetOptions{})
	if problems, err := readProblems("ResourceQuota "+ResourceQuotaName, err); problems != nil || err != nil {
		return problems, err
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
	if problems, err := readProblems("NetworkPolicy "+NetworkPolicyName, err); problems != nil || err != nil {
		return problems, err
	}
	if !DefaultDeny(policy) {
		return []string{"NetworkPolicy " + NetworkPolicyName + " is not default deny"}, nil
	}
	return nil, nil
}

// admissionRequest is one request that an admission policy SHALL match.
type admissionRequest struct {
	group, resource string
	operation       admissionregistrationv1.OperationType
}

// admissionCoverage holds the requests that each admission policy and its
// binding SHALL match in the namespace.
var admissionCoverage = map[string][]admissionRequest{
	NoTokenSecretsPolicyName: {
		{resource: "secrets", operation: admissionregistrationv1.Create},
		{resource: "secrets", operation: admissionregistrationv1.Update},
	},
	RBACFromGitOpsPolicyName: {
		{group: "rbac.authorization.k8s.io", resource: "roles", operation: admissionregistrationv1.Create},
		{group: "rbac.authorization.k8s.io", resource: "roles", operation: admissionregistrationv1.Update},
		{group: "rbac.authorization.k8s.io", resource: "roles", operation: admissionregistrationv1.Delete},
		{group: "rbac.authorization.k8s.io", resource: "rolebindings", operation: admissionregistrationv1.Create},
		{group: "rbac.authorization.k8s.io", resource: "rolebindings", operation: admissionregistrationv1.Update},
		{group: "rbac.authorization.k8s.io", resource: "rolebindings", operation: admissionregistrationv1.Delete},
	},
}

// checkAdmissionPolicies requires both ValidatingAdmissionPolicy objects and
// their bindings: each policy fails closed, and each binding of the same name
// binds that policy with the Deny action. The policy and the binding SHALL
// select the namespace, match every request of admissionCoverage, and exclude
// nothing. The policy expressions belong to the deployment configuration and
// are not evaluated.
func (c *NamespaceChecker) checkAdmissionPolicies(ctx context.Context, namespace *corev1.Namespace) ([]string, error) {
	nsLabels := labels.Set{corev1.LabelMetadataName: c.Namespace}
	if namespace != nil {
		nsLabels = labels.Set(namespace.Labels)
	}
	var problems []string
	for _, name := range AdmissionPolicyNames {
		policy, err := c.Kube.AdmissionregistrationV1().ValidatingAdmissionPolicies().Get(ctx, name, metav1.GetOptions{})
		found, err := readProblems("ValidatingAdmissionPolicy "+name, err)
		if err != nil {
			return nil, err
		}
		if found != nil {
			problems = append(problems, found...)
		} else {
			if policy.Spec.FailurePolicy != nil && *policy.Spec.FailurePolicy != admissionregistrationv1.Fail {
				problems = append(problems, "ValidatingAdmissionPolicy "+name+" does not fail closed")
			}
			problems = append(problems, matchProblems("ValidatingAdmissionPolicy "+name, policy.Spec.MatchConstraints, true,
				nsLabels, c.Namespace, admissionCoverage[name])...)
		}
		binding, err := c.Kube.AdmissionregistrationV1().ValidatingAdmissionPolicyBindings().Get(ctx, name, metav1.GetOptions{})
		found, err = readProblems("ValidatingAdmissionPolicyBinding "+name, err)
		if err != nil {
			return nil, err
		}
		if found != nil {
			problems = append(problems, found...)
			continue
		}
		if binding.Spec.PolicyName != name {
			problems = append(problems, "ValidatingAdmissionPolicyBinding "+name+" does not bind policy "+name)
		}
		if !slices.Contains(binding.Spec.ValidationActions, admissionregistrationv1.Deny) {
			problems = append(problems, "ValidatingAdmissionPolicyBinding "+name+" does not deny")
		}
		problems = append(problems, matchProblems("ValidatingAdmissionPolicyBinding "+name, binding.Spec.MatchResources, false,
			nsLabels, c.Namespace, admissionCoverage[name])...)
	}
	return problems, nil
}

// matchProblems checks the match resources of a policy or a binding. They
// SHALL select the namespace, exclude no request, and use no object selector.
// A policy SHALL match every request in want; a binding without resource rules
// keeps the rules of its policy. When the control plane cannot read the
// namespace, nsLabels holds only the kubernetes.io/metadata.name label, which
// Kubernetes sets on every namespace.
func matchProblems(object string, match *admissionregistrationv1.MatchResources, policy bool,
	nsLabels labels.Set, namespace string, want []admissionRequest) []string {
	if match == nil {
		if policy {
			return []string{object + " has no match constraints"}
		}
		return nil
	}
	var problems []string
	if match.NamespaceSelector != nil {
		selector, err := metav1.LabelSelectorAsSelector(match.NamespaceSelector)
		if err != nil || !selector.Matches(nsLabels) {
			problems = append(problems, object+" does not select namespace "+namespace)
		}
	}
	if match.ObjectSelector != nil && (len(match.ObjectSelector.MatchLabels) > 0 || len(match.ObjectSelector.MatchExpressions) > 0) {
		problems = append(problems, object+" limits its objects with an object selector")
	}
	if len(match.ExcludeResourceRules) > 0 {
		problems = append(problems, object+" excludes resources")
	}
	if !policy && len(match.ResourceRules) == 0 {
		return problems
	}
	for _, request := range want {
		if !slices.ContainsFunc(match.ResourceRules, func(rule admissionregistrationv1.NamedRuleWithOperations) bool {
			return ruleMatches(rule, request)
		}) {
			problems = append(problems, fmt.Sprintf("%s does not match %s of %s", object, request.operation, request.resource))
		}
	}
	return problems
}

// ruleMatches reports whether rule matches every object of request in the
// namespace.
func ruleMatches(rule admissionregistrationv1.NamedRuleWithOperations, request admissionRequest) bool {
	if len(rule.ResourceNames) > 0 {
		return false
	}
	if rule.Scope != nil && *rule.Scope != admissionregistrationv1.AllScopes && *rule.Scope != admissionregistrationv1.NamespacedScope {
		return false
	}
	anyOr := func(values []string, value string) bool {
		return slices.Contains(values, "*") || slices.Contains(values, value)
	}
	operationOK := slices.ContainsFunc(rule.Operations, func(op admissionregistrationv1.OperationType) bool {
		return op == admissionregistrationv1.OperationAll || op == request.operation
	})
	return operationOK && anyOr(rule.APIGroups, request.group) && anyOr(rule.APIVersions, "v1") && anyOr(rule.Resources, request.resource)
}

// readProblems maps the error of a get of a hardening object: NotFound and
// Forbidden are drift (fail closed), another error is unknown. It returns nil
// and nil when the get succeeded.
func readProblems(object string, err error) ([]string, error) {
	switch {
	case err == nil:
		return nil, nil
	case apierrors.IsNotFound(err):
		return []string{object + " is missing"}, nil
	case apierrors.IsForbidden(err):
		return []string{"get " + object + " is forbidden"}, nil
	default:
		return nil, fmt.Errorf("get %s: %w", object, err)
	}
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
