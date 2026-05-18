package simphtml

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// ── truncStr ──────────────────────────────────────────────────────────────────

func TestTruncStr_ShortPassthrough(t *testing.T) {
	if got := truncStr("hello", 10); got != "hello" {
		t.Errorf("got %q, want hello", got)
	}
}

func TestTruncStr_ExactLength(t *testing.T) {
	if got := truncStr("abcde", 5); got != "abcde" {
		t.Errorf("got %q, want abcde", got)
	}
}

func TestTruncStr_Truncates(t *testing.T) {
	if got := truncStr("hello world", 5); got != "hello" {
		t.Errorf("got %q, want hello", got)
	}
}

func TestTruncStr_ZeroN(t *testing.T) {
	if got := truncStr("hello", 0); got != "" {
		t.Errorf("got %q, want empty for n=0", got)
	}
}

func TestTruncStr_EmptyString(t *testing.T) {
	if got := truncStr("", 10); got != "" {
		t.Errorf("got %q, want empty", got)
	}
}

// ── getSigNode ────────────────────────────────────────────────────────────────

func TestGetSigNode_TagAndText(t *testing.T) {
	// Build a minimal ElementNode with a text child
	n := &html.Node{
		Type: html.ElementNode,
		Data: "p",
	}
	child := &html.Node{
		Type: html.TextNode,
		Data: " hello ",
	}
	n.FirstChild = child
	child.Parent = n

	sig := getSigNode(n)
	if !strings.Contains(sig, "p:") {
		t.Errorf("sig should start with tag: %q", sig)
	}
	if !strings.Contains(sig, "hello") {
		t.Errorf("sig should contain direct text: %q", sig)
	}
}

func TestGetSigNode_SkipsDataTrackId(t *testing.T) {
	n := &html.Node{
		Type: html.ElementNode,
		Data: "div",
		Attr: []html.Attribute{
			{Key: "data-track-id", Val: "sensitive"},
			{Key: "class", Val: "foo"},
		},
	}
	sig := getSigNode(n)
	if strings.Contains(sig, "data-track-id") {
		t.Errorf("data-track-id should be excluded from sig: %q", sig)
	}
	if !strings.Contains(sig, "class=foo") {
		t.Errorf("class attr should be in sig: %q", sig)
	}
}

// ── renderHTML / buildSigs / allElements ──────────────────────────────────────

func TestRenderHTML_Simple(t *testing.T) {
	raw := "<div><p>hello</p></div>"
	sigs := buildSigs(raw)
	if len(sigs) == 0 {
		t.Error("buildSigs should return non-empty map for valid HTML")
	}
}

func TestBuildSigs_InvalidHTML_Empty(t *testing.T) {
	// html.Parse is tolerant, but passing the empty string
	sigs := buildSigs("")
	// Should not panic; result may be empty or contain html/head/body stubs
	_ = sigs
}

func TestAllElements_ReturnsElements(t *testing.T) {
	raw := "<ul><li>a</li><li>b</li></ul>"
	elems := allElements(raw)
	if len(elems) == 0 {
		t.Error("allElements should return elements for valid HTML")
	}
	found := false
	for _, e := range elems {
		if strings.Contains(e, "li") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected li elements, got %v", elems)
	}
}

func TestAllElements_Empty(t *testing.T) {
	elems := allElements("")
	// html.Parse on empty string creates html/head/body stubs; should not panic
	_ = elems
}

func TestGetSig_Identity(t *testing.T) {
	el := "<button>click</button>"
	if getSig(el) != el {
		t.Errorf("getSig should be identity, got %q", getSig(el))
	}
}
