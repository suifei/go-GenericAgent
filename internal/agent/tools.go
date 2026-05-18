package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// ─────────────────────────────────────────────────────────────────────────────
// CodeRunResult / CodeRun
// ─────────────────────────────────────────────────────────────────────────────

// CodeRunResult is the return value of CodeRun.
type CodeRunResult struct {
	Status   string `json:"status"`
	Stdout   string `json:"stdout"`
	ExitCode int    `json:"exit_code"`
	Msg      string `json:"msg,omitempty"`
}

// CodeRun executes a code snippet (python, powershell, or bash).
// Streams output to out, returns the result.
// Mirrors ga.py::code_run.
func CodeRun(ctx context.Context, code, codeType string, timeout int, cwd, codeCWD string, stopSignal <-chan struct{}, maxLen int, out chan<- string) (*CodeRunResult, error) {
	if timeout <= 0 {
		timeout = 60
	}
	if cwd == "" {
		cwd = filepath.Join(ScriptDir(), "temp")
	}
	if codeCWD == "" {
		codeCWD = filepath.Join(ScriptDir(), "temp")
	}
	preview := code
	if len(preview) > 60 {
		preview = strings.ReplaceAll(preview[:60], "\n", " ") + "..."
	}
	out <- fmt.Sprintf("[Action] Running %s in %s: %s\n", codeType, filepath.Base(cwd), strings.TrimSpace(preview))

	var cmdObj *exec.Cmd
	var tmpPath string

	switch codeType {
	case "python", "py":
		tmpFile, err := os.CreateTemp(codeCWD, "*.ai.py")
		if err != nil {
			return &CodeRunResult{Status: "error", Msg: err.Error()}, nil
		}
		tmpPath = tmpFile.Name()
		defer os.Remove(tmpPath)

		crHeader := filepath.Join(ScriptDir(), "assets", "code_run_header.py")
		if data, err := os.ReadFile(crHeader); err == nil {
			tmpFile.Write(data)
		}
		tmpFile.WriteString(code)
		tmpFile.Close()

		pythonExe := "python3"
		if runtime.GOOS == "windows" {
			pythonExe = "python"
		}
		cmdObj = exec.CommandContext(ctx, pythonExe, "-X", "utf8", "-u", tmpPath)
	case "powershell", "ps1", "pwsh":
		if runtime.GOOS == "windows" {
			tmpFile, err := os.CreateTemp(codeCWD, "*.ai.ps1")
			if err != nil {
				return &CodeRunResult{Status: "error", Msg: err.Error()}, nil
			}
			tmpPath = tmpFile.Name()
			defer os.Remove(tmpPath)
			// UTF-8 BOM so PowerShell 5.1 reads the file as UTF-8
			tmpFile.Write([]byte{0xEF, 0xBB, 0xBF})
			// Set output + request encoding to UTF-8 before running user code
			tmpFile.WriteString("[Console]::OutputEncoding = [System.Text.Encoding]::UTF8\n$OutputEncoding = [System.Text.Encoding]::UTF8\n")
			tmpFile.WriteString(code)
			tmpFile.Close()
			cmdObj = exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-File", tmpPath)
		} else {
			cmdObj = exec.CommandContext(ctx, "bash", "-c", code)
		}
	case "bash", "sh", "shell":
		cmdObj = exec.CommandContext(ctx, "bash", "-c", code)
	default:
		return &CodeRunResult{Status: "error", Msg: "unsupported code type: " + codeType}, nil
	}

	cmdObj.Dir = cwd
	pr, pw := io.Pipe()
	cmdObj.Stdout = pw
	cmdObj.Stderr = pw

	if err := cmdObj.Start(); err != nil {
		pw.Close()
		return &CodeRunResult{Status: "error", Msg: err.Error()}, nil
	}

	var (
		fullOutput strings.Builder
		mu         sync.Mutex
		readDone   = make(chan struct{})
	)

	go func() {
		defer close(readDone)
		scanner := bufio.NewScanner(pr)
		scanner.Buffer(make([]byte, 256*1024), 256*1024)
		for scanner.Scan() {
			line := scanner.Text() + "\n"
			mu.Lock()
			fullOutput.WriteString(line)
			mu.Unlock()
		}
	}()

	timer := time.NewTimer(time.Duration(timeout) * time.Second)
	defer timer.Stop()

	exitCh := make(chan error, 1)
	go func() {
		err := cmdObj.Wait()
		pw.Close()
		exitCh <- err
	}()

	var timedOut, stopped bool
	select {
	case <-exitCh:
	case <-timer.C:
		timedOut = true
		cmdObj.Process.Kill()
		<-exitCh
	case <-stopSignal:
		stopped = true
		cmdObj.Process.Kill()
		<-exitCh
	case <-ctx.Done():
		stopped = true
		cmdObj.Process.Kill()
		<-exitCh
	}
	<-readDone

	if timedOut {
		mu.Lock()
		fullOutput.WriteString("\n[Timeout Error] 超时强制终止")
		mu.Unlock()
	}
	if stopped {
		mu.Lock()
		fullOutput.WriteString("\n[Stopped] 用户强制终止")
		mu.Unlock()
	}

	exitCode := 0
	if cmdObj.ProcessState != nil {
		exitCode = cmdObj.ProcessState.ExitCode()
	}

	stdoutStr := fullOutput.String()
	status := "success"
	icon := "✅"
	if exitCode != 0 {
		status = "error"
		icon = "❌"
	}
	if timedOut || stopped {
		icon = "⏳"
		status = "error"
		exitCode = -1
	}

	snippet := SmartFormat(stdoutStr, 600, "\n\n[omitted long output]\n\n")
	out <- fmt.Sprintf("[Status] %s Exit Code: %d\n[Stdout]\n%s\n", icon, exitCode, snippet)

	longStdout := SmartFormat(stdoutStr, maxLen, "\n\n[omitted long output]\n\n")
	return &CodeRunResult{Status: status, Stdout: longStdout, ExitCode: exitCode}, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// FilePatch
// ─────────────────────────────────────────────────────────────────────────────

// FilePatch replaces a unique occurrence of oldContent with newContent.
// Mirrors ga.py::file_patch.
func FilePatch(path, oldContent, newContent string) map[string]any {
	path = filepath.Clean(path)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return map[string]any{"status": "error", "msg": "文件不存在"}
	}
	if oldContent == "" {
		return map[string]any{"status": "error", "msg": "old_content 为空，请确认 arguments"}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return map[string]any{"status": "error", "msg": err.Error()}
	}
	fullText := string(data)
	count := strings.Count(fullText, oldContent)
	if count == 0 {
		return map[string]any{"status": "error", "msg": "未找到匹配的旧文本块，建议：先用 file_read 确认当前内容，再分小段进行 patch。若多次失败则询问用户，严禁自行使用 overwrite 或代码替换。"}
	}
	if count > 1 {
		return map[string]any{"status": "error", "msg": fmt.Sprintf("找到 %d 处匹配，无法确定唯一位置。请提供更长、更具体的旧文本块以确保唯一性。", count)}
	}
	updated := strings.Replace(fullText, oldContent, newContent, 1)
	if err := os.WriteFile(path, []byte(updated), 0o644); err != nil {
		return map[string]any{"status": "error", "msg": err.Error()}
	}
	return map[string]any{"status": "success", "msg": "文件局部修改成功"}
}

// ─────────────────────────────────────────────────────────────────────────────
// FileRead
// ─────────────────────────────────────────────────────────────────────────────

var readDirsStore = struct {
	mu   sync.Mutex
	dirs map[string]bool
}{dirs: make(map[string]bool)}

// FileRead reads file content with optional line number / keyword filtering.
// Mirrors ga.py::file_read.
func FileRead(path string, start, count int, keyword string, showLineNos bool) string {
	if start < 1 {
		start = 1
	}
	if count <= 0 {
		count = 200
	}
	f, err := os.Open(path)
	if err != nil {
		return fileReadError(path)
	}
	defer f.Close()

	readDirsStore.mu.Lock()
	readDirsStore.dirs[filepath.Dir(filepath.Clean(path))] = true
	readDirsStore.mu.Unlock()

	type lineEntry struct {
		no   int
		text string
	}

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	var all []lineEntry
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		if lineNo >= start {
			all = append(all, lineEntry{lineNo, scanner.Text()})
		}
	}

	var res []lineEntry
	if keyword != "" {
		kl := strings.ToLower(keyword)
		var before []lineEntry
		found := false
		beforeMax := count / 3
		if beforeMax < 1 {
			beforeMax = 1
		}
		for i, e := range all {
			if strings.Contains(strings.ToLower(e.text), kl) {
				afterEnd := i + count - len(before)
				if afterEnd > len(all) {
					afterEnd = len(all)
				}
				res = append(before, all[i:afterEnd]...)
				found = true
				break
			}
			before = append(before, e)
			if len(before) > beforeMax {
				before = before[1:]
			}
		}
		if !found {
			return fmt.Sprintf("Keyword '%s' not found after line %d. Falling back to content from line %d:\n\n%s",
				keyword, start, start, FileRead(path, start, count, "", showLineNos))
		}
	} else {
		if count > len(all) {
			count = len(all)
		}
		res = all[:count]
	}

	const lMAX = 8000
	const truncTag = " ... [TRUNCATED]"
	var lines []string
	for _, e := range res {
		text := e.text
		if !utf8.ValidString(text) {
			text = strings.ToValidUTF8(text, "?")
		}
		if len(text) > lMAX {
			text = text[:lMAX] + truncTag
		}
		if showLineNos {
			lines = append(lines, fmt.Sprintf("%d|%s", e.no, text))
		} else {
			lines = append(lines, text)
		}
	}

	totalLines := lineNo
	partial := totalLines > len(res)
	result := strings.Join(lines, "\n")
	if showLineNos {
		totalTag := fmt.Sprintf("[FILE] %d lines", totalLines)
		if partial {
			totalTag += fmt.Sprintf(" | PARTIAL showing %d; assess need for more", len(res))
		}
		result = totalTag + "\n" + result
	} else if partial {
		result += fmt.Sprintf("\n\n[FILE PARTIAL: showing %d/%d lines; assess need for more]", len(res), totalLines)
	}
	return result
}

func fileReadError(path string) string {
	msg := fmt.Sprintf("Error: File not found: %s", path)
	tgt := strings.ToLower(filepath.Base(path))
	parentDir := filepath.Dir(filepath.Dir(filepath.Clean(path)))

	readDirsStore.mu.Lock()
	var searchDirs []string
	searchDirs = append(searchDirs, parentDir)
	for d := range readDirsStore.dirs {
		if d != parentDir {
			searchDirs = append(searchDirs, d)
		}
	}
	readDirsStore.mu.Unlock()

	type cand struct {
		score float64
		path  string
	}
	var cands []cand
	for _, base := range searchDirs {
		scanFilesHelper(base, 2, func(name, p string) {
			sc := stringSimilarity(tgt, strings.ToLower(name))
			if sc > 0.3 {
				cands = append(cands, cand{sc, p})
			}
		})
		if len(cands) > 100 {
			break
		}
	}
	if len(cands) > 5 {
		cands = cands[:5]
	}
	if len(cands) > 0 {
		msg += "\n\nDid you mean:\n"
		for _, c := range cands {
			msg += fmt.Sprintf("  %s  (%.0f%%)\n", c.path, c.score*100)
		}
	}
	return msg
}

func scanFilesHelper(base string, depth int, fn func(name, path string)) {
	entries, err := os.ReadDir(base)
	if err != nil {
		return
	}
	for _, e := range entries {
		p := filepath.Join(base, e.Name())
		if e.IsDir() {
			if depth > 0 {
				scanFilesHelper(p, depth-1, fn)
			}
		} else {
			fn(e.Name(), p)
		}
	}
}

func stringSimilarity(a, b string) float64 {
	if a == b {
		return 1.0
	}
	ra, rb := []rune(a), []rune(b)
	la, lb := len(ra), len(rb)
	if la == 0 || lb == 0 {
		return 0
	}
	dp := make([][]int, la+1)
	for i := range dp {
		dp[i] = make([]int, lb+1)
		dp[i][0] = i
	}
	for j := range dp[0] {
		dp[0][j] = j
	}
	for i := 1; i <= la; i++ {
		for j := 1; j <= lb; j++ {
			if ra[i-1] == rb[j-1] {
				dp[i][j] = dp[i-1][j-1]
			} else {
				m := dp[i-1][j]
				if dp[i][j-1] < m {
					m = dp[i][j-1]
				}
				if dp[i-1][j-1] < m {
					m = dp[i-1][j-1]
				}
				dp[i][j] = m + 1
			}
		}
	}
	maxL := la
	if lb > maxL {
		maxL = lb
	}
	return 1.0 - float64(dp[la][lb])/float64(maxL)
}

// ─────────────────────────────────────────────────────────────────────────────
// GetGlobalMemory
// ─────────────────────────────────────────────────────────────────────────────

// GetGlobalMemory reads global memory insight and returns it as a prompt section.
// Mirrors ga.py::get_global_memory.
func GetGlobalMemory() string {
	prompt := "\n"
	sd := ScriptDir()
	suffix := ""
	if os.Getenv("GA_LANG") == "en" {
		suffix = "_en"
	}
	insightPath := filepath.Join(sd, "memory", "global_mem_insight.txt")
	structPath := filepath.Join(sd, "assets", fmt.Sprintf("insight_fixed_structure%s.txt", suffix))
	insight, err1 := os.ReadFile(insightPath)
	structure, err2 := os.ReadFile(structPath)
	if err1 != nil || err2 != nil {
		return prompt
	}
	prompt += fmt.Sprintf("cwd = %s (./)\n", filepath.Join(sd, "temp"))
	prompt += "\n[Memory] (../memory)\n"
	prompt += string(structure) + "\n../memory/global_mem_insight.txt:\n"
	prompt += string(insight) + "\n"
	return prompt
}

// ─────────────────────────────────────────────────────────────────────────────
// Utilities
// ─────────────────────────────────────────────────────────────────────────────

// SmartFormat truncates data if too long, inserting omitStr in the middle.
// Mirrors ga.py::smart_format.
func SmartFormat(data string, maxStrLen int, omitStr string) string {
	if len(data) < maxStrLen+len(omitStr)*2 {
		return data
	}
	half := maxStrLen / 2
	if half < 1 {
		half = 1
	}
	return data[:half] + omitStr + data[len(data)-half:]
}

// FormatError returns a concise error string.
// Mirrors ga.py::format_error.
func FormatError(err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprintf("%T: %v", err, err)
}

// ConsumeFile reads and removes a file if it exists.
// Mirrors ga.py::consume_file.
func ConsumeFile(dir, file string) (string, bool) {
	if dir == "" {
		return "", false
	}
	p := filepath.Join(dir, file)
	data, err := os.ReadFile(p)
	if err != nil {
		return "", false
	}
	_ = os.Remove(p)
	return string(data), true
}

// ExpandFileRefs expands {{file:path:start:end}} references in text.
// Mirrors ga.py::expand_file_refs.
func ExpandFileRefs(text, baseDir string) (string, error) {
	if baseDir == "" {
		var err error
		baseDir, err = os.Getwd()
		if err != nil {
			baseDir = "."
		}
	}
	re := regexp.MustCompile(`\{\{file:(.+?):(\d+):(\d+)\}\}`)
	var expandErr error
	result := re.ReplaceAllStringFunc(text, func(match string) string {
		if expandErr != nil {
			return match
		}
		sub := re.FindStringSubmatch(match)
		if len(sub) < 4 {
			return match
		}
		p := filepath.Join(baseDir, sub[1])
		var start, end int
		fmt.Sscanf(sub[2], "%d", &start)
		fmt.Sscanf(sub[3], "%d", &end)
		f, err := os.Open(p)
		if err != nil {
			expandErr = fmt.Errorf("引用文件不存在: %s", p)
			return match
		}
		defer f.Close()
		var lines []string
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			lines = append(lines, scanner.Text())
		}
		if start < 1 || end > len(lines) || start > end {
			expandErr = fmt.Errorf("行号越界: %s 共%d行, 请求%d-%d", p, len(lines), start, end)
			return match
		}
		return strings.Join(lines[start-1:end], "\n")
	})
	if expandErr != nil {
		return "", expandErr
	}
	return result, nil
}

// LogMemoryAccess logs a file access to the memory stats file.
// Mirrors ga.py::log_memory_access.
func LogMemoryAccess(path string) {
	if !strings.Contains(path, "memory") {
		return
	}
	statsFile := filepath.Join(ScriptDir(), "memory", "file_access_stats.json")
	var stats map[string]map[string]any
	if data, err := os.ReadFile(statsFile); err == nil {
		json.Unmarshal(data, &stats)
	}
	if stats == nil {
		stats = make(map[string]map[string]any)
	}
	fname := filepath.Base(path)
	entry := stats[fname]
	if entry == nil {
		entry = map[string]any{}
	}
	cnt, _ := entry["count"].(float64)
	entry["count"] = cnt + 1
	entry["last"] = time.Now().Format("2006-01-02")
	stats[fname] = entry
	if bs, err := json.MarshalIndent(stats, "", "  "); err == nil {
		_ = os.WriteFile(statsFile, bs, 0o644)
	}
}

// ScriptDir returns the project root directory (where memory/ exists).
func ScriptDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	dir := filepath.Dir(exe)
	for i := 0; i < 6; i++ {
		if _, err := os.Stat(filepath.Join(dir, "memory")); err == nil {
			return dir
		}
		dir = filepath.Dir(dir)
	}
	return filepath.Dir(exe)
}
