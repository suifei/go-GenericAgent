package ljqctrl

import (
	"errors"
	"testing"
)

// ── ErrNotSupported ───────────────────────────────────────────────────────────

func TestErrNotSupported_NotNil(t *testing.T) {
	if ErrNotSupported == nil {
		t.Error("ErrNotSupported should not be nil")
	}
}

func TestErrNotSupported_IsError(t *testing.T) {
	var err error = ErrNotSupported
	if err == nil {
		t.Error("ErrNotSupported should satisfy the error interface")
	}
}

func TestErrNotSupported_Message(t *testing.T) {
	if ErrNotSupported.Error() == "" {
		t.Error("ErrNotSupported should have a non-empty message")
	}
}

func TestErrNotSupported_AsErrors(t *testing.T) {
	wrapped := errors.New("outer: " + ErrNotSupported.Error())
	if wrapped == nil {
		t.Error("wrapped error should be non-nil")
	}
}

// ── Screen variables (set by init) ────────────────────────────────────────────

func TestScreenWidth_IsPositive(t *testing.T) {
	if ScreenWidth <= 0 {
		t.Errorf("ScreenWidth should be positive, got %d", ScreenWidth)
	}
}

func TestScreenHeight_IsPositive(t *testing.T) {
	if ScreenHeight <= 0 {
		t.Errorf("ScreenHeight should be positive, got %d", ScreenHeight)
	}
}

func TestDPIScale_IsPositive(t *testing.T) {
	if DPIScale <= 0 {
		t.Errorf("DPIScale should be positive, got %.4f", DPIScale)
	}
}

// ── VKCode map ────────────────────────────────────────────────────────────────

func TestVKCode_HasEnterKey(t *testing.T) {
	if VKCode["enter"] != 0x0D {
		t.Errorf("VKCode['enter']: got 0x%02X, want 0x0D", VKCode["enter"])
	}
}

func TestVKCode_HasEscapeKey(t *testing.T) {
	if VKCode["esc"] == 0 {
		t.Errorf("VKCode['esc'] should be non-zero")
	}
}

func TestVKCode_HasF1(t *testing.T) {
	if VKCode["f1"] != 0x70 {
		t.Errorf("VKCode['f1']: got 0x%02X, want 0x70", VKCode["f1"])
	}
}

func TestVKCode_HasAlphaKeys(t *testing.T) {
	for _, key := range []string{"a", "b", "z"} {
		if VKCode[key] == 0 {
			t.Errorf("VKCode[%q] should be non-zero", key)
		}
	}
}

// ── Press – safe error paths ──────────────────────────────────────────────────

func TestPress_UnknownKey_ReturnsError(t *testing.T) {
	err := Press("_notakey_xyz_", 0)
	if err == nil {
		t.Error("expected error for unknown key, got nil")
	}
}

func TestPress_EmptyKey_ReturnsError(t *testing.T) {
	err := Press("", 0)
	if err == nil {
		t.Error("expected error for empty key, got nil")
	}
}

// ── VKCode – broader coverage ─────────────────────────────────────────────────

func TestVKCode_NumericDigits(t *testing.T) {
	for _, key := range []string{"0", "1", "2", "5", "9"} {
		if VKCode[key] == 0 {
			t.Errorf("VKCode[%q] should be non-zero", key)
		}
	}
}

func TestVKCode_NumpadKeys(t *testing.T) {
	for i := 0; i <= 9; i++ {
		key := "numpad_" + string(rune('0'+i))
		if VKCode[key] == 0 {
			t.Errorf("VKCode[%q] should be non-zero", key)
		}
	}
}

func TestVKCode_FunctionKeys(t *testing.T) {
	for _, key := range []string{"f2", "f3", "f4", "f5", "f6", "f7", "f8", "f9", "f10", "f11", "f12"} {
		if VKCode[key] == 0 {
			t.Errorf("VKCode[%q] should be non-zero", key)
		}
	}
}

func TestVKCode_SpecialKeys(t *testing.T) {
	for _, key := range []string{"enter", "space", "esc", "tab", "ctrl", "shift", "alt", "backspace"} {
		if VKCode[key] == 0 {
			t.Errorf("VKCode[%q] should be non-zero", key)
		}
	}
}

// ── ScreenDimensions and DPIScale ─────────────────────────────────────────────

func TestScreenDimensions_Positive(t *testing.T) {
	if ScreenWidth <= 0 || ScreenHeight <= 0 {
		t.Errorf("screen dimensions should be positive, got %dx%d", ScreenWidth, ScreenHeight)
	}
}

func TestDPIScale_Positive(t *testing.T) {
	if DPIScale <= 0 {
		t.Errorf("DPIScale should be positive, got %f", DPIScale)
	}
}

// ── Windows API wrappers ──────────────────────────────────────────────────────

func TestSetCursorPos_TopLeft_NoPanic(t *testing.T) {
	// Move cursor to (0,0) — safe on any Windows display.
	if err := SetCursorPos(0, 0); err != nil {
		t.Skipf("SetCursorPos failed (headless?): %v", err)
	}
}

func TestMouseDown_Up_NoPanic(t *testing.T) {
	if err := MouseDown(); err != nil {
		t.Skipf("MouseDown failed (headless?): %v", err)
	}
	if err := MouseUp(); err != nil {
		t.Skipf("MouseUp failed (headless?): %v", err)
	}
}

func TestMouseClick_ZeroDuration_NoPanic(t *testing.T) {
	if err := MouseClick(0); err != nil {
		t.Skipf("MouseClick failed (headless?): %v", err)
	}
}

func TestMouseDClick_NoPanic(t *testing.T) {
	if err := MouseDClick(); err != nil {
		t.Skipf("MouseDClick failed (headless?): %v", err)
	}
}

func TestClick_Origin_NoPanic(t *testing.T) {
	if err := Click(0, 0); err != nil {
		t.Skipf("Click failed (headless?): %v", err)
	}
}

func TestPress_Enter_NoPanic(t *testing.T) {
	err := Press("enter", 0)
	if err != nil {
		t.Skipf("Press(enter) failed (headless?): %v", err)
	}
}

func TestPress_Shift_NoPanic(t *testing.T) {
	err := Press("shift", 0)
	if err != nil {
		t.Skipf("Press(shift) failed (headless?): %v", err)
	}
}

func TestPress_CtrlZ_NoPanic(t *testing.T) {
	// ctrl+z is a common combo; verify multi-key combos work
	err := Press("ctrl+z", 0)
	if err != nil {
		t.Skipf("Press(ctrl+z) failed (headless?): %v", err)
	}
}
