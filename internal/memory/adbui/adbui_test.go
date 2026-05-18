package adbui

import (
	"strings"
	"testing"
)

// XML helpers

func makeXML(nodes string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><hierarchy rotation="0">` + nodes + `</hierarchy>`
}

func nodeXML(pkg, text, cls, rid, bounds, clickable string) string {
	return `<node package="` + pkg + `" text="` + text + `" content-desc="" class="` + cls + `" resource-id="` + rid + `" bounds="` + bounds + `" clickable="` + clickable + `"></node>`
}

// ── ParseXML basics ───────────────────────────────────────────────────────────

func TestParseXML_EmptyHierarchy(t *testing.T) {
	nodes, err := ParseXML(makeXML(""), "", false, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(nodes) != 0 {
		t.Errorf("expected 0 nodes, got %d", len(nodes))
	}
}

func TestParseXML_InvalidXML(t *testing.T) {
	_, err := ParseXML("not xml at all <<<", "", false, false)
	if err == nil {
		t.Error("expected error for invalid XML")
	}
}

func TestParseXML_SingleClickableNode(t *testing.T) {
	xml := makeXML(nodeXML("com.example", "OK", "android.widget.Button", "", "[0,0][100,60]", "true"))
	nodes, err := ParseXML(xml, "", false, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(nodes) != 1 {
		t.Fatalf("expected 1 node, got %d", len(nodes))
	}
	if nodes[0].Text != "OK" {
		t.Errorf("text: got %q, want OK", nodes[0].Text)
	}
	if !nodes[0].Click {
		t.Error("expected clickable=true")
	}
}

func TestParseXML_BoundsCalculateCentroid(t *testing.T) {
	// [0,0][100,60] → cx=(0+100)/2=50, cy=(0+60)/2=30
	xml := makeXML(nodeXML("com.example", "Btn", "Button", "", "[0,0][100,60]", "true"))
	nodes, err := ParseXML(xml, "", false, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if nodes[0].CX != 50 || nodes[0].CY != 30 {
		t.Errorf("centroid: got (%d,%d), want (50,30)", nodes[0].CX, nodes[0].CY)
	}
}

func TestParseXML_ClassShortenedToSimpleName(t *testing.T) {
	xml := makeXML(nodeXML("com.example", "Input", "android.widget.EditText", "", "[0,0][100,50]", "true"))
	nodes, err := ParseXML(xml, "", false, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if nodes[0].Class != "EditText" {
		t.Errorf("class: got %q, want EditText", nodes[0].Class)
	}
}

func TestParseXML_EditText_EditFlagTrue(t *testing.T) {
	xml := makeXML(nodeXML("com.example", "type here", "android.widget.EditText", "", "[0,0][200,50]", "false"))
	// EditText should have Edit=true, and since label is not empty (text="type here") it's included
	nodes, err := ParseXML(xml, "", false, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(nodes) != 1 {
		t.Fatalf("expected 1 node, got %d", len(nodes))
	}
	if !nodes[0].Edit {
		t.Error("expected Edit=true for EditText")
	}
}

// ── Filtering ─────────────────────────────────────────────────────────────────

func TestParseXML_ClickableOnlyFilter(t *testing.T) {
	xml := makeXML(
		nodeXML("com.example", "nonclick", "TextView", "", "[0,0][100,50]", "false") +
			nodeXML("com.example", "clickme", "Button", "", "[0,60][100,120]", "true"),
	)
	nodes, err := ParseXML(xml, "", true, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(nodes) != 1 {
		t.Fatalf("expected 1 node with clickableOnly, got %d", len(nodes))
	}
	if nodes[0].Text != "clickme" {
		t.Errorf("expected clickme, got %q", nodes[0].Text)
	}
}

func TestParseXML_KeywordFilter(t *testing.T) {
	xml := makeXML(
		nodeXML("com.example", "Settings", "Button", "", "[0,0][100,50]", "true") +
			nodeXML("com.example", "Camera", "Button", "", "[0,60][100,120]", "true"),
	)
	nodes, err := ParseXML(xml, "camera", false, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(nodes) != 1 {
		t.Fatalf("expected 1 node with keyword 'camera', got %d", len(nodes))
	}
	if !strings.EqualFold(nodes[0].Text, "Camera") {
		t.Errorf("got %q, expected Camera", nodes[0].Text)
	}
}

func TestParseXML_TermuxPackageFiltered(t *testing.T) {
	xml := makeXML(nodeXML("com.termux", "terminal", "Button", "", "[0,0][100,50]", "true"))
	nodes, err := ParseXML(xml, "", false, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(nodes) != 0 {
		t.Errorf("termux package should be filtered, got %d nodes", len(nodes))
	}
}

func TestParseXML_EmptyLabelNonClickable_SkippedNotRaw(t *testing.T) {
	// No text, not clickable, not raw → should be skipped
	xml := makeXML(nodeXML("com.example", "", "LinearLayout", "", "[0,0][100,50]", "false"))
	nodes, err := ParseXML(xml, "", false, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(nodes) != 0 {
		t.Errorf("empty label non-clickable should be skipped, got %d nodes", len(nodes))
	}
}

func TestParseXML_RawMode_IncludesEmptyLabelNonClickable(t *testing.T) {
	// raw=true: emit everything including empty/non-clickable
	xml := makeXML(nodeXML("com.example", "", "LinearLayout", "", "[0,0][100,50]", "false"))
	nodes, err := ParseXML(xml, "", false, true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(nodes) != 1 {
		t.Errorf("raw mode: expected 1 node, got %d", len(nodes))
	}
}

// ── ResourceID ────────────────────────────────────────────────────────────────

func TestParseXML_ResourceID_Preserved(t *testing.T) {
	xml := makeXML(nodeXML("com.example", "Item", "TextView", "com.example:id/btn_ok", "[0,0][50,30]", "true"))
	nodes, err := ParseXML(xml, "", false, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if nodes[0].ResID != "com.example:id/btn_ok" {
		t.Errorf("ResID: got %q", nodes[0].ResID)
	}
}

// ── Nested children ───────────────────────────────────────────────────────────

func TestParseXML_NestedChildren_Walked(t *testing.T) {
	xml := makeXML(`<node package="com.example" text="" content-desc="" class="FrameLayout" resource-id="" bounds="[0,0][100,100]" clickable="false">` +
		nodeXML("com.example", "child", "Button", "", "[10,10][90,90]", "true") +
		`</node>`)
	nodes, err := ParseXML(xml, "", false, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Should find the child "child" button
	found := false
	for _, n := range nodes {
		if n.Text == "child" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected nested child node, got %v", nodes)
	}
}

// ── DumpNative / UI / Tap – ADB not available paths ──────────────────────────

func TestDumpNative_AdbNotFound_ReturnsError(t *testing.T) {
	orig := reADB
	reADB = "_totally_nonexistent_adb_cmd_xyz_"
	defer func() { reADB = orig }()

	_, err := DumpNative()
	if err == nil {
		t.Error("DumpNative: expected error when adb not found")
	}
}

func TestUI_AdbNotFound_ReturnsNil(t *testing.T) {
	orig := reADB
	reADB = "_totally_nonexistent_adb_cmd_xyz_"
	defer func() { reADB = orig }()

	nodes := UI("", false, false)
	if nodes != nil {
		t.Errorf("UI: expected nil when adb not found, got %v", nodes)
	}
}

func TestTap_AdbNotFound_NoPanic(t *testing.T) {
	orig := reADB
	reADB = "_totally_nonexistent_adb_cmd_xyz_"
	defer func() { reADB = orig }()

	// Should print error and return without panicking
	Tap(100, 200)
}
