//go:build windows

package ljqctrl

import (
	"fmt"
	"os"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32               = windows.NewLazyDLL("user32.dll")
	gdi32                = windows.NewLazyDLL("gdi32.dll")
	procGetDC            = user32.NewProc("GetDC")
	procReleaseDC        = user32.NewProc("ReleaseDC")
	procGetDeviceCaps    = gdi32.NewProc("GetDeviceCaps")
	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	procSendInput        = user32.NewProc("SendInput")
	procSetCursorPos     = user32.NewProc("SetCursorPos")
)

const (
	smCXScreen          = 0
	smCYScreen          = 1
	desktopHorzRes      = 118
	desktopVertRes      = 117
	mouseeventfMove     = 0x0001
	mouseeventfLeftDown = 0x0002
	mouseeventfLeftUp   = 0x0004
	mouseeventfAbsolute = 0x8000
	inputMouse          = 0
	inputKeyboard       = 1
	keyeventfKeyup      = 0x0002
)

func init() {
	hdc, _, _ := procGetDC.Call(0)
	physW, _, _ := procGetDeviceCaps.Call(hdc, desktopHorzRes)
	physH, _, _ := procGetDeviceCaps.Call(hdc, desktopVertRes)
	procReleaseDC.Call(0, hdc)
	logW, _, _ := procGetSystemMetrics.Call(smCXScreen)
	logH, _, _ := procGetSystemMetrics.Call(smCYScreen)
	ScreenWidth = int(physW)
	ScreenHeight = int(physH)
	if physW > 0 {
		DPIScale = float64(logW) / float64(physW)
	} else {
		DPIScale = 1.0
	}
	fmt.Fprintf(os.Stderr, "[ljqctrl] Screen width & height: %d %d\n", ScreenWidth, ScreenHeight)
	fmt.Fprintf(os.Stderr, "[ljqctrl] dpi_scale: %.4f\n", DPIScale)
	_ = logH
}

// mouseInput matches the Windows MOUSEINPUT struct layout.
type mouseInput struct {
	dx          int32
	dy          int32
	mouseData   uint32
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

// keybdInput matches the Windows KEYBDINPUT struct layout.
type keybdInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

// input union (type + padding to match Windows INPUT struct size).
type inputEvent struct {
	iType uint32
	_     [4]byte // padding on 64-bit
	mi    mouseInput
}

// SetCursorPos moves the cursor to physical coordinates.
// Mirrors ljqCtrl.py::SetCursorPos.
func SetCursorPos(x, y int) error {
	px := int(float64(x) * DPIScale)
	py := int(float64(y) * DPIScale)
	ret, _, err := procSetCursorPos.Call(uintptr(px), uintptr(py))
	if ret == 0 {
		return fmt.Errorf("SetCursorPos: %w", err)
	}
	time.Sleep(50 * time.Millisecond)
	return nil
}

// MouseDown sends a left-button down event.
func MouseDown() error {
	return sendMouseEvent(mouseeventfLeftDown, 0, 0)
}

// MouseUp sends a left-button up event.
func MouseUp() error {
	return sendMouseEvent(mouseeventfLeftUp, 0, 0)
}

func sendMouseEvent(flags uint32, dx, dy int32) error {
	inp := inputEvent{
		iType: inputMouse,
		mi: mouseInput{
			dx: dx, dy: dy, dwFlags: flags,
		},
	}
	ret, _, err := procSendInput.Call(1, uintptr(unsafe.Pointer(&inp)), unsafe.Sizeof(inp))
	if ret == 0 {
		return fmt.Errorf("SendInput: %w", err)
	}
	return nil
}

// MouseClick performs a left click (down + up).
// Mirrors ljqCtrl.py::MouseClick.
func MouseClick(staytime time.Duration) error {
	if err := MouseDown(); err != nil {
		return err
	}
	time.Sleep(staytime)
	if err := MouseUp(); err != nil {
		return err
	}
	time.Sleep(50 * time.Millisecond)
	return nil
}

// MouseDClick performs a double click.
// Mirrors ljqCtrl.py::MouseDClick.
func MouseDClick() error {
	_ = MouseDown()
	_ = MouseUp()
	_ = MouseDown()
	_ = MouseUp()
	time.Sleep(50 * time.Millisecond)
	return nil
}

// Click moves cursor to (x, y) and clicks.
// Mirrors ljqCtrl.py::Click.
func Click(x, y int) error {
	if err := SetCursorPos(x, y); err != nil {
		return err
	}
	return MouseClick(50 * time.Millisecond)
}

type keybdInputEvent struct {
	iType uint32
	_     [4]byte
	ki    keybdInput
}

// Press sends keyboard shortcut (e.g. "ctrl+v", "enter").
// Mirrors ljqCtrl.py::Press.
func Press(cmd string, staytime time.Duration) error {
	keys := strings.Split(strings.ToLower(cmd), "+")
	// Key down
	for _, k := range keys {
		vk, ok := VKCode[k]
		if !ok {
			return fmt.Errorf("unknown key: %q", k)
		}
		inp := keybdInputEvent{
			iType: inputKeyboard,
			ki:    keybdInput{wVk: vk},
		}
		ret, _, err := procSendInput.Call(1, uintptr(unsafe.Pointer(&inp)), unsafe.Sizeof(inp))
		if ret == 0 {
			return fmt.Errorf("SendInput keydown %q: %w", k, err)
		}
		time.Sleep(staytime)
	}
	// Key up (reverse order)
	for i := len(keys) - 1; i >= 0; i-- {
		vk := VKCode[keys[i]]
		time.Sleep(staytime)
		inp := keybdInputEvent{
			iType: inputKeyboard,
			ki:    keybdInput{wVk: vk, dwFlags: keyeventfKeyup},
		}
		procSendInput.Call(1, uintptr(unsafe.Pointer(&inp)), unsafe.Sizeof(inp))
	}
	return nil
}
