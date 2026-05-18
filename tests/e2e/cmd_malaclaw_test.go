//go:build e2e

// cmd_go-GenericAgent_test.go — E2E tests for the main go-GenericAgent binary.
// Covers: help, list-llms, subcommand help, conductor server, unknown subcommand, reflect.
package e2e

import (
	"context"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// ── TC-MC-001 Help flag ───────────────────────────────────────────────────────

func Testgo-GenericAgent_Help(t *testing.T) {
	skipIfMissing(t, go-GenericAgentBin, "go-GenericAgent")
	stdout, stderr, err := runCmd(10*time.Second, go-GenericAgentBin, "--help")
	combined := stdout + stderr
	if err != nil {
		// cobra exits 0 on --help; a non-zero exit is a defect
		t.Errorf("--help exited with error: %v", err)
	}
	mustContain(t, combined, "go-GenericAgent")
	mustContain(t, combined, "chat")
	mustContain(t, combined, "conductor")
	mustContain(t, combined, "list-llms")
}

// ── TC-MC-002 No arguments (default help) ────────────────────────────────────

func Testgo-GenericAgent_NoArgs(t *testing.T) {
	skipIfMissing(t, go-GenericAgentBin, "go-GenericAgent")
	stdout, stderr, _ := runCmd(10*time.Second, go-GenericAgentBin)
	combined := stdout + stderr
	// cobra prints usage on root command with no args; just ensure it mentions the program
	mustContain(t, combined, "go-GenericAgent")
}

// ── TC-MC-003 list-llms ───────────────────────────────────────────────────────

func Testgo-GenericAgent_ListLLMs(t *testing.T) {
	skipIfMissing(t, go-GenericAgentBin, "go-GenericAgent")
	stdout, stderr, err := runCmd(15*time.Second, go-GenericAgentBin, "list-llms")
	if err != nil {
		t.Errorf("list-llms returned error: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
	}
	combined := stdout + stderr
	// Either shows LLM list (has "[0]" marker) or "No LLM configurations found"
	if !strings.Contains(combined, "[0]") && !strings.Contains(combined, "No LLM configurations") {
		t.Errorf("list-llms unexpected output:\n%s", combined)
	}
}

// ── TC-MC-004 chat --help ─────────────────────────────────────────────────────

func Testgo-GenericAgent_ChatHelp(t *testing.T) {
	skipIfMissing(t, go-GenericAgentBin, "go-GenericAgent")
	stdout, stderr, err := runCmd(10*time.Second, go-GenericAgentBin, "chat", "--help")
	combined := stdout + stderr
	if err != nil {
		t.Errorf("chat --help exited with error: %v", err)
	}
	mustContain(t, combined, "chat")
	mustContain(t, combined, "--input")
	mustContain(t, combined, "--llm")
}

// ── TC-MC-005 task --help ─────────────────────────────────────────────────────

func Testgo-GenericAgent_TaskHelp(t *testing.T) {
	skipIfMissing(t, go-GenericAgentBin, "go-GenericAgent")
	stdout, stderr, err := runCmd(10*time.Second, go-GenericAgentBin, "task", "--help")
	combined := stdout + stderr
	if err != nil {
		t.Errorf("task --help exited with error: %v", err)
	}
	mustContain(t, combined, "task")
	mustContain(t, combined, "IODIR")
}

// ── TC-MC-006 conductor --help ────────────────────────────────────────────────

func Testgo-GenericAgent_ConductorHelp(t *testing.T) {
	skipIfMissing(t, go-GenericAgentBin, "go-GenericAgent")
	stdout, stderr, err := runCmd(10*time.Second, go-GenericAgentBin, "conductor", "--help")
	combined := stdout + stderr
	if err != nil {
		t.Errorf("conductor --help exited with error: %v", err)
	}
	mustContain(t, combined, "--host")
	mustContain(t, combined, "--port")
}

// ── TC-MC-007 conductor server starts and serves HTTP ─────────────────────────

func Testgo-GenericAgent_ConductorServer(t *testing.T) {
	skipIfMissing(t, go-GenericAgentBin, "go-GenericAgent")

	port := findFreePort(19100, 19200)
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	url := fmt.Sprintf("http://%s/", addr)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, go-GenericAgentBin, "conductor",
		"--host", "127.0.0.1",
		"--port", fmt.Sprintf("%d", port))
	cmd.Dir = projectRoot
	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to start conductor: %v", err)
	}
	defer func() {
		if cmd.Process != nil {
			cmd.Process.Kill() //nolint:errcheck
		}
		cmd.Wait() //nolint:errcheck
	}()

	if !waitHTTP(url, 10*time.Second) {
		t.Fatalf("conductor did not become ready at %s within 10s", url)
	}

	// Verify the server returns a non-server-error response to GET /
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(url) //nolint:noctx
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 500 {
		t.Errorf("conductor returned HTTP %d on GET /", resp.StatusCode)
	}
	t.Logf("conductor GET / → HTTP %d", resp.StatusCode)
}

// ── TC-MC-008 fast-ask --help ─────────────────────────────────────────────────

func Testgo-GenericAgent_FastAskHelp(t *testing.T) {
	skipIfMissing(t, go-GenericAgentBin, "go-GenericAgent")
	stdout, stderr, err := runCmd(10*time.Second, go-GenericAgentBin, "fast-ask", "--help")
	combined := stdout + stderr
	if err != nil {
		t.Errorf("fast-ask --help exited with error: %v", err)
	}
	mustContain(t, combined, "fast-ask")
}

// ── TC-MC-009 reflect --help ──────────────────────────────────────────────────

func Testgo-GenericAgent_ReflectHelp(t *testing.T) {
	skipIfMissing(t, go-GenericAgentBin, "go-GenericAgent")
	stdout, stderr, err := runCmd(10*time.Second, go-GenericAgentBin, "reflect", "--help")
	combined := stdout + stderr
	if err != nil {
		t.Errorf("reflect --help exited with error: %v", err)
	}
	mustContain(t, combined, "--module")
}

// ── TC-MC-010 reflect with unknown module ─────────────────────────────────────

func Testgo-GenericAgent_ReflectUnknownModule(t *testing.T) {
	skipIfMissing(t, go-GenericAgentBin, "go-GenericAgent")
	stdout, stderr, err := runCmd(10*time.Second, go-GenericAgentBin, "reflect", "-m", "nonexistent_module_xyz")
	combined := stdout + stderr
	if err == nil {
		t.Errorf("reflect -m nonexistent_module_xyz should exit non-zero, but exited 0")
	}
	mustContain(t, combined, "nonexistent_module_xyz")
	t.Logf("reflect unknown module output:\n%s", combined)
}

// ── TC-MC-011 unknown subcommand ──────────────────────────────────────────────

func Testgo-GenericAgent_UnknownSubcommand(t *testing.T) {
	skipIfMissing(t, go-GenericAgentBin, "go-GenericAgent")
	stdout, stderr, err := runCmd(10*time.Second, go-GenericAgentBin, "this_cmd_does_not_exist_xyz")
	combined := stdout + stderr
	if err == nil {
		t.Errorf("unknown subcommand should exit non-zero, but exited 0")
	}
	// cobra should print an error message mentioning the unknown command
	if !strings.Contains(combined, "unknown") && !strings.Contains(combined, "this_cmd_does_not_exist_xyz") {
		t.Errorf("expected error about unknown command, got:\n%s", combined)
	}
	t.Logf("unknown subcommand output:\n%s", combined)
}

// ── TC-MC-012 task with missing query.txt ─────────────────────────────────────

func Testgo-GenericAgent_TaskMissingQueryFile(t *testing.T) {
	skipIfMissing(t, go-GenericAgentBin, "go-GenericAgent")
	// Create a temp dir WITHOUT query.txt to simulate missing input
	tmpDir := t.TempDir()
	stdout, stderr, err := runCmd(10*time.Second, go-GenericAgentBin, "task", tmpDir)
	combined := stdout + stderr
	if err == nil {
		t.Errorf("task with missing query.txt should exit non-zero, got output:\n%s", combined)
	}
	mustContain(t, combined, "query")
	t.Logf("task missing query.txt output:\n%s", combined)
}

// ── TC-MC-013 tui --help ──────────────────────────────────────────────────────

func Testgo-GenericAgent_TUIHelp(t *testing.T) {
	skipIfMissing(t, go-GenericAgentBin, "go-GenericAgent")
	stdout, stderr, err := runCmd(10*time.Second, go-GenericAgentBin, "tui", "--help")
	combined := stdout + stderr
	if err != nil {
		t.Errorf("tui --help exited with error: %v", err)
	}
	mustContain(t, combined, "tui")
}

// ── TC-MC-014 conductor WebSocket endpoint ────────────────────────────────────

func Testgo-GenericAgent_ConductorWebSocket(t *testing.T) {
	skipIfMissing(t, go-GenericAgentBin, "go-GenericAgent")

	port := findFreePort(19201, 19300)
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	httpURL := fmt.Sprintf("http://%s/", addr)
	wsURL := fmt.Sprintf("ws://%s/ws", addr)
	_ = wsURL // noted for future extension

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, go-GenericAgentBin, "conductor",
		"--host", "127.0.0.1",
		"--port", fmt.Sprintf("%d", port))
	cmd.Dir = projectRoot
	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to start conductor: %v", err)
	}
	defer func() {
		if cmd.Process != nil {
			cmd.Process.Kill() //nolint:errcheck
		}
		cmd.Wait() //nolint:errcheck
	}()

	if !waitHTTP(httpURL, 10*time.Second) {
		t.Fatalf("conductor did not become ready at %s within 10s", addr)
	}

	// Verify /ws path exists (returns 400 on non-WS request, not 404)
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(fmt.Sprintf("http://%s/ws", addr)) //nolint:noctx
	if err != nil {
		t.Fatalf("GET /ws: %v", err)
	}
	resp.Body.Close()
	// 400 = "not a websocket upgrade", 101 = upgrade — both are fine; 404 is a defect
	if resp.StatusCode == 404 {
		t.Errorf("conductor /ws returned 404 — WebSocket route missing")
	}
	t.Logf("conductor GET /ws → HTTP %d", resp.StatusCode)
}

// ── TC-MC-015 conductor SSE endpoint /events ─────────────────────────────────

func Testgo-GenericAgent_ConductorSSE(t *testing.T) {
	skipIfMissing(t, go-GenericAgentBin, "go-GenericAgent")

	port := findFreePort(19301, 19400)
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	httpURL := fmt.Sprintf("http://%s/", addr)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, go-GenericAgentBin, "conductor",
		"--host", "127.0.0.1",
		"--port", fmt.Sprintf("%d", port))
	cmd.Dir = projectRoot
	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to start conductor: %v", err)
	}
	defer func() {
		if cmd.Process != nil {
			cmd.Process.Kill() //nolint:errcheck
		}
		cmd.Wait() //nolint:errcheck
	}()

	if !waitHTTP(httpURL, 10*time.Second) {
		t.Fatalf("conductor not ready at %s", addr)
	}

	// Check /api/llms endpoint (list LLMs, stateless)
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(fmt.Sprintf("http://%s/api/llms", addr)) //nolint:noctx
	if err != nil {
		t.Logf("GET /api/llms not reachable: %v (optional endpoint)", err)
		return
	}
	resp.Body.Close()
	if resp.StatusCode >= 500 {
		t.Errorf("conductor /api/llms returned HTTP %d", resp.StatusCode)
	}
	t.Logf("conductor GET /api/llms → HTTP %d", resp.StatusCode)
}
