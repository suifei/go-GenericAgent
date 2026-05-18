// Package ljqctrl provides Windows mouse and keyboard automation.
// Mirrors memory/ljqCtrl.py.
//
// Uses SendInput for mouse/keyboard events.
// GrabWindow and FindBlock (image template matching) are not supported in Go
// without OpenCV — those functions return ErrNotSupported.
//
// On non-Windows platforms all functions return ErrNotSupported.
package ljqctrl

import "errors"

// ErrNotSupported is returned when an operation is not supported on the current platform.
var ErrNotSupported = errors.New("ljqctrl: not supported on this platform")

// Screen dimensions (set on init).
var (
	ScreenWidth  int
	ScreenHeight int
	DPIScale     float64
)

// VKCode maps key name to Windows virtual key code.
// Mirrors ljqCtrl.py::VK_CODE.
var VKCode = map[string]uint16{
	"backspace": 0x08, "tab": 0x09, "clear": 0x0C, "enter": 0x0D,
	"shift": 0x10, "ctrl": 0x11, "alt": 0x12, "pause": 0x13,
	"caps_lock": 0x14, "esc": 0x1B, "escape": 0x1B, "space": 0x20,
	"page_up": 0x21, "page_down": 0x22, "end": 0x23, "home": 0x24,
	"left_arrow": 0x25, "up_arrow": 0x26, "right_arrow": 0x27, "down_arrow": 0x28,
	"print_screen": 0x2C, "ins": 0x2D, "del": 0x2E,
	"0": 0x30, "1": 0x31, "2": 0x32, "3": 0x33, "4": 0x34,
	"5": 0x35, "6": 0x36, "7": 0x37, "8": 0x38, "9": 0x39,
	"a": 0x41, "b": 0x42, "c": 0x43, "d": 0x44, "e": 0x45,
	"f": 0x46, "g": 0x47, "h": 0x48, "i": 0x49, "j": 0x4A,
	"k": 0x4B, "l": 0x4C, "m": 0x4D, "n": 0x4E, "o": 0x4F,
	"p": 0x50, "q": 0x51, "r": 0x52, "s": 0x53, "t": 0x54,
	"u": 0x55, "v": 0x56, "w": 0x57, "x": 0x58, "y": 0x59, "z": 0x5A,
	"numpad_0": 0x60, "numpad_1": 0x61, "numpad_2": 0x62, "numpad_3": 0x63,
	"numpad_4": 0x64, "numpad_5": 0x65, "numpad_6": 0x66, "numpad_7": 0x67,
	"numpad_8": 0x68, "numpad_9": 0x69,
	"f1": 0x70, "f2": 0x71, "f3": 0x72, "f4": 0x73, "f5": 0x74, "f6": 0x75,
	"f7": 0x76, "f8": 0x77, "f9": 0x78, "f10": 0x79, "f11": 0x7A, "f12": 0x7B,
	"num_lock": 0x90, "scroll_lock": 0x91,
	"left_shift": 0xA0, "right_shift": 0xA1,
	"left_control": 0xA2, "right_control": 0xA3,
	"left_menu": 0xA4, "right_menu": 0xA5,
	"volume_mute": 0xAD, "volume_down": 0xAE, "volume_up": 0xAF,
	"+": 0xBB, ",": 0xBC, "-": 0xBD, ".": 0xBE, "/": 0xBF,
	"`": 0xC0, ";": 0xBA, "[": 0xDB, "\\": 0xDC, "]": 0xDD, "'": 0xDE,
	// Common aliases that LLMs tend to generate
	"win": 0x5B, "windows": 0x5B, "lwin": 0x5B, "rwin": 0x5C,
	"left": 0x25, "up": 0x26, "right": 0x27, "down": 0x28,
	"delete": 0x2E, "insert": 0x2D, "return": 0x0D,
	"pageup": 0x21, "pagedown": 0x22,
	"leftarrow": 0x25, "uparrow": 0x26, "rightarrow": 0x27, "downarrow": 0x28,
}
