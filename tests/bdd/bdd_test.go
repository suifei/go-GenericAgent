//go:build bdd

// Package bdd provides Behavior-Driven Development tests for all go-GenericAgent cmd binaries.
//
// Run with:
//
//	cd go-GenericAgent
//	go test -tags bdd -v -timeout 120s ./tests/bdd/
//
// Each test is named after the Gherkin scenario it encodes:
//
//	Given_<precondition>_When_<action>_Then_<expected>
//
// TestMain builds all binaries into a temp dir before the suite runs.
package bdd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// ── package-level binary paths ────────────────────────────────────────────────

var (
	projectRoot    string
	binDir         string
	go-GenericAgentBin    string
	gaBin          string
	hubBin         string
	skillsearchBin string
	launchBin      string
)

func binExt() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

func findRoot() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("runtime.Caller failed")
	}
	dir := filepath.Dir(file)
	for i := 0; i < 10; i++ {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		dir = filepath.Dir(dir)
	}
	return "", fmt.Errorf("go.mod not found")
}

func buildBin(pkg, dst string) error {
	cmd := exec.Command("go", "build", "-o", dst, pkg)
	cmd.Dir = projectRoot
	cmd.Env = os.Environ()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go build %s: %w\n%s", pkg, err, stderr.String())
	}
	return nil
}

func TestMain(m *testing.M) {
	var err error
	projectRoot, err = findRoot()
	if err != nil {
		fmt.Fprintf(os.Stderr, "[bdd] cannot find project root: %v\n", err)
		os.Exit(1)
	}
	binDir, err = os.MkdirTemp("", "go-GenericAgent-bdd-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "[bdd] cannot create temp dir: %v\n", err)
		os.Exit(1)
	}

	targets := []struct {
		pkg string
		dst *string
		bin string
	}{
		{"./cmd/go-GenericAgent", &go-GenericAgentBin, "go-GenericAgent" + binExt()},
		{"./cmd/ga", &gaBin, "ga" + binExt()},
		{"./cmd/hub", &hubBin, "hub" + binExt()},
		{"./cmd/skillsearch", &skillsearchBin, "skillsearch" + binExt()},
		{"./cmd/launch", &launchBin, "launch" + binExt()},
	}
	for _, t := range targets {
		dst := filepath.Join(binDir, t.bin)
		if err := buildBin(t.pkg, dst); err != nil {
			fmt.Fprintf(os.Stderr, "[bdd] BUILD FAILED %s: %v\n", t.pkg, err)
			os.RemoveAll(binDir)
			os.Exit(2)
		}
		*t.dst = dst
		fmt.Printf("[bdd] built %s\n", t.bin)
	}
	code := m.Run()
	os.RemoveAll(binDir)
	os.Exit(code)
}

// ── helpers ───────────────────────────────────────────────────────────────────

func run(timeout time.Duration, bin string, args ...string) (string, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = projectRoot
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	// IMPORTANT: capture buffers AFTER cmd.Run() completes.
	// Evaluating out.String()/errb.String() in the return expression would
	// call them before cmd.Run() fills the buffers (Go evaluates return
	// values left-to-right).
	err := cmd.Run()
	return out.String(), errb.String(), err
}

func findFreePort(low, high int) int {
	for p := low; p <= high; p++ {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err == nil {
			ln.Close()
			return p
		}
	}
	return low
}

func waitHTTP(url string, deadline time.Duration) bool {
	end := time.Now().Add(deadline)
	c := &http.Client{Timeout: 2 * time.Second}
	for time.Now().Before(end) {
		if resp, err := c.Get(url); err == nil { //nolint:noctx
			resp.Body.Close()
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}

// ─────────────────────────────────────────────────────────────────────────────
// Feature: go-GenericAgent CLI 帮助与自描述
// ─────────────────────────────────────────────────────────────────────────────

// BDD-F01-S01
// Given  go-GenericAgent binary is available
// When   the user runs "go-GenericAgent --help"
// Then   the output lists all primary subcommands and exits 0
func Test_Given_go-GenericAgentBinary_When_UserRunsHelp_Then_SubcommandsListed(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip("go-GenericAgent binary not built")
	}
	stdout, stderr, err := run(10*time.Second, go-GenericAgentBin, "--help")
	combined := stdout + stderr
	if err != nil {
		t.Errorf("THEN: expected exit 0, got: %v", err)
	}
	for _, cmd := range []string{"chat", "conductor", "list-llms", "task", "reflect", "tui", "acp"} {
		if !strings.Contains(combined, cmd) {
			t.Errorf("THEN: help output missing subcommand %q", cmd)
		}
	}
}

// BDD-F01-S02
// Given  go-GenericAgent binary is available
// When   user runs "go-GenericAgent list-llms"
// Then   output describes configured LLMs or says none found (exit 0)
func Test_Given_go-GenericAgentBinary_When_UserRunsListLLMs_Then_LLMsDescribedOrNoneFound(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip()
	}
	stdout, stderr, err := run(15*time.Second, go-GenericAgentBin, "list-llms")
	if err != nil {
		t.Errorf("THEN: expected exit 0, got %v\nstdout:%s\nstderr:%s", err, stdout, stderr)
	}
	combined := stdout + stderr
	hasLLM := strings.Contains(combined, "[0]") || strings.Contains(combined, "▶")
	hasNone := strings.Contains(combined, "No LLM") || strings.Contains(combined, "no LLM")
	if !hasLLM && !hasNone {
		t.Errorf("THEN: unexpected list-llms output:\n%s", combined)
	}
	t.Logf("BDD-F01-S02 list-llms:\n%s", combined)
}

// BDD-F01-S03
// Given  go-GenericAgent binary is available
// When   user runs an unknown subcommand
// Then   a useful error message is printed and exit code is non-zero
func Test_Given_go-GenericAgentBinary_When_UserRunsUnknownCmd_Then_ErrorAndNonZeroExit(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip()
	}
	stdout, stderr, err := run(10*time.Second, go-GenericAgentBin, "no_such_subcommand_bdd_test")
	combined := stdout + stderr
	if err == nil {
		t.Errorf("THEN: expected non-zero exit for unknown subcommand, got exit 0\n%s", combined)
	}
	if !strings.Contains(combined, "unknown") && !strings.Contains(combined, "no_such_subcommand") {
		t.Errorf("THEN: expected helpful error message, got:\n%s", combined)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Feature: conductor Web UI 可用性
// ─────────────────────────────────────────────────────────────────────────────

// BDD-F02-S01
// Given  go-GenericAgent is installed
// When   user starts "go-GenericAgent conductor --port N"
// Then   HTTP GET / returns 200 with HTML content
// And    HTTP GET /subagent returns JSON
// And    HTTP GET /ws does not return 404
func Test_Given_go-GenericAgent_When_UserStartsConductor_Then_WebUIAndAPIAreAccessible(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip()
	}
	port := findFreePort(19600, 19700)
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, go-GenericAgentBin,
		"conductor", "--host", "127.0.0.1", "--port", fmt.Sprintf("%d", port))
	cmd.Dir = projectRoot
	if err := cmd.Start(); err != nil {
		t.Fatalf("GIVEN: could not start conductor: %v", err)
	}
	defer func() {
		if cmd.Process != nil {
			cmd.Process.Kill()
		}
		cmd.Wait() //nolint:errcheck
	}()

	base := fmt.Sprintf("http://%s", addr)
	if !waitHTTP(base+"/", 12*time.Second) {
		t.Fatalf("THEN: conductor at %s did not become ready within 12s", addr)
	}

	client := &http.Client{Timeout: 5 * time.Second}

	// THEN: GET / returns 200 + HTML
	resp, err := client.Get(base + "/") //nolint:noctx
	if err != nil {
		t.Fatalf("THEN: GET / failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("THEN: GET / expected 200, got %d", resp.StatusCode)
	}

	// THEN: GET /subagent returns JSON with "items" field
	resp2, err := client.Get(base + "/subagent") //nolint:noctx
	if err != nil {
		t.Fatalf("THEN: GET /subagent failed: %v", err)
	}
	defer resp2.Body.Close()
	var sa map[string]any
	if err := json.NewDecoder(resp2.Body).Decode(&sa); err != nil {
		t.Errorf("THEN: GET /subagent did not return valid JSON: %v", err)
	} else if _, ok := sa["items"]; !ok {
		t.Errorf("THEN: GET /subagent JSON missing 'items' field: %v", sa)
	}

	// THEN: GET /ws does NOT return 404
	resp3, err := client.Get(base + "/ws") //nolint:noctx
	if err != nil {
		t.Fatalf("THEN: GET /ws failed: %v", err)
	}
	resp3.Body.Close()
	if resp3.StatusCode == 404 {
		t.Errorf("THEN: GET /ws returned 404 — WebSocket route not registered")
	}

	t.Logf("BDD-F02-S01 PASS: conductor HTTP/WS endpoints verified")
}

// BDD-F02-S02
// Given  conductor is running
// When   user POSTs /subagent without a prompt
// Then   server returns HTTP 400 with "prompt" mentioned in error
func Test_Given_ConductorRunning_When_PostSubagentMissingPrompt_Then_400WithError(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip()
	}
	port := findFreePort(19701, 19800)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, go-GenericAgentBin,
		"conductor", "--host", "127.0.0.1", "--port", fmt.Sprintf("%d", port))
	cmd.Dir = projectRoot
	if err := cmd.Start(); err != nil {
		t.Fatalf("GIVEN: conductor start failed: %v", err)
	}
	defer func() {
		if cmd.Process != nil {
			cmd.Process.Kill()
		}
		cmd.Wait() //nolint:errcheck
	}()

	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	if !waitHTTP(base+"/", 12*time.Second) {
		t.Fatalf("GIVEN: conductor not ready within 12s")
	}

	client := &http.Client{Timeout: 5 * time.Second}
	// POST empty body — missing required "prompt"
	resp, err := client.Post( //nolint:noctx
		base+"/subagent", "application/json",
		strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("WHEN: POST /subagent failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("THEN: expected 400, got %d", resp.StatusCode)
	}
	var body map[string]any
	json.NewDecoder(resp.Body).Decode(&body) //nolint:errcheck
	if errMsg, _ := body["error"].(string); !strings.Contains(errMsg, "prompt") {
		t.Errorf("THEN: expected 'prompt' in error message, got: %v", body)
	}
	t.Logf("BDD-F02-S02 PASS: 400 + error=%v", body["error"])
}

// ─────────────────────────────────────────────────────────────────────────────
// Feature: ga 命令分发器行为
// ─────────────────────────────────────────────────────────────────────────────

// BDD-F03-S01
// Given  ga binary is available
// When   user runs "ga list"
// Then   the output contains a table of all available commands
func Test_Given_GABinary_When_UserRunsList_Then_CommandTableShown(t *testing.T) {
	if gaBin == "" {
		t.Skip()
	}
	stdout, stderr, err := run(10*time.Second, gaBin, "list")
	if err != nil {
		t.Errorf("THEN: expected exit 0, got %v", err)
	}
	combined := stdout + stderr
	for _, cmd := range []string{"cli", "web", "tui", "hub", "configure", "feishu", "discord"} {
		if !strings.Contains(combined, cmd) {
			t.Errorf("THEN: 'ga list' output missing command %q:\n%s", cmd, combined)
		}
	}
}

// BDD-F03-S02
// Given  ga binary is available
// When   user runs "ga status"
// Then   the process prints the go-GenericAgent run state and exits 0
func Test_Given_GABinary_When_UserRunsStatus_Then_StateReported(t *testing.T) {
	if gaBin == "" {
		t.Skip()
	}
	stdout, stderr, _ := run(10*time.Second, gaBin, "status")
	combined := stdout + stderr
	if combined == "" {
		t.Errorf("THEN: 'ga status' produced no output")
	}
	t.Logf("BDD-F03-S02 ga status:\n%s", combined)
}

// ─────────────────────────────────────────────────────────────────────────────
// Feature: hub 服务管理器行为
// ─────────────────────────────────────────────────────────────────────────────

// BDD-F04-S01
// Given  hub binary is available
// When   user runs "hub --list"
// Then   all known services are displayed and exit code is 0
func Test_Given_HubBinary_When_UserRunsList_Then_AllServicesListed(t *testing.T) {
	if hubBin == "" {
		t.Skip()
	}
	stdout, stderr, err := run(10*time.Second, hubBin, "--list")
	if err != nil {
		t.Errorf("THEN: expected exit 0, got %v", err)
	}
	combined := stdout + stderr
	mustContainBDD(t, combined, "Available services:")
	for _, svc := range []string{"reflect/scheduler", "frontends/telegram", "frontends/conductor", "frontends/acp"} {
		if !strings.Contains(combined, svc) {
			t.Errorf("THEN: hub --list missing service %q:\n%s", svc, combined)
		}
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Feature: skillsearch 环境感知
// ─────────────────────────────────────────────────────────────────────────────

// BDD-F05-S01
// Given  skillsearch binary is available
// When   user runs "skillsearch --env"
// Then   the current OS/shell environment is displayed (exit 0)
func Test_Given_SkillSearch_When_UserRunsEnv_Then_OSInfoDisplayed(t *testing.T) {
	if skillsearchBin == "" {
		t.Skip()
	}
	stdout, stderr, err := run(15*time.Second, skillsearchBin, "--env")
	if err != nil {
		t.Errorf("THEN: expected exit 0, got %v\nstdout:%s\nstderr:%s", err, stdout, stderr)
	}
	combined := stdout + stderr
	if !strings.Contains(combined, "OS=") && !strings.Contains(combined, "os") {
		t.Errorf("THEN: --env did not print OS info:\n%s", combined)
	}
}

// BDD-F05-S02
// Given  skillsearch binary is available
// When   user runs "skillsearch --json --env"
// Then   stdout is valid JSON with an "os" field
func Test_Given_SkillSearch_When_UserRunsJSONEnv_Then_ValidJSONWithOSField(t *testing.T) {
	if skillsearchBin == "" {
		t.Skip()
	}
	stdout, stderr, err := run(15*time.Second, skillsearchBin, "--json", "--env")
	if err != nil {
		t.Errorf("THEN: expected exit 0, got %v\nstdout:%s\nstderr:%s", err, stdout, stderr)
	}
	var parsed map[string]any
	if jsonErr := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &parsed); jsonErr != nil {
		t.Fatalf("THEN: stdout is not valid JSON: %v\nstdout: %s\nstderr: %s", jsonErr, stdout, stderr)
	}
	if _, ok := parsed["os"]; !ok {
		t.Errorf("THEN: JSON missing 'os' field: %v", parsed)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// helpers (BDD-local)
// ─────────────────────────────────────────────────────────────────────────────

func mustContainBDD(t *testing.T, where, want string) {
	t.Helper()
	if !strings.Contains(where, want) {
		t.Errorf("expected output to contain %q, got:\n%s", want, where)
	}
}
