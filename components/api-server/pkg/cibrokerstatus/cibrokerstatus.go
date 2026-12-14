// Package cibrokerstatus records whether the CI token broker serves the
// CITrust path, so that readers outside the broker plugin (the CI trust
// options of PLAT-CITR-27) report it without importing the broker and
// without any Keycloak or Kubernetes call. The broker sets it once at start
// from its settings (PLAT-CITR-19).
package cibrokerstatus

import "sync/atomic"

var available atomic.Bool

// SetAvailable records whether every broker setting that the CITrust path
// needs is present.
func SetAvailable(v bool) { available.Store(v) }

// Available reports whether the broker serves the CITrust path. It is false
// until the broker configuration has been read, and false when a broker
// setting is absent: the broker then answers 503 ci_broker_unavailable.
func Available() bool { return available.Load() }
