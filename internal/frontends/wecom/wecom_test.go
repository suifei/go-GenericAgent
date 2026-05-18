package wecom

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-GenericAgent/go-GenericAgent/internal/agent"
	chatcommon "github.com/go-GenericAgent/go-GenericAgent/internal/frontends/chatcommon"
)

// ── isAllowed ─────────────────────────────────────────────────────────────────

func TestIsAllowed_EmptyAllowList(t *testing.T) {
	a := &App{allowed: map[string]bool{}}
	if !a.isAllowed("anyone") {
		t.Error("empty allow list should allow everyone")
	}
}

func TestIsAllowed_Wildcard(t *testing.T) {
	a := &App{allowed: map[string]bool{"*": true}}
	if !a.isAllowed("stranger") {
		t.Error("wildcard should allow everyone")
	}
}

func TestIsAllowed_SpecificUserAllowed(t *testing.T) {
	a := &App{allowed: map[string]bool{"wxid_alice": true}}
	if !a.isAllowed("wxid_alice") {
		t.Error("wxid_alice should be allowed")
	}
}

func TestIsAllowed_SpecificUserDenied(t *testing.T) {
	a := &App{allowed: map[string]bool{"wxid_alice": true}}
	if a.isAllowed("wxid_eve") {
		t.Error("wxid_eve should be denied")
	}
}

// ── postToWeCom / sendText – empty credentials ────────────────────────────────

func TestPostToWeCom_EmptyBotID_NoPanic(t *testing.T) {
	a := &App{botID: "", secret: ""}
	// botID empty → returns early before any network call
	a.postToWeCom("user1", map[string]any{"msgtype": "text"})
}

func TestSendText_EmptyBotID_NoPanic(t *testing.T) {
	a := &App{botID: "", secret: ""}
	a.sendText("user1", "hello world, this is a test message")
}

// ── getAccessToken – cached path ──────────────────────────────────────────────

func TestGetAccessToken_CachedToken_ReturnsCached(t *testing.T) {
	a := &App{botID: "corp1", secret: "secret1"}
	// Pre-populate the global cache
	wecomToken = "cached_token_xyz"
	wecomTokenExpiry = time.Now().Add(1 * time.Hour)
	defer func() { wecomToken = "" }()

	token, err := a.getAccessToken()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if token != "cached_token_xyz" {
		t.Errorf("got %q, want cached_token_xyz", token)
	}
}

// ── handleCallback ────────────────────────────────────────────────────────────

func TestHandleCallback_GET_ReturnsEchoStr(t *testing.T) {
	a := &App{allowed: map[string]bool{}}
	req := httptest.NewRequest(http.MethodGet, "/wecom?echostr=verify123", nil)
	w := httptest.NewRecorder()
	a.handleCallback(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status: got %d, want 200", w.Code)
	}
	if w.Body.String() != "verify123" {
		t.Errorf("body: got %q, want verify123", w.Body.String())
	}
}

func TestHandleCallback_PutMethod_Returns405(t *testing.T) {
	a := &App{allowed: map[string]bool{}}
	req := httptest.NewRequest(http.MethodPut, "/wecom", nil)
	w := httptest.NewRecorder()
	a.handleCallback(w, req)
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("status: got %d, want 405", w.Code)
	}
}

func TestHandleCallback_BadJSON_Returns400(t *testing.T) {
	a := &App{allowed: map[string]bool{}}
	req := httptest.NewRequest(http.MethodPost, "/wecom", strings.NewReader("{not json"))
	w := httptest.NewRecorder()
	a.handleCallback(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status: got %d, want 400", w.Code)
	}
}

func TestHandleCallback_NonTextMsg_Returns200(t *testing.T) {
	a := &App{allowed: map[string]bool{}}
	body := `{"ToUserName":"bot","FromUserName":"user1","MsgType":"image","Content":""}`
	req := httptest.NewRequest(http.MethodPost, "/wecom", strings.NewReader(body))
	w := httptest.NewRecorder()
	a.handleCallback(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status: got %d, want 200", w.Code)
	}
}

func TestHandleCallback_TextEmptyContent_Returns200(t *testing.T) {
	a := &App{allowed: map[string]bool{}}
	body := `{"ToUserName":"bot","FromUserName":"user1","MsgType":"text","Content":""}`
	req := httptest.NewRequest(http.MethodPost, "/wecom", strings.NewReader(body))
	w := httptest.NewRecorder()
	a.handleCallback(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status: got %d, want 200", w.Code)
	}
}

func TestHandleCallback_NotAllowed_Returns200(t *testing.T) {
	// User not in allowed list; sendText is a no-op because botID is empty
	a := &App{
		botID:   "",
		secret:  "",
		allowed: map[string]bool{"admin": true},
	}
	body := `{"ToUserName":"bot","FromUserName":"user1","MsgType":"text","Content":"hello"}`
	req := httptest.NewRequest(http.MethodPost, "/wecom", strings.NewReader(body))
	w := httptest.NewRecorder()
	a.handleCallback(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status: got %d, want 200", w.Code)
	}
}

// newWecomTestApp creates an App with empty credentials (sendText is a no-op)
// but a properly initialised agent + chat so handleCallback can proceed past
// the early-exit checks.
func newWecomTestApp() *App {
	ag := agent.NewGenericAgent()
	return &App{
		botID:   "", // empty → postToWeCom returns early, no network
		secret:  "",
		allowed: map[string]bool{}, // empty → allow everyone
		ag:      ag,
		chat:    chatcommon.NewAgentChat(ag, "WeCom", "wecom"),
	}
}

func TestHandleCallback_AllowedUser_BtwPrefix_Returns200(t *testing.T) {
	a := newWecomTestApp()
	body := `{"FromUserName":"user1","MsgType":"text","Content":"/btw what time is it"}`
	req := httptest.NewRequest(http.MethodPost, "/wecom", strings.NewReader(body))
	w := httptest.NewRecorder()
	a.handleCallback(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status: got %d, want 200", w.Code)
	}
}

func TestHandleCallback_AllowedUser_SlashStatus_Returns200(t *testing.T) {
	a := newWecomTestApp()
	body := `{"FromUserName":"user2","MsgType":"text","Content":"/status"}`
	req := httptest.NewRequest(http.MethodPost, "/wecom", strings.NewReader(body))
	w := httptest.NewRecorder()
	a.handleCallback(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status: got %d, want 200", w.Code)
	}
}

func TestHandleCallback_AllowedUser_RegularText_Returns200(t *testing.T) {
	a := newWecomTestApp()
	body := `{"FromUserName":"user3","MsgType":"text","Content":"hello agent, run a task"}`
	req := httptest.NewRequest(http.MethodPost, "/wecom", strings.NewReader(body))
	w := httptest.NewRecorder()
	a.handleCallback(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status: got %d, want 200", w.Code)
	}
}

// ── New ───────────────────────────────────────────────────────────────────────

func TestNew_DefaultPort_SetsDefaultPort(t *testing.T) {
	a := New("botABC", "secretXYZ", nil, 0, 0)
	if a.port != defaultPort {
		t.Errorf("port: got %d, want %d", a.port, defaultPort)
	}
}

func TestNew_CustomPort_SetsGivenPort(t *testing.T) {
	a := New("b", "s", nil, 19599, 0)
	if a.port != 19599 {
		t.Errorf("port: got %d, want 19599", a.port)
	}
}

func TestNew_AllowedUsers_TrimmedAndStored(t *testing.T) {
	a := New("b", "s", []string{"alice", " bob ", ""}, 0, 0)
	if !a.allowed["alice"] {
		t.Error("alice should be in allowed set")
	}
	if !a.allowed["bob"] {
		t.Error("bob (trimmed) should be in allowed set")
	}
	if a.allowed[" bob "] {
		t.Error("untrimmed ' bob ' should not be in allowed set")
	}
	if a.allowed[""] {
		t.Error("empty string should not be in allowed set")
	}
}

func TestNew_FieldsStored(t *testing.T) {
	a := New("mybot", "mysecret", nil, 0, 0)
	if a.botID != "mybot" {
		t.Errorf("botID: got %q, want mybot", a.botID)
	}
	if a.secret != "mysecret" {
		t.Errorf("secret: got %q, want mysecret", a.secret)
	}
	if a.ag == nil {
		t.Error("ag must not be nil")
	}
	if a.chat == nil {
		t.Error("chat must not be nil")
	}
}

// ── StartFromMykeys ───────────────────────────────────────────────────────────

func TestStartFromMykeys_MissingCredentials_ReturnsError(t *testing.T) {
	// In environments without wecom_bot_id / wecom_secret in mykey.json,
	// StartFromMykeys must return an error rather than attempt to bind.
	err := StartFromMykeys(0)
	if err == nil {
		// Real credentials present — Start() would block on ListenAndServe.
		t.Skip("wecom credentials found in mykey.json; skipping to avoid blocking")
	}
	if !strings.Contains(err.Error(), "wecom_bot_id") {
		t.Errorf("unexpected error message: %v", err)
	}
}

// ── mockTransportWC ───────────────────────────────────────────────────────────

type mockTransportWC struct {
	response *http.Response
	err      error
}

func (m *mockTransportWC) RoundTrip(_ *http.Request) (*http.Response, error) {
	return m.response, m.err
}

// ── getAccessToken: HTTP paths ─────────────────────────────────────────────────

func TestGetAccessToken_HTTPError_ReturnsError(t *testing.T) {
	wecomToken = ""
	wecomTokenExpiry = time.Time{}
	a := &App{botID: "bot123", secret: "secret123"}
	orig := http.DefaultClient.Transport
	defer func() {
		http.DefaultClient.Transport = orig
		wecomToken = ""
		wecomTokenExpiry = time.Time{}
	}()
	http.DefaultClient.Transport = &mockTransportWC{err: fmt.Errorf("network error")}
	_, err := a.getAccessToken()
	if err == nil {
		t.Error("expected error when HTTP transport fails, got nil")
	}
}

func TestGetAccessToken_HTTPSuccess_SetsToken(t *testing.T) {
	wecomToken = ""
	wecomTokenExpiry = time.Time{}
	a := &App{botID: "bot123", secret: "secret123"}
	orig := http.DefaultClient.Transport
	defer func() {
		http.DefaultClient.Transport = orig
		wecomToken = ""
		wecomTokenExpiry = time.Time{}
	}()
	body := `{"access_token":"fake-wecom-token","expires_in":7200}`
	http.DefaultClient.Transport = &mockTransportWC{
		response: &http.Response{
			StatusCode: 200,
			Body:       io.NopCloser(strings.NewReader(body)),
			Header:     make(http.Header),
		},
	}
	token, err := a.getAccessToken()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if token != "fake-wecom-token" {
		t.Errorf("expected fake-wecom-token, got %q", token)
	}
	if wecomToken != "fake-wecom-token" {
		t.Error("wecomToken global should be cached")
	}
}
