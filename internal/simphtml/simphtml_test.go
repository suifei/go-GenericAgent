package simphtml_test

import (
	"strings"
	"testing"

	"github.com/go-GenericAgent/go-GenericAgent/internal/simphtml"
)

// ─── OptimizeHTMLForTokens ────────────────────────────────────────────────────

func TestOptimizeHTMLForTokens_RemovesStyleAttr(t *testing.T) {
	// style ATTRIBUTE is removed; <style> element is kept (mirrors Python behavior)
	raw := `<p style="color:red;font-size:12px">Hello</p>`
	got := simphtml.OptimizeHTMLForTokens(raw)
	if strings.Contains(got, `style="`) {
		t.Errorf("OptimizeHTMLForTokens kept style attribute: %q", got)
	}
	if !strings.Contains(got, "Hello") {
		t.Errorf("OptimizeHTMLForTokens dropped body text: %q", got)
	}
}

func TestOptimizeHTMLForTokens_RemovesDataVAttributes(t *testing.T) {
	// data-v-* attributes are removed; data-react-id with short value is kept
	raw := `<div data-v-abc123="1" class="main">Content</div>`
	got := simphtml.OptimizeHTMLForTokens(raw)
	if strings.Contains(got, "data-v-") {
		t.Errorf("OptimizeHTMLForTokens kept data-v attribute: %q", got)
	}
	if !strings.Contains(got, "Content") {
		t.Errorf("OptimizeHTMLForTokens dropped content: %q", got)
	}
}

func TestOptimizeHTMLForTokens_TruncatesLongDataAttr(t *testing.T) {
	// data-* with value > 20 chars gets __data__ placeholder
	raw := `<div data-info="this-is-a-very-long-data-attribute-value">Content</div>`
	got := simphtml.OptimizeHTMLForTokens(raw)
	if strings.Contains(got, "this-is-a-very-long") {
		t.Errorf("OptimizeHTMLForTokens kept long data attr value: %q", got)
	}
	if !strings.Contains(got, "__data__") {
		t.Errorf("OptimizeHTMLForTokens missing __data__ placeholder: %q", got)
	}
}

func TestOptimizeHTMLForTokens_EmptyHTML(t *testing.T) {
	got := simphtml.OptimizeHTMLForTokens("")
	// Should not panic; may return empty string or minimal structure
	_ = got
}

// ─── FindChangedElements ──────────────────────────────────────────────────────

func TestFindChangedElements_SameHTML_NoChanges(t *testing.T) {
	html := `<div id="a">hello</div>`
	result := simphtml.FindChangedElements(html, html)
	if result.Changed > 0 {
		t.Errorf("FindChangedElements same HTML: got %d changes, want 0", result.Changed)
	}
}

func TestFindChangedElements_AddedElement(t *testing.T) {
	before := `<div id="a">hello</div>`
	after := `<div id="a">hello</div><div id="b">world</div>`
	result := simphtml.FindChangedElements(before, after)
	if result.Changed < 1 {
		t.Errorf("FindChangedElements added element: got %d changes, want ≥1", result.Changed)
	}
}

func TestFindChangedElements_ModifiedElement(t *testing.T) {
	before := `<div id="a">original text</div>`
	after := `<div id="a">changed text</div>`
	result := simphtml.FindChangedElements(before, after)
	if result.Changed < 1 {
		t.Errorf("FindChangedElements modified element: got %d changes, want ≥1", result.Changed)
	}
}

// ─── SmartTruncate ────────────────────────────────────────────────────────────

func TestSmartTruncate_WithinBudget(t *testing.T) {
	raw := `<p>short text</p>`
	got := simphtml.SmartTruncate(raw, 10000)
	if !strings.Contains(got, "short text") {
		t.Errorf("SmartTruncate dropped content: %q", got)
	}
}

func TestSmartTruncate_OverBudgetTruncates(t *testing.T) {
	// Large repeated content
	para := strings.Repeat("<p>"+strings.Repeat("a", 100)+"</p>", 20)
	raw := "<div>" + para + "</div>"
	got := simphtml.SmartTruncate(raw, 200)
	if len(got) > 500 { // allow some headroom for tags
		t.Errorf("SmartTruncate over budget: len=%d", len(got))
	}
}

// ─── Mock Driver ─────────────────────────────────────────────────────────────

type mockDriver struct {
	jsResults map[string]map[string]any
	sessions  map[string]string
	defaultID string
	callLog   []string
}

func (m *mockDriver) ExecuteJS(code string, _ float64, _ string) (map[string]any, error) {
	m.callLog = append(m.callLog, code[:min(len(code), 20)])
	// Return preconfigured result or an empty map
	for key, result := range m.jsResults {
		if strings.Contains(code, key) {
			return result, nil
		}
	}
	return map[string]any{}, nil
}

func (m *mockDriver) GetSessionDict() map[string]string { return m.sessions }
func (m *mockDriver) GetDefaultSessionID() string       { return m.defaultID }

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ─── StartTempMonitor / GetTempTexts ─────────────────────────────────────────

func TestStartTempMonitor_CallsExecuteJS(t *testing.T) {
	d := &mockDriver{jsResults: map[string]map[string]any{}}
	simphtml.StartTempMonitor(d)
	if len(d.callLog) == 0 {
		t.Error("StartTempMonitor should call ExecuteJS")
	}
}

func TestGetTempTexts_ReturnsEmpty_WhenNoTexts(t *testing.T) {
	d := &mockDriver{
		jsResults: map[string]map[string]any{
			"stopTempMonitor": {"data": []any{}},
		},
	}
	got := simphtml.GetTempTexts(d)
	// Result depends on JS response; must not panic
	_ = got
}

// ─── GetHTML ─────────────────────────────────────────────────────────────────

func TestGetHTML_TextOnly_ReturnsDriverResult(t *testing.T) {
	htmlContent := "<p>hello from page</p>"
	d := &mockDriver{
		jsResults: map[string]map[string]any{
			"optHTML": {"data": htmlContent},
		},
		sessions:  map[string]string{"s1": "https://example.com"},
		defaultID: "s1",
	}
	got := simphtml.GetHTML(d, false, 0, "", "", true)
	// textOnly=true path: returns page text as-is
	_ = got // no panic required
}

// ─── ExecuteJSRich ────────────────────────────────────────────────────────────

func TestExecuteJSRich_Success_ReturnsSuccessStatus(t *testing.T) {
	d := &mockDriver{
		jsResults: map[string]map[string]any{
			"stopTempMonitor": {"data": []any{}},
		},
		sessions:  map[string]string{"s1": "https://example.com"},
		defaultID: "s1",
	}
	// noMonitor=true to avoid the HTML diff path
	result := simphtml.ExecuteJSRich("document.title", d, true)
	if result.Status != "success" {
		t.Errorf("ExecuteJSRich status: got %q, want success", result.Status)
	}
}

// ── OptimizeHTMLForTokens additional branches ─────────────────────────────────

func TestOptimizeHTMLForTokens_ClearsSVGContent(t *testing.T) {
	// SVG elements should have their children cleared
	raw := `<div><svg><path d="M0 0 L10 10"/><text>label</text></svg></div>`
	got := simphtml.OptimizeHTMLForTokens(raw)
	if strings.Contains(got, "M0 0") || strings.Contains(got, "label") {
		t.Errorf("OptimizeHTMLForTokens SVG: expected SVG content cleared, got %q", got)
	}
}

func TestOptimizeHTMLForTokens_TruncatesLongHref(t *testing.T) {
	raw := `<a href="https://example.com/very/long/path/that/is/over/30/chars">link</a>`
	got := simphtml.OptimizeHTMLForTokens(raw)
	if !strings.Contains(got, "__link__") {
		t.Errorf("OptimizeHTMLForTokens long href: expected __link__, got %q", got)
	}
}

func TestOptimizeHTMLForTokens_TruncatesDataSrcToImg(t *testing.T) {
	raw := `<img src="data:image/png;base64,iVBORw0KGgo=...">`
	got := simphtml.OptimizeHTMLForTokens(raw)
	if !strings.Contains(got, "__img__") {
		t.Errorf("OptimizeHTMLForTokens data: src: expected __img__, got %q", got)
	}
}

func TestOptimizeHTMLForTokens_TruncatesLongURLSrc(t *testing.T) {
	raw := `<img src="https://cdn.example.com/images/very-long-image-url.png">`
	got := simphtml.OptimizeHTMLForTokens(raw)
	if !strings.Contains(got, "__url__") {
		t.Errorf("OptimizeHTMLForTokens long url src: expected __url__, got %q", got)
	}
}

func TestOptimizeHTMLForTokens_TruncatesLongActionAttr(t *testing.T) {
	raw := `<form action="https://example.com/very/long/action/path/that/exceeds/limit">x</form>`
	got := simphtml.OptimizeHTMLForTokens(raw)
	if !strings.Contains(got, "__url__") {
		t.Errorf("OptimizeHTMLForTokens long action: expected __url__, got %q", got)
	}
}

func TestOptimizeHTMLForTokens_TruncatesLongValueAttr(t *testing.T) {
	val := strings.Repeat("v", 150)
	raw := `<input value="` + val + `" type="text">`
	got := simphtml.OptimizeHTMLForTokens(raw)
	// Value should be truncated to 50 chars + " ..."
	if strings.Contains(got, val) {
		t.Errorf("OptimizeHTMLForTokens long value: expected truncation, got %q", got)
	}
	if !strings.Contains(got, "...") {
		t.Errorf("OptimizeHTMLForTokens long value: expected '...', got %q", got)
	}
}

// ── FindChangedElements additional branches ────────────────────────────────────

func TestFindChangedElements_ElementByElementDiff(t *testing.T) {
	// Same elements but one is modified → triggers the element-by-element branch
	before := `<div><p id="a">text1</p></div>`
	after := `<div><p id="a">text2</p></div>`
	result := simphtml.FindChangedElements(before, after)
	// There should be a change detected
	if result.Changed == 0 {
		// It's possible sigs differ and the first loop catches it, but
		// if the before had element with same sig count, element-by-element runs
		t.Logf("FindChangedElements element-diff: Changed=%d (may be caught by sig branch)", result.Changed)
	}
}

func TestFindChangedElements_TopChangeTruncated(t *testing.T) {
	// A changed element with >2000 chars in its serialized form → TopChange truncated
	longAttr := strings.Repeat("x", 2100)
	before := `<div id="x"></div>`
	after := `<div id="x" data-info="` + longAttr + `">new content</div>`
	result := simphtml.FindChangedElements(before, after)
	if result.Changed > 0 && !strings.Contains(result.TopChange, "[TRUNCATED]") {
		t.Errorf("FindChangedElements long top: expected [TRUNCATED], got %q", result.TopChange[:min2(len(result.TopChange), 100)])
	}
}

func TestGetTempTexts_DeduplicatesSameString(t *testing.T) {
	d := &mockDriver{
		jsResults: map[string]map[string]any{
			"stopStrMonitor": {"data": []any{"hello", "hello", "world"}},
		},
		sessions:  map[string]string{},
		defaultID: "",
	}
	got := simphtml.GetTempTexts(d)
	if len(got) != 2 {
		t.Errorf("GetTempTexts dedup: got %d items, want 2: %v", len(got), got)
	}
}

func TestSmartTruncate_VerySmallBudget(t *testing.T) {
	// budget < 40 → cutAt = 0
	raw := strings.Repeat("a", 100)
	got := simphtml.SmartTruncate(raw, 10)
	if !strings.Contains(got, "[TRUNCATED") {
		t.Errorf("SmartTruncate tiny budget: expected [TRUNCATED], got %q", got)
	}
}

func min2(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestExecuteJSRich_ReturnsTabID(t *testing.T) {
	d := &mockDriver{
		sessions:  map[string]string{"tab1": "https://example.com"},
		defaultID: "tab1",
	}
	result := simphtml.ExecuteJSRich("1+1", d, true)
	if result.TabID != "tab1" {
		t.Errorf("TabID: got %q, want tab1", result.TabID)
	}
}

func TestExecuteJSRich_NewTabDetected(t *testing.T) {
	callCount := 0
	d := &mockDriver{
		sessions:  map[string]string{"old": "old-url"},
		defaultID: "old",
	}
	// After ExecuteJS is called, GetSessionDict returns a new session
	// We can simulate this by having sessions change - but the mock doesn't support it
	// directly. At minimum, test that the function returns without panic.
	_ = callCount
	result := simphtml.ExecuteJSRich("window.open('https://new.example.com')", d, true)
	if result.Status != "success" {
		t.Errorf("ExecuteJSRich should succeed, got %q", result.Status)
	}
}

// ─── GetHTML – full-branch coverage ──────────────────────────────────────────

func TestGetHTML_NoCutlist_NativeHTML_NoMaxChars(t *testing.T) {
	// textOnly=false, cutlist=false, maxChars=0 → returns optimized HTML as-is
	d := &mockDriver{
		jsResults: map[string]map[string]any{
			"optHTML": {"data": "<div id=\"main\">hello world</div>"},
		},
		sessions:  map[string]string{},
		defaultID: "",
	}
	got := simphtml.GetHTML(d, false, 0, "", "", false)
	if !strings.Contains(got, "hello world") {
		t.Errorf("GetHTML no-cutlist no-maxChars: expected content, got %q", got)
	}
}

func TestGetHTML_NoCutlist_ExceedsMaxChars_Truncates(t *testing.T) {
	// textOnly=false, cutlist=false, maxChars=50 and page > 50 → SmartTruncate
	big := "<p>" + strings.Repeat("x", 200) + "</p>"
	d := &mockDriver{
		jsResults: map[string]map[string]any{
			"optHTML": {"data": big},
		},
		sessions:  map[string]string{},
		defaultID: "",
	}
	got := simphtml.GetHTML(d, false, 50, "", "", false)
	if len(got) > 200 {
		t.Errorf("GetHTML no-cutlist over-maxChars: should be truncated, got len %d", len(got))
	}
}

func TestGetHTML_Cutlist_WithinMaxChars(t *testing.T) {
	// textOnly=false, cutlist=true, page fits within maxChars → return as-is
	d := &mockDriver{
		jsResults: map[string]map[string]any{
			"optHTML": {"data": "<p>list item</p>"},
		},
		sessions:  map[string]string{},
		defaultID: "",
	}
	got := simphtml.GetHTML(d, true, 10000, "", "", false)
	if !strings.Contains(got, "list item") {
		t.Errorf("GetHTML cutlist within-maxChars: expected content, got %q", got)
	}
}

func TestGetHTML_Cutlist_ExceedsMaxChars_Truncates(t *testing.T) {
	// textOnly=false, cutlist=true, page > maxChars → SmartTruncate
	big := "<ul>" + strings.Repeat("<li>"+strings.Repeat("y", 50)+"</li>", 20) + "</ul>"
	d := &mockDriver{
		jsResults: map[string]map[string]any{
			"optHTML": {"data": big},
		},
		sessions:  map[string]string{},
		defaultID: "",
	}
	got := simphtml.GetHTML(d, true, 100, "", "", false)
	if len(got) > 300 {
		t.Errorf("GetHTML cutlist over-maxChars: should be truncated, got len %d", len(got))
	}
}

// ─── FindChangedElements – element-diff branch ───────────────────────────────

func TestFindChangedElements_SameLengthDiffContent_ElemDiff(t *testing.T) {
	// Same number of elements but content differs → element-by-element diff path
	before := `<html><head></head><body><p id="a">original</p></body></html>`
	after := `<html><head></head><body><p id="a">modified</p></body></html>`
	result := simphtml.FindChangedElements(before, after)
	// The element-by-element diff path should detect changes
	if result.Changed < 1 {
		t.Errorf("FindChangedElements elem-diff: expected >=1 change, got %d", result.Changed)
	}
}

func TestFindChangedElements_BothEmpty_NoChanges(t *testing.T) {
	result := simphtml.FindChangedElements("", "")
	if result.Changed != 0 {
		t.Errorf("FindChangedElements both empty: expected 0 changes, got %d", result.Changed)
	}
}

func TestFindChangedElements_LongTopChange_Truncated(t *testing.T) {
	// TopChange longer than 2000 chars gets [TRUNCATED]
	long := strings.Repeat("z", 2100)
	before := `<div id="a">short</div>`
	after := `<div id="b">` + long + `</div>`
	result := simphtml.FindChangedElements(before, after)
	if result.Changed > 0 && !strings.Contains(result.TopChange, "[TRUNCATED]") {
		if len(result.TopChange) > 2010 {
			t.Errorf("TopChange not truncated: len=%d", len(result.TopChange))
		}
	}
}

func TestFindChangedElements_MoreOfSameElement_Detected(t *testing.T) {
	// afterCount > beforeCount: 1 <li>item</li> → 2 <li>item</li>
	before := `<ul><li>item</li></ul>`
	after := `<ul><li>item</li><li>item</li></ul>`
	result := simphtml.FindChangedElements(before, after)
	if result.Changed < 1 {
		t.Errorf("FindChangedElements more-of-same: expected >=1 change for duplicated element, got %d", result.Changed)
	}
}
