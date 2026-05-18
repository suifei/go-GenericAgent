//go:build sit

// Package sit provides System Integration Tests for go-GenericAgent cmd binaries.
//
// SIT verifies that individual components interact correctly — the conductor
// HTTP API, the ga→go-GenericAgent delegation chain, the hub service registry, and
// the task file-I/O pipeline.
//
// Run with:
//
//	cd go-GenericAgent
//	go test -tags sit -v -timeout 120s ./tests/sit/
package sit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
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

// ── bootstrap ────────────────────────────────────────────────────────────────

var (
	projectRoot string
	binDir      string
	go-GenericAgentBin string
	gaBin       string
	hubBin      string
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
		return fmt.Errorf("%w\n%s", err, stderr.String())
	}
	return nil
}

func TestMain(m *testing.M) {
	var err error
	projectRoot, err = findRoot()
	if err != nil {
		fmt.Fprintln(os.Stderr, "[sit]", err)
		os.Exit(1)
	}
	binDir, err = os.MkdirTemp("", "go-GenericAgent-sit-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, "[sit]", err)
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
	}
	for _, t := range targets {
		dst := filepath.Join(binDir, t.bin)
		if err := buildBin(t.pkg, dst); err != nil {
			fmt.Fprintf(os.Stderr, "[sit] BUILD FAILED %s: %v\n", t.pkg, err)
			os.RemoveAll(binDir)
			os.Exit(2)
		}
		*t.dst = dst
	}
	code := m.Run()
	os.RemoveAll(binDir)
	os.Exit(code)
}

// ── helpers ───────────────────────────────────────────────────────────────────

func runCmd(timeout time.Duration, bin string, args ...string) (string, string, error) {
	cmd := exec.Command(bin, args...)
	cmd.Dir = projectRoot
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		return "", "", err
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return out.String(), errb.String(), err
	case <-time.After(timeout):
		cmd.Process.Kill() //nolint:errcheck
		return out.String(), errb.String(), fmt.Errorf("timed out after %s", timeout)
	}
}

func findFreePort(low, high int) int {
	for p := low; p <= high; p++ {
		if ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p)); err == nil {
			ln.Close()
			return p
		}
	}
	return low
}

func waitHTTP(url string, d time.Duration) bool {
	deadline := time.Now().Add(d)
	c := &http.Client{Timeout: 2 * time.Second}
	for time.Now().Before(deadline) {
		if resp, err := c.Get(url); err == nil { //nolint:noctx
			resp.Body.Close()
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}

// startConductor launches the conductor on a free port and returns the base
// URL plus a cleanup function that kills the process.
func startConductor(t *testing.T, port int) (string, func()) {
	t.Helper()
	cmd := exec.Command(go-GenericAgentBin, "conductor",
		"--host", "127.0.0.1",
		"--port", fmt.Sprintf("%d", port))
	cmd.Dir = projectRoot
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatalf("[SIT] cannot start conductor: %v", err)
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	if !waitHTTP(base+"/", 12*time.Second) {
		cmd.Process.Kill() //nolint:errcheck
		t.Fatalf("[SIT] conductor did not start on port %d within 12s", port)
	}
	return base, func() {
		if cmd.Process != nil {
			cmd.Process.Kill() //nolint:errcheck
		}
		go cmd.Wait() //nolint:errcheck
	}
}

// getJSON issues a GET and decodes the JSON body.
func getJSON(t *testing.T, url string) map[string]any {
	t.Helper()
	c := &http.Client{Timeout: 5 * time.Second}
	resp, err := c.Get(url) //nolint:noctx
	if err != nil {
		t.Fatalf("GET %s failed: %v", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		t.Fatalf("GET %s returned %d", url, resp.StatusCode)
	}
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("GET %s JSON decode failed: %v", url, err)
	}
	return body
}

// postJSON issues a POST with a JSON body and decodes the response.
func postJSON(t *testing.T, url string, payload any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(payload)
	c := &http.Client{Timeout: 5 * time.Second}
	resp, err := c.Post(url, "application/json", bytes.NewReader(b)) //nolint:noctx
	if err != nil {
		t.Fatalf("POST %s failed: %v", url, err)
	}
	defer resp.Body.Close()
	var body map[string]any
	json.NewDecoder(resp.Body).Decode(&body) //nolint:errcheck
	return resp.StatusCode, body
}

// ─────────────────────────────────────────────────────────────────────────────
// SIT-C01: conductor HTTP API 契约验证
// ─────────────────────────────────────────────────────────────────────────────

// SIT-C01-01: GET / 返回 HTML 页面 (Content-Type: text/html)
func TestSIT_Conductor_GET_Root_ReturnsHTML(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip()
	}
	port := findFreePort(19800, 19900)
	base, cleanup := startConductor(t, port)
	defer cleanup()

	c := &http.Client{Timeout: 5 * time.Second}
	resp, err := c.Get(base + "/") //nolint:noctx
	if err != nil {
		t.Fatalf("GET / failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("expected 200, got %d", resp.StatusCode)
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.Contains(ct, "text/html") {
		t.Errorf("expected Content-Type text/html, got %q", ct)
	}
	t.Logf("SIT-C01-01 PASS: GET / → %d %s", resp.StatusCode, ct)
}

// SIT-C01-02: GET /readme 返回 text/plain
func TestSIT_Conductor_GET_Readme_ReturnsText(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip()
	}
	port := findFreePort(19900, 19990)
	base, cleanup := startConductor(t, port)
	defer cleanup()

	c := &http.Client{Timeout: 5 * time.Second}
	resp, err := c.Get(base + "/readme") //nolint:noctx
	if err != nil {
		t.Fatalf("GET /readme failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("expected 200, got %d", resp.StatusCode)
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.Contains(ct, "text/plain") {
		t.Errorf("expected Content-Type text/plain, got %q", ct)
	}
}

// SIT-C01-03: GET /subagent 返回 {"items": []} (初始空列表)
func TestSIT_Conductor_GET_Subagent_ReturnsEmptyList(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip()
	}
	port := findFreePort(20000, 20100)
	base, cleanup := startConductor(t, port)
	defer cleanup()

	body := getJSON(t, base+"/subagent")
	items, ok := body["items"]
	if !ok {
		t.Fatalf("missing 'items' in response: %v", body)
	}
	// items must be a JSON array (may be empty); null is a defect
	arr, ok := items.([]any)
	if !ok {
		// JSON null decodes to nil interface — that's the bug we're checking
		t.Fatalf("'items' is not an array (got %T %v); conductor returns null instead of []", items, items)
	}
	if len(arr) != 0 {
		t.Logf("SIT-C01-03 INFO: %d pre-existing subagents in list", len(arr))
	}
	t.Logf("SIT-C01-03 PASS: /subagent items=%v", arr)
}

// SIT-C01-04: POST /subagent without prompt → 400
func TestSIT_Conductor_POST_Subagent_MissingPrompt_Returns400(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip()
	}
	port := findFreePort(20100, 20200)
	base, cleanup := startConductor(t, port)
	defer cleanup()

	code, body := postJSON(t, base+"/subagent", map[string]any{})
	if code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d; body=%v", code, body)
	}
	if errMsg, _ := body["error"].(string); !strings.Contains(errMsg, "prompt") {
		t.Errorf("expected 'prompt' in error, got %v", body)
	}
	t.Logf("SIT-C01-04 PASS: 400 body=%v", body)
}

// SIT-C01-05: GET /subagent/{nonexistent-id} → 404
func TestSIT_Conductor_GET_SubagentByID_NotFound_Returns404(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip()
	}
	port := findFreePort(20200, 20300)
	base, cleanup := startConductor(t, port)
	defer cleanup()

	c := &http.Client{Timeout: 5 * time.Second}
	resp, err := c.Get(base + "/subagent/no-such-id-xyz") //nolint:noctx
	if err != nil {
		t.Fatalf("GET /subagent/no-such-id-xyz failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Errorf("expected 404, got %d", resp.StatusCode)
	}
}

// SIT-C01-06: GET /chat 返回 {"items": [...]}
func TestSIT_Conductor_GET_Chat_ReturnsChatList(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip()
	}
	port := findFreePort(20300, 20400)
	base, cleanup := startConductor(t, port)
	defer cleanup()

	body := getJSON(t, base+"/chat")
	if _, ok := body["items"]; !ok {
		t.Errorf("GET /chat missing 'items': %v", body)
	}
	t.Logf("SIT-C01-06 PASS: /chat items present")
}

// SIT-C01-07: POST /subagent/{id} with unknown action → 400
func TestSIT_Conductor_POST_SubagentByID_UnknownAction_Returns400(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip()
	}
	port := findFreePort(20400, 20500)
	base, cleanup := startConductor(t, port)
	defer cleanup()

	code, body := postJSON(t, base+"/subagent/fake-id", map[string]any{
		"action": "totally_unknown_action_xyz",
	})
	// Either 400 (bad action) or 404 (id not found) are both acceptable.
	if code != 400 && code != 404 {
		t.Errorf("expected 400 or 404, got %d; body=%v", code, body)
	}
	t.Logf("SIT-C01-07 PASS: status=%d body=%v", code, body)
}

// SIT-C01-08: GET /nonexistent-path → 404
func TestSIT_Conductor_GET_UnknownPath_Returns404(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip()
	}
	port := findFreePort(20500, 20600)
	base, cleanup := startConductor(t, port)
	defer cleanup()

	c := &http.Client{Timeout: 5 * time.Second}
	resp, err := c.Get(base + "/this/path/does/not/exist") //nolint:noctx
	if err != nil {
		t.Fatalf("GET unknown path failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Errorf("expected 404 for unknown path, got %d", resp.StatusCode)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// SIT-G01: ga → go-GenericAgent 委托链路
// ─────────────────────────────────────────────────────────────────────────────

// SIT-G01-01: ga list 返回完整命令表且退出 0
func TestSIT_GA_List_ContainsAllCommands(t *testing.T) {
	if gaBin == "" {
		t.Skip()
	}
	stdout, stderr, err := runCmd(10*time.Second, gaBin, "list")
	if err != nil {
		t.Errorf("ga list exit error: %v\nstdout:%s\nstderr:%s", err, stdout, stderr)
	}
	combined := stdout + stderr
	for _, cmd := range []string{"cli", "web", "tui", "hub", "configure", "tg", "feishu"} {
		if !strings.Contains(combined, cmd) {
			t.Errorf("ga list missing %q:\n%s", cmd, combined)
		}
	}
}

// SIT-G01-02: ga status 不崩溃且产生输出
func TestSIT_GA_Status_DoesNotCrash(t *testing.T) {
	if gaBin == "" {
		t.Skip()
	}
	stdout, stderr, _ := runCmd(10*time.Second, gaBin, "status")
	combined := stdout + stderr
	if combined == "" {
		t.Errorf("ga status produced no output")
	}
	if strings.Contains(combined, "panic") {
		t.Errorf("ga status panicked:\n%s", combined)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// SIT-H01: hub 服务注册表完整性
// ─────────────────────────────────────────────────────────────────────────────

// SIT-H01-01: hub --list 包含所有预期服务
func TestSIT_Hub_List_AllExpectedServices(t *testing.T) {
	if hubBin == "" {
		t.Skip()
	}
	stdout, stderr, err := runCmd(10*time.Second, hubBin, "--list")
	if err != nil {
		t.Errorf("hub --list exit error: %v\nstdout:%s\nstderr:%s", err, stdout, stderr)
	}
	combined := stdout + stderr
	expected := []string{
		"reflect/scheduler",
		"reflect/autonomous",
		"reflect/goal_mode",
		"reflect/team_worker",
		"frontends/telegram",
		"frontends/feishu",
		"frontends/discord",
		"frontends/dingtalk",
		"frontends/wecom",
		"frontends/qq",
		"frontends/conductor",
		"frontends/acp",
	}
	for _, svc := range expected {
		if !strings.Contains(combined, svc) {
			t.Errorf("hub --list missing service %q:\n%s", svc, combined)
		}
	}
	t.Logf("SIT-H01-01 PASS: all %d services listed", len(expected))
}

// ─────────────────────────────────────────────────────────────────────────────
// SIT-T01: task 文件 I/O 管道
// ─────────────────────────────────────────────────────────────────────────────

// SIT-T01-01: task 缺少 query.txt 时返回有意义的错误
func TestSIT_Task_MissingQueryFile_ReturnsError(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip()
	}
	tmpDir := t.TempDir()
	stdout, stderr, err := runCmd(10*time.Second, go-GenericAgentBin, "task", tmpDir)
	combined := stdout + stderr
	if err == nil {
		t.Errorf("task with missing query.txt should exit non-zero, got:\n%s", combined)
	}
	if !strings.Contains(combined, "query") {
		t.Errorf("expected 'query' in error message, got:\n%s", combined)
	}
}

// SIT-T01-02: task 写入 query.txt 后验证 output.txt 被创建 (requires LLM)
// If no LLM is configured this test is skipped.
func TestSIT_Task_WithQueryFile_OutputCreated(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip()
	}
	// Check LLM availability first
	stdout, _, err := runCmd(10*time.Second, go-GenericAgentBin, "list-llms")
	if err != nil || (!strings.Contains(stdout, "[0]") && !strings.Contains(stdout, "▶")) {
		t.Skip("no LLM configured, skipping task output test")
	}

	tmpDir := t.TempDir()
	queryFile := filepath.Join(tmpDir, "query.txt")
	if err := os.WriteFile(queryFile, []byte("Reply with the single word: pong. No tools needed."), 0644); err != nil {
		t.Fatalf("cannot write query.txt: %v", err)
	}
	_, _, err = runCmd(60*time.Second, go-GenericAgentBin, "task", tmpDir)
	if err != nil {
		t.Logf("task returned error (non-fatal if LLM unreachable): %v", err)
	}
	outputFile := filepath.Join(tmpDir, "output.txt")
	if _, statErr := os.Stat(outputFile); os.IsNotExist(statErr) {
		t.Errorf("expected output.txt to be created in %s", tmpDir)
	} else {
		data, _ := os.ReadFile(outputFile)
		t.Logf("SIT-T01-02 output.txt:\n%s", string(data))
	}
}
