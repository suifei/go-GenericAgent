package dingtalk

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-GenericAgent/go-GenericAgent/internal/agent"
	chatcommon "github.com/go-GenericAgent/go-GenericAgent/internal/frontends/chatcommon"
	dtchatbot "github.com/open-dingtalk/dingtalk-stream-sdk-go/chatbot"
)

// ── mustJSON ──────────────────────────────────────────────────────────────────

func TestMustJSON_Map(t *testing.T) {
	got := mustJSON(map[string]any{"key": "value"})
	var obj map[string]any
	if err := json.Unmarshal([]byte(got), &obj); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if obj["key"] != "value" {
		t.Errorf("key: got %v, want value", obj["key"])
	}
}

func TestMustJSON_Slice(t *testing.T) {
	got := mustJSON([]int{1, 2, 3})
	if got != "[1,2,3]" {
		t.Errorf("got %q, want [1,2,3]", got)
	}
}

func TestMustJSON_String(t *testing.T) {
	got := mustJSON("hello")
	if got != `"hello"` {
		t.Errorf("got %q, want \"hello\"", got)
	}
}

func TestMustJSON_Number(t *testing.T) {
	got := mustJSON(42)
	if got != "42" {
		t.Errorf("got %q, want 42", got)
	}
}

func TestMustJSON_NoWhitespace(t *testing.T) {
	got := mustJSON(map[string]any{"a": "b"})
	if strings.Contains(got, " ") || strings.Contains(got, "\n") {
		t.Errorf("expected compact JSON, got: %q", got)
	}
}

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
	a := &App{allowed: map[string]bool{"user123": true}}
	if !a.isAllowed("user123") {
		t.Error("user123 should be allowed")
	}
}

func TestIsAllowed_SpecificUserDenied(t *testing.T) {
	a := &App{allowed: map[string]bool{"user123": true}}
	if a.isAllowed("intruder") {
		t.Error("intruder should be denied")
	}
}

// ── handleMessage ─────────────────────────────────────────────────────────────

func TestHandleMessage_EmptyText_ReturnsNil(t *testing.T) {
	a := &App{allowed: map[string]bool{}}
	data := &dtchatbot.BotCallbackDataModel{}
	data.Text.Content = "   " // whitespace only
	resp, err := a.handleMessage(context.Background(), data)
	if err != nil {
		t.Errorf("empty text: expected nil error, got %v", err)
	}
	if resp != nil {
		t.Errorf("empty text: expected nil response, got %v", resp)
	}
}

func TestHandleMessage_NotAllowed_ReturnsNil(t *testing.T) {
	// Non-empty allowed set; sender not in it; replyWebhook skipped (empty webhook)
	a := &App{allowed: map[string]bool{"admin": true}}
	data := &dtchatbot.BotCallbackDataModel{}
	data.Text.Content = "hello"
	data.SenderStaffId = "unknown_user"
	data.SessionWebhook = "" // empty webhook → replyWebhook is a no-op
	resp, err := a.handleMessage(context.Background(), data)
	if err != nil {
		t.Errorf("not-allowed: expected nil error, got %v", err)
	}
	if resp != nil {
		t.Errorf("not-allowed: expected nil response, got %v", resp)
	}
}

// ── replyWebhook ──────────────────────────────────────────────────────────────

func TestReplyWebhook_EmptyWebhook_NoPanic(t *testing.T) {
	a := &App{}
	// Empty webhook → returns immediately without network call
	a.replyWebhook(context.Background(), "", "test message")
}

func TestReplyWebhook_NonEmptyWebhook_NoPanic(t *testing.T) {
	// Provide a real httptest server so the SDK can POST to it
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"errcode":0}`))
	}))
	defer ts.Close()

	a := &App{}
	// The DingTalk SDK will POST to ts.URL; any error from the call is ignored
	a.replyWebhook(context.Background(), ts.URL, "hello from test")
}

// ── handleMessage – allowed user paths ───────────────────────────────────────

// newTestApp creates a minimal App suitable for testing handleMessage paths
// that require an initialized agent and chat object.
func newTestApp() *App {
	ag := agent.NewGenericAgent()
	return &App{
		allowed: map[string]bool{}, // empty = allow all
		ag:      ag,
		chat:    chatcommon.NewAgentChat(ag, "DingTalk", "dingtalk"),
	}
}

func TestHandleMessage_AllowedUser_GroupChat_BtwPrefix_NoPanic(t *testing.T) {
	a := newTestApp()
	data := &dtchatbot.BotCallbackDataModel{}
	data.Text.Content = "/btw test message"
	data.SenderStaffId = "user1"
	data.SessionWebhook = "" // empty → replyWebhook is a no-op
	data.ConversationType = "2"
	data.ConversationId = "group123"
	resp, err := a.handleMessage(context.Background(), data)
	if err != nil {
		t.Errorf("/btw path: unexpected error: %v", err)
	}
	if resp != nil {
		t.Errorf("/btw path: expected nil response, got %v", resp)
	}
}

func TestHandleMessage_AllowedUser_SlashStatus_NoPanic(t *testing.T) {
	a := newTestApp()
	data := &dtchatbot.BotCallbackDataModel{}
	data.Text.Content = "/status"
	data.SenderStaffId = "user2"
	data.SessionWebhook = ""
	resp, err := a.handleMessage(context.Background(), data)
	if err != nil {
		t.Errorf("/status path: unexpected error: %v", err)
	}
	if resp != nil {
		t.Errorf("/status path: expected nil response, got %v", resp)
	}
}

// ── New ───────────────────────────────────────────────────────────────────────

func TestNew_FieldsStored(t *testing.T) {
	a := New("client_id", "client_secret", nil, 0)
	if a.clientID != "client_id" {
		t.Errorf("clientID: got %q, want client_id", a.clientID)
	}
	if a.clientSecret != "client_secret" {
		t.Errorf("clientSecret: got %q, want client_secret", a.clientSecret)
	}
	if a.ag == nil {
		t.Error("ag must not be nil")
	}
	if a.chat == nil {
		t.Error("chat must not be nil")
	}
}

func TestNew_AllowedUsers_TrimmedAndStored(t *testing.T) {
	a := New("id", "secret", []string{"staff1", " staff2 ", ""}, 0)
	if !a.allowed["staff1"] {
		t.Error("staff1 should be in allowed set")
	}
	if !a.allowed["staff2"] {
		t.Error("staff2 (trimmed) should be in allowed set")
	}
	if a.allowed[""] {
		t.Error("empty string should not be in allowed set")
	}
}

func TestNew_EmptyAllowed_AllowsEveryone(t *testing.T) {
	a := New("id", "secret", nil, 0)
	if !a.isAllowed("anyone") {
		t.Error("empty allowed list should allow anyone")
	}
}

// ── StartFromMykeys ───────────────────────────────────────────────────────────

func TestStartFromMykeys_MissingCredentials_ReturnsError(t *testing.T) {
	// In test environments without dingtalk credentials in mykey.json,
	// StartFromMykeys returns an error before attempting to block on Start().
	err := StartFromMykeys(0)
	if err == nil {
		t.Skip("dingtalk credentials found in mykey.json; skipping to avoid blocking")
	}
	if !strings.Contains(err.Error(), "dingtalk_client_id") {
		t.Errorf("unexpected error: %v", err)
	}
}

// ── getAccessToken – cached path ──────────────────────────────────────────────

func TestGetAccessToken_CachedToken_ReturnsCached(t *testing.T) {
	a := &App{
		accessToken: "cached-dt-token",
		tokenExpiry: time.Now().Add(1 * time.Hour),
	}
	token, err := a.getAccessToken(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if token != "cached-dt-token" {
		t.Errorf("got %q, want cached-dt-token", token)
	}
}

// ── handleMessage – additional paths ─────────────────────────────────────────

func TestHandleMessage_SenderIdFallback_NotAllowed_ReturnsNil(t *testing.T) {
	// SenderStaffId is empty → falls back to SenderId.
	// SenderId is not in allowed set → unauthorized path.
	a := &App{allowed: map[string]bool{"admin": true}}
	data := &dtchatbot.BotCallbackDataModel{}
	data.Text.Content = "hello"
	data.SenderStaffId = ""           // empty → falls back to SenderId
	data.SenderId = "unknown_user_id" // not in allowed set
	data.SessionWebhook = ""          // no network call
	resp, err := a.handleMessage(context.Background(), data)
	if err != nil {
		t.Errorf("fallback senderId path: unexpected error: %v", err)
	}
	if resp != nil {
		t.Errorf("fallback senderId path: expected nil response, got %v", resp)
	}
}

func TestHandleMessage_AllowedUser_RegularText_ReturnsNil(t *testing.T) {
	// Regular text (no slash, no /btw) → starts goroutine for agent task, returns nil.
	// replyWebhook is a no-op (empty webhook). Goroutine blocks on PutTask (no ag.Run).
	a := newTestApp()
	data := &dtchatbot.BotCallbackDataModel{}
	data.Text.Content = "please do something for me"
	data.SenderStaffId = "user_regular"
	data.SessionWebhook = ""
	resp, err := a.handleMessage(context.Background(), data)
	if err != nil {
		t.Errorf("regular text: unexpected error: %v", err)
	}
	if resp != nil {
		t.Errorf("regular text: expected nil response, got %v", resp)
	}
}

// ── mockTransportDT ───────────────────────────────────────────────────────────

type mockTransportDT struct {
	response *http.Response
	err      error
}

func (m *mockTransportDT) RoundTrip(_ *http.Request) (*http.Response, error) {
	return m.response, m.err
}

// ── getAccessToken: HTTP paths ─────────────────────────────────────────────────

func TestGetAccessToken_HTTPError_ReturnsError(t *testing.T) {
	a := &App{clientID: "id", clientSecret: "secret"}
	orig := http.DefaultClient.Transport
	defer func() { http.DefaultClient.Transport = orig }()
	http.DefaultClient.Transport = &mockTransportDT{err: fmt.Errorf("connection refused")}
	_, err := a.getAccessToken(context.Background())
	if err == nil {
		t.Error("expected error when HTTP transport fails, got nil")
	}
}

func TestGetAccessToken_HTTPSuccess_SetsToken(t *testing.T) {
	a := &App{clientID: "id", clientSecret: "secret"}
	orig := http.DefaultClient.Transport
	defer func() { http.DefaultClient.Transport = orig }()
	body := `{"accessToken":"fake-token-dt","expireIn":7200}`
	http.DefaultClient.Transport = &mockTransportDT{
		response: &http.Response{
			StatusCode: 200,
			Body:       io.NopCloser(strings.NewReader(body)),
			Header:     make(http.Header),
		},
	}
	token, err := a.getAccessToken(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if token != "fake-token-dt" {
		t.Errorf("expected fake-token-dt, got %q", token)
	}
	if a.accessToken != "fake-token-dt" {
		t.Error("a.accessToken should be cached")
	}
}
