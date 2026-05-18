package discord

import (
	"testing"

	dg "github.com/bwmarrin/discordgo"
	"github.com/go-GenericAgent/go-GenericAgent/internal/agent"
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
	a := &App{allowed: map[string]bool{"user42": true}}
	if !a.isAllowed("user42") {
		t.Error("user42 should be allowed")
	}
}

func TestIsAllowed_SpecificUserDenied(t *testing.T) {
	a := &App{allowed: map[string]bool{"user42": true}}
	if a.isAllowed("other") {
		t.Error("other should be denied")
	}
}

// ── chatID ────────────────────────────────────────────────────────────────────

func TestChatID_DM(t *testing.T) {
	m := &dg.MessageCreate{
		Message: &dg.Message{
			GuildID: "",
			Author:  &dg.User{ID: "u123"},
		},
	}
	got := chatID(m)
	if got != "dm:u123" {
		t.Errorf("got %q, want dm:u123", got)
	}
}

func TestChatID_GuildChannel(t *testing.T) {
	m := &dg.MessageCreate{
		Message: &dg.Message{
			GuildID:   "g1",
			ChannelID: "ch99",
			Author:    &dg.User{ID: "u1"},
		},
	}
	got := chatID(m)
	if got != "ch:ch99" {
		t.Errorf("got %q, want ch:ch99", got)
	}
}

// ── handleMessage – early exit paths ─────────────────────────────────────────

func TestHandleMessage_NotAllowed_NoPanic(t *testing.T) {
	a := &App{
		allowed: map[string]bool{"allowed_user": true},
		agents:  make(map[string]*agent.GenericAgent),
	}
	m := &dg.MessageCreate{
		Message: &dg.Message{
			Author:  &dg.User{ID: "blocked_user"},
			Content: "hello",
		},
	}
	// Should return early without panic (isAllowed blocks this user)
	a.handleMessage(nil, m)
}

func TestHandleMessage_EmptyContent_NoPanic(t *testing.T) {
	a := &App{
		allowed: map[string]bool{}, // empty → allow all
		agents:  make(map[string]*agent.GenericAgent),
	}
	m := &dg.MessageCreate{
		Message: &dg.Message{
			Author:  &dg.User{ID: "user1"},
			Content: "   ", // whitespace-only
		},
	}
	// Should return early (empty content) without creating an agent
	a.handleMessage(nil, m)
}

// ── getAgent ──────────────────────────────────────────────────────────────────

func TestGetAgent_CreatesNewAgent(t *testing.T) {
	a := &App{
		allowed: map[string]bool{},
		agents:  make(map[string]*agent.GenericAgent),
	}
	ag := a.getAgent("room1")
	if ag == nil {
		t.Error("getAgent should return a non-nil agent")
	}
}

func TestGetAgent_ReturnsCachedAgent(t *testing.T) {
	a := &App{
		allowed: map[string]bool{},
		agents:  make(map[string]*agent.GenericAgent),
	}
	ag1 := a.getAgent("roomA")
	ag2 := a.getAgent("roomA")
	if ag1 != ag2 {
		t.Error("getAgent should return the same agent for the same room")
	}
}

func TestGetAgent_EvictsOldestWhenFull(t *testing.T) {
	a := &App{
		allowed: map[string]bool{},
		agents:  make(map[string]*agent.GenericAgent),
	}
	// Fill cache to agentCacheCap
	for i := 0; i < agentCacheCap; i++ {
		a.getAgent(string(rune('a' + i)))
	}
	if len(a.agents) != agentCacheCap {
		t.Errorf("agent cache should be at cap %d, got %d", agentCacheCap, len(a.agents))
	}
	// Adding one more should evict one entry
	a.getAgent("overflow_room")
	if len(a.agents) != agentCacheCap {
		t.Errorf("agent cache after eviction should be at cap %d, got %d", agentCacheCap, len(a.agents))
	}
}

// ── New ───────────────────────────────────────────────────────────────────────

func TestNew_FakeToken_CreatesApp(t *testing.T) {
	// dg.New() is a pure struct initializer — no network calls.
	app, err := New("fake_test_token", nil, 0)
	if err != nil {
		t.Fatalf("New() should not fail with a fake token: %v", err)
	}
	if app == nil {
		t.Fatal("New() returned nil App")
	}
	if app.session == nil {
		t.Error("App.session must not be nil")
	}
}

func TestNew_AllowedUsers_TrimmedAndStored(t *testing.T) {
	app, err := New("tok", []string{"user1", " user2 ", ""}, 0)
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}
	if !app.allowed["user1"] {
		t.Error("user1 should be in allowed set")
	}
	if !app.allowed["user2"] {
		t.Error("user2 (trimmed) should be in allowed set")
	}
	if app.allowed[""] {
		t.Error("empty string should not be in allowed set")
	}
}

// ── StartFromMykeys ───────────────────────────────────────────────────────────

func TestStartFromMykeys_MissingToken_ReturnsError(t *testing.T) {
	err := StartFromMykeys(0)
	if err == nil {
		t.Skip("discord_bot_token found in mykey.json; skipping to avoid blocking")
	}
	// Any non-nil error is acceptable.
}
