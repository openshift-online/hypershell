package apps

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	pb "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/openshellv1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	kt "k8s.io/client-go/testing"
)

// Verifies: OSG-SVCX-28.01, OSG-SVCX-28.03
func TestProxyCleanupWaitsForEvents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		g := testGateway()
		disabled := false
		k := fake.NewSimpleClientset()
		d := newCluster(t)
		c := &controller{manageSlots: make(chan struct{}, 1), kube: k, disabled: map[string]bool{g.Name: true}, records: map[string]routingRecord{g.Name: {desired: &disabled}}}
		events := c.events(g.Name)
		c.manageSlots <- struct{}{}
		go c.manage(ctx, d, nil, Config{}, g, nil)
		synctest.Wait()
		if len(k.Actions())+len(d.Actions()) != 0 {
			t.Fatal("reconciled without a free worker slot")
		}
		<-c.manageSlots
		synctest.Wait()
		if len(c.manageSlots) != 0 {
			t.Fatal("idle gateway retained a worker slot")
		}
		if len(k.Actions()) == 0 || len(d.Actions()) == 0 {
			t.Fatal("missing initial cleanup")
		}
		k.ClearActions()
		d.ClearActions()
		time.Sleep(2 * time.Minute)
		if len(k.Actions())+len(d.Actions()) != 0 {
			t.Fatal("idle gateway kept polling")
		}
		events.manage <- struct{}{}
		synctest.Wait()
		if len(k.Actions()) == 0 {
			t.Fatal("event did not trigger revocation check")
		}
		k.ClearActions()
		events.drift <- struct{}{}
		synctest.Wait()
		if len(k.Actions()) == 0 {
			t.Fatal("missed drift repair")
		}
		cancel()
		synctest.Wait()
	})
}

// Verifies: OSG-SVCX-28.02, OSG-SVCX-28.03
func TestProvisionerReusesOnlyConfirmedRevision(t *testing.T) {
	ns := testGateway().Namespace
	k := newCluster(t)
	p := &provisioner{Interface: k}
	rv := "1"
	k.PrependReactor("patch", "networkpolicies", func(a kt.Action) (bool, runtime.Object, error) {
		// Simulate a server-defaulted object with a stable resource version.
		o := &unstructured.Unstructured{}
		o.SetName("hypershell-services")
		o.SetNamespace(ns)
		o.SetLabels(map[string]string{labelManagedBy: appManagedBy})
		o.SetResourceVersion(rv)
		return true, o, nil
	})
	k.PrependReactor("get", "networkpolicies", func(a kt.Action) (bool, runtime.Object, error) {
		o := &unstructured.Unstructured{}
		o.SetLabels(map[string]string{labelManagedBy: appManagedBy})
		o.SetResourceVersion(rv)
		return true, o, nil
	})
	check := func(want int) {
		t.Helper()
		k.ClearActions()
		if err := isolateSupervisor(t.Context(), p, ns); err != nil {
			t.Fatal(err)
		}
		if got := len(k.writes()); got != want {
			t.Fatalf("writes %d, want %d", got, want)
		}
	}
	check(1)
	check(0)
	rv = "2"
	check(1)
	check(0)
}

// Verifies: OSG-SVCX-28.02
func TestUnchangedProxySecretSkipsPatch(t *testing.T) {
	g := testGateway()
	data := map[string][]byte{"cookie": []byte("example")}
	k := fake.NewSimpleClientset(&core.Secret{ObjectMeta: meta.ObjectMeta{Name: proxy, Namespace: g.GatewayNamespace, Labels: map[string]string{"app.kubernetes.io/managed-by": "hypershell-services"}}, Data: data})
	if err := writeSecret(t.Context(), k, g.GatewayNamespace, proxy, data); err != nil {
		t.Fatal(err)
	}
	if actions := k.Actions(); len(actions) != 1 || actions[0].GetVerb() != "get" {
		t.Fatal("unchanged secret was rewritten")
	}
}

// Verifies: OSG-SVCX-11.04
func TestProxyCleanupNeedsConfirmedAbsence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		g := testGateway()
		secret := newObject("v1", "Secret", g.GatewayNamespace, proxy+"-tls", map[string]any{labelManagedBy: appManagedBy}, nil)
		d := newCluster(t, secret)
		c := &controller{managed: true, kube: fake.NewSimpleClientset(), enabled: map[string]bool{g.Name: true}, connected: map[string]bool{}, views: map[string][]route{}}
		c.events(g.Name)
		go c.manage(ctx, d, nil, Config{}, g, nil)
		check := func(after time.Duration, want bool) {
			t.Helper()
			time.Sleep(after)
			synctest.Wait()
			_, err := d.Resource(gvrSecret).Namespace(g.GatewayNamespace).Get(ctx, proxy+"-tls", meta.GetOptions{})
			if (err == nil) != want {
				t.Fatalf("proxy secret present=%t, want %t", err == nil, want)
			}
		}
		// Preparation fails before the first snapshot. An existing proxy must
		// survive the restart, even while the lease has long since expired.
		check(45*time.Second, true)
		empty := func() {
			t.Helper()
			if err := c.replace(ctx, g, &pb.ServiceRouteSnapshot{}); err != nil {
				t.Fatal(err)
			}
		}
		empty()
		check(10*time.Second, true)
		c.mu.Lock()
		c.connected[g.Name] = false
		c.mu.Unlock()
		check(30*time.Second, true)
		empty()
		check(10*time.Second, true)
		// A filtered route is insufficient evidence of service removal.
		if err := c.replace(ctx, g, &pb.ServiceRouteSnapshot{Routes: []*pb.DiscoveredServiceRoute{{}}}); err != nil {
			t.Fatal(err)
		}
		check(30*time.Second, true)
		empty()
		check(10*time.Second, true)
		empty()
		check(11*time.Second, false)
		cancel()
		synctest.Wait()
	})
}

// Verifies: OSG-SVCX-11.03, OSG-SVCX-11.04
func TestProxyCleanupAfterLostDiscovery(t *testing.T) {
	for _, recovering := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			g := testGateway()
			secret := newObject("v1", "Secret", g.GatewayNamespace, proxy+"-tls", map[string]any{labelManagedBy: appManagedBy}, nil)
			d := newCluster(t, secret)
			r := route{Gateway: g, Host: "lost.example.test", Until: time.Now().Add(10 * time.Second), Version: "test"}
			c := &controller{managed: true, kube: fake.NewSimpleClientset(), enabled: map[string]bool{g.Name: true}, views: map[string][]route{g.Name: {r}}, index: map[string]route{r.Host: r}}
			ev := c.events(g.Name)
			raced := false
			if recovering {
				d.PrependReactor("get", "secrets", func(a kt.Action) (bool, runtime.Object, error) {
					if !raced && a.(kt.GetAction).GetName() == proxy+"-tls" {
						raced = true
						c.mu.Lock()
						r.Until = time.Now().Add(2 * time.Minute)
						c.views[g.Name] = []route{r}
						notify(ev.manage)
						c.mu.Unlock()
					}
					return false, nil, nil
				})
			}
			go c.manage(ctx, d, nil, Config{}, g, nil)
			synctest.Wait()
			time.Sleep(time.Minute)
			synctest.Wait()
			if _, live, _ := c.lookup(r.Host); live {
				t.Fatal("retention extended route")
			}
			for _, a := range d.Actions() {
				if a.GetVerb() == "delete" {
					t.Fatal("deleted proxy during brief loss")
				}
			}
			time.Sleep(4 * time.Minute)
			synctest.Wait()
			if raced != recovering {
				t.Fatal("did not exercise cleanup race")
			}
			_, err := d.Resource(gvrSecret).Namespace(g.GatewayNamespace).Get(ctx, proxy+"-tls", meta.GetOptions{})
			if (err == nil) != recovering {
				t.Fatalf("proxy present=%t, recovery=%t", err == nil, recovering)
			}
			cancel()
			synctest.Wait()
		})
	}
}
