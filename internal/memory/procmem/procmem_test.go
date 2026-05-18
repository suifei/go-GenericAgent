package procmem

import (
	"encoding/json"
	"os"
	"runtime"
	"strings"
	"testing"
)

// ── isHexPattern ──────────────────────────────────────────────────────────────

func TestIsHexPattern_SpaceSeparatedHex(t *testing.T) {
	if !isHexPattern("48 65 6C 6C 6F") {
		t.Error("expected true for valid hex pattern")
	}
}

func TestIsHexPattern_WithWildcards(t *testing.T) {
	if !isHexPattern("48 ?? 6C") {
		t.Error("expected true for hex with wildcards")
	}
}

func TestIsHexPattern_PlainText(t *testing.T) {
	if isHexPattern("hello world") {
		t.Error("expected false for plain text")
	}
}

func TestIsHexPattern_OddLengthHex(t *testing.T) {
	// "4" alone → len=1 after collapse → odd
	if isHexPattern("4") {
		t.Error("expected false for odd-length hex")
	}
}

func TestIsHexPattern_Empty(t *testing.T) {
	// Empty string: clean="" len=0, 0%2==0 and loop passes → returns true
	// (mirrors python: empty string passes)
	_ = isHexPattern("")
	// Don't assert direction — just ensure no panic
}

func TestIsHexPattern_UpperAndLower(t *testing.T) {
	if !isHexPattern("aAbB") {
		t.Error("expected true for mixed case hex")
	}
}

// ── parseHexPattern ───────────────────────────────────────────────────────────

func TestParseHexPattern_NoWildcards(t *testing.T) {
	needle, mask, err := parseHexPattern("48 65 6C")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(needle) != 3 || needle[0] != 0x48 || needle[1] != 0x65 || needle[2] != 0x6C {
		t.Errorf("unexpected needle: %v", needle)
	}
	if mask != nil {
		t.Error("expected nil mask for pattern without wildcards")
	}
}

func TestParseHexPattern_WithWildcard(t *testing.T) {
	needle, mask, err := parseHexPattern("48 ?? 6C")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(needle) != 3 || len(mask) != 3 {
		t.Fatalf("expected len 3, got needle=%d mask=%d", len(needle), len(mask))
	}
	if mask[0] != 0xFF || mask[1] != 0x00 || mask[2] != 0xFF {
		t.Errorf("unexpected mask: %v", mask)
	}
}

func TestParseHexPattern_InvalidByte(t *testing.T) {
	_, _, err := parseHexPattern("ZZ")
	if err == nil {
		t.Error("expected error for invalid hex byte")
	}
}

// ── findPattern ───────────────────────────────────────────────────────────────

func TestFindPattern_SimpleMatch(t *testing.T) {
	data := []byte{0x00, 0x48, 0x65, 0x6C, 0xFF}
	needle := []byte{0x48, 0x65, 0x6C}
	offsets := findPattern(data, needle, nil)
	if len(offsets) != 1 || offsets[0] != 1 {
		t.Errorf("got %v, want [1]", offsets)
	}
}

func TestFindPattern_NoMatch(t *testing.T) {
	data := []byte{0x01, 0x02, 0x03}
	needle := []byte{0x04}
	offsets := findPattern(data, needle, nil)
	if len(offsets) != 0 {
		t.Errorf("expected no match, got %v", offsets)
	}
}

func TestFindPattern_MultipleMatches(t *testing.T) {
	data := []byte{0xAA, 0xAA, 0xAA}
	needle := []byte{0xAA}
	offsets := findPattern(data, needle, nil)
	if len(offsets) != 3 {
		t.Errorf("expected 3 matches, got %v", offsets)
	}
}

func TestFindPattern_WildcardMatch(t *testing.T) {
	data := []byte{0x48, 0xFF, 0x6C}
	needle := []byte{0x48, 0x00, 0x6C}
	mask := []byte{0xFF, 0x00, 0xFF} // middle is wildcard
	offsets := findPattern(data, needle, mask)
	if len(offsets) != 1 || offsets[0] != 0 {
		t.Errorf("wildcard match: got %v, want [0]", offsets)
	}
}

func TestFindPattern_EmptyNeedle(t *testing.T) {
	data := []byte{0x01, 0x02}
	offsets := findPattern(data, []byte{}, nil)
	if offsets != nil {
		t.Errorf("empty needle: expected nil, got %v", offsets)
	}
}

func TestFindPattern_NeedleLongerThanData(t *testing.T) {
	offsets := findPattern([]byte{0x01}, []byte{0x01, 0x02}, nil)
	if offsets != nil {
		t.Errorf("needle > data: expected nil, got %v", offsets)
	}
}

// ── findString ────────────────────────────────────────────────────────────────

func TestFindString_ASCIIMatch(t *testing.T) {
	data := []byte("hello world")
	offsets := findString(data, "hello")
	if len(offsets) == 0 {
		t.Error("expected ASCII match")
	}
	if offsets[0] != 0 {
		t.Errorf("expected offset 0, got %d", offsets[0])
	}
}

func TestFindString_NoMatch(t *testing.T) {
	data := []byte("foo bar")
	offsets := findString(data, "xyz")
	if len(offsets) != 0 {
		t.Errorf("expected no match, got %v", offsets)
	}
}

func TestFindString_UTF16LE_Match(t *testing.T) {
	// Build UTF-16LE encoding of "hi" manually: h=0x68,0x00, i=0x69,0x00
	data := []byte{0x68, 0x00, 0x69, 0x00}
	offsets := findString(data, "hi")
	found := false
	for _, o := range offsets {
		if o == 0 {
			found = true
		}
	}
	if !found {
		t.Errorf("expected UTF-16LE match at offset 0, got %v", offsets)
	}
}

// ── formatContext ─────────────────────────────────────────────────────────────

func TestFormatContext_Basic(t *testing.T) {
	data := []byte("abcdefghij")
	mc := formatContext(data, 5, 0x1000, 3)
	if mc.Address == "" || mc.Hex == "" || mc.ASCII == "" {
		t.Errorf("missing fields: %+v", mc)
	}
	if mc.Offset != "0x5" {
		t.Errorf("offset: got %q, want 0x5", mc.Offset)
	}
	if mc.Address != "0x1005" {
		t.Errorf("address: got %q, want 0x1005", mc.Address)
	}
}

func TestFormatContext_OffsetAtStart(t *testing.T) {
	data := []byte("abcde")
	mc := formatContext(data, 0, 0, 2)
	if mc.HitPos != 0 {
		t.Errorf("expected HitPos 0, got %d", mc.HitPos)
	}
}

func TestFormatContext_NonPrintableReplacedWithDot(t *testing.T) {
	data := []byte{0x01, 0x41, 0x02} // SOH, 'A', STX
	mc := formatContext(data, 1, 0, 4)
	if !strings.Contains(mc.ASCII, "A") {
		t.Errorf("expected 'A' in ASCII: %q", mc.ASCII)
	}
	if !strings.Contains(mc.ASCII, ".") {
		t.Errorf("expected '.' for non-printable in ASCII: %q", mc.ASCII)
	}
}

// ── JSONOutput ────────────────────────────────────────────────────────────────

func TestJSONOutput_EmptyResults(t *testing.T) {
	got := JSONOutput([]ScanResult{})
	var arr []any
	if err := json.Unmarshal([]byte(got), &arr); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(arr) != 0 {
		t.Errorf("expected empty array, got %d items", len(arr))
	}
}

func TestJSONOutput_WithSummary(t *testing.T) {
	results := []ScanResult{{Summary: "found at 0x1234"}}
	got := JSONOutput(results)
	if !strings.Contains(got, "found at 0x1234") {
		t.Errorf("expected summary in JSON: %q", got)
	}
}

func TestJSONOutput_WithContext(t *testing.T) {
	mc := &MatchContext{Address: "0x100", Offset: "0x5", Hex: "deadbeef", ASCII: "....", HitPos: 2}
	results := []ScanResult{{Context: mc}}
	got := JSONOutput(results)
	if !strings.Contains(got, "0x100") {
		t.Errorf("expected address in JSON: %q", got)
	}
}

// ── ScanMemory ────────────────────────────────────────────────────────────────

func TestScanMemory_InvalidPID_ReturnsErrorResult(t *testing.T) {
	// PID 999999 is very unlikely to exist; scanMemoryOS should return a result
	// with "Error:" in Summary, not an error.
	results, err := ScanMemory(999999, "test", 16, "string", false)
	if err != nil {
		t.Fatalf("expected nil error for inaccessible PID, got: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("expected at least one result")
	}
	if !strings.Contains(results[0].Summary, "Error") {
		t.Errorf("expected 'Error' in summary for invalid PID, got: %q", results[0].Summary)
	}
}

// TestScanMemory_CurrentProcess exercises the full memory scanning loop by
// scanning the current test process for a known string we keep alive.
func TestScanMemory_CurrentProcess_StringMode(t *testing.T) {
	needle := "go-GenericAgent_procmem_test_needle"
	runtime.KeepAlive(needle) // prevent the compiler from optimising it away

	pid := os.Getpid()
	results, err := ScanMemory(pid, needle, 8, "string", false)
	if err != nil {
		t.Fatalf("ScanMemory(current pid) error: %v", err)
	}
	// Results may be empty (the string could be in a region we can't read),
	// but the scan itself must complete without error.
	t.Logf("ScanMemory found %d matches in current process", len(results))
}

func TestScanMemory_CurrentProcess_HexMode(t *testing.T) {
	pid := os.Getpid()
	// Scan for a simple byte pattern (0x4D 0x5A = "MZ" PE header, present in most Windows processes).
	results, err := ScanMemory(pid, "4D 5A", 8, "hex", false)
	if err != nil {
		t.Fatalf("ScanMemory hex mode error: %v", err)
	}
	t.Logf("ScanMemory (hex MZ) found %d matches", len(results))
}

func TestScanMemory_CurrentProcess_LLMMode(t *testing.T) {
	pid := os.Getpid()
	results, err := ScanMemory(pid, "go-GenericAgent", 8, "string", true)
	if err != nil {
		t.Fatalf("ScanMemory llm mode error: %v", err)
	}
	t.Logf("ScanMemory (llm mode) found %d matches", len(results))
}
