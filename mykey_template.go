// mykey_template.go — API key configuration template (Chinese).
// Copy this file to mykey.go and fill in your credentials.
//
// ════════════════════════════════════════════════════════════════════════
//  go-GenericAgent — 配置模板（复制为 mykey.go 后填入真实凭证）
// ════════════════════════════════════════════════════════════════════════
//
//  快速上手：3 步
//    1. 把本文件复制为 mykey.go（与本文件同目录）
//    2. 在下方"推荐配置"区域填入你的 apikey / apibase
//    3. go run ./cmd/go-GenericAgent 或 go build ./cmd/go-GenericAgent
//
//  变量命名规则（与 Python 版保持一致）：
//    变量名含 "native" + "claude"  → NativeClaudeSession（API 原生 tool）
//    变量名含 "native" + "oai"     → NativeOAISession（OpenAI function calling）
//    变量名含 "claude"（不含 native）→ ClaudeSession（文本协议，deprecated）
//    变量名含 "oai"（不含 native）  → LLMSession（文本协议，deprecated）
//    变量名含 "mixin"               → MixinSession（多 session 故障转移）
//
//  apibase 自动拼接规则：
//    "http://host:2001"               → 补 /v1/chat/completions
//    "http://host:2001/v1"            → 补 /chat/completions
//    "http://host:2001/v1/chat/..."   → 原样使用
//
// ════════════════════════════════════════════════════════════════════════

//go:build ignore
// +build ignore

// 本文件是配置模板，不参与编译。
// 实际配置请编辑 mykey.json（复制 mykey_template.json 后填入凭证）。
//
// 若需在 Go 代码中引用配置，参考 internal/llm/mykey.go 的 LoadSessionsFromJSON()。

package main

// ── Mixin 故障转移（最推荐）───────────────────────────────────────────────
var mixin_config = map[string]any{
	"llm_nos":     []string{"gpt-native"},
	"max_retries": 10,
	"base_delay":  0.5,
}

// ── NativeClaudeSession — CC switch 适配渠道（最常用）─────────────────────
// var native_claude_config0 = map[string]any{
//     "name":                  "cc-relay-1",
//     "apikey":                "sk-user-<your-relay-key>",
//     "apibase":               "https://<your-cc-switch-host>/claude/office",
//     "model":                 "claude-opus-4-7",
//     "fake_cc_system_prompt": true,
//     "thinking_type":         "adaptive",
// }

// ── NativeClaudeSession — Anthropic 官方直连 ─────────────────────────────
// var native_claude_config_anthropic = map[string]any{
//     "name":          "anthropic-direct",
//     "apikey":        "sk-ant-<your-anthropic-key>",
//     "apibase":       "https://api.anthropic.com",
//     "model":         "claude-opus-4-7",
//     "thinking_type": "adaptive",
//     "max_tokens":    32768,
// }

// ── NativeOAISession — OpenAI 兼容（GPT / 国产模型）────────────────────────
var native_oai_config1 = map[string]any{
	"name":    "gpt-native",
	"apikey":  "<your-openai-key>",
	"apibase": "https://api.openai.com",
	"model":   "gpt-4o",
}
