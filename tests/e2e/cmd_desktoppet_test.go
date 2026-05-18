//go:build e2e

// cmd_desktoppet_test.go — E2E tests for the desktoppet CLI binary.
// The binary requires Win32 to render the window; here we test CLI flag
// validation only (--help exits 2, no panic).
package e2e

import (
	"strings"
	"testing"
	"time"
)

// ── TC-DP-001 desktoppet --help ───────────────────────────────────────────────

func TestDesktoppet_Help(t *testing.T) {
	skipIfMissing(t, desktoppetBin, "desktoppet")
	stdout, stderr, _ := runCmd(10*time.Second, desktoppetBin, "--help")
	combined := stdout + stderr
	// flag.Parse exits 2 on -help; just validate no panic and usage is printed
	if strings.Contains(combined, "panic") {
		t.Errorf("desktoppet --help panicked:\n%s", combined)
	}
	if combined == "" {
		t.Errorf("desktoppet --help produced no output")
	}
	// Check that known flags appear in the usage text
	// Go flag package uses single-dash: -flag (not --flag)
	mustContain(t, combined, "-skin")
	mustContain(t, combined, "-scale")
	mustContain(t, combined, "-port")
	t.Logf("desktoppet --help output:\n%s", combined)
}

// ── TC-DP-002 desktoppet with invalid flag ────────────────────────────────────

func TestDesktoppet_InvalidFlag(t *testing.T) {
	skipIfMissing(t, desktoppetBin, "desktoppet")
	stdout, stderr, err := runCmd(10*time.Second, desktoppetBin, "--invalid_flag_xyz=abc")
	combined := stdout + stderr
	// Should exit non-zero with a flag parse error, not panic
	if err == nil {
		t.Errorf("desktoppet with invalid flag should exit non-zero")
	}
	if strings.Contains(combined, "panic") {
		t.Errorf("desktoppet with invalid flag panicked:\n%s", combined)
	}
	t.Logf("desktoppet invalid flag output:\n%s", combined)
}

// ── TC-DP-003 desktoppet --scale with invalid value ──────────────────────────

func TestDesktoppet_InvalidScaleValue(t *testing.T) {
	skipIfMissing(t, desktoppetBin, "desktoppet")
	stdout, stderr, err := runCmd(10*time.Second, desktoppetBin, "--scale", "not_a_number")
	combined := stdout + stderr
	if err == nil {
		t.Errorf("desktoppet --scale with non-integer should exit non-zero")
	}
	if strings.Contains(combined, "panic") {
		t.Errorf("desktoppet --scale invalid panicked:\n%s", combined)
	}
	t.Logf("desktoppet --scale invalid output:\n%s", combined)
}
