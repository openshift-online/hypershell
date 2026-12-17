package apps

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

const (
	cleanupPrefix = "hs-app-client-"
	cleanupLabel  = "hypershell.redhat.io/app-client-cleanup"
)

type clientRemover interface {
	DeleteAppClient(context.Context, string, string) error
}

// Record intent outside the gateway namespace before creating anything in
// Keycloak. A crash between these two writes leaves a harmless retry.
func trackClient(ctx context.Context, k kubernetes.Interface, system, ns string) error {
	if system == "" || !gatewayNamespace.MatchString(ns) {
		return errors.New("invalid application cleanup scope")
	}
	cms := k.CoreV1().ConfigMaps(system)
	name := cleanupPrefix + ns
	cm, err := cms.Get(ctx, name, meta.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = cms.Create(ctx, &core.ConfigMap{ObjectMeta: meta.ObjectMeta{Name: name, Labels: map[string]string{cleanupLabel: "true"}}}, meta.CreateOptions{})
		return err
	}
	if err != nil {
		return err
	}
	if cm.Labels[cleanupLabel] != "true" {
		return errors.New("unexpected client cleanup record owner")
	}
	return nil
}

// Only a complete hub inventory may trigger cleanup. Confirm the namespace
// has gone as well. DeleteAppClient verifies client ID and installation
// ownership. Retain the record on every failure, including controller exit.
func cleanupClients(ctx context.Context, k kubernetes.Interface, admin clientRemover, system string, live map[string]bool) error {
	if system == "" {
		return errors.New("missing application cleanup namespace")
	}
	cms := k.CoreV1().ConfigMaps(system)
	list, err := cms.List(ctx, meta.ListOptions{LabelSelector: cleanupLabel + "=true"})
	if err != nil {
		return err
	}
	var failures []error
	for _, cm := range list.Items {
		ns, ok := strings.CutPrefix(cm.Name, cleanupPrefix)
		if !ok || !gatewayNamespace.MatchString(ns) || live[ns] {
			continue
		}
		_, err = k.CoreV1().Namespaces().Get(ctx, ns, meta.GetOptions{})
		if err == nil {
			continue
		}
		if !apierrors.IsNotFound(err) {
			failures = append(failures, err)
			continue
		}
		call, cancel := context.WithTimeout(ctx, 4*time.Second)
		err = admin.DeleteAppClient(call, "hypershell-services-"+ns, ns)
		cancel()
		if err != nil {
			failures = append(failures, fmt.Errorf("client cleanup pending for %s: %w", ns, redactError(err)))
			continue
		}
		err = cms.Delete(ctx, cm.Name, meta.DeleteOptions{Preconditions: &meta.Preconditions{UID: &cm.UID, ResourceVersion: &cm.ResourceVersion}})
		if err != nil && !apierrors.IsNotFound(err) {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
