package apps

import (
	"crypto/sha256"
	"encoding/pem"
	"fmt"
	"strings"
	"testing"

	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
	kt "k8s.io/client-go/testing"
)

// Verifies: OSG-SVCX-29.01
func TestReaderGrantSelectsAllGatewayWorkspaces(t *testing.T) {
	g := testGateway()
	der := []byte("test")
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	k := fake.NewSimpleClientset(&core.Secret{ObjectMeta: meta.ObjectMeta{Name: reader, Namespace: g.GatewayNamespace}, Data: map[string][]byte{"tls.crt": cert, "ca.crt": cert}})
	if err := prepare(t.Context(), k, &provisioner{Interface: newCluster(t)}, g); err != nil {
		t.Fatal(err)
	}
	grant, err := k.CoreV1().Secrets(g.GatewayNamespace).Get(t.Context(), "hypershell-service-reader", meta.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf(`{"readers":[{"certificate_sha256":"%x","all_workspaces":true}]}`, sha256.Sum256(der))
	if string(grant.Data["grants.json"]) != want || len(grant.Data) != 2 {
		t.Fatal("incorrect grant, fingerprint, or unexpected reader material")
	}
}

func listenerNamespace(g Gateway, w string) *core.Namespace {
	return &core.Namespace{ObjectMeta: meta.ObjectMeta{Name: g.GatewayNamespace + "-" + w, UID: types.UID(w), Labels: map[string]string{
		"openshell.ai/managed-by": "openshell", "openshell.ai/gateway-id": strings.TrimPrefix(g.GatewayNamespace, "openshell-"), "openshell.ai/sandbox-workspace": w}}}
}

func workspaceListenerFixture() *core.Secret {
	return &core.Secret{Data: map[string][]byte{"tls.crt": []byte("example cert"), "tls.key": []byte("example key"), "ca.crt": []byte("example CA")}}
}

// Verifies: OSG-SVCX-29.01, OSG-SVCX-29.02, OSG-SVCX-29.03
func TestListenerMaterialFollowsOwnedWorkspaces(t *testing.T) {
	ctx := t.Context()
	g := testGateway()
	home, team := listenerNamespace(g, "default"), listenerNamespace(g, "team-a")
	wrong := listenerNamespace(g, "wrong")
	wrong.Labels["openshell.ai/sandbox-workspace"] = "other"
	foreign := listenerNamespace(g, "foreign")
	foreign.Labels["openshell.ai/gateway-id"] = "9999999999999999"
	gone := listenerNamespace(g, "gone")
	gone.Status.Phase = core.NamespaceTerminating
	k := fake.NewSimpleClientset(home, team, foreign, wrong, gone)
	d := newCluster(t)
	p := &provisioner{Interface: d}
	c := &controller{kube: k}
	k.PrependReactor("create", "secrets", func(a kt.Action) (bool, runtime.Object, error) {
		obj, err := d.Tracker().Get(gvrNetworkPolicy, a.GetNamespace(), appManagedBy)
		if err != nil {
			t.Fatal("key copied before baseline isolation")
		}
		spec := obj.(*unstructured.Unstructured).Object["spec"]
		if len(entries(spec, "ingress")) != 0 || nested(spec, "podSelector", "matchLabels", "openshell.ai/boundary-role") != "supervisor" {
			t.Fatal("unsafe listener isolation")
		}
		return false, nil, nil
	})
	cert := workspaceListenerFixture()
	if err := c.provisionWorkspaces(ctx, p, g, cert); err != nil {
		t.Fatal(err)
	}
	for _, ns := range []*core.Namespace{home, team} {
		s, err := k.CoreV1().Secrets(ns.Name).Get(ctx, workspaceTLSSecret, meta.GetOptions{})
		if err != nil || len(s.Data) != 2 || string(s.Data["tls.crt"]) != "example cert" {
			t.Fatalf("invalid material for %s", ns.Name)
		}
	}
	for _, ns := range []*core.Namespace{wrong, foreign, gone} {
		if _, err := k.CoreV1().Secrets(ns.Name).Get(ctx, workspaceTLSSecret, meta.GetOptions{}); !apierrors.IsNotFound(err) {
			t.Fatal("copied to ineligible workspace")
		}
		if _, err := d.Tracker().Get(gvrNetworkPolicy, ns.Name, appManagedBy); !apierrors.IsNotFound(err) {
			t.Fatal("mutated ineligible namespace")
		}
	}
	if err := k.CoreV1().Namespaces().Delete(ctx, team.Name, meta.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	k.ClearActions()
	d.ClearActions()
	cert.Data["tls.crt"] = []byte("renewed")
	if err := c.provisionWorkspaces(ctx, p, g, cert); err != nil {
		t.Fatal(err)
	}
	for _, a := range append(k.Actions(), d.Actions()...) {
		if a.GetNamespace() == team.Name || a.GetVerb() == "delete" {
			t.Fatal("touched deleted workspace or removed baseline isolation")
		}
	}
	s, err := k.CoreV1().Secrets(home.Name).Get(ctx, workspaceTLSSecret, meta.GetOptions{})
	if err != nil || string(s.Data["tls.crt"]) != "renewed" {
		t.Fatal("survivor missed renewal")
	}
}

// Verifies: OSG-SVCX-29.02
func TestOwnershipChangeBlocksListenerCopy(t *testing.T) {
	g := testGateway()
	ns := listenerNamespace(g, "team-a")
	k := fake.NewSimpleClientset(ns)
	c := &controller{kube: k}
	d := newCluster(t)
	k.PrependReactor("get", "namespaces", func(a kt.Action) (bool, runtime.Object, error) {
		replacement := ns.DeepCopy()
		replacement.UID = "recreated"
		return true, replacement, nil
	})
	if err := c.provisionWorkspaces(t.Context(), &provisioner{Interface: d}, g, workspaceListenerFixture()); err == nil {
		t.Fatal("accepted namespace replacement")
	}
	for _, a := range k.Actions() {
		if a.GetResource().Resource == "secrets" {
			t.Fatal("accessed secret after ownership changed")
		}
	}
}

// Verifies: OSG-SVCX-29.02
func TestForeignObjectsBlockListenerCopy(t *testing.T) {
	for _, resource := range []string{"policy", "secret"} {
		t.Run(resource, func(t *testing.T) {
			g := testGateway()
			ns := listenerNamespace(g, "team-a")
			k := fake.NewSimpleClientset(ns)
			d := newCluster(t)
			ctx := t.Context()
			switch resource {
			case "policy":
				obj := &unstructured.Unstructured{}
				obj.SetName(appManagedBy)
				obj.SetNamespace(ns.Name)
				if err := d.Tracker().Create(gvrNetworkPolicy, obj, ns.Name); err != nil {
					t.Fatal(err)
				}
			case "secret":
				if _, err := k.CoreV1().Secrets(ns.Name).Create(ctx, &core.Secret{ObjectMeta: meta.ObjectMeta{Name: workspaceTLSSecret}}, meta.CreateOptions{}); err != nil {
					t.Fatal(err)
				}
			}
			k.ClearActions()
			c := &controller{kube: k}
			if err := c.provisionWorkspaces(ctx, &provisioner{Interface: d}, g, workspaceListenerFixture()); err == nil {
				t.Fatal("accepted unowned resource")
			}
			if resource == "policy" && len(d.writes()) != 0 {
				t.Fatal("mutated foreign policy")
			}
			for _, a := range k.Actions() {
				if a.GetResource().Resource == "secrets" && a.GetVerb() != "get" {
					t.Fatal("wrote workspace key")
				}
			}
		})
	}
}
