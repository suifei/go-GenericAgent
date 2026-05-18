package langfuse_test

import (
	"testing"

	"github.com/go-GenericAgent/go-GenericAgent/internal/plugins/langfuse"
)

// ─── NewFromMap ───────────────────────────────────────────────────────────────

func TestNewFromMap_ValidConfig(t *testing.T) {
	m := map[string]any{
		"public_key": "pk-lf-test",
		"secret_key": "sk-lf-test",
		"host":       "https://cloud.langfuse.com",
	}
	c := langfuse.NewFromMap(m)
	if c == nil {
		t.Error("NewFromMap: expected non-nil client for valid config")
	}
}

func TestNewFromMap_Nil(t *testing.T) {
	c := langfuse.NewFromMap(nil)
	if c != nil {
		t.Error("NewFromMap nil: expected nil client")
	}
}

func TestNewFromMap_MissingPublicKey(t *testing.T) {
	m := map[string]any{
		"secret_key": "sk-lf-test",
		"host":       "https://cloud.langfuse.com",
	}
	c := langfuse.NewFromMap(m)
	if c != nil {
		t.Error("NewFromMap missing public_key: expected nil client")
	}
}

func TestNewFromMap_MissingSecretKey(t *testing.T) {
	m := map[string]any{
		"public_key": "pk-lf-test",
		"host":       "https://cloud.langfuse.com",
	}
	c := langfuse.NewFromMap(m)
	if c != nil {
		t.Error("NewFromMap missing secret_key: expected nil client")
	}
}

func TestNewFromMap_DefaultHost(t *testing.T) {
	// No host provided — should still create client (default host applied)
	m := map[string]any{
		"public_key": "pk-lf-test",
		"secret_key": "sk-lf-test",
	}
	c := langfuse.NewFromMap(m)
	if c == nil {
		t.Error("NewFromMap default host: expected non-nil client")
	}
}

// ─── New ─────────────────────────────────────────────────────────────────────

func TestNew_InvalidConfig_NoKeys(t *testing.T) {
	c := langfuse.New(langfuse.Config{})
	if c != nil {
		t.Error("New empty config: expected nil client")
	}
}

func TestNew_ValidConfig(t *testing.T) {
	c := langfuse.New(langfuse.Config{
		PublicKey: "pk-lf-test",
		SecretKey: "sk-lf-test",
	})
	if c == nil {
		t.Error("New valid config: expected non-nil client")
	}
}

// ─── NewAgentTracer ───────────────────────────────────────────────────────────

func TestNewAgentTracer_NilClientReturnsNil(t *testing.T) {
	tr := langfuse.NewAgentTracer(nil)
	if tr != nil {
		t.Error("NewAgentTracer nil client: expected nil tracer")
	}
}

func TestNewAgentTracer_ValidClient(t *testing.T) {
	c := langfuse.New(langfuse.Config{PublicKey: "pk", SecretKey: "sk"})
	tr := langfuse.NewAgentTracer(c)
	if tr == nil {
		t.Error("NewAgentTracer valid: expected non-nil tracer")
	}
}

// ─── AgentTracer interface smoke test ─────────────────────────────────────────

func TestAgentTracer_StartEndTask_NoNetwork(t *testing.T) {
	// Use a non-existent host so sends fail silently (fire-and-forget)
	c := langfuse.New(langfuse.Config{
		PublicKey: "pk-test",
		SecretKey: "sk-test",
		Host:      "http://127.0.0.1:19999", // nothing listening
	})
	tr := langfuse.NewAgentTracer(c)

	span := tr.StartTask("test task input")
	if span == nil {
		t.Error("StartTask: expected non-nil span")
	}
	// EndTask must not panic and Flush must not block indefinitely
	tr.EndTask(span, "task output")
	tr.Flush() // waits for in-flight (failing) sends to complete
}

func TestAgentTracer_StartTool_WithoutActiveTask(t *testing.T) {
	c := langfuse.New(langfuse.Config{
		PublicKey: "pk-test",
		SecretKey: "sk-test",
		Host:      "http://127.0.0.1:19999",
	})
	tr := langfuse.NewAgentTracer(c)

	// StartTool without a prior StartTask returns nil (no traceID)
	span := tr.StartTool("bash", map[string]any{"cmd": "ls"})
	if span != nil {
		t.Error("StartTool without active task: expected nil span")
	}
	// EndTool with nil span must not panic
	tr.EndTool(nil, "result")
}

func TestAgentTracer_StartTool_WithActiveTask(t *testing.T) {
	c := langfuse.New(langfuse.Config{
		PublicKey: "pk-test",
		SecretKey: "sk-test",
		Host:      "http://127.0.0.1:19999",
	})
	tr := langfuse.NewAgentTracer(c)
	taskSpan := tr.StartTask("input for tool test")
	if taskSpan == nil {
		t.Fatal("StartTask: expected non-nil span")
	}
	toolSpan := tr.StartTool("bash", map[string]any{"cmd": "ls"})
	if toolSpan == nil {
		t.Error("StartTool after active task: expected non-nil span")
	}
	tr.EndTool(toolSpan, "output")
	tr.EndTask(taskSpan, "done")
}

func TestAgentTracer_Flush_NoNetwork_NoBlock(t *testing.T) {
	c := langfuse.New(langfuse.Config{
		PublicKey: "pk-test",
		SecretKey: "sk-test",
		Host:      "http://127.0.0.1:19999",
	})
	tr := langfuse.NewAgentTracer(c)
	tr.Flush() // nothing enqueued; should return immediately
}
