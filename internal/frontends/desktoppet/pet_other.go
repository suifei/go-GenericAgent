//go:build !windows

package desktoppet

import "fmt"

// runWindows is a stub on non-Windows platforms.
func runWindows(cfg Config) error {
	return fmt.Errorf("desktop pet: Windows-only feature, not supported on this platform")
}
