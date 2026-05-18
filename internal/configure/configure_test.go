package configure

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ── promptStr ─────────────────────────────────────────────────────────────────

func TestPromptStr_ReturnsInput(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("hello\n"))
	got := promptStr(r, "Enter value", "default")
	if got != "hello" {
		t.Errorf("got %q, want hello", got)
	}
}

func TestPromptStr_EmptyInput_ReturnsDefault(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("\n"))
	got := promptStr(r, "Enter value", "mydefault")
	if got != "mydefault" {
		t.Errorf("got %q, want mydefault", got)
	}
}

func TestPromptStr_WhitespaceOnly_ReturnsDefault(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("   \n"))
	got := promptStr(r, "Enter value", "fallback")
	if got != "fallback" {
		t.Errorf("got %q, want fallback", got)
	}
}

func TestPromptStr_TrimsSpaces(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("  trimmed  \n"))
	got := promptStr(r, "Enter value", "def")
	if got != "trimmed" {
		t.Errorf("got %q, want trimmed", got)
	}
}

// ── promptInt ─────────────────────────────────────────────────────────────────

func TestPromptInt_ValidInput(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("5\n"))
	got := promptInt(r, "Enter number", 1, 1, 10)
	if got != 5 {
		t.Errorf("got %d, want 5", got)
	}
}

func TestPromptInt_EmptyInput_ReturnsDefault(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("\n"))
	got := promptInt(r, "Enter number", 3, 1, 10)
	if got != 3 {
		t.Errorf("got %d, want 3", got)
	}
}

func TestPromptInt_BoundaryLow(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("1\n"))
	got := promptInt(r, "Enter number", 5, 1, 10)
	if got != 1 {
		t.Errorf("got %d, want 1", got)
	}
}

func TestPromptInt_BoundaryHigh(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("10\n"))
	got := promptInt(r, "Enter number", 5, 1, 10)
	if got != 10 {
		t.Errorf("got %d, want 10", got)
	}
}

func TestPromptInt_InvalidThenValid(t *testing.T) {
	// First input is out of range, second is valid
	r := bufio.NewReader(strings.NewReader("99\n7\n"))
	got := promptInt(r, "Enter number", 1, 1, 10)
	if got != 7 {
		t.Errorf("got %d, want 7", got)
	}
}

func TestPromptInt_NonNumericThenValid(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("abc\n4\n"))
	got := promptInt(r, "Enter number", 1, 1, 10)
	if got != 4 {
		t.Errorf("got %d, want 4", got)
	}
}

// ── Providers data ────────────────────────────────────────────────────────────

func TestProviders_AtLeastFour(t *testing.T) {
	if len(providers) < 4 {
		t.Errorf("expected at least 4 providers, got %d", len(providers))
	}
}

func TestProviders_AllHaveRequiredFields(t *testing.T) {
	for _, p := range providers {
		if p.ID == "" {
			t.Errorf("provider with empty ID: %+v", p)
		}
		if p.Name == "" {
			t.Errorf("provider %q has empty Name", p.ID)
		}
		if len(p.ModelChoices) == 0 {
			t.Errorf("provider %q has no ModelChoices", p.ID)
		}
		if p.APIBase == "" {
			t.Errorf("provider %q has empty APIBase", p.ID)
		}
	}
}

func TestProviders_CustomExists(t *testing.T) {
	for _, p := range providers {
		if p.ID == "custom" {
			return
		}
	}
	t.Error("expected a 'custom' provider in the list")
}

// ── RunWithReader integration tests ───────────────────────────────────────────

// lines joins inputs as newline-terminated strings (simulates user typing Enter).
func lines(inputs ...string) string {
	var b strings.Builder
	for _, s := range inputs {
		b.WriteString(s)
		b.WriteByte('\n')
	}
	return b.String()
}

// readMykey reads and parses the mykey.json written by RunWithReader.
func readMykey(t *testing.T, dir string) []map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "mykey.json"))
	if err != nil {
		t.Fatalf("ReadFile mykey.json: %v", err)
	}
	var cfg []map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("json.Unmarshal mykey.json: %v", err)
	}
	return cfg
}

// TestRunWithReader_Anthropic tests the default (Anthropic) provider path.
func TestRunWithReader_Anthropic(t *testing.T) {
	dir := t.TempDir()
	// Inputs: provider=1 (Anthropic), apikey, model=1, no platform
	input := lines("1", "sk-ant-test123", "1", "my-claude", "n")
	err := RunWithReader(strings.NewReader(input), dir)
	if err != nil {
		t.Fatalf("RunWithReader: %v", err)
	}
	cfgs := readMykey(t, dir)
	if len(cfgs) != 1 {
		t.Fatalf("expected 1 config, got %d", len(cfgs))
	}
	cfg := cfgs[0]
	if cfg["apikey"] != "sk-ant-test123" {
		t.Errorf("apikey = %v", cfg["apikey"])
	}
	if cfg["name"] != "my-claude" {
		t.Errorf("name = %v", cfg["name"])
	}
	if _, ok := cfg["thinking_type"]; !ok {
		t.Error("Anthropic config should have thinking_type")
	}
}

// TestRunWithReader_OpenAI tests OpenAI provider path.
func TestRunWithReader_OpenAI(t *testing.T) {
	dir := t.TempDir()
	// provider=2 (OpenAI), apikey, model=1 (gpt-5.5), name=default, no platform
	input := lines("2", "sk-openai-test", "1", "", "n")
	err := RunWithReader(strings.NewReader(input), dir)
	if err != nil {
		t.Fatalf("RunWithReader: %v", err)
	}
	cfgs := readMykey(t, dir)
	if cfgs[0]["apibase"] != "https://api.openai.com/v1" {
		t.Errorf("apibase = %v", cfgs[0]["apibase"])
	}
	if cfgs[0]["api_mode"] != "chat_completions" {
		t.Errorf("api_mode = %v", cfgs[0]["api_mode"])
	}
}

// TestRunWithReader_DeepSeek tests DeepSeek provider path.
func TestRunWithReader_DeepSeek(t *testing.T) {
	dir := t.TempDir()
	// provider=3 (DeepSeek), apikey, model=1, name=default, no platform
	input := lines("3", "ds-key-test", "1", "", "n")
	err := RunWithReader(strings.NewReader(input), dir)
	if err != nil {
		t.Fatalf("RunWithReader: %v", err)
	}
	cfgs := readMykey(t, dir)
	if cfgs[0]["apibase"] != "https://api.deepseek.com" {
		t.Errorf("apibase = %v", cfgs[0]["apibase"])
	}
}

// TestRunWithReader_Custom_AnthropicProtocol tests custom provider with claude protocol.
func TestRunWithReader_Custom_AnthropicProtocol(t *testing.T) {
	dir := t.TempDir()
	// provider=4, apikey, custom base, model=1, type=1 (claude), fakeCC=y, name, no platform
	input := lines("4", "custom-key", "https://myproxy.example.com/v1", "1", "1", "y", "my-proxy", "n")
	err := RunWithReader(strings.NewReader(input), dir)
	if err != nil {
		t.Fatalf("RunWithReader: %v", err)
	}
	cfgs := readMykey(t, dir)
	if cfgs[0]["apibase"] != "https://myproxy.example.com/v1" {
		t.Errorf("apibase = %v", cfgs[0]["apibase"])
	}
	if cfgs[0]["fake_cc_system_prompt"] != true {
		t.Errorf("fake_cc_system_prompt = %v", cfgs[0]["fake_cc_system_prompt"])
	}
}

// TestRunWithReader_Custom_OpenAIProtocol tests custom provider with openai protocol.
func TestRunWithReader_Custom_OpenAIProtocol(t *testing.T) {
	dir := t.TempDir()
	// provider=4, apikey, base (default), model=1, type=2 (openai), name, no platform
	input := lines("4", "oai-compat-key", "", "1", "2", "", "n")
	err := RunWithReader(strings.NewReader(input), dir)
	if err != nil {
		t.Fatalf("RunWithReader: %v", err)
	}
	cfgs := readMykey(t, dir)
	if cfgs[0]["api_mode"] != "chat_completions" {
		t.Errorf("api_mode = %v, expected chat_completions", cfgs[0]["api_mode"])
	}
}

// TestRunWithReader_EmptyAPIKey_UsesPlaceholder tests that empty API key uses placeholder.
func TestRunWithReader_EmptyAPIKey_UsesPlaceholder(t *testing.T) {
	dir := t.TempDir()
	// provider=1, empty key, model=1, name, no platform
	input := lines("1", "", "1", "", "n")
	err := RunWithReader(strings.NewReader(input), dir)
	if err != nil {
		t.Fatalf("RunWithReader: %v", err)
	}
	cfgs := readMykey(t, dir)
	if cfgs[0]["apikey"] != "YOUR_API_KEY" {
		t.Errorf("apikey = %v, expected YOUR_API_KEY placeholder", cfgs[0]["apikey"])
	}
}

// TestRunWithReader_WithTelegram tests adding Telegram platform config.
func TestRunWithReader_WithTelegram(t *testing.T) {
	dir := t.TempDir()
	// provider=1, apikey, model=1, name, platform=y, platform=1 (Telegram), token
	input := lines("1", "sk-ant-key", "1", "", "y", "1", "tg-bot-token-xyz")
	err := RunWithReader(strings.NewReader(input), dir)
	if err != nil {
		t.Fatalf("RunWithReader: %v", err)
	}
	cfgs := readMykey(t, dir)
	if cfgs[0]["tg_token"] != "tg-bot-token-xyz" {
		t.Errorf("tg_token = %v", cfgs[0]["tg_token"])
	}
}

// TestRunWithReader_WithFeishu tests adding Feishu platform config.
func TestRunWithReader_WithFeishu(t *testing.T) {
	dir := t.TempDir()
	// provider=1, apikey, model=1, name, platform=y, platform=2 (Feishu), appID, appSecret
	input := lines("1", "sk-ant-key", "1", "", "y", "2", "cli_appid123", "appsecret456")
	err := RunWithReader(strings.NewReader(input), dir)
	if err != nil {
		t.Fatalf("RunWithReader: %v", err)
	}
	cfgs := readMykey(t, dir)
	if cfgs[0]["fs_app_id"] != "cli_appid123" {
		t.Errorf("fs_app_id = %v", cfgs[0]["fs_app_id"])
	}
	if cfgs[0]["fs_app_secret"] != "appsecret456" {
		t.Errorf("fs_app_secret = %v", cfgs[0]["fs_app_secret"])
	}
}

// TestRunWithReader_AppendsToExisting tests that multiple runs append configs.
func TestRunWithReader_AppendsToExisting(t *testing.T) {
	dir := t.TempDir()
	// Run 1
	input1 := lines("1", "key1", "1", "cfg1", "n")
	if err := RunWithReader(strings.NewReader(input1), dir); err != nil {
		t.Fatalf("run1: %v", err)
	}
	// Run 2
	input2 := lines("2", "key2", "1", "cfg2", "n")
	if err := RunWithReader(strings.NewReader(input2), dir); err != nil {
		t.Fatalf("run2: %v", err)
	}
	cfgs := readMykey(t, dir)
	if len(cfgs) != 2 {
		t.Fatalf("expected 2 configs, got %d", len(cfgs))
	}
	if cfgs[0]["name"] != "cfg1" {
		t.Errorf("cfgs[0].name = %v", cfgs[0]["name"])
	}
	if cfgs[1]["name"] != "cfg2" {
		t.Errorf("cfgs[1].name = %v", cfgs[1]["name"])
	}
}
