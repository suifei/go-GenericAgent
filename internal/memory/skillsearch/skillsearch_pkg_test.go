package skillsearch

import (
	"os"
	"runtime"
	"strings"
	"testing"
)

// ── SkillSearchError ──────────────────────────────────────────────────────────

func TestSkillSearchError_Error(t *testing.T) {
	e := &SkillSearchError{Msg: "something went wrong"}
	if e.Error() != "something went wrong" {
		t.Errorf("got %q, want something went wrong", e.Error())
	}
}

func TestSkillSearchError_EmptyMsg(t *testing.T) {
	e := &SkillSearchError{Msg: ""}
	if e.Error() != "" {
		t.Errorf("got %q, want empty", e.Error())
	}
}

// ── detectOS ──────────────────────────────────────────────────────────────────

func TestDetectOS_ReturnsKnownValue(t *testing.T) {
	got := detectOS()
	known := map[string]bool{"windows": true, "macos": true, "linux": true}
	if !known[got] && got != runtime.GOOS {
		t.Errorf("unexpected OS: %q", got)
	}
	if got == "" {
		t.Error("detectOS should return non-empty string")
	}
}

func TestDetectOS_MatchesGOOS(t *testing.T) {
	got := detectOS()
	switch runtime.GOOS {
	case "darwin":
		if got != "macos" {
			t.Errorf("darwin: got %q, want macos", got)
		}
	case "linux":
		if got != "linux" {
			t.Errorf("linux: got %q, want linux", got)
		}
	case "windows":
		if got != "windows" {
			t.Errorf("windows: got %q, want windows", got)
		}
	}
}

// ── detectShell ───────────────────────────────────────────────────────────────

func TestDetectShell_ReturnsNonEmpty(t *testing.T) {
	got := detectShell()
	if got == "" {
		t.Error("detectShell should return non-empty string")
	}
}

func TestDetectShell_WindowsFallback(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows-only test")
	}
	// On Windows, SHELL env is typically unset → returns "powershell"
	prev := os.Getenv("SHELL")
	os.Unsetenv("SHELL")
	defer os.Setenv("SHELL", prev)

	got := detectShell()
	if got != "powershell" {
		t.Errorf("windows with no SHELL: got %q, want powershell", got)
	}
}

func TestDetectShell_SHELLEnvUsed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SHELL env not standard on windows")
	}
	prev := os.Getenv("SHELL")
	os.Setenv("SHELL", "/usr/bin/zsh")
	defer os.Setenv("SHELL", prev)

	got := detectShell()
	if got != "zsh" {
		t.Errorf("got %q, want zsh", got)
	}
}

// ── getAPIURL ─────────────────────────────────────────────────────────────────

func TestGetAPIURL_DefaultWhenEnvNotSet(t *testing.T) {
	prev := os.Getenv("SKILL_SEARCH_API")
	os.Unsetenv("SKILL_SEARCH_API")
	defer os.Setenv("SKILL_SEARCH_API", prev)

	got := getAPIURL()
	if got != DefaultAPIURL {
		t.Errorf("got %q, want %q", got, DefaultAPIURL)
	}
}

func TestGetAPIURL_EnvOverride(t *testing.T) {
	os.Setenv("SKILL_SEARCH_API", "http://custom:9999")
	defer os.Unsetenv("SKILL_SEARCH_API")

	got := getAPIURL()
	if got != "http://custom:9999" {
		t.Errorf("got %q, want http://custom:9999", got)
	}
}

// ── getAPIKey ─────────────────────────────────────────────────────────────────

func TestGetAPIKey_EmptyWhenNotSet(t *testing.T) {
	prev := os.Getenv("SKILL_SEARCH_KEY")
	os.Unsetenv("SKILL_SEARCH_KEY")
	defer os.Setenv("SKILL_SEARCH_KEY", prev)

	if got := getAPIKey(); got != "" {
		t.Errorf("expected empty, got %q", got)
	}
}

func TestGetAPIKey_ReturnsEnvValue(t *testing.T) {
	os.Setenv("SKILL_SEARCH_KEY", "testkey123")
	defer os.Unsetenv("SKILL_SEARCH_KEY")

	if got := getAPIKey(); got != "testkey123" {
		t.Errorf("got %q, want testkey123", got)
	}
}

// ── DetectEnvironment ─────────────────────────────────────────────────────────

func TestDetectEnvironment_OSNonEmpty(t *testing.T) {
	env := DetectEnvironment()
	if env.OS == "" {
		t.Error("OS should be non-empty")
	}
}

func TestDetectEnvironment_ModelDefaults(t *testing.T) {
	env := DetectEnvironment()
	if !env.Model.ToolCalling {
		t.Error("ToolCalling should be true")
	}
	if !env.Model.Reasoning {
		t.Error("Reasoning should be true")
	}
	if env.Model.ContextWindow != "large" {
		t.Errorf("ContextWindow: got %q, want large", env.Model.ContextWindow)
	}
}

func TestDetectEnvironment_ShellNonEmpty(t *testing.T) {
	env := DetectEnvironment()
	if env.Shell == "" {
		t.Error("Shell should be non-empty")
	}
}

// ── FormatResults ─────────────────────────────────────────────────────────────

func TestFormatResults_EmptyResults(t *testing.T) {
	env := Environment{OS: "linux", Shell: "bash", Runtimes: []string{"python"}}
	got := FormatResults(nil, env, "myquery")
	if !strings.Contains(got, `"myquery"`) {
		t.Errorf("query missing: %q", got)
	}
	if !strings.Contains(got, "linux") {
		t.Errorf("OS missing: %q", got)
	}
	if !strings.Contains(got, "未找到匹配的 skill") {
		t.Errorf("no-results message missing: %q", got)
	}
}

func TestFormatResults_EnvironmentLine(t *testing.T) {
	env := Environment{OS: "windows", Shell: "powershell", Runtimes: []string{"go", "python"}}
	got := FormatResults(nil, env, "q")
	if !strings.Contains(got, "windows") {
		t.Errorf("OS missing: %q", got)
	}
	if !strings.Contains(got, "powershell") {
		t.Errorf("shell missing: %q", got)
	}
	if !strings.Contains(got, "go") || !strings.Contains(got, "python") {
		t.Errorf("runtimes missing: %q", got)
	}
}

func TestFormatResults_CountLine(t *testing.T) {
	env := Environment{OS: "linux", Shell: "bash"}
	got := FormatResults([]SearchResult{}, env, "test")
	if !strings.Contains(got, "找到 0 个匹配结果") {
		t.Errorf("count line missing: %q", got)
	}
}
