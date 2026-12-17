package driver

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
)

func envMap(env []corev1.EnvVar) map[string]string {
	out := make(map[string]string, len(env))
	for _, e := range env {
		out[e.Name] = e.Value
	}
	return out
}

func TestControllerEnvChangeLeavesConfiguredControllerAlone(t *testing.T) {
	env := []corev1.EnvVar{
		{Name: "OTHER", Value: "x"},
		{Name: gcEnvInterval, Value: "30s"},
		{Name: gcEnvGrace, Value: "30s"},
	}
	got, changed := controllerEnvChange(env, map[string]string{gcEnvInterval: "30s", gcEnvGrace: "30s"}, nil)
	if changed {
		t.Fatalf("controllerEnvChange() changed = true for values already set; want false (no restart)")
	}
	if len(got) != len(env) {
		t.Fatalf("controllerEnvChange() returned %d vars; want the original %d", len(got), len(env))
	}
}

func TestControllerEnvChangeSetsMissingAndDifferentValues(t *testing.T) {
	env := []corev1.EnvVar{{Name: "OTHER", Value: "x"}, {Name: gcEnvInterval, Value: "5m"}}
	got, changed := controllerEnvChange(env, map[string]string{gcEnvInterval: "30s", gcEnvGrace: "30s"}, nil)
	if !changed {
		t.Fatal("controllerEnvChange() changed = false; want true")
	}
	want := map[string]string{"OTHER": "x", gcEnvInterval: "30s", gcEnvGrace: "30s"}
	if m := envMap(got); len(m) != len(want) || m["OTHER"] != "x" || m[gcEnvInterval] != "30s" || m[gcEnvGrace] != "30s" {
		t.Fatalf("controllerEnvChange() = %v; want %v", m, want)
	}
}

func TestControllerEnvChangeUnset(t *testing.T) {
	env := []corev1.EnvVar{{Name: "OTHER", Value: "x"}, {Name: gcEnvGrace, Value: "30s"}}
	got, changed := controllerEnvChange(env, nil, []string{gcEnvInterval, gcEnvGrace})
	if !changed {
		t.Fatal("controllerEnvChange() changed = false when removing a present var; want true")
	}
	if m := envMap(got); len(m) != 1 || m["OTHER"] != "x" {
		t.Fatalf("controllerEnvChange() = %v; want only OTHER", m)
	}

	_, changed = controllerEnvChange([]corev1.EnvVar{{Name: "OTHER", Value: "x"}}, nil, []string{gcEnvInterval})
	if changed {
		t.Fatal("controllerEnvChange() changed = true when the unset var is absent; want false")
	}
}
