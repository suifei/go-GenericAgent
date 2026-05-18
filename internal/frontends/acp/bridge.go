// Package acp implements the Agent Communication Protocol (ACP) bridge.
// It exposes GenericAgent over stdio using JSON-RPC 2.0.
// Mirrors genericagent/frontends/genericagent_acp_bridge.py 1:1.
package acp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/go-GenericAgent/go-GenericAgent/internal/agent"
)

// ─────────────────────────────────────────────────────────────────────────────
// Constants
// ─────────────────────────────────────────────────────────────────────────────

const (
	JSONRPCVersion     = "2.0"
	ACPProtocolVersion = 1
)

// ─────────────────────────────────────────────────────────────────────────────
// Helpers
// ─────────────────────────────────────────────────────────────────────────────

func eprint(args ...any) {
	fmt.Fprintln(os.Stderr, args...)
}

func makeTextBlock(text string) map[string]any {
	return map[string]any{"type": "text", "text": text}
}

func makeSessionUpdate(sessionID string, update map[string]any) map[string]any {
	return map[string]any{
		"jsonrpc": JSONRPCVersion,
		"method":  "session/update",
		"params":  map[string]any{"sessionId": sessionID, "update": update},
	}
}

func compactJSON(obj map[string]any) string {
	b, _ := json.Marshal(obj)
	return string(b)
}

func parseJSONRPCLine(line string) map[string]any {
	line = strings.TrimSpace(line)
	if line == "" {
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(line), &obj); err != nil {
		return nil
	}
	return obj
}

func contentBlocksToText(blocks []any) string {
	var parts []string
	for _, raw := range blocks {
		b, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		switch b["type"] {
		case "text":
			if t, ok := b["text"].(string); ok && t != "" {
				parts = append(parts, t)
			}
		case "resource_link":
			name := strOr(b, "name", "resource")
			uri := strOr(b, "uri", "")
			desc := strOr(b, "description", "")
			parts = append(parts, strings.TrimSpace(fmt.Sprintf("[ResourceLink] %s: %s\n%s", name, uri, desc)))
		case "resource":
			uri := strOr(b, "uri", "resource")
			if t, ok := b["text"].(string); ok && t != "" {
				parts = append(parts, fmt.Sprintf("[Resource] %s\n%s", uri, t))
			} else {
				parts = append(parts, "[Resource] "+uri)
			}
		case "image":
			uri := strOr(b, "uri", "inline-image")
			parts = append(parts, "[Image omitted] "+uri)
		default:
			parts = append(parts, fmt.Sprintf("[Unsupported content block: %v]", b["type"]))
		}
	}
	return strings.Join(filterEmpty(parts), "\n\n")
}

func jsonrpcError(code int, message string, reqID any, data any) map[string]any {
	errObj := map[string]any{"code": code, "message": message}
	if data != nil {
		errObj["data"] = data
	}
	return map[string]any{"jsonrpc": JSONRPCVersion, "id": reqID, "error": errObj}
}

func jsonrpcResult(reqID any, result any) map[string]any {
	return map[string]any{"jsonrpc": JSONRPCVersion, "id": reqID, "result": result}
}

func strOr(m map[string]any, k, def string) string {
	if v, ok := m[k].(string); ok {
		return v
	}
	return def
}

func filterEmpty(ss []string) []string {
	var out []string
	for _, s := range ss {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// ─────────────────────────────────────────────────────────────────────────────
// Session state
// ─────────────────────────────────────────────────────────────────────────────

type sessionState struct {
	sessionID       string
	cwd             string
	ag              *agent.GenericAgent
	currentPromptID any
	promptMu        sync.Mutex
}

// ─────────────────────────────────────────────────────────────────────────────
// Bridge
// ─────────────────────────────────────────────────────────────────────────────

// Bridge is the ACP stdio bridge.
type Bridge struct {
	llmNo      int
	out        io.Writer // binary stdout for ACP JSON-RPC
	writeMu    sync.Mutex
	sessions   map[string]*sessionState
	sessionsMu sync.RWMutex
	shutdown   bool
}

// New creates a new Bridge.
// Mirrors genericagent_acp_bridge.py::GenericAgentAcpBridge.__init__.
func New(llmNo int) *Bridge {
	return &Bridge{
		llmNo:    llmNo,
		out:      os.Stdout,
		sessions: make(map[string]*sessionState),
	}
}

// SetOutput replaces the JSON-RPC output writer.
// Default is os.Stdout.  Call before any Dispatch/Serve invocation.
// Useful for integration testing: redirect output to a bytes.Buffer.
func (b *Bridge) SetOutput(w io.Writer) {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	b.out = w
}

// Dispatch processes a single raw JSON-RPC line and writes the response to
// the bridge's output writer.  Empty / malformed lines are silently ignored.
// This allows callers to drive the bridge without owning stdin (tests, embeds).
func (b *Bridge) Dispatch(line string) {
	msg := parseJSONRPCLine(line)
	if msg != nil {
		b.handleMessage(msg)
	}
}

func (b *Bridge) writeMessage(msg map[string]any) {
	payload := compactJSON(msg)
	raw := payload + "\n"
	method := msg["method"]
	if method == nil {
		method = msg["id"]
	}
	eprint("[ACP-BRIDGE] >>>", payload[:min(len(payload), 500)])
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	if _, err := fmt.Fprint(b.out, raw); err != nil {
		eprint("[ACP-BRIDGE] WRITE FAILED:", err)
	}
}

func (b *Bridge) newAgent() *agent.GenericAgent {
	ag := agent.NewGenericAgent()
	ag.NextLLM(b.llmNo)
	go ag.Run()
	return ag
}

// ─────────────────────────────────────────────────────────────────────────────
// Method handlers
// ─────────────────────────────────────────────────────────────────────────────

func (b *Bridge) handleInitialize(reqID any, params map[string]any) {
	result := map[string]any{
		"protocolVersion": ACPProtocolVersion,
		"agentCapabilities": map[string]any{
			"loadSession": false,
			"mcpCapabilities": map[string]any{
				"http": false,
				"sse":  false,
			},
			"promptCapabilities": map[string]any{
				"image":           false,
				"audio":           false,
				"embeddedContext": false,
			},
			"sessionCapabilities": map[string]any{},
		},
		"agentInfo": map[string]any{
			"name":    "go-GenericAgent-acp",
			"title":   "go-GenericAgent (GenericAgent Go)",
			"version": "0.1.0",
		},
		"authMethods": []any{},
	}
	b.writeMessage(jsonrpcResult(reqID, result))
}

func (b *Bridge) handleSessionNew(reqID any, params map[string]any) {
	cwd := strOr(params, "cwd", "")
	if cwd == "" {
		b.writeMessage(jsonrpcError(-32602, "cwd is required", reqID, nil))
		return
	}
	if !filepath.IsAbs(cwd) {
		cwd, _ = filepath.Abs(cwd)
	}
	sessionID := "ga_" + uuid.New().String()
	ag := b.newAgent()
	sess := &sessionState{
		sessionID: sessionID,
		cwd:       cwd,
		ag:        ag,
	}
	b.sessionsMu.Lock()
	b.sessions[sessionID] = sess
	b.sessionsMu.Unlock()
	b.writeMessage(jsonrpcResult(reqID, map[string]any{
		"sessionId":     sessionID,
		"modes":         nil,
		"configOptions": nil,
	}))
}

func (b *Bridge) handleSessionPrompt(reqID any, params map[string]any) {
	sessionID := strOr(params, "sessionId", "")
	b.sessionsMu.RLock()
	sess := b.sessions[sessionID]
	b.sessionsMu.RUnlock()
	if sess == nil {
		b.writeMessage(jsonrpcError(-32602, "unknown sessionId", reqID, nil))
		return
	}
	rawBlocks, _ := params["prompt"].([]any)
	if rawBlocks == nil {
		b.writeMessage(jsonrpcError(-32602, "prompt must be an array", reqID, nil))
		return
	}
	promptText := contentBlocksToText(rawBlocks)
	if promptText == "" {
		b.writeMessage(jsonrpcError(-32602, "prompt must contain text or supported content", reqID, nil))
		return
	}

	sess.promptMu.Lock()
	if sess.currentPromptID != nil {
		sess.promptMu.Unlock()
		b.writeMessage(jsonrpcError(-32603, "session already has an active prompt", reqID, nil))
		return
	}
	sess.currentPromptID = reqID
	sess.promptMu.Unlock()

	go func() {
		stopReason := "end_turn"
		defer func() {
			if r := recover(); r != nil {
				eprint("[ACP-BRIDGE] panic in prompt goroutine:", r)
			}
			sess.promptMu.Lock()
			finishedID := sess.currentPromptID
			sess.currentPromptID = nil
			sess.promptMu.Unlock()
			if finishedID != nil {
				b.writeMessage(jsonrpcResult(finishedID, map[string]any{"stopReason": stopReason}))
			}
		}()
		outCh := sess.ag.PutTask(promptText, "acp", nil)
		b.drainAgentQueue(sess, outCh)
	}()
}

func (b *Bridge) drainAgentQueue(sess *sessionState, outCh chan agent.TaskResult) {
	sentAny := false
	for result := range outCh {
		if result.Next != "" && result.Done == "" {
			sentAny = true
			b.writeMessage(makeSessionUpdate(sess.sessionID, map[string]any{
				"sessionUpdate": "agent_message_chunk",
				"content":       makeTextBlock(result.Next),
			}))
		}
		if result.Done != "" {
			if !sentAny && result.Done != "" {
				b.writeMessage(makeSessionUpdate(sess.sessionID, map[string]any{
					"sessionUpdate": "agent_message_chunk",
					"content":       makeTextBlock(result.Done),
				}))
			}
			return
		}
	}
}

func (b *Bridge) handleSessionCancel(params map[string]any) {
	sessionID := strOr(params, "sessionId", "")
	b.sessionsMu.RLock()
	sess := b.sessions[sessionID]
	b.sessionsMu.RUnlock()
	if sess == nil {
		return
	}
	sess.promptMu.Lock()
	active := sess.currentPromptID != nil
	sess.promptMu.Unlock()
	if active {
		sess.ag.Abort()
	}
}

func (b *Bridge) handleMessage(msg map[string]any) {
	method, _ := msg["method"].(string)
	reqID := msg["id"]
	params, _ := msg["params"].(map[string]any)
	if params == nil {
		params = map[string]any{}
	}

	defer func() {
		if r := recover(); r != nil {
			eprint("[ACP-BRIDGE] panic handling", method, r)
			if reqID != nil {
				b.writeMessage(jsonrpcError(-32603, fmt.Sprintf("internal error: %v", r), reqID, nil))
			}
		}
	}()

	switch method {
	case "initialize":
		b.handleInitialize(reqID, params)
	case "session/new":
		b.handleSessionNew(reqID, params)
	case "session/prompt":
		b.handleSessionPrompt(reqID, params)
	case "session/cancel":
		b.handleSessionCancel(params)
	case "session/load":
		b.writeMessage(jsonrpcError(-32601, "session/load not supported", reqID, nil))
	case "session/list":
		b.writeMessage(jsonrpcError(-32601, "session/list not supported", reqID, nil))
	case "session/close":
		b.writeMessage(jsonrpcResult(reqID, map[string]any{}))
	case "":
		if reqID != nil {
			b.writeMessage(jsonrpcError(-32600, "invalid request", reqID, nil))
		}
	default:
		if reqID != nil {
			b.writeMessage(jsonrpcError(-32601, "method not found: "+method, reqID, nil))
		}
	}
}

// Serve runs the JSON-RPC read loop on stdin.
// Mirrors genericagent_acp_bridge.py::GenericAgentAcpBridge.serve.
func (b *Bridge) Serve() {
	eprint("[ACP-BRIDGE] bridge started")
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		line := scanner.Text()
		msg := parseJSONRPCLine(line)
		if msg == nil {
			continue
		}
		b.handleMessage(msg)
		if b.shutdown {
			break
		}
	}
	eprint("[ACP-BRIDGE] bridge stopped")
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
