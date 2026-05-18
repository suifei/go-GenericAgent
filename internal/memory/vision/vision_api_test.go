package vision_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	vision "github.com/go-GenericAgent/go-GenericAgent/internal/memory/vision"
)

// ─── helpers ─────────────────────────────────────────────────────────────────

// writeTempPNG creates a small (4×4) PNG file and returns its path.
func writeTempPNG(t *testing.T, w, h int, c color.Color) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	f, err := os.CreateTemp(t.TempDir(), "test*.png")
	if err != nil {
		t.Fatal(err)
	}
	f.Write(buf.Bytes())
	f.Close()
	return f.Name()
}

// writeTempJPEG creates a small JPEG file and returns its path.
func writeTempJPEG(t *testing.T) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.NRGBA{R: 100, G: 150, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	f, err := os.CreateTemp(t.TempDir(), "test*.jpg")
	if err != nil {
		t.Fatal(err)
	}
	f.Write(buf.Bytes())
	f.Close()
	return f.Name()
}

// ─── PrepareImage ────────────────────────────────────────────────────────────

func TestPrepareImage_PNG_SmallImage(t *testing.T) {
	path := writeTempPNG(t, 4, 4, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
	b64, err := vision.PrepareImage(path, 1440000)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(b64) == 0 {
		t.Fatal("expected non-empty base64 string")
	}
}

func TestPrepareImage_JPEG_SmallImage(t *testing.T) {
	path := writeTempJPEG(t)
	b64, err := vision.PrepareImage(path, 1440000)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(b64) == 0 {
		t.Fatal("expected non-empty base64 string")
	}
}

func TestPrepareImage_ResizesLargeImage(t *testing.T) {
	// Create 100×100 = 10,000 pixel image; limit to 100 pixels → should resize
	path := writeTempPNG(t, 100, 100, color.NRGBA{G: 200, A: 255})
	b64, err := vision.PrepareImage(path, 100)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(b64) == 0 {
		t.Fatal("expected non-empty base64 after resize")
	}
}

func TestPrepareImage_ReturnsValidBase64(t *testing.T) {
	path := writeTempPNG(t, 2, 2, color.White)
	b64, err := vision.PrepareImage(path, 1440000)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// base64 contains only [A-Za-z0-9+/=]
	for _, ch := range b64 {
		if !strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/=", ch) {
			t.Fatalf("non-base64 character %q in output", ch)
		}
	}
}

func TestPrepareImage_MissingFile(t *testing.T) {
	_, err := vision.PrepareImage(filepath.Join(t.TempDir(), "nonexistent.png"), 1440000)
	if err == nil {
		t.Fatal("expected error for missing file, got nil")
	}
}

func TestPrepareImage_InvalidFile(t *testing.T) {
	f, _ := os.CreateTemp(t.TempDir(), "bad*.png")
	f.WriteString("not an image")
	f.Close()
	_, err := vision.PrepareImage(f.Name(), 1440000)
	if err == nil {
		t.Fatal("expected error for invalid image data, got nil")
	}
}

// ─── AskVision — unknown backend ─────────────────────────────────────────────

func TestAskVision_UnknownBackend(t *testing.T) {
	path := writeTempPNG(t, 4, 4, color.White)
	_, err := vision.AskVision(path, "test", 10, 1440000, "bogus", vision.BackendConfig{})
	if err == nil {
		t.Fatal("expected error for unknown backend")
	}
	if !strings.Contains(err.Error(), "unknown backend") {
		t.Errorf("error should mention 'unknown backend', got: %v", err)
	}
}

// ─── AskVision — HTTP mock (Claude) ──────────────────────────────────────────

func TestAskVision_Claude_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		resp := map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": "hello from claude"},
			},
		}
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	path := writeTempPNG(t, 4, 4, color.White)
	cfg := vision.BackendConfig{
		APIBase: srv.URL,
		APIKey:  "test-key",
		Model:   "claude-test",
	}
	got, err := vision.AskVision(path, "describe", 10, 1440000, "claude", cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "hello from claude" {
		t.Errorf("want 'hello from claude', got %q", got)
	}
}

func TestAskVision_Claude_HTTP4xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
	}))
	defer srv.Close()

	path := writeTempPNG(t, 4, 4, color.White)
	cfg := vision.BackendConfig{APIBase: srv.URL, APIKey: "bad"}
	_, err := vision.AskVision(path, "test", 10, 1440000, "claude", cfg)
	if err == nil {
		t.Fatal("expected error for 401 response")
	}
	if !strings.Contains(err.Error(), "claude API 401") {
		t.Errorf("error should mention 'claude API 401', got: %v", err)
	}
}

func TestAskVision_Claude_EmptyContent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"content": []any{}})
	}))
	defer srv.Close()

	path := writeTempPNG(t, 4, 4, color.White)
	cfg := vision.BackendConfig{APIBase: srv.URL}
	_, err := vision.AskVision(path, "test", 10, 1440000, "claude", cfg)
	if err == nil || !strings.Contains(err.Error(), "no content") {
		t.Errorf("expected 'no content' error, got: %v", err)
	}
}

// ─── AskVision — HTTP mock (OpenAI-compat) ───────────────────────────────────

func TestAskVision_OpenAI_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		resp := map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"content": "openai says hello"}},
			},
		}
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	path := writeTempPNG(t, 4, 4, color.White)
	cfg := vision.BackendConfig{APIBase: srv.URL, APIKey: "sk-test", Model: "gpt-4o"}
	got, err := vision.AskVision(path, "hello", 10, 1440000, "openai", cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "openai says hello" {
		t.Errorf("want 'openai says hello', got %q", got)
	}
}

func TestAskVision_ModelScope_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		resp := map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"content": "ms result"}},
			},
		}
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	path := writeTempPNG(t, 4, 4, color.White)
	cfg := vision.BackendConfig{APIBase: srv.URL, Model: "qwen-vl"}
	got, err := vision.AskVision(path, "test", 10, 1440000, "modelscope", cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "ms result" {
		t.Errorf("got %q", got)
	}
}

func TestAskVision_OpenAI_EmptyChoices(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{}})
	}))
	defer srv.Close()

	path := writeTempPNG(t, 4, 4, color.White)
	cfg := vision.BackendConfig{APIBase: srv.URL}
	_, err := vision.AskVision(path, "test", 10, 1440000, "openai", cfg)
	if err == nil || !strings.Contains(err.Error(), "no choices") {
		t.Errorf("expected 'no choices' error, got: %v", err)
	}
}

func TestAskVision_OpenAI_HTTP5xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "internal server error", http.StatusInternalServerError)
	}))
	defer srv.Close()

	path := writeTempPNG(t, 4, 4, color.White)
	cfg := vision.BackendConfig{APIBase: srv.URL}
	_, err := vision.AskVision(path, "test", 10, 1440000, "openai", cfg)
	if err == nil {
		t.Fatal("expected error for 500 response")
	}
	if !strings.Contains(err.Error(), "openai API 500") {
		t.Errorf("error should mention 'openai API 500', got: %v", err)
	}
}
