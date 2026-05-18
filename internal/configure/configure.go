// Package configure implements the interactive mykey.json configuration wizard.
// Mirrors genericagent/assets/configure_mykey.py (simplified Go version).
package configure

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// LLMProvider describes a supported LLM backend.
type LLMProvider struct {
	ID           string
	Name         string
	Desc         string
	Type         string
	APIBase      string
	KeyHint      string
	ModelChoices []string
}

var providers = []LLMProvider{
	{
		ID:           "anthropic",
		Name:         "Anthropic Claude 官方直连",
		Desc:         "Claude Opus / Sonnet — 官方直连，sk-ant- 开头",
		Type:         "native_claude",
		APIBase:      "https://api.anthropic.com",
		KeyHint:      "在 https://console.anthropic.com/ 获取",
		ModelChoices: []string{"claude-opus-4-7", "claude-sonnet-4-6"},
	},
	{
		ID:           "openai",
		Name:         "OpenAI GPT / o 系列",
		Desc:         "GPT-5.5、o3 等 OpenAI 旗舰",
		Type:         "native_oai",
		APIBase:      "https://api.openai.com/v1",
		KeyHint:      "在 https://platform.openai.com/api-keys 获取",
		ModelChoices: []string{"gpt-5.5", "gpt-4o"},
	},
	{
		ID:           "deepseek",
		Name:         "DeepSeek (v4-Pro / Flash)",
		Desc:         "最强开源模型，v4-Pro 旗舰",
		Type:         "native_oai",
		APIBase:      "https://api.deepseek.com",
		KeyHint:      "在 https://platform.deepseek.com/api_keys 获取",
		ModelChoices: []string{"deepseek-v4-pro", "deepseek-v4-flash"},
	},
	{
		ID:           "custom",
		Name:         "自定义 (Custom / 第三方中转)",
		Desc:         "填写自定义 API Base 和 Key",
		Type:         "native_claude",
		APIBase:      "https://api.example.com",
		KeyHint:      "联系服务商获取",
		ModelChoices: []string{"claude-sonnet-4-6"},
	},
}

// Run launches the interactive configuration wizard reading from os.Stdin.
func Run(scriptDir string) error {
	return RunWithReader(os.Stdin, scriptDir)
}

// RunWithReader runs the configuration wizard reading from r.
// Use strings.NewReader / bytes.NewReader in tests.
func RunWithReader(r io.Reader, scriptDir string) error {
	br := bufio.NewReader(r)

	fmt.Println()
	fmt.Println("╔══════════════════════════════════════════════════════════╗")
	fmt.Println("║         GenericAgent — mykey.json 配置向导               ║")
	fmt.Println("╚══════════════════════════════════════════════════════════╝")
	fmt.Println()

	// Select provider
	fmt.Println("请选择 LLM 服务商：")
	for i, p := range providers {
		fmt.Printf("  %d. %s\n     %s\n\n", i+1, p.Name, p.Desc)
	}
	pIdx := promptInt(br, "选择编号 [1]", 1, 1, len(providers)) - 1
	p := providers[pIdx]

	fmt.Printf("\n已选择: %s\n", p.Name)
	fmt.Printf("API Key 获取方式: %s\n\n", p.KeyHint)

	// Get API key
	apiKey := promptStr(br, "请输入 API Key", "")
	if apiKey == "" {
		fmt.Println("⚠️  API Key 不能为空，使用占位符 'YOUR_API_KEY'")
		apiKey = "YOUR_API_KEY"
	}

	// Get API base
	apiBase := p.APIBase
	if p.ID == "custom" {
		apiBase = promptStr(br, fmt.Sprintf("API Base URL [%s]", p.APIBase), p.APIBase)
	}

	// Select model
	fmt.Println("\n请选择模型：")
	for i, m := range p.ModelChoices {
		fmt.Printf("  %d. %s\n", i+1, m)
	}
	mIdx := promptInt(br, fmt.Sprintf("选择编号 [1]"), 1, 1, len(p.ModelChoices)) - 1
	model := p.ModelChoices[mIdx]

	// Provider type
	sessionType := p.Type
	if p.ID == "custom" {
		fmt.Println("\n请选择 API 协议类型：")
		fmt.Println("  1. Anthropic (native_claude) — Claude Code 兼容协议")
		fmt.Println("  2. OpenAI (native_oai)      — Chat Completions 协议")
		tIdx := promptInt(br, "选择编号 [1]", 1, 1, 2)
		if tIdx == 2 {
			sessionType = "native_oai"
		}
	}

	// fake_cc_system_prompt for claude type
	fakeCC := false
	if sessionType == "native_claude" && p.ID != "anthropic" {
		fmt.Println("\n此渠道是否需要 fake_cc_system_prompt? (CC switch 适配渠道需要选 y)")
		ans := promptStr(br, "y/n [y]", "y")
		fakeCC = !strings.HasPrefix(strings.ToLower(ans), "n")
	}

	// Name
	name := promptStr(br, fmt.Sprintf("配置名称 [%s]", model), model)
	if name == "" {
		name = model
	}

	// Build config entry
	cfg := map[string]any{
		"name":    name,
		"apikey":  apiKey,
		"apibase": apiBase,
		"model":   model,
	}
	if sessionType == "native_claude" {
		cfg["thinking_type"] = "adaptive"
		cfg["max_tokens"] = 32768
		cfg["temperature"] = 1
		if fakeCC {
			cfg["fake_cc_system_prompt"] = true
		}
	} else {
		cfg["api_mode"] = "chat_completions"
		cfg["reasoning_effort"] = "high"
	}

	// Messaging platform config
	fmt.Println("\n--- 可选：消息平台配置 ---")
	configurePlatform := promptStr(br, "是否配置消息平台 (Telegram/Feishu)? y/n [n]", "n")
	if strings.HasPrefix(strings.ToLower(configurePlatform), "y") {
		fmt.Println("  1. Telegram")
		fmt.Println("  2. Feishu (飞书)")
		platIdx := promptInt(br, "选择编号 [1]", 1, 1, 2)
		if platIdx == 1 {
			token := promptStr(br, "Telegram Bot Token", "")
			if token != "" {
				cfg["tg_token"] = token
			}
		} else {
			appID := promptStr(br, "Feishu App ID", "")
			appSecret := promptStr(br, "Feishu App Secret", "")
			if appID != "" {
				cfg["fs_app_id"] = appID
			}
			if appSecret != "" {
				cfg["fs_app_secret"] = appSecret
			}
		}
	}

	// Write mykey.json
	outPath := filepath.Join(scriptDir, "mykey.json")
	var existing []map[string]any
	if data, err := os.ReadFile(outPath); err == nil {
		_ = json.Unmarshal(data, &existing)
	}
	existing = append(existing, cfg)

	data, err := json.MarshalIndent(existing, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal: %w", err)
	}
	if err := os.WriteFile(outPath, data, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", outPath, err)
	}

	fmt.Printf("\n✅ 配置已写入: %s\n", outPath)
	fmt.Println("   现在可以运行 go-GenericAgent chat 开始对话！")
	return nil
}

func promptStr(r *bufio.Reader, prompt, def string) string {
	fmt.Printf("%s: ", prompt)
	line, _ := r.ReadString('\n')
	line = strings.TrimSpace(line)
	if line == "" {
		return def
	}
	return line
}

func promptInt(r *bufio.Reader, prompt string, def, min, max int) int {
	for {
		s := promptStr(r, prompt, "")
		if s == "" {
			return def
		}
		var n int
		if _, err := fmt.Sscanf(s, "%d", &n); err == nil && n >= min && n <= max {
			return n
		}
		fmt.Printf("请输入 %d~%d 之间的数字\n", min, max)
	}
}
