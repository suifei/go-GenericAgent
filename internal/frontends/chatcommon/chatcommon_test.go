package chatcommon_test

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-GenericAgent/go-GenericAgent/internal/agent"
	chatcommon "github.com/go-GenericAgent/go-GenericAgent/internal/frontends/chatcommon"
)

// ─── CleanReply ───────────────────────────────────────────────────────────────

func TestCleanReply_StripsTags(t *testing.T) {
	input := "Hello <thinking>internal thought</thinking> world"
	want := "Hello  world"
	got := chatcommon.CleanReply(input)
	if got != want {
		t.Errorf("CleanReply: got %q, want %q", got, want)
	}
}

func TestCleanReply_StripsSummaryTag(t *testing.T) {
	input := "OK <summary>summary text</summary> done"
	want := "OK  done"
	got := chatcommon.CleanReply(input)
	if got != want {
		t.Errorf("CleanReply summary: got %q, want %q", got, want)
	}
}

func TestCleanReply_CollapsesBlankLines(t *testing.T) {
	input := "line1\n\n\n\n\nline2"
	got := chatcommon.CleanReply(input)
	if strings.Count(got, "\n") > 2 {
		t.Errorf("CleanReply should collapse 3+ blank lines; got: %q", got)
	}
	if !strings.Contains(got, "line1") || !strings.Contains(got, "line2") {
		t.Errorf("CleanReply dropped content: %q", got)
	}
}

func TestCleanReply_EmptyReturnsEllipsis(t *testing.T) {
	got := chatcommon.CleanReply("")
	if got != "..." {
		t.Errorf("CleanReply empty: got %q, want %q", got, "...")
	}
}

func TestCleanReply_MultilineTagContent(t *testing.T) {
	input := "Before\n<tool_use>\nsome tool call\nspanning lines\n</tool_use>\nAfter"
	got := chatcommon.CleanReply(input)
	if strings.Contains(got, "tool_use") || strings.Contains(got, "some tool call") {
		t.Errorf("CleanReply failed to strip multiline tag: %q", got)
	}
	if !strings.Contains(got, "Before") || !strings.Contains(got, "After") {
		t.Errorf("CleanReply dropped surrounding content: %q", got)
	}
}

// ─── SplitText ────────────────────────────────────────────────────────────────

func TestSplitText_ShortText(t *testing.T) {
	parts := chatcommon.SplitText("hello world", 100)
	if len(parts) != 1 || parts[0] != "hello world" {
		t.Errorf("SplitText short: got %v", parts)
	}
}

func TestSplitText_ExactLimit(t *testing.T) {
	text := strings.Repeat("a", 100)
	parts := chatcommon.SplitText(text, 100)
	if len(parts) != 1 {
		t.Errorf("SplitText exact limit: got %d parts, want 1", len(parts))
	}
}

func TestSplitText_SplitsOnNewline(t *testing.T) {
	// Build a string that crosses the limit at a newline boundary
	line1 := strings.Repeat("a", 60)
	line2 := strings.Repeat("b", 60)
	text := line1 + "\n" + line2 // 121 chars total
	parts := chatcommon.SplitText(text, 100)
	if len(parts) != 2 {
		t.Fatalf("SplitText newline: got %d parts, want 2: %v", len(parts), parts)
	}
	if !strings.Contains(parts[0], line1) {
		t.Errorf("SplitText part[0] should contain line1")
	}
	if !strings.Contains(parts[1], line2) {
		t.Errorf("SplitText part[1] should contain line2")
	}
}

func TestSplitText_HardCutWhenNoNewline(t *testing.T) {
	// No newline near the limit → hard cut at limit
	text := strings.Repeat("x", 200)
	parts := chatcommon.SplitText(text, 100)
	// Each part ≤ 100 chars
	for i, p := range parts {
		if len(p) > 100 {
			t.Errorf("SplitText part[%d] length %d > limit 100", i, len(p))
		}
	}
	// Concatenated should equal original (ignoring trim)
	total := strings.Join(parts, "")
	if total != text {
		t.Errorf("SplitText hard cut lost data: got %d chars, want %d", len(total), len(text))
	}
}

func TestSplitText_EmptyReturnsEllipsis(t *testing.T) {
	parts := chatcommon.SplitText("", 100)
	if len(parts) != 1 || parts[0] != "..." {
		t.Errorf("SplitText empty: got %v", parts)
	}
}

func TestSplitText_LargeText4000Limit(t *testing.T) {
	// Mirrors Telegram use case: 4000 char limit
	paras := make([]string, 20)
	for i := range paras {
		paras[i] = strings.Repeat("line ", 50) // 250 chars each
	}
	text := strings.Join(paras, "\n") // ~5050 chars with newlines
	parts := chatcommon.SplitText(text, 4000)
	// All parts within limit
	for i, p := range parts {
		if len(p) > 4000 {
			t.Errorf("SplitText[%d] len %d > 4000", i, len(p))
		}
	}
	// Content preserved (total chars match, minus whitespace trimming)
	combined := strings.Join(parts, "")
	stripped := strings.ReplaceAll(text, "\n", "")
	stripped = strings.ReplaceAll(stripped, " ", "")
	combinedStripped := strings.ReplaceAll(combined, "\n", "")
	combinedStripped = strings.ReplaceAll(combinedStripped, " ", "")
	if len(combinedStripped) < len(stripped)-10 {
		t.Errorf("SplitText lost too much content: original ~%d, got ~%d", len(stripped), len(combinedStripped))
	}
}

// ─── ExtractFiles / StripFiles ────────────────────────────────────────────────

func TestExtractFiles_FindsRefs(t *testing.T) {
	text := "Here is output [FILE:/tmp/foo.txt] and [FILE:/tmp/bar.py] done"
	files := chatcommon.ExtractFiles(text)
	if len(files) != 2 {
		t.Errorf("ExtractFiles: got %v", files)
	}
}

func TestStripFiles_RemovesRefs(t *testing.T) {
	text := "Result: [FILE:/tmp/out.txt] complete"
	got := chatcommon.StripFiles(text)
	if strings.Contains(got, "[FILE:") {
		t.Errorf("StripFiles did not remove ref: %q", got)
	}
	if !strings.Contains(got, "Result:") {
		t.Errorf("StripFiles removed surrounding text: %q", got)
	}
}

// ─── WrapForClipboard ────────────────────────────────────────────────────────

func TestWrapForClipboard_BasicFence(t *testing.T) {
	got := chatcommon.WrapForClipboard("print('hi')", "python")
	if !strings.HasPrefix(got, "```python") {
		t.Errorf("WrapForClipboard: missing opening fence; got %q", got)
	}
	if !strings.Contains(got, "print('hi')") {
		t.Errorf("WrapForClipboard: missing content; got %q", got)
	}
	if !strings.HasSuffix(strings.TrimRight(got, "\n"), "```") {
		t.Errorf("WrapForClipboard: missing closing fence; got %q", got)
	}
}

func TestWrapForClipboard_LongerFenceWhenContentHasFences(t *testing.T) {
	// Content already contains ``` — outer fence must be longer
	inner := "```python\nprint('nested')\n```"
	got := chatcommon.WrapForClipboard(inner, "md")
	lines := strings.Split(got, "\n")
	if len(lines) < 2 {
		t.Fatalf("WrapForClipboard nested: too few lines")
	}
	outerFence := strings.TrimSuffix(lines[0], "md")
	if len(outerFence) <= 3 {
		t.Errorf("WrapForClipboard nested: outer fence should be longer than 3; got %q", outerFence)
	}
}

func TestWrapForClipboard_EmptyLanguage(t *testing.T) {
	got := chatcommon.WrapForClipboard("plain text", "")
	if !strings.HasPrefix(got, "```\n") {
		t.Errorf("WrapForClipboard empty lang: got %q", got)
	}
}

// ─── BuildDoneText ───────────────────────────────────────────────────────────

func TestBuildDoneText_CleansTags(t *testing.T) {
	raw := "Done! <thinking>internal</thinking> Here is your result."
	got := chatcommon.BuildDoneText(raw)
	if strings.Contains(got, "thinking") || strings.Contains(got, "internal") {
		t.Errorf("BuildDoneText should strip thinking tags; got %q", got)
	}
	if !strings.Contains(got, "Here is your result") {
		t.Errorf("BuildDoneText dropped content; got %q", got)
	}
}

func TestBuildDoneText_EmptyReturnsEllipsis(t *testing.T) {
	got := chatcommon.BuildDoneText("")
	if got != "..." {
		t.Errorf("BuildDoneText empty: got %q, want %q", got, "...")
	}
}

func TestBuildDoneText_PureTagsReturnsEllipsis(t *testing.T) {
	got := chatcommon.BuildDoneText("<thinking>only internal</thinking>")
	if got != "..." {
		t.Errorf("BuildDoneText pure tags: got %q, want %q", got, "...")
	}
}

func TestBuildDoneText_WithExistingFile(t *testing.T) {
	// Create a temp file so os.Stat succeeds
	dir := t.TempDir()
	tmpFile := dir + "/output.txt"
	if err := os.WriteFile(tmpFile, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	raw := "some reply [FILE:" + tmpFile + "] more text"
	got := chatcommon.BuildDoneText(raw)
	if !strings.Contains(got, "生成文件") {
		t.Errorf("expected 生成文件 in output, got %q", got)
	}
	if !strings.Contains(got, tmpFile) {
		t.Errorf("expected file path in output, got %q", got)
	}
}

func TestBuildDoneText_FilesOnlyNoBody(t *testing.T) {
	// A raw text that is only [FILE:...] tags, file exists → body is empty before file list
	dir := t.TempDir()
	tmpFile := dir + "/out.md"
	if err := os.WriteFile(tmpFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	raw := "[FILE:" + tmpFile + "]"
	got := chatcommon.BuildDoneText(raw)
	if !strings.Contains(got, "生成文件") {
		t.Errorf("expected 生成文件 in output, got %q", got)
	}
}

// ── SplitText ─────────────────────────────────────────────────────────────────

func TestSplitText_ShortText_NeverSplit(t *testing.T) {
	parts := chatcommon.SplitText("hello", 100)
	if len(parts) != 1 || parts[0] != "hello" {
		t.Errorf("expected [hello], got %v", parts)
	}
}

func TestSplitText_EmptyText_ReturnsEllipsis(t *testing.T) {
	parts := chatcommon.SplitText("", 100)
	if len(parts) != 1 || parts[0] != "..." {
		t.Errorf("expected [...], got %v", parts)
	}
}

func TestSplitText_LongText_SplitsAtNewline(t *testing.T) {
	text := strings.Repeat("a", 50) + "\n" + strings.Repeat("b", 50)
	parts := chatcommon.SplitText(text, 60)
	if len(parts) < 2 {
		t.Errorf("expected at least 2 parts for long text, got %d: %v", len(parts), parts)
	}
}

func TestBuildDoneText_NonExistentFile_NotListed(t *testing.T) {
	// [FILE:...] pointing at a non-existent path → os.Stat fails → not appended
	raw := "result text [FILE:/nonexistent/does/not/exist.txt]"
	got := chatcommon.BuildDoneText(raw)
	// Body should have "result text" but NOT the file listing
	if strings.Contains(got, "生成文件") {
		t.Errorf("BuildDoneText non-existent: should not list file, got %q", got)
	}
	if !strings.Contains(got, "result text") {
		t.Errorf("BuildDoneText non-existent: expected body text, got %q", got)
	}
}

// ─── BtwHelpText / HandleBtw ──────────────────────────────────────────────────

func TestBtwHelpText_NonEmpty(t *testing.T) {
	got := chatcommon.BtwHelpText()
	if !strings.Contains(got, "/btw") {
		t.Errorf("BtwHelpText: expected /btw in output, got %q", got)
	}
}

func TestHandleBtw_EmptyQuery_ReturnsHelp(t *testing.T) {
	ag := &agent.GenericAgent{}
	got := chatcommon.HandleBtw(ag, "/btw")
	if !strings.Contains(got, "/btw") {
		t.Errorf("HandleBtw empty: expected help text, got %q", got)
	}
}

func TestHandleBtw_HelpQuery_ReturnsHelp(t *testing.T) {
	ag := &agent.GenericAgent{}
	got := chatcommon.HandleBtw(ag, "/btw help")
	if !strings.Contains(got, "/btw") {
		t.Errorf("HandleBtw help: expected help text, got %q", got)
	}
}

// ─── NewAgentChat / StopTask ──────────────────────────────────────────────────

func TestNewAgentChat_FieldsSet(t *testing.T) {
	ag := &agent.GenericAgent{}
	c := chatcommon.NewAgentChat(ag, "MyLabel", "mysrc")
	if c.Label != "MyLabel" {
		t.Errorf("Label: got %q", c.Label)
	}
	if c.Source != "mysrc" {
		t.Errorf("Source: got %q", c.Source)
	}
	if c.Agent != ag {
		t.Error("Agent should be the same pointer")
	}
	if c.UserTasksDone == nil {
		t.Error("UserTasksDone map should be initialized")
	}
	if c.SplitLimit != 1500 {
		t.Errorf("SplitLimit: got %d, want 1500", c.SplitLimit)
	}
}

func TestStopTask_SetsFlag(t *testing.T) {
	ag := &agent.GenericAgent{}
	c := chatcommon.NewAgentChat(ag, "T", "t")
	c.StopTask("user1")
	if !c.UserTasksDone["user1"] {
		t.Error("StopTask should set UserTasksDone[user1] = true")
	}
}

// ─── HandleCommandText ───────────────────────────────────────────────────────

func newTestChat() *chatcommon.AgentChat {
	return chatcommon.NewAgentChat(&agent.GenericAgent{}, "Test", "test")
}

func TestHandleCommandText_Empty_ReturnsFalse(t *testing.T) {
	c := newTestChat()
	reply, ok := c.HandleCommandText("u1", "")
	if ok || reply != "" {
		t.Errorf("empty cmd: got (%q, %v), want (\"\", false)", reply, ok)
	}
}

func TestHandleCommandText_NonCommand_ReturnsFalse(t *testing.T) {
	c := newTestChat()
	reply, ok := c.HandleCommandText("u1", "hello there")
	if ok {
		t.Errorf("non-command: expected false, got (%q, %v)", reply, ok)
	}
}

func TestHandleCommandText_Help_ReturnsHelpText(t *testing.T) {
	c := newTestChat()
	reply, ok := c.HandleCommandText("u1", "/help")
	if !ok {
		t.Fatalf("/help: expected ok=true, got false")
	}
	if reply == "" {
		t.Error("/help: expected non-empty reply")
	}
}

func TestHandleCommandText_Stop_ReturnsMessage(t *testing.T) {
	c := newTestChat()
	reply, ok := c.HandleCommandText("u1", "/stop")
	if !ok {
		t.Fatalf("/stop: expected ok=true, got false")
	}
	if !strings.Contains(reply, "停止") {
		t.Errorf("/stop: expected 停止 in reply, got %q", reply)
	}
	// StopTask should have been called
	if !c.UserTasksDone["u1"] {
		t.Error("/stop: expected UserTasksDone[u1]=true after /stop")
	}
}

func TestHandleCommandText_Status_ReturnsStatus(t *testing.T) {
	c := newTestChat()
	reply, ok := c.HandleCommandText("u1", "/status")
	if !ok {
		t.Fatalf("/status: expected ok=true, got false")
	}
	if !strings.Contains(reply, "状态") {
		t.Errorf("/status: expected 状态 in reply, got %q", reply)
	}
}

func TestHandleCommandText_Llm_NoArgs_ListsLLMs(t *testing.T) {
	c := newTestChat()
	reply, ok := c.HandleCommandText("u1", "/llm")
	if !ok {
		t.Fatalf("/llm: expected ok=true, got false")
	}
	if !strings.Contains(reply, "LLMs:") {
		t.Errorf("/llm: expected LLMs: in reply, got %q", reply)
	}
}

func TestHandleCommandText_Llm_WithNumber_ReturnsUsageWhenNoClients(t *testing.T) {
	c := newTestChat()
	reply, ok := c.HandleCommandText("u1", "/llm 0")
	if !ok {
		t.Fatalf("/llm 0: expected ok=true, got false")
	}
	_ = reply // "用法: ..." or switch reply is acceptable
}

func TestHandleCommandText_Restore_NoFiles_ReturnsError(t *testing.T) {
	c := newTestChat()
	reply, ok := c.HandleCommandText("u1", "/restore")
	if !ok {
		t.Fatalf("/restore: expected ok=true, got false")
	}
	if !strings.Contains(reply, "没有找到") {
		t.Errorf("/restore no files: expected 没有找到 in reply, got %q", reply)
	}
}

func TestHandleCommandText_New_ClearsHistory(t *testing.T) {
	c := newTestChat()
	reply, ok := c.HandleCommandText("u1", "/new")
	if !ok {
		t.Fatalf("/new: expected ok=true, got false")
	}
	if !strings.Contains(reply, "新对话") {
		t.Errorf("/new: expected 新对话 in reply, got %q", reply)
	}
}

func TestHandleCommandText_Unknown_ReturnsFalse(t *testing.T) {
	c := newTestChat()
	reply, ok := c.HandleCommandText("u1", "/unknowncmd")
	if ok {
		t.Errorf("/unknowncmd: expected ok=false, got (%q, %v)", reply, ok)
	}
}

// ─── FormatRestore – no log files ────────────────────────────────────────────

func TestFormatRestore_NoFiles_ReturnsError(t *testing.T) {
	info, errMsg := chatcommon.FormatRestore()
	if info != nil {
		t.Errorf("FormatRestore no files: expected nil info, got %+v", info)
	}
	if !strings.Contains(errMsg, "没有找到") {
		t.Errorf("FormatRestore no files: expected 没有找到, got %q", errMsg)
	}
}

// ─── RedirectLog ─────────────────────────────────────────────────────────────

func TestRedirectLog_CreatesLogEntry(t *testing.T) {
	dir := t.TempDir()
	scriptFile := filepath.Join(dir, "frontends", "app.py")
	os.MkdirAll(filepath.Dir(scriptFile), 0o755)
	chatcommon.RedirectLog(scriptFile, "test.log", "TEST")
	logPath := filepath.Join(dir, "temp", "test.log")
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("RedirectLog: expected log file at %s, got error: %v", logPath, err)
	}
	if !strings.Contains(string(data), "[NEW]") {
		t.Errorf("RedirectLog: expected [NEW] in log, got %q", string(data))
	}
}

// ─── EnsureSingleInstance ────────────────────────────────────────────────────

func TestEnsureSingleInstance_BindsPort(t *testing.T) {
	// port 0 → OS picks a free port; should succeed
	ln := chatcommon.EnsureSingleInstance(0, "TEST")
	if ln == nil {
		t.Fatal("EnsureSingleInstance: expected non-nil listener")
	}
	defer ln.Close()
	// Verify it's a real TCP listener
	if _, ok := ln.(*net.TCPListener); !ok {
		// Accept any net.Listener type
		addr := ln.Addr()
		if addr == nil {
			t.Error("EnsureSingleInstance: listener has no address")
		}
	}
}
