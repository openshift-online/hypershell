package driver

import (
	corev1 "k8s.io/api/core/v1"
)

// controllerEnvChange returns env with the vars in set given those values and
// the vars in unset removed, and whether that differs from env. A controller
// that already has the wanted values is left alone, so its deployment is not
// updated and the controller is not restarted: other suites that share the
// cluster (the console browser suite runs in parallel in CI) keep a working
// control plane and a loaded directory snapshot.
func controllerEnvChange(env []corev1.EnvVar, set map[string]string, unset []string) ([]corev1.EnvVar, bool) {
	unsetSet := make(map[string]bool, len(unset))
	for _, k := range unset {
		unsetSet[k] = true
	}
	current := make(map[string]string, len(env))
	for _, e := range env {
		if e.ValueFrom == nil {
			current[e.Name] = e.Value
		}
	}
	changed := false
	for k, v := range set {
		if got, ok := current[k]; !ok || got != v {
			changed = true
		}
	}
	for _, e := range env {
		if unsetSet[e.Name] {
			if _, alsoSet := set[e.Name]; !alsoSet {
				changed = true
			}
		}
		if _, isSet := set[e.Name]; isSet && e.ValueFrom != nil {
			changed = true
		}
	}
	if !changed {
		return env, false
	}

	// Drop unset vars and any set vars about to be re-added.
	next := make([]corev1.EnvVar, 0, len(env)+len(set))
	for _, e := range env {
		if unsetSet[e.Name] {
			continue
		}
		if _, replacing := set[e.Name]; replacing {
			continue
		}
		next = append(next, e)
	}
	for k, v := range set {
		next = append(next, corev1.EnvVar{Name: k, Value: v})
	}
	return next, true
}
