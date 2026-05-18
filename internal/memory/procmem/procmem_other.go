//go:build !windows

package procmem

import "errors"

func scanMemoryOS(pid int, pattern string, contextSize int, mode string, llmMode bool) ([]ScanResult, error) {
	return nil, errors.New("procmem: only supported on Windows")
}
