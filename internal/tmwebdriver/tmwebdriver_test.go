package tmwebdriver

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// ── extractNewTabs ────────────────────────────────────────────────────────────

func TestExtractNewTabs_NoKey(t *testing.T) {
	msg := map[string]any{"other": "data"}
	tabs := extractNewTabs(msg)
	if tabs != nil {
		t.Errorf("expected nil for missing newTabs key, got %v", tabs)
	}
}

func TestExtractNewTabs_EmptySlice(t *testing.T) {
	msg := map[string]any{"newTabs": []any{}}
	tabs := extractNewTabs(msg)
	if len(tabs) != 0 {
		t.Errorf("expected empty, got %v", tabs)
	}
}

func TestExtractNewTabs_OneTab(t *testing.T) {
	msg := map[string]any{
		"newTabs": []any{
			map[string]any{"id": "t1", "url": "https://example.com", "ts": 12345},
		},
	}
	tabs := extractNewTabs(msg)
	if len(tabs) != 1 {
		t.Fatalf("expected 1 tab, got %d", len(tabs))
	}
	if tabs[0]["id"] != "t1" {
		t.Errorf("id: got %v", tabs[0]["id"])
	}
	if _, hasTS := tabs[0]["ts"]; hasTS {
		t.Error("ts field should be deleted")
	}
}

func TestExtractNewTabs_MultipleTabs_TSRemoved(t *testing.T) {
	msg := map[string]any{
		"newTabs": []any{
			map[string]any{"id": "a", "ts": 1},
			map[string]any{"id": "b", "ts": 2},
		},
	}
	tabs := extractNewTabs(msg)
	if len(tabs) != 2 {
		t.Fatalf("expected 2 tabs, got %d", len(tabs))
	}
	for _, tab := range tabs {
		if _, hasTS := tab["ts"]; hasTS {
			t.Errorf("ts should be removed, tab=%v", tab)
		}
	}
}

func TestExtractNewTabs_NonMapElementsSkipped(t *testing.T) {
	msg := map[string]any{
		"newTabs": []any{"string", 42, map[string]any{"id": "ok"}},
	}
	tabs := extractNewTabs(msg)
	if len(tabs) != 1 {
		t.Errorf("expected 1 tab (non-maps skipped), got %d", len(tabs))
	}
	if tabs[0]["id"] != "ok" {
		t.Errorf("id: got %v", tabs[0]["id"])
	}
}

// ── containsURL ───────────────────────────────────────────────────────────────

func TestContainsURL_Match(t *testing.T) {
	info := map[string]any{"url": "https://example.com/page"}
	if !containsURL(info, "example.com") {
		t.Error("expected true for matching URL")
	}
}

func TestContainsURL_NoMatch(t *testing.T) {
	info := map[string]any{"url": "https://example.com"}
	if containsURL(info, "other.com") {
		t.Error("expected false for non-matching URL")
	}
}

func TestContainsURL_EmptyURL(t *testing.T) {
	info := map[string]any{"url": ""}
	if containsURL(info, "x") {
		t.Error("expected false for empty URL")
	}
}

func TestContainsURL_MissingURLKey(t *testing.T) {
	info := map[string]any{}
	if containsURL(info, "anything") {
		t.Error("expected false when url key missing")
	}
}

func TestContainsURL_PatternLongerThanURL(t *testing.T) {
	info := map[string]any{"url": "ab"}
	if containsURL(info, "abcde") {
		t.Error("expected false when pattern longer than URL")
	}
}

func TestContainsURL_ExactMatch(t *testing.T) {
	info := map[string]any{"url": "exact"}
	if !containsURL(info, "exact") {
		t.Error("expected true for exact URL match")
	}
}

// ── Session methods ───────────────────────────────────────────────────────────

func TestSession_URL_Present(t *testing.T) {
	s := &Session{Info: map[string]any{"url": "https://example.com"}}
	if got := s.URL(); got != "https://example.com" {
		t.Errorf("got %q", got)
	}
}

func TestSession_URL_Missing(t *testing.T) {
	s := &Session{Info: map[string]any{}}
	if got := s.URL(); got != "" {
		t.Errorf("expected empty, got %q", got)
	}
}

func TestSession_IsActive_NewSession(t *testing.T) {
	s := newSession("id1", map[string]any{"url": "https://a.com"}, typeWS, nil)
	if !s.IsActive() {
		t.Error("new session should be active")
	}
}

func TestSession_IsActive_AfterMarkDisconnected(t *testing.T) {
	s := newSession("id1", map[string]any{"url": "https://a.com"}, typeWS, nil)
	s.MarkDisconnected()
	if s.IsActive() {
		t.Error("disconnected session should not be active")
	}
}

func TestSession_Reconnect_ClearsDisconnect(t *testing.T) {
	s := newSession("id1", map[string]any{"url": "https://a.com"}, typeWS, nil)
	s.MarkDisconnected()
	s.Reconnect(map[string]any{"url": "https://b.com"}, typeWS, nil)
	if !s.IsActive() {
		t.Error("reconnected session should be active")
	}
	if s.URL() != "https://b.com" {
		t.Errorf("URL after reconnect: got %q", s.URL())
	}
}

// ── TMWebDriver zero-value methods ────────────────────────────────────────────

func newTestDriver() *TMWebDriver {
	return &TMWebDriver{
		sessions: make(map[string]*Session),
		results:  make(map[string]*jsResult),
		acks:     make(map[string]bool),
	}
}

func TestGetAllSessions_Empty(t *testing.T) {
	d := newTestDriver()
	if sessions := d.GetAllSessions(); len(sessions) != 0 {
		t.Errorf("expected empty, got %v", sessions)
	}
}

func TestGetAllSessions_WithSessions(t *testing.T) {
	d := newTestDriver()
	sess := newSession("s1", map[string]any{"url": "https://a.com"}, typeWS, nil)
	d.sessions["s1"] = sess
	d.latestSessionID = "s1"
	sessions := d.GetAllSessions()
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session, got %d", len(sessions))
	}
	if sessions[0]["id"] != "s1" {
		t.Errorf("id: got %v", sessions[0]["id"])
	}
}

func TestGetSessionDict_Empty(t *testing.T) {
	d := newTestDriver()
	dict := d.GetSessionDict()
	if len(dict) != 0 {
		t.Errorf("expected empty dict, got %v", dict)
	}
}

func TestGetSessionDict_WithSession(t *testing.T) {
	d := newTestDriver()
	sess := newSession("s2", map[string]any{"url": "https://b.com"}, typeWS, nil)
	d.sessions["s2"] = sess
	dict := d.GetSessionDict()
	if dict["s2"] != "https://b.com" {
		t.Errorf("expected https://b.com, got %q", dict["s2"])
	}
}

func TestFindSession_EmptyPattern_NoSessions(t *testing.T) {
	d := newTestDriver()
	if result := d.FindSession(""); result != nil {
		t.Errorf("expected nil, got %v", result)
	}
}

func TestFindSession_EmptyPattern_ReturnsLatest(t *testing.T) {
	d := newTestDriver()
	sess := newSession("s3", map[string]any{"url": "https://c.com"}, typeWS, nil)
	d.sessions["s3"] = sess
	d.latestSessionID = "s3"
	result := d.FindSession("")
	if len(result) != 1 {
		t.Fatalf("expected 1, got %d", len(result))
	}
	if result[0][0] != "s3" {
		t.Errorf("expected s3, got %v", result[0][0])
	}
}

func TestFindSession_WithPattern(t *testing.T) {
	d := newTestDriver()
	d.sessions["s4"] = newSession("s4", map[string]any{"url": "https://example.com"}, typeWS, nil)
	d.sessions["s5"] = newSession("s5", map[string]any{"url": "https://other.org"}, typeWS, nil)
	result := d.FindSession("example.com")
	if len(result) != 1 {
		t.Fatalf("expected 1, got %d", len(result))
	}
	if result[0][0] != "s4" {
		t.Errorf("expected s4, got %v", result[0][0])
	}
}

func TestGetDefaultSessionID_Empty(t *testing.T) {
	d := newTestDriver()
	if id := d.GetDefaultSessionID(); id != "" {
		t.Errorf("expected empty, got %q", id)
	}
}

func TestGetDefaultSessionID_AfterSetSession(t *testing.T) {
	d := newTestDriver()
	sess := newSession("s1", map[string]any{"url": "https://example.com"}, typeWS, nil)
	d.sessions["s1"] = sess
	d.latestSessionID = "s1"

	id := d.SetSession("example.com")
	if id != "s1" {
		t.Errorf("SetSession: got %q, want s1", id)
	}
	if d.GetDefaultSessionID() != "s1" {
		t.Errorf("GetDefaultSessionID: got %q, want s1", d.GetDefaultSessionID())
	}
}

func TestSetSession_NoMatch_ReturnsEmpty(t *testing.T) {
	d := newTestDriver()
	id := d.SetSession("nonexistent.com")
	if id != "" {
		t.Errorf("expected empty for no match, got %q", id)
	}
}

func TestSetSession_MultipleMatches_ReturnsFirst(t *testing.T) {
	d := newTestDriver()
	d.sessions["s1"] = newSession("s1", map[string]any{"url": "https://foo.com/a"}, typeWS, nil)
	d.sessions["s2"] = newSession("s2", map[string]any{"url": "https://foo.com/b"}, typeWS, nil)

	id := d.SetSession("foo.com")
	if id == "" {
		t.Error("expected a non-empty session ID")
	}
}

// ── remote mode tests ─────────────────────────────────────────────────────────

func newRemoteDriver(addr string) *TMWebDriver {
	d := &TMWebDriver{
		sessions:   make(map[string]*Session),
		results:    make(map[string]*jsResult),
		acks:       make(map[string]bool),
		isRemote:   true,
		remoteAddr: addr,
	}
	return d
}

func TestGetAllSessions_Remote_ReturnsResults(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"r": []any{
				map[string]any{"id": "r1", "url": "https://remote.com"},
			},
		}
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	d := newRemoteDriver(srv.URL)
	sessions := d.GetAllSessions()
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session from remote, got %d", len(sessions))
	}
	if sessions[0]["id"] != "r1" {
		t.Errorf("expected id=r1, got %v", sessions[0]["id"])
	}
}

func TestGetAllSessions_Remote_ServerError_ReturnsNil(t *testing.T) {
	d := newRemoteDriver("http://127.0.0.1:1") // guaranteed closed port
	sessions := d.GetAllSessions()
	if sessions != nil {
		t.Errorf("expected nil on error, got %v", sessions)
	}
}

func TestFindSession_Remote_ReturnsResults(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"r": []any{
				[]any{"rSess", map[string]any{"url": "https://remote.com"}},
			},
		}
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	d := newRemoteDriver(srv.URL)
	results := d.FindSession("remote.com")
	if len(results) != 1 {
		t.Fatalf("expected 1 result from remote, got %d", len(results))
	}
	if results[0][0] != "rSess" {
		t.Errorf("expected rSess, got %v", results[0][0])
	}
}

func TestFindSession_Remote_ServerError_ReturnsNil(t *testing.T) {
	d := newRemoteDriver("http://127.0.0.1:1") // guaranteed closed port
	results := d.FindSession("anything")
	if results != nil {
		t.Errorf("expected nil on error, got %v", results)
	}
}

func TestCleanSessions_KeepsRecentlyDisconnected(t *testing.T) {
	d := newTestDriver()
	sess := newSession("s1", map[string]any{"url": "https://a.com"}, typeWS, nil)
	sess.MarkDisconnected() // DisconnectAt = now (< 600s ago)
	d.sessions["s1"] = sess

	d.cleanSessions()

	if _, ok := d.sessions["s1"]; !ok {
		t.Error("recently disconnected session should not be cleaned")
	}
}

func TestCleanSessions_RemovesOldDisconnected(t *testing.T) {
	d := newTestDriver()
	sess := newSession("s1", map[string]any{"url": "https://a.com"}, typeWS, nil)
	sess.MarkDisconnected()
	// Backdate the disconnect time to >600s ago
	sess.mu.Lock()
	sess.DisconnectAt = time.Now().Add(-700 * time.Second)
	sess.mu.Unlock()
	d.sessions["s1"] = sess

	d.cleanSessions()

	if _, ok := d.sessions["s1"]; ok {
		t.Error("old disconnected session should have been cleaned")
	}
}

func TestCleanSessions_PreservesActiveSessions(t *testing.T) {
	d := newTestDriver()
	d.sessions["s1"] = newSession("s1", map[string]any{"url": "https://a.com"}, typeWS, nil)

	d.cleanSessions()

	if _, ok := d.sessions["s1"]; !ok {
		t.Error("active session should not be cleaned")
	}
}

// ── registerClient / unregisterClient ─────────────────────────────────────────

func TestRegisterClient_NewSession_CreatesEntry(t *testing.T) {
	d := newTestDriver()
	d.registerClient("tab1", typeWS, nil, map[string]any{"url": "https://example.com"})
	d.mu.RLock()
	sess := d.sessions["tab1"]
	d.mu.RUnlock()
	if sess == nil {
		t.Fatal("expected session to be registered")
	}
	if d.GetDefaultSessionID() != "tab1" {
		t.Errorf("defaultSessionID: got %q, want tab1", d.GetDefaultSessionID())
	}
}

func TestRegisterClient_ExistingSession_Reconnects(t *testing.T) {
	d := newTestDriver()
	d.sessions["tab1"] = newSession("tab1", map[string]any{"url": "https://old.com"}, typeWS, nil)
	d.sessions["tab1"].MarkDisconnected()

	d.registerClient("tab1", typeWS, nil, map[string]any{"url": "https://new.com"})
	d.mu.RLock()
	sess := d.sessions["tab1"]
	d.mu.RUnlock()
	if !sess.IsActive() {
		t.Error("session should be active after reconnect")
	}
	if sess.URL() != "https://new.com" {
		t.Errorf("URL: got %q, want https://new.com", sess.URL())
	}
}

func TestUnregisterClient_NilConn_DisconnectsNilConnSessions(t *testing.T) {
	d := newTestDriver()
	// Session with nil wsConn
	d.sessions["tab1"] = newSession("tab1", map[string]any{"url": "https://example.com"}, typeWS, nil)

	d.unregisterClient(nil)

	d.mu.RLock()
	sess := d.sessions["tab1"]
	d.mu.RUnlock()
	if sess.IsActive() {
		t.Error("session with nil conn should be disconnected after unregisterClient(nil)")
	}
}

// ── ExecuteJS – remote mode ───────────────────────────────────────────────────

func TestExecuteJS_Remote_ServerError_ReturnsError(t *testing.T) {
	d := newRemoteDriver("http://127.0.0.1:1")
	_, err := d.ExecuteJS("return 1", 10, "s1")
	if err == nil {
		t.Error("expected error when remote server unavailable")
	}
}

func TestExecuteJS_Remote_ErrorField_ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"r": map[string]any{"error": "execution failed"},
		})
	}))
	defer srv.Close()

	d := newRemoteDriver(srv.URL)
	_, err := d.ExecuteJS("return 1", 10, "sess1")
	if err == nil {
		t.Error("expected error from error field in response")
	}
	if !strings.Contains(err.Error(), "execution failed") {
		t.Errorf("expected 'execution failed' in error, got %v", err)
	}
}

func TestExecuteJS_Remote_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"r": map[string]any{"result": "42"},
		})
	}))
	defer srv.Close()

	d := newRemoteDriver(srv.URL)
	result, err := d.ExecuteJS("return 1", 10, "sess1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result["result"] != "42" {
		t.Errorf("expected result=42, got %v", result["result"])
	}
}

// ── Jump – remote mode ────────────────────────────────────────────────────────

func TestJump_Remote_ServerError_ReturnsError(t *testing.T) {
	d := newRemoteDriver("http://127.0.0.1:1")
	err := d.Jump("https://example.com")
	if err == nil {
		t.Error("Jump: expected error when remote unavailable")
	}
}

// ── newSession – typeHTTP path ────────────────────────────────────────────────

func TestNewSession_TypeHTTP_HasQueue(t *testing.T) {
	s := newSession("http-sess", map[string]any{"url": "https://x.com"}, typeHTTP, nil)
	if s.httpQueue == nil {
		t.Error("typeHTTP session should have a non-nil httpQueue")
	}
	if cap(s.httpQueue) == 0 {
		t.Error("typeHTTP session httpQueue should have capacity")
	}
}

func TestNewSession_TypeWS_NoQueue(t *testing.T) {
	s := newSession("ws-sess", nil, typeWS, nil)
	if s.httpQueue != nil {
		t.Error("typeWS session should not have an httpQueue")
	}
}

// ── Session.send ──────────────────────────────────────────────────────────────

func TestSession_Send_HTTP_Success(t *testing.T) {
	s := newSession("s1", nil, typeHTTP, nil)
	if err := s.send("hello"); err != nil {
		t.Fatalf("send to HTTP session: %v", err)
	}
	select {
	case msg := <-s.httpQueue:
		if msg != "hello" {
			t.Errorf("httpQueue: got %q, want %q", msg, "hello")
		}
	default:
		t.Error("httpQueue should contain the sent message")
	}
}

func TestSession_Send_HTTP_QueueFull(t *testing.T) {
	s := newSession("s2", nil, typeHTTP, nil)
	// Fill the queue to capacity
	for i := 0; i < cap(s.httpQueue); i++ {
		s.httpQueue <- "fill"
	}
	err := s.send("overflow")
	if err == nil {
		t.Error("send to full HTTP queue should return error")
	}
}

// ── handleWSMessage ────────────────────────────────────────────────────────────
// These cases don't use the conn parameter, so nil is safe.

func newBareDriver() *TMWebDriver {
	return &TMWebDriver{
		sessions: make(map[string]*Session),
		results:  make(map[string]*jsResult),
		acks:     make(map[string]bool),
		upgrader: websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }},
	}
}

func TestHandleWSMessage_Ack_SetsFlag(t *testing.T) {
	d := newBareDriver()
	d.handleWSMessage(nil, map[string]any{"type": "ack", "id": "req-abc"})
	d.mu.Lock()
	got := d.acks["req-abc"]
	d.mu.Unlock()
	if !got {
		t.Error("ack message should set d.acks[id] = true")
	}
}

func TestHandleWSMessage_Result_SetsSuccess(t *testing.T) {
	d := newBareDriver()
	d.handleWSMessage(nil, map[string]any{"type": "result", "id": "cmd-1", "result": "output"})
	d.mu.Lock()
	r := d.results["cmd-1"]
	d.mu.Unlock()
	if r == nil {
		t.Fatal("expected result entry for 'cmd-1'")
	}
	if !r.Success {
		t.Error("result message should set Success=true")
	}
}

func TestHandleWSMessage_Error_SetsFailure(t *testing.T) {
	d := newBareDriver()
	d.handleWSMessage(nil, map[string]any{"type": "error", "id": "cmd-2", "error": "timeout"})
	d.mu.Lock()
	r := d.results["cmd-2"]
	d.mu.Unlock()
	if r == nil {
		t.Fatal("expected result entry for 'cmd-2'")
	}
	if r.Success {
		t.Error("error message should set Success=false")
	}
}

func TestHandleWSMessage_UnknownType_NoSideEffect(t *testing.T) {
	d := newBareDriver()
	d.handleWSMessage(nil, map[string]any{"type": "ping"})
	d.mu.Lock()
	acksLen := len(d.acks)
	resultsLen := len(d.results)
	d.mu.Unlock()
	if acksLen != 0 || resultsLen != 0 {
		t.Error("unknown message type should not modify acks or results")
	}
}

// ── handleWSConn: full round-trip via httptest WebSocket server ───────────────

func TestHandleWSConn_AckMessage_AndDisconnect(t *testing.T) {
	d := newBareDriver()

	// Create an httptest server that upgrades and calls handleWSConn.
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := d.upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		go d.handleWSConn(conn)
	}))
	defer ts.Close()

	// Connect a WebSocket client.
	u := "ws" + strings.TrimPrefix(ts.URL, "http")
	clientConn, _, err := websocket.DefaultDialer.Dial(u, nil)
	if err != nil {
		t.Fatal("dial:", err)
	}

	// Send an "ack" message.
	msg := map[string]any{"type": "ack", "id": "conn-test-id"}
	payload, _ := json.Marshal(msg)
	if err := clientConn.WriteMessage(websocket.TextMessage, payload); err != nil {
		t.Fatal("write:", err)
	}
	// Small sleep to let the server goroutine process the message.
	time.Sleep(20 * time.Millisecond)

	d.mu.Lock()
	got := d.acks["conn-test-id"]
	d.mu.Unlock()
	if !got {
		t.Error("ack sent via WebSocket should set d.acks[id]=true")
	}

	// Close the client → server side ReadMessage returns error → unregisterClient → goroutine exits.
	clientConn.Close()
	time.Sleep(20 * time.Millisecond) // allow goroutine to exit
}

func TestHandleWSConn_ReadyMessage_RegistersSession(t *testing.T) {
	d := newBareDriver()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := d.upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		go d.handleWSConn(conn)
	}))
	defer ts.Close()

	u := "ws" + strings.TrimPrefix(ts.URL, "http")
	clientConn, _, err := websocket.DefaultDialer.Dial(u, nil)
	if err != nil {
		t.Fatal("dial:", err)
	}
	defer clientConn.Close()

	msg := map[string]any{"type": "ready", "sessionId": "tab-1", "url": "https://example.com", "title": "Test"}
	payload, _ := json.Marshal(msg)
	clientConn.WriteMessage(websocket.TextMessage, payload)
	time.Sleep(30 * time.Millisecond)

	d.mu.RLock()
	_, exists := d.sessions["tab-1"]
	d.mu.RUnlock()
	if !exists {
		t.Error("ready message should register session 'tab-1'")
	}
}

func TestHandleWSConn_TabsUpdate_RegistersSessions(t *testing.T) {
	d := newBareDriver()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := d.upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		go d.handleWSConn(conn)
	}))
	defer ts.Close()

	u := "ws" + strings.TrimPrefix(ts.URL, "http")
	clientConn, _, err := websocket.DefaultDialer.Dial(u, nil)
	if err != nil {
		t.Fatal("dial:", err)
	}
	defer clientConn.Close()

	msg := map[string]any{
		"type": "tabs_update",
		"tabs": []any{
			map[string]any{"id": "t2", "url": "https://example.com", "title": "Tab"},
		},
	}
	payload, _ := json.Marshal(msg)
	clientConn.WriteMessage(websocket.TextMessage, payload)
	time.Sleep(30 * time.Millisecond)

	d.mu.RLock()
	_, exists := d.sessions["t2"]
	d.mu.RUnlock()
	if !exists {
		t.Error("tabs_update message should register tab session 't2'")
	}
}

func TestHandleWSConn_InvalidJSON_IsSkipped(t *testing.T) {
	d := newBareDriver()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := d.upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		go d.handleWSConn(conn)
	}))
	defer ts.Close()

	u := "ws" + strings.TrimPrefix(ts.URL, "http")
	clientConn, _, err := websocket.DefaultDialer.Dial(u, nil)
	if err != nil {
		t.Fatal("dial:", err)
	}
	defer clientConn.Close()

	// Send invalid JSON — should be skipped (continue in loop).
	clientConn.WriteMessage(websocket.TextMessage, []byte("not-json-at-all{{{"))
	// Send valid ack after — should still be processed.
	payload, _ := json.Marshal(map[string]any{"type": "ack", "id": "after-bad-json"})
	clientConn.WriteMessage(websocket.TextMessage, payload)
	time.Sleep(30 * time.Millisecond)

	d.mu.Lock()
	got := d.acks["after-bad-json"]
	d.mu.Unlock()
	if !got {
		t.Error("valid ack after invalid JSON should still be processed")
	}
}

func TestSession_Send_WS_NilConn_ReturnsError(t *testing.T) {
	s := newSession("ws1", nil, typeWS, nil)
	err := s.send("payload")
	if err == nil {
		t.Error("send with nil WS conn should return error")
	}
}

func TestSession_Send_ExtWS_NilConn_ReturnsError(t *testing.T) {
	s := newSession("ews1", nil, typeExtWS, nil)
	err := s.send("payload")
	if err == nil {
		t.Error("send with nil extWS conn should return error")
	}
}

// ── New ───────────────────────────────────────────────────────────────────────

func TestNew_RemoteMode_SetsIsRemote(t *testing.T) {
	// Open a TCP listener on an OS-assigned port to simulate a running remote master.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	defer ln.Close()

	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	var port int
	fmt.Sscanf(portStr, "%d", &port)

	// New checks host:(arg+1). Pass port-1 so that (port-1)+1 = ln's port.
	d := New("127.0.0.1", port-1)
	if !d.isRemote {
		t.Error("expected isRemote=true when port+1 is reachable")
	}
	want := fmt.Sprintf("http://127.0.0.1:%d/link", port)
	if d.remoteAddr != want {
		t.Errorf("remoteAddr: got %q, want %q", d.remoteAddr, want)
	}
}

func TestNew_LocalMode_StartsServers(t *testing.T) {
	// Find a free port by binding it then releasing it.
	// New will try to dial port+1 (unbound), fail, and enter local mode.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	clientPort := ln.Addr().(*net.TCPAddr).Port
	ln.Close() // release; tiny TOCTOU window but acceptable in tests

	d := New("127.0.0.1", clientPort)
	if d.isRemote {
		t.Skip("port+1 was coincidentally occupied; skipping local mode test")
	}
	if d == nil {
		t.Fatal("New should return non-nil driver in local mode")
	}
	// Give servers a moment to bind
	time.Sleep(50 * time.Millisecond)
}
