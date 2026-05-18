package skillsearch

import (
	"os"
	"runtime"
	"testing"
)

// detectShell uses os.Getenv("SHELL") and runtime.GOOS to determine the shell.
// We exercise each branch by temporarily overriding SHELL.

func setShellEnv(t *testing.T, val string) {
	t.Helper()
	old, hadOld := os.LookupEnv("SHELL")
	if err := os.Setenv("SHELL", val); err != nil {
		t.Fatalf("os.Setenv SHELL: %v", err)
	}
	t.Cleanup(func() {
		if hadOld {
			os.Setenv("SHELL", old)
		} else {
			os.Unsetenv("SHELL")
		}
	})
}

func unsetShellEnv(t *testing.T) {
	t.Helper()
	old, hadOld := os.LookupEnv("SHELL")
	if err := os.Unsetenv("SHELL"); err != nil {
		t.Fatalf("os.Unsetenv SHELL: %v", err)
	}
	t.Cleanup(func() {
		if hadOld {
			os.Setenv("SHELL", old)
		}
	})
}

func TestDetectShell_Zsh(t *testing.T) {
	setShellEnv(t, "/usr/bin/zsh")
	got := detectShell()
	if got != "zsh" {
		t.Errorf("expected 'zsh', got %q", got)
	}
}

func TestDetectShell_Bash(t *testing.T) {
	setShellEnv(t, "/bin/bash")
	got := detectShell()
	if got != "bash" {
		t.Errorf("expected 'bash', got %q", got)
	}
}

func TestDetectShell_OtherShell_ReturnsTail(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SHELL env var overrides are unreliable on Windows when GOOS is the fallback check")
	}
	setShellEnv(t, "/usr/local/bin/fish")
	got := detectShell()
	if got != "fish" {
		t.Errorf("expected 'fish', got %q", got)
	}
}

func TestDetectShell_Windows_NoPanic(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-only path")
	}
	// On Windows with SHELL unset the function returns "powershell"
	unsetShellEnv(t)
	got := detectShell()
	if got != "powershell" {
		t.Errorf("expected 'powershell', got %q", got)
	}
}

func TestDetectShell_EmptyShell_Windows_ReturnsPowershell(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-only path")
	}
	setShellEnv(t, "")
	got := detectShell()
	if got != "powershell" {
		t.Errorf("expected 'powershell', got %q", got)
	}
}
