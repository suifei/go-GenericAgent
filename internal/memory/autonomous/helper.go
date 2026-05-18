// Package autonomous provides task management utilities for autonomous operation.
// Mirrors genericagent/memory/autonomous_operation_sop/helper.py 1:1.
package autonomous

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ─────────────────────────────────────────────────────────────────────────────
// Path resolution
// ─────────────────────────────────────────────────────────────────────────────

func agentDir() string {
	// Resolve from executable location
	ex, err := os.Executable()
	if err != nil {
		ex = "."
	}
	dir := filepath.Dir(ex)
	// Walk up to find project root (contains "memory" dir)
	for i := 0; i < 5; i++ {
		if _, err := os.Stat(filepath.Join(dir, "memory")); err == nil {
			return dir
		}
		dir = filepath.Dir(dir)
	}
	return filepath.Dir(ex)
}

func tempDir() string     { return filepath.Join(agentDir(), "temp") }
func reportsDir() string  { return filepath.Join(tempDir(), "autonomous_reports") }
func historyFile() string { return filepath.Join(reportsDir(), "history.txt") }
func todoFile() string    { return filepath.Join(tempDir(), "TODO.txt") }

// ─────────────────────────────────────────────────────────────────────────────
// API
// ─────────────────────────────────────────────────────────────────────────────

// GetTodo returns the contents of TODO.txt.
func GetTodo() string {
	path := todoFile()
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Sprintf("[autonomous_task] TODO.txt 不存在，路径: %s", path)
	}
	return string(data)
}

// GetHistory returns the first n lines of history.txt.
func GetHistory(n int) string {
	path := historyFile()
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Sprintf("[autonomous_task] history.txt 不存在，路径: %s", path)
	}
	lines := strings.Split(string(data), "\n")
	if n > len(lines) {
		n = len(lines)
	}
	return strings.Join(lines[:n], "\n")
}

// SetTodo returns the absolute path of TODO.txt.
func SetTodo() string {
	return fmt.Sprintf("路径: %s", todoFile())
}

// CompleteTask performs the atomic task-completion operation:
// 1. Moves the report file to autonomous_reports/R{N}_{taskname}.md
// 2. Prepends a history line to history.txt
// 3. Returns a message instructing the agent to update TODO.
func CompleteTask(taskname, historyline, reportPath string) string {
	if strings.Contains(strings.TrimSpace(historyline), "\n") {
		return "[ERROR] historyline 必须是单行，不能包含换行符"
	}

	report, err := filepath.Abs(reportPath)
	if err != nil || func() bool { _, e := os.Stat(report); return e != nil }() {
		return fmt.Sprintf("[ERROR] 报告文件不存在: %s", reportPath)
	}

	rDir := reportsDir()
	if err := os.MkdirAll(rDir, 0o755); err != nil {
		return fmt.Sprintf("[ERROR] 创建 reports 目录失败: %v", err)
	}

	// Compute next report number
	rnum := nextReportNumber()
	safeName := regexp.MustCompile(`[<>:"/\\|?*]`).ReplaceAllString(taskname, "_")
	safeName = strings.TrimSpace(safeName)
	destName := fmt.Sprintf("R%d_%s.md", rnum, safeName)
	destPath := filepath.Join(rDir, destName)

	if err := os.Rename(report, destPath); err != nil {
		return fmt.Sprintf("[ERROR] 移动报告失败: %v", err)
	}

	// Build history line
	line := strings.TrimSpace(historyline)
	line = regexp.MustCompile(`^R\d+\s*\|\s*`).ReplaceAllString(line, "")
	line = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}\s*\|\s*`).ReplaceAllString(line, "")
	today := time.Now().Format("2006-01-02")
	line = fmt.Sprintf("R%d | %s | %s", rnum, today, line)

	// Prepend to history
	hFile := historyFile()
	existing := ""
	if data, err := os.ReadFile(hFile); err == nil {
		existing = string(data)
	}
	if err := os.WriteFile(hFile, []byte(line+"\n"+existing), 0o644); err != nil {
		// Rollback
		os.Rename(destPath, report)
		return fmt.Sprintf("[ERROR] 写入 history 失败: %v（报告已回滚）", err)
	}

	return fmt.Sprintf("✅ 完成！报告已保存: %s\n历史已记录: %s\n👉 请在 %s 中将对应任务标记为 [x] R%d，然后结束，**其他TODO下次再干**",
		destName, line, todoFile(), rnum)
}

func nextReportNumber() int {
	data, err := os.ReadFile(historyFile())
	if err != nil {
		return 1
	}
	re := regexp.MustCompile(`R(\d+)`)
	matches := re.FindAllStringSubmatch(string(data), -1)
	maxN := 0
	for _, m := range matches {
		var n int
		fmt.Sscanf(m[1], "%d", &n)
		if n > maxN {
			maxN = n
		}
	}
	return maxN + 1
}
