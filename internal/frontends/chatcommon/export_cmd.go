// Package chatcommon implements /export command.
// Mirrors genericagent/frontends/export_cmd.py.
package chatcommon

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var backtickRE = regexp.MustCompile("`+")

// WrapForClipboard wraps text in a Markdown code fence that survives nested fences.
// Mirrors export_cmd.py::wrap_for_clipboard.
func WrapForClipboard(text, language string) string {
	longest := 0
	for _, m := range backtickRE.FindAllString(text, -1) {
		if len(m) > longest {
			longest = len(m)
		}
	}
	n := 3
	if longest+1 > n {
		n = longest + 1
	}
	fence := strings.Repeat("`", n)
	return fmt.Sprintf("%s%s\n%s\n%s", fence, language, text, fence)
}

// LastAssistantText reads the last assistant text reply from the log at logPath.
// Returns empty string if nothing is available.
// Mirrors export_cmd.py::last_assistant_text.
func LastAssistantText(logPath string, hasHistory bool) string {
	if !hasHistory {
		return ""
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		return ""
	}
	pairs := parsePairs(string(data))
	if len(pairs) == 0 {
		return ""
	}
	return assistantText(pairs[len(pairs)-1].response)
}

// assistantText extracts only text blocks from a serialized Response block.
func assistantText(responseBody string) string {
	// Try to parse as JSON array of content blocks
	// Responses may be plain text or JSON-encoded block array
	if strings.HasPrefix(strings.TrimSpace(responseBody), "[") {
		// It's a JSON content-block array
		// For simplicity, extract text="..." values via regex
		textRE := regexp.MustCompile(`"text"\s*:\s*"((?:[^"\\]|\\.)*)`)
		var parts []string
		for _, m := range textRE.FindAllStringSubmatch(responseBody, -1) {
			t := strings.ReplaceAll(m[1], `\n`, "\n")
			t = strings.ReplaceAll(t, `\"`, `"`)
			if strings.TrimSpace(t) != "" {
				parts = append(parts, t)
			}
		}
		return strings.Join(parts, "\n")
	}
	return strings.TrimSpace(responseBody)
}

// ExportToTemp writes text to <scriptDir>/temp/<name>.md and returns the full path.
// Mirrors export_cmd.py::export_to_temp.
func ExportToTemp(scriptDir, text, name string) (string, error) {
	tempDir := filepath.Join(scriptDir, "temp")
	if err := os.MkdirAll(tempDir, 0o755); err != nil {
		return "", err
	}
	safe := filepath.Base(strings.TrimSpace(name))
	if safe == "" || safe == "." {
		safe = fmt.Sprintf("export_%s", time.Now().Format("20060102_150405"))
	}
	if filepath.Ext(safe) == "" {
		safe += ".md"
	}
	path := filepath.Join(tempDir, safe)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		return "", err
	}
	return path, nil
}
