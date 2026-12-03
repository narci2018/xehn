package main

import "testing"

// TestResolveVersionCanonicalisesTag pins the version-display fix: pack.ps1
// is fed the release tag verbatim, so a tag build must resolve to the bare
// number (the GUI adds the "v" back exactly once), and a CI branch build
// keeps its dev-<sha> label instead of a fabricated release number.
func TestResolveVersionCanonicalisesTag(t *testing.T) {
	old := version
	defer func() { version = old }()

	version = "v1.1.37"
	if got := resolveVersion(); got != "1.1.37" {
		t.Errorf("tag build resolveVersion = %q, want 1.1.37", got)
	}
	version = "1.1.37"
	if got := resolveVersion(); got != "1.1.37" {
		t.Errorf("bare build resolveVersion = %q, want 1.1.37", got)
	}
	version = "dev-90edbe5"
	if got := resolveVersion(); got != "dev-90edbe5" {
		t.Errorf("branch build resolveVersion = %q, want dev-90edbe5", got)
	}
	version = "dev"
	if got := resolveVersion(); got != "dev" {
		t.Errorf("local build resolveVersion = %q, want dev", got)
	}
}
