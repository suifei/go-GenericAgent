//go:build e2e

// cmd_skillsearch_test.go — E2E tests for the skillsearch CLI binary.
// Covers: env detection, JSON output, no-args usage, search query (may fail
// gracefully when the remote API is unreachable).
package e2e

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// ── TC-SS-001 skillsearch --env ───────────────────────────────────────────────

func TestSkillSearch_Env(t *testing.T) {
	skipIfMissing(t, skillsearchBin, "skillsearch")
	stdout, stderr, err := runCmd(15*time.Second, skillsearchBin, "--env")
	if err != nil {
		t.Errorf("skillsearch --env exited with error: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
	}
	combined := stdout + stderr
	// Should contain OS information
	if !strings.Contains(combined, "OS=") && !strings.Contains(combined, "os") {
		t.Errorf("skillsearch --env did not print OS info:\n%s", combined)
	}
	t.Logf("skillsearch --env output:\n%s", combined)
}

// ── TC-SS-002 skillsearch --json --env ───────────────────────────────────────

func TestSkillSearch_EnvJSON(t *testing.T) {
	skipIfMissing(t, skillsearchBin, "skillsearch")
	stdout, stderr, err := runCmd(15*time.Second, skillsearchBin, "--json", "--env")
	if err != nil {
		t.Errorf("skillsearch --json --env exited with error: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
	}
	// stdout should be valid JSON containing an "os" field
	var parsed map[string]interface{}
	if jsonErr := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &parsed); jsonErr != nil {
		t.Errorf("skillsearch --json --env stdout is not valid JSON: %v\nstdout: %s\nstderr: %s",
			jsonErr, stdout, stderr)
		return
	}
	if _, ok := parsed["os"]; !ok {
		t.Errorf("JSON output missing 'os' field: %v", parsed)
	}
	t.Logf("skillsearch --json --env JSON:\n%s", stdout)
}

// ── TC-SS-003 skillsearch no args (prints usage) ─────────────────────────────

func TestSkillSearch_NoArgs(t *testing.T) {
	skipIfMissing(t, skillsearchBin, "skillsearch")
	stdout, stderr, _ := runCmd(10*time.Second, skillsearchBin)
	combined := stdout + stderr
	// Should print usage / help, not panic
	if strings.Contains(combined, "panic") {
		t.Errorf("skillsearch with no args panicked:\n%s", combined)
	}
	if combined == "" {
		t.Errorf("skillsearch with no args produced no output at all")
	}
	t.Logf("skillsearch no-args output:\n%s", combined)
}

// ── TC-SS-004 skillsearch --stats (network-optional) ─────────────────────────

func TestSkillSearch_Stats(t *testing.T) {
	skipIfMissing(t, skillsearchBin, "skillsearch")
	stdout, stderr, _ := runCmd(15*time.Second, skillsearchBin, "--stats")
	combined := stdout + stderr
	// Should not panic regardless of network availability
	if strings.Contains(combined, "panic") {
		t.Errorf("skillsearch --stats panicked:\n%s", combined)
	}
	t.Logf("skillsearch --stats output:\n%s", combined)
}

// ── TC-SS-005 skillsearch query (network-optional) ───────────────────────────

func TestSkillSearch_Query(t *testing.T) {
	skipIfMissing(t, skillsearchBin, "skillsearch")
	stdout, stderr, _ := runCmd(20*time.Second, skillsearchBin, "golang", "web", "server")
	combined := stdout + stderr
	// Should not panic regardless of network
	if strings.Contains(combined, "panic") {
		t.Errorf("skillsearch query panicked:\n%s", combined)
	}
	t.Logf("skillsearch query output:\n%s", combined)
}

// ── TC-SS-006 skillsearch --json query (valid JSON on success) ───────────────

func TestSkillSearch_JSONQuery(t *testing.T) {
	skipIfMissing(t, skillsearchBin, "skillsearch")
	stdout, stderr, err := runCmd(20*time.Second, skillsearchBin, "--json", "code", "review")
	// If network fails, this test passes (graceful error is acceptable).
	// If network succeeds and exit is 0, stdout must be valid JSON.
	if err == nil && strings.TrimSpace(stdout) != "" {
		var parsed interface{}
		if jsonErr := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &parsed); jsonErr != nil {
			t.Errorf("skillsearch --json query returned non-JSON on success: %v\nstdout: %s\nstderr: %s",
				jsonErr, stdout, stderr)
		} else {
			t.Logf("skillsearch --json query returned valid JSON")
		}
	} else {
		t.Logf("skillsearch --json query (network error acceptable):\nstdout: %s\nstderr: %s", stdout, stderr)
	}
}

// ── TC-SS-007 skillsearch --top flag ─────────────────────────────────────────

func TestSkillSearch_TopFlag(t *testing.T) {
	skipIfMissing(t, skillsearchBin, "skillsearch")
	stdout, stderr, _ := runCmd(20*time.Second, skillsearchBin, "--top", "3", "agent", "framework")
	combined := stdout + stderr
	if strings.Contains(combined, "panic") {
		t.Errorf("skillsearch --top panicked:\n%s", combined)
	}
	t.Logf("skillsearch --top 3 output:\n%s", combined)
}
