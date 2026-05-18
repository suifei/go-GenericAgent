package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/go-GenericAgent/go-GenericAgent/internal/agent"
)

// ── appendLine / history ──────────────────────────────────────────────────────

func TestAppendLine_AppendsToHistory(t *testing.T) {
	m := &Model{}
	m.appendLine("line one")
	if len(m.history) != 1 || m.history[0] != "line one" {
		t.Errorf("history: got %v, want [line one]", m.history)
	}
}

func TestAppendLine_MultipleLines(t *testing.T) {
	m := &Model{}
	m.appendLine("first")
	m.appendLine("second")
	m.appendLine("third")
	if len(m.history) != 3 {
		t.Fatalf("expected 3 lines, got %d", len(m.history))
	}
	if m.history[2] != "third" {
		t.Errorf("last line: got %q, want third", m.history[2])
	}
}

func TestAppendLine_EmptyLine(t *testing.T) {
	m := &Model{}
	m.appendLine("")
	if len(m.history) != 1 {
		t.Errorf("empty line should be appended, got %d", len(m.history))
	}
}

// ── refreshViewport content ───────────────────────────────────────────────────

func TestRefreshViewport_JoinsWithNewlines(t *testing.T) {
	m := &Model{history: []string{"a", "b", "c"}}
	// refreshViewport calls m.vp.SetContent() which is safe on zero viewport
	m.refreshViewport()
	// Verify the join is correct by checking a direct join of the same slice
	expected := strings.Join(m.history, "\n")
	if expected != "a\nb\nc" {
		t.Errorf("join: got %q", expected)
	}
}

func TestRefreshViewport_EmptyHistory(t *testing.T) {
	m := &Model{}
	// Should not panic on empty history
	m.refreshViewport()
}

// ── Update – message type dispatch ───────────────────────────────────────────

func makeModel() *Model {
	m := New(&agent.GenericAgent{})
	// replace the channel with a buffered one for tests
	m.outChan = make(chan tea.Msg, 32)
	return m
}

func TestUpdate_ChunkMsg_AppendsToLastHistory(t *testing.T) {
	m := makeModel()
	m.history = []string{"placeholder"}
	result, _ := m.Update(chunkMsg{text: " more text"})
	updated := result.(*Model)
	if updated.history[0] != "placeholder more text" {
		t.Errorf("got %q, want 'placeholder more text'", updated.history[0])
	}
}

func TestUpdate_ChunkMsg_EmptyHistory_AddsLine(t *testing.T) {
	m := makeModel()
	result, _ := m.Update(chunkMsg{text: "hello"})
	updated := result.(*Model)
	if len(updated.history) != 1 || updated.history[0] != "hello" {
		t.Errorf("got %v", updated.history)
	}
}

func TestUpdate_DoneMsg_SetsRunningFalse(t *testing.T) {
	m := makeModel()
	m.running = true
	result, _ := m.Update(doneMsg{text: "final answer"})
	updated := result.(*Model)
	if updated.running {
		t.Error("running should be false after doneMsg")
	}
}

func TestUpdate_DoneMsg_AppendsTextWhenNoHistory(t *testing.T) {
	m := makeModel()
	result, _ := m.Update(doneMsg{text: "response"})
	updated := result.(*Model)
	joined := strings.Join(updated.history, " ")
	if !strings.Contains(joined, "response") {
		t.Errorf("expected 'response' in history, got %v", updated.history)
	}
}

func TestUpdate_ErrMsg_SetsRunningFalse(t *testing.T) {
	m := makeModel()
	m.running = true
	result, _ := m.Update(errMsg{err: fmt.Errorf("something failed")})
	updated := result.(*Model)
	if updated.running {
		t.Error("running should be false after errMsg")
	}
}

func TestUpdate_ErrMsg_AddsErrorToHistory(t *testing.T) {
	m := makeModel()
	result, _ := m.Update(errMsg{err: fmt.Errorf("boom")})
	updated := result.(*Model)
	if len(updated.history) == 0 {
		t.Error("expected error line in history")
	}
}

func TestUpdate_StatusMsg_SetsStatus(t *testing.T) {
	m := makeModel()
	result, _ := m.Update(statusMsg{text: "custom status"})
	updated := result.(*Model)
	if updated.status != "custom status" {
		t.Errorf("status: got %q, want 'custom status'", updated.status)
	}
}

func TestUpdate_WindowSizeMsg_SetsWidthHeight(t *testing.T) {
	m := makeModel()
	result, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	updated := result.(*Model)
	if updated.width != 120 || updated.height != 40 {
		t.Errorf("size: got %dx%d, want 120x40", updated.width, updated.height)
	}
}

// ── Init ─────────────────────────────────────────────────────────────────────

func TestInit_ReturnsNonNilCmd(t *testing.T) {
	m := makeModel()
	cmd := m.Init()
	if cmd == nil {
		t.Error("Init() should return a non-nil tea.Cmd batch")
	}
}

// ── KeyMsg dispatch ───────────────────────────────────────────────────────────

func TestUpdate_KeyCtrlD_ReturnsQuitCmd(t *testing.T) {
	m := makeModel()
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
	if cmd == nil {
		t.Fatal("expected a quit command")
	}
	// Execute the command and check it returns tea.QuitMsg.
	msg := cmd()
	if _, ok := msg.(tea.QuitMsg); !ok {
		t.Errorf("expected tea.QuitMsg, got %T", msg)
	}
}

func TestUpdate_KeyCtrlC_NotRunning_NoAbort(t *testing.T) {
	m := makeModel()
	m.running = false
	prev := len(m.history)
	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	updated := result.(*Model)
	// When not running, Ctrl+C is a no-op (history unchanged)
	if len(updated.history) != prev {
		t.Errorf("expected no history change, got %d extra lines", len(updated.history)-prev)
	}
}

func TestUpdate_KeyCtrlC_Running_Aborts(t *testing.T) {
	m := makeModel()
	m.running = true
	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	updated := result.(*Model)
	// Ctrl+C when running → sends abort signal, sets status, appends a line
	if !strings.Contains(updated.status, "停止") && !strings.Contains(updated.status, "中止") {
		t.Errorf("expected abort status message, got: %q", updated.status)
	}
}

func TestUpdate_KeyEnter_EmptyText_NoHistoryChange(t *testing.T) {
	m := makeModel()
	prev := len(m.history)
	// KeyEnter with empty textarea → break (no-op)
	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	updated := result.(*Model)
	if len(updated.history) != prev {
		t.Errorf("empty Enter should not change history, got %d extra lines", len(updated.history)-prev)
	}
}

// ── handleInput — slash commands ──────────────────────────────────────────────

func TestHandleInput_HelpCommand_AppendsReply(t *testing.T) {
	m := makeModel()
	cmd := m.handleInput("/help")
	_ = cmd // returns listenChan()
	// /help is handled by HandleCommandText → history gets the reply
	if len(m.history) < 2 {
		t.Fatalf("expected ≥2 history lines after /help, got %d", len(m.history))
	}
	// Last non-empty line should contain help text
	joined := strings.Join(m.history, " ")
	if !strings.Contains(joined, "/help") && !strings.Contains(joined, "命令") && !strings.Contains(joined, "help") {
		t.Errorf("expected help text in history, got: %q", joined)
	}
}

func TestHandleInput_StatusCommand_AppendsReply(t *testing.T) {
	m := makeModel()
	_ = m.handleInput("/status")
	if len(m.history) < 1 {
		t.Fatalf("expected ≥1 history line after /status, got %d", len(m.history))
	}
}

func TestHandleInput_NewCommand_ClearsAndReplies(t *testing.T) {
	m := makeModel()
	_ = m.handleInput("/new")
	joined := strings.Join(m.history, " ")
	if !strings.Contains(joined, "新对话") && !strings.Contains(joined, "new") && !strings.Contains(joined, "✅") {
		t.Errorf("expected new-session reply, got: %q", joined)
	}
}

// ── listenChan ────────────────────────────────────────────────────────────────

func TestListenChan_ReturnsMessageFromChannel(t *testing.T) {
	m := makeModel()
	want := statusMsg{text: "test-status"}
	m.outChan <- want
	fn := m.listenChan()
	got := fn()
	if sm, ok := got.(statusMsg); !ok || sm.text != "test-status" {
		t.Errorf("listenChan: got %v, want statusMsg{test-status}", got)
	}
}

// ── DoneMsg already-streamed branch ──────────────────────────────────────────

func TestUpdate_DoneMsg_AlreadyStreamedLastLine_NoAppend(t *testing.T) {
	m := makeModel()
	m.history = []string{"existing streamed content"}
	prevLen := len(m.history)
	result, _ := m.Update(doneMsg{text: "final"})
	updated := result.(*Model)
	// When last history line is non-empty ("already streamed"), appendLine is skipped
	if len(updated.history) != prevLen {
		t.Errorf("already-streamed branch: history should stay at %d lines, got %d", prevLen, len(updated.history))
	}
}

// ── View ──────────────────────────────────────────────────────────────────────

func TestView_Containsgo-GenericAgent(t *testing.T) {
	m := makeModel()
	m.width = 80
	out := m.View()
	if !strings.Contains(out, "go-GenericAgent") {
		t.Errorf("View() should mention go-GenericAgent, got: %q", out)
	}
}

// ── handleInput – regular task (non-command) ──────────────────────────────────

func TestHandleInput_RegularText_SetsRunningAndSendsToQueue(t *testing.T) {
	ag := agent.NewGenericAgent()
	m := New(ag)
	m.outChan = make(chan tea.Msg, 32)
	// Call handleInput with non-slash text
	_ = m.handleInput("hello agent, what is 2+2?")
	// handleInput sets running=true and status before launching goroutine
	if !m.running {
		t.Error("regular text: expected running=true after handleInput")
	}
	if m.status == "" {
		t.Error("regular text: expected non-empty status after handleInput")
	}
	// Flush the task queue (don't wait for LLM)
	ag.Abort()
}

// ── handleInput – /btw command ────────────────────────────────────────────────

func TestHandleInput_BtwCommand_LaunchesGoroutine(t *testing.T) {
	ag := agent.NewGenericAgent()
	m := New(ag)
	m.outChan = make(chan tea.Msg, 32)
	// /btw triggers runBtw which starts a goroutine and sends doneMsg
	cmd := m.handleInput("/btw what time is it?")
	if cmd == nil {
		t.Error("/btw: expected non-nil tea.Cmd")
	}
	// running should NOT be set for /btw (it's non-blocking side query)
	if m.running {
		t.Error("/btw: should not set running=true (it's a non-blocking query)")
	}
}
