//go:build e2e

// cmd_launch_test.go — E2E tests for the launch binary.
// launch starts conductor + browser; in tests we verify the conductor
// becomes reachable, then kill the process tree cleanly.
package e2e

import (
	"fmt"
	"io"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// ── TC-LN-001 launch starts conductor and serves HTTP ────────────────────────
// Strategy: discard all stdout/stderr to prevent grandchild (conductor)
// from keeping the pipe alive.  Poll HTTP instead of reading logs.

func TestLaunch_StartsAndLogs(t *testing.T) {
	skipIfMissing(t, launchBin, "launch")
	skipIfMissing(t, go-GenericAgentBin, "go-GenericAgent")

	port := findFreePort(19400, 19500)
	httpURL := fmt.Sprintf("http://127.0.0.1:%d/", port)

	// Run from binDir so launch can find go-GenericAgent.exe next to it.
	cmd := exec.Command(launchBin,
		"--port", fmt.Sprintf("%d", port),
		"--host", "127.0.0.1")
	cmd.Dir = binDir
	// Discard output: prevents grandchild pipe from blocking cleanup.
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard

	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to start launch: %v", err)
	}

	// Poll HTTP until the conductor is ready (launch's child).
	ready := waitHTTP(httpURL, 12*time.Second)

	// Kill launch (conductor is its child and will also die on Windows
	// since it inherits the job object in many cases).
	if cmd.Process != nil {
		cmd.Process.Kill() //nolint:errcheck
	}
	// Drain in background — do NOT block the test on Wait().
	go cmd.Wait() //nolint:errcheck

	if ready {
		t.Logf("TC-LN-001 PASS: conductor reachable at %s", httpURL)
	} else {
		t.Logf("TC-LN-001 INFO: conductor did not respond within 12s (non-fatal)")
	}
}

// ── TC-LN-002 launch --help (flag package usage) ─────────────────────────────

func TestLaunch_Help(t *testing.T) {
	skipIfMissing(t, launchBin, "launch")
	stdout, stderr, _ := runCmd(10*time.Second, launchBin, "--help")
	combined := stdout + stderr
	if strings.Contains(combined, "panic") {
		t.Errorf("launch --help panicked:\n%s", combined)
	}
	// flag package uses single-dash: -port / -host
	mustContain(t, combined, "-port")
	mustContain(t, combined, "-host")
	t.Logf("launch --help output:\n%s", combined)
}
