package telegram

import (
	"fmt"
	"testing"

	tele "gopkg.in/telebot.v3"
)

// ── allowed_ ──────────────────────────────────────────────────────────────────

func TestAllowed_EmptyAllowList(t *testing.T) {
	a := &App{allowed: map[string]bool{}}
	user := &tele.User{ID: 1, Username: "someone"}
	if !a.allowed_(user) {
		t.Error("empty allow list should allow everyone")
	}
}

func TestAllowed_Wildcard(t *testing.T) {
	a := &App{allowed: map[string]bool{"*": true}}
	user := &tele.User{ID: 99, Username: "stranger"}
	if !a.allowed_(user) {
		t.Error("wildcard should allow everyone")
	}
}

func TestAllowed_ByUsername(t *testing.T) {
	a := &App{allowed: map[string]bool{"alice": true}}
	user := &tele.User{ID: 1, Username: "alice"}
	if !a.allowed_(user) {
		t.Error("alice should be allowed by username")
	}
}

func TestAllowed_ByUserID(t *testing.T) {
	a := &App{allowed: map[string]bool{"12345": true}}
	user := &tele.User{ID: 12345, Username: "bob"}
	if !a.allowed_(user) {
		t.Error("user 12345 should be allowed by ID string")
	}
}

func TestAllowed_WrongUsernameAndID(t *testing.T) {
	a := &App{allowed: map[string]bool{"alice": true}}
	user := &tele.User{ID: 9, Username: "eve"}
	if a.allowed_(user) {
		t.Error("eve should be denied")
	}
}

func TestAllowed_UsernameNotMatchingID(t *testing.T) {
	// only alice's username is allowed, eve has different username
	a := &App{allowed: map[string]bool{"alice": true}}
	user := &tele.User{ID: 99, Username: "mallory"}
	if a.allowed_(user) {
		t.Error("mallory should be denied")
	}
}

// ── mockTeleContext ───────────────────────────────────────────────────────────
// A minimal tele.Context stub — only methods called by handleMessage are wired.

type mockTeleContext struct {
	tele.Context
	sender  *tele.User
	chat    *tele.Chat
	text    string
	caption string
	sent    []string
	sendErr error
}

func (m *mockTeleContext) Sender() *tele.User { return m.sender }
func (m *mockTeleContext) Chat() *tele.Chat   { return m.chat }
func (m *mockTeleContext) Text() string       { return m.text }
func (m *mockTeleContext) Message() *tele.Message {
	return &tele.Message{Caption: m.caption}
}
func (m *mockTeleContext) Send(what interface{}, opts ...interface{}) error {
	m.sent = append(m.sent, fmt.Sprint(what))
	return m.sendErr
}

// ── handleMessage ─────────────────────────────────────────────────────────────

func TestHandleMessage_NotAllowed_SendsDenied(t *testing.T) {
	a := &App{allowed: map[string]bool{"onlyme": true}}
	ctx := &mockTeleContext{
		sender: &tele.User{ID: 1, Username: "stranger"},
		chat:   &tele.Chat{ID: 100},
	}
	err := a.handleMessage(ctx)
	if err != nil {
		t.Fatalf("handleMessage error: %v", err)
	}
	if len(ctx.sent) == 0 {
		t.Error("handleMessage should send a denial message")
	}
}

func TestHandleMessage_Allowed_EmptyText_ReturnsNil(t *testing.T) {
	a := &App{allowed: map[string]bool{}}
	ctx := &mockTeleContext{
		sender:  &tele.User{ID: 1, Username: "anyone"},
		chat:    &tele.Chat{ID: 200},
		text:    "",
		caption: "",
	}
	err := a.handleMessage(ctx)
	if err != nil {
		t.Fatalf("handleMessage with empty text should return nil, got: %v", err)
	}
}

// ── StartFromMykeys ───────────────────────────────────────────────────────────

func TestStartFromMykeys_MissingToken_ReturnsError(t *testing.T) {
	// In environments without tg_token in mykey.json, StartFromMykeys returns
	// an error immediately without blocking.
	err := StartFromMykeys(0)
	if err == nil {
		// Real credentials found — Start() would block on bot.Start().
		t.Skip("tg_token found in mykey.json; skipping to avoid blocking")
	}
	// Any non-nil error is acceptable.
}
