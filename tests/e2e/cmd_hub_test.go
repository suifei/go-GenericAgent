//go:build e2e

// cmd_hub_test.go — E2E tests for the hub service-manager binary.
// Covers: list, interactive mode (immediate kill).
package e2e

import (
	"strings"
	"testing"
	"time"
)

// ── TC-HUB-001 hub --list ─────────────────────────────────────────────────────

func TestHub_List(t *testing.T) {
	skipIfMissing(t, hubBin, "hub")
	stdout, stderr, err := runCmd(10*time.Second, hubBin, "--list")
	if err != nil {
		t.Errorf("hub --list exited with error: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
	}
	combined := stdout + stderr
	mustContain(t, combined, "Available services:")
	// Spot-check a few known service names
	for _, svc := range []string{"reflect/scheduler", "frontends/telegram", "frontends/conductor"} {
		if !strings.Contains(combined, svc) {
			t.Errorf("hub --list missing service %q:\n%s", svc, combined)
		}
	}
}

// ── TC-HUB-002 hub --start with invalid service (graceful error) ──────────────

func TestHub_StartInvalidService(t *testing.T) {
	skipIfMissing(t, hubBin, "hub")
	// --start with a nonexistent service name. Hub should report nothing started
	// rather than crash. We kill it immediately after.
	stdout, stderr, _ := runCmd(3*time.Second, hubBin, "--start", "nonexistent_service_xyz")
	combined := stdout + stderr
	// Should NOT contain a panic
	if strings.Contains(combined, "panic") {
		t.Errorf("hub --start with bad service panicked:\n%s", combined)
	}
	t.Logf("hub --start invalid output:\n%s", combined)
}
