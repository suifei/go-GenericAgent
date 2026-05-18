// Package coderun provides the code execution header injected before user Go code.
// Mirrors assets/code_run_header.py — the Python version patched subprocess.run
// to handle encoding and suppress console windows on Windows.
//
// The Go equivalent is a string constant that callers prepend to user code
// before passing it to exec.Command("go", "run", ...).
package coderun

import "strings"

// Header is prepended to every user code snippet before execution.
// It sets up common imports, a helper for running subcommands, and a
// Windows-specific flag to suppress console windows (CREATE_NO_WINDOW).
//
// The embedded code declares //go:build ignore so it is never compiled as
// part of the go-GenericAgent module — it is written to a temp file at runtime.
const Header = `//go:build ignore

package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// _run executes cmd and returns stdout, stderr, and exit code.
// On Windows it suppresses the console window (CREATE_NO_WINDOW).
func _run(args ...string) (stdout, stderr string, exitCode int) {
	cmd := exec.Command(args[0], args[1:]...)
	if runtime.GOOS == "windows" {
		cmd.SysProcAttr = _hiddenWindowAttr()
	}
	var sout, serr bytes.Buffer
	cmd.Stdout = &sout
	cmd.Stderr = &serr
	err := cmd.Run()
	stdout, stderr = sout.String(), serr.String()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			exitCode = 1
		}
	}
	return
}

// _memoryDir returns the absolute path of the memory/ directory,
// mirroring code_run_header.py's sys.path.append(..., 'memory').
func _memoryDir() string {
	exe, _ := os.Executable()
	return filepath.Join(filepath.Dir(exe), "..", "memory")
}

// _agentHint surfaces actionable error hints (mirrors sys.excepthook patch).
func _agentHint(err error) {
	if err == nil {
		return
	}
	msg := err.Error()
	if strings.Contains(msg, "undefined") || strings.Contains(msg, "imported and not used") {
		fmt.Fprintf(os.Stderr, "\n[Agent Hint]: NO GUESSING! You MUST probe first. "+
			"If a package is missing, run: go get <pkg>\n")
	}
}

var (
	_ = fmt.Sprintf
	_ = os.Stderr
	_ = strings.Contains
	_ = filepath.Join
)
`

// WrapUserCode prepends Header to src, stripping any existing package clause.
// The result can be written to a temp .go file and run with:
//
//	exec.Command("go", "run", tmpFile)
func WrapUserCode(src string) string {
	lines := strings.Split(src, "\n")
	filtered := lines[:0]
	for _, l := range lines {
		if !strings.HasPrefix(strings.TrimSpace(l), "package ") {
			filtered = append(filtered, l)
		}
	}
	return Header + "\n" + strings.Join(filtered, "\n")
}
