package keychain

import (
	"bytes"
	"os"
	"testing"
)

// ── xorBytes ──────────────────────────────────────────────────────────────────

func TestXorBytes_RoundTrip(t *testing.T) {
	original := []byte("hello keychain secret")
	encoded := xorBytes(original)
	decoded := xorBytes(encoded)
	if !bytes.Equal(decoded, original) {
		t.Errorf("xorBytes round-trip failed: got %q, want %q", decoded, original)
	}
}

func TestXorBytes_OutputDiffers(t *testing.T) {
	data := []byte("plaintext value")
	encoded := xorBytes(data)
	if bytes.Equal(encoded, data) {
		t.Error("xorBytes output should differ from input (mask is non-zero)")
	}
}

func TestXorBytes_EmptyInput(t *testing.T) {
	got := xorBytes([]byte{})
	if len(got) != 0 {
		t.Errorf("expected empty output for empty input, got %v", got)
	}
}

func TestXorBytes_SingleByte_RoundTrip(t *testing.T) {
	data := []byte{0xFF}
	encoded := xorBytes(data)
	decoded := xorBytes(encoded)
	if decoded[0] != data[0] {
		t.Errorf("single-byte round trip: got %d, want %d", decoded[0], data[0])
	}
}

// ── Keys.Set with file ────────────────────────────────────────────────────────

func TestKeys_Set_FromFile(t *testing.T) {
	dir := t.TempDir()
	valueFile := dir + "/secret.txt"
	if err := os.WriteFile(valueFile, []byte("file-secret-value"), 0o600); err != nil {
		t.Fatal(err)
	}
	origPath := keychainPath
	keychainPath = dir + "/test_keychain.enc"
	defer func() { keychainPath = origPath }()

	k := &Keys{data: map[string]string{}}
	if err := k.Set("mykey", "", valueFile); err != nil {
		t.Fatalf("Set from file: %v", err)
	}
	s, err := k.Get("mykey")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if s.Use() != "file-secret-value" {
		t.Errorf("got %q, want file-secret-value", s.Use())
	}
}

func TestKeys_Set_MissingFile_ReturnsError(t *testing.T) {
	dir := t.TempDir()
	origPath := keychainPath
	keychainPath = dir + "/test_keychain.enc"
	defer func() { keychainPath = origPath }()

	k := &Keys{data: map[string]string{}}
	err := k.Set("mykey", "", dir+"/nosuchfile.txt")
	if err == nil {
		t.Error("expected error for missing file, got nil")
	}
}
