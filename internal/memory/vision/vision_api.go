// Package vision implements the vision API client.
// Mirrors memory/vision_api.template.py.
//
// Usage:
//
//	result := vision.AskVision("path/to/image.jpg", "描述这张图片", 60, 1440000, "claude")
package vision

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

func init() {
	// ensure png decoder is registered
	_ = png.Decode
}

// BackendConfig holds the API credentials for one backend.
type BackendConfig struct {
	APIBase string
	APIKey  string
	Model   string
	Proxy   string
}

// AskVision sends an image + prompt to the specified backend and returns the
// model's text response. backend must be "claude", "openai", or "modelscope".
func AskVision(imagePath, prompt string, timeout, maxPixels int, backend string, cfg BackendConfig) (string, error) {
	b64, err := PrepareImage(imagePath, maxPixels)
	if err != nil {
		return "", fmt.Errorf("image processing failed: %w", err)
	}

	client := buildClient(cfg.Proxy, timeout)

	switch backend {
	case "claude":
		return callClaude(client, b64, prompt, cfg, timeout)
	case "openai", "modelscope":
		return callOpenAICompat(client, b64, prompt, cfg, timeout)
	default:
		return "", fmt.Errorf("unknown backend %q: choose claude, openai, or modelscope", backend)
	}
}

// PrepareImage loads the image at path, resizes it so total pixels ≤ maxPixels,
// converts to RGB, encodes as JPEG quality-80, and returns the base64 string.
func PrepareImage(imagePath string, maxPixels int) (string, error) {
	f, err := os.Open(imagePath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	img, _, err := image.Decode(f)
	if err != nil {
		return "", fmt.Errorf("decode image: %w", err)
	}

	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w*h > maxPixels {
		scale := math.Sqrt(float64(maxPixels) / float64(w*h))
		newW := int(float64(w) * scale)
		newH := int(float64(h) * scale)
		img = resizeNearest(img, newW, newH)
		fmt.Printf("  resize: %dx%d → %dx%d\n", w, h, newW, newH)
	}

	// Convert to NRGBA/RGB (flatten alpha)
	rgb := image.NewNRGBA(img.Bounds())
	bgColor := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	draw.Draw(rgb, rgb.Bounds(), image.NewUniform(bgColor), image.Point{}, draw.Src)
	draw.Draw(rgb, rgb.Bounds(), img, img.Bounds().Min, draw.Over)

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, rgb, &jpeg.Options{Quality: 80}); err != nil {
		return "", fmt.Errorf("jpeg encode: %w", err)
	}
	fmt.Printf("  base64: %.1fKB\n", float64(buf.Len())/1024)
	return base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// resizeNearest performs nearest-neighbour resize. For production use a
// proper resampling library; this keeps the package dependency-free.
func resizeNearest(src image.Image, newW, newH int) image.Image {
	dst := image.NewNRGBA(image.Rect(0, 0, newW, newH))
	srcB := src.Bounds()
	srcW := srcB.Dx()
	srcH := srcB.Dy()
	for y := 0; y < newH; y++ {
		for x := 0; x < newW; x++ {
			sx := srcB.Min.X + x*srcW/newW
			sy := srcB.Min.Y + y*srcH/newH
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}

// buildClient constructs an http.Client with optional proxy and timeout.
func buildClient(proxy string, timeout int) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if proxy != "" {
		proxyURL, err := url.Parse(proxy)
		if err == nil {
			transport.Proxy = http.ProxyURL(proxyURL)
		}
	}
	return &http.Client{
		Transport: transport,
		Timeout:   time.Duration(timeout) * time.Second,
	}
}

// ─── Claude API ─────────────────────────────────────────────────────────────

type claudeRequest struct {
	Model     string           `json:"model"`
	MaxTokens int              `json:"max_tokens"`
	Messages  []claudeMessage  `json:"messages"`
}

type claudeMessage struct {
	Role    string         `json:"role"`
	Content []claudeContent `json:"content"`
}

type claudeContent struct {
	Type   string              `json:"type"`
	Source *claudeImageSource  `json:"source,omitempty"`
	Text   string              `json:"text,omitempty"`
}

type claudeImageSource struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type"`
	Data      string `json:"data"`
}

func callClaude(client *http.Client, b64, prompt string, cfg BackendConfig, maxTokens int) (string, error) {
	if maxTokens <= 0 {
		maxTokens = 1024
	}
	payload := claudeRequest{
		Model:     cfg.Model,
		MaxTokens: maxTokens,
		Messages: []claudeMessage{{
			Role: "user",
			Content: []claudeContent{
				{Type: "image", Source: &claudeImageSource{Type: "base64", MediaType: "image/jpeg", Data: b64}},
				{Type: "text", Text: prompt},
			},
		}},
	}
	body, _ := json.Marshal(payload)
	apiBase := strings.TrimRight(cfg.APIBase, "/")
	req, err := http.NewRequest("POST", apiBase+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("x-api-key", cfg.APIKey)
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("content-type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		rb, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("claude API %d: %s", resp.StatusCode, rb)
	}
	var result struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("decode claude response: %w", err)
	}
	if len(result.Content) == 0 {
		return "", fmt.Errorf("claude response has no content")
	}
	return result.Content[0].Text, nil
}

// ─── OpenAI-compatible API ───────────────────────────────────────────────────

type oaiRequest struct {
	Model    string       `json:"model"`
	Messages []oaiMessage `json:"messages"`
}

type oaiMessage struct {
	Role    string       `json:"role"`
	Content []oaiContent `json:"content"`
}

type oaiContent struct {
	Type     string        `json:"type"`
	Text     string        `json:"text,omitempty"`
	ImageURL *oaiImageURL  `json:"image_url,omitempty"`
}

type oaiImageURL struct {
	URL string `json:"url"`
}

func callOpenAICompat(client *http.Client, b64, prompt string, cfg BackendConfig, _ int) (string, error) {
	payload := oaiRequest{
		Model: cfg.Model,
		Messages: []oaiMessage{{
			Role: "user",
			Content: []oaiContent{
				{Type: "text", Text: prompt},
				{Type: "image_url", ImageURL: &oaiImageURL{URL: "data:image/jpeg;base64," + b64}},
			},
		}},
	}
	body, _ := json.Marshal(payload)
	apiBase := strings.TrimRight(cfg.APIBase, "/")
	req, err := http.NewRequest("POST", apiBase+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		rb, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("openai API %d: %s", resp.StatusCode, rb)
	}
	var result struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("decode openai response: %w", err)
	}
	if len(result.Choices) == 0 {
		return "", fmt.Errorf("openai response has no choices")
	}
	return result.Choices[0].Message.Content, nil
}
