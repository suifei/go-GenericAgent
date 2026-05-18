package langfuse

import (
	"strings"
	"testing"
)

// ── truncStr ──────────────────────────────────────────────────────────────────

func TestTruncStr_ShortPassthrough(t *testing.T) {
	if got := truncStr("hello", 10); got != "hello" {
		t.Errorf("got %q, want hello", got)
	}
}

func TestTruncStr_ExactLength(t *testing.T) {
	if got := truncStr("hello", 5); got != "hello" {
		t.Errorf("got %q, want hello", got)
	}
}

func TestTruncStr_TruncatesAndShowsCount(t *testing.T) {
	got := truncStr("hello world", 5)
	if !strings.HasPrefix(got, "hello") {
		t.Errorf("should start with hello, got %q", got)
	}
	if !strings.Contains(got, "truncated") {
		t.Errorf("should mention truncated, got %q", got)
	}
}

func TestTruncStr_ZeroN(t *testing.T) {
	got := truncStr("hello", 0)
	if !strings.Contains(got, "truncated") {
		t.Errorf("got %q, expected truncated notice", got)
	}
}

// ── newEvent ──────────────────────────────────────────────────────────────────

func TestNewEvent_HasRequiredFields(t *testing.T) {
	body := map[string]any{"key": "value"}
	ev := newEvent("trace-create", body)
	if ev.Type != "trace-create" {
		t.Errorf("type: got %q, want trace-create", ev.Type)
	}
	if ev.ID == "" {
		t.Error("ID should be non-empty UUID")
	}
	if ev.Timestamp == "" {
		t.Error("Timestamp should be non-empty")
	}
	if ev.Body["key"] != "value" {
		t.Errorf("body: got %v", ev.Body)
	}
}

func TestNewEvent_UniqueIDs(t *testing.T) {
	e1 := newEvent("a", nil)
	e2 := newEvent("a", nil)
	if e1.ID == e2.ID {
		t.Errorf("events should have unique IDs: %q", e1.ID)
	}
}

// ── Client.StartTask / EndTask / Flush ────────────────────────────────────────

func newTestClient() *Client {
	return New(Config{
		PublicKey: "pk-test",
		SecretKey: "sk-test",
		Host:      "http://127.0.0.1:19999", // nothing listening — sends fail silently
	})
}

func TestClientStartTask_ReturnsSpan(t *testing.T) {
	c := newTestClient()
	s := c.StartTask("my task")
	if s == nil {
		t.Fatal("StartTask returned nil")
	}
	if s.traceID == "" {
		t.Error("span.traceID should be non-empty")
	}
	if s.name != "agent.task" {
		t.Errorf("span.name: got %q", s.name)
	}
	c.Flush()
}

func TestClientEndTask_NilSpan_NoPanic(t *testing.T) {
	c := newTestClient()
	c.EndTask(nil, "output")
	c.Flush()
}

func TestClientStartTool_ReturnsSpan(t *testing.T) {
	c := newTestClient()
	s := c.StartTool("trace-1", "bash", map[string]any{"cmd": "ls"})
	if s == nil {
		t.Fatal("StartTool returned nil")
	}
	if s.traceID != "trace-1" {
		t.Errorf("traceID: got %q, want trace-1", s.traceID)
	}
	c.Flush()
}

func TestClientEndTool_NilSpan_NoPanic(t *testing.T) {
	c := newTestClient()
	c.EndTool(nil, "result")
	c.Flush()
}

func TestClientStartGeneration_ReturnsSpan(t *testing.T) {
	c := newTestClient()
	s := c.StartGeneration("trace-2", "user prompt text")
	if s == nil {
		t.Fatal("StartGeneration returned nil")
	}
	if s.typ != "generation" {
		t.Errorf("span.typ: got %q, want generation", s.typ)
	}
	c.Flush()
}

func TestClientEndGeneration_NilSpan_NoPanic(t *testing.T) {
	c := newTestClient()
	c.EndGeneration(nil, "output", 100, 200)
	c.Flush()
}

func TestClientEndGeneration_WithUsage(t *testing.T) {
	c := newTestClient()
	s := c.StartGeneration("trace-3", "prompt")
	c.EndGeneration(s, "response", 50, 75)
	c.Flush()
}
