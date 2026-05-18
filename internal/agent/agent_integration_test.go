//go:build integration

// Integration tests for the agent package.
// Run with: go test -tags integration -v -timeout 180s ./internal/agent/
//
// Requirements:
//   - mykey.json in project root containing "native_oai_config" key
//   - LLM server reachable at the configured apibase URL
//
// Note: These tests spin up a real GenericAgent with a real LLM backend.
// They verify end-to-end task processing without any mocking.

package agent_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/go-GenericAgent/go-GenericAgent/internal/agent"
	"github.com/go-GenericAgent/go-GenericAgent/internal/llm"
)

// chdirToProjectRoot temporarily changes the working directory to the
// project root (the directory containing go.mod) for the duration of
// the test. Restored automatically via t.Chdir().
func chdirToProjectRoot(t *testing.T) {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	dir := filepath.Dir(file)
	for i := 0; i < 10; i++ {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			t.Chdir(dir)
			return
		}
		dir = filepath.Dir(dir)
	}
	t.Fatalf("could not find project root (go.mod) starting from %s", filepath.Dir(file))
}

const agentIntegrationTimeout = 120 * time.Second

// skipIfNoLLM checks that mykey.json / native_oai_config is available.
func skipIfNoLLM(t *testing.T) {
	t.Helper()
	chdirToProjectRoot(t)
	_, err := llm.ResolveSession("native_oai_config")
	if err != nil {
		t.Skipf("native_oai_config not available: %v", err)
	}
}

// ── PutTask ──────────────────────────────────────────────────────────────────

// TestIntegration_GenericAgent_PutTask_SimpleQuestion creates a real
// GenericAgent, starts its run loop, submits a simple question (no tool use
// expected), and asserts that a non-empty response is received within timeout.
func TestIntegration_GenericAgent_PutTask_SimpleQuestion(t *testing.T) {
	skipIfNoLLM(t)

	ag := agent.NewGenericAgent()
	go ag.Run()

	outCh := ag.PutTask("Reply with the single word: pong. No tools needed.", "integration_test", nil)

	timer := time.NewTimer(agentIntegrationTimeout)
	defer timer.Stop()

	var chunks []string
	var gotDone bool
loop:
	for {
		select {
		case result, ok := <-outCh:
			if !ok {
				break loop
			}
			if result.Next != "" {
				chunks = append(chunks, result.Next)
			}
			if result.Done != "" {
				gotDone = true
				break loop
			}
		case <-timer.C:
			t.Fatal("timed out waiting for agent response")
		}
	}

	if !gotDone && len(chunks) == 0 {
		t.Error("agent returned no output")
	}
	full := strings.Join(chunks, "")
	if strings.TrimSpace(full) == "" {
		t.Error("expected non-empty agent response")
	}
	t.Logf("agent response: %q", full)
}

// TestIntegration_GenericAgent_PutTask_TwoQuestions verifies that a second
// task can be submitted after the first completes (queue and loop are reusable).
func TestIntegration_GenericAgent_PutTask_TwoQuestions(t *testing.T) {
	skipIfNoLLM(t)

	ag := agent.NewGenericAgent()
	go ag.Run()

	drain := func(ch chan agent.TaskResult) string {
		t.Helper()
		timer := time.NewTimer(agentIntegrationTimeout)
		defer timer.Stop()
		var buf []string
		for {
			select {
			case r, ok := <-ch:
				if !ok {
					return strings.Join(buf, "")
				}
				if r.Next != "" {
					buf = append(buf, r.Next)
				}
				if r.Done != "" {
					return strings.Join(buf, "")
				}
			case <-timer.C:
				t.Fatal("timed out")
				return ""
			}
		}
	}

	r1 := drain(ag.PutTask("Say 'first'.", "integration_test", nil))
	t.Logf("Q1: %q", r1)
	if strings.TrimSpace(r1) == "" {
		t.Error("Q1: empty response")
	}

	r2 := drain(ag.PutTask("Say 'second'.", "integration_test", nil))
	t.Logf("Q2: %q", r2)
	if strings.TrimSpace(r2) == "" {
		t.Error("Q2: empty response")
	}
}

// TestIntegration_GenericAgent_LLMClientAvailable verifies that after loading
// mykey.json, the agent reports a non-nil LLM client.
func TestIntegration_GenericAgent_LLMClientAvailable(t *testing.T) {
	skipIfNoLLM(t)

	ag := agent.NewGenericAgent()
	c := ag.GetCurrentLLMClient()
	if c == nil {
		t.Error("expected non-nil LLM client after loading mykey.json")
	} else {
		t.Logf("LLM client name: %s", c.GetName())
	}
}
