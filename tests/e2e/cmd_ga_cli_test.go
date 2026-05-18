//go:build e2e

// cmd_ga_cli_test.go — E2E tests for the ga_cli binary.
// ga_cli is a thin wrapper that delegates to the ga_cli internal package.
package e2e

import (
	"strings"
	"testing"
	"time"
)

// ── TC-GC-001 ga_cli --help / no args ────────────────────────────────────────

func TestGACLI_NoArgs(t *testing.T) {
	skipIfMissing(t, gaCliBin, "ga_cli")
	stdout, stderr, _ := runCmd(10*time.Second, gaCliBin)
	combined := stdout + stderr
	if strings.Contains(combined, "panic") {
		t.Errorf("ga_cli with no args panicked:\n%s", combined)
	}
	// Any output is acceptable; just must not crash
	t.Logf("ga_cli no-args output:\n%s", combined)
}

// ── TC-GC-002 ga_cli chat --help ─────────────────────────────────────────────

func TestGACLI_ChatHelp(t *testing.T) {
	skipIfMissing(t, gaCliBin, "ga_cli")
	stdout, stderr, _ := runCmd(10*time.Second, gaCliBin, "chat", "--help")
	combined := stdout + stderr
	if strings.Contains(combined, "panic") {
		t.Errorf("ga_cli chat --help panicked:\n%s", combined)
	}
	t.Logf("ga_cli chat --help output:\n%s", combined)
}

// ── TC-GC-003 ga_cli unknown command ─────────────────────────────────────────

func TestGACLI_UnknownCommand(t *testing.T) {
	skipIfMissing(t, gaCliBin, "ga_cli")
	stdout, stderr, _ := runCmd(10*time.Second, gaCliBin, "xyz_unknown_command_test")
	combined := stdout + stderr
	if strings.Contains(combined, "panic") {
		t.Errorf("ga_cli unknown command panicked:\n%s", combined)
	}
	t.Logf("ga_cli unknown command output:\n%s", combined)
}
