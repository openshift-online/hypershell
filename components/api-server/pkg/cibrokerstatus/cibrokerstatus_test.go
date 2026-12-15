package cibrokerstatus

import "testing"

// Verifies: PLAT-CITR-27.03
func TestAvailable(t *testing.T) {
	t.Cleanup(func() { SetAvailable(false) })
	if Available() {
		t.Fatal("Available() = true before the broker configuration was read")
	}
	SetAvailable(true)
	if !Available() {
		t.Fatal("Available() = false after SetAvailable(true)")
	}
	SetAvailable(false)
	if Available() {
		t.Fatal("Available() = true after SetAvailable(false)")
	}
}
