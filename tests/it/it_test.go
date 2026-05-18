//go:build it

// Package it contains Integration Tests (IT) for the go-GenericAgent project.
//
// IT tests verify cross-package interactions at the in-process level.  They
// use exported APIs from multiple internal packages together (no subprocess
// spawning) to catch contract mismatches, wiring bugs, and integration edge
// cases that unit tests cannot detect.
//
// Run with:
//
//	go test -tags it -v -timeout 60s ./tests/it/
package it

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-GenericAgent/go-GenericAgent/internal/agent"
	"github.com/go-GenericAgent/go-GenericAgent/internal/frontends/acp"
	"github.com/go-GenericAgent/go-GenericAgent/internal/frontends/conductor"
	"github.com/go-GenericAgent/go-GenericAgent/internal/ga_cli"
	"github.com/go-GenericAgent/go-GenericAgent/internal/llm"
)

// ─────────────────────────────────────────────────────────────────────────────
// Helpers
// ─────────────────────────────────────────────────────────────────────────────

// newConductorServer starts an in-process httptest.Server backed by a real
// conductor.Server and returns the base URL plus a teardown function.
func newConductorServer(t *testing.T) (baseURL string, teardown func()) {
	t.Helper()
	srv := conductor.New("", 0)
	ts := httptest.NewServer(srv.Handler())
	return ts.URL, ts.Close
}

// getJSON performs a GET request and decodes JSON response into dst.
func getJSON(t *testing.T, url string, dst any) int {
	t.Helper()
	resp, err := http.Get(url) //nolint:noctx
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(dst); err != nil && err != io.EOF {
		t.Fatalf("GET %s decode: %v", url, err)
	}
	return resp.StatusCode
}

// postJSON performs a POST request with JSON body and decodes the JSON response.
func postJSON(t *testing.T, url string, body any, dst any) int {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := http.Post(url, "application/json", bytes.NewReader(b)) //nolint:noctx
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	defer resp.Body.Close()
	if dst != nil {
		if err := json.NewDecoder(resp.Body).Decode(dst); err != nil && err != io.EOF {
			t.Fatalf("POST %s decode: %v", url, err)
		}
	}
	return resp.StatusCode
}

// ─────────────────────────────────────────────────────────────────────────────
// IT-C01: Conductor HTTP mux routing
// ─────────────────────────────────────────────────────────────────────────────

// IT-C01-a: static routes return expected status codes and content types.
func TestConductorHTTP_StaticRoutes(t *testing.T) {
	baseURL, teardown := newConductorServer(t)
	defer teardown()

	cases := []struct {
		method     string
		path       string
		wantStatus int
		wantCT     string // substring of Content-Type header
	}{
		{"GET", "/", 200, "text/html"},
		{"GET", "/readme", 200, "text/plain"},
		{"GET", "/chat", 200, "application/json"},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			req, _ := http.NewRequest(tc.method, baseURL+tc.path, nil)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("request: %v", err)
			}
			resp.Body.Close()
			if resp.StatusCode != tc.wantStatus {
				t.Errorf("status: got %d, want %d", resp.StatusCode, tc.wantStatus)
			}
			ct := resp.Header.Get("Content-Type")
			if tc.wantCT != "" && !strings.Contains(ct, tc.wantCT) {
				t.Errorf("Content-Type: got %q, want substring %q", ct, tc.wantCT)
			}
		})
	}
}

// IT-C01-b: unknown route returns 404.
func TestConductorHTTP_UnknownRoute404(t *testing.T) {
	baseURL, teardown := newConductorServer(t)
	defer teardown()

	req, _ := http.NewRequest("GET", baseURL+"/no-such-endpoint", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown route: got %d, want 404", resp.StatusCode)
	}
}

// IT-C01-c: GET /subagent returns JSON with "items" key that is an array (not null).
func TestConductorHTTP_SubagentListIsArray(t *testing.T) {
	baseURL, teardown := newConductorServer(t)
	defer teardown()

	var resp map[string]any
	status := getJSON(t, baseURL+"/subagent", &resp)
	if status != 200 {
		t.Errorf("GET /subagent: got %d, want 200", status)
	}
	items, ok := resp["items"]
	if !ok {
		t.Fatal("response has no 'items' key")
	}
	// Must be an array ([]any), not nil/null.
	slice, ok := items.([]any)
	if !ok {
		t.Fatalf("items must be array, got %T", items)
	}
	if len(slice) != 0 {
		t.Errorf("fresh server: expected empty items, got len=%d", len(slice))
	}
}

// IT-C01-d: POST /subagent without prompt returns 400.
func TestConductorHTTP_SubagentPost_MissingPrompt(t *testing.T) {
	baseURL, teardown := newConductorServer(t)
	defer teardown()

	var resp map[string]any
	status := postJSON(t, baseURL+"/subagent", map[string]any{"other": "field"}, &resp)
	if status != http.StatusBadRequest {
		t.Errorf("POST /subagent no prompt: got %d, want 400", status)
	}
	if _, ok := resp["error"]; !ok {
		t.Errorf("expected 'error' key in 400 response: %v", resp)
	}
}

// IT-C01-e: GET /subagent/{unknownID} returns 404.
func TestConductorHTTP_SubagentByID_NotFound(t *testing.T) {
	baseURL, teardown := newConductorServer(t)
	defer teardown()

	req, _ := http.NewRequest("GET", baseURL+"/subagent/no-such-id", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown subagent: got %d, want 404", resp.StatusCode)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// IT-C02: Conductor subagent lifecycle
// ─────────────────────────────────────────────────────────────────────────────

// IT-C02-a: POST /subagent starts a subagent; GET /subagent lists it;
// POST /subagent/{id} abort transitions status to "aborted".
func TestConductorSubagent_StartListAbort(t *testing.T) {
	baseURL, teardown := newConductorServer(t)
	defer teardown()

	// 1. Start subagent
	var startResp map[string]any
	status := postJSON(t, baseURL+"/subagent", map[string]any{"prompt": "integration test task"}, &startResp)
	if status != http.StatusOK {
		t.Fatalf("POST /subagent: got %d, want 200; resp=%v", status, startResp)
	}
	id, ok := startResp["id"].(string)
	if !ok || id == "" {
		t.Fatalf("POST /subagent: expected non-empty 'id', got %v", startResp)
	}
	startStatus, _ := startResp["status"].(string)
	if startStatus != "running" {
		t.Errorf("start: expected status 'running', got %q", startStatus)
	}

	// 2. GET /subagent should now list it
	var listResp map[string]any
	getJSON(t, baseURL+"/subagent", &listResp)
	items, _ := listResp["items"].([]any)
	found := false
	for _, raw := range items {
		if item, ok := raw.(map[string]any); ok {
			if item["id"] == id {
				found = true
				break
			}
		}
	}
	if !found {
		t.Errorf("GET /subagent: newly created %q not found in items %v", id, items)
	}

	// 3. GET /subagent/{id} returns status
	var detailResp map[string]any
	getJSON(t, baseURL+"/subagent/"+id, &detailResp)
	if detailResp["id"] != id {
		t.Errorf("GET /subagent/%s: got id %v", id, detailResp["id"])
	}

	// 4. Abort the subagent
	var abortResp map[string]any
	status = postJSON(t, baseURL+"/subagent/"+id, map[string]any{"action": "abort"}, &abortResp)
	if status != http.StatusOK {
		t.Errorf("POST /subagent/%s abort: got %d, want 200", id, status)
	}
	abortedStatus, _ := abortResp["status"].(string)
	if abortedStatus != "aborted" {
		t.Errorf("abort: expected status 'aborted', got %q (resp=%v)", abortedStatus, abortResp)
	}
}

// IT-C02-b: POST /subagent/{id} with unknown action returns 400.
func TestConductorSubagent_UnknownAction(t *testing.T) {
	baseURL, teardown := newConductorServer(t)
	defer teardown()

	// Start a subagent first
	var startResp map[string]any
	postJSON(t, baseURL+"/subagent", map[string]any{"prompt": "dummy"}, &startResp)
	id, _ := startResp["id"].(string)
	if id == "" {
		t.Fatal("could not start subagent")
	}
	defer func() {
		postJSON(t, baseURL+"/subagent/"+id, map[string]any{"action": "abort"}, nil)
	}()

	var resp map[string]any
	status := postJSON(t, baseURL+"/subagent/"+id, map[string]any{"action": "frobnicator"}, &resp)
	if status != http.StatusBadRequest {
		t.Errorf("unknown action: got %d, want 400", status)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// IT-C03: Conductor chat round-trip
// ─────────────────────────────────────────────────────────────────────────────

// IT-C03-a: POST /chat adds a message; GET /chat returns it.
func TestConductorChat_PostAndGet(t *testing.T) {
	baseURL, teardown := newConductorServer(t)
	defer teardown()

	// Post a conductor message
	var postResp map[string]any
	status := postJSON(t, baseURL+"/chat",
		map[string]any{"msg": "hello integration", "role": "conductor"},
		&postResp,
	)
	if status != http.StatusOK {
		t.Fatalf("POST /chat: got %d", status)
	}
	if postResp["msg"] != "hello integration" {
		t.Errorf("POST /chat: expected msg 'hello integration', got %v", postResp["msg"])
	}
	if postResp["id"] == nil {
		t.Error("POST /chat: expected non-nil id")
	}

	// Get it back
	var getResp map[string]any
	status = getJSON(t, baseURL+"/chat?last=1", &getResp)
	if status != http.StatusOK {
		t.Fatalf("GET /chat: got %d", status)
	}
	items, _ := getResp["items"].([]any)
	if len(items) == 0 {
		t.Fatal("GET /chat: expected at least 1 item")
	}
	last, _ := items[len(items)-1].(map[string]any)
	if last["msg"] != "hello integration" {
		t.Errorf("GET /chat: expected 'hello integration', got %v", last["msg"])
	}
}

// IT-C03-b: GET /chat on a fresh server returns JSON with items key (array, not null).
func TestConductorChat_EmptyIsArray(t *testing.T) {
	baseURL, teardown := newConductorServer(t)
	defer teardown()

	var resp map[string]any
	getJSON(t, baseURL+"/chat", &resp)
	items, ok := resp["items"]
	if !ok {
		t.Fatal("GET /chat: expected 'items' key")
	}
	if _, ok := items.([]any); !ok {
		t.Fatalf("GET /chat: items must be array, got %T", items)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// IT-A01: ACP bridge initialize handshake
// ─────────────────────────────────────────────────────────────────────────────

// dispatchBridge creates a Bridge with output redirected to a buffer, sends
// line and returns the last JSON line written.
func dispatchBridge(line string) (map[string]any, error) {
	var buf bytes.Buffer
	b := acp.New(0)
	b.SetOutput(&buf)
	b.Dispatch(line)
	// Read last non-empty line
	out := strings.TrimSpace(buf.String())
	lines := strings.Split(out, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l != "" {
			var obj map[string]any
			if err := json.Unmarshal([]byte(l), &obj); err != nil {
				return nil, err
			}
			return obj, nil
		}
	}
	return nil, nil
}

// IT-A01-a: initialize returns protocolVersion.
func TestACPBridge_Initialize_ReturnsProtocolVersion(t *testing.T) {
	line := `{"jsonrpc":"2.0","method":"initialize","id":1,"params":{}}`
	resp, err := dispatchBridge(line)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if resp == nil {
		t.Fatal("expected response, got nil")
	}
	result, ok := resp["result"].(map[string]any)
	if !ok {
		t.Fatalf("expected 'result' map, got %T: %v", resp["result"], resp)
	}
	got := result["protocolVersion"]
	if got != float64(acp.ACPProtocolVersion) {
		t.Errorf("protocolVersion: got %v, want %v", got, acp.ACPProtocolVersion)
	}
	// agentInfo should be present
	info, ok := result["agentInfo"].(map[string]any)
	if !ok || info["name"] == nil {
		t.Errorf("agentInfo.name missing: %v", result)
	}
}

// IT-A01-b: unknown method returns error with code -32601.
func TestACPBridge_UnknownMethod_Returns32601(t *testing.T) {
	line := `{"jsonrpc":"2.0","method":"no/such/method","id":2,"params":{}}`
	resp, err := dispatchBridge(line)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if resp == nil {
		t.Fatal("expected error response, got nil")
	}
	errObj, ok := resp["error"].(map[string]any)
	if !ok {
		t.Fatalf("expected 'error' key, got: %v", resp)
	}
	code, _ := errObj["code"].(float64)
	if code != -32601 {
		t.Errorf("error code: got %v, want -32601", code)
	}
}

// IT-A01-c: session/new without cwd returns -32602.
func TestACPBridge_SessionNew_MissingCWD(t *testing.T) {
	line := `{"jsonrpc":"2.0","method":"session/new","id":3,"params":{}}`
	resp, err := dispatchBridge(line)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if resp == nil {
		t.Fatal("expected error response, got nil")
	}
	errObj, ok := resp["error"].(map[string]any)
	if !ok {
		t.Fatalf("expected 'error' key, got: %v", resp)
	}
	code, _ := errObj["code"].(float64)
	if code != -32602 {
		t.Errorf("error code: got %v, want -32602", code)
	}
}

// IT-A01-d: session/load returns -32601 (not supported).
func TestACPBridge_SessionLoad_NotSupported(t *testing.T) {
	line := `{"jsonrpc":"2.0","method":"session/load","id":4,"params":{}}`
	resp, err := dispatchBridge(line)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if resp == nil {
		t.Fatal("expected error response, got nil")
	}
	errObj, ok := resp["error"].(map[string]any)
	if !ok {
		t.Fatalf("expected 'error' key, got: %v", resp)
	}
	code, _ := errObj["code"].(float64)
	if code != -32601 {
		t.Errorf("error code: got %v, want -32601", code)
	}
}

// IT-A01-e: session/close returns empty result (not error).
func TestACPBridge_SessionClose_ReturnsResult(t *testing.T) {
	line := `{"jsonrpc":"2.0","method":"session/close","id":5,"params":{}}`
	resp, err := dispatchBridge(line)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if resp == nil {
		t.Fatal("expected response, got nil")
	}
	if _, hasErr := resp["error"]; hasErr {
		t.Errorf("session/close should not return error: %v", resp)
	}
	if _, hasResult := resp["result"]; !hasResult {
		t.Errorf("session/close expected 'result' key: %v", resp)
	}
}

// IT-A01-f: malformed JSON is silently ignored (no panic, no output).
func TestACPBridge_MalformedJSON_Ignored(t *testing.T) {
	var buf bytes.Buffer
	b := acp.New(0)
	b.SetOutput(&buf)
	// Should not panic or write anything
	b.Dispatch("{not json}")
	b.Dispatch("")
	b.Dispatch("   ")
	if buf.Len() != 0 {
		t.Errorf("expected no output for malformed input, got: %q", buf.String())
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// IT-AG01: Agent lifecycle
// ─────────────────────────────────────────────────────────────────────────────

// IT-AG01-a: NewGenericAgent returns a non-nil agent that is not yet running.
func TestAgent_NewNotRunning(t *testing.T) {
	ag := agent.NewGenericAgent()
	if ag == nil {
		t.Fatal("NewGenericAgent returned nil")
	}
	if ag.IsRunning() {
		t.Error("fresh agent should not be running before Run()")
	}
}

// IT-AG01-b: Abort on an idle agent is idempotent (no panic).
func TestAgent_AbortIdempotent(t *testing.T) {
	ag := agent.NewGenericAgent()
	ag.Abort() // first abort
	ag.Abort() // second abort — should not panic
	if ag.IsRunning() {
		t.Error("aborted agent should not be running")
	}
}

// IT-AG01-c: ClearHistory / AppendHistory round-trip.
func TestAgent_HistoryRoundTrip(t *testing.T) {
	ag := agent.NewGenericAgent()
	ag.ClearHistory()
	ag.AppendHistory([]string{"line one", "line two"})
	// No panic; we can't inspect history externally, but we can verify it
	// doesn't crash and GetLogPath returns something.
	if ag.GetLogPath() == "" {
		t.Error("GetLogPath should return a non-empty path")
	}
}

// IT-AG01-d: ListLLMs returns a slice (empty or non-empty depending on mykey.json).
func TestAgent_ListLLMs_ReturnSlice(t *testing.T) {
	ag := agent.NewGenericAgent()
	llms := ag.ListLLMs()
	// Must be a slice; nil is also acceptable (no LLMs configured).
	_ = llms // just checking no panic
}

// IT-AG02: Agent Run + PutTask + Abort integration.
// This test does NOT require a real LLM — it starts the agent, submits a task,
// and immediately aborts.  Either the channel closes OR a Done result arrives.
func TestAgent_RunPutTaskAbort(t *testing.T) {
	ag := agent.NewGenericAgent()
	go ag.Run()

	// Brief pause to let Run() enter its select loop.
	time.Sleep(20 * time.Millisecond)

	// PutTask returns a channel; abort immediately.
	ch := ag.PutTask("ping", "test", nil)
	ag.Abort()

	// Drain the channel: done when we see a TaskResult with Done set OR channel closes.
	deadline := time.After(5 * time.Second)
	for {
		select {
		case result, ok := <-ch:
			if !ok {
				return // channel closed — pass
			}
			if result.Done != "" {
				return // task completed (Done result) — pass
			}
		case <-deadline:
			t.Error("PutTask channel did not complete within 5s after Abort()")
			return
		}
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// IT-L01: LLM utility integration
// ─────────────────────────────────────────────────────────────────────────────

// IT-L01-a: AutoMakeURL + TryParse interact correctly.
// AutoMakeURL normalises a base URL and TryParse handles JSON independently;
// verify both work in the same call chain without interference.
func TestLLM_AutoMakeURL_and_TryParse_Interop(t *testing.T) {
	url := llm.AutoMakeURL("https://api.example.com/v1", "chat/completions")
	if url != "https://api.example.com/v1/chat/completions" {
		t.Errorf("AutoMakeURL: got %q", url)
	}

	// TryParse on a JSON blob that includes a URL string — must not corrupt it.
	blob := `{"endpoint": "` + url + `", "count": 3}`
	m, err := llm.TryParse(blob)
	if err != nil {
		t.Fatalf("TryParse: %v", err)
	}
	if m["endpoint"] != url {
		t.Errorf("TryParse endpoint: got %v, want %v", m["endpoint"], url)
	}
	if m["count"] != float64(3) {
		t.Errorf("TryParse count: got %v, want 3", m["count"])
	}
}

// IT-L01-b: GetStr/GetInt/GetBool helpers work together on same map.
func TestLLM_GetHelpers_Interop(t *testing.T) {
	m := map[string]any{
		"name":   "gpt-4",
		"tokens": float64(4096),
		"stream": true,
	}
	if got := llm.GetStr(m, "name", ""); got != "gpt-4" {
		t.Errorf("GetStr: got %q", got)
	}
	if got := llm.GetInt(m, "tokens", 0); got != 4096 {
		t.Errorf("GetInt: got %d", got)
	}
	if got := llm.GetBool(m, "stream", false); !got {
		t.Error("GetBool: expected true")
	}
	// Missing key returns default
	if got := llm.GetStr(m, "missing", "default"); got != "default" {
		t.Errorf("GetStr missing: got %q", got)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// IT-G01: ga_cli command list integration
// ─────────────────────────────────────────────────────────────────────────────

// IT-G01-a: CmdList output covers all essential commands.
func TestGaCLI_CmdList_ContainsEssentialCommands(t *testing.T) {
	// Capture stdout
	var buf bytes.Buffer
	// ga_cli.CmdList writes to os.Stdout; we redirect via a pipe.
	oldOut, pr, pw := captureStdoutPipe(t)
	ga_cli.CmdList()
	pw.Close()
	io.Copy(&buf, pr)
	restoreStdout(oldOut)

	out := buf.String()
	for _, cmd := range []string{"configure", "hub", "tui", "cli", "status", "update", "list"} {
		if !strings.Contains(out, cmd) {
			t.Errorf("CmdList: missing command %q", cmd)
		}
	}
}

// IT-G01-b: CmdList output is not empty and contains a header.
func TestGaCLI_CmdList_HasHeader(t *testing.T) {
	var buf bytes.Buffer
	oldOut, pr, pw := captureStdoutPipe(t)
	ga_cli.CmdList()
	pw.Close()
	io.Copy(&buf, pr)
	restoreStdout(oldOut)

	out := buf.String()
	if len(out) < 10 {
		t.Errorf("CmdList output too short: %q", out)
	}
	if !strings.Contains(out, "命令") {
		t.Errorf("CmdList: missing header column '命令'")
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// IT stdout capture helpers
// ─────────────────────────────────────────────────────────────────────────────

func captureStdoutPipe(t *testing.T) (old *os.File, r *os.File, w *os.File) {
	t.Helper()
	old = os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stdout = w
	return old, r, w
}

func restoreStdout(old *os.File) {
	os.Stdout = old
}
