package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// sessionRawAsk is the "virtual method" type for the raw API call.
// Stored as a function field in BaseSession so MixinSession can replace it.
type sessionRawAsk func(ctx context.Context, messages []Message, out chan<- string) ([]ContentBlock, error)

var retryableHTTPCodes = map[int]bool{
	408: true, 409: true, 425: true, 429: true,
	500: true, 502: true, 503: true, 504: true, 529: true,
}

type parseFn func(body io.Reader, out chan<- string) ([]ContentBlock, error)

// ─────────────────────────────────────────────────────────────────────────────
// SessionIface
// ─────────────────────────────────────────────────────────────────────────────

// SessionIface is the common interface for all LLM session types.
type SessionIface interface {
	GetName() string
	GetModel() string
	GetContextWin() int
	GetHistory() []Message
	SetHistory([]Message)
	AppendHistory(msg Message)
	SetSystem(s string)
	SetTools(tools []Tool)
	IsNative() bool
	// SetAttr sets a named configuration attribute at runtime.
	// Mirrors Python's setattr(session.backend, key, value).
	SetAttr(key, value string)
	// For ToolClient (text protocol)
	AskText(ctx context.Context, prompt string, out chan<- string) error
	// For NativeToolClient (native function calling)
	AskNative(ctx context.Context, msg Message, out chan<- string) (*MockResponse, error)
	// Exposed for MixinSession to patch virtual dispatch
	getRawAsk() sessionRawAsk
	setRawAsk(fn sessionRawAsk)
}

// ─────────────────────────────────────────────────────────────────────────────
// BaseSession
// ─────────────────────────────────────────────────────────────────────────────

// BaseSession holds config and state shared by all text-protocol session types.
// rawAsk is set by each concrete constructor.
// Mirrors llmcore.py::BaseSession.
type BaseSession struct {
	APIKey          string
	APIBase         string
	Model           string
	ContextWin      int
	NameField       string
	ProxyURL        string
	MaxRetries      int
	Verify          bool
	Stream          bool
	ConnectTimeout  time.Duration
	ReadTimeout     time.Duration
	ReasoningEffort string
	ServiceTier     string
	ThinkingType    string
	ThinkingBudget  int
	APIMode         string
	Temperature     float64
	MaxTokens       int

	System     string
	ToolsField []Tool
	LogPath    string

	mu      sync.Mutex
	history []Message
	rawAsk  sessionRawAsk
}

// NewBaseSession creates a BaseSession from a mykey config dict.
func NewBaseSession(cfg map[string]any) *BaseSession {
	s := &BaseSession{
		APIKey:      GetStr(cfg, "apikey", ""),
		APIBase:     strings.TrimRight(GetStr(cfg, "apibase", ""), "/"),
		Model:       GetStr(cfg, "model", ""),
		ContextWin:  GetInt(cfg, "context_win", 30000),
		NameField:   GetStr(cfg, "name", GetStr(cfg, "model", "")),
		ProxyURL:    GetStr(cfg, "proxy", ""),
		MaxRetries:  maxInt(0, GetInt(cfg, "max_retries", 4)),
		Verify:      GetBool(cfg, "verify", true),
		Stream:      GetBool(cfg, "stream", true),
		Temperature: GetFloat(cfg, "temperature", 1.0),
		MaxTokens:   GetInt(cfg, "max_tokens", 0),
	}
	if !s.Stream {
		s.ConnectTimeout = 10 * time.Second
		s.ReadTimeout = 240 * time.Second
	} else {
		s.ConnectTimeout = 5 * time.Second
		s.ReadTimeout = 30 * time.Second
	}
	if t := GetInt(cfg, "timeout", 0); t > 0 {
		s.ConnectTimeout = time.Duration(t) * time.Second
	}
	if t := GetInt(cfg, "read_timeout", 0); t > 0 {
		s.ReadTimeout = time.Duration(t) * time.Second
	}
	for key, field := range map[string]*string{
		"reasoning_effort": &s.ReasoningEffort,
		"service_tier":     &s.ServiceTier,
		"thinking_type":    &s.ThinkingType,
	} {
		v := strings.ToLower(strings.TrimSpace(GetStr(cfg, key, "")))
		validSets := map[string]map[string]bool{
			"reasoning_effort": {"none": true, "minimal": true, "low": true, "medium": true, "high": true, "xhigh": true},
			"service_tier":     {"auto": true, "default": true, "priority": true, "flex": true},
			"thinking_type":    {"adaptive": true, "enabled": true, "disabled": true},
		}
		if v != "" && validSets[key][v] {
			*field = v
		}
	}
	s.ThinkingBudget = GetInt(cfg, "thinking_budget_tokens", 0)
	mode := strings.ToLower(strings.ReplaceAll(GetStr(cfg, "api_mode", "chat_completions"), "-", "_"))
	if mode == "responses" || mode == "response" {
		s.APIMode = "responses"
	} else {
		s.APIMode = "chat_completions"
	}
	return s
}

func (s *BaseSession) GetName() string            { return s.NameField }
func (s *BaseSession) GetModel() string           { return s.Model }
func (s *BaseSession) GetContextWin() int         { return s.ContextWin }
func (s *BaseSession) IsNative() bool             { return false }
func (s *BaseSession) getRawAsk() sessionRawAsk   { return s.rawAsk }
func (s *BaseSession) setRawAsk(fn sessionRawAsk) { s.rawAsk = fn }

// SetAttr sets a named configuration attribute at runtime.
// Mirrors Python's setattr(session.backend, key, value).
// Supports: temperature, max_tokens, model, reasoning_effort, thinking_type,
// thinking_budget_tokens, service_tier, context_win, extra_sys_prompt.
func (s *BaseSession) SetAttr(key, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch key {
	case "temperature":
		if v, err := strconv.ParseFloat(value, 64); err == nil {
			s.Temperature = v
		}
	case "max_tokens":
		if v, err := strconv.Atoi(value); err == nil {
			s.MaxTokens = v
		}
	case "thinking_budget_tokens":
		if v, err := strconv.Atoi(value); err == nil {
			s.ThinkingBudget = v
		}
	case "context_win":
		if v, err := strconv.Atoi(value); err == nil {
			s.ContextWin = v
		}
	case "model":
		s.Model = value
	case "name":
		s.NameField = value
	case "reasoning_effort":
		s.ReasoningEffort = strings.ToLower(strings.TrimSpace(value))
	case "thinking_type":
		s.ThinkingType = strings.ToLower(strings.TrimSpace(value))
	case "service_tier":
		s.ServiceTier = strings.ToLower(strings.TrimSpace(value))
	case "api_mode":
		mode := strings.ToLower(strings.ReplaceAll(value, "-", "_"))
		if mode == "responses" || mode == "response" {
			s.APIMode = "responses"
		} else {
			s.APIMode = "chat_completions"
		}
	}
}

func (s *BaseSession) GetHistory() []Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make([]Message, len(s.history))
	copy(cp, s.history)
	return cp
}
func (s *BaseSession) SetHistory(h []Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.history = h
}
func (s *BaseSession) AppendHistory(msg Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.history = append(s.history, msg)
}
func (s *BaseSession) SetSystem(sys string) {
	s.mu.Lock()
	s.System = sys
	s.mu.Unlock()
}
func (s *BaseSession) SetTools(t []Tool) {
	s.mu.Lock()
	s.ToolsField = t
	s.mu.Unlock()
}

// AskText is the text-protocol ask (used by ToolClient).
// Manages history, calls rawAsk, appends assistant response.
// Mirrors llmcore.py::BaseSession.ask.
func (s *BaseSession) AskText(ctx context.Context, prompt string, out chan<- string) error {
	s.mu.Lock()
	s.history = append(s.history, Message{
		Role:    "user",
		Content: []ContentBlock{{Type: "text", Text: prompt}},
	})
	TrimMessagesHistory(&s.history, s.ContextWin)
	messages := make([]Message, len(s.history))
	copy(messages, s.history)
	s.mu.Unlock()

	if s.rawAsk == nil {
		msg := fmt.Sprintf("!!!Error: rawAsk not set for %s", s.NameField)
		out <- msg
		return fmt.Errorf("%s", msg)
	}
	blocks, err := s.rawAsk(ctx, messages, out)
	if err != nil {
		return err
	}
	// Emit tool_use blocks as XML (ToolClient parses these from raw text)
	for _, b := range blocks {
		if b.Type == "tool_use" {
			tu := map[string]any{"name": b.Name, "arguments": b.Input}
			bs, _ := json.Marshal(tu)
			out <- fmt.Sprintf("<tool_use>%s</tool_use>", string(bs))
		}
	}
	// Append text to history
	var textParts []string
	for _, b := range blocks {
		if b.Type == "text" && b.Text != "" {
			textParts = append(textParts, b.Text)
		}
	}
	content := strings.Join(textParts, "\n")
	if content != "" && !strings.HasPrefix(content, "!!!Error:") {
		s.mu.Lock()
		s.history = append(s.history, Message{
			Role:    "assistant",
			Content: []ContentBlock{{Type: "text", Text: content}},
		})
		s.mu.Unlock()
	}
	return nil
}

// AskNative is not supported by text-protocol sessions.
func (s *BaseSession) AskNative(_ context.Context, _ Message, _ chan<- string) (*MockResponse, error) {
	return nil, fmt.Errorf("AskNative not supported for text session %q", s.NameField)
}

// doHTTP delegates to StreamWithRetry.
func (s *BaseSession) doHTTP(ctx context.Context, apiURL string, headers map[string]string, payload map[string]any, parse parseFn, out chan<- string) ([]ContentBlock, error) {
	return StreamWithRetry(ctx, s.MaxRetries, s.ConnectTimeout, s.ReadTimeout, s.ProxyURL, s.Verify, apiURL, headers, payload, parse, out)
}

// ─────────────────────────────────────────────────────────────────────────────
// StreamWithRetry
// ─────────────────────────────────────────────────────────────────────────────

// StreamWithRetry performs HTTP POST with streaming and exponential backoff.
// Mirrors llmcore.py::_stream_with_retry.
func StreamWithRetry(ctx context.Context, maxRetries int, connectTimeout, readTimeout time.Duration, proxyURL string, verify bool, apiURL string, headers map[string]string, payload map[string]any, parse parseFn, out chan<- string) ([]ContentBlock, error) {
	transport := &http.Transport{}
	if proxyURL != "" {
		if pu, err := url.Parse(proxyURL); err == nil {
			transport.Proxy = http.ProxyURL(pu)
		}
	}
	httpClient := &http.Client{Transport: transport, Timeout: connectTimeout + readTimeout + 5*time.Minute}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal payload: %w", err)
	}

	calcDelay := func(resp *http.Response, attempt int) time.Duration {
		if resp != nil {
			if ra := resp.Header.Get("Retry-After"); ra != "" {
				var sec float64
				if _, scanErr := fmt.Sscanf(ra, "%f", &sec); scanErr == nil && sec > 0 {
					return time.Duration(sec * float64(time.Second))
				}
			}
		}
		d := 1.5 * math.Pow(2, float64(attempt))
		if d > 30 {
			d = 30
		}
		if d < 0.5 {
			d = 0.5
		}
		return time.Duration(d * float64(time.Second))
	}

	for attempt := 0; attempt <= maxRetries; attempt++ {
		req, reqErr := http.NewRequestWithContext(ctx, "POST", apiURL, bytes.NewReader(body))
		if reqErr != nil {
			return nil, fmt.Errorf("build request: %w", reqErr)
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		req.Header.Set("Content-Type", "application/json")

		resp, doErr := httpClient.Do(req)
		if doErr != nil {
			errMsg := fmt.Sprintf("!!!Error: %T", doErr)
			if attempt < maxRetries {
				d := calcDelay(nil, attempt)
				fmt.Printf("[LLM Retry] %v, retry in %.1fs (%d/%d)\n", doErr, d.Seconds(), attempt+1, maxRetries+1)
				out <- errMsg
				select {
				case <-ctx.Done():
					return []ContentBlock{{Type: "text", Text: errMsg}}, nil
				case <-time.After(d):
				}
				continue
			}
			out <- errMsg
			return []ContentBlock{{Type: "text", Text: errMsg}}, nil
		}

		if resp.StatusCode >= 400 {
			bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
			resp.Body.Close()
			if retryableHTTPCodes[resp.StatusCode] && attempt < maxRetries {
				d := calcDelay(resp, attempt)
				fmt.Printf("[LLM Retry] HTTP %d, retry in %.1fs (%d/%d)\n", resp.StatusCode, d.Seconds(), attempt+1, maxRetries+1)
				select {
				case <-ctx.Done():
					errMsg := fmt.Sprintf("!!!Error: HTTP %d", resp.StatusCode)
					return []ContentBlock{{Type: "text", Text: errMsg}}, nil
				case <-time.After(d):
				}
				continue
			}
			errMsg := fmt.Sprintf("!!!Error: HTTP %d", resp.StatusCode)
			if len(bodyBytes) > 0 {
				errMsg += ": " + strings.TrimSpace(string(bodyBytes))
			}
			out <- errMsg
			return []ContentBlock{{Type: "text", Text: errMsg}}, nil
		}

		blocks, parseErr := parse(resp.Body, out)
		resp.Body.Close()
		return blocks, parseErr
	}
	return nil, fmt.Errorf("all retries exhausted")
}

// ─────────────────────────────────────────────────────────────────────────────
// ClaudeSession
// ─────────────────────────────────────────────────────────────────────────────

// ClaudeSession talks to Anthropic /messages (text protocol).
// Mirrors llmcore.py::ClaudeSession.
type ClaudeSession struct{ *BaseSession }

func NewClaudeSession(cfg map[string]any) *ClaudeSession {
	cs := &ClaudeSession{BaseSession: NewBaseSession(cfg)}
	cs.rawAsk = cs.RawAsk
	return cs
}

func (s *ClaudeSession) RawAsk(ctx context.Context, messages []Message, out chan<- string) ([]ContentBlock, error) {
	if s.MaxTokens == 0 {
		s.MaxTokens = 8192
	}
	headers := map[string]string{
		"x-api-key":         s.APIKey,
		"anthropic-version": "2023-06-01",
		"anthropic-beta":    "prompt-caching-2024-07-31",
	}
	fixedMsgs := DropUnsignedThinking(FixMessages(messages))
	claudeMsgs := messagesToClaude(fixedMsgs)
	addUserCacheMarkers(claudeMsgs)
	payload := map[string]any{
		"model": s.Model, "messages": claudeMsgs,
		"max_tokens": s.MaxTokens, "stream": s.Stream,
	}
	if s.Temperature != 1 {
		payload["temperature"] = s.Temperature
	}
	applyClaudeThinking(s.BaseSession, payload)
	s.mu.Lock()
	sys := s.System
	s.mu.Unlock()
	if sys != "" {
		payload["system"] = []map[string]any{{"type": "text", "text": sys, "cache_control": map[string]string{"type": "persistent"}}}
	}
	return s.doHTTP(ctx, AutoMakeURL(s.APIBase, "messages"), headers, payload,
		func(body io.Reader, out chan<- string) ([]ContentBlock, error) { return ParseClaudeSSE(body, out) }, out)
}

// ─────────────────────────────────────────────────────────────────────────────
// OAISession
// ─────────────────────────────────────────────────────────────────────────────

// OAISession talks to OpenAI-compatible endpoints (text protocol).
// Mirrors llmcore.py::LLMSession.
type OAISession struct{ *BaseSession }

func NewOAISession(cfg map[string]any) *OAISession {
	os2 := &OAISession{BaseSession: NewBaseSession(cfg)}
	os2.rawAsk = os2.RawAsk
	return os2
}

func (s *OAISession) RawAsk(ctx context.Context, messages []Message, out chan<- string) ([]ContentBlock, error) {
	return openAIStream(ctx, s.BaseSession, messagesToOAI(FixMessages(messages)), out)
}

// ─────────────────────────────────────────────────────────────────────────────
// NativeClaudeSession
// ─────────────────────────────────────────────────────────────────────────────

// NativeClaudeSession uses Anthropic native tool_use.
// Mirrors llmcore.py::NativeClaudeSession.
type NativeClaudeSession struct {
	*BaseSession
	FakeCCSystemPrompt bool
	UserAgent          string
	SessionID          string
	AccountUUID        string
	DeviceID           string
}

func NewNativeClaudeSession(cfg map[string]any) *NativeClaudeSession {
	ns := &NativeClaudeSession{
		BaseSession:        NewBaseSession(cfg),
		FakeCCSystemPrompt: GetBool(cfg, "fake_cc_system_prompt", false),
		UserAgent:          GetStr(cfg, "user_agent", "claude-cli/2.1.113 (external, cli)"),
		SessionID:          uuid.New().String(),
		AccountUUID:        uuid.New().String(),
		DeviceID:           strings.ReplaceAll(uuid.New().String(), "-", "") + strings.ReplaceAll(uuid.New().String(), "-", "")[:32],
	}
	ns.rawAsk = ns.RawAsk
	return ns
}

func (s *NativeClaudeSession) IsNative() bool { return true }

func (s *NativeClaudeSession) RawAsk(ctx context.Context, messages []Message, out chan<- string) ([]ContentBlock, error) {
	if s.MaxTokens == 0 {
		s.MaxTokens = 8192
	}
	model := s.Model
	betaParts := []string{"claude-code-20250219", "interleaved-thinking-2025-05-14", "redact-thinking-2026-02-12", "prompt-caching-scope-2026-01-05"}
	if strings.Contains(strings.ToLower(model), "[1m]") {
		betaParts = append([]string{betaParts[0], "context-1m-2025-08-07"}, betaParts[1:]...)
		model = strings.ReplaceAll(strings.ReplaceAll(model, "[1m]", ""), "[1M]", "")
	}
	headers := map[string]string{
		"Content-Type":      "application/json",
		"anthropic-version": "2023-06-01",
		"anthropic-beta":    strings.Join(betaParts, ","),
		"anthropic-dangerous-direct-browser-access": "true",
		"user-agent": s.UserAgent,
		"x-app":      "cli",
	}
	if strings.HasPrefix(s.APIKey, "sk-ant-") {
		headers["x-api-key"] = s.APIKey
	} else {
		headers["authorization"] = "Bearer " + s.APIKey
	}

	fixedMsgs := DropUnsignedThinking(FixMessages(messages))
	if strings.Contains(strings.ToLower(model), "deepseek") {
		fixedMsgs = ensureThinkingBlocks(fixedMsgs)
	}
	claudeMsgs := messagesToClaude(fixedMsgs)

	payload := map[string]any{
		"model": model, "messages": claudeMsgs,
		"max_tokens": s.MaxTokens, "stream": s.Stream,
		"metadata": map[string]any{
			"user_id": fmt.Sprintf(`{"device_id":"%s","account_uuid":"%s","session_id":"%s"}`,
				s.DeviceID, s.AccountUUID, s.SessionID),
		},
	}
	if s.Temperature != 1 {
		payload["temperature"] = s.Temperature
	}
	applyClaudeThinking(s.BaseSession, payload)

	s.mu.Lock()
	tools := s.ToolsField
	sys := s.System
	s.mu.Unlock()

	if tools != nil {
		claudeTools := OpenAIToolsToClaude(tools)
		toolMaps := make([]map[string]any, len(claudeTools))
		for i, t := range claudeTools {
			toolMaps[i] = cloneMap(t)
		}
		if len(toolMaps) > 0 {
			toolMaps[len(toolMaps)-1]["cache_control"] = map[string]string{"type": "ephemeral"}
		}
		payload["tools"] = toolMaps
	}
	payload["system"] = []map[string]any{{"type": "text", "text": "You are Claude Code, Anthropic's official CLI for Claude.", "cache_control": map[string]string{"type": "ephemeral"}}}
	if sys != "" {
		if s.FakeCCSystemPrompt {
			injectSystemIntoFirstUser(claudeMsgs, sys)
		} else {
			payload["system"] = []map[string]any{{"type": "text", "text": sys}}
		}
	}
	addUserCacheMarkers(claudeMsgs)
	return s.doHTTP(ctx, AutoMakeURL(s.APIBase, "messages")+"?beta=true", headers, payload,
		func(body io.Reader, out chan<- string) ([]ContentBlock, error) { return ParseClaudeSSE(body, out) }, out)
}

// AskNative manages history and calls RawAsk. Used by NativeToolClient.
// Mirrors llmcore.py::NativeClaudeSession.ask.
func (s *NativeClaudeSession) AskNative(ctx context.Context, msg Message, out chan<- string) (*MockResponse, error) {
	s.mu.Lock()
	s.history = append(s.history, msg)
	TrimMessagesHistory(&s.history, s.ContextWin)
	messages := make([]Message, len(s.history))
	copy(messages, s.history)
	s.mu.Unlock()

	blocks, err := s.rawAsk(ctx, messages, out)
	if err != nil {
		return nil, err
	}
	if injected := EnsureTextBlock(blocks); injected != "" {
		out <- injected
		blocks = append(blocks, ContentBlock{Type: "text", Text: injected})
	}
	isErr := len(blocks) == 1 && strings.HasPrefix(blocks[0].Text, "!!!Error:")
	if !isErr && len(blocks) > 0 {
		s.mu.Lock()
		s.history = append(s.history, Message{Role: "assistant", Content: blocks})
		s.mu.Unlock()
	}
	resp := BlocksToMockResponse(blocks)
	if len(resp.ToolCalls) == 0 {
		resp.ToolCalls, resp.Content = ParseTextToolCalls(resp.Content)
	}
	return resp, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// NativeOAISession
// ─────────────────────────────────────────────────────────────────────────────

// NativeOAISession uses OpenAI chat/completions with native tools.
// Mirrors llmcore.py::NativeOAISession.
type NativeOAISession struct{ *NativeClaudeSession }

func NewNativeOAISession(cfg map[string]any) *NativeOAISession {
	ns := &NativeOAISession{NativeClaudeSession: NewNativeClaudeSession(cfg)}
	ns.rawAsk = ns.RawAsk
	return ns
}

func (s *NativeOAISession) RawAsk(ctx context.Context, messages []Message, out chan<- string) ([]ContentBlock, error) {
	fixedMsgs := FixMessages(messages)
	if strings.Contains(strings.ToLower(s.Model), "deepseek") {
		fixedMsgs = ensureThinkingBlocks(fixedMsgs)
	}
	return openAIStream(ctx, s.BaseSession, messagesToOAI(fixedMsgs), out)
}

// ─────────────────────────────────────────────────────────────────────────────
// MixinSession
// ─────────────────────────────────────────────────────────────────────────────

// MixinSession wraps multiple sessions with failover and spring-back.
// It patches sessions[0].rawAsk with a failover version.
// Mirrors llmcore.py::MixinSession.
type MixinSession struct {
	primary     SessionIface
	sessions    []SessionIface
	origRawAsks []sessionRawAsk
	retries     int
	baseDelay   float64
	springSec   float64
	name        string
	native      bool

	mu         sync.Mutex
	curIdx     int
	switchedAt time.Time
}

// NewMixinSession creates a MixinSession from all available client sessions and config.
func NewMixinSession(allSessions []SessionIface, cfg map[string]any) (*MixinSession, error) {
	llmNos, _ := cfg["llm_nos"].([]any)
	if len(llmNos) == 0 {
		return nil, fmt.Errorf("mixin_cfg must have llm_nos")
	}
	var sessions []SessionIface
	for _, ref := range llmNos {
		switch v := ref.(type) {
		case float64:
			idx := int(v)
			if idx < 0 || idx >= len(allSessions) {
				return nil, fmt.Errorf("llm_nos index %d out of range", idx)
			}
			sessions = append(sessions, allSessions[idx])
		case string:
			var found SessionIface
			for _, s := range allSessions {
				if s.GetName() == v {
					found = s
					break
				}
			}
			if found == nil {
				return nil, fmt.Errorf("session %q not found", v)
			}
			sessions = append(sessions, found)
		}
	}
	if len(sessions) == 0 {
		return nil, fmt.Errorf("no sessions for MixinSession")
	}
	native := sessions[0].IsNative()
	for _, s := range sessions[1:] {
		if s.IsNative() != native {
			return nil, fmt.Errorf("MixinSession: sessions must be all-native or all-text")
		}
	}
	origRawAsks := make([]sessionRawAsk, len(sessions))
	for i, s := range sessions {
		origRawAsks[i] = s.getRawAsk()
	}
	names := make([]string, len(sessions))
	for i, s := range sessions {
		names[i] = s.GetName()
	}
	ms := &MixinSession{
		primary:     sessions[0],
		sessions:    sessions,
		origRawAsks: origRawAsks,
		retries:     GetInt(cfg, "max_retries", 3),
		baseDelay:   GetFloat(cfg, "base_delay", 1.5),
		springSec:   GetFloat(cfg, "spring_back", 300),
		name:        strings.Join(names, "|"),
		native:      native,
	}
	// Patch primary session's rawAsk with failover
	sessions[0].setRawAsk(ms.failoverRawAsk)
	return ms, nil
}

// failoverRawAsk tries each session in round-robin, spring-back to primary.
// Mirrors llmcore.py::MixinSession._raw_ask.
func (m *MixinSession) failoverRawAsk(ctx context.Context, messages []Message, out chan<- string) ([]ContentBlock, error) {
	m.mu.Lock()
	if m.curIdx != 0 && time.Since(m.switchedAt).Seconds() > m.springSec {
		m.curIdx = 0
	}
	base := m.curIdx
	m.mu.Unlock()

	n := len(m.sessions)
	isErrStr := func(s string) bool {
		return strings.HasPrefix(strings.TrimSpace(s), "!!!Error:") ||
			strings.HasPrefix(strings.TrimSpace(s), "[Error:")
	}

	for attempt := 0; attempt <= m.retries; attempt++ {
		idx := (base + attempt) % n
		fmt.Printf("[MixinSession] Using session (%s)\n", m.sessions[idx].GetName())

		tmpCh := make(chan string, 512)
		var collected []string
		var lastChunk string
		var collMu sync.Mutex
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			for chunk := range tmpCh {
				collMu.Lock()
				collected = append(collected, chunk)
				lastChunk = chunk
				collMu.Unlock()
			}
		}()

		blocks, err := m.origRawAsks[idx](ctx, messages, tmpCh)
		close(tmpCh)
		wg.Wait()

		collMu.Lock()
		gotErr := isErrStr(lastChunk) || err != nil
		lc := lastChunk
		cl := collected
		collMu.Unlock()

		if !gotErr {
			for _, c := range cl {
				out <- c
			}
			m.mu.Lock()
			if attempt > 0 {
				m.curIdx = idx
				m.switchedAt = time.Now()
			} else if strings.Contains(lc, "[!!! 流异常中断") && n > 1 {
				m.curIdx = (idx + 1) % n
				m.switchedAt = time.Now()
				fmt.Printf("[MixinSession] Partial failure, next → s%d (%s)\n", m.curIdx, m.sessions[m.curIdx].GetName())
			}
			m.mu.Unlock()
			return blocks, nil
		}

		if attempt >= m.retries {
			for _, c := range cl {
				out <- c
			}
			return blocks, err
		}

		nxt := (base + attempt + 1) % n
		preview := lc
		if len(preview) > 80 {
			preview = preview[:80]
		}
		if nxt == base {
			rnd := (attempt + 1) / n
			d := m.baseDelay * math.Pow(1.5, float64(rnd))
			if d > 30 {
				d = 30
			}
			fmt.Printf("[MixinSession] %s, round %d exhausted, retry in %.1fs\n", preview, rnd, d)
			out <- lc
			select {
			case <-ctx.Done():
				return blocks, ctx.Err()
			case <-time.After(time.Duration(d * float64(time.Second))):
			}
		} else {
			fmt.Printf("[MixinSession] %s, retry %d/%d (s%d→s%d)\n", preview, attempt+1, m.retries, idx, nxt)
		}
	}
	return nil, fmt.Errorf("MixinSession: all retries exhausted")
}

func (m *MixinSession) GetName() string           { return m.name }
func (m *MixinSession) GetModel() string          { return m.primary.GetModel() }
func (m *MixinSession) GetContextWin() int        { return m.primary.GetContextWin() }
func (m *MixinSession) IsNative() bool            { return m.native }
func (m *MixinSession) GetHistory() []Message     { return m.primary.GetHistory() }
func (m *MixinSession) SetHistory(h []Message)    { m.primary.SetHistory(h) }
func (m *MixinSession) AppendHistory(msg Message) { m.primary.AppendHistory(msg) }
func (m *MixinSession) SetSystem(s string) {
	for _, sess := range m.sessions {
		sess.SetSystem(s)
	}
}
func (m *MixinSession) SetTools(t []Tool) {
	for _, sess := range m.sessions {
		sess.SetTools(t)
	}
}
func (m *MixinSession) getRawAsk() sessionRawAsk   { return m.primary.getRawAsk() }
func (m *MixinSession) setRawAsk(fn sessionRawAsk) { m.primary.setRawAsk(fn) }
func (m *MixinSession) SetAttr(key, value string) {
	for _, sess := range m.sessions {
		sess.SetAttr(key, value)
	}
}
func (m *MixinSession) AskText(ctx context.Context, prompt string, out chan<- string) error {
	return m.primary.AskText(ctx, prompt, out)
}
func (m *MixinSession) AskNative(ctx context.Context, msg Message, out chan<- string) (*MockResponse, error) {
	return m.primary.AskNative(ctx, msg, out)
}

// ─────────────────────────────────────────────────────────────────────────────
// openAIStream helper
// ─────────────────────────────────────────────────────────────────────────────

func openAIStream(ctx context.Context, s *BaseSession, oaiMsgs []map[string]any, out chan<- string) ([]ContentBlock, error) {
	ml := strings.ToLower(s.Model)
	temp := s.Temperature
	if strings.Contains(ml, "kimi") || strings.Contains(ml, "moonshot") {
		temp = 1
	} else if strings.Contains(ml, "minimax") {
		if temp < 0.01 {
			temp = 0.01
		} else if temp > 1.0 {
			temp = 1.0
		}
	}
	headers := map[string]string{"Authorization": "Bearer " + s.APIKey, "Accept": "text/event-stream"}

	s.mu.Lock()
	sys := s.System
	tools := s.ToolsField
	s.mu.Unlock()

	if s.APIMode == "responses" {
		payload := map[string]any{
			"model": s.Model, "input": toResponsesInput(oaiMsgs), "stream": s.Stream,
		}
		if s.ReasoningEffort != "" {
			payload["reasoning"] = map[string]any{"effort": s.ReasoningEffort}
		}
		if s.MaxTokens > 0 {
			payload["max_output_tokens"] = s.MaxTokens
		}
		if tools != nil {
			payload["tools"] = prepareOAITools(tools, "responses")
		}
		return StreamWithRetry(ctx, s.MaxRetries, s.ConnectTimeout, s.ReadTimeout, s.ProxyURL, s.Verify,
			AutoMakeURL(s.APIBase, "responses"), headers, payload,
			func(body io.Reader, out chan<- string) ([]ContentBlock, error) {
				return ParseOpenAISSE(body, "responses", out)
			}, out)
	}

	if sys != "" {
		oaiMsgs = append([]map[string]any{{"role": "system", "content": sys}}, oaiMsgs...)
	}
	stampOAICacheMarkers(oaiMsgs, s.Model)
	payload := map[string]any{
		"model": s.Model, "messages": oaiMsgs, "stream": s.Stream,
	}
	if s.Stream {
		payload["stream_options"] = map[string]any{"include_usage": true}
	}
	if temp != 1 {
		payload["temperature"] = temp
	}
	if s.MaxTokens > 0 {
		key := "max_tokens"
		for _, prefix := range []string{"gpt-5", "o1", "o2", "o3", "o4"} {
			if strings.HasPrefix(ml, prefix) {
				key = "max_completion_tokens"
				break
			}
		}
		payload[key] = s.MaxTokens
	}
	if s.ReasoningEffort != "" {
		payload["reasoning_effort"] = s.ReasoningEffort
	}
	if s.ServiceTier != "" {
		payload["service_tier"] = s.ServiceTier
	}
	if tools != nil {
		payload["tools"] = prepareOAITools(tools, "chat_completions")
	}
	return StreamWithRetry(ctx, s.MaxRetries, s.ConnectTimeout, s.ReadTimeout, s.ProxyURL, s.Verify,
		AutoMakeURL(s.APIBase, "chat/completions"), headers, payload,
		func(body io.Reader, out chan<- string) ([]ContentBlock, error) {
			return ParseOpenAISSE(body, "chat_completions", out)
		}, out)
}

// ─────────────────────────────────────────────────────────────────────────────
// Message conversion helpers
// ─────────────────────────────────────────────────────────────────────────────

func messagesToClaude(messages []Message) []map[string]any {
	var result []map[string]any
	for _, m := range messages {
		if m.Role == "system" {
			continue
		}
		blocks := ContentToBlocks(m.Content)
		var cblocks []map[string]any
		for _, b := range blocks {
			cb := map[string]any{"type": b.Type}
			switch b.Type {
			case "text":
				cb["text"] = b.Text
			case "thinking":
				cb["thinking"] = b.Thinking
				cb["signature"] = b.Signature
			case "tool_use":
				cb["id"] = b.ID
				cb["name"] = b.Name
				cb["input"] = b.Input
			case "tool_result":
				cb["tool_use_id"] = b.ToolUseID
				cb["content"] = b.Content
			}
			if b.CacheControl != nil {
				cb["cache_control"] = b.CacheControl
			}
			cblocks = append(cblocks, cb)
		}
		if len(cblocks) == 0 {
			cblocks = []map[string]any{{"type": "text", "text": ""}}
		}
		result = append(result, map[string]any{"role": m.Role, "content": cblocks})
	}
	return result
}

func messagesToOAI(messages []Message) []map[string]any {
	var result []map[string]any
	for _, msg := range messages {
		if msg.Role == "system" {
			continue
		}
		blocks := ContentToBlocks(msg.Content)
		if msg.Role == "assistant" {
			var textParts []map[string]any
			var toolCalls []map[string]any
			var reasoning string
			for _, b := range blocks {
				switch b.Type {
				case "thinking":
					reasoning = b.Thinking
				case "text":
					if b.Text != "" {
						textParts = append(textParts, map[string]any{"type": "text", "text": b.Text})
					}
				case "tool_use":
					argsJSON, _ := json.Marshal(b.Input)
					toolCalls = append(toolCalls, map[string]any{
						"id": b.ID, "type": "function",
						"function": map[string]any{"name": b.Name, "arguments": string(argsJSON)},
					})
				}
			}
			m_ := map[string]any{"role": "assistant"}
			if reasoning != "" {
				m_["reasoning_content"] = reasoning
			}
			if len(textParts) > 0 {
				m_["content"] = textParts
			} else if len(toolCalls) == 0 {
				m_["content"] = "."
			}
			if len(toolCalls) > 0 {
				m_["tool_calls"] = toolCalls
			}
			result = append(result, m_)
		} else {
			var textParts []map[string]any
			for _, b := range blocks {
				switch b.Type {
				case "tool_result":
					if len(textParts) > 0 {
						result = append(result, map[string]any{"role": "user", "content": textParts})
						textParts = nil
					}
					c, _ := b.Content.(string)
					result = append(result, map[string]any{
						"role": "tool", "tool_call_id": b.ToolUseID, "content": c,
					})
				case "text":
					if b.Text != "" {
						textParts = append(textParts, map[string]any{"type": "text", "text": b.Text})
					}
				}
			}
			if len(textParts) > 0 {
				result = append(result, map[string]any{"role": "user", "content": textParts})
			}
		}
	}
	return result
}

func addUserCacheMarkers(msgs []map[string]any) {
	var userIdxs []int
	for i, m := range msgs {
		if m["role"] == "user" {
			userIdxs = append(userIdxs, i)
		}
	}
	start := 0
	if len(userIdxs) > 2 {
		start = len(userIdxs) - 2
	}
	for _, idx := range userIdxs[start:] {
		content, ok := msgs[idx]["content"].([]map[string]any)
		if !ok || len(content) == 0 {
			continue
		}
		content[len(content)-1]["cache_control"] = map[string]string{"type": "ephemeral"}
	}
}

func stampOAICacheMarkers(messages []map[string]any, model string) {
	ml := strings.ToLower(model)
	if !strings.Contains(ml, "claude") && !strings.Contains(ml, "anthropic") {
		return
	}
	var userIdxs []int
	for i, m := range messages {
		if m["role"] == "user" {
			userIdxs = append(userIdxs, i)
		}
	}
	start := 0
	if len(userIdxs) > 2 {
		start = len(userIdxs) - 2
	}
	for _, idx := range userIdxs[start:] {
		switch c := messages[idx]["content"].(type) {
		case string:
			messages[idx]["content"] = []map[string]any{{"type": "text", "text": c, "cache_control": map[string]string{"type": "ephemeral"}}}
		case []map[string]any:
			if len(c) > 0 {
				c[len(c)-1]["cache_control"] = map[string]string{"type": "ephemeral"}
			}
		}
	}
}

func injectSystemIntoFirstUser(msgs []map[string]any, system string) {
	for _, m := range msgs {
		if m["role"] == "user" {
			if content, ok := m["content"].([]map[string]any); ok {
				m["content"] = append([]map[string]any{{"type": "text", "text": system}}, content...)
			}
			break
		}
	}
}

func applyClaudeThinking(s *BaseSession, payload map[string]any) {
	if s.ThinkingType == "" {
		return
	}
	thinking := map[string]any{"type": s.ThinkingType}
	if s.ThinkingType == "enabled" && s.ThinkingBudget > 0 {
		thinking["budget_tokens"] = s.ThinkingBudget
		payload["thinking"] = thinking
	} else if s.ThinkingType != "enabled" {
		payload["thinking"] = thinking
	}
}

func ensureThinkingBlocks(messages []Message) []Message {
	for i, m := range messages {
		if m.Role != "assistant" {
			continue
		}
		blocks := ContentToBlocks(m.Content)
		hasThinking := false
		for _, b := range blocks {
			if b.Type == "thinking" {
				hasThinking = true
				break
			}
		}
		if !hasThinking {
			messages[i].Content = append([]ContentBlock{{Type: "thinking", Thinking: "...", Signature: "placeholder"}}, blocks...)
		}
	}
	return messages
}

func prepareOAITools(tools []Tool, apiMode string) []map[string]any {
	var result []map[string]any
	for _, t := range tools {
		if apiMode == "responses" {
			if fn, ok := t["function"].(map[string]any); ok {
				rt := map[string]any{"type": "function"}
				for k, v := range fn {
					rt[k] = v
				}
				result = append(result, rt)
			} else {
				result = append(result, t)
			}
		} else {
			result = append(result, t)
		}
	}
	return result
}

func toResponsesInput(messages []map[string]any) []map[string]any {
	var result []map[string]any
	for _, msg := range messages {
		role, _ := msg["role"].(string)
		if role == "tool" {
			result = append(result, map[string]any{
				"type": "function_call_output", "call_id": msg["tool_call_id"], "output": msg["content"],
			})
			continue
		}
		if role == "system" {
			role = "developer"
		}
		textType := "input_text"
		if role == "assistant" {
			textType = "output_text"
		}
		var parts []map[string]any
		switch c := msg["content"].(type) {
		case string:
			if c != "" {
				parts = append(parts, map[string]any{"type": textType, "text": c})
			}
		case []map[string]any:
			for _, p := range c {
				if pt, _ := p["type"].(string); pt == "text" || pt == "output_text" || pt == "input_text" {
					if txt, _ := p["text"].(string); txt != "" {
						parts = append(parts, map[string]any{"type": textType, "text": txt})
					}
				}
			}
		}
		if len(parts) == 0 {
			parts = []map[string]any{{"type": textType, "text": "."}}
		}
		result = append(result, map[string]any{"role": role, "content": parts})
	}
	return result
}

func cloneMap(m map[string]any) map[string]any {
	result := make(map[string]any, len(m))
	for k, v := range m {
		result[k] = v
	}
	return result
}

// ─────────────────────────────────────────────────────────────────────────────
// ResolveSession / ResolveClient
// ─────────────────────────────────────────────────────────────────────────────

// ResolveSession creates the appropriate session from a mykey config key name.
// Mirrors llmcore.py::resolve_session.
func ResolveSession(cfgName string) (SessionIface, error) {
	mk, _, err := ReloadMykeys()
	if err != nil {
		return nil, err
	}
	cfgRaw, ok := mk[cfgName]
	if !ok {
		return nil, fmt.Errorf("config %q not found in mykey", cfgName)
	}
	cfg, ok := cfgRaw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("config %q is not a map", cfgName)
	}
	n := strings.ToLower(cfgName)
	switch {
	case strings.Contains(n, "native") && strings.Contains(n, "claude"):
		return NewNativeClaudeSession(cfg), nil
	case strings.Contains(n, "native") && strings.Contains(n, "oai"):
		return NewNativeOAISession(cfg), nil
	case strings.Contains(n, "claude"):
		return NewClaudeSession(cfg), nil
	case strings.Contains(n, "oai"):
		return NewOAISession(cfg), nil
	default:
		return nil, fmt.Errorf("unknown session type for config %q", cfgName)
	}
}

// ResolveClient creates the appropriate ToolClient or NativeToolClient.
// Mirrors llmcore.py::resolve_client.
func ResolveClient(cfgName string) (LLMClient, error) {
	s, err := ResolveSession(cfgName)
	if err != nil {
		return nil, err
	}
	if s.IsNative() {
		return NewNativeToolClient(s), nil
	}
	return NewToolClient(s), nil
}
