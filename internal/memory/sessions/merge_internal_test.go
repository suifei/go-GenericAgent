package compress

import (
	"os"
	"path/filepath"
	"testing"
)

// ── mergeHistoryBlocks ────────────────────────────────────────────────────────

func TestMergeHistoryBlocks_Empty_ReturnsNil(t *testing.T) {
	got := mergeHistoryBlocks(nil)
	if got != nil {
		t.Errorf("expected nil, got %v", got)
	}
}

func TestMergeHistoryBlocks_EmptySlice_ReturnsNil(t *testing.T) {
	got := mergeHistoryBlocks([][]string{})
	if got != nil {
		t.Errorf("expected nil, got %v", got)
	}
}

func TestMergeHistoryBlocks_SingleBlock_ReturnsCopy(t *testing.T) {
	block := []string{"[USER]: hello", "[Agent] hi"}
	got := mergeHistoryBlocks([][]string{block})
	if len(got) != 2 || got[0] != "[USER]: hello" || got[1] != "[Agent] hi" {
		t.Errorf("unexpected result: %v", got)
	}
}

func TestMergeHistoryBlocks_SecondBlockEmpty_SkipsIt(t *testing.T) {
	b1 := []string{"[USER]: a", "[Agent] b"}
	b2 := []string{}
	got := mergeHistoryBlocks([][]string{b1, b2})
	if len(got) != 2 {
		t.Errorf("expected 2 lines, got %d: %v", len(got), got)
	}
}

func TestMergeHistoryBlocks_OverlappingBlocks_Merged(t *testing.T) {
	// b2 overlaps with the tail of b1: b1 ends with "c", b2 starts with "c"
	b1 := []string{"a", "b", "c"}
	b2 := []string{"c", "d", "e"}
	got := mergeHistoryBlocks([][]string{b1, b2})
	// Expected: a, b, c, d, e (c merged)
	want := []string{"a", "b", "c", "d", "e"}
	if len(got) != len(want) {
		t.Fatalf("expected %v, got %v", want, got)
	}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("got[%d] = %q, want %q", i, got[i], w)
		}
	}
}

func TestMergeHistoryBlocks_NoOverlap_Concatenated(t *testing.T) {
	b1 := []string{"x", "y"}
	b2 := []string{"p", "q"}
	got := mergeHistoryBlocks([][]string{b1, b2})
	// No overlap → concatenate
	if len(got) != 4 {
		t.Fatalf("expected 4 lines, got %d: %v", len(got), got)
	}
}

func TestMergeHistoryBlocks_PartialMatchInAcc_UsesIdx(t *testing.T) {
	// b2[0] exists in acc but no overlap after that → append remainder
	b1 := []string{"a", "b", "c", "d"}
	b2 := []string{"b", "x", "y"}
	// b2[0]="b" is in acc at index 1, then b2[1]="x" != acc[2]="c" → matchLen=1
	// so append b2[1:] = ["x","y"]
	got := mergeHistoryBlocks([][]string{b1, b2})
	if len(got) < 4 {
		t.Errorf("expected at least 4 lines, got %d: %v", len(got), got)
	}
}

func TestMergeHistoryBlocks_AccEmptyAfterInit_TakesNextBlock(t *testing.T) {
	// First block is empty → acc starts empty → second block taken as acc
	b1 := []string{}
	b2 := []string{"p", "q", "r"}
	got := mergeHistoryBlocks([][]string{b1, b2})
	// Since b1 is empty, acc starts as copy of b1 = []. Then b2 is processed:
	// acc is empty → `if len(acc) == 0 { acc = copy(b2) }` branch taken
	if len(got) != 3 {
		t.Errorf("expected 3 lines, got %d: %v", len(got), got)
	}
}

// ── existingSessions ──────────────────────────────────────────────────────────

func TestExistingSessions_NoFile_ReturnsEmpty(t *testing.T) {
	tmp := t.TempDir()
	got := existingSessions(tmp)
	if len(got) != 0 {
		t.Errorf("expected empty map, got %v", got)
	}
}

func TestExistingSessions_WithSessions_ParsesNames(t *testing.T) {
	tmp := t.TempDir()
	content := "============================================================\n" +
		"SESSION: session_a\n" +
		"============================================================\n" +
		"[USER]: hello\n" +
		"[Agent] hi\n" +
		"============================================================\n" +
		"SESSION: session_b\n" +
		"============================================================\n"
	if err := os.WriteFile(filepath.Join(tmp, "all_histories.txt"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	got := existingSessions(tmp)
	if !got["session_a"] || !got["session_b"] {
		t.Errorf("expected session_a and session_b, got %v", got)
	}
}

func TestExistingSessions_EmptyFile_ReturnsEmpty(t *testing.T) {
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "all_histories.txt"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	got := existingSessions(tmp)
	if len(got) != 0 {
		t.Errorf("expected empty map for empty file, got %v", got)
	}
}
