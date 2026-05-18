package keychain

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// ── SecretStr.String() ────────────────────────────────────────────────────────

func TestSecretStr_String_TinyValue(t *testing.T) {
	// n <= 4 → preview = "***"
	s := &SecretStr{Name: "tok", val: "ab"}
	got := s.String()
	if !strings.Contains(got, "***") {
		t.Errorf("expected *** for short value: %q", got)
	}
	if !strings.Contains(got, "tok") {
		t.Errorf("expected name in string: %q", got)
	}
}

func TestSecretStr_String_MediumValue(t *testing.T) {
	// n <= 16 → preview = val[:3] + "···" + val[n-3:]
	s := &SecretStr{Name: "k", val: "1234567890"} // 10 chars
	got := s.String()
	if !strings.Contains(got, "123") {
		t.Errorf("expected prefix 123 in: %q", got)
	}
	if !strings.Contains(got, "890") {
		t.Errorf("expected suffix 890 in: %q", got)
	}
}

func TestSecretStr_String_LongValue30(t *testing.T) {
	// n <= 40 → includes "len=N"
	val := strings.Repeat("a", 30)
	s := &SecretStr{Name: "secret", val: val}
	got := s.String()
	want := fmt.Sprintf("len=%d", 30)
	if !strings.Contains(got, want) {
		t.Errorf("expected %q in: %q", want, got)
	}
}

func TestSecretStr_String_VeryLongValue(t *testing.T) {
	// n > 40 → uses first 10 + last 6
	val := strings.Repeat("x", 44) + "abcdef" // 50 chars
	s := &SecretStr{Name: "api_key", val: val}
	got := s.String()
	if !strings.Contains(got, "len=50") {
		t.Errorf("expected len=50 in: %q", got)
	}
	if !strings.Contains(got, "api_key") {
		t.Errorf("expected name in: %q", got)
	}
	if !strings.Contains(got, strings.Repeat("x", 10)) {
		t.Errorf("expected 10-char prefix in: %q", got)
	}
}

func TestSecretStr_String_ContainsUseHint(t *testing.T) {
	s := &SecretStr{Name: "k", val: "secret123"}
	got := s.String()
	if !strings.Contains(got, ".Use()") {
		t.Errorf("expected .Use() hint in: %q", got)
	}
}

// ── SecretStr.Use() ───────────────────────────────────────────────────────────

func TestSecretStr_Use_ReturnsRaw(t *testing.T) {
	s := &SecretStr{Name: "k", val: "my-secret-value"}
	if got := s.Use(); got != "my-secret-value" {
		t.Errorf("got %q, want %q", got, "my-secret-value")
	}
}

// ── Keys.Get ──────────────────────────────────────────────────────────────────

func TestKeys_Get_Missing(t *testing.T) {
	k := &Keys{data: map[string]string{}}
	_, err := k.Get("nonexistent")
	if err == nil {
		t.Error("expected error for missing key, got nil")
	}
}

func TestKeys_Get_Present(t *testing.T) {
	k := &Keys{data: map[string]string{"tok": "value123"}}
	s, err := k.Get("tok")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if s.Use() != "value123" {
		t.Errorf("Use: got %q, want %q", s.Use(), "value123")
	}
	if s.Name != "tok" {
		t.Errorf("Name: got %q, want %q", s.Name, "tok")
	}
}

// ── Keys.List ─────────────────────────────────────────────────────────────────

func TestKeys_List_Empty(t *testing.T) {
	k := &Keys{data: map[string]string{}}
	if list := k.List(); len(list) != 0 {
		t.Errorf("expected empty list, got %v", list)
	}
}

func TestKeys_List_ReturnsAllNames(t *testing.T) {
	k := &Keys{data: map[string]string{"a": "1", "b": "2", "c": "3"}}
	list := k.List()
	if len(list) != 3 {
		t.Errorf("expected 3 keys, got %d: %v", len(list), list)
	}
}

// ── Keys.Set + Get roundtrip (file I/O redirected to temp dir) ────────────────

func TestKeys_SetGet_Roundtrip(t *testing.T) {
	tmp := t.TempDir()
	orig := keychainPath
	keychainPath = filepath.Join(tmp, "keychain.enc")
	defer func() { keychainPath = orig }()

	k := &Keys{data: map[string]string{}}
	if err := k.Set("mytoken", "abc123", ""); err != nil {
		t.Fatalf("Set: %v", err)
	}
	s, err := k.Get("mytoken")
	if err != nil {
		t.Fatalf("Get after Set: %v", err)
	}
	if s.Use() != "abc123" {
		t.Errorf("got %q, want abc123", s.Use())
	}
}

func TestKeys_Set_OverwritesExisting(t *testing.T) {
	tmp := t.TempDir()
	orig := keychainPath
	keychainPath = filepath.Join(tmp, "keychain.enc")
	defer func() { keychainPath = orig }()

	k := &Keys{data: map[string]string{"key": "old"}}
	if err := k.Set("key", "new", ""); err != nil {
		t.Fatalf("Set: %v", err)
	}
	s, _ := k.Get("key")
	if s.Use() != "new" {
		t.Errorf("got %q, want new", s.Use())
	}
}
