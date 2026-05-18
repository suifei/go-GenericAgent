package coderun_test

import (
	"strings"
	"testing"

	"github.com/go-GenericAgent/go-GenericAgent/internal/coderun"
)

func TestHeader_ContainsPackageMain(t *testing.T) {
	if !strings.Contains(coderun.Header, "package main") {
		t.Fatal("Header should contain 'package main'")
	}
}

func TestHeader_ContainsBuildIgnore(t *testing.T) {
	if !strings.Contains(coderun.Header, "go:build ignore") {
		t.Fatal("Header should contain //go:build ignore to prevent compilation")
	}
}

func TestHeader_ContainsRunHelper(t *testing.T) {
	if !strings.Contains(coderun.Header, "func _run(") {
		t.Fatal("Header should define _run() helper function")
	}
}

func TestWrapUserCode_StripsPackageClause(t *testing.T) {
	src := "package main\n\nfunc main() { println(\"hello\") }\n"
	wrapped := coderun.WrapUserCode(src)
	// The wrapped result should not have duplicate package main at the top
	// (header already has it; the user's "package main" should be stripped)
	count := strings.Count(wrapped, "package main")
	if count != 1 {
		t.Errorf("expected exactly 1 'package main' in wrapped output, got %d", count)
	}
}

func TestWrapUserCode_PreservesCode(t *testing.T) {
	src := "func main() { println(42) }\n"
	wrapped := coderun.WrapUserCode(src)
	if !strings.Contains(wrapped, "println(42)") {
		t.Error("WrapUserCode should preserve the original function body")
	}
}

func TestWrapUserCode_HeaderPrepended(t *testing.T) {
	src := "func main() {}\n"
	wrapped := coderun.WrapUserCode(src)
	if !strings.HasPrefix(wrapped, "//go:build ignore") {
		t.Error("wrapped code should start with //go:build ignore from Header")
	}
}

func TestWrapUserCode_EmptyInput(t *testing.T) {
	wrapped := coderun.WrapUserCode("")
	if wrapped == "" {
		t.Error("WrapUserCode of empty string should still return the header")
	}
	if !strings.Contains(wrapped, "package main") {
		t.Error("even empty input should produce a valid header")
	}
}
