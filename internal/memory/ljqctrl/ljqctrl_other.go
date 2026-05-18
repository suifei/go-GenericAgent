//go:build !windows

package ljqctrl

import "time"

func init() {
	ScreenWidth = 1920
	ScreenHeight = 1080
	DPIScale = 1.0
}

func SetCursorPos(x, y int) error           { return ErrNotSupported }
func MouseDown() error                      { return ErrNotSupported }
func MouseUp() error                        { return ErrNotSupported }
func MouseClick(_ time.Duration) error      { return ErrNotSupported }
func MouseDClick() error                    { return ErrNotSupported }
func Click(x, y int) error                  { return ErrNotSupported }
func Press(_ string, _ time.Duration) error { return ErrNotSupported }
