package wechat

import (
	"bytes"
	"crypto/aes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// ── AES-ECB roundtrip ─────────────────────────────────────────────────────────

func TestAESECB_RoundTrip(t *testing.T) {
	// AES-128 requires 16-byte key
	key := []byte("0123456789abcdef") // 16 bytes
	plain := []byte("hello wechat bot")

	enc, err := aesECBEncrypt(key, plain)
	if err != nil {
		t.Fatalf("aesECBEncrypt: %v", err)
	}
	if bytes.Equal(enc, plain) {
		t.Error("ciphertext should differ from plaintext")
	}

	dec, err := aesECBDecrypt(key, enc)
	if err != nil {
		t.Fatalf("aesECBDecrypt: %v", err)
	}
	if !bytes.Equal(dec, plain) {
		t.Errorf("decrypted %q != original %q", dec, plain)
	}
}

func TestAESECB_BadKeySize(t *testing.T) {
	_, err := aesECBEncrypt([]byte("tooshort"), []byte("data"))
	if err == nil {
		t.Error("expected error for invalid AES key size")
	}
}

func TestAESECBDecrypt_BadCiphertextLength(t *testing.T) {
	key := []byte("0123456789abcdef")
	_, err := aesECBDecrypt(key, []byte("not-a-multiple-of-16-len-here"))
	if err == nil {
		t.Error("expected error for ciphertext not divisible by block size")
	}
}

func TestAESECB_LargePayload(t *testing.T) {
	key := []byte("fedcba9876543210")           // 16 bytes
	plain := bytes.Repeat([]byte("ABCDE"), 200) // 1000 bytes

	enc, err := aesECBEncrypt(key, plain)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	dec, err := aesECBDecrypt(key, enc)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if !bytes.Equal(dec, plain) {
		t.Error("large payload roundtrip failed")
	}
}

// ── ExtractText ───────────────────────────────────────────────────────────────

func makeMsg(msgType int, text string) map[string]any {
	return map[string]any{
		"message_type": float64(msgType),
		"item_list": []any{
			map[string]any{
				"type": float64(1), // itemText = 1
				"text_item": map[string]any{
					"text": text,
				},
			},
		},
	}
}

func TestExtractText_PlainMessage(t *testing.T) {
	msg := makeMsg(msgUser, "Hello bot!")
	got := ExtractText(msg)
	if got != "Hello bot!" {
		t.Errorf("ExtractText = %q, want %q", got, "Hello bot!")
	}
}

func TestExtractText_EmptyItemList(t *testing.T) {
	msg := map[string]any{
		"message_type": float64(msgUser),
		"item_list":    []any{},
	}
	got := ExtractText(msg)
	if got != "" {
		t.Errorf("ExtractText of empty item list = %q, want empty", got)
	}
}

func TestExtractText_NonTextItemSkipped(t *testing.T) {
	msg := map[string]any{
		"message_type": float64(msgUser),
		"item_list": []any{
			map[string]any{
				"type":       float64(2), // itemImage
				"image_item": map[string]any{},
			},
		},
	}
	got := ExtractText(msg)
	if got != "" {
		t.Errorf("ExtractText of image message should be empty, got %q", got)
	}
}

func TestExtractText_MultipleTextItems(t *testing.T) {
	msg := map[string]any{
		"message_type": float64(msgUser),
		"item_list": []any{
			map[string]any{"type": float64(1), "text_item": map[string]any{"text": "Part1"}},
			map[string]any{"type": float64(1), "text_item": map[string]any{"text": "Part2"}},
		},
	}
	got := ExtractText(msg)
	if !strings.Contains(got, "Part1") || !strings.Contains(got, "Part2") {
		t.Errorf("ExtractText multi = %q, expected Part1 and Part2", got)
	}
}

// ── IsUserMsg ─────────────────────────────────────────────────────────────────

func TestIsUserMsg_UserType(t *testing.T) {
	msg := makeMsg(msgUser, "hi")
	if !IsUserMsg(msg) {
		t.Error("IsUserMsg with msgUser should return true")
	}
}

func TestIsUserMsg_BotType(t *testing.T) {
	msg := makeMsg(msgBot, "hi")
	if IsUserMsg(msg) {
		t.Error("IsUserMsg with msgBot should return false")
	}
}

func TestIsUserMsg_MissingType(t *testing.T) {
	msg := map[string]any{}
	if IsUserMsg(msg) {
		t.Error("IsUserMsg with no message_type should return false")
	}
}

// ── stripMD ───────────────────────────────────────────────────────────────────

func TestStripMD_ImageRemoved(t *testing.T) {
	input := "See ![alt text](http://example.com/img.png) here"
	got := stripMD(input)
	if strings.Contains(got, "![") {
		t.Errorf("stripMD should remove images, got: %q", got)
	}
	if !strings.Contains(got, "See") || !strings.Contains(got, "here") {
		t.Errorf("stripMD should keep surrounding text, got: %q", got)
	}
}

func TestStripMD_LinkTextKept(t *testing.T) {
	input := "[Click here](http://example.com)"
	got := stripMD(input)
	if !strings.Contains(got, "Click here") {
		t.Errorf("stripMD should keep link text, got: %q", got)
	}
	if strings.Contains(got, "http://") {
		t.Errorf("stripMD should remove link URL, got: %q", got)
	}
}

func TestStripMD_CodeFenceTruncated(t *testing.T) {
	lines := make([]string, 20)
	for i := range lines {
		lines[i] = "line"
	}
	input := "```go\n" + strings.Join(lines, "\n") + "\n```"
	got := stripMD(input)
	// Should contain "..." truncation marker
	if !strings.Contains(got, "...") {
		t.Errorf("stripMD should truncate long code fences, got: %q", got)
	}
}

func TestStripMD_ShortCodeFenceKept(t *testing.T) {
	input := "```go\nfunc main() {}\n```"
	got := stripMD(input)
	if !strings.Contains(got, "func main") {
		t.Errorf("stripMD should keep short code fences, got: %q", got)
	}
}

// ── cleanText ─────────────────────────────────────────────────────────────────

func TestCleanText_RemovesThinkingTags(t *testing.T) {
	input := "before<thinking>internal thought</thinking>after"
	got := cleanText(input)
	if strings.Contains(got, "thinking") || strings.Contains(got, "internal thought") {
		t.Errorf("cleanText should remove <thinking> blocks, got: %q", got)
	}
	if !strings.Contains(got, "before") || !strings.Contains(got, "after") {
		t.Errorf("cleanText should keep surrounding text, got: %q", got)
	}
}

func TestCleanText_RemovesToolUseTags(t *testing.T) {
	input := "result<tool_use>run_shell(cmd)</tool_use>done"
	got := cleanText(input)
	if strings.Contains(got, "tool_use") {
		t.Errorf("cleanText should remove <tool_use> blocks, got: %q", got)
	}
}

// ── turnParts ─────────────────────────────────────────────────────────────────

func TestTurnParts_NoMarkers(t *testing.T) {
	input := "just text without markers"
	turns, last := turnParts(input)
	if len(turns) != 0 {
		t.Errorf("turnParts with no markers: turns=%v, want empty", turns)
	}
	if last != input {
		t.Errorf("turnParts with no markers: last=%q, want %q", last, input)
	}
}

func TestTurnParts_SingleMarker(t *testing.T) {
	input := "LLM Running (Turn 1) ..."
	turns, _ := turnParts(input)
	_ = turns // just verify no panic
}

// ── tokenData JSON serialization ──────────────────────────────────────────────

func TestTokenData_JSONRoundTrip(t *testing.T) {
	td := tokenData{
		BotToken:  "tok123",
		BotID:     "bot456",
		UpdateBuf: "buf789",
		LoginTime: "2024-01-01",
	}
	data, err := json.Marshal(td)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out tokenData
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if out.BotToken != td.BotToken || out.BotID != td.BotID {
		t.Errorf("roundtrip mismatch: %+v", out)
	}
}

// ── NewWxBotClient ────────────────────────────────────────────────────────────

func TestNewWxBotClient_DefaultPath(t *testing.T) {
	c := NewWxBotClient("")
	if c == nil {
		t.Fatal("NewWxBotClient returned nil")
	}
	if c.tokenFile == "" {
		t.Error("tokenFile should not be empty")
	}
}

func TestNewWxBotClient_CustomPath(t *testing.T) {
	tmp := t.TempDir()
	path := tmp + "/token.json"
	c := NewWxBotClient(path)
	if c == nil {
		t.Fatal("NewWxBotClient returned nil")
	}
	if c.tokenFile != path {
		t.Errorf("tokenFile = %q, want %q", c.tokenFile, path)
	}
}

func TestWxBotClient_LoadSave(t *testing.T) {
	tmp := t.TempDir()
	path := tmp + "/token.json"

	// Save a token
	c1 := NewWxBotClient(path)
	c1.Token = "mytoken"
	c1.BotID = "botid"
	c1.save(nil)

	// Load in new client
	c2 := NewWxBotClient(path)
	if c2.Token != "mytoken" {
		t.Errorf("loaded Token = %q, want %q", c2.Token, "mytoken")
	}
	if c2.BotID != "botid" {
		t.Errorf("loaded BotID = %q, want %q", c2.BotID, "botid")
	}
}

// ── aesECBDecrypt ─────────────────────────────────────────────────────────────

func TestAESECBDecrypt_BadCiphertextLength_ReturnsError(t *testing.T) {
	key := []byte("0123456789abcdef") // 16-byte AES-128 key
	// Ciphertext must be a multiple of block size (16); 15 bytes is invalid
	_, err := aesECBDecrypt(key, []byte("only15byteslong"))
	if err == nil {
		t.Error("expected error for non-multiple-of-block-size ciphertext")
	}
}

func TestAESECBDecrypt_Roundtrip(t *testing.T) {
	key := []byte("0123456789abcdef")
	plain := []byte("hello wechat bot") // exactly 16 bytes — no padding needed
	enc, err := aesECBEncrypt(key, plain)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	got, err := aesECBDecrypt(key, enc)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Errorf("roundtrip: got %q, want %q", got, plain)
	}
}

// TestAESECBDecrypt_PadTooLarge verifies that when the last decrypted byte
// exceeds the AES block size (pad > bs), no bytes are stripped.
func TestAESECBDecrypt_PadTooLarge_NoTrim(t *testing.T) {
	key := make([]byte, 16) // all-zero 16-byte key
	// Build a 16-byte plaintext whose last byte is 20 (> block size 16).
	plaintext := make([]byte, 16)
	plaintext[15] = 20

	// Encrypt directly with AES to get a well-formed ciphertext.
	block, _ := aes.NewCipher(key)
	ciphertext := make([]byte, 16)
	block.Encrypt(ciphertext, plaintext)

	// Decrypt: pad = 20 > bs=16 → no trim, full 16 bytes returned.
	out, err := aesECBDecrypt(key, ciphertext)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(out) != 16 {
		t.Errorf("expected 16 bytes back, got %d", len(out))
	}
	if out[15] != 20 {
		t.Errorf("last byte: got %d, want 20", out[15])
	}
}

// ── uin ───────────────────────────────────────────────────────────────────────

func TestUin_NonEmpty(t *testing.T) {
	got := uin()
	if got == "" {
		t.Error("uin() should return non-empty string")
	}
}

func TestUin_IsBase64(t *testing.T) {
	got := uin()
	if strings.HasPrefix(got, " ") || strings.HasSuffix(got, " ") {
		t.Errorf("uin() should be trimmed base64, got %q", got)
	}
}

// ── min ───────────────────────────────────────────────────────────────────────

func TestMin_ReturnsSmaller(t *testing.T) {
	if got := min(3, 7); got != 3 {
		t.Errorf("min(3,7): got %d, want 3", got)
	}
	if got := min(9, 2); got != 2 {
		t.Errorf("min(9,2): got %d, want 2", got)
	}
	if got := min(5, 5); got != 5 {
		t.Errorf("min(5,5): got %d, want 5", got)
	}
}

// ── hexVal ────────────────────────────────────────────────────────────────────

func TestHexVal_Digits(t *testing.T) {
	for ch := byte('0'); ch <= '9'; ch++ {
		got := hexVal(ch)
		want := int(ch - '0')
		if got != want {
			t.Errorf("hexVal(%q) = %d, want %d", ch, got, want)
		}
	}
}

func TestHexVal_LowerCaseAF(t *testing.T) {
	cases := map[byte]int{'a': 10, 'b': 11, 'c': 12, 'd': 13, 'e': 14, 'f': 15}
	for ch, want := range cases {
		if got := hexVal(ch); got != want {
			t.Errorf("hexVal(%q) = %d, want %d", ch, got, want)
		}
	}
}

func TestHexVal_UpperCaseAF(t *testing.T) {
	cases := map[byte]int{'A': 10, 'B': 11, 'C': 12, 'D': 13, 'E': 14, 'F': 15}
	for ch, want := range cases {
		if got := hexVal(ch); got != want {
			t.Errorf("hexVal(%q) = %d, want %d", ch, got, want)
		}
	}
}

func TestHexVal_InvalidChar_ReturnsNegOne(t *testing.T) {
	for _, ch := range []byte{'g', 'z', '!', ' ', 0x00} {
		if got := hexVal(ch); got != -1 {
			t.Errorf("hexVal(%q) = %d, want -1", ch, got)
		}
	}
}

// ── hexDecodeString ───────────────────────────────────────────────────────────

func TestHexDecodeString_ValidLower(t *testing.T) {
	got, err := hexDecodeString("deadbeef")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []byte{0xde, 0xad, 0xbe, 0xef}
	if !bytes.Equal(got, want) {
		t.Errorf("got %x, want %x", got, want)
	}
}

func TestHexDecodeString_ValidUpper(t *testing.T) {
	got, err := hexDecodeString("DEADBEEF")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []byte{0xde, 0xad, 0xbe, 0xef}
	if !bytes.Equal(got, want) {
		t.Errorf("got %x, want %x", got, want)
	}
}

func TestHexDecodeString_OddLength_ReturnsError(t *testing.T) {
	_, err := hexDecodeString("abc")
	if err == nil {
		t.Error("odd-length hex string should return error")
	}
}

func TestHexDecodeString_InvalidChar_ReturnsError(t *testing.T) {
	_, err := hexDecodeString("zz")
	if err == nil {
		t.Error("invalid hex char should return error")
	}
}

func TestHexDecodeString_EmptyString_ReturnsEmpty(t *testing.T) {
	got, err := hexDecodeString("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("empty hex should produce empty bytes, got %v", got)
	}
}

// ── randRead ──────────────────────────────────────────────────────────────────

func TestRandRead_FillsBuffer(t *testing.T) {
	buf := make([]byte, 16)
	n, err := randRead(buf)
	if err != nil {
		t.Fatalf("randRead error: %v", err)
	}
	if n != 16 {
		t.Errorf("randRead returned %d bytes, want 16", n)
	}
}

func TestRandRead_SmallBuffer(t *testing.T) {
	buf := make([]byte, 1)
	n, err := randRead(buf)
	if err != nil {
		t.Fatalf("randRead error: %v", err)
	}
	if n != 1 {
		t.Errorf("randRead returned %d bytes, want 1", n)
	}
}

// ── DownloadMedia – empty items ───────────────────────────────────────────────

func TestDownloadMedia_EmptyItems_ReturnsNil(t *testing.T) {
	paths := DownloadMedia(nil, t.TempDir())
	if len(paths) != 0 {
		t.Errorf("expected empty paths for nil items, got %v", paths)
	}
}

func TestDownloadMedia_EmptySlice_ReturnsNil(t *testing.T) {
	paths := DownloadMedia([]any{}, t.TempDir())
	if len(paths) != 0 {
		t.Errorf("expected empty paths for empty items, got %v", paths)
	}
}

// ── turnParts – multiple markers ─────────────────────────────────────────────

func TestTurnParts_MultipleMarkers(t *testing.T) {
	// Two turn markers: text should split into turns
	input := "intro LLM Running (Turn 1) ... body LLM Running (Turn 2) ... tail"
	turns, last := turnParts(input)
	if len(turns) == 0 {
		t.Errorf("expected non-empty turns, got turns=%v last=%q", turns, last)
	}
}

// TestTurnParts_StartsWithMarker tests the parts[0]=="" branch — text that
// begins immediately with a turn marker (no leading text).
func TestTurnParts_StartsWithMarker(t *testing.T) {
	// Input starts with a turn marker, so parts[0] == ""
	input := "LLM Running (Turn 1) ... first section LLM Running (Turn 2) ... last"
	turns, last := turnParts(input)
	// Expect at least one completed turn and a non-empty partial
	if len(turns) == 0 {
		t.Errorf("expected at least one completed turn, got turns=%v last=%q", turns, last)
	}
	if last == "" {
		t.Error("last partial should be non-empty")
	}
}

// ── stripMD – no-newline code fence branch ────────────────────────────────────

func TestStripMD_CodeFenceNoNewline_PassThrough(t *testing.T) {
	// A code fence match without an embedded newline hits the nlIdx < 0 branch
	// and should be returned unchanged.
	input := "```noeol```"
	got := stripMD(input)
	// The fence has no newline, so the ReplaceAllStringFunc returns m unchanged.
	// Image/link replacements still apply, but no newline means it passes through.
	if got == "" {
		t.Error("stripMD of no-newline fence should not produce empty output")
	}
}

func TestStripMD_CodeFenceUnclosed_PassThrough(t *testing.T) {
	// A code fence with a newline but no closing ``` hits the closeIdx < 0 branch.
	// Note: since reCodeFence needs a closing fence to match, this actually won't
	// match the regex at all — the test validates stripMD doesn't panic.
	input := "```go\nfunc main() {}"
	got := stripMD(input)
	if got == "" && strings.TrimSpace(input) != "" {
		t.Errorf("stripMD should preserve unclosed fence content, got %q", got)
	}
}

// ── New ───────────────────────────────────────────────────────────────────────

func TestNew_NonExistentTokenFile_ReturnsApp(t *testing.T) {
	tokenFile := filepath.Join(t.TempDir(), "token.json")
	app := New(tokenFile)
	if app == nil {
		t.Fatal("New() returned nil")
	}
	if app.bot == nil {
		t.Error("App.bot must not be nil")
	}
	if app.ag == nil {
		t.Error("App.ag must not be nil")
	}
	if app.chat == nil {
		t.Error("App.chat must not be nil")
	}
	if app.bot.tokenFile != tokenFile {
		t.Errorf("bot.tokenFile: got %q, want %q", app.bot.tokenFile, tokenFile)
	}
}

func TestNew_EmptyTokenFile_UsesDefaultPath(t *testing.T) {
	app := New("")
	if app == nil {
		t.Fatal("New() with empty tokenFile returned nil")
	}
	if app.bot == nil {
		t.Error("App.bot must not be nil")
	}
	if app.bot.tokenFile == "" {
		t.Error("bot.tokenFile should be set to default path when empty")
	}
}
