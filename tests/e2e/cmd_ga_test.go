//go:build e2e

// cmd_ga_test.go — E2E tests for the ga dispatcher binary.
// Covers: help, list, status, subcommand delegation.
package e2e

import (
	"strings"
	"testing"
	"time"
)

// ── TC-GA-001 ga --help ───────────────────────────────────────────────────────

func TestGA_Help(t *testing.T) {
	skipIfMissing(t, gaBin, "ga")
	stdout, stderr, err := runCmd(10*time.Second, gaBin, "--help")
	combined := stdout + stderr
	if err != nil {
		t.Errorf("ga --help exited with error: %v", err)
	}
	mustContain(t, combined, "ga")
	mustContain(t, combined, "cli")
	mustContain(t, combined, "web")
}

// ── TC-GA-002 ga list ─────────────────────────────────────────────────────────

func TestGA_List(t *testing.T) {
	skipIfMissing(t, gaBin, "ga")
	stdout, stderr, err := runCmd(10*time.Second, gaBin, "list")
	if err != nil {
		t.Errorf("ga list exited with error: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
	}
	combined := stdout + stderr
	// Table should contain at least these command names
	for _, cmd := range []string{"cli", "web", "tui", "hub", "configure", "feishu", "discord"} {
		if !strings.Contains(combined, cmd) {
			t.Errorf("ga list output missing command %q:\n%s", cmd, combined)
		}
	}
}

// ── TC-GA-003 ga status (non-crashing) ───────────────────────────────────────

func TestGA_Status(t *testing.T) {
	skipIfMissing(t, gaBin, "ga")
	stdout, stderr, _ := runCmd(10*time.Second, gaBin, "status")
	combined := stdout + stderr
	// status should always produce output mentioning the binary name or running state
	if combined == "" {
		t.Errorf("ga status produced no output")
	}
	t.Logf("ga status output:\n%s", combined)
}

// ── TC-GA-004 ga no args (root usage) ────────────────────────────────────────

func TestGA_NoArgs(t *testing.T) {
	skipIfMissing(t, gaBin, "ga")
	stdout, stderr, _ := runCmd(10*time.Second, gaBin)
	combined := stdout + stderr
	mustContain(t, combined, "ga")
}

// ── TC-GA-005 ga unknown subcommand ──────────────────────────────────────────

func TestGA_UnknownSubcommand(t *testing.T) {
	skipIfMissing(t, gaBin, "ga")
	stdout, stderr, err := runCmd(10*time.Second, gaBin, "this_subcommand_does_not_exist_xyz")
	combined := stdout + stderr
	if err == nil {
		t.Errorf("ga unknown subcommand should exit non-zero, but exited 0")
	}
	if !strings.Contains(combined, "unknown") && !strings.Contains(combined, "this_subcommand") {
		t.Errorf("expected error message about unknown subcommand, got:\n%s", combined)
	}
}

// ── TC-GA-006 ga cli --help (delegation without go-GenericAgent on PATH) ─────────────
// The binary might fail if go-GenericAgent is not on PATH.  That's acceptable — we
// just validate it doesn't panic / crash the ga process itself.

func TestGA_CliHelp_DelegationAttempt(t *testing.T) {
	skipIfMissing(t, gaBin, "ga")
	stdout, stderr, _ := runCmd(10*time.Second, gaBin, "cli", "--help")
	combined := stdout + stderr
	// Either succeeds (found go-GenericAgent) or prints error about go-GenericAgent not found.
	// The ga process itself must not panic.
	if strings.Contains(combined, "panic") {
		t.Errorf("ga cli --help caused a panic:\n%s", combined)
	}
	t.Logf("ga cli --help output:\n%s", combined)
}
