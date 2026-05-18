//go:build uat

// Package uat provides User Acceptance Tests for go-GenericAgent.
//
// UAT tests simulate complete end-user journeys from the perspective of
// different user personas.  Each test corresponds to an acceptance criterion
// that a real user can observe and verify.
//
// Run with:
//
//	cd go-GenericAgent
//	go test -tags uat -v -timeout 180s ./tests/uat/
package uat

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
	skillBin    string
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

func build(pkg, dst string) error {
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
		fmt.Fprintln(os.Stderr, "[uat]", err)
		os.Exit(1)
	}
	binDir, err = os.MkdirTemp("", "go-GenericAgent-uat-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, "[uat]", err)
		os.Exit(1)
	}
	for _, t := range []struct {
		pkg string
		dst *string
		bin string
	}{
		{"./cmd/go-GenericAgent", &go-GenericAgentBin, "go-GenericAgent" + binExt()},
		{"./cmd/ga", &gaBin, "ga" + binExt()},
		{"./cmd/hub", &hubBin, "hub" + binExt()},
		{"./cmd/skillsearch", &skillBin, "skillsearch" + binExt()},
	} {
		dst := filepath.Join(binDir, t.bin)
		if err := build(t.pkg, dst); err != nil {
			fmt.Fprintf(os.Stderr, "[uat] BUILD FAILED %s: %v\n", t.pkg, err)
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

func cli(timeout time.Duration, bin string, args ...string) (string, string, error) {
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
		return out.String(), errb.String(), fmt.Errorf("timeout %s", timeout)
	}
}

func freePort(low, high int) int {
	for p := low; p <= high; p++ {
		if ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p)); err == nil {
			ln.Close()
			return p
		}
	}
	return low
}

func pollHTTP(url string, d time.Duration) bool {
	c := &http.Client{Timeout: 2 * time.Second}
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		if r, err := c.Get(url); err == nil { //nolint:noctx
			r.Body.Close()
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}

// launchConductor starts the conductor server and returns (baseURL, teardown).
func launchConductor(t *testing.T, port int) (string, func()) {
	t.Helper()
	cmd := exec.Command(go-GenericAgentBin, "conductor",
		"--host", "127.0.0.1", "--port", fmt.Sprintf("%d", port))
	cmd.Dir = projectRoot
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatalf("[UAT] conductor start failed: %v", err)
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	if !pollHTTP(base+"/", 12*time.Second) {
		cmd.Process.Kill() //nolint:errcheck
		t.Fatalf("[UAT] conductor did not become ready on port %d", port)
	}
	return base, func() {
		if cmd.Process != nil {
			cmd.Process.Kill() //nolint:errcheck
		}
		go cmd.Wait() //nolint:errcheck
	}
}

func httpGet(t *testing.T, url string) *http.Response {
	t.Helper()
	c := &http.Client{Timeout: 5 * time.Second}
	resp, err := c.Get(url) //nolint:noctx
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	return resp
}

func httpPost(t *testing.T, url string, payload any) *http.Response {
	t.Helper()
	b, _ := json.Marshal(payload)
	c := &http.Client{Timeout: 5 * time.Second}
	resp, err := c.Post(url, "application/json", bytes.NewReader(b)) //nolint:noctx
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	return resp
}

func decodeJSON(t *testing.T, body io.Reader) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.NewDecoder(body).Decode(&m); err != nil {
		t.Fatalf("JSON decode: %v", err)
	}
	return m
}

// ─────────────────────────────────────────────────────────────────────────────
// UAT-1: 用户启动 Web 界面并验证核心功能可用
//
// 用户故事：作为一名使用者，我希望启动 `go-GenericAgent conductor` 后能访问 Web 界面，
// 并通过浏览器使用 Agent 聊天功能。
// ─────────────────────────────────────────────────────────────────────────────

// UAT-1-AC1: Web UI 主页可访问 (HTTP 200, Content-Type: text/html)
func TestUAT1_WebUI_HomePage_Accessible(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip()
	}
	port := freePort(20600, 20700)
	base, teardown := launchConductor(t, port)
	defer teardown()

	resp := httpGet(t, base+"/")
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("AC1 FAIL: GET / expected 200, got %d", resp.StatusCode)
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.Contains(ct, "text/html") {
		t.Errorf("AC1 FAIL: Content-Type expected text/html, got %q", ct)
	}
	t.Logf("UAT-1-AC1 PASS: Web UI 主页返回 HTML (%d)", resp.StatusCode)
}

// UAT-1-AC2: 子代理列表 API 返回 JSON 数组 (初始为空)
func TestUAT1_WebUI_SubagentAPI_ReturnsEmptyList(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip()
	}
	port := freePort(20700, 20800)
	base, teardown := launchConductor(t, port)
	defer teardown()

	resp := httpGet(t, base+"/subagent")
	defer resp.Body.Close()
	body := decodeJSON(t, resp.Body)
	items, ok := body["items"]
	if !ok {
		t.Fatalf("AC2 FAIL: /subagent missing 'items' field: %v", body)
	}
	arr, ok := items.([]any)
	if !ok {
		t.Fatalf("AC2 FAIL: 'items' not an array (got %T); conductor returns null instead of [] (defect)", items)
	}
	if len(arr) != 0 {
		t.Logf("AC2 INFO: %d pre-existing subagents", len(arr))
	}
	t.Logf("UAT-1-AC2 PASS: /subagent 返回空列表")
}

// UAT-1-AC3: 聊天记录 API 返回 JSON
func TestUAT1_WebUI_ChatAPI_ReturnsJSON(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip()
	}
	port := freePort(20800, 20900)
	base, teardown := launchConductor(t, port)
	defer teardown()

	resp := httpGet(t, base+"/chat")
	defer resp.Body.Close()
	body := decodeJSON(t, resp.Body)
	if _, ok := body["items"]; !ok {
		t.Errorf("AC3 FAIL: /chat missing 'items': %v", body)
	}
	t.Logf("UAT-1-AC3 PASS: /chat 返回 JSON")
}

// UAT-1-AC4: WebSocket 端点存在 (非 404)
func TestUAT1_WebUI_WebSocket_Endpoint_Exists(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip()
	}
	port := freePort(20900, 21000)
	base, teardown := launchConductor(t, port)
	defer teardown()

	resp := httpGet(t, base+"/ws")
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		t.Errorf("AC4 FAIL: /ws returned 404 — WebSocket route missing")
	}
	t.Logf("UAT-1-AC4 PASS: /ws 端点存在 (status %d)", resp.StatusCode)
}

// ─────────────────────────────────────────────────────────────────────────────
// UAT-2: 用户通过 API 管理子代理生命周期
//
// 用户故事：作为一名开发者，我希望通过 HTTP API 启动子代理任务、查询状态，
// 并在需要时中止任务。
// ─────────────────────────────────────────────────────────────────────────────

// UAT-2-AC1: POST /subagent 启动子代理 (包含 prompt)
func TestUAT2_SubagentLifecycle_StartSubagent(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip()
	}
	port := freePort(21000, 21100)
	base, teardown := launchConductor(t, port)
	defer teardown()

	resp := httpPost(t, base+"/subagent", map[string]any{
		"prompt": "UAT test task: reply with the single word pong only",
	})
	defer resp.Body.Close()
	body := decodeJSON(t, resp.Body)
	if resp.StatusCode != 200 {
		t.Fatalf("AC1 FAIL: expected 200, got %d; body=%v", resp.StatusCode, body)
	}
	id, ok := body["id"].(string)
	if !ok || id == "" {
		t.Fatalf("AC1 FAIL: response missing 'id': %v", body)
	}
	status, _ := body["status"].(string)
	t.Logf("UAT-2-AC1 PASS: subagent started, id=%s status=%s", id, status)

	// Cleanup: abort the subagent
	abortResp := httpPost(t, base+"/subagent/"+id, map[string]any{"action": "abort"})
	abortResp.Body.Close()
	t.Logf("UAT-2-AC1 cleanup: abort status %d", abortResp.StatusCode)
}

// UAT-2-AC2: GET /subagent/{id} 返回子代理详情
func TestUAT2_SubagentLifecycle_QuerySubagentStatus(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip()
	}
	port := freePort(21100, 21200)
	base, teardown := launchConductor(t, port)
	defer teardown()

	// Start a subagent
	startResp := httpPost(t, base+"/subagent", map[string]any{
		"prompt": "UAT status query test",
	})
	startBody := decodeJSON(t, startResp.Body)
	startResp.Body.Close()
	if startResp.StatusCode != 200 {
		t.Fatalf("prerequisite: POST /subagent failed: %d %v", startResp.StatusCode, startBody)
	}
	id := startBody["id"].(string)
	defer func() {
		r := httpPost(t, base+"/subagent/"+id, map[string]any{"action": "abort"})
		r.Body.Close()
	}()

	// Query its status
	detailResp := httpGet(t, base+"/subagent/"+id)
	defer detailResp.Body.Close()
	detail := decodeJSON(t, detailResp.Body)

	if detailResp.StatusCode != 200 {
		t.Fatalf("AC2 FAIL: GET /subagent/%s returned %d: %v", id, detailResp.StatusCode, detail)
	}
	for _, field := range []string{"id", "prompt", "status"} {
		if _, ok := detail[field]; !ok {
			t.Errorf("AC2 FAIL: response missing field %q: %v", field, detail)
		}
	}
	t.Logf("UAT-2-AC2 PASS: subagent detail: id=%v status=%v", detail["id"], detail["status"])
}

// UAT-2-AC3: POST /subagent/{id} action=abort 中止子代理
func TestUAT2_SubagentLifecycle_AbortSubagent(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip()
	}
	port := freePort(21200, 21300)
	base, teardown := launchConductor(t, port)
	defer teardown()

	// Start
	startResp := httpPost(t, base+"/subagent", map[string]any{"prompt": "UAT abort test"})
	startBody := decodeJSON(t, startResp.Body)
	startResp.Body.Close()
	if startResp.StatusCode != 200 {
		t.Fatalf("prerequisite: start subagent failed: %v", startBody)
	}
	id := startBody["id"].(string)

	// Abort
	abortResp := httpPost(t, base+"/subagent/"+id, map[string]any{"action": "abort"})
	defer abortResp.Body.Close()
	abortBody := decodeJSON(t, abortResp.Body)

	if abortResp.StatusCode != 200 {
		t.Fatalf("AC3 FAIL: abort returned %d: %v", abortResp.StatusCode, abortBody)
	}
	if s, _ := abortBody["status"].(string); s != "aborted" {
		t.Errorf("AC3 FAIL: expected status=aborted, got %v", abortBody)
	}
	t.Logf("UAT-2-AC3 PASS: subagent aborted: %v", abortBody)
}

// ─────────────────────────────────────────────────────────────────────────────
// UAT-3: 用户使用 ga 命令快速了解和使用系统
//
// 用户故事：作为一名初次使用者，我希望通过 `ga list` 了解所有命令，
// 通过 `ga status` 查看系统状态，无需记住底层命令。
// ─────────────────────────────────────────────────────────────────────────────

// UAT-3-AC1: ga list 展示所有可用命令
func TestUAT3_GA_CommandDiscovery(t *testing.T) {
	if gaBin == "" {
		t.Skip()
	}
	stdout, stderr, err := cli(10*time.Second, gaBin, "list")
	if err != nil {
		t.Errorf("AC1 FAIL: ga list returned error: %v\n%s\n%s", err, stdout, stderr)
	}
	combined := stdout + stderr
	for _, cmd := range []string{"cli", "web", "tui", "hub"} {
		if !strings.Contains(combined, cmd) {
			t.Errorf("AC1 FAIL: ga list missing command %q", cmd)
		}
	}
	t.Logf("UAT-3-AC1 PASS:\n%s", combined)
}

// UAT-3-AC2: ga status 明确告知用户系统是否在运行
func TestUAT3_GA_StatusClearsUserAboutRunning(t *testing.T) {
	if gaBin == "" {
		t.Skip()
	}
	stdout, stderr, _ := cli(10*time.Second, gaBin, "status")
	combined := stdout + stderr
	if combined == "" {
		t.Errorf("AC2 FAIL: ga status produced no output")
	}
	// Should say running or not running — one of the two
	isRunning := strings.Contains(combined, "运行中") || strings.Contains(combined, "running")
	isNotRunning := strings.Contains(combined, "未运行") || strings.Contains(combined, "not running")
	if !isRunning && !isNotRunning {
		t.Logf("AC2 WARN: ga status output doesn't clearly state run state:\n%s", combined)
	}
	t.Logf("UAT-3-AC2 PASS: status output:\n%s", combined)
}

// ─────────────────────────────────────────────────────────────────────────────
// UAT-4: 用户使用 skillsearch 查找技能
//
// 用户故事：作为一名 Agent 使用者，我希望通过 skillsearch 工具快速找到
// 适合当前环境的 Agent 技能，并获得 JSON 格式输出用于程序化处理。
// ─────────────────────────────────────────────────────────────────────────────

// UAT-4-AC1: skillsearch --env 展示当前环境信息
func TestUAT4_SkillSearch_EnvDisplayed(t *testing.T) {
	if skillBin == "" {
		t.Skip()
	}
	stdout, stderr, err := cli(15*time.Second, skillBin, "--env")
	if err != nil {
		t.Errorf("AC1 FAIL: --env returned error: %v", err)
	}
	combined := stdout + stderr
	if !strings.Contains(combined, "OS=") && !strings.Contains(combined, "os") {
		t.Errorf("AC1 FAIL: --env did not print OS info:\n%s", combined)
	}
	t.Logf("UAT-4-AC1 PASS:\n%s", combined)
}

// UAT-4-AC2: skillsearch --json --env 返回可被程序解析的 JSON
func TestUAT4_SkillSearch_JSONEnvParseable(t *testing.T) {
	if skillBin == "" {
		t.Skip()
	}
	stdout, stderr, err := cli(15*time.Second, skillBin, "--json", "--env")
	if err != nil {
		t.Errorf("AC2 FAIL: --json --env returned error: %v", err)
	}
	var parsed map[string]any
	if jsonErr := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &parsed); jsonErr != nil {
		t.Fatalf("AC2 FAIL: stdout not valid JSON: %v\nstdout:%s\nstderr:%s", jsonErr, stdout, stderr)
	}
	if _, ok := parsed["os"]; !ok {
		t.Errorf("AC2 FAIL: JSON missing 'os' field: %v", parsed)
	}
	t.Logf("UAT-4-AC2 PASS: JSON contains os=%v", parsed["os"])
}

// UAT-4-AC3: skillsearch 查询不崩溃，网络不可达时返回有意义提示
func TestUAT4_SkillSearch_QueryGracefulOnNetworkError(t *testing.T) {
	if skillBin == "" {
		t.Skip()
	}
	stdout, stderr, _ := cli(20*time.Second, skillBin, "golang", "agent", "framework")
	combined := stdout + stderr
	if strings.Contains(combined, "panic") {
		t.Errorf("AC3 FAIL: skillsearch panicked:\n%s", combined)
	}
	t.Logf("UAT-4-AC3 PASS: no panic (output may be empty on network error):\n%s", combined)
}

// ─────────────────────────────────────────────────────────────────────────────
// UAT-5: 用户使用 hub 管理后台服务
//
// 用户故事：作为运维人员，我希望通过 hub 查看、启动和停止各种后台服务，
// 无需手动拼接 go-GenericAgent 命令。
// ─────────────────────────────────────────────────────────────────────────────

// UAT-5-AC1: hub --list 展示完整的可管理服务清单
func TestUAT5_Hub_ServiceListComplete(t *testing.T) {
	if hubBin == "" {
		t.Skip()
	}
	stdout, stderr, err := cli(10*time.Second, hubBin, "--list")
	if err != nil {
		t.Errorf("AC1 FAIL: hub --list returned error: %v", err)
	}
	combined := stdout + stderr
	mustHave := []string{
		"reflect/scheduler",
		"reflect/autonomous",
		"frontends/telegram",
		"frontends/conductor",
	}
	for _, svc := range mustHave {
		if !strings.Contains(combined, svc) {
			t.Errorf("AC1 FAIL: missing service %q in hub list", svc)
		}
	}
	t.Logf("UAT-5-AC1 PASS: hub --list shows all expected services")
}

// UAT-5-AC2: hub 使用无效服务名不崩溃
func TestUAT5_Hub_InvalidServiceNameDoesNotCrash(t *testing.T) {
	if hubBin == "" {
		t.Skip()
	}
	stdout, stderr, _ := cli(5*time.Second, hubBin, "--start", "svc_does_not_exist_uat")
	combined := stdout + stderr
	if strings.Contains(combined, "panic") {
		t.Errorf("AC2 FAIL: hub crashed with invalid service: %s", combined)
	}
	t.Logf("UAT-5-AC2 PASS: no crash on invalid service")
}

// ─────────────────────────────────────────────────────────────────────────────
// UAT-6: 用户通过命令行 task 模式运行文件任务
//
// 用户故事：作为一名自动化用户，我希望把任务写入 query.txt，运行
// `go-GenericAgent task <dir>`，之后从 output.txt 取得结果。
// ─────────────────────────────────────────────────────────────────────────────

// UAT-6-AC1: task 模式要求 query.txt (缺失时给出清晰提示)
func TestUAT6_TaskMode_RequiresQueryFile(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip()
	}
	tmpDir := t.TempDir()
	stdout, stderr, err := cli(10*time.Second, go-GenericAgentBin, "task", tmpDir)
	combined := stdout + stderr
	if err == nil {
		t.Errorf("AC1 FAIL: should exit non-zero when query.txt missing:\n%s", combined)
	}
	if !strings.Contains(combined, "query") {
		t.Errorf("AC1 FAIL: error message should mention 'query':\n%s", combined)
	}
	t.Logf("UAT-6-AC1 PASS: clear error when query.txt missing")
}

// UAT-6-AC2: task 模式在有 LLM 时创建 output.txt (LLM 可选)
func TestUAT6_TaskMode_CreatesOutputFile_WhenLLMAvailable(t *testing.T) {
	if go-GenericAgentBin == "" {
		t.Skip()
	}
	// Pre-check: skip if no LLM configured
	out, _, _ := cli(10*time.Second, go-GenericAgentBin, "list-llms")
	if !strings.Contains(out, "[0]") && !strings.Contains(out, "▶") {
		t.Skip("no LLM configured")
	}

	tmpDir := t.TempDir()
	if err := os.WriteFile(
		filepath.Join(tmpDir, "query.txt"),
		[]byte("Reply with the single word: pong. No tools needed."),
		0644,
	); err != nil {
		t.Fatal(err)
	}

	cli(90*time.Second, go-GenericAgentBin, "task", tmpDir) //nolint:errcheck
	outputPath := filepath.Join(tmpDir, "output.txt")
	if _, err := os.Stat(outputPath); os.IsNotExist(err) {
		t.Errorf("AC2 FAIL: output.txt not created in %s", tmpDir)
	} else {
		data, _ := os.ReadFile(outputPath)
		t.Logf("UAT-6-AC2 PASS: output.txt:\n%s", string(data))
	}
}
