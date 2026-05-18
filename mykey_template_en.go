// mykey_template_en.go — API key configuration template (English).
// Copy this file to mykey.go and fill in your credentials.
//
// ════════════════════════════════════════════════════════════════════════
//  go-GenericAgent — configuration template (copy to mykey.go and fill in)
// ════════════════════════════════════════════════════════════════════════
//
//  Quick start:
//    1. Copy this file to mykey.go (same directory as this file)
//    2. Uncomment one of the config blocks below and fill in your apikey
//    3. go run ./cmd/go-GenericAgent   or   go build ./cmd/go-GenericAgent && ./go-GenericAgent
//
//  Session type is determined by variable name keywords:
//    name contains "native" + "claude"  → NativeClaudeSession  (Anthropic native tools)
//    name contains "native" + "oai"     → NativeOAISession     (OpenAI function calling)
//    name contains "mixin"              → MixinSession         (failover rotation)
//    name contains "claude" (no native) → ClaudeSession        (text protocol, deprecated)
//    name contains "oai"    (no native) → LLMSession           (text protocol, deprecated)
//
//  apibase resolution:
//    "http://host:2001"             → appends /v1/chat/completions
//    "http://host:2001/v1"          → appends /chat/completions
//    full URL                       → used as-is
//
//  Runtime overrides (in the REPL):
//    /session.reasoning_effort=high
//    /session.thinking_type=adaptive
//    /session.temperature=0.3
//    /session.max_tokens=16384
//
// ════════════════════════════════════════════════════════════════════════

//go:build ignore
// +build ignore

// This file is a configuration template. It is NOT compiled.
// Actual config: copy mykey_template.json → mykey.json and fill in credentials.
// For Go-side config loading, see internal/llm/mykey.go :: LoadSessionsFromJSON().

package main

// ── Mixin failover (recommended) ────────────────────────────────────────────
var mixin_config = map[string]any{
	"llm_nos":     []string{"gpt-native"},
	"max_retries": 10,
	"base_delay":  0.5,
}

// ── 1. NativeClaudeSession — Anthropic direct ────────────────────────────────
// var native_claude_config1 = map[string]any{
//     "name":          "anthropic-direct",
//     "apikey":        "sk-ant-<your-anthropic-key>",
//     "apibase":       "https://api.anthropic.com",
//     "model":         "claude-opus-4-7",
//     "thinking_type": "adaptive",
//     "max_tokens":    32768,
// }

// ── 2. NativeClaudeSession — CC relay ───────────────────────────────────────
// var native_claude_config0 = map[string]any{
//     "name":                  "cc-relay",
//     "apikey":                "sk-user-<your-relay-key>",
//     "apibase":               "https://<your-relay-host>/claude/office",
//     "model":                 "claude-opus-4-7",
//     "fake_cc_system_prompt": true,
//     "thinking_type":         "adaptive",
// }

// ── 3. NativeOAISession — OpenAI / compatible API ───────────────────────────
var native_oai_config1 = map[string]any{
	"name":    "gpt-native",
	"apikey":  "<your-openai-key>",
	"apibase": "https://api.openai.com",
	"model":   "gpt-4o",
}

// ── 4. NativeOAISession — any OpenAI-compatible endpoint ────────────────────
// var native_oai_config2 = map[string]any{
//     "name":    "local-llm",
//     "apikey":  "not-needed",
//     "apibase": "http://localhost:11434",
//     "model":   "llama3",
// }
