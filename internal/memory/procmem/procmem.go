// Package procmem provides Windows process memory scanning.
// Mirrors memory/procmem_scanner.py.
//
// Scans a process's virtual address space for hex byte patterns or ASCII/UTF-16
// strings, returning context around each match.
//
// Note: YARA pattern syntax is not implemented here. Instead, we support:
//   - Hex patterns: space-separated hex bytes, e.g. "48 65 6C 6C 6F"
//   - String patterns: plain text (ASCII + UTF-16LE)
//
// On non-Windows platforms the package compiles but all functions return errors.
package procmem

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// MatchContext holds context around a single pattern match.
// Mirrors format_llm_context in procmem_scanner.py.
type MatchContext struct {
	Address string `json:"address"`
	Offset  string `json:"offset"`
	Hex     string `json:"hex"`
	ASCII   string `json:"ascii"`
	HitPos  int    `json:"hit_pos"`
}

// formatContext builds a MatchContext around a match at offset in data.
func formatContext(data []byte, offset int, baseAddr uintptr, length int) MatchContext {
	start := offset - length
	if start < 0 {
		start = 0
	}
	end := offset + length + 16
	if end > len(data) {
		end = len(data)
	}
	chunk := data[start:end]
	absAddr := uint64(baseAddr) + uint64(offset)
	ascii := make([]byte, len(chunk))
	for i, b := range chunk {
		if b >= 32 && b <= 126 {
			ascii[i] = b
		} else {
			ascii[i] = '.'
		}
	}
	return MatchContext{
		Address: fmt.Sprintf("0x%x", absAddr),
		Offset:  fmt.Sprintf("0x%x", offset),
		Hex:     hex.EncodeToString(chunk),
		ASCII:   string(ascii),
		HitPos:  offset - start,
	}
}

// isHexPattern returns true if pattern looks like a hex byte sequence.
func isHexPattern(pattern string) bool {
	clean := strings.ReplaceAll(pattern, " ", "")
	clean = strings.ReplaceAll(clean, "??", "")
	if len(clean)%2 != 0 {
		return false
	}
	for _, c := range clean {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// parseHexPattern parses a hex pattern string into needle bytes and mask (nil = no wildcards).
func parseHexPattern(pattern string) (needle []byte, mask []byte, err error) {
	parts := strings.Fields(pattern)
	hasWild := false
	for _, p := range parts {
		if p == "??" {
			hasWild = true
		}
	}
	needle = make([]byte, len(parts))
	if hasWild {
		mask = make([]byte, len(parts))
	}
	for i, p := range parts {
		if p == "??" {
			needle[i] = 0
			if mask != nil {
				mask[i] = 0 // wildcard
			}
		} else {
			b, e := hex.DecodeString(p)
			if e != nil {
				return nil, nil, fmt.Errorf("invalid hex byte %q: %w", p, e)
			}
			needle[i] = b[0]
			if mask != nil {
				mask[i] = 0xFF // must match
			}
		}
	}
	return needle, mask, nil
}

// findPattern searches data for needle (with optional mask) and returns all offsets.
func findPattern(data, needle, mask []byte) []int {
	var offsets []int
	n := len(needle)
	if n == 0 || len(data) < n {
		return nil
	}
	for i := 0; i <= len(data)-n; i++ {
		match := true
		for j := 0; j < n; j++ {
			if mask != nil && mask[j] == 0 {
				continue // wildcard
			}
			if data[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			offsets = append(offsets, i)
		}
	}
	return offsets
}

// findString searches data for an ASCII or UTF-16LE string.
func findString(data []byte, s string) []int {
	// ASCII
	needle := []byte(s)
	offsets := findPattern(data, needle, nil)
	// UTF-16LE
	wide := make([]byte, len(s)*2)
	for i, r := range s {
		wide[i*2] = byte(r)
		wide[i*2+1] = 0
	}
	for _, o := range findPattern(data, wide, nil) {
		offsets = append(offsets, o)
	}
	return offsets
}

// ScanResult contains a single match with context.
type ScanResult struct {
	Context *MatchContext `json:"context,omitempty"`
	Summary string        `json:"summary,omitempty"`
}

// ScanMemory scans a process's memory for the given pattern.
// mode: "auto", "hex", "string"
// llmMode: if true, return rich MatchContext objects; otherwise plain summaries.
//
// Mirrors procmem_scanner.py::scan_memory.
func ScanMemory(pid int, pattern string, contextSize int, mode string, llmMode bool) ([]ScanResult, error) {
	return scanMemoryOS(pid, pattern, contextSize, mode, llmMode)
}

// JSONOutput formats results as JSON (for LLM consumption) or plain text.
func JSONOutput(results []ScanResult) string {
	b, _ := json.MarshalIndent(results, "", "  ")
	return string(b)
}
