//go:build integration

// Integration tests for the llm package.
// Run with: go test -tags integration -v -timeout 120s ./internal/llm/
//
// Requirements:
//   - mykey.json in project root (or CWD) containing "native_oai_config" key
//     (see mykey_template.json for format)
//   - LLM server reachable at the configured apibase URL

package llm_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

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

const integrationTimeout = 90 * time.Second

// resolveNativeOAI loads the NativeOAISession from mykey.json.
func resolveNativeOAI(t *testing.T) llm.SessionIface {
	t.Helper()
	chdirToProjectRoot(t)
	s, err := llm.ResolveSession("native_oai_config")
	if err != nil {
		t.Skipf("mykey.json missing or native_oai_config not found: %v", err)
	}
	return s
}

// ── AskNative ────────────────────────────────────────────────────────────────

// TestIntegration_NativeOAISession_AskNative_ReturnsResponse sends a simple
// message through AskNative and checks that a non-empty text response arrives.
func TestIntegration_NativeOAISession_AskNative_ReturnsResponse(t *testing.T) {
	s := resolveNativeOAI(t)

	ctx, cancel := context.WithTimeout(context.Background(), integrationTimeout)
	defer cancel()

	msg := llm.Message{
		Role: "user",
		Content: []llm.ContentBlock{
			{Type: "text", Text: "Reply with the single word: pong"},
		},
	}
	out := make(chan string, 256)
	var chunks []string
	done := make(chan struct{})
	go func() {
		defer close(done)
		for c := range out {
			chunks = append(chunks, c)
		}
	}()

	resp, err := s.AskNative(ctx, msg, out)
	close(out)
	<-done

	if err != nil {
		t.Fatalf("AskNative error: %v", err)
	}
	if resp == nil {
		t.Fatal("AskNative returned nil response")
	}

	fullText := strings.Join(chunks, "")
	if strings.TrimSpace(fullText) == "" {
		t.Error("expected non-empty streamed text, got empty")
	}
	t.Logf("response: %q", fullText)
}

// ── AskText ──────────────────────────────────────────────────────────────────

// TestIntegration_NativeOAISession_AskText_ReturnsText exercises the text-
// protocol path (BaseSession.AskText) on the same native OAI backend.
func TestIntegration_NativeOAISession_AskText_ReturnsText(t *testing.T) {
	s := resolveNativeOAI(t)

	ctx, cancel := context.WithTimeout(context.Background(), integrationTimeout)
	defer cancel()

	out := make(chan string, 256)
	var chunks []string
	done := make(chan struct{})
	go func() {
		defer close(done)
		for c := range out {
			chunks = append(chunks, c)
		}
	}()

	err := s.AskText(ctx, "Reply with the single word: ping", out)
	close(out)
	<-done

	if err != nil {
		t.Fatalf("AskText error: %v", err)
	}
	got := strings.Join(chunks, "")
	if strings.TrimSpace(got) == "" {
		t.Error("expected non-empty response, got empty")
	}
	t.Logf("response: %q", got)
}

// ── NativeToolClient.Chat ────────────────────────────────────────────────────

// TestIntegration_NativeToolClient_Chat_NoTools sends a plain chat message
// through NativeToolClient.Chat and verifies the response is non-empty.
func TestIntegration_NativeToolClient_Chat_NoTools(t *testing.T) {
	s := resolveNativeOAI(t)

	ntc := llm.NewNativeToolClient(s)

	ctx, cancel := context.WithTimeout(context.Background(), integrationTimeout)
	defer cancel()

	messages := []map[string]any{
		{"role": "user", "content": "Say 'hello integration' only."},
	}
	out := make(chan string, 256)
	var chunks []string
	done := make(chan struct{})
	go func() {
		defer close(done)
		for c := range out {
			chunks = append(chunks, c)
		}
	}()

	resp, err := ntc.Chat(ctx, messages, nil, out)
	close(out)
	<-done

	if err != nil {
		t.Fatalf("Chat error: %v", err)
	}
	if resp == nil {
		t.Fatal("Chat returned nil response")
	}
	got := strings.Join(chunks, "")
	if strings.TrimSpace(got) == "" {
		t.Error("expected non-empty streamed text")
	}
	t.Logf("response: %q", got)
}

// ── ResolveClient ────────────────────────────────────────────────────────────

// TestIntegration_ResolveClient_NativeOAI verifies that ResolveClient produces
// a working NativeToolClient backed by the local Qwen model.
func TestIntegration_ResolveClient_NativeOAI(t *testing.T) {
	c, err := llm.ResolveClient("native_oai_config")
	if err != nil {
		t.Skipf("ResolveClient: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), integrationTimeout)
	defer cancel()

	messages := []map[string]any{
		{"role": "user", "content": "What is 1+1? Reply with the number only."},
	}
	out := make(chan string, 256)
	var chunks []string
	done := make(chan struct{})
	go func() {
		defer close(done)
		for c := range out {
			chunks = append(chunks, c)
		}
	}()

	resp, err := c.Chat(ctx, messages, nil, out)
	close(out)
	<-done

	if err != nil {
		t.Fatalf("Chat error: %v", err)
	}
	if resp == nil {
		t.Fatal("Chat returned nil")
	}
	got := strings.Join(chunks, "")
	if !strings.Contains(got, "2") {
		t.Logf("response did not contain '2': %q", got)
	}
	t.Logf("1+1 response: %q", got)
}

// ── Multi-turn history ───────────────────────────────────────────────────────

// TestIntegration_NativeOAISession_MultiTurn verifies that the session retains
// history across two consecutive AskNative calls.
func TestIntegration_NativeOAISession_MultiTurn(t *testing.T) {
	s := resolveNativeOAI(t)

	ctx, cancel := context.WithTimeout(context.Background(), integrationTimeout)
	defer cancel()

	call := func(text string) string {
		t.Helper()
		msg := llm.Message{
			Role:    "user",
			Content: []llm.ContentBlock{{Type: "text", Text: text}},
		}
		out := make(chan string, 256)
		var chunks []string
		done := make(chan struct{})
		go func() {
			defer close(done)
			for c := range out {
				chunks = append(chunks, c)
			}
		}()
		if _, err := s.AskNative(ctx, msg, out); err != nil {
			t.Errorf("AskNative error: %v", err)
		}
		close(out)
		<-done
		return strings.Join(chunks, "")
	}

	r1 := call("Remember the word: ZEPHYR. Just say 'OK'.")
	t.Logf("turn 1: %q", r1)
	if strings.TrimSpace(r1) == "" {
		t.Error("turn 1: expected non-empty response")
	}

	r2 := call("What word did I ask you to remember? Reply with just that word.")
	t.Logf("turn 2: %q", r2)
	if !strings.Contains(strings.ToUpper(r2), "ZEPHYR") {
		t.Errorf("expected ZEPHYR in response, got: %q", r2)
	}

	// Verify history was accumulated
	hist := s.GetHistory()
	if len(hist) < 4 { // user, assistant, user, assistant
		t.Errorf("expected ≥4 history entries, got %d", len(hist))
	}
}
