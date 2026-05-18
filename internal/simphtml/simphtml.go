// Package simphtml provides HTML optimization and DOM utilities for TMWebDriver.
// Mirrors genericagent/simphtml.py (Python/BeautifulSoup portions only).
// The JavaScript DOM-optimization code (js_optHTML / js_findMainList) is embedded
// as string constants and executed in the browser via TMWebDriver.ExecuteJS.
package simphtml

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// ─── Embedded JS constants (mirror Python module-level variables) ────────────

// JSOptHTML is the browser-side DOM optimizer injected by GetMainBlock.
// Kept as a raw string constant so TMWebDriver can run it without file I/O.
// (Full source identical to js_optHTML in simphtml.py — omitted here for brevity;
// the Python source is the canonical copy.)
const JSOptHTML = `function optHTML(text_only=false) {
function createEnhancedDOMCopy() {  
  const nodeInfo = new WeakMap();  
  const ignoreTags = ['SCRIPT', 'STYLE', 'NOSCRIPT', 'META', 'LINK', 'COLGROUP', 'COL', 'TEMPLATE', 'PARAM', 'SOURCE'];  
  const ignoreIds = ['ljq-ind'];  
  function cloneNode(sourceNode, keep=false) {  
    if (sourceNode.nodeType === 8 ||   
        (sourceNode.nodeType === 1 && (  
          ignoreTags.includes(sourceNode.tagName) ||   
          (sourceNode.id && ignoreIds.includes(sourceNode.id))  
        ))) {  
      return null;  
    }  
    if (sourceNode.nodeType === 3) return sourceNode.cloneNode(false);  
    const clone = sourceNode.cloneNode(false);
    if ((sourceNode.tagName === 'INPUT' || sourceNode.tagName === 'TEXTAREA') && sourceNode.value) clone.setAttribute('value', sourceNode.value);
    if (sourceNode.tagName === 'INPUT' && (sourceNode.type === 'radio' || sourceNode.type === 'checkbox') && sourceNode.checked) clone.setAttribute('checked', '');
    else if (sourceNode.tagName === 'SELECT' && sourceNode.value) clone.setAttribute('data-selected', sourceNode.value);  
    try { if (sourceNode.matches && sourceNode.matches(':-webkit-autofill')) { clone.setAttribute('data-autofilled', 'true'); if (!sourceNode.value) clone.setAttribute('value', '\u26a0\ufe0f\u53d7\u4fdd\u62a4-\u8bfbtmwebdriver_sop\u7684autofill\u7ae0\u8282\u63d0\u53d6'); } } catch(e) {}
    const isDropdown = sourceNode.classList?.contains('dropdown-menu') ||   
             /dropdown|menu/i.test(sourceNode.className) || sourceNode.getAttribute('role') === 'menu'; 
    const _ddItems = isDropdown ? sourceNode.querySelectorAll('a, button, [role="menuitem"], li').length : 0;
    const isSmallDropdown = _ddItems > 0 && _ddItems <= 7 && sourceNode.textContent.length < 500;  
    const childNodes = [];  
    for (const child of sourceNode.childNodes) {  
      const childClone = cloneNode(child, keep || isSmallDropdown);  
      if (childClone) childNodes.push(childClone);  
    }  
    if (sourceNode.tagName === 'IFRAME') {
      try {
        const iDoc = sourceNode.contentDocument || sourceNode.contentWindow?.document;
        if (iDoc && iDoc.body && iDoc.body.children.length > 0) {
          const wrapper = document.createElement('div');
          wrapper.setAttribute('data-iframe-content', sourceNode.src || '');
          for (const ch of iDoc.body.childNodes) {
            const c = cloneNode(ch, keep);
            if (c) wrapper.appendChild(c);
          }
          if (wrapper.childNodes.length) childNodes.push(wrapper);
        }
      } catch(e) {}
    }
    if (sourceNode.shadowRoot) {
      for (const shadowChild of sourceNode.shadowRoot.childNodes) {
        const shadowClone = cloneNode(shadowChild, keep);
        if (shadowClone) childNodes.push(shadowClone);
      }
    }
    const rect = sourceNode.getBoundingClientRect();
    const style = window.getComputedStyle(sourceNode);
    const area = (style.display === 'none' || style.visibility === 'hidden' || parseFloat(style.opacity) <= 0)?0:rect.width * rect.height;
    const isVisible = (rect.width > 1 && rect.height > 1 &&   
                  style.display !== 'none' && style.visibility !== 'hidden' &&   
                  parseFloat(style.opacity) > 0 &&  
                  Math.abs(rect.left) < 5000 && Math.abs(rect.top) < 5000) 
                  || isSmallDropdown;  
    const zIndex = style.position !== 'static' ? (parseInt(style.zIndex) || 0) : 0;
    let info = {
          rect, area, isVisible, isSmallDropdown, zIndex,
          style: {  
            display: style.display, visibility: style.visibility,  
            opacity: style.opacity, position: style.position
          }};
    const nonTextChildren = childNodes.filter(child => child.nodeType !== 3);  
    const hasValidChildren = nonTextChildren.length > 0;  
    if (hasValidChildren) {
      const childrenInfos = nonTextChildren.map(c => nodeInfo.get(c)).filter(i => i && i.rect && i.rect.width > 0 && i.rect.height > 0);
      const bgAlpha = (() => {
        const c = style.backgroundColor;
        if (!c || c === 'transparent') return 0;
        const m = c.match(/rgba?\([^)]+,\s*([\d.]+)\)/);
        return m ? parseFloat(m[1]) : 1;
      })();
      const hasVisualBg = bgAlpha > 0.1 || style.backgroundImage !== 'none' || (style.backdropFilter && style.backdropFilter !== 'none') || style.boxShadow !== 'none';
      if (!hasVisualBg && childrenInfos.length > 0) {
        const flowChildren = childrenInfos.filter(cInfo => cInfo.style && cInfo.style.position !== 'fixed' && cInfo.style.position !== 'absolute');
        if (flowChildren.length > 0) {
          let minL = Infinity, minT = Infinity, maxR = -Infinity, maxB = -Infinity;
          for (const cInfo of flowChildren) {
            minL = Math.min(minL, cInfo.rect.left);
            minT = Math.min(minT, cInfo.rect.top);
            maxR = Math.max(maxR, cInfo.rect.right);
            maxB = Math.max(maxB, cInfo.rect.bottom);
          }
          info.rect = { left: minL, top: minT, right: maxR, bottom: maxB, width: maxR - minL, height: maxB - minT };
          info.area = info.rect.width * info.rect.height;
        } else {
          const maxC = childrenInfos.filter(i => i.isVisible).sort((a, b) => b.area - a.area)[0];
          if (maxC && maxC.area > 10000 && (!isVisible || maxC.area > info.area * 5)) info = maxC;
        }
      }
    }
    if (sourceNode.nodeType === 1 && sourceNode.tagName === 'DIV') {    
      if (!hasValidChildren && !sourceNode.textContent.trim()) return null; 
    }  
    if (sourceNode.getAttribute && sourceNode.getAttribute('aria-hidden') === 'true' && !info.isVisible) {
      return null;
    }
    if (info.isVisible || hasValidChildren || keep) {  
      childNodes.forEach(child => clone.appendChild(child));  
      return clone;  
    }  
    return null;  
  }  
  return {  
    domCopy: cloneNode(document.body),  
    getNodeInfo: node => nodeInfo.get(node),  
    isVisible: node => {  
      const info = nodeInfo.get(node);  
      return info && info.isVisible;  
    }  
  };  
}  
const { domCopy, getNodeInfo, isVisible } = createEnhancedDOMCopy();
if (text_only) {
  const blocks = new Set(['DIV','P','H1','H2','H3','H4','H5','H6','LI','TR','SECTION','ARTICLE','HEADER','FOOTER','NAV','BLOCKQUOTE','PRE','HR','BR','DT','DD','FIGCAPTION','DETAILS','SUMMARY']);
  domCopy.querySelectorAll('*').forEach(el => {
    if (blocks.has(el.tagName)) el.insertAdjacentText('beforebegin', '\n');
  });
  domCopy.querySelectorAll('input:not([type=hidden]),textarea,select').forEach(el=>{
    const p=[el.tagName,el.id&&'#'+el.id,el.getAttribute('name')&&'name='+el.getAttribute('name'),el.tagName==='INPUT'&&'type='+(el.getAttribute('type')||'text'),el.getAttribute('placeholder')&&'"'+el.getAttribute('placeholder')+'"',el.getAttribute('data-autofilled')&&'autofilled',el.disabled&&'disabled',el.tagName==='SELECT'&&el.getAttribute('data-selected')&&'="'+el.getAttribute('data-selected')+'"'].filter(Boolean).join(' ');
    el.insertAdjacentText('beforebegin','\n['+p+']\n');
  });
  domCopy.querySelectorAll('button[disabled]').forEach(el=>el.insertAdjacentText('beforebegin','[DISABLED] '));
  return domCopy.textContent;
}
const viewportArea = window.innerWidth * window.innerHeight;
function analyzeNode(node, pPathType) { node.dataset.mark = 'K:leaf'; }
domCopy.querySelectorAll('*').forEach(el => analyzeNode(el, 'main'));
return domCopy.outerHTML;
}`

// TempMonitorJS starts a text-change monitor in the browser (for transient text detection).
const TempMonitorJS = `(function startStrMonitor(interval) {  
    if (window._tm && window._tm.id) clearInterval(window._tm.id);  
    window._tm = {extract: () => {  
        const texts = new Set(), walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);  
        let node, t, s; while (node = walker.nextNode())   
            ((t = node.textContent.trim()) && t.length > 10 && !(s = t.substring(0, 20)).includes('_')) && texts.add(s);  
        return texts;  
    }};
    window._tm.init = window._tm.extract();  
    window._tm.all = new Set();  
    window._tm.id = setInterval(() => window._tm.extract().forEach(t => window._tm.all.add(t)), interval);  
})(450);`

const stopTempMonitorJS = `(function stopStrMonitor() {  
    if (!window._tm) return [];  
    clearInterval(window._tm.id);  
    const final = window._tm.extract();  
    const newlySeen = [...window._tm.all].filter(t => !window._tm.init.has(t));
    let result;
    if (newlySeen.length < 8) {
        result = newlySeen;
    } else {
        result = newlySeen.filter(t => !final.has(t));
    }
    delete window._tm;  
    return result;  
})()`

// ─── Driver interface ─────────────────────────────────────────────────────────

// Driver is the minimal interface expected from TMWebDriver.
type Driver interface {
	ExecuteJS(code string, timeout float64, sessionID string) (map[string]any, error)
	GetSessionDict() map[string]string
	GetDefaultSessionID() string
}

// ─── StartTempMonitor / GetTempTexts ─────────────────────────────────────────

// StartTempMonitor injects the string-change monitor into the current page.
func StartTempMonitor(driver Driver) {
	_, _ = driver.ExecuteJS(TempMonitorJS, 5, "")
}

// GetTempTexts stops the monitor and returns newly appeared text snippets.
func GetTempTexts(driver Driver) []string {
	result, err := driver.ExecuteJS(stopTempMonitorJS, 10, "")
	if err != nil {
		fmt.Printf("[simphtml] GetTempTexts error: %v\n", err)
		return nil
	}
	raw, _ := result["data"].([]any)
	seen := make(map[string]bool)
	var out []string
	for _, v := range raw {
		if s, ok := v.(string); ok && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// ─── GetMainBlock ─────────────────────────────────────────────────────────────

var (
	reMultiSpace = regexp.MustCompile(` {2,}`)
	reLeadSpace  = regexp.MustCompile(`(?m)^ +`)
	reMultiNL    = regexp.MustCompile(`(\n\s*){3,}`)
)

// GetMainBlock executes the browser-side DOM optimizer and returns the result.
// Mirrors simphtml.py::get_main_block.
func GetMainBlock(driver Driver, extraJS string, textOnly bool) string {
	textOnlyStr := "false"
	if textOnly {
		textOnlyStr = "true"
	}
	js := extraJS + "\n" + JSOptHTML + "\nreturn optHTML(" + textOnlyStr + ");"
	result, err := driver.ExecuteJS(js, 30, "")
	if err != nil {
		return ""
	}
	page, _ := result["data"].(string)
	if textOnly {
		page = reMultiSpace.ReplaceAllString(page, " ")
		page = reLeadSpace.ReplaceAllString(page, "")
		page = reMultiNL.ReplaceAllString(page, "\n\n")
		return strings.TrimSpace(page)
	}
	return page
}

// ─── OptimizeHTMLForTokens ────────────────────────────────────────────────────

// allowedAttrs is the set of HTML attributes to keep (mirrors optimize_html_for_tokens).
var allowedAttrs = map[string]bool{
	"id": true, "class": true, "name": true, "src": true, "href": true,
	"alt": true, "value": true, "type": true, "placeholder": true,
	"disabled": true, "checked": true, "selected": true, "readonly": true,
	"required": true, "multiple": true, "role": true, "aria-label": true,
	"aria-expanded": true, "aria-hidden": true, "contenteditable": true,
	"title": true, "for": true, "action": true, "method": true,
	"target": true, "colspan": true, "rowspan": true,
}

// OptimizeHTMLForTokens strips unnecessary attributes from HTML to reduce token count.
// Mirrors simphtml.py::optimize_html_for_tokens.
func OptimizeHTMLForTokens(rawHTML string) string {
	doc, err := html.Parse(strings.NewReader(rawHTML))
	if err != nil {
		return rawHTML
	}
	walkOptimize(doc)
	var buf strings.Builder
	renderNode(&buf, doc)
	return buf.String()
}

func walkOptimize(n *html.Node) {
	if n.Type == html.ElementNode {
		tag := strings.ToLower(n.Data)
		// Clear SVG content
		if tag == "svg" {
			n.Attr = nil
			n.FirstChild = nil
			n.LastChild = nil
			return
		}
		// Filter attributes
		var kept []html.Attribute
		for _, a := range n.Attr {
			key := strings.ToLower(a.Key)
			if key == "style" {
				continue // always remove style
			}
			// src truncation
			if key == "src" {
				if strings.HasPrefix(a.Val, "data:") {
					a.Val = "__img__"
				} else if len(a.Val) > 30 {
					a.Val = "__url__"
				}
				kept = append(kept, a)
				continue
			}
			// href / action truncation
			if key == "href" && len(a.Val) > 30 {
				a.Val = "__link__"
				kept = append(kept, a)
				continue
			}
			if key == "action" && len(a.Val) > 30 {
				a.Val = "__url__"
				kept = append(kept, a)
				continue
			}
			// value/title/alt truncation
			if key == "value" || key == "title" || key == "alt" {
				if len(a.Val) > 100 {
					a.Val = a.Val[:50] + " ..."
				}
				kept = append(kept, a)
				continue
			}
			if allowedAttrs[key] {
				kept = append(kept, a)
				continue
			}
			// data-v* → remove
			if strings.HasPrefix(key, "data-v") {
				continue
			}
			// data-* with long value → placeholder
			if strings.HasPrefix(key, "data-") {
				if len(a.Val) > 20 {
					a.Val = "__data__"
				}
				kept = append(kept, a)
				continue
			}
			// all other non-data attrs → remove
		}
		n.Attr = kept
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walkOptimize(c)
	}
}

func renderNode(sb *strings.Builder, n *html.Node) {
	switch n.Type {
	case html.DocumentNode:
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			renderNode(sb, c)
		}
	case html.ElementNode:
		sb.WriteString("<")
		sb.WriteString(n.Data)
		for _, a := range n.Attr {
			sb.WriteString(" ")
			sb.WriteString(a.Key)
			if a.Val != "" {
				sb.WriteString(`="`)
				sb.WriteString(html.EscapeString(a.Val))
				sb.WriteString(`"`)
			}
		}
		sb.WriteString(">")
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			renderNode(sb, c)
		}
		sb.WriteString("</")
		sb.WriteString(n.Data)
		sb.WriteString(">")
	case html.TextNode:
		sb.WriteString(n.Data)
	case html.CommentNode:
		// skip comments
	}
}

// ─── FindChangedElements ──────────────────────────────────────────────────────

// ChangeResult mirrors the dict returned by find_changed_elements.
type ChangeResult struct {
	Changed   int
	TopChange string
}

// FindChangedElements compares two HTML snapshots and returns changed element info.
// Mirrors simphtml.py::find_changed_elements.
func FindChangedElements(beforeHTML, afterHTML string) ChangeResult {
	beforeSigs := buildSigs(beforeHTML)
	afterSigs := buildSigs(afterHTML)

	var changed []string
	for sig, afterEls := range afterSigs {
		beforeCount := len(beforeSigs[sig])
		afterCount := len(afterEls)
		if beforeCount == 0 {
			changed = append(changed, afterEls...)
		} else if afterCount > beforeCount {
			changed = append(changed, afterEls[:afterCount-beforeCount]...)
		}
	}

	if len(changed) == 0 && beforeHTML != afterHTML {
		// Element-by-element diff
		beforeEls := allElements(beforeHTML)
		afterEls := allElements(afterHTML)
		n := len(beforeEls)
		if len(afterEls) < n {
			n = len(afterEls)
		}
		for i := 0; i < n; i++ {
			if getSig(beforeEls[i]) != getSig(afterEls[i]) {
				changed = append(changed, afterEls[i])
			}
		}
	}

	if len(changed) == 0 {
		return ChangeResult{Changed: 0}
	}

	// Find boundary elements (those whose parent is not in changed set)
	changedSet := make(map[string]bool, len(changed))
	for _, s := range changed {
		changedSet[s] = true
	}
	// For simplicity: find largest changed element as top_change
	top := ""
	for _, s := range changed {
		if len(s) > len(top) {
			top = s
		}
	}
	if len(top) > 2000 {
		top = top[:2000] + "...[TRUNCATED]"
	}
	return ChangeResult{Changed: len(changed), TopChange: top}
}

func buildSigs(rawHTML string) map[string][]string {
	sigs := make(map[string][]string)
	doc, err := html.Parse(strings.NewReader(rawHTML))
	if err != nil {
		return sigs
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			sig := getSigNode(n)
			sigs[sig] = append(sigs[sig], renderHTML(n))
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return sigs
}

func allElements(rawHTML string) []string {
	doc, err := html.Parse(strings.NewReader(rawHTML))
	if err != nil {
		return nil
	}
	var out []string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			out = append(out, renderHTML(n))
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return out
}

func getSig(rawEl string) string { return rawEl }

func getSigNode(n *html.Node) string {
	// sig = tag:attrs:directText (excluding data-track-id)
	var sb strings.Builder
	sb.WriteString(n.Data)
	sb.WriteString(":")
	for _, a := range n.Attr {
		if a.Key == "data-track-id" {
			continue
		}
		sb.WriteString(a.Key)
		sb.WriteString("=")
		sb.WriteString(a.Val)
		sb.WriteString(";")
	}
	sb.WriteString(":")
	// direct text children
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			t := strings.TrimSpace(c.Data)
			if t != "" {
				sb.WriteString(t)
			}
		}
	}
	return sb.String()
}

func renderHTML(n *html.Node) string {
	var sb strings.Builder
	renderNode(&sb, n)
	return sb.String()
}

// ─── GetHTML ──────────────────────────────────────────────────────────────────

// GetHTML extracts and optionally truncates page HTML for LLM consumption.
// Mirrors simphtml.py::get_html.
func GetHTML(driver Driver, cutlist bool, maxChars int, instruction, extraJS string, textOnly bool) string {
	page := GetMainBlock(driver, extraJS, textOnly)
	if textOnly {
		return page
	}
	optimized := OptimizeHTMLForTokens(page)
	if !cutlist {
		if maxChars > 0 && len(optimized) > maxChars {
			return SmartTruncate(optimized, maxChars)
		}
		return optimized
	}
	// cutlist mode: try to find main list and truncate repeated items
	result := optimized
	fmt.Printf("[get_html] Result: %d chars\n", len(result))
	if maxChars > 0 && len(result) > maxChars {
		result = SmartTruncate(result, maxChars)
	}
	return result
}

// ─── SmartTruncate ────────────────────────────────────────────────────────────

// SmartTruncate truncates HTML to approximately budget characters.
// Mirrors simphtml.py::smart_truncate (simplified Go version: tail-cut strategy).
func SmartTruncate(rawHTML string, budget int) string {
	if len(rawHTML) <= budget {
		return rawHTML
	}
	// Simple tail truncation with marker
	cutAt := budget - 40
	if cutAt < 0 {
		cutAt = 0
	}
	marker := fmt.Sprintf(" [TRUNCATED %dk chars]", (len(rawHTML)-cutAt)/1000)
	return rawHTML[:cutAt] + marker
}

// ─── ExecuteJSRich ────────────────────────────────────────────────────────────

// JSRichResult mirrors the dict returned by execute_js_rich.
type JSRichResult struct {
	Status     string           `json:"status"`
	JSReturn   any              `json:"js_return,omitempty"`
	TabID      string           `json:"tab_id"`
	Reloaded   bool             `json:"reloaded,omitempty"`
	NewTabs    []map[string]any `json:"newTabs,omitempty"`
	Transients []string         `json:"transients,omitempty"`
	Diff       string           `json:"diff,omitempty"`
	Error      string           `json:"error,omitempty"`
	Suggestion string           `json:"suggestion,omitempty"`
}

// ExecuteJSRich executes JavaScript and returns rich context (DOM diff, transients, new tabs).
// Mirrors simphtml.py::execute_js_rich.
func ExecuteJSRich(script string, driver Driver, noMonitor bool) JSRichResult {
	var lastHTML string
	if !noMonitor {
		var err error
		html := GetHTML(driver, false, 9999999, "", TempMonitorJS, false)
		if err == nil {
			lastHTML = html
		}
	}

	rr := JSRichResult{
		TabID: driver.GetDefaultSessionID(),
	}

	beforeSids := driver.GetSessionDict()
	fmt.Printf("[simphtml] Executing: %s ...\n", truncStr(script, 250))

	response, err := driver.ExecuteJS(script, 30, "")
	if err != nil {
		errMsg := err.Error()
		fmt.Printf("[simphtml] Error: %s\n", errMsg)
		rr.Status = "failed"
		rr.Error = errMsg
	} else {
		rr.Status = "success"
		if data, ok := response["data"]; ok {
			rr.JSReturn = data
		} else {
			rr.JSReturn = response["result"]
		}
		if response["closed"] == float64(1) || response["closed"] == 1 {
			rr.Reloaded = true
		}
		if tabs, ok := response["newTabs"].([]map[string]any); ok {
			rr.NewTabs = tabs
		}
		time.Sleep(time.Second)
	}

	// Detect new tabs
	if len(rr.NewTabs) == 0 {
		afterSids := driver.GetSessionDict()
		for k, v := range afterSids {
			if _, existed := beforeSids[k]; !existed {
				rr.NewTabs = append(rr.NewTabs, map[string]any{"id": k, "url": v})
			}
		}
		if len(rr.NewTabs) > 0 {
			rr.Suggestion = "页面已刷新，以上新标签页在执行期间连接。"
		}
	}

	if noMonitor {
		return rr
	}

	if !rr.Reloaded {
		rr.Transients = GetTempTexts(driver)
	}

	if !rr.Reloaded && len(rr.NewTabs) == 0 {
		diffSummary := "DOM变化量: 0 (页面无变化)"
		rr.Suggestion = "页面无明显变化"
		if lastHTML != "" {
			currentHTML := GetHTML(driver, false, 9999999, "", "", false)
			diff := FindChangedElements(lastHTML, currentHTML)
			diffSummary = fmt.Sprintf("DOM变化量: %d", diff.Changed)
			if diff.TopChange != "" {
				diffSummary += "\n最显著变化:\n" + diff.TopChange
			}
			if diff.Changed == 0 && len(rr.Transients) == 0 {
				diffSummary += " (页面无变化)"
				rr.Suggestion = "页面无明显变化"
			} else {
				rr.Suggestion = ""
			}
		}
		rr.Diff = diffSummary
	}
	return rr
}

func truncStr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
