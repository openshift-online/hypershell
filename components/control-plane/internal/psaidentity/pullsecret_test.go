package psaidentity

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
	metadatafake "k8s.io/client-go/metadata/fake"
	k8stesting "k8s.io/client-go/testing"
)

const (
	pullSuffix       = "q9w8e"
	openShiftManager = "openshift-service-account-controller"
)

// testPullSecret is the registry pull secret name that the OpenShift
// controller gives the ServiceAccount of testID.
var testPullSecret = ServiceAccountName(testID) + pullSecretInfix + pullSuffix

var serviceAccountsResource = corev1.SchemeGroupVersion.WithResource("serviceaccounts")

// fakeSecret is Secret metadata in the fake metadata API. PartialObjectMetadata
// holds no type, so the fake keeps the type next to the metadata.
type fakeSecret struct {
	name, secretType string
	annotations      map[string]string
}

// fakeSecretMetadata is a metadata-only API of Secrets in testNamespace. It
// honours the field selectors metadata.name and type, as the API server does,
// and records each request.
type fakeSecretMetadata struct {
	*metadatafake.FakeMetadataClient
	mu      sync.Mutex
	secrets map[string]fakeSecret
	listErr error
}

func newFakeSecretMetadata(secrets ...fakeSecret) *fakeSecretMetadata {
	f := &fakeSecretMetadata{
		FakeMetadataClient: metadatafake.NewSimpleMetadataClient(metadatafake.NewTestScheme()),
		secrets:            map[string]fakeSecret{},
	}
	for _, s := range secrets {
		f.put(s)
	}
	f.PrependReactor("*", "*", f.react)
	return f
}

func (f *fakeSecretMetadata) put(s fakeSecret) {
	if s.name == "" {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.secrets[s.name] = s
}

func (f *fakeSecretMetadata) setListErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listErr = err
}

func (f *fakeSecretMetadata) react(action k8stesting.Action) (bool, runtime.Object, error) {
	list, ok := action.(k8stesting.ListAction)
	if !ok || action.GetResource().Resource != "secrets" {
		return true, nil, apierrors.NewMethodNotSupported(action.GetResource().GroupResource(), action.GetVerb())
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return true, nil, f.listErr
	}
	selector := list.GetListRestrictions().Fields
	out := &metav1.List{}
	if action.GetNamespace() != testNamespace {
		return true, out, nil
	}
	for _, s := range f.secrets {
		if selector.Matches(fields.Set{"metadata.name": s.name, "type": s.secretType}) {
			out.Items = append(out.Items, runtime.RawExtension{Object: &metav1.PartialObjectMetadata{
				TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Secret"},
				ObjectMeta: metav1.ObjectMeta{Name: s.name, Namespace: testNamespace, Annotations: s.annotations},
			}})
		}
	}
	return true, out, nil
}

// dockercfgSecret is the registry pull secret that the OpenShift controller
// creates for the ServiceAccount serviceAccount.
func dockercfgSecret(name, serviceAccount string) fakeSecret {
	return fakeSecret{name: name, secretType: string(corev1.SecretTypeDockercfg),
		annotations: map[string]string{PullSecretServiceAccountAnnotation: serviceAccount}}
}

// openShiftServiceAccount is the account ServiceAccount of testID after the
// OpenShift service-account controller handled it (case 2).
func openShiftServiceAccount() *corev1.ServiceAccount {
	f := false
	name := ServiceAccountName(testID)
	return &corev1.ServiceAccount{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testNamespace,
			Labels:      map[string]string{ManagedByLabel: ManagedByValue, AccountIDLabel: testID},
			Annotations: map[string]string{PullSecretRefAnnotation: testPullSecret}},
		AutomountServiceAccountToken: &f,
		Secrets:                      []corev1.ObjectReference{{Name: testPullSecret}},
		ImagePullSecrets:             []corev1.LocalObjectReference{{Name: testPullSecret}},
	}
}

// installOpenShiftController makes the fake Kubernetes API act as the OpenShift
// service-account controller: after each apply of a ServiceAccount, it writes
// the pull-secret annotation, a secrets entry and an imagePullSecrets entry
// under its own field manager, and adds the Secret metadata. The apply returns
// the object before these writes, as the controller runs after the apply.
func installOpenShiftController(t *testing.T, kube *fake.Clientset, md *fakeSecretMetadata) {
	t.Helper()
	kube.PrependReactor("patch", "serviceaccounts", func(action k8stesting.Action) (bool, runtime.Object, error) {
		patch, ok := action.(k8stesting.PatchAction)
		if !ok || patch.GetPatchType() != types.ApplyPatchType {
			return false, nil, nil
		}
		handled, obj, err := k8stesting.ObjectReaction(kube.Tracker())(action)
		if err != nil || obj == nil {
			return handled, obj, err
		}
		applied, ok := obj.(*corev1.ServiceAccount)
		if !ok {
			return true, nil, errors.New("apply returned no ServiceAccount")
		}
		sa := applied.DeepCopy()
		name := sa.Name + pullSecretInfix + pullSuffix
		if sa.Annotations == nil {
			sa.Annotations = map[string]string{}
		}
		sa.Annotations[PullSecretRefAnnotation] = name
		sa.Secrets = []corev1.ObjectReference{{Name: name}}
		sa.ImagePullSecrets = []corev1.LocalObjectReference{{Name: name}}
		if err := kube.Tracker().Update(serviceAccountsResource, sa, sa.Namespace, metav1.UpdateOptions{FieldManager: openShiftManager}); err != nil {
			return true, nil, err
		}
		md.put(dockercfgSecret(name, sa.Name))
		return true, applied, nil
	})
}

// newPullSecretHarness is a harness whose ServiceAccounts check Secret
// metadata through md.
func newPullSecretHarness(t *testing.T, md *fakeSecretMetadata, objects ...runtime.Object) *harness {
	t.Helper()
	h := newHarness(t, true, objects, account(testID, 1))
	h.r.identity.ServiceAccounts.Metadata = md
	return h
}

// assertOnlySecretMetadataLists fails unless every Secret request is the
// metadata-only list of the named Secret with both field selectors, and the
// typed clientset made no Secret request.
func assertOnlySecretMetadataLists(t *testing.T, h *harness, md *fakeSecretMetadata, name string) {
	t.Helper()
	for _, a := range h.kube.Actions() {
		if a.GetResource().Resource == "secrets" {
			t.Errorf("typed Secret request %s; want only metadata-only lists", a.GetVerb())
		}
	}
	for _, a := range md.Actions() {
		list, ok := a.(k8stesting.ListAction)
		if !ok || a.GetVerb() != "list" || a.GetResource().Resource != "secrets" || a.GetNamespace() != testNamespace {
			t.Errorf("Secret metadata request %s %s in %q; want only a list in %s", a.GetVerb(), a.GetResource().Resource, a.GetNamespace(), testNamespace)
			continue
		}
		selector := list.GetListRestrictions().Fields
		gotName, nameOK := selector.RequiresExactMatch("metadata.name")
		gotType, typeOK := selector.RequiresExactMatch("type")
		if !nameOK || gotName != name || !typeOK || gotType != string(corev1.SecretTypeDockercfg) {
			t.Errorf("Secret metadata list with field selector %q; want metadata.name=%s and type=%s", selector, name, corev1.SecretTypeDockercfg)
		}
	}
}

// assertApplyHoldsNoOpenShiftFields fails if an apply of the control plane
// holds an annotation, a secrets entry, or an imagePullSecrets entry.
func assertApplyHoldsNoOpenShiftFields(t *testing.T, h *harness) {
	t.Helper()
	applies := 0
	for _, a := range h.kube.Actions() {
		patch, ok := a.(k8stesting.PatchAction)
		if !ok || a.GetResource().Resource != "serviceaccounts" || patch.GetPatchType() != types.ApplyPatchType {
			continue
		}
		applies++
		var sa corev1.ServiceAccount
		if err := json.Unmarshal(patch.GetPatch(), &sa); err != nil {
			t.Fatalf("decode apply: %v", err)
		}
		if len(sa.Annotations) != 0 || len(sa.Secrets) != 0 || len(sa.ImagePullSecrets) != 0 {
			t.Errorf("apply holds annotations %v, secrets %v, imagePullSecrets %v; want none", sa.Annotations, sa.Secrets, sa.ImagePullSecrets)
		}
	}
	if applies == 0 {
		t.Error("the control plane made no apply")
	}
}

// On OpenShift the account matches with the registry pull secret, and a second
// pass makes no write. The code before this rule accepted no entry, so it
// applied again on each pass and reported ServiceAccountPending.
// Verifies: PLAT-PSA-29.23
func TestOpenShiftRegistryPullSecretMatches(t *testing.T) {
	md := newFakeSecretMetadata()
	h := newPullSecretHarness(t, md)
	installOpenShiftController(t, h.kube, md)

	h.pass()
	sa := h.sa(testID)
	if sa == nil || len(sa.Secrets) != 1 || len(sa.ImagePullSecrets) != 1 || sa.Annotations[PullSecretRefAnnotation] != testPullSecret {
		t.Fatalf("the fake OpenShift controller did not handle the ServiceAccount: %+v", sa)
	}
	writes, reports, calls := h.saWrites(), len(h.api.Reports()), len(h.kc.Calls())

	h.pass()
	if len(h.errs) != 0 {
		t.Fatalf("second pass errors: %v", h.errs)
	}
	if c := lastCondition(t, h.api, testID); c.GetStatus() != "True" || c.GetReason() != ReasonReady {
		t.Fatalf("IdentityReady = %s/%s %q; want True/Ready", c.GetStatus(), c.GetReason(), c.GetMessage())
	}
	if got := h.saWrites(); got != writes {
		t.Errorf("second pass made %d ServiceAccount writes; want none", got-writes)
	}
	if got := len(h.api.Reports()); got != reports {
		t.Errorf("second pass made %d reports; want none", got-reports)
	}
	if c := h.kc.client(testID); c == nil || !c.enabled {
		t.Fatal("the client is missing or disabled")
	}
	if !slices.Contains(h.kc.Calls()[calls:], "converge:"+testID+":true") {
		t.Errorf("second pass calls %v; want the converge that changes nothing", h.kc.Calls()[calls:])
	}
	if len(md.Actions()) == 0 {
		t.Fatal("the second pass made no metadata-only list of the Secret")
	}
	assertOnlySecretMetadataLists(t, h, md, testPullSecret)
	assertApplyHoldsNoOpenShiftFields(t, h)
}

// A ServiceAccount that already holds the verified registry pull secret
// matches with no write.
// Verifies: PLAT-PSA-29.23
func TestExistingOpenShiftServiceAccountGetsNoWrite(t *testing.T) {
	md := newFakeSecretMetadata(dockercfgSecret(testPullSecret, ServiceAccountName(testID)))
	h := newPullSecretHarness(t, md, openShiftServiceAccount())
	h.pass()
	if c := lastCondition(t, h.api, testID); c.GetReason() != ReasonReady {
		t.Fatalf("IdentityReady reason = %s %q; want Ready", c.GetReason(), c.GetMessage())
	}
	if got := h.saWrites(); got != 0 {
		t.Errorf("%d ServiceAccount writes; want none", got)
	}
	assertOnlySecretMetadataLists(t, h, md, testPullSecret)
}

// Each state that the match rule does not accept keeps the account
// ServiceAccountPending with no client write, and the message names the
// ServiceAccount and the failing check.
// Verifies: PLAT-PSA-29.24, PLAT-PSA-29.25, PLAT-PSA-29.27
func TestRegistryPullSecretMismatchStaysPending(t *testing.T) {
	saName := ServiceAccountName(testID)
	other := saName + pullSecretInfix + "zzzzz"
	tokenName := saName + "-token-abcde"
	tokenSecret := func(name string) fakeSecret {
		return fakeSecret{name: name, secretType: string(corev1.SecretTypeServiceAccountToken),
			annotations: map[string]string{PullSecretServiceAccountAnnotation: saName, corev1.ServiceAccountNameKey: saName}}
	}
	cases := []struct {
		name    string
		mutate  func(*corev1.ServiceAccount)
		secrets []fakeSecret
		listErr error
		want    string
		// noList is true when the ServiceAccount fields alone fail, so no
		// Secret metadata is read.
		noList bool
	}{
		{name: "token Secret with a dockercfg-form name", secrets: []fakeSecret{tokenSecret(testPullSecret)},
			want: `no Secret "` + testPullSecret + `" of type kubernetes.io/dockercfg exists`},
		{name: "token Secret with a token-form name", secrets: []fakeSecret{tokenSecret(tokenName)},
			mutate: func(sa *corev1.ServiceAccount) {
				sa.Secrets[0].Name, sa.ImagePullSecrets[0].Name = tokenName, tokenName
				sa.Annotations[PullSecretRefAnnotation] = tokenName
			},
			want: `Secret name "` + tokenName + `" is not of the form`, noList: true},
		{name: "second imagePullSecrets entry", secrets: []fakeSecret{dockercfgSecret(testPullSecret, saName)},
			mutate: func(sa *corev1.ServiceAccount) {
				sa.ImagePullSecrets = append(sa.ImagePullSecrets, corev1.LocalObjectReference{Name: other})
			},
			want: "imagePullSecrets (2 entries)", noList: true},
		{name: "second secrets entry", secrets: []fakeSecret{dockercfgSecret(testPullSecret, saName)},
			mutate: func(sa *corev1.ServiceAccount) {
				sa.Secrets = append(sa.Secrets, corev1.ObjectReference{Name: other})
			},
			want: "secrets (2 entries)", noList: true},
		{name: "secrets entry only", secrets: []fakeSecret{dockercfgSecret(testPullSecret, saName)},
			mutate: func(sa *corev1.ServiceAccount) { sa.ImagePullSecrets = nil },
			want:   "imagePullSecrets (0 entries)", noList: true},
		{name: "imagePullSecrets entry only", secrets: []fakeSecret{dockercfgSecret(testPullSecret, saName)},
			mutate: func(sa *corev1.ServiceAccount) { sa.Secrets = nil },
			want:   "secrets (0 entries)", noList: true},
		{name: "entries name different Secrets", secrets: []fakeSecret{dockercfgSecret(testPullSecret, saName)},
			mutate: func(sa *corev1.ServiceAccount) { sa.ImagePullSecrets[0].Name = other },
			want:   "name different Secrets", noList: true},
		{name: "ServiceAccount annotation missing", secrets: []fakeSecret{dockercfgSecret(testPullSecret, saName)},
			mutate: func(sa *corev1.ServiceAccount) { delete(sa.Annotations, PullSecretRefAnnotation) },
			want:   "annotation " + PullSecretRefAnnotation + " is missing", noList: true},
		{name: "ServiceAccount annotation names another Secret", secrets: []fakeSecret{dockercfgSecret(testPullSecret, saName)},
			mutate: func(sa *corev1.ServiceAccount) { sa.Annotations[PullSecretRefAnnotation] = other },
			want:   "annotation " + PullSecretRefAnnotation + ` does not name Secret "` + testPullSecret + `"`, noList: true},
		{name: "Secret annotation missing",
			secrets: []fakeSecret{{name: testPullSecret, secretType: string(corev1.SecretTypeDockercfg)}},
			want:    "annotation " + PullSecretServiceAccountAnnotation + ` of Secret "` + testPullSecret + `" is missing`},
		{name: "Secret annotation names another ServiceAccount",
			secrets: []fakeSecret{dockercfgSecret(testPullSecret, "hs-psa-otheraccount")},
			want:    `does not name ServiceAccount "` + saName + `"`},
		{name: "missing Secret",
			want: `no Secret "` + testPullSecret + `" of type kubernetes.io/dockercfg exists`},
		{name: "Forbidden list", secrets: []fakeSecret{dockercfgSecret(testPullSecret, saName)},
			listErr: apierrors.NewForbidden(corev1.Resource("secrets"), "", errors.New("no list right")),
			want:    `the metadata-only list of Secret "` + testPullSecret + `" is forbidden`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sa := openShiftServiceAccount()
			if tc.mutate != nil {
				tc.mutate(sa)
			}
			md := newFakeSecretMetadata(tc.secrets...)
			md.setListErr(tc.listErr)
			h := newPullSecretHarness(t, md, sa)
			h.pass()
			c := lastCondition(t, h.api, testID)
			if c.GetStatus() != "False" || c.GetReason() != ReasonServiceAccountPending {
				t.Fatalf("IdentityReady = %s/%s %q; want False/ServiceAccountPending", c.GetStatus(), c.GetReason(), c.GetMessage())
			}
			if !strings.Contains(c.GetMessage(), "ServiceAccount "+testNamespace+"/"+saName+" does not match") ||
				!strings.Contains(c.GetMessage(), tc.want) {
				t.Errorf("message %q; want the ServiceAccount and %q", c.GetMessage(), tc.want)
			}
			if idx := indexOf(h.kc.Calls(), "converge:"); idx >= 0 || h.kc.client(testID) != nil {
				t.Errorf("Keycloak calls %v; want no client write", h.kc.Calls())
			}
			if tc.noList && len(md.Actions()) != 0 {
				t.Errorf("%d Secret metadata requests; want none when the ServiceAccount fields fail", len(md.Actions()))
			}
			if !tc.noList && len(md.Actions()) == 0 {
				t.Error("no metadata-only list of the Secret")
			}
			assertOnlySecretMetadataLists(t, h, md, testPullSecret)
		})
	}
}

// The account leaves ServiceAccountPending once the cause is removed: the
// OpenShift controller creates the Secret after the entries, or the list
// right is restored.
// Verifies: PLAT-PSA-29.24, PLAT-PSA-29.27
func TestRegistryPullSecretPendingRecovers(t *testing.T) {
	cases := []struct {
		name    string
		secrets []fakeSecret
		listErr error
		fix     func(*fakeSecretMetadata)
	}{
		{name: "Secret created after the entries",
			fix: func(md *fakeSecretMetadata) { md.put(dockercfgSecret(testPullSecret, ServiceAccountName(testID))) }},
		{name: "list right restored", secrets: []fakeSecret{dockercfgSecret(testPullSecret, ServiceAccountName(testID))},
			listErr: apierrors.NewForbidden(corev1.Resource("secrets"), "", errors.New("no list right")),
			fix:     func(md *fakeSecretMetadata) { md.setListErr(nil) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			md := newFakeSecretMetadata(tc.secrets...)
			md.setListErr(tc.listErr)
			h := newPullSecretHarness(t, md, openShiftServiceAccount())
			h.pass()
			if c := lastCondition(t, h.api, testID); c.GetReason() != ReasonServiceAccountPending {
				t.Fatalf("IdentityReady reason = %s %q; want ServiceAccountPending", c.GetReason(), c.GetMessage())
			}
			if h.kc.client(testID) != nil {
				t.Fatal("a client exists while the account is pending")
			}
			tc.fix(md)
			h.pass()
			if c := lastCondition(t, h.api, testID); c.GetStatus() != "True" || c.GetReason() != ReasonReady {
				t.Fatalf("IdentityReady = %s/%s %q; want True/Ready after the fix", c.GetStatus(), c.GetReason(), c.GetMessage())
			}
			if c := h.kc.client(testID); c == nil || !c.enabled {
				t.Fatal("the client is missing or disabled after the fix")
			}
			assertOnlySecretMetadataLists(t, h, md, testPullSecret)
		})
	}
}

// The message names every check that fails, not only the first.
// Verifies: PLAT-PSA-29.24
func TestRegistryPullSecretNamesEachFailingCheck(t *testing.T) {
	sa := openShiftServiceAccount()
	tokenName := sa.Name + "-token-abcde"
	sa.Secrets[0].Name, sa.ImagePullSecrets[0].Name = tokenName, tokenName
	delete(sa.Annotations, PullSecretRefAnnotation)
	sa.Labels[ManagedByLabel] = "someone-else"
	md := newFakeSecretMetadata()
	problems, err := (&ServiceAccounts{Metadata: md, Namespace: testNamespace}).Check(t.Context(), sa, testID)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(problems, "; ")
	for _, want := range []string{"label " + ManagedByLabel, `Secret name "` + tokenName + `" is not of the form`,
		"annotation " + PullSecretRefAnnotation + " is missing"} {
		if !strings.Contains(joined, want) {
			t.Errorf("problems %q; want one with %q", joined, want)
		}
	}
	if len(md.Actions()) != 0 {
		t.Errorf("%d Secret metadata requests; want none when the ServiceAccount fields fail", len(md.Actions()))
	}
}

// A list that fails with another error leaves the state unknown: no condition
// change, no client write, no ServiceAccount write, and a retry (PLAT-PSA-18).
func TestRegistryPullSecretListErrorLeavesConditionUnchanged(t *testing.T) {
	md := newFakeSecretMetadata(dockercfgSecret(testPullSecret, ServiceAccountName(testID)))
	h := newPullSecretHarness(t, md, openShiftServiceAccount())
	h.pass()
	if c := lastCondition(t, h.api, testID); c.GetReason() != ReasonReady {
		t.Fatalf("IdentityReady reason = %s; want Ready before the failed list", c.GetReason())
	}
	reports, calls, writes := len(h.api.Reports()), len(h.kc.Calls()), h.saWrites()

	md.setListErr(apierrors.NewServiceUnavailable("etcd is unavailable"))
	h.pass()
	if len(h.errs) == 0 || !errors.Is(errors.Join(h.errs...), ErrUnknown) {
		t.Fatalf("errors %v; want one that wraps ErrUnknown, so the account retries", h.errs)
	}
	if got := len(h.api.Reports()); got != reports {
		t.Errorf("%d reports after the failed list; want none", got-reports)
	}
	if idx := indexOf(h.kc.Calls()[calls:], "converge:"); idx >= 0 {
		t.Errorf("Keycloak calls %v after the failed list; want no client write", h.kc.Calls()[calls:])
	}
	if got := h.saWrites(); got != writes {
		t.Errorf("%d ServiceAccount writes after the failed list; want none", got-writes)
	}
	if c := lastCondition(t, h.api, testID); c.GetReason() != ReasonReady {
		t.Errorf("IdentityReady reason = %s; want Ready unchanged", c.GetReason())
	}
}

// With no metadata client, the Secret check fails closed.
// Verifies: PLAT-PSA-29.24
func TestRegistryPullSecretWithoutMetadataClientFailsClosed(t *testing.T) {
	problems, err := (&ServiceAccounts{Namespace: testNamespace}).Check(t.Context(), openShiftServiceAccount(), testID)
	if err != nil || len(problems) != 1 || !strings.Contains(problems[0], "no metadata client") {
		t.Fatalf("Check = %v, %v; want one problem that names the missing metadata client", problems, err)
	}
}

// The suffix of a registry pull secret name is lowercase letters or digits.
func TestIsPullSecretName(t *testing.T) {
	sa := ServiceAccountName(testID)
	for name, want := range map[string]bool{
		sa + "-dockercfg-q9w8e":        true,
		sa + "-dockercfg-12345":        true,
		sa + "-dockercfg-":             false,
		sa + "-dockercfg-Q9W8E":        false,
		sa + "-dockercfg-q9-w8e":       false,
		sa + "-token-q9w8e":            false,
		"hs-psa-other-dockercfg-q9w8e": false,
	} {
		if got := isPullSecretName(sa, name); got != want {
			t.Errorf("isPullSecretName(%q) = %t; want %t", name, got, want)
		}
	}
}
