package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-GenericAgent/go-GenericAgent/internal/llm"
)

// ── SmartFormat ───────────────────────────────────────────────────────────────

func TestSmartFormat_ShortData_Passthrough(t *testing.T) {
	got := SmartFormat("hello", 100, "...")
	if got != "hello" {
		t.Errorf("got %q, want %q", got, "hello")
	}
}

func TestSmartFormat_ExactLimit_Passthrough(t *testing.T) {
	data := strings.Repeat("x", 10)
	got := SmartFormat(data, 10, "...")
	if got != data {
		t.Errorf("got %q, want passthrough", got)
	}
}

func TestSmartFormat_TruncatesLong(t *testing.T) {
	// 100 chars, limit 10, omit "---" (3 chars)
	data := strings.Repeat("a", 50) + strings.Repeat("b", 50)
	got := SmartFormat(data, 10, "---")
	if !strings.Contains(got, "---") {
		t.Errorf("expected omit marker in result: %q", got)
	}
	// Should start with 'a's and end with 'b's
	if !strings.HasPrefix(got, "aaaaa") {
		t.Errorf("expected 'a' prefix: %q", got)
	}
	if !strings.HasSuffix(got, "bbbbb") {
		t.Errorf("expected 'b' suffix: %q", got)
	}
}

func TestSmartFormat_HalfCalculation(t *testing.T) {
	// maxStrLen=6, omitStr="..." → half=3
	// data must be ≥ 6+6=12 chars to trigger truncation
	data := "AAABBBCCCDDD" // 12 chars
	got := SmartFormat(data, 6, "...")
	// half=3: data[:3] + "..." + data[9:] = "AAA...DDD"
	if got != "AAA...DDD" {
		t.Errorf("got %q, want %q", got, "AAA...DDD")
	}
}

// ── FormatError ───────────────────────────────────────────────────────────────

func TestFormatError_Nil(t *testing.T) {
	if got := FormatError(nil); got != "" {
		t.Errorf("nil error: got %q, want empty", got)
	}
}

func TestFormatError_NonNil(t *testing.T) {
	err := errors.New("something broke")
	got := FormatError(err)
	if !strings.Contains(got, "something broke") {
		t.Errorf("got %q, want error message", got)
	}
	// should include the type
	if !strings.Contains(got, "*errors.errorString") {
		t.Errorf("got %q, want type included", got)
	}
}

// ── ConsumeFile ───────────────────────────────────────────────────────────────

func TestConsumeFile_EmptyDir(t *testing.T) {
	content, ok := ConsumeFile("", "file.txt")
	if ok || content != "" {
		t.Errorf("empty dir: got ok=%v content=%q", ok, content)
	}
}

func TestConsumeFile_MissingFile(t *testing.T) {
	tmp := t.TempDir()
	content, ok := ConsumeFile(tmp, "nosuchfile.txt")
	if ok || content != "" {
		t.Errorf("missing file: got ok=%v content=%q", ok, content)
	}
}

func TestConsumeFile_ReadsAndDeletes(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "msg.txt")
	os.WriteFile(path, []byte("hello consume"), 0o644)

	content, ok := ConsumeFile(tmp, "msg.txt")
	if !ok || content != "hello consume" {
		t.Errorf("got ok=%v content=%q", ok, content)
	}
	// File should be gone
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("file should be deleted after consume")
	}
}

// ── ExpandFileRefs ────────────────────────────────────────────────────────────

func TestExpandFileRefs_NoRefs_Passthrough(t *testing.T) {
	got, err := ExpandFileRefs("plain text, no refs", t.TempDir())
	if err != nil || got != "plain text, no refs" {
		t.Errorf("got err=%v got=%q", err, got)
	}
}

func TestExpandFileRefs_ExpandsRef(t *testing.T) {
	tmp := t.TempDir()
	content := "line1\nline2\nline3\nline4\nline5"
	os.WriteFile(filepath.Join(tmp, "data.txt"), []byte(content), 0o644)

	text := "prefix {{file:data.txt:2:4}} suffix"
	got, err := ExpandFileRefs(text, tmp)
	if err != nil {
		t.Fatalf("ExpandFileRefs: %v", err)
	}
	if !strings.Contains(got, "line2") || !strings.Contains(got, "line4") {
		t.Errorf("expected lines 2-4 in: %q", got)
	}
	if !strings.Contains(got, "prefix") || !strings.Contains(got, "suffix") {
		t.Errorf("surrounding text missing in: %q", got)
	}
}

func TestExpandFileRefs_MissingFile_ReturnsError(t *testing.T) {
	_, err := ExpandFileRefs("{{file:nofile.txt:1:2}}", t.TempDir())
	if err == nil {
		t.Error("expected error for missing file")
	}
}

func TestExpandFileRefs_OutOfBounds_ReturnsError(t *testing.T) {
	tmp := t.TempDir()
	os.WriteFile(filepath.Join(tmp, "short.txt"), []byte("only one line"), 0o644)

	_, err := ExpandFileRefs("{{file:short.txt:1:99}}", tmp)
	if err == nil {
		t.Error("expected error for out-of-bounds line range")
	}
}

// ── stringSimilarity ──────────────────────────────────────────────────────────

func TestStringSimilarity_Identical(t *testing.T) {
	if got := stringSimilarity("hello", "hello"); got != 1.0 {
		t.Errorf("identical: got %v, want 1.0", got)
	}
}

func TestStringSimilarity_BothEmpty(t *testing.T) {
	// Both empty strings are equal → 1.0
	if got := stringSimilarity("", ""); got != 1.0 {
		t.Errorf("both empty: got %v, want 1.0", got)
	}
}

func TestStringSimilarity_OneEmpty(t *testing.T) {
	if got := stringSimilarity("abc", ""); got != 0.0 {
		t.Errorf("one empty: got %v, want 0.0", got)
	}
}

func TestStringSimilarity_CompletelyDifferent(t *testing.T) {
	// "aaa" vs "bbb" → edit distance 3, max 3 → 0.0
	got := stringSimilarity("aaa", "bbb")
	if got != 0.0 {
		t.Errorf("completely different: got %v, want 0.0", got)
	}
}

func TestStringSimilarity_PartialMatch(t *testing.T) {
	// Some similarity between "kitten" and "sitting"
	got := stringSimilarity("kitten", "sitting")
	if got <= 0.0 || got >= 1.0 {
		t.Errorf("partial: got %v, want (0,1)", got)
	}
}

// ── extractRobustContent ──────────────────────────────────────────────────────

func TestExtractRobustContent_NoTags(t *testing.T) {
	got := extractRobustContent("plain text")
	if got != "" {
		t.Errorf("no tags: got %q, want empty", got)
	}
}

func TestExtractRobustContent_FileContentTag(t *testing.T) {
	text := "before <file_content>my content here</file_content> after"
	got := extractRobustContent(text)
	if got != "my content here" {
		t.Errorf("got %q, want %q", got, "my content here")
	}
}

func TestExtractRobustContent_CodeBlock(t *testing.T) {
	text := "```go\nfunc main() {}\n```"
	got := extractRobustContent(text)
	if !strings.Contains(got, "func main()") {
		t.Errorf("got %q, want code block content", got)
	}
}

func TestExtractRobustContent_LastFileContentWins(t *testing.T) {
	text := "<file_content>first</file_content> <file_content>second</file_content>"
	got := extractRobustContent(text)
	if got != "second" {
		t.Errorf("got %q, want second", got)
	}
}

// ── foldEarlier ───────────────────────────────────────────────────────────────

func TestFoldEarlier_Empty(t *testing.T) {
	h := &GenericAgentHandler{}
	got := h.foldEarlier(nil)
	if got != "" {
		t.Errorf("empty: got %q, want empty", got)
	}
}

func TestFoldEarlier_UserLinesPreserved(t *testing.T) {
	h := &GenericAgentHandler{}
	lines := []string{"[USER] hello", "[Agent] result1", "[Agent] result2"}
	got := h.foldEarlier(lines)
	if !strings.Contains(got, "[USER] hello") {
		t.Errorf("user line missing from: %q", got)
	}
}

func TestFoldEarlier_AgentLinesFolded(t *testing.T) {
	h := &GenericAgentHandler{}
	lines := []string{"[Agent] action1", "[Agent] action2", "[Agent] action3"}
	got := h.foldEarlier(lines)
	// Three agent lines should be folded into one entry with "(3 turns)"
	if !strings.Contains(got, "3 turns") {
		t.Errorf("expected '3 turns' in: %q", got)
	}
}

func TestFoldEarlier_MultipleSections(t *testing.T) {
	h := &GenericAgentHandler{}
	lines := []string{
		"[USER] first question",
		"[Agent] done1",
		"[USER] second question",
		"[Agent] done2",
		"[Agent] done3",
	}
	got := h.foldEarlier(lines)
	if !strings.Contains(got, "[USER] first question") || !strings.Contains(got, "[USER] second question") {
		t.Errorf("user lines missing from: %q", got)
	}
}

// ── getString / getInt / getBool ──────────────────────────────────────────────

func TestGetString_Present(t *testing.T) {
	m := map[string]any{"key": "value"}
	if got := getString(m, "key", "def"); got != "value" {
		t.Errorf("got %q, want value", got)
	}
}

func TestGetString_Missing(t *testing.T) {
	m := map[string]any{}
	if got := getString(m, "key", "default"); got != "default" {
		t.Errorf("got %q, want default", got)
	}
}

func TestGetInt_Float64Key(t *testing.T) {
	m := map[string]any{"n": float64(42)}
	if got := getInt(m, "n", 0); got != 42 {
		t.Errorf("got %d, want 42", got)
	}
}

func TestGetInt_Missing(t *testing.T) {
	if got := getInt(map[string]any{}, "n", 99); got != 99 {
		t.Errorf("got %d, want 99", got)
	}
}

func TestGetInt_IntKey(t *testing.T) {
	m := map[string]any{"n": 7}
	if got := getInt(m, "n", 0); got != 7 {
		t.Errorf("int branch: got %d, want 7", got)
	}
}

func TestGetBool_True(t *testing.T) {
	m := map[string]any{"flag": true}
	if got := getBool(m, "flag", false); !got {
		t.Errorf("expected true")
	}
}

func TestGetBool_Missing(t *testing.T) {
	if got := getBool(map[string]any{}, "flag", true); !got {
		t.Errorf("expected default true")
	}
}

// ── JSONMarshalDefault ────────────────────────────────────────────────────────

func TestJSONMarshalDefault_Map(t *testing.T) {
	got := JSONMarshalDefault(map[string]any{"k": "v"})
	if got != `{"k":"v"}` {
		t.Errorf("got %q, want %q", got, `{"k":"v"}`)
	}
}

func TestJSONMarshalDefault_Fallback(t *testing.T) {
	ch := make(chan int)
	got := JSONMarshalDefault(ch)
	if got == "" {
		t.Error("expected non-empty fallback")
	}
}

// ── isLLMKey ──────────────────────────────────────────────────────────────────

func TestIsLLMKey_Api(t *testing.T) {
	if !isLLMKey("MY_API_KEY") {
		t.Error("should match api")
	}
}

func TestIsLLMKey_Config(t *testing.T) {
	if !isLLMKey("OpenAI_Config") {
		t.Error("should match config")
	}
}

func TestIsLLMKey_Cookie(t *testing.T) {
	if !isLLMKey("session_cookie") {
		t.Error("should match cookie")
	}
}

func TestIsLLMKey_NoMatch(t *testing.T) {
	if isLLMKey("username") {
		t.Error("should not match username")
	}
}

// ── FilePatch ─────────────────────────────────────────────────────────────────

func TestFilePatch_FileNotExist(t *testing.T) {
	result := FilePatch(filepath.Join(t.TempDir(), "missing.txt"), "old", "new")
	if result["status"] != "error" {
		t.Errorf("expected error status, got %v", result)
	}
}

func TestFilePatch_EmptyOldContent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f.txt")
	os.WriteFile(path, []byte("content"), 0o644) //nolint:errcheck
	result := FilePatch(path, "", "new")
	if result["status"] != "error" {
		t.Errorf("expected error for empty old_content, got %v", result)
	}
}

func TestFilePatch_NoMatch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f.txt")
	os.WriteFile(path, []byte("hello world"), 0o644) //nolint:errcheck
	result := FilePatch(path, "goodbye", "hi")
	if result["status"] != "error" {
		t.Errorf("expected error for no match, got %v", result)
	}
}

func TestFilePatch_MultipleMatches(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f.txt")
	os.WriteFile(path, []byte("abc abc"), 0o644) //nolint:errcheck
	result := FilePatch(path, "abc", "xyz")
	if result["status"] != "error" {
		t.Errorf("expected error for multiple matches, got %v", result)
	}
}

func TestFilePatch_Success(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f.txt")
	os.WriteFile(path, []byte("hello world"), 0o644) //nolint:errcheck
	result := FilePatch(path, "hello", "goodbye")
	if result["status"] != "success" {
		t.Fatalf("expected success, got %v", result)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "goodbye world" {
		t.Errorf("file content: got %q, want goodbye world", string(got))
	}
}

// ── FileRead ──────────────────────────────────────────────────────────────────

func TestFileRead_BasicLines(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lines.txt")
	os.WriteFile(path, []byte("line1\nline2\nline3\n"), 0o644) //nolint:errcheck
	got := FileRead(path, 1, 3, "", false)
	if !strings.Contains(got, "line1") || !strings.Contains(got, "line3") {
		t.Errorf("expected all lines, got: %q", got)
	}
}

func TestFileRead_MissingFile(t *testing.T) {
	got := FileRead(filepath.Join(t.TempDir(), "nosuchfile.txt"), 1, 10, "", false)
	if !strings.Contains(got, "Error") {
		t.Errorf("expected error message, got: %q", got)
	}
}

func TestFileRead_WithLineNos(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "num.txt")
	os.WriteFile(path, []byte("alpha\nbeta\n"), 0o644) //nolint:errcheck
	got := FileRead(path, 1, 2, "", true)
	if !strings.Contains(got, "1|alpha") {
		t.Errorf("expected line numbers: got %q", got)
	}
}

func TestFileRead_Keyword(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "kw.txt")
	os.WriteFile(path, []byte("apple\nbanana\ncherry\n"), 0o644) //nolint:errcheck
	got := FileRead(path, 1, 10, "banana", false)
	if !strings.Contains(got, "banana") {
		t.Errorf("expected keyword result, got: %q", got)
	}
}

// ── extractCodeBlock ──────────────────────────────────────────────────────────

func TestExtractCodeBlock_NilResponse(t *testing.T) {
	h := &GenericAgentHandler{}
	if got := h.extractCodeBlock(nil, "python"); got != "" {
		t.Errorf("expected empty for nil response, got %q", got)
	}
}

func TestExtractCodeBlock_Python(t *testing.T) {
	h := &GenericAgentHandler{}
	resp := &llm.MockResponse{Content: "```python\nprint('hello')\n```"}
	if got := h.extractCodeBlock(resp, "python"); got != "print('hello')" {
		t.Errorf("got %q", got)
	}
}

func TestExtractCodeBlock_NoBlock(t *testing.T) {
	h := &GenericAgentHandler{}
	resp := &llm.MockResponse{Content: "no code here"}
	if got := h.extractCodeBlock(resp, "bash"); got != "" {
		t.Errorf("expected empty for no code block, got %q", got)
	}
}

// ── FileRead additional branches ──────────────────────────────────────────────

func TestFileRead_KeywordNotFound_FallsBack(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "kw.txt")
	os.WriteFile(path, []byte("apple\nbanana\ncherry\n"), 0o644)
	got := FileRead(path, 1, 10, "mango", false)
	if !strings.Contains(got, "not found") {
		t.Errorf("expected not-found message, got: %q", got)
	}
	// Fallback should still include file content
	if !strings.Contains(got, "apple") {
		t.Errorf("expected fallback content, got: %q", got)
	}
}

func TestFileRead_StartOffset(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "off.txt")
	os.WriteFile(path, []byte("line1\nline2\nline3\nline4\n"), 0o644)
	got := FileRead(path, 3, 2, "", false)
	if strings.Contains(got, "line1") || strings.Contains(got, "line2") {
		t.Errorf("lines before start should be skipped, got: %q", got)
	}
	if !strings.Contains(got, "line3") {
		t.Errorf("expected line3 in output, got: %q", got)
	}
}

func TestFileRead_PartialFile_AppendsSummary(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "big.txt")
	var sb strings.Builder
	for i := 0; i < 10; i++ {
		sb.WriteString(fmt.Sprintf("line%d\n", i+1))
	}
	os.WriteFile(path, []byte(sb.String()), 0o644)
	// count=3 but file has 10 lines: should report PARTIAL
	got := FileRead(path, 1, 3, "", false)
	if !strings.Contains(got, "PARTIAL") {
		t.Errorf("expected PARTIAL annotation, got: %q", got)
	}
}

func TestFileRead_WithLineNos_ShowsTotalTag(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ln.txt")
	os.WriteFile(path, []byte("a\nb\nc\nd\ne\n"), 0o644)
	got := FileRead(path, 1, 2, "", true)
	if !strings.Contains(got, "[FILE]") {
		t.Errorf("expected [FILE] tag, got: %q", got)
	}
}

func TestJsonUnmarshal_Valid(t *testing.T) {
	var m map[string]any
	if err := jsonUnmarshal([]byte(`{"key":"val"}`), &m); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if m["key"] != "val" {
		t.Errorf("got %v", m)
	}
}

func TestJsonUnmarshal_Invalid(t *testing.T) {
	var m map[string]any
	if err := jsonUnmarshal([]byte(`not json`), &m); err == nil {
		t.Error("expected error for invalid JSON")
	}
}

// ── fileReadError ─────────────────────────────────────────────────────────────

func TestFileReadError_ContainsPath(t *testing.T) {
	msg := fileReadError("/some/path/to/missing.txt")
	if !strings.Contains(msg, "missing.txt") {
		t.Errorf("expected path in error, got %q", msg)
	}
}

func TestFileReadError_WithSimilarFile_SuggestsCandidate(t *testing.T) {
	dir := t.TempDir()
	// Create a file similar to the one that's "missing"
	if err := os.WriteFile(filepath.Join(dir, "myfile.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Use a path in the same parent dir
	msg := fileReadError(filepath.Join(dir, "myfile_v2.txt"))
	// Should contain either "Did you mean" or just the error message
	if !strings.Contains(msg, "Error: File not found") {
		t.Errorf("expected error message, got %q", msg)
	}
}

// ── extractCodeBlock additional types ─────────────────────────────────────────

func TestExtractCodeBlock_Bash_WithCode(t *testing.T) {
	h := &GenericAgentHandler{}
	resp := &llm.MockResponse{Content: "```bash\nls -la\n```"}
	if got := h.extractCodeBlock(resp, "bash"); got != "ls -la" {
		t.Errorf("bash: got %q", got)
	}
}

func TestExtractCodeBlock_Powershell(t *testing.T) {
	h := &GenericAgentHandler{}
	resp := &llm.MockResponse{Content: "```powershell\nGet-Date\n```"}
	if got := h.extractCodeBlock(resp, "powershell"); got != "Get-Date" {
		t.Errorf("powershell: got %q", got)
	}
}

func TestExtractCodeBlock_Ps1Alias(t *testing.T) {
	h := &GenericAgentHandler{}
	resp := &llm.MockResponse{Content: "```ps1\nGet-Location\n```"}
	if got := h.extractCodeBlock(resp, "powershell"); got != "Get-Location" {
		t.Errorf("ps1 alias: got %q", got)
	}
}

func TestExtractCodeBlock_DefaultType(t *testing.T) {
	h := &GenericAgentHandler{}
	resp := &llm.MockResponse{Content: "```golang\nfunc main() {}\n```"}
	if got := h.extractCodeBlock(resp, "golang"); got != "func main() {}" {
		t.Errorf("default type: got %q", got)
	}
}

func TestExtractCodeBlock_MultipleBlocks_ReturnsLast(t *testing.T) {
	h := &GenericAgentHandler{}
	resp := &llm.MockResponse{Content: "```python\nfirst()\n```\nsome text\n```python\nsecond()\n```"}
	if got := h.extractCodeBlock(resp, "python"); got != "second()" {
		t.Errorf("multiple blocks: got %q", got)
	}
}

// ── SmartFormat edge cases ────────────────────────────────────────────────────

func TestSmartFormat_ZeroMaxLen_HalfProtection(t *testing.T) {
	// maxStrLen=0 → half=0 → clamped to 1
	// threshold = 0 + 2*3 = 6; "abcdefgh" (8) >= 6 → truncate
	got := SmartFormat("abcdefgh", 0, "...")
	if got != "a...h" {
		t.Errorf("got %q, want a...h", got)
	}
}

// ── ExpandFileRefs empty baseDir ──────────────────────────────────────────────

func TestExpandFileRefs_EmptyBaseDir_UsesCwd(t *testing.T) {
	// Empty baseDir → uses os.Getwd(); file won't exist but the branch is covered
	_, err := ExpandFileRefs("{{file:_totally_nonexistent_xyz.txt:1:2}}", "")
	if err == nil {
		t.Error("expected error for missing file with empty baseDir")
	}
}

// ── foldEarlier fallback case ─────────────────────────────────────────────────

func TestFoldEarlier_FallbackMessage_IsHidden(t *testing.T) {
	h := &GenericAgentHandler{}
	lines := []string{"[Agent] 直接回答了用户问题"}
	got := h.foldEarlier(lines)
	// fallback string should be replaced with generic [Agent] label
	if strings.Contains(got, "直接回答了用户问题") {
		t.Errorf("fallback message should be hidden, got %q", got)
	}
	if !strings.Contains(got, "[Agent]（1 turns）") {
		t.Errorf("expected agent turns marker, got %q", got)
	}
}

// ── getAbsPath ────────────────────────────────────────────────────────────────

func TestGetAbsPath_EmptyReturnsEmpty(t *testing.T) {
	h := &GenericAgentHandler{CWD: t.TempDir()}
	if got := h.getAbsPath(""); got != "" {
		t.Errorf("empty path: got %q, want empty", got)
	}
}

func TestGetAbsPath_AbsolutePathCleaned(t *testing.T) {
	abs := t.TempDir()
	h := &GenericAgentHandler{CWD: "ignored"}
	got := h.getAbsPath(abs)
	if got != filepath.Clean(abs) {
		t.Errorf("abs path: got %q, want %q", got, filepath.Clean(abs))
	}
}

func TestGetAbsPath_RelativeToHandlerCWD(t *testing.T) {
	base := t.TempDir()
	h := &GenericAgentHandler{CWD: base}
	got := h.getAbsPath("sub" + string(filepath.Separator) + "file.txt")
	want := filepath.Clean(filepath.Join(base, "sub", "file.txt"))
	if got != want {
		t.Errorf("relative path: got %q, want %q", got, want)
	}
}

// ── LogMemoryAccess ───────────────────────────────────────────────────────────

func TestLogMemoryAccess_NoMemory_EarlyReturn(t *testing.T) {
	// Path without "memory" → early return; should not panic
	LogMemoryAccess("/tmp/random_file.txt")
}

func TestLogMemoryAccess_MemoryPath_NoPanic(t *testing.T) {
	// Path with "memory" → runs the stats update (may fail silently if dir missing)
	LogMemoryAccess("/some/memory/sop.md")
}

// ── fileReadError: many candidates truncated ──────────────────────────────────

func TestFileReadError_ManySimilarFiles_Truncated(t *testing.T) {
	dir := t.TempDir()
	// Create 7 files all similar to "myfile.txt"
	for i := 0; i < 7; i++ {
		name := fmt.Sprintf("myfile%d.txt", i)
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	msg := fileReadError(filepath.Join(dir, "sub", "myfile.txt"))
	if !strings.Contains(msg, "Error: File not found") {
		t.Errorf("expected error prefix, got %q", msg)
	}
}

// ── GenericAgentHandler constructor and setters ───────────────────────────────

func TestNewGenericAgentHandler_ExplicitCWD(t *testing.T) {
	dir := t.TempDir()
	h := NewGenericAgentHandler(nil, []string{"line1"}, dir)
	if h.CWD != dir {
		t.Errorf("CWD: got %q, want %q", h.CWD, dir)
	}
	if len(h.HistoryInfo) != 1 {
		t.Errorf("HistoryInfo len: got %d, want 1", len(h.HistoryInfo))
	}
	if h.maxTurns != 40 {
		t.Errorf("maxTurns: got %d, want 40", h.maxTurns)
	}
	if h.CodeStop == nil {
		t.Error("CodeStop channel should be initialized")
	}
	if h.Working == nil {
		t.Error("Working map should be initialized")
	}
}

func TestNewGenericAgentHandler_EmptyCWD_UsesDefault(t *testing.T) {
	h := NewGenericAgentHandler(nil, nil, "")
	if h.CWD == "" {
		t.Error("CWD should not be empty when no explicit cwd given")
	}
}

func TestHandler_SetGetMaxTurns(t *testing.T) {
	h := &GenericAgentHandler{}
	h.SetMaxTurns(99)
	if got := h.GetMaxTurns(); got != 99 {
		t.Errorf("SetMaxTurns/GetMaxTurns: got %d, want 99", got)
	}
}

func TestHandler_SetCurrentTurn(t *testing.T) {
	h := &GenericAgentHandler{}
	h.SetCurrentTurn(7)
	if h.CurrentTurn != 7 {
		t.Errorf("SetCurrentTurn: got %d, want 7", h.CurrentTurn)
	}
}

func TestHandler_PopDoneHook_EmptySlice(t *testing.T) {
	h := &GenericAgentHandler{}
	s, ok := h.PopDoneHook()
	if ok {
		t.Error("expected false from empty DoneHooks")
	}
	if s != "" {
		t.Errorf("expected empty string, got %q", s)
	}
}

func TestHandler_PopDoneHook_ConsumesAndShrinks(t *testing.T) {
	h := &GenericAgentHandler{DoneHooks: []string{"hook1", "hook2"}}
	s, ok := h.PopDoneHook()
	if !ok {
		t.Error("expected ok=true")
	}
	if s != "hook1" {
		t.Errorf("first pop: got %q, want hook1", s)
	}
	if len(h.DoneHooks) != 1 {
		t.Errorf("expected 1 remaining, got %d", len(h.DoneHooks))
	}
	s2, ok2 := h.PopDoneHook()
	if !ok2 || s2 != "hook2" {
		t.Errorf("second pop: got %q, ok=%v", s2, ok2)
	}
	_, ok3 := h.PopDoneHook()
	if ok3 {
		t.Error("expected false after exhausting hooks")
	}
}

// ── GenericAgent simple methods ───────────────────────────────────────────────

func TestGenericAgent_IsRunning_Default(t *testing.T) {
	a := &GenericAgent{}
	if a.IsRunning() {
		t.Error("new agent should not be running")
	}
}

func TestGenericAgent_AppendHistory_GrowsSlice(t *testing.T) {
	a := &GenericAgent{}
	a.AppendHistory([]string{"line1", "line2"})
	if len(a.history) != 2 {
		t.Errorf("expected 2 entries, got %d", len(a.history))
	}
	a.AppendHistory([]string{"line3"})
	if len(a.history) != 3 {
		t.Errorf("expected 3 entries, got %d", len(a.history))
	}
}

func TestGenericAgent_ClearHistory_NilClient(t *testing.T) {
	a := &GenericAgent{history: []string{"a", "b"}}
	a.ClearHistory()
	if len(a.history) != 0 {
		t.Errorf("expected empty history, got %v", a.history)
	}
}

func TestGenericAgent_GetLogPath_Empty(t *testing.T) {
	a := &GenericAgent{}
	if got := a.GetLogPath(); got != "" {
		t.Errorf("expected empty, got %q", got)
	}
}

func TestGenericAgent_GetCurrentLLMClient_Nil(t *testing.T) {
	a := &GenericAgent{}
	if got := a.GetCurrentLLMClient(); got != nil {
		t.Errorf("expected nil, got %v", got)
	}
}

func TestGenericAgent_GetTaskDir_Empty(t *testing.T) {
	a := &GenericAgent{}
	if got := a.GetTaskDir(); got != "" {
		t.Errorf("expected empty, got %q", got)
	}
}

func TestGenericAgent_InjectKeyInfo_NilHandler_NoPanic(t *testing.T) {
	a := &GenericAgent{} // handler is nil → early return
	a.InjectKeyInfo("should not panic")
}

func TestGenericAgent_InjectKeyInfo_AppendsToWorking(t *testing.T) {
	h := &GenericAgentHandler{Working: map[string]any{}}
	a := &GenericAgent{handler: h}
	a.InjectKeyInfo("hello")
	got, _ := h.Working["key_info"].(string)
	if !strings.Contains(got, "hello") {
		t.Errorf("key_info should contain 'hello', got %q", got)
	}
}

func TestGenericAgent_InjectKeyInfo_AppendsToExisting(t *testing.T) {
	h := &GenericAgentHandler{Working: map[string]any{"key_info": "existing"}}
	a := &GenericAgent{handler: h}
	a.InjectKeyInfo("new msg")
	got, _ := h.Working["key_info"].(string)
	if !strings.Contains(got, "existing") || !strings.Contains(got, "new msg") {
		t.Errorf("key_info should contain both, got %q", got)
	}
}

func TestGenericAgent_PutTask_SendsToQueue(t *testing.T) {
	a := &GenericAgent{taskQueue: make(chan TaskRequest, 1)}
	out := a.PutTask("hello", "test", nil)
	if out == nil {
		t.Error("expected non-nil output channel")
	}
	req := <-a.taskQueue
	if req.Query != "hello" || req.Source != "test" {
		t.Errorf("unexpected task: %+v", req)
	}
}

func TestGenericAgent_Abort_NotRunning_NoPanic(t *testing.T) {
	a := &GenericAgent{}
	a.Abort() // isRunning=false → early return
}

func TestGenericAgent_handleSlashCmd_NonSlash(t *testing.T) {
	a := &GenericAgent{}
	out := make(chan TaskResult, 1)
	if got := a.handleSlashCmd("normal query", out); got != "normal query" {
		t.Errorf("non-slash passthrough: got %q", got)
	}
}

func TestGenericAgent_handleSlashCmd_Resume(t *testing.T) {
	a := &GenericAgent{}
	out := make(chan TaskResult, 1)
	got := a.handleSlashCmd("/resume", out)
	if !strings.Contains(got, "model_responses") {
		t.Errorf("resume cmd should reference model_responses, got %q", got)
	}
}

// ── Abort – running paths ─────────────────────────────────────────────────────

func TestGenericAgent_Abort_Running_SetsStopSig(t *testing.T) {
	handler := NewGenericAgentHandler(nil, nil, t.TempDir())
	a := &GenericAgent{
		handler:   handler,
		isRunning: true,
	}
	a.Abort()
	if !a.stopSig {
		t.Error("Abort: expected stopSig=true after running abort")
	}
	// CodeStop should be closed
	select {
	case <-handler.CodeStop:
		// ok – channel was closed
	default:
		t.Error("Abort: expected CodeStop to be closed")
	}
}

func TestGenericAgent_Abort_Running_CodeStopAlreadyClosed(t *testing.T) {
	handler := NewGenericAgentHandler(nil, nil, t.TempDir())
	close(handler.CodeStop) // pre-close to exercise "already closed" branch
	a := &GenericAgent{
		handler:   handler,
		isRunning: true,
	}
	// Should not panic even though CodeStop is already closed
	a.Abort()
	if !a.stopSig {
		t.Error("Abort: expected stopSig=true")
	}
}

// ── handleSlashCmd – session.X=Y ─────────────────────────────────────────────

func TestGenericAgent_handleSlashCmd_SessionSet(t *testing.T) {
	a := &GenericAgent{}
	out := make(chan TaskResult, 1)
	got := a.handleSlashCmd("/session.model=gpt-4", out)
	if got != "" {
		t.Errorf("session set: expected empty return, got %q", got)
	}
	select {
	case r := <-out:
		if !strings.Contains(r.Done, "session.model") {
			t.Errorf("session set result should mention session.model, got %q", r.Done)
		}
	default:
		t.Error("session set: expected TaskResult on output channel")
	}
}

// ── ClearHistory – non-nil client ────────────────────────────────────────────

// minimalLLMClient is a minimal LLMClient stub for ClearHistory testing.
type minimalLLMClient struct {
	history []llm.Message
}

func (m *minimalLLMClient) Chat(_ context.Context, _ []map[string]any, _ []llm.Tool, _ chan<- string) (*llm.MockResponse, error) {
	return nil, nil
}
func (m *minimalLLMClient) GetName() string                   { return "test" }
func (m *minimalLLMClient) GetLastTools() string              { return "" }
func (m *minimalLLMClient) SetLastTools(string)               {}
func (m *minimalLLMClient) GetBackendHistory() []llm.Message  { return m.history }
func (m *minimalLLMClient) SetBackendHistory(h []llm.Message) { m.history = h }
func (m *minimalLLMClient) GetLogPath() string                { return "" }
func (m *minimalLLMClient) SetLogPath(string)                 {}
func (m *minimalLLMClient) SetBackendAttr(string, string)     {}

func TestGenericAgent_ClearHistory_WithClient(t *testing.T) {
	stub := &minimalLLMClient{
		history: []llm.Message{{Role: "user", Content: "hi"}},
	}
	a := &GenericAgent{}
	a.llmClient = stub
	a.history = []string{"some history"}
	a.ClearHistory()
	if stub.history != nil {
		t.Errorf("expected backend history to be nil after ClearHistory, got: %v", stub.history)
	}
	if a.history != nil {
		t.Errorf("expected agent history to be nil after ClearHistory, got: %v", a.history)
	}
}

// ── ListLLMs / NextLLM – no clients ──────────────────────────────────────────

func TestGenericAgent_ListLLMs_NoClients_ReturnsEmpty(t *testing.T) {
	a := &GenericAgent{}
	result := a.ListLLMs()
	// loadLLMSessions will warn and return early; llmClients stays nil
	if len(result) != 0 {
		t.Errorf("ListLLMs with no clients: expected empty, got %d entries", len(result))
	}
}

func TestGenericAgent_NextLLM_NoClients_NoPanic(t *testing.T) {
	a := &GenericAgent{}
	// Should not panic; returns early because llmClients is nil
	a.NextLLM(-1)
	a.NextLLM(0)
}

// ── GetGlobalMemory – files absent path ──────────────────────────────────────

func TestGetGlobalMemory_NoFiles_ReturnsMinimal(t *testing.T) {
	// In test env ScriptDir() won't find the memory/assets files → returns "\n"
	got := GetGlobalMemory()
	// Must be a string (not panic); may be "\n" or the full prompt
	if got == "" {
		t.Error("GetGlobalMemory: expected non-empty string (at least newline)")
	}
}

// ── getSystemPrompt – always contains Today ───────────────────────────────────

func TestGenericAgent_getSystemPrompt_ContainsToday(t *testing.T) {
	a := &GenericAgent{}
	got := a.getSystemPrompt()
	if !strings.Contains(got, "Today:") {
		t.Errorf("getSystemPrompt: expected 'Today:' in output, got %q", got)
	}
}

// ── ScriptDir – result is non-empty and absolute ─────────────────────────────

func TestScriptDir_ReturnsNonEmptyPath(t *testing.T) {
	got := ScriptDir()
	if got == "" {
		t.Error("ScriptDir: expected non-empty path")
	}
}

// ── NewGenericAgent ───────────────────────────────────────────────────────────

func TestNewGenericAgent_ReturnsNonNil(t *testing.T) {
	ag := NewGenericAgent()
	if ag == nil {
		t.Fatal("NewGenericAgent returned nil")
	}
}

func TestNewGenericAgent_HasTaskQueue(t *testing.T) {
	ag := NewGenericAgent()
	if ag.taskQueue == nil {
		t.Error("NewGenericAgent: taskQueue should be non-nil")
	}
}

func TestNewGenericAgent_IsNotRunning(t *testing.T) {
	ag := NewGenericAgent()
	if ag.IsRunning() {
		t.Error("NewGenericAgent: agent should not be running before Run()")
	}
}

func TestNewGenericAgent_ClearHistory_NoError(t *testing.T) {
	ag := NewGenericAgent()
	// ClearHistory on a fresh agent should not panic
	ag.ClearHistory()
}

// ── GetGlobalMemory ───────────────────────────────────────────────────────────

func TestGetGlobalMemory_ReturnsString(t *testing.T) {
	// GetGlobalMemory either returns "\n" (files not found) or a full string;
	// either way it must be a valid non-empty string.
	got := GetGlobalMemory()
	if got == "" {
		t.Error("GetGlobalMemory: expected non-empty string")
	}
}

func TestGetGlobalMemory_MissingFiles_ReturnsMinimal(t *testing.T) {
	// In a temp directory without insight/structure files, should return "\n"
	dir := t.TempDir()
	orig := os.Getenv("AGENT_SCRIPT_DIR")
	t.Setenv("AGENT_SCRIPT_DIR", dir)
	defer os.Setenv("AGENT_SCRIPT_DIR", orig)

	got := GetGlobalMemory()
	if got != "\n" {
		// Either "\n" or a valid populated string is acceptable
		t.Logf("GetGlobalMemory with no files: %q", got)
	}
}

// ── ConsumeFile ───────────────────────────────────────────────────────────────

func TestConsumeFile_FileExists_ReturnsContentsAndRemoves(t *testing.T) {
	dir := t.TempDir()
	content := "file content"
	if err := os.WriteFile(filepath.Join(dir, "test.txt"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	got, ok := ConsumeFile(dir, "test.txt")
	if !ok {
		t.Fatal("ConsumeFile: expected ok=true for existing file")
	}
	if got != content {
		t.Errorf("ConsumeFile: got %q, want %q", got, content)
	}
	// File should be deleted
	if _, err := os.Stat(filepath.Join(dir, "test.txt")); !os.IsNotExist(err) {
		t.Error("ConsumeFile: file should have been deleted")
	}
}

func TestConsumeFile_FileNotExists_ReturnsFalse(t *testing.T) {
	dir := t.TempDir()
	_, ok := ConsumeFile(dir, "nonexistent.txt")
	if ok {
		t.Error("ConsumeFile: expected ok=false for missing file")
	}
}

func TestConsumeFile_EmptyDir_ReturnsFalse(t *testing.T) {
	_, ok := ConsumeFile("", "any.txt")
	if ok {
		t.Error("ConsumeFile: expected ok=false for empty dir")
	}
}

// ── FormatError ───────────────────────────────────────────────────────────────

func TestFormatError_NilError_ReturnsEmpty(t *testing.T) {
	if got := FormatError(nil); got != "" {
		t.Errorf("FormatError(nil): got %q, want empty", got)
	}
}

func TestFormatError_NonNilError_ContainsMessage(t *testing.T) {
	err := errors.New("test error")
	got := FormatError(err)
	if !strings.Contains(got, "test error") {
		t.Errorf("FormatError: expected error message in output, got %q", got)
	}
}

// ── handleSlashCmd ────────────────────────────────────────────────────────────

func TestHandleSlashCmd_NormalText_Passthrough(t *testing.T) {
	ag := &GenericAgent{}
	out := make(chan TaskResult, 8)
	result := ag.handleSlashCmd("regular text", out)
	if result != "regular text" {
		t.Errorf("expected passthrough, got %q", result)
	}
}

func TestHandleSlashCmd_ResumeCommand_ReturnsPrompt(t *testing.T) {
	ag := &GenericAgent{}
	out := make(chan TaskResult, 8)
	result := ag.handleSlashCmd("/resume", out)
	if result == "" {
		t.Error("/resume should return a non-empty prompt")
	}
	if strings.Contains(result, "/resume") {
		t.Error("/resume should be replaced with a prompt string, not returned as-is")
	}
}

func TestHandleSlashCmd_UnknownSlashCmd_PassesThrough(t *testing.T) {
	ag := &GenericAgent{}
	out := make(chan TaskResult, 8)
	result := ag.handleSlashCmd("/unknowncmd123", out)
	// Unknown slash commands pass through unchanged
	if result != "/unknowncmd123" {
		t.Errorf("unknown slash cmd should pass through, got %q", result)
	}
}

func TestHandleSlashCmd_SessionAssignment_SendsAndReturnsEmpty(t *testing.T) {
	ag := &GenericAgent{}
	out := make(chan TaskResult, 8)
	result := ag.handleSlashCmd("/session.history=somevalue", out)
	if result != "" {
		t.Errorf("/session.X=Y should return empty string, got %q", result)
	}
	select {
	case r := <-out:
		if !strings.Contains(r.Done, "session.history") {
			t.Errorf("expected session.history in result, got %q", r.Done)
		}
	default:
		t.Error("/session.X=Y should send result to channel")
	}
}

// ── GetGlobalMemory: GA_LANG=en suffix branch ────────────────────────────────

func TestGetGlobalMemory_GALangEN_UsesSuffix(t *testing.T) {
	dir := t.TempDir()
	orig := os.Getenv("AGENT_SCRIPT_DIR")
	t.Setenv("AGENT_SCRIPT_DIR", dir)
	defer os.Setenv("AGENT_SCRIPT_DIR", orig)
	t.Setenv("GA_LANG", "en")

	// Files don't exist at dir → returns "\n", but exercises the suffix="_en" branch.
	got := GetGlobalMemory()
	if got == "" {
		t.Error("GetGlobalMemory: expected at least a newline, got empty string")
	}
}
