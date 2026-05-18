// Package keychain provides an obfuscated local secret store.
// Mirrors genericagent/memory/keychain.py 1:1.
package keychain

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var (
	keychainPath string
	xorMask      []byte
)

func init() {
	home, _ := os.UserHomeDir()
	keychainPath = filepath.Join(home, "ga_keychain.enc")
	user := os.Getenv("USERNAME")
	if user == "" {
		user = os.Getenv("USER")
	}
	sum := sha256.Sum256([]byte(user + "@ga_keychain"))
	xorMask = sum[:]
}

func xorBytes(data []byte) []byte {
	out := make([]byte, len(data))
	for i, b := range data {
		out[i] = b ^ xorMask[i%len(xorMask)]
	}
	return out
}

// Keys is the secret store.
type Keys struct {
	data map[string]string
}

// Global keys instance.
var DefaultKeys = &Keys{data: map[string]string{}}

func init() {
	data, err := os.ReadFile(keychainPath)
	if err != nil {
		return
	}
	decoded := xorBytes(data)
	var m map[string]string
	if err := json.Unmarshal(decoded, &m); err != nil {
		fmt.Fprintf(os.Stderr, "[keychain] WARNING: failed to load %s: %v\n", keychainPath, err)
		// Back up the file
		os.Rename(keychainPath, keychainPath+".bak")
		return
	}
	DefaultKeys.data = m
}

// SecretStr wraps a secret value.
type SecretStr struct {
	Name string
	val  string
}

// Use returns the raw secret value.
func (s *SecretStr) Use() string { return s.val }

// String returns an obfuscated representation.
func (s *SecretStr) String() string {
	n := len(s.val)
	var preview string
	switch {
	case n <= 4:
		preview = "***"
	case n <= 16:
		preview = s.val[:3] + "···" + s.val[n-3:]
	case n <= 40:
		preview = fmt.Sprintf("%s···%s len=%d", s.val[:6], s.val[n-6:], n)
	default:
		preview = fmt.Sprintf("%s···%s len=%d", s.val[:10], s.val[n-6:], n)
	}
	return fmt.Sprintf("SecretStr(%s=%s) # .Use() to get raw", s.Name, preview)
}

// Get retrieves a secret by name.
func (k *Keys) Get(name string) (*SecretStr, error) {
	v, ok := k.data[name]
	if !ok {
		return nil, fmt.Errorf("no secret: %s", name)
	}
	return &SecretStr{Name: name, val: v}, nil
}

// Set stores a secret. If file is not empty, reads value from that file.
func (k *Keys) Set(name, value, file string) error {
	if file != "" {
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		value = strings.TrimSpace(string(data))
	}
	k.data[name] = value
	raw, _ := json.Marshal(k.data)
	return os.WriteFile(keychainPath, xorBytes(raw), 0o600)
}

// List returns all stored secret names.
func (k *Keys) List() []string {
	names := make([]string, 0, len(k.data))
	for n := range k.data {
		names = append(names, n)
	}
	return names
}
