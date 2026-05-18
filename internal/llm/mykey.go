package llm

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

var (
	mykeyMu     sync.RWMutex
	mykeyPath   string
	mykeyMtime  int64 // nanoseconds
	mykeysCache map[string]any
)

// loadMykeys reads mykey.json from known locations.
func loadMykeys() (map[string]any, error) {
	candidates := []string{
		"mykey.json",
		filepath.Join(ScriptDir(), "mykey.json"),
	}
	for _, p := range candidates {
		abs, err := filepath.Abs(p)
		if err != nil {
			continue
		}
		if _, err := os.Stat(abs); os.IsNotExist(err) {
			continue
		}
		data, err := os.ReadFile(abs)
		if err != nil {
			return nil, fmt.Errorf("reading mykey.json at %s: %w", abs, err)
		}
		var m map[string]any
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, fmt.Errorf("parsing mykey.json: %w", err)
		}
		mykeyPath = abs
		return m, nil
	}
	return nil, fmt.Errorf("mykey.json not found; create one from mykey_template.py")
}

// ReloadMykeys returns the current key config, reloading if the file changed.
// Returns (keys, changed, error). Mirrors llmcore.py::reload_mykeys.
func ReloadMykeys() (map[string]any, bool, error) {
	mykeyMu.Lock()
	defer mykeyMu.Unlock()

	if mykeyPath == "" {
		mk, err := loadMykeys()
		if err != nil {
			return nil, false, err
		}
		mykeysCache = mk
		if fi, err := os.Stat(mykeyPath); err == nil {
			mykeyMtime = fi.ModTime().UnixNano()
		}
		return mk, true, nil
	}

	fi, err := os.Stat(mykeyPath)
	if err != nil {
		return mykeysCache, false, nil
	}
	mt := fi.ModTime().UnixNano()
	if mt == mykeyMtime {
		return mykeysCache, false, nil
	}

	mk, err := loadMykeys()
	if err != nil {
		return mykeysCache, false, err
	}
	mykeyMtime = mt
	mykeysCache = mk
	fmt.Printf("[Info] Load mykeys from %s\n", mykeyPath)
	return mk, true, nil
}

// ScriptDir returns the directory containing the running executable.
func ScriptDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(exe)
}

// GetStr safely extracts a string from a map.
func GetStr(m map[string]any, key, def string) string {
	if v, ok := m[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return def
}

// GetInt safely extracts an int from a map (handles float64 from JSON).
func GetInt(m map[string]any, key string, def int) int {
	if v, ok := m[key]; ok {
		switch n := v.(type) {
		case float64:
			return int(n)
		case int:
			return n
		}
	}
	return def
}

// GetBool safely extracts a bool from a map.
func GetBool(m map[string]any, key string, def bool) bool {
	if v, ok := m[key]; ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return def
}

// GetFloat safely extracts a float64 from a map.
func GetFloat(m map[string]any, key string, def float64) float64 {
	if v, ok := m[key]; ok {
		switch n := v.(type) {
		case float64:
			return n
		case int:
			return float64(n)
		}
	}
	return def
}
