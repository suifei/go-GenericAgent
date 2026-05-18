package chatcommon

import (
	"strings"
	"testing"
)

// ── BtwHelpText ───────────────────────────────────────────────────────────────

func TestBtwHelpText_ContainsBtw(t *testing.T) {
	got := BtwHelpText()
	if !strings.Contains(got, "/btw") {
		t.Errorf("BtwHelpText should mention /btw, got: %q", got)
	}
}

func TestBtwHelpText_IsNonEmpty(t *testing.T) {
	got := BtwHelpText()
	if strings.TrimSpace(got) == "" {
		t.Error("BtwHelpText should not be empty")
	}
}

func TestBtwHelpText_ContainsUsage(t *testing.T) {
	got := BtwHelpText()
	if !strings.Contains(got, "side question") && !strings.Contains(got, "用法") {
		t.Errorf("BtwHelpText should contain usage info, got: %q", got)
	}
}
