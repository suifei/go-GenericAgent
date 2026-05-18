package conductor

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/go-GenericAgent/go-GenericAgent/internal/agent"
)

// ── extractLastSummary ────────────────────────────────────────────────────────

func TestExtractLastSummary_NoTags(t *testing.T) {
	got := extractLastSummary("no summary tags here")
	if got != "" {
		t.Errorf("got %q, want empty", got)
	}
}

func TestExtractLastSummary_SingleTag(t *testing.T) {
	got := extractLastSummary("<summary>task complete</summary>")
	if got != "task complete" {
		t.Errorf("got %q, want task complete", got)
	}
}

func TestExtractLastSummary_LastTagWins(t *testing.T) {
	input := "<summary>first</summary>\n<summary>second</summary>"
	got := extractLastSummary(input)
	if got != "second" {
		t.Errorf("got %q, want second", got)
	}
}

func TestExtractLastSummary_TrimSpace(t *testing.T) {
	got := extractLastSummary("<summary>  trimmed  </summary>")
	if got != "trimmed" {
		t.Errorf("got %q, want trimmed", got)
	}
}

func TestExtractLastSummary_TruncatesAt1000(t *testing.T) {
	long := strings.Repeat("x", 1500)
	input := "<summary>" + long + "</summary>"
	got := extractLastSummary(input)
	if len(got) != 1000 {
		t.Errorf("expected len 1000, got %d", len(got))
	}
}

// ── extractLastTextReply ──────────────────────────────────────────────────────

func TestExtractLastTextReply_NoTurns_PassthroughClean(t *testing.T) {
	got := extractLastTextReply("plain reply text")
	if got != "plain reply text" {
		t.Errorf("got %q, want plain reply text", got)
	}
}

func TestExtractLastTextReply_SplitsOnTurnMarker(t *testing.T) {
	input := "turn1 content\n**LLM Running (Turn 2) ...**\nturn2 content"
	got := extractLastTextReply(input)
	if strings.Contains(got, "turn1 content") {
		t.Errorf("expected earlier turn removed, got: %q", got)
	}
	if !strings.Contains(got, "turn2 content") {
		t.Errorf("expected turn2 content, got: %q", got)
	}
}

func TestExtractLastTextReply_StripsStatusLines(t *testing.T) {
	input := "[Status] running...\nactual reply\n[Info] done"
	got := extractLastTextReply(input)
	if strings.Contains(got, "[Status]") || strings.Contains(got, "[Info]") {
		t.Errorf("status/info lines should be stripped: %q", got)
	}
	if !strings.Contains(got, "actual reply") {
		t.Errorf("expected actual reply to remain: %q", got)
	}
}

func TestExtractLastTextReply_StripsSummaryTags(t *testing.T) {
	input := "<summary>internal note</summary>\nfinal answer"
	got := extractLastTextReply(input)
	if strings.Contains(got, "<summary>") || strings.Contains(got, "internal note") {
		t.Errorf("summary should be stripped: %q", got)
	}
}

func TestExtractLastTextReply_TruncatesAt3000(t *testing.T) {
	long := strings.Repeat("a", 4000)
	got := extractLastTextReply(long)
	if len(got) != 3000 {
		t.Errorf("expected len 3000, got %d", len(got))
	}
}

// ── strField ──────────────────────────────────────────────────────────────────

func TestStrField_Present(t *testing.T) {
	m := map[string]any{"key": "value"}
	if got := strField(m, "key"); got != "value" {
		t.Errorf("got %q, want value", got)
	}
}

func TestStrField_Missing(t *testing.T) {
	if got := strField(map[string]any{}, "key"); got != "" {
		t.Errorf("got %q, want empty", got)
	}
}

func TestStrField_WrongType(t *testing.T) {
	m := map[string]any{"key": 42}
	if got := strField(m, "key"); got != "" {
		t.Errorf("got %q, want empty for wrong type", got)
	}
}

// ── lastNChat ─────────────────────────────────────────────────────────────────

func newTestServer() *Server {
	return &Server{}
}

func TestLastNChat_Empty(t *testing.T) {
	s := newTestServer()
	// Returns empty (non-nil) slice so JSON serialises as [] not null.
	if got := s.lastNChat(5); got == nil || len(got) != 0 {
		t.Errorf("empty server: expected empty slice, got %v", got)
	}
}

func TestLastNChat_ZeroN(t *testing.T) {
	s := newTestServer()
	s.chatMessages = []*ChatMessage{{ID: "a"}}
	// n=0 returns empty (non-nil) slice.
	if got := s.lastNChat(0); got == nil || len(got) != 0 {
		t.Errorf("n=0: expected empty slice, got %v", got)
	}
}

func TestLastNChat_NGreaterThanLen(t *testing.T) {
	s := newTestServer()
	s.chatMessages = []*ChatMessage{{ID: "a"}, {ID: "b"}}
	got := s.lastNChat(10)
	if len(got) != 2 {
		t.Errorf("expected 2 (all), got %d", len(got))
	}
}

func TestLastNChat_LastN(t *testing.T) {
	s := newTestServer()
	s.chatMessages = []*ChatMessage{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}}
	got := s.lastNChat(2)
	if len(got) != 2 {
		t.Fatalf("expected 2, got %d", len(got))
	}
	if got[0].ID != "c" || got[1].ID != "d" {
		t.Errorf("expected last 2: c,d — got %s,%s", got[0].ID, got[1].ID)
	}
}

// ── unixNow ───────────────────────────────────────────────────────────────────

func TestUnixNow_ReturnsPositive(t *testing.T) {
	got := unixNow()
	if got <= 0 {
		t.Errorf("unixNow() = %f, want > 0", got)
	}
}

func TestUnixNow_Monotonic(t *testing.T) {
	t1 := unixNow()
	time.Sleep(time.Millisecond)
	t2 := unixNow()
	if t2 <= t1 {
		t.Errorf("unixNow() not monotonic: %f >= %f", t1, t2)
	}
}

// ── shortID ───────────────────────────────────────────────────────────────────

func TestShortID_NonEmpty(t *testing.T) {
	if id := shortID(); id == "" {
		t.Error("shortID returned empty string")
	}
}

func TestShortID_IsHex(t *testing.T) {
	id := shortID()
	for _, c := range id {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			t.Errorf("shortID %q contains non-hex char %c", id, c)
			return
		}
	}
}

// ── writeJSON ─────────────────────────────────────────────────────────────────

func TestWriteJSON_ContentTypeHeader(t *testing.T) {
	w := httptest.NewRecorder()
	writeJSON(w, map[string]any{"key": "value"})
	ct := w.Header().Get("Content-Type")
	if ct != "application/json; charset=utf-8" {
		t.Errorf("Content-Type: got %q, want application/json; charset=utf-8", ct)
	}
}

func TestWriteJSON_ValidJSON(t *testing.T) {
	w := httptest.NewRecorder()
	writeJSON(w, map[string]any{"msg": "hello"})
	var got map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON: %v, body: %s", err, w.Body.String())
	}
	if got["msg"] != "hello" {
		t.Errorf("msg: got %v, want hello", got["msg"])
	}
}

func TestWriteJSON_StatusOK(t *testing.T) {
	w := httptest.NewRecorder()
	writeJSON(w, "test")
	if w.Code != http.StatusOK {
		t.Errorf("status: got %d, want 200", w.Code)
	}
}

// ── addChat ───────────────────────────────────────────────────────────────────

func TestAddChat_MessageAdded(t *testing.T) {
	s := &Server{}
	item := s.addChat("hello", "user")
	if item == nil {
		t.Fatal("addChat returned nil")
	}
	if item.Msg != "hello" {
		t.Errorf("msg: got %q, want hello", item.Msg)
	}
	if item.Role != "user" {
		t.Errorf("role: got %q, want user", item.Role)
	}
	if item.Read {
		t.Error("user messages should not be pre-read")
	}
}

func TestAddChat_AgentMessagePreRead(t *testing.T) {
	s := &Server{}
	item := s.addChat("response", "assistant")
	if !item.Read {
		t.Error("assistant messages should be pre-read")
	}
}

// ── New ───────────────────────────────────────────────────────────────────────

func TestNew_DefaultHostAndPort(t *testing.T) {
	s := New("", 0)
	if s == nil {
		t.Fatal("New returned nil")
	}
	if s.host != DefaultHost {
		t.Errorf("host: got %q, want %q", s.host, DefaultHost)
	}
	if s.port != DefaultPort {
		t.Errorf("port: got %d, want %d", s.port, DefaultPort)
	}
}

func TestNew_CustomHostAndPort(t *testing.T) {
	s := New("0.0.0.0", 9999)
	if s.host != "0.0.0.0" {
		t.Errorf("host: got %q", s.host)
	}
	if s.port != 9999 {
		t.Errorf("port: got %d", s.port)
	}
}

// ── HTTP handlers ─────────────────────────────────────────────────────────────

func TestHandleIndex_ReturnHTML(t *testing.T) {
	s := New("", 0)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	s.handleIndex(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("handleIndex: got %d", rr.Code)
	}
	if !strings.Contains(rr.Header().Get("Content-Type"), "text/html") {
		t.Errorf("expected HTML content-type, got %q", rr.Header().Get("Content-Type"))
	}
}

func TestHandleIndex_NonRootPath_Returns404(t *testing.T) {
	s := New("", 0)
	req := httptest.NewRequest(http.MethodGet, "/other", nil)
	rr := httptest.NewRecorder()
	s.handleIndex(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Errorf("expected 404 for non-root path, got %d", rr.Code)
	}
}

func TestHandleReadme_ReturnPlainText(t *testing.T) {
	s := New("", 0)
	req := httptest.NewRequest(http.MethodGet, "/readme", nil)
	rr := httptest.NewRecorder()
	s.handleReadme(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("handleReadme: got %d", rr.Code)
	}
	if !strings.Contains(rr.Header().Get("Content-Type"), "text/plain") {
		t.Errorf("expected plain text, got %q", rr.Header().Get("Content-Type"))
	}
}

func TestHandleSubagent_GET_ReturnsItems(t *testing.T) {
	s := New("", 0)
	req := httptest.NewRequest(http.MethodGet, "/subagent", nil)
	rr := httptest.NewRecorder()
	s.handleSubagent(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("GET /subagent: got %d body=%s", rr.Code, rr.Body)
	}
	var resp map[string]any
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if _, ok := resp["items"]; !ok {
		t.Errorf("expected 'items' key in response: %v", resp)
	}
}

// ── addChat overflow ──────────────────────────────────────────────────────────

func TestAddChat_TrimTo200(t *testing.T) {
	s := New("", 0)
	// Fill 210 messages
	for i := 0; i < 210; i++ {
		s.addChat(fmt.Sprintf("msg %d", i), "user")
	}
	s.mu.RLock()
	n := len(s.chatMessages)
	s.mu.RUnlock()
	if n > 200 {
		t.Errorf("expected ≤200 chat messages after trim, got %d", n)
	}
}

// ── subagentSnapshot with entries ─────────────────────────────────────────────

func TestSubagentSnapshot_RunningStatus(t *testing.T) {
	s := New("", 0)
	s.mu.Lock()
	s.subagents["sa1"] = &SubAgentState{
		ID:     "sa1",
		Status: "running",
		Prompt: "do something",
		Reply:  "working on it",
	}
	s.mu.Unlock()

	items := s.subagentSnapshot()
	if len(items) != 1 {
		t.Fatalf("expected 1 snapshot item, got %d", len(items))
	}
	if items[0]["status"] != "running" {
		t.Errorf("expected running status, got %v", items[0]["status"])
	}
}

func TestSubagentSnapshot_StoppedStatus(t *testing.T) {
	s := New("", 0)
	s.mu.Lock()
	s.subagents["sa2"] = &SubAgentState{
		ID:     "sa2",
		Status: "stopped",
		Prompt: "done task",
		Reply:  "=== ASSISTANT ===\nAll done.",
	}
	s.mu.Unlock()

	items := s.subagentSnapshot()
	if len(items) != 1 {
		t.Fatalf("expected 1 snapshot item, got %d", len(items))
	}
	if items[0]["status"] != "stopped" {
		t.Errorf("expected stopped status, got %v", items[0]["status"])
	}
}

// ── handleSubagent – POST and unsupported method ──────────────────────────────

func TestHandleSubagent_UnsupportedMethod_Returns405(t *testing.T) {
	s := New("", 0)
	req := httptest.NewRequest(http.MethodDelete, "/subagent", nil)
	rr := httptest.NewRecorder()
	s.handleSubagent(rr, req)
	if rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("DELETE /subagent: expected 405, got %d", rr.Code)
	}
}

func TestHandleSubagent_POST_BadJSON_Returns400(t *testing.T) {
	s := New("", 0)
	req := httptest.NewRequest(http.MethodPost, "/subagent", strings.NewReader("not-json"))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	s.handleSubagent(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("POST /subagent bad json: expected 400, got %d body=%s", rr.Code, rr.Body)
	}
}

// ── handleSubagentByID ────────────────────────────────────────────────────────

func TestHandleSubagentByID_EmptySid_DelegatesToHandleSubagent(t *testing.T) {
	s := New("", 0)
	// Empty sid → falls through to handleSubagent GET
	req := httptest.NewRequest(http.MethodGet, "/subagent/", nil)
	rr := httptest.NewRecorder()
	s.handleSubagentByID(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("empty sid: expected 200, got %d body=%s", rr.Code, rr.Body)
	}
}

func TestHandleSubagentByID_NonPostMethod_Returns405(t *testing.T) {
	s := New("", 0)
	// DELETE is not GET or POST — should return 405 regardless of whether the id exists
	req := httptest.NewRequest(http.MethodDelete, "/subagent/some-id", nil)
	rr := httptest.NewRecorder()
	s.handleSubagentByID(rr, req)
	if rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("DELETE /subagent/id: expected 405, got %d", rr.Code)
	}
}

func TestHandleSubagentByID_BadJSON_Returns400(t *testing.T) {
	s := New("", 0)
	req := httptest.NewRequest(http.MethodPost, "/subagent/sid1", strings.NewReader("bad"))
	rr := httptest.NewRecorder()
	s.handleSubagentByID(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("POST /subagent/id bad json: expected 400, got %d", rr.Code)
	}
}

func TestHandleSubagentByID_UnknownSid_Returns404(t *testing.T) {
	s := New("", 0)
	body := `{"action":"abort","msg":""}`
	req := httptest.NewRequest(http.MethodPost, "/subagent/nonexistent", strings.NewReader(body))
	rr := httptest.NewRecorder()
	s.handleSubagentByID(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Errorf("unknown sid: expected 404, got %d body=%s", rr.Code, rr.Body)
	}
}

func TestHandleSubagentByID_KnownSid_UnknownAction_Returns400(t *testing.T) {
	s := New("", 0)
	s.mu.Lock()
	s.subagents["sid1"] = &SubAgentState{
		ID:     "sid1",
		Agent:  &agent.GenericAgent{},
		Status: "stopped",
	}
	s.mu.Unlock()
	body := `{"action":"unknown_action","msg":"test"}`
	req := httptest.NewRequest(http.MethodPost, "/subagent/sid1", strings.NewReader(body))
	rr := httptest.NewRecorder()
	s.handleSubagentByID(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("unknown action: expected 400, got %d body=%s", rr.Code, rr.Body)
	}
}

func TestHandleSubagentByID_KnownSid_AbortAction(t *testing.T) {
	s := New("", 0)
	s.mu.Lock()
	s.subagents["sid2"] = &SubAgentState{
		ID:     "sid2",
		Agent:  &agent.GenericAgent{},
		Status: "running",
	}
	s.mu.Unlock()
	body := `{"action":"abort","msg":""}`
	req := httptest.NewRequest(http.MethodPost, "/subagent/sid2", strings.NewReader(body))
	rr := httptest.NewRecorder()
	s.handleSubagentByID(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("abort: expected 200, got %d body=%s", rr.Code, rr.Body)
	}
	s.mu.RLock()
	st := s.subagents["sid2"]
	s.mu.RUnlock()
	if st.Status != "aborted" {
		t.Errorf("abort: expected status=aborted, got %q", st.Status)
	}
}

func TestHandleSubagentByID_KnownSid_KeyinfoAction(t *testing.T) {
	s := New("", 0)
	ag := &agent.GenericAgent{}
	s.mu.Lock()
	s.subagents["sid3"] = &SubAgentState{
		ID:     "sid3",
		Agent:  ag,
		Status: "stopped",
	}
	s.mu.Unlock()
	body := `{"action":"keyinfo","msg":"some key info"}`
	req := httptest.NewRequest(http.MethodPost, "/subagent/sid3", strings.NewReader(body))
	rr := httptest.NewRecorder()
	s.handleSubagentByID(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("keyinfo: expected 200, got %d body=%s", rr.Code, rr.Body)
	}
}

// ── handleChat ────────────────────────────────────────────────────────────────

func TestHandleChat_GET_ReturnsItems(t *testing.T) {
	s := New("", 0)
	s.chatMessages = append(s.chatMessages, &ChatMessage{ID: "m1", Msg: "hello", Role: "user"})
	req := httptest.NewRequest(http.MethodGet, "/chat?last=10", nil)
	rr := httptest.NewRecorder()
	s.handleChat(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /chat: expected 200, got %d body=%s", rr.Code, rr.Body)
	}
	var resp map[string]any
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if _, ok := resp["items"]; !ok {
		t.Errorf("expected 'items' key, got %v", resp)
	}
}

func TestHandleChat_GET_MarksUserMessagesRead(t *testing.T) {
	s := New("", 0)
	s.chatMessages = append(s.chatMessages, &ChatMessage{ID: "m1", Msg: "hi", Role: "user", Read: false})
	req := httptest.NewRequest(http.MethodGet, "/chat", nil)
	rr := httptest.NewRecorder()
	s.handleChat(rr, req)
	if !s.chatMessages[0].Read {
		t.Error("GET /chat: user message should be marked read")
	}
}

func TestHandleChat_POST_AddsMessage(t *testing.T) {
	s := New("", 0)
	body := `{"msg":"test message","role":"user"}`
	req := httptest.NewRequest(http.MethodPost, "/chat", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	s.handleChat(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /chat: expected 200, got %d body=%s", rr.Code, rr.Body)
	}
}

func TestHandleChat_POST_BadJSON_Returns400(t *testing.T) {
	s := New("", 0)
	req := httptest.NewRequest(http.MethodPost, "/chat", strings.NewReader("bad"))
	rr := httptest.NewRecorder()
	s.handleChat(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("POST /chat bad json: expected 400, got %d", rr.Code)
	}
}

func TestHandleChat_UnsupportedMethod_Returns405(t *testing.T) {
	s := New("", 0)
	req := httptest.NewRequest(http.MethodDelete, "/chat", nil)
	rr := httptest.NewRecorder()
	s.handleChat(rr, req)
	if rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("DELETE /chat: expected 405, got %d", rr.Code)
	}
}

func TestHandleChat_GET_DefaultLast(t *testing.T) {
	s := New("", 0)
	// No ?last param → defaults to 20
	req := httptest.NewRequest(http.MethodGet, "/chat", nil)
	rr := httptest.NewRecorder()
	s.handleChat(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("GET /chat no last: expected 200, got %d", rr.Code)
	}
}

// ── broadcast ─────────────────────────────────────────────────────────────────

func TestBroadcast_NoClients_NoPanic(t *testing.T) {
	s := New("", 0)
	// No WS clients registered; should succeed without panic.
	s.broadcast(map[string]any{"type": "ping", "ts": 123})
}

func TestBroadcast_UnmarshalablePayload_ReturnsEarly(t *testing.T) {
	s := New("", 0)
	// Channels cannot be JSON-marshalled; broadcast should return early.
	s.broadcast(map[string]any{"bad": make(chan int)})
}

func TestScheduleBroadcast_UnmarshalablePayload_NoPanic(t *testing.T) {
	s := New("", 0)
	s.scheduleBroadcast(map[string]any{"bad": make(chan int)})
	time.Sleep(20 * time.Millisecond) // let goroutine finish
}

// ── conductorPrompt ───────────────────────────────────────────────────────────

func TestConductorPrompt_EmptyServer_ContainsAPI(t *testing.T) {
	s := New("localhost", 8765)
	got := s.conductorPrompt(1, nil)
	if !strings.Contains(got, "http://localhost:8765") {
		t.Errorf("expected API base URL in prompt, got first 200 chars: %q", got[:min(200, len(got))])
	}
}

func TestConductorPrompt_CountsRunningAndStopped(t *testing.T) {
	s := New("", 0)
	s.mu.Lock()
	s.subagents["r1"] = &SubAgentState{ID: "r1", Status: "running"}
	s.subagents["r2"] = &SubAgentState{ID: "r2", Status: "running"}
	s.subagents["s1"] = &SubAgentState{ID: "s1", Status: "stopped"}
	s.mu.Unlock()

	got := s.conductorPrompt(1, nil)
	if !strings.Contains(got, "2 running") {
		t.Errorf("expected '2 running' in prompt, got: %q", got[:min(300, len(got))])
	}
	if !strings.Contains(got, "1 stopped") {
		t.Errorf("expected '1 stopped' in prompt, got: %q", got[:min(300, len(got))])
	}
}

func TestConductorPrompt_CountsUnreadMessages(t *testing.T) {
	s := New("", 0)
	s.chatMessages = []*ChatMessage{
		{ID: "m1", Role: "user", Read: false},
		{ID: "m2", Role: "user", Read: true},
		{ID: "m3", Role: "assistant", Read: false},
	}
	got := s.conductorPrompt(1, nil)
	// 1 unread user message (m1; m2 is read; m3 is assistant not user)
	if !strings.Contains(got, "1条用户未读消息") {
		t.Errorf("expected 1 unread message count, prompt: %q", got[:min(400, len(got))])
	}
}

func TestConductorPrompt_CountsSubagentDoneEvents(t *testing.T) {
	s := New("", 0)
	events := []map[string]any{
		{"type": "subagent_done", "id": "a"},
		{"type": "subagent_done", "id": "b"},
		{"type": "other_event"},
	}
	got := s.conductorPrompt(1, events)
	if !strings.Contains(got, "2个subagent完成报告") {
		t.Errorf("expected 2 done reports in prompt, got: %q", got[:min(400, len(got))])
	}
}

// ── keyinfoSubagent – not found ───────────────────────────────────────────────

func TestKeyinfoSubagent_NotFound_ReturnsError(t *testing.T) {
	s := New("", 0)
	result := s.keyinfoSubagent("nonexistent-id", "some info")
	if result["error"] == nil {
		t.Errorf("expected error for missing subagent, got %v", result)
	}
}

// ── handleSubagentByID: "input" action with running subagent ──────────────────

func TestHandleSubagentByID_InputAction_RunningSubagent_ReturnsError(t *testing.T) {
	s := New("", 0)
	s.mu.Lock()
	s.subagents["sid-input"] = &SubAgentState{
		ID:     "sid-input",
		Agent:  &agent.GenericAgent{},
		Status: "running",
	}
	s.mu.Unlock()
	body := `{"action":"input","msg":"follow up message"}`
	req := httptest.NewRequest(http.MethodPost, "/subagent/sid-input", strings.NewReader(body))
	rr := httptest.NewRecorder()
	s.handleSubagentByID(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("input running: expected 200, got %d body=%s", rr.Code, rr.Body)
	}
	var resp map[string]any
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if resp["error"] == nil {
		t.Error("expected 'error' field when subagent is still running")
	}
}

// ── broadcast: dead connection cleanup ────────────────────────────────────────

func TestBroadcast_DeadConnection_IsRemoved(t *testing.T) {
	connCh := make(chan *websocket.Conn, 1)
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		connCh <- conn
		// Block until client disconnects.
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	defer ts.Close()

	// Connect a WebSocket client.
	u := "ws" + strings.TrimPrefix(ts.URL, "http")
	clientConn, _, err := websocket.DefaultDialer.Dial(u, nil)
	if err != nil {
		t.Fatal("dial failed:", err)
	}
	defer clientConn.Close()

	// Get the server-side connection.
	serverConn := <-connCh

	// Expire the write deadline on the server conn so WriteMessage fails immediately.
	serverConn.SetWriteDeadline(time.Now().Add(-1 * time.Second))

	// Add the conn with expired deadline to wsClients.
	s := New("", 0)
	s.mu.Lock()
	s.wsClients[serverConn] = true
	s.mu.Unlock()

	// Broadcast — WriteMessage fails (expired deadline) → dead conn removed.
	s.broadcast(map[string]any{"type": "cleanup_test"})

	s.mu.RLock()
	_, exists := s.wsClients[serverConn]
	s.mu.RUnlock()
	if exists {
		t.Error("dead connection should have been removed from wsClients after broadcast")
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
