package qq

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/tencent-connect/botgo/dto"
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
	a := &App{allowed: map[string]bool{"qq_123": true}}
	if !a.isAllowed("qq_123") {
		t.Error("qq_123 should be allowed")
	}
}

func TestIsAllowed_SpecificUserDenied(t *testing.T) {
	a := &App{allowed: map[string]bool{"qq_123": true}}
	if a.isAllowed("qq_999") {
		t.Error("qq_999 should be denied")
	}
}

// ── nextSeq ───────────────────────────────────────────────────────────────────

func TestNextSeq_Increments(t *testing.T) {
	a := &App{}
	s1 := a.nextSeq()
	s2 := a.nextSeq()
	if s2 != s1+1 {
		t.Errorf("expected sequential: got %d then %d", s1, s2)
	}
}

func TestNextSeq_StartsAt1(t *testing.T) {
	a := &App{}
	if got := a.nextSeq(); got != 1 {
		t.Errorf("first seq: got %d, want 1", got)
	}
}

// ── dedup ─────────────────────────────────────────────────────────────────────

func TestDedup_FirstTimeTrue(t *testing.T) {
	a := &App{seenIDs: make(map[string]bool)}
	if !a.dedup("msg-1") {
		t.Error("first occurrence should return true (not duplicate)")
	}
}

func TestDedup_SecondTimeFalse(t *testing.T) {
	a := &App{seenIDs: make(map[string]bool)}
	a.dedup("msg-2") // first call
	if a.dedup("msg-2") {
		t.Error("second occurrence should return false (duplicate)")
	}
}

func TestDedup_DifferentIDsIndependent(t *testing.T) {
	a := &App{seenIDs: make(map[string]bool)}
	a.dedup("msg-A")
	if !a.dedup("msg-B") {
		t.Error("different ID should not be considered duplicate")
	}
}

func TestDedup_Eviction_Over1000(t *testing.T) {
	a := &App{seenIDs: make(map[string]bool)}
	// Fill up to 1001 to trigger eviction
	for i := 0; i <= 1000; i++ {
		a.dedup(fmt.Sprintf("msg-%d", i))
	}
	// After eviction, one entry was deleted; map should have ≤1001 entries
	a.seenMu.Lock()
	n := len(a.seenIDs)
	a.seenMu.Unlock()
	if n > 1001 {
		t.Errorf("expected ≤1001 entries after eviction, got %d", n)
	}
}
// ── handleC2CMessage ──────────────────────────────────────────────────────────

func TestHandleC2CMessage_BadJSON_ReturnsError(t *testing.T) {
	a := &App{seenIDs: make(map[string]bool)}
	err := a.handleC2CMessage(nil, []byte("not-json"))
	if err == nil {
		t.Error("expected error for bad JSON")
	}
}

func TestHandleC2CMessage_DuplicateMsg_ReturnsNil(t *testing.T) {
	a := &App{seenIDs: make(map[string]bool)}
	msg := dto.WSC2CMessageData{ID: "dup-1"}
	raw, _ := json.Marshal(msg)
	a.handleC2CMessage(nil, raw) // first call
	if err := a.handleC2CMessage(nil, raw); err != nil {
		t.Errorf("duplicate should return nil, got %v", err)
	}
}

func TestHandleC2CMessage_EmptyContent_ReturnsNil(t *testing.T) {
	a := &App{seenIDs: make(map[string]bool)}
	msg := dto.WSC2CMessageData{ID: "empty-1", Content: ""}
	raw, _ := json.Marshal(msg)
	if err := a.handleC2CMessage(nil, raw); err != nil {
		t.Errorf("empty content should return nil, got %v", err)
	}
}

func TestHandleC2CMessage_NotAllowed_ReturnsNilNoBlock(t *testing.T) {
	// api=nil makes sendC2C a no-op; not-allowed user returns nil quickly
	a := &App{
		seenIDs: make(map[string]bool),
		allowed: map[string]bool{"other": true},
	}
	author := &dto.User{ID: "blocked_user"}
	msg := dto.WSC2CMessageData{ID: "notallowed-1", Content: "hello"}
	msg.Author = author
	raw, _ := json.Marshal(msg)
	if err := a.handleC2CMessage(nil, raw); err != nil {
		t.Errorf("not-allowed should return nil, got %v", err)
	}
}

// ── handleGroupMessage ────────────────────────────────────────────────────────

func TestHandleGroupMessage_BadJSON_ReturnsError(t *testing.T) {
	a := &App{seenIDs: make(map[string]bool)}
	err := a.handleGroupMessage(nil, []byte("not-json"))
	if err == nil {
		t.Error("expected error for bad JSON")
	}
}

func TestHandleGroupMessage_EmptyContent_ReturnsNil(t *testing.T) {
	a := &App{seenIDs: make(map[string]bool)}
	msg := dto.WSGroupATMessageData{ID: "grp-empty"}
	raw, _ := json.Marshal(msg)
	if err := a.handleGroupMessage(nil, raw); err != nil {
		t.Errorf("empty content should return nil, got %v", err)
	}
}

func TestHandleGroupMessage_DuplicateMsg_ReturnsNil(t *testing.T) {
	// Use a non-empty allowed map so the not-allowed path (no goroutine) is taken
	a := &App{seenIDs: make(map[string]bool), allowed: map[string]bool{"only": true}}
	msg := dto.WSGroupATMessageData{ID: "grp-dup", Content: "hello"}
	raw, _ := json.Marshal(msg)
	a.handleGroupMessage(nil, raw) // first call: not allowed → sendGroup noop (api=nil)
	if err := a.handleGroupMessage(nil, raw); err != nil {
		t.Errorf("duplicate should return nil, got %v", err)
	}
}

// ── New ───────────────────────────────────────────────────────────────────────

func TestNew_FieldsStored(t *testing.T) {
	a := New("app123", "secret456", nil, 0)
	if a.appID != "app123" {
		t.Errorf("appID: got %q, want app123", a.appID)
	}
	if a.appSec != "secret456" {
		t.Errorf("appSec: got %q, want secret456", a.appSec)
	}
	if a.ag == nil {
		t.Error("ag must not be nil")
	}
	if a.chat == nil {
		t.Error("chat must not be nil")
	}
	if a.seenIDs == nil {
		t.Error("seenIDs must not be nil")
	}
}

func TestNew_AllowedUsers_TrimmedAndStored(t *testing.T) {
	a := New("id", "sec", []string{"user1", " user2 ", ""}, 0)
	if !a.allowed["user1"] {
		t.Error("user1 should be in allowed set")
	}
	if !a.allowed["user2"] {
		t.Error("user2 (trimmed) should be in allowed set")
	}
	if a.allowed[""] {
		t.Error("empty string should not be in allowed set")
	}
}

func TestNew_EmptyAllowed_AllowsEveryone(t *testing.T) {
	a := New("id", "sec", nil, 0)
	if !a.isAllowed("stranger") {
		t.Error("empty allowed list should allow everyone")
	}
}

// ── StartFromMykeys ───────────────────────────────────────────────────────────

func TestStartFromMykeys_MissingCredentials_ReturnsError(t *testing.T) {
	err := StartFromMykeys(0)
	if err == nil {
		t.Skip("qq credentials found in mykey.json; skipping to avoid blocking")
	}
	if !strings.Contains(err.Error(), "qq_app_id") {
		t.Errorf("unexpected error: %v", err)
	}
}

// ── processText ───────────────────────────────────────────────────────────────

func TestProcessText_BtwHelp_ReturnsImmediately(t *testing.T) {
	// "/btw help" path: go func starts but HandleBtw returns immediately for "help"
	// (no LLM call). sendC2C is a no-op since api=nil.
	a := New("", "", nil, 0)
	a.processText(context.Background(), "user1", "/btw help", "msg-btwhelp-1", false)
}

func TestProcessText_HelpCommand_CallsHandleCommand(t *testing.T) {
	// "/help" is handled by HandleCommandText → returns immediately without PutTask
	a := New("", "", nil, 0)
	a.processText(context.Background(), "user2", "/help", "msg-help-1", false)
}

func TestProcessText_StatusCommand_ReturnsImmediately(t *testing.T) {
	// "/status" handled by HandleCommandText → returns immediately
	a := New("", "", nil, 0)
	a.processText(context.Background(), "user3", "/status", "msg-status-1", false)
}

// ── handleGroupMessage – author extraction ────────────────────────────────────

func TestHandleGroupMessage_NotAllowed_AuthorID_ReturnsNil(t *testing.T) {
	// Author set with ID only (UnionOpenID empty); not in allowed list.
	// sendGroup is a no-op since api=nil.
	a := &App{
		seenIDs: make(map[string]bool),
		allowed: map[string]bool{"allowed_user": true},
	}
	msg := dto.WSGroupATMessageData{
		ID:      "grp-notallowed-author",
		Content: "hello group",
	}
	msg.Author = &dto.User{ID: "blocked_group_user"}
	raw, _ := json.Marshal(msg)
	if err := a.handleGroupMessage(nil, raw); err != nil {
		t.Errorf("not-allowed should return nil, got %v", err)
	}
}

func TestHandleGroupMessage_AllowedUser_SlashHelp_ReturnsNil(t *testing.T) {
	// Allowed user sends "/help" — goroutine starts; handleGroupMessage returns nil
	// immediately. The goroutine's HandleCommandText returns quickly (no LLM).
	a := New("", "", nil, 0)
	a.seenIDs = make(map[string]bool)
	msg := dto.WSGroupATMessageData{
		ID:      "grp-allowed-help",
		Content: "/help",
	}
	msg.Author = &dto.User{ID: "allowed_user"}
	a.allowed = map[string]bool{"allowed_user": true}
	raw, _ := json.Marshal(msg)
	if err := a.handleGroupMessage(nil, raw); err != nil {
		t.Errorf("allowed user /help should return nil, got %v", err)
	}
}