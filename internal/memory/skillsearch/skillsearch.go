// Package skillsearch is an HTTP API client for the skill search service.
// Mirrors genericagent/memory/skill_search/skill_search/engine.py.
package skillsearch

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

const DefaultAPIURL = "http://www.fudankw.cn:58787"

// ── Data models ──────────────────────────────────────────────────────────────

// SkillIndex mirrors the SkillIndex dataclass.
type SkillIndex struct {
	Key                 string   `json:"key"`
	Name                string   `json:"name"`
	Description         string   `json:"description"`
	OneLineSummary      string   `json:"one_line_summary"`
	Category            string   `json:"category"`
	Tags                []string `json:"tags"`
	Language            string   `json:"language"`
	OS                  []string `json:"os"`
	Shell               []string `json:"shell"`
	Runtimes            []string `json:"runtimes"`
	Tools               []string `json:"tools"`
	Services            []string `json:"services"`
	NeedsToolCalling    bool     `json:"needs_tool_calling"`
	NeedsReasoning      bool     `json:"needs_reasoning"`
	MinContextWindow    string   `json:"min_context_window"`
	DecayRisk           string   `json:"decay_risk"`
	Clarity             int      `json:"clarity"`
	Completeness        int      `json:"completeness"`
	Actionability       int      `json:"actionability"`
	AutonomousSafe      bool     `json:"autonomous_safe"`
	BlastRadius         string   `json:"blast_radius"`
	RequiresCredentials bool     `json:"requires_credentials"`
	DataExposure        string   `json:"data_exposure"`
	EffectScope         string   `json:"effect_scope"`
	Form                string   `json:"form"`
	EstimatedTokens     string   `json:"estimated_tokens"`
	Capabilities        []string `json:"capabilities"`
	GithubStars         int      `json:"github_stars"`
	GithubURL           string   `json:"github_url"`
}

// QualityScore mirrors the quality_score property.
func (s SkillIndex) QualityScore() float64 {
	return float64(s.Clarity)*0.3 + float64(s.Completeness)*0.3 + float64(s.Actionability)*0.4
}

// SearchResult mirrors the SearchResult dataclass.
type SearchResult struct {
	Skill        SkillIndex `json:"skill"`
	Relevance    float64    `json:"relevance"`
	Quality      float64    `json:"quality"`
	FinalScore   float64    `json:"final_score"`
	MatchReasons []string   `json:"match_reasons"`
	Warnings     []string   `json:"warnings"`
}

// Environment mirrors the dict returned by detect_environment().
type Environment struct {
	OS       string   `json:"os"`
	Shell    string   `json:"shell"`
	Runtimes []string `json:"runtimes"`
	Tools    []string `json:"tools"`
	Model    struct {
		ToolCalling   bool   `json:"tool_calling"`
		Reasoning     bool   `json:"reasoning"`
		ContextWindow string `json:"context_window"`
	} `json:"model"`
}

// SkillSearchError mirrors SkillSearchError.
type SkillSearchError struct {
	Msg string
}

func (e *SkillSearchError) Error() string { return e.Msg }

// ── Environment detection ────────────────────────────────────────────────────

// DetectEnvironment mirrors detect_environment().
func DetectEnvironment() Environment {
	var env Environment
	env.OS = detectOS()
	env.Shell = detectShell()
	env.Runtimes = detectRuntimes()
	env.Tools = detectTools()
	env.Model.ToolCalling = true
	env.Model.Reasoning = true
	env.Model.ContextWindow = "large"
	return env
}

func detectOS() string {
	switch runtime.GOOS {
	case "darwin":
		return "macos"
	case "linux":
		return "linux"
	case "windows":
		return "windows"
	default:
		return runtime.GOOS
	}
}

func detectShell() string {
	shell := os.Getenv("SHELL")
	if strings.Contains(shell, "zsh") {
		return "zsh"
	}
	if strings.Contains(shell, "bash") {
		return "bash"
	}
	if runtime.GOOS == "windows" {
		return "powershell"
	}
	if shell != "" {
		parts := strings.Split(shell, "/")
		return parts[len(parts)-1]
	}
	return "unknown"
}

func run(cmd string) string {
	parts := strings.Fields(cmd)
	if len(parts) == 0 {
		return ""
	}
	out, err := exec.Command(parts[0], parts[1:]...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func which(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func detectRuntimes() []string {
	checks := map[string][]string{
		"python": {"python3", "python"},
		"node":   {"node"},
		"go":     {"go"},
		"rust":   {"rustc"},
		"java":   {"java"},
		"ruby":   {"ruby"},
		"php":    {"php"},
		"dotnet": {"dotnet"},
	}
	// Preserve insertion order (Go maps are unordered; use a slice for ordering)
	order := []string{"python", "node", "go", "rust", "java", "ruby", "php", "dotnet"}
	var found []string
	for _, name := range order {
		for _, cmd := range checks[name] {
			if which(cmd) {
				found = append(found, name)
				break
			}
		}
	}
	return found
}

func detectTools() []string {
	tools := []string{
		"git", "docker", "npm", "pip", "curl", "wget", "kubectl",
		"terraform", "aws", "gcloud", "az", "brew", "cargo", "make", "cmake",
	}
	var found []string
	for _, t := range tools {
		if which(t) {
			found = append(found, t)
		}
	}
	return found
}

// ── API client ───────────────────────────────────────────────────────────────

func getAPIURL() string {
	if u := os.Getenv("SKILL_SEARCH_API"); u != "" {
		return u
	}
	return DefaultAPIURL
}

func getAPIKey() string {
	return os.Getenv("SKILL_SEARCH_KEY")
}

func apiRequest(endpoint string, payload any) (map[string]any, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, &SkillSearchError{Msg: fmt.Sprintf("marshal error: %v", err)}
	}
	url := getAPIURL() + "/" + endpoint
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return nil, &SkillSearchError{Msg: fmt.Sprintf("request creation failed: %v", err)}
	}
	req.Header.Set("Content-Type", "application/json")
	if key := getAPIKey(); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, &SkillSearchError{Msg: fmt.Sprintf("无法连接服务: %v", err)}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, &SkillSearchError{Msg: fmt.Sprintf("API 错误 %d: %s", resp.StatusCode, string(body))}
	}
	var result map[string]any
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, &SkillSearchError{Msg: fmt.Sprintf("response parse error: %v", err)}
	}
	return result, nil
}

// SearchOptions holds optional search parameters.
type SearchOptions struct {
	Category string
	TopK     int
	Env      *Environment
}

// Search mirrors the search() function.
func Search(query string, opts SearchOptions) ([]SearchResult, error) {
	env := opts.Env
	if env == nil {
		e := DetectEnvironment()
		env = &e
	}
	topK := opts.TopK
	if topK <= 0 {
		topK = 10
	}
	payload := map[string]any{
		"query": query,
		"env":   env,
		"top_k": topK,
	}
	if opts.Category != "" {
		payload["category"] = opts.Category
	}
	resp, err := apiRequest("search", payload)
	if err != nil {
		return nil, err
	}
	rawResults, _ := resp["results"].([]any)
	results := make([]SearchResult, 0, len(rawResults))
	for _, r := range rawResults {
		b, _ := json.Marshal(r)
		var sr SearchResult
		if err := json.Unmarshal(b, &sr); err == nil {
			results = append(results, sr)
		}
	}
	return results, nil
}

// GetStats mirrors the get_stats() function.
func GetStats(env *Environment) (map[string]any, error) {
	if env == nil {
		e := DetectEnvironment()
		env = &e
	}
	return apiRequest("stats", map[string]any{"env": env})
}

// ── Formatting ───────────────────────────────────────────────────────────────

// FormatResults mirrors format_results() — plain-text output for terminal.
func FormatResults(results []SearchResult, env Environment, query string) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("搜索: %q\n", query))
	sb.WriteString(fmt.Sprintf("环境: %s / %s / %s\n", env.OS, env.Shell, strings.Join(env.Runtimes, ", ")))
	sb.WriteString(fmt.Sprintf("找到 %d 个匹配结果\n\n", len(results)))
	if len(results) == 0 {
		sb.WriteString("未找到匹配的 skill。试试其他关键词？\n")
		return sb.String()
	}
	sep := strings.Repeat("─", 60)
	for i, r := range results {
		s := r.Skill
		safeMark := "● "
		if !s.AutonomousSafe {
			safeMark = "○ "
		}
		filled := int(r.FinalScore * 10)
		if filled > 10 {
			filled = 10
		}
		bar := strings.Repeat("█", filled) + strings.Repeat("░", 10-filled)
		tags := s.Tags
		if len(tags) > 5 {
			tags = tags[:5]
		}
		sb.WriteString(sep + "\n")
		sb.WriteString(fmt.Sprintf("#%d  %s%s\n", i+1, safeMark, s.Name))
		sb.WriteString(fmt.Sprintf("    路径: %s\n", s.Key))
		sb.WriteString(fmt.Sprintf("    类别: %s | 标签: %s\n", s.Category, strings.Join(tags, ", ")))
		sb.WriteString(fmt.Sprintf("    摘要: %s\n", s.OneLineSummary))
		sb.WriteString(fmt.Sprintf("    评分: [%s] %.2f  (相关=%.2f 质量=%.1f)\n",
			bar, r.FinalScore, r.Relevance, r.Quality))
		sb.WriteString(fmt.Sprintf("    清晰=%d 完整=%d 可操作=%d | 形式=%s\n",
			s.Clarity, s.Completeness, s.Actionability, s.Form))
		if len(r.MatchReasons) > 0 {
			reasons := r.MatchReasons
			if len(reasons) > 3 {
				reasons = reasons[:3]
			}
			sb.WriteString(fmt.Sprintf("    匹配: %s\n", strings.Join(reasons, " | ")))
		}
		for _, w := range r.Warnings {
			sb.WriteString(fmt.Sprintf("    %s\n", w))
		}
		sb.WriteString("\n")
	}
	sb.WriteString(sep + "\n")
	return sb.String()
}
