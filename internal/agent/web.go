package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/go-GenericAgent/go-GenericAgent/internal/llm"
	"github.com/go-GenericAgent/go-GenericAgent/internal/loop"
	"github.com/go-GenericAgent/go-GenericAgent/internal/simphtml"
	"github.com/go-GenericAgent/go-GenericAgent/internal/tmwebdriver"
)

// ─── Driver singleton ─────────────────────────────────────────────────────────

var (
	globalDriver     *tmwebdriver.TMWebDriver
	globalDriverOnce sync.Once
	globalDriverMu   sync.Mutex
)

// firstInitDriver lazily creates the TMWebDriver singleton and waits for
// at least one browser session to connect. Mirrors ga.py::first_init_driver.
func firstInitDriver() *tmwebdriver.TMWebDriver {
	globalDriverOnce.Do(func() {
		fmt.Println("[WebDriver] Initializing TMWebDriver on ws://127.0.0.1:18765 ...")
		globalDriver = tmwebdriver.New("127.0.0.1", 18765)
		fmt.Println("[WebDriver] Waiting for browser session to connect (up to 20s)...")
		for i := 0; i < 20; i++ {
			time.Sleep(time.Second)
			sessions := globalDriver.GetAllSessions()
			fmt.Printf("[WebDriver] Wait %d/20: %d session(s) connected\n", i+1, len(sessions))
			if len(sessions) > 0 {
				break
			}
		}
		sessions := globalDriver.GetAllSessions()
		if len(sessions) == 0 {
			fmt.Println("[WebDriver] WARNING: No browser sessions after 20s! Ensure Chrome/Edge extension is active and connected.")
		} else {
			fmt.Printf("[WebDriver] Ready: %d session(s). Default=%s\n", len(sessions), globalDriver.GetDefaultSessionID())
			if len(sessions) == 1 {
				time.Sleep(3 * time.Second)
			}
		}
	})
	return globalDriver
}

// getDriver returns the global TMWebDriver, initialising it on first call.
func getDriver() *tmwebdriver.TMWebDriver {
	globalDriverMu.Lock()
	defer globalDriverMu.Unlock()
	if globalDriver == nil {
		firstInitDriver()
	}
	return globalDriver
}

// ─── webScan ──────────────────────────────────────────────────────────────────

// webScan returns browser tab list and (optionally) current page HTML.
// Mirrors ga.py::web_scan.
func webScan(tabsOnly bool, switchTabID string, textOnly bool, maxLen int) map[string]any {
	d := getDriver()
	if len(d.GetAllSessions()) == 0 {
		return map[string]any{"status": "error", "msg": "没有可用的浏览器标签页，查L3记忆分析原因。"}
	}
	sessions := d.GetAllSessions()
	tabs := make([]map[string]any, 0, len(sessions))
	for _, sess := range sessions {
		tab := make(map[string]any)
		for k, v := range sess {
			if k == "connected_at" || k == "type" {
				continue
			}
			tab[k] = v
		}
		if u, ok := sess["url"].(string); ok && len(u) > 50 {
			tab["url"] = u[:50] + "..."
		}
		tabs = append(tabs, tab)
	}
	if switchTabID != "" {
		d.SetDefaultSessionID(switchTabID)
	}
	result := map[string]any{
		"status": "success",
		"metadata": map[string]any{
			"tabs_count": len(tabs),
			"tabs":       tabs,
			"active_tab": d.GetDefaultSessionID(),
		},
	}
	if !tabsOnly {
		htmlContent := simphtml.GetHTML(d, true, maxLen, "", "", textOnly)
		// B5 fix: text_only path additionally truncates to maxLen/3 — mirrors ga.py web_scan
		if textOnly {
			htmlContent = SmartFormat(htmlContent, maxLen/3, "\n\n[omitted long content]\n\n")
		}
		result["content"] = htmlContent
	}
	return result
}

// ─── webExecuteJS ─────────────────────────────────────────────────────────────

// webExecuteJS executes JS in the browser and returns the rich result as a map.
// Mirrors ga.py::web_execute_js.
func webExecuteJS(script, switchTabID string, noMonitor bool) map[string]any {
	d := getDriver()
	if len(d.GetAllSessions()) == 0 {
		return map[string]any{"status": "error", "msg": "没有可用的浏览器标签页，查L3记忆分析原因。"}
	}
	if switchTabID != "" {
		d.SetDefaultSessionID(switchTabID)
	}
	res := simphtml.ExecuteJSRich(script, d, noMonitor)
	b, _ := json.Marshal(res)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

// ─── doWebScan ────────────────────────────────────────────────────────────────

// doWebScan handles the web_scan tool.
// Mirrors ga.py::GenericAgentHandler.do_web_scan.
func (h *GenericAgentHandler) doWebScan(_ context.Context, args map[string]any, _ *llm.MockResponse, out chan<- string) (*loop.StepOutcome, error) {
	tabsOnly := getBool(args, "tabs_only", false)
	switchTabID := getString(args, "switch_tab_id", "")
	textOnly := getBool(args, "text_only", false)
	toolNum := getInt(args, "_tool_num", 1)
	if toolNum < 1 {
		toolNum = 1
	}
	maxLen := 35000 / toolNum
	result := webScan(tabsOnly, switchTabID, textOnly, maxLen)
	content := result["content"]
	delete(result, "content")
	metaBytes, _ := json.Marshal(result)
	out <- fmt.Sprintf("[Info] %s\n", string(metaBytes))
	var data string
	if content != nil {
		data = string(metaBytes) + fmt.Sprintf("\n```html\n%v\n```", content)
	} else {
		data = string(metaBytes)
	}
	nextPrompt := h.getAnchorPrompt(getInt(args, "_index", 0) > 0)
	return &loop.StepOutcome{Data: data, NextPrompt: nextPrompt}, nil
}

// ─── doWebExecuteJs ───────────────────────────────────────────────────────────

// doWebExecuteJs handles the web_execute_js tool.
// Mirrors ga.py::GenericAgentHandler.do_web_execute_js.
func (h *GenericAgentHandler) doWebExecuteJs(_ context.Context, args map[string]any, response *llm.MockResponse, out chan<- string) (*loop.StepOutcome, error) {
	script := getString(args, "script", "")
	if script == "" {
		script = h.extractCodeBlock(response, "javascript")
	}
	if script == "" {
		return &loop.StepOutcome{Data: "[Error] Script missing. Use ```javascript block or 'script' arg.", NextPrompt: "\n"}, nil
	}
	// If the argument looks like a file path, load the file instead.
	absScript := h.getAbsPath(strings.TrimSpace(script))
	if info, err := os.Stat(absScript); err == nil && !info.IsDir() {
		if data, err := os.ReadFile(absScript); err == nil {
			script = string(data)
		}
	}
	saveToFile := getString(args, "save_to_file", "")
	switchTabID := getString(args, "switch_tab_id", "")
	if switchTabID == "" {
		switchTabID = getString(args, "tab_id", "")
	}
	noMonitor := getBool(args, "no_monitor", false)
	toolNum := getInt(args, "_tool_num", 1)
	if toolNum < 1 {
		toolNum = 1
	}
	waitMS := getInt(args, "wait_ms", 0)
	if waitMS > 0 {
		time.Sleep(time.Duration(waitMS) * time.Millisecond)
	}
	result := webExecuteJS(script, switchTabID, noMonitor)
	if saveToFile != "" {
		if jsReturn, ok := result["js_return"]; ok {
			rawContent := fmt.Sprintf("%v", jsReturn)
			absPath := h.getAbsPath(saveToFile)
			result["js_return"] = SmartFormat(rawContent, 170, "...")
			if err := os.WriteFile(absPath, []byte(rawContent), 0644); err == nil {
				result["js_return"] = fmt.Sprintf("%v\n\n[已保存完整内容到 %s]", result["js_return"], absPath)
			} else {
				result["js_return"] = fmt.Sprintf("%v\n\n[保存失败，无法写入文件 %s]", result["js_return"], absPath)
			}
		}
	}
	pretty, _ := json.MarshalIndent(result, "", "  ")
	show := SmartFormat(string(pretty), 300, "...")
	out <- fmt.Sprintf("JS 执行结果:\n%s\n", show)
	maxLen := 8000 / toolNum
	b, _ := json.Marshal(result)
	data := SmartFormat(string(b), maxLen, "...")
	nextPrompt := h.getAnchorPrompt(getInt(args, "_index", 0) > 0)
	return &loop.StepOutcome{Data: data, NextPrompt: nextPrompt}, nil
}
