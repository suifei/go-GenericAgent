package llm_test

import (
	"testing"
	"time"

	"github.com/go-GenericAgent/go-GenericAgent/internal/llm"
)

// ── GetStr ────────────────────────────────────────────────────────────────────

func TestGetStr_Present(t *testing.T) {
	m := map[string]any{"key": "hello"}
	if got := llm.GetStr(m, "key", "def"); got != "hello" {
		t.Errorf("got %q, want hello", got)
	}
}

func TestGetStr_Missing(t *testing.T) {
	if got := llm.GetStr(map[string]any{}, "key", "default"); got != "default" {
		t.Errorf("got %q, want default", got)
	}
}

func TestGetStr_WrongType(t *testing.T) {
	m := map[string]any{"key": 42}
	if got := llm.GetStr(m, "key", "fallback"); got != "fallback" {
		t.Errorf("got %q, want fallback for wrong type", got)
	}
}

// ── GetInt ────────────────────────────────────────────────────────────────────

func TestGetInt_Float64(t *testing.T) {
	m := map[string]any{"n": float64(7)}
	if got := llm.GetInt(m, "n", 0); got != 7 {
		t.Errorf("got %d, want 7", got)
	}
}

func TestGetInt_Int(t *testing.T) {
	m := map[string]any{"n": 42}
	if got := llm.GetInt(m, "n", 0); got != 42 {
		t.Errorf("got %d, want 42", got)
	}
}

func TestGetInt_Missing(t *testing.T) {
	if got := llm.GetInt(map[string]any{}, "n", 99); got != 99 {
		t.Errorf("got %d, want 99", got)
	}
}

// ── GetBool ───────────────────────────────────────────────────────────────────

func TestGetBool_True(t *testing.T) {
	m := map[string]any{"flag": true}
	if got := llm.GetBool(m, "flag", false); !got {
		t.Error("expected true")
	}
}

func TestGetBool_False(t *testing.T) {
	m := map[string]any{"flag": false}
	if got := llm.GetBool(m, "flag", true); got {
		t.Error("expected false")
	}
}

func TestGetBool_Missing(t *testing.T) {
	if got := llm.GetBool(map[string]any{}, "flag", true); !got {
		t.Error("expected default true")
	}
}

// ── GetFloat ──────────────────────────────────────────────────────────────────

func TestGetFloat_Float64(t *testing.T) {
	m := map[string]any{"v": 3.14}
	if got := llm.GetFloat(m, "v", 0); got != 3.14 {
		t.Errorf("got %f, want 3.14", got)
	}
}

func TestGetFloat_Int(t *testing.T) {
	m := map[string]any{"v": 5}
	if got := llm.GetFloat(m, "v", 0); got != 5.0 {
		t.Errorf("got %f, want 5.0", got)
	}
}

func TestGetFloat_Missing(t *testing.T) {
	if got := llm.GetFloat(map[string]any{}, "v", 1.5); got != 1.5 {
		t.Errorf("got %f, want 1.5", got)
	}
}

// ── NewBaseSession ────────────────────────────────────────────────────────────

func TestNewBaseSession_Defaults(t *testing.T) {
	cfg := map[string]any{
		"apikey":  "sk-test",
		"apibase": "https://api.anthropic.com/v1/",
		"model":   "claude-opus-4",
		"name":    "my-session",
	}
	s := llm.NewBaseSession(cfg)
	if s.APIKey != "sk-test" {
		t.Errorf("APIKey = %q", s.APIKey)
	}
	// Trailing slash should be stripped
	if s.APIBase != "https://api.anthropic.com/v1" {
		t.Errorf("APIBase = %q", s.APIBase)
	}
	if s.Model != "claude-opus-4" {
		t.Errorf("Model = %q", s.Model)
	}
	if s.GetName() != "my-session" {
		t.Errorf("Name = %q", s.GetName())
	}
	if s.ContextWin != 30000 {
		t.Errorf("ContextWin = %d, want 30000", s.ContextWin)
	}
	if !s.Verify {
		t.Error("Verify should default to true")
	}
	if !s.Stream {
		t.Error("Stream should default to true")
	}
	if s.MaxRetries != 4 {
		t.Errorf("MaxRetries = %d, want 4", s.MaxRetries)
	}
}

func TestNewBaseSession_StreamFalse(t *testing.T) {
	cfg := map[string]any{"stream": false}
	s := llm.NewBaseSession(cfg)
	if s.Stream {
		t.Error("Stream should be false")
	}
	if s.ConnectTimeout != 10*time.Second {
		t.Errorf("ConnectTimeout = %v, want 10s", s.ConnectTimeout)
	}
	if s.ReadTimeout != 240*time.Second {
		t.Errorf("ReadTimeout = %v, want 240s", s.ReadTimeout)
	}
}

func TestNewBaseSession_TimeoutOverride(t *testing.T) {
	cfg := map[string]any{"timeout": 30, "read_timeout": 120}
	s := llm.NewBaseSession(cfg)
	if s.ConnectTimeout != 30*time.Second {
		t.Errorf("ConnectTimeout = %v, want 30s", s.ConnectTimeout)
	}
	if s.ReadTimeout != 120*time.Second {
		t.Errorf("ReadTimeout = %v, want 120s", s.ReadTimeout)
	}
}

func TestNewBaseSession_APIMode_Responses(t *testing.T) {
	cfg := map[string]any{"api_mode": "responses"}
	s := llm.NewBaseSession(cfg)
	if s.APIMode != "responses" {
		t.Errorf("APIMode = %q, want responses", s.APIMode)
	}
}

func TestNewBaseSession_APIMode_ResponseAlias(t *testing.T) {
	cfg := map[string]any{"api_mode": "response"}
	s := llm.NewBaseSession(cfg)
	if s.APIMode != "responses" {
		t.Errorf("APIMode = %q, want responses for 'response' alias", s.APIMode)
	}
}

func TestNewBaseSession_APIMode_Default_ChatCompletions(t *testing.T) {
	s := llm.NewBaseSession(map[string]any{})
	if s.APIMode != "chat_completions" {
		t.Errorf("APIMode = %q, want chat_completions", s.APIMode)
	}
}

func TestNewBaseSession_ReasoningEffort_Valid(t *testing.T) {
	for _, v := range []string{"none", "minimal", "low", "medium", "high", "xhigh"} {
		cfg := map[string]any{"reasoning_effort": v}
		s := llm.NewBaseSession(cfg)
		if s.ReasoningEffort != v {
			t.Errorf("ReasoningEffort(%q) = %q", v, s.ReasoningEffort)
		}
	}
}

func TestNewBaseSession_ReasoningEffort_Invalid(t *testing.T) {
	cfg := map[string]any{"reasoning_effort": "extreme"}
	s := llm.NewBaseSession(cfg)
	if s.ReasoningEffort != "" {
		t.Errorf("ReasoningEffort = %q, want empty for invalid value", s.ReasoningEffort)
	}
}

func TestNewBaseSession_ThinkingType_Valid(t *testing.T) {
	cfg := map[string]any{"thinking_type": "enabled"}
	s := llm.NewBaseSession(cfg)
	if s.ThinkingType != "enabled" {
		t.Errorf("ThinkingType = %q", s.ThinkingType)
	}
}

func TestNewBaseSession_ServiceTier_Valid(t *testing.T) {
	cfg := map[string]any{"service_tier": "priority"}
	s := llm.NewBaseSession(cfg)
	if s.ServiceTier != "priority" {
		t.Errorf("ServiceTier = %q", s.ServiceTier)
	}
}

func TestNewBaseSession_MaxRetries_NegativeClamped(t *testing.T) {
	cfg := map[string]any{"max_retries": -5}
	s := llm.NewBaseSession(cfg)
	if s.MaxRetries != 0 {
		t.Errorf("MaxRetries = %d, want 0 (clamped)", s.MaxRetries)
	}
}

func TestNewBaseSession_ThinkingBudget(t *testing.T) {
	cfg := map[string]any{"thinking_budget_tokens": 8000}
	s := llm.NewBaseSession(cfg)
	if s.ThinkingBudget != 8000 {
		t.Errorf("ThinkingBudget = %d, want 8000", s.ThinkingBudget)
	}
}

func TestNewBaseSession_NameFallsBackToModel_Mykey(t *testing.T) {
	cfg := map[string]any{"model": "gpt-5"}
	s := llm.NewBaseSession(cfg)
	if s.GetName() != "gpt-5" {
		t.Errorf("Name = %q, expected model as fallback", s.GetName())
	}
}

// ── ScriptDir ─────────────────────────────────────────────────────────────────

func TestScriptDir_NonEmpty(t *testing.T) {
	dir := llm.ScriptDir()
	if dir == "" {
		t.Error("ScriptDir should return non-empty string")
	}
}

