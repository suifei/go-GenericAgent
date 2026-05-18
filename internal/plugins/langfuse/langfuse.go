// Package langfuse provides an optional Langfuse observability plugin.
// Mirrors genericagent/plugins/langfuse_tracing.py.
//
// Activation: set "langfuse_config" in mykey.json:
//
//	"langfuse_config": {
//	  "public_key": "pk-lf-...",
//	  "secret_key": "sk-lf-...",
//	  "host": "https://cloud.langfuse.com"
//	}
//
// The Tracer implements agent.Tracer so it can be attached to GenericAgentHandler.
// All calls to the Langfuse API are fire-and-forget via background goroutines;
// call Flush() to wait for pending sends before process exit.
package langfuse

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Config mirrors the langfuse_config dict in mykey.json.
type Config struct {
	PublicKey string `json:"public_key"`
	SecretKey string `json:"secret_key"`
	Host      string `json:"host"`
}

// Client is a minimal Langfuse REST API client.
// It batches events and sends them via POST /api/public/ingestion.
type Client struct {
	cfg    Config
	mu     sync.Mutex
	batch  []event
	wg     sync.WaitGroup
	client *http.Client
}

// New creates a new Langfuse client. Returns nil if cfg is invalid.
func New(cfg Config) *Client {
	if cfg.PublicKey == "" || cfg.SecretKey == "" {
		return nil
	}
	if cfg.Host == "" {
		cfg.Host = "https://cloud.langfuse.com"
	}
	return &Client{
		cfg:    cfg,
		client: &http.Client{Timeout: 10 * time.Second},
	}
}

// NewFromMap creates a Client from a map[string]any (mykey.json value).
func NewFromMap(m map[string]any) *Client {
	if m == nil {
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	var cfg Config
	if err := json.Unmarshal(b, &cfg); err != nil {
		return nil
	}
	return New(cfg)
}

// ── Low-level event types ────────────────────────────────────────────────────

type event struct {
	ID        string         `json:"id"`
	Type      string         `json:"type"`
	Timestamp string         `json:"timestamp"`
	Body      map[string]any `json:"body"`
}

func newEvent(typ string, body map[string]any) event {
	return event{
		ID:        uuid.NewString(),
		Type:      typ,
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		Body:      body,
	}
}

func (c *Client) enqueue(evts ...event) {
	c.mu.Lock()
	c.batch = append(c.batch, evts...)
	pending := c.batch
	c.batch = nil
	c.mu.Unlock()

	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		c.send(pending)
	}()
}

func (c *Client) send(evts []event) {
	payload := map[string]any{"batch": evts}
	body, err := json.Marshal(payload)
	if err != nil {
		return
	}
	url := c.cfg.Host + "/api/public/ingestion"
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return
	}
	creds := base64.StdEncoding.EncodeToString([]byte(c.cfg.PublicKey + ":" + c.cfg.SecretKey))
	req.Header.Set("Authorization", "Basic "+creds)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return
	}
	resp.Body.Close()
}

// Flush waits for all in-flight sends to complete.
func (c *Client) Flush() {
	c.wg.Wait()
}

// ── Span types ───────────────────────────────────────────────────────────────

// Span is a handle returned by StartX; used to end/update the span.
type Span struct {
	traceID string
	spanID  string
	name    string
	typ     string // "trace" | "generation" | "span"
	client  *Client
	startAt time.Time
}

// ── Trace / generation / tool span creation ───────────────────────────────────

// StartTask creates a root trace + agent span. Returns a *Span handle.
func (c *Client) StartTask(userInput string) *Span {
	traceID := uuid.NewString()
	spanID := uuid.NewString()
	input := truncStr(userInput, 10000)

	c.enqueue(
		newEvent("trace-create", map[string]any{
			"id":    traceID,
			"name":  "agent.task",
			"input": input,
		}),
		newEvent("observation-create", map[string]any{
			"id":      spanID,
			"traceId": traceID,
			"type":    "SPAN",
			"name":    "agent.task",
			"input":   input,
		}),
	)
	return &Span{traceID: traceID, spanID: spanID, name: "agent.task", typ: "span", client: c, startAt: time.Now()}
}

// EndTask ends the root agent trace span with the final output.
func (c *Client) EndTask(s *Span, output string) {
	if s == nil {
		return
	}
	c.enqueue(newEvent("observation-update", map[string]any{
		"id":      s.spanID,
		"traceId": s.traceID,
		"output":  truncStr(output, 10000),
		"endTime": time.Now().UTC().Format(time.RFC3339Nano),
		"latency": time.Since(s.startAt).Milliseconds(),
	}))
}

// StartTool creates a tool observation span. Returns a *Span handle.
func (c *Client) StartTool(traceID, name string, args map[string]any) *Span {
	spanID := uuid.NewString()
	inputJSON, _ := json.Marshal(args)
	c.enqueue(newEvent("observation-create", map[string]any{
		"id":      spanID,
		"traceId": traceID,
		"type":    "SPAN",
		"name":    name,
		"input":   string(inputJSON),
	}))
	return &Span{traceID: traceID, spanID: spanID, name: name, typ: "span", client: c, startAt: time.Now()}
}

// EndTool ends a tool span.
func (c *Client) EndTool(s *Span, result any) {
	if s == nil {
		return
	}
	out, _ := json.Marshal(result)
	c.enqueue(newEvent("observation-update", map[string]any{
		"id":      s.spanID,
		"traceId": s.traceID,
		"output":  truncStr(string(out), 5000),
		"endTime": time.Now().UTC().Format(time.RFC3339Nano),
		"latency": time.Since(s.startAt).Milliseconds(),
	}))
}

// StartGeneration records an LLM call as a generation observation.
func (c *Client) StartGeneration(traceID, prompt string) *Span {
	spanID := uuid.NewString()
	c.enqueue(newEvent("observation-create", map[string]any{
		"id":      spanID,
		"traceId": traceID,
		"type":    "GENERATION",
		"name":    "llm.chat",
		"input":   truncStr(prompt, 20000),
	}))
	return &Span{traceID: traceID, spanID: spanID, name: "llm.chat", typ: "generation", client: c, startAt: time.Now()}
}

// EndGeneration ends an LLM generation span.
func (c *Client) EndGeneration(s *Span, output string, usageInput, usageOutput int) {
	if s == nil {
		return
	}
	body := map[string]any{
		"id":      s.spanID,
		"traceId": s.traceID,
		"output":  truncStr(output, 20000),
		"endTime": time.Now().UTC().Format(time.RFC3339Nano),
		"latency": time.Since(s.startAt).Milliseconds(),
	}
	if usageInput > 0 || usageOutput > 0 {
		body["usage"] = map[string]int{
			"input":  usageInput,
			"output": usageOutput,
		}
	}
	c.enqueue(newEvent("observation-update", body))
}

// ── agent.Tracer adapter ──────────────────────────────────────────────────────

// AgentTracer wraps Client to implement agent.Tracer.
// The current trace ID is stored per goroutine via a simple sync.Map keyed by goroutine token.
// For simplicity, we use a single shared traceID for the active task.
type AgentTracer struct {
	client  *Client
	mu      sync.Mutex
	traceID string // set during StartTask, cleared by EndTask
}

// NewAgentTracer creates an AgentTracer from a langfuse.Client.
func NewAgentTracer(c *Client) *AgentTracer {
	if c == nil {
		return nil
	}
	return &AgentTracer{client: c}
}

// StartTask implements agent.Tracer.
func (t *AgentTracer) StartTask(userInput string) any {
	s := t.client.StartTask(userInput)
	t.mu.Lock()
	t.traceID = s.traceID
	t.mu.Unlock()
	return s
}

// EndTask implements agent.Tracer.
func (t *AgentTracer) EndTask(span any, output string) {
	if s, ok := span.(*Span); ok {
		t.client.EndTask(s, output)
	}
	t.mu.Lock()
	t.traceID = ""
	t.mu.Unlock()
}

// StartTool implements agent.Tracer.
func (t *AgentTracer) StartTool(name string, args map[string]any) any {
	t.mu.Lock()
	tid := t.traceID
	t.mu.Unlock()
	if tid == "" {
		return nil
	}
	return t.client.StartTool(tid, name, args)
}

// EndTool implements agent.Tracer.
func (t *AgentTracer) EndTool(span any, result any) {
	if s, ok := span.(*Span); ok {
		t.client.EndTool(s, result)
	}
}

// Flush implements agent.Tracer.
func (t *AgentTracer) Flush() {
	t.client.Flush()
}

// ── helpers ───────────────────────────────────────────────────────────────────

func truncStr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return fmt.Sprintf("%s... [truncated %d chars]", s[:n], len(s)-n)
}
