package feishu

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
)

// ── buildCard ─────────────────────────────────────────────────────────────────

func TestBuildCard_ValidJSON(t *testing.T) {
	got := buildCard("hello feishu")
	var obj map[string]any
	if err := json.Unmarshal([]byte(got), &obj); err != nil {
		t.Fatalf("buildCard returned invalid JSON: %v\noutput: %q", err, got)
	}
}

func TestBuildCard_Schema2(t *testing.T) {
	got := buildCard("test")
	var obj map[string]any
	json.Unmarshal([]byte(got), &obj) //nolint:errcheck
	if obj["schema"] != "2.0" {
		t.Errorf("schema: got %v, want 2.0", obj["schema"])
	}
}

func TestBuildCard_ContainsText(t *testing.T) {
	got := buildCard("my card content")
	if !strings.Contains(got, "my card content") {
		t.Errorf("expected text in card JSON: %q", got)
	}
}

func TestBuildCard_BodyElements(t *testing.T) {
	got := buildCard("element text")
	var obj map[string]any
	if err := json.Unmarshal([]byte(got), &obj); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	body, ok := obj["body"].(map[string]any)
	if !ok {
		t.Fatal("body not a map")
	}
	elements, ok := body["elements"].([]any)
	if !ok || len(elements) == 0 {
		t.Fatal("expected non-empty elements array")
	}
	el, ok := elements[0].(map[string]any)
	if !ok {
		t.Fatal("element not a map")
	}
	if el["tag"] != "markdown" {
		t.Errorf("tag: got %v, want markdown", el["tag"])
	}
	if el["content"] != "element text" {
		t.Errorf("content: got %v, want element text", el["content"])
	}
}

func TestBuildCard_ConfigStreaming(t *testing.T) {
	got := buildCard("x")
	var obj map[string]any
	json.Unmarshal([]byte(got), &obj) //nolint:errcheck
	cfg, ok := obj["config"].(map[string]any)
	if !ok {
		t.Fatal("config not a map")
	}
	if cfg["streaming_mode"] != false {
		t.Errorf("streaming_mode: got %v, want false", cfg["streaming_mode"])
	}
}

// ── isAllowed ─────────────────────────────────────────────────────────────────

func TestIsAllowed_EmptyAllowList_AllowsAll(t *testing.T) {
	a := &App{allowed: map[string]bool{}}
	if !a.isAllowed("anyone") {
		t.Error("empty allow list should allow everyone")
	}
}

func TestIsAllowed_WildcardAllowsAll(t *testing.T) {
	a := &App{allowed: map[string]bool{"*": true}}
	if !a.isAllowed("stranger") {
		t.Error("wildcard should allow everyone")
	}
}

func TestIsAllowed_SpecificUserAllowed(t *testing.T) {
	a := &App{allowed: map[string]bool{"user1": true}}
	if !a.isAllowed("user1") {
		t.Error("user1 should be allowed")
	}
}

func TestIsAllowed_SpecificUserDenied(t *testing.T) {
	a := &App{allowed: map[string]bool{"user1": true}}
	if a.isAllowed("user2") {
		t.Error("user2 should be denied")
	}
}

// ── extractText ───────────────────────────────────────────────────────────────

func ptr(s string) *string { return &s }

func TestExtractText_NilMessage_ReturnsEmpty(t *testing.T) {
	got := extractText(nil)
	if got != "" {
		t.Errorf("nil message: got %q, want empty", got)
	}
}

func TestExtractText_NilContent_ReturnsEmpty(t *testing.T) {
	msg := &larkim.EventMessage{Content: nil}
	got := extractText(msg)
	if got != "" {
		t.Errorf("nil content: got %q", got)
	}
}

func TestExtractText_ValidContent_ReturnsText(t *testing.T) {
	content := `{"text": "hello from feishu"}`
	msg := &larkim.EventMessage{Content: ptr(content)}
	got := extractText(msg)
	if got != "hello from feishu" {
		t.Errorf("got %q, want %q", got, "hello from feishu")
	}
}

func TestExtractText_InvalidJSON_ReturnsEmpty(t *testing.T) {
	msg := &larkim.EventMessage{Content: ptr("not valid json")}
	got := extractText(msg)
	if got != "" {
		t.Errorf("invalid JSON: got %q", got)
	}
}

func TestExtractText_NoTextField_ReturnsEmpty(t *testing.T) {
	content := `{"other": "value"}`
	msg := &larkim.EventMessage{Content: ptr(content)}
	got := extractText(msg)
	if got != "" {
		t.Errorf("no text field: got %q", got)
	}
}

func TestExtractText_TrimsWhitespace(t *testing.T) {
	content := `{"text": "  trimmed  "}`
	msg := &larkim.EventMessage{Content: ptr(content)}
	got := extractText(msg)
	if got != "trimmed" {
		t.Errorf("got %q, want trimmed", got)
	}
}

// ── handleMessage ─────────────────────────────────────────────────────────────

func TestHandleMessage_NilEvent_ReturnsNil(t *testing.T) {
	a := &App{allowed: map[string]bool{}}
	event := &larkim.P2MessageReceiveV1{} // Event field is nil
	err := a.handleMessage(context.Background(), event)
	if err != nil {
		t.Errorf("nil event: expected nil error, got %v", err)
	}
}

func TestHandleMessage_NilMessage_ReturnsNil(t *testing.T) {
	a := &App{allowed: map[string]bool{}}
	event := &larkim.P2MessageReceiveV1{
		Event: &larkim.P2MessageReceiveV1Data{
			Sender:  nil,
			Message: nil, // nil Message → should return nil
		},
	}
	err := a.handleMessage(context.Background(), event)
	if err != nil {
		t.Errorf("nil message: expected nil error, got %v", err)
	}
}

func TestHandleMessage_NilSender_EmptyContent_ReturnsNil(t *testing.T) {
	// nil sender → senderID = ""; empty allowed list → everyone allowed
	// nil content → extractText returns "" → returns nil before any client call
	a := &App{allowed: map[string]bool{}}
	event := &larkim.P2MessageReceiveV1{
		Event: &larkim.P2MessageReceiveV1Data{
			Sender:  nil,
			Message: &larkim.EventMessage{Content: nil},
		},
	}
	err := a.handleMessage(context.Background(), event)
	if err != nil {
		t.Errorf("nil sender + empty content: expected nil error, got %v", err)
	}
}

func TestHandleMessage_AllowedUser_EmptyContent_ReturnsNil(t *testing.T) {
	// sender set, user is allowed, but content is nil → returns nil before any client call
	openID := "open_allowed_user"
	a := &App{allowed: map[string]bool{openID: true}}
	event := &larkim.P2MessageReceiveV1{
		Event: &larkim.P2MessageReceiveV1Data{
			Sender: &larkim.EventSender{
				SenderId: &larkim.UserId{
					OpenId: &openID,
				},
			},
			Message: &larkim.EventMessage{Content: nil},
		},
	}
	err := a.handleMessage(context.Background(), event)
	if err != nil {
		t.Errorf("allowed user + empty content: expected nil error, got %v", err)
	}
}

// ── New ───────────────────────────────────────────────────────────────────────

func TestNew_CreatesNonNilApp(t *testing.T) {
	a := New("fake_app_id", "fake_app_secret", nil)
	if a == nil {
		t.Fatal("New() returned nil")
	}
	if a.client == nil {
		t.Error("App.client must not be nil")
	}
	if a.ag == nil {
		t.Error("App.ag must not be nil")
	}
	if a.chat == nil {
		t.Error("App.chat must not be nil")
	}
	if a.appID != "fake_app_id" {
		t.Errorf("appID: got %q, want fake_app_id", a.appID)
	}
	if a.secret != "fake_app_secret" {
		t.Errorf("secret: got %q, want fake_app_secret", a.secret)
	}
}

func TestNew_AllowedUsersFiltered(t *testing.T) {
	a := New("id", "secret", []string{"alice", " bob ", ""})
	if !a.allowed["alice"] {
		t.Error("alice should be in allowed set")
	}
	if !a.allowed["bob"] {
		t.Error("bob (trimmed) should be in allowed set")
	}
	if a.allowed[""] {
		t.Error("empty string should not be in allowed set")
	}
}

func TestNew_EmptyAllowed_AllowsEveryone(t *testing.T) {
	a := New("id", "secret", nil)
	if !a.isAllowed("anyone") {
		t.Error("empty allowed list should allow anyone")
	}
}

// ── StartFromMykeys ───────────────────────────────────────────────────────────

func TestStartFromMykeys_MissingCredentials_ReturnsError(t *testing.T) {
	// In environments without fs_app_id / fs_app_secret in mykey.json,
	// StartFromMykeys returns an error without blocking.
	err := StartFromMykeys(0)
	if err == nil {
		t.Skip("feishu credentials found in mykey.json; skipping to avoid blocking")
	}
	if !strings.Contains(err.Error(), "fs_app_id") {
		t.Errorf("unexpected error: %v", err)
	}
}
