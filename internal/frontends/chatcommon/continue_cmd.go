// Package chatcommon implements /continue session restore command.
// Mirrors genericagent/frontends/continue_cmd.py.
package chatcommon

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	logGlob      = filepath.Join("temp", "model_responses", "model_responses_*.txt")
	summaryRE    = regexp.MustCompile(`(?s)<summary>\s*(.*?)\s*</summary>`)
	historyTagRE = regexp.MustCompile(`(?s)<history>(.*?)</history>`)
	userLineRE   = regexp.MustCompile(`\[USER\]:\s*(.+?)(?:\\n|<)`)
)

// ContinueSession represents a discovered past session.
type ContinueSession struct {
	Path    string
	Mtime   time.Time
	Preview string
	Rounds  int
}

// ListContinueSessions returns sessions sorted newest-first from the given scriptDir.
func ListContinueSessions(scriptDir, excludeSuffix string) []ContinueSession {
	dir := filepath.Join(scriptDir, "temp", "model_responses")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	var out []ContinueSession
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasPrefix(name, "model_responses_") || !strings.HasSuffix(name, ".txt") {
			continue
		}
		if excludeSuffix != "" && strings.HasSuffix(name, excludeSuffix) {
			continue
		}
		full := filepath.Join(dir, name)
		data, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		pairs := parsePairs(string(data))
		if len(pairs) == 0 {
			continue
		}
		fi, _ := e.Info()
		mtime := fi.ModTime()
		out = append(out, ContinueSession{
			Path:    full,
			Mtime:   mtime,
			Preview: previewText(pairs),
			Rounds:  len(pairs),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Mtime.After(out[j].Mtime) })
	return out
}

// ContinueListText builds the markdown listing for /continue (show recent sessions).
func ContinueListText(scriptDir string) string {
	sessions := ListContinueSessions(scriptDir, "")
	if len(sessions) == 0 {
		return "没有找到可恢复的历史会话。"
	}
	var sb strings.Builder
	sb.WriteString("**历史会话列表**（输入编号恢复）：\n\n")
	for i, s := range sessions {
		rel := relTime(s.Mtime)
		preview := s.Preview
		if len(preview) > 80 {
			preview = preview[:80] + "…"
		}
		sb.WriteString(fmt.Sprintf("%d. `%s` · %d轮 · %s\n   > %s\n\n",
			i+1, filepath.Base(s.Path), s.Rounds, rel, preview))
		if i >= 9 {
			break
		}
	}
	return sb.String()
}

type msgPair struct{ prompt, response string }

// parsePairs splits the model_responses log into (prompt,response) pairs.
// Uses a line-by-line scan instead of a lookahead regex (RE2 doesn't support lookaheads).
func parsePairs(content string) []msgPair {
	type block struct{ label, body string }
	var blocks []block
	var curLabel, curBody strings.Builder
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, "=== ") {
			if curLabel.Len() > 0 {
				blocks = append(blocks, block{curLabel.String(), strings.TrimSpace(curBody.String())})
			}
			curLabel.Reset()
			curBody.Reset()
			// extract label between === ... ===
			s := line[4:]
			if idx := strings.Index(s, " ==="); idx >= 0 {
				label := s[:idx]
				if label == "Prompt" || label == "Response" {
					curLabel.WriteString(label)
				}
			}
		} else if curLabel.Len() > 0 {
			curBody.WriteString(line)
			curBody.WriteByte('\n')
		}
	}
	if curLabel.Len() > 0 {
		blocks = append(blocks, block{curLabel.String(), strings.TrimSpace(curBody.String())})
	}
	var out []msgPair
	var pending string
	for _, b := range blocks {
		if b.label == "Prompt" {
			pending = b.body
		} else if b.label == "Response" && pending != "" {
			out = append(out, msgPair{pending, b.body})
			pending = ""
		}
	}
	return out
}

func firstUserText(pairs []msgPair) string {
	for _, p := range pairs {
		var msg map[string]any
		if err := json.Unmarshal([]byte(p.prompt), &msg); err != nil {
			continue
		}
		if content, ok := msg["content"].([]any); ok {
			for _, c := range content {
				if blk, ok := c.(map[string]any); ok && blk["type"] == "text" {
					t := strings.TrimSpace(fmt.Sprint(blk["text"]))
					if t != "" && !strings.Contains(t, "<history>") && !strings.HasPrefix(t, "### [WORKING MEMORY]") {
						return t
					}
				}
			}
		}
	}
	return ""
}

func lastSummary(pairs []msgPair) string {
	for i := len(pairs) - 1; i >= 0; i-- {
		m := summaryRE.FindStringSubmatch(pairs[i].response)
		if m != nil && strings.TrimSpace(m[1]) != "" {
			return strings.TrimSpace(m[1])
		}
	}
	return ""
}

func previewText(pairs []msgPair) string {
	if s := lastSummary(pairs); s != "" {
		return s
	}
	return firstUserText(pairs)
}

func relTime(t time.Time) string {
	d := time.Since(t)
	secs := int(d.Seconds())
	if secs < 60 {
		return fmt.Sprintf("%d秒前", secs)
	}
	if secs < 3600 {
		return fmt.Sprintf("%d分前", secs/60)
	}
	if secs < 86400 {
		return fmt.Sprintf("%d小时前", secs/3600)
	}
	return fmt.Sprintf("%d天前", secs/86400)
}
