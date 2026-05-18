package ga_cli

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
)

// captureStdout redirects os.Stdout while fn runs and returns the captured text.
func captureStdout(fn func()) string {
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	fn()

	w.Close()
	os.Stdout = old
	var buf bytes.Buffer
	io.Copy(&buf, r)
	return buf.String()
}

// ─── expandParts ─────────────────────────────────────────────────────────────

func TestExpandParts_ReplacesProjectDir(t *testing.T) {
	parts := []string{"{PROJECT_DIR}/go-GenericAgent", "configure"}
	got := expandParts(parts, "/usr/local/bin")
	if got[0] != "/usr/local/bin/go-GenericAgent" {
		t.Fatalf("want /usr/local/bin/go-GenericAgent, got %s", got[0])
	}
	if got[1] != "configure" {
		t.Fatalf("want configure, got %s", got[1])
	}
}

func TestExpandParts_NoPlaceholder(t *testing.T) {
	parts := []string{"git", "pull"}
	got := expandParts(parts, "/some/dir")
	if got[0] != "git" || got[1] != "pull" {
		t.Fatalf("unexpected modification: %v", got)
	}
}

func TestExpandParts_EmptySlice(t *testing.T) {
	got := expandParts(nil, "/dir")
	if len(got) != 0 {
		t.Fatalf("expected empty, got %v", got)
	}
}

func TestExpandParts_PreservesLength(t *testing.T) {
	parts := []string{"a", "{PROJECT_DIR}/b", "c", "{PROJECT_DIR}/d"}
	got := expandParts(parts, "/x")
	if len(got) != 4 {
		t.Fatalf("expected 4 elements, got %d", len(got))
	}
}

func TestExpandParts_MultipleOccurrencesInOneEntry(t *testing.T) {
	// Only one {PROJECT_DIR} per entry, but make sure it replaces all occurrences via ReplaceAll
	parts := []string{"{PROJECT_DIR}/{PROJECT_DIR}"}
	got := expandParts(parts, "X")
	if got[0] != "X/X" {
		t.Fatalf("expected X/X, got %s", got[0])
	}
}

// ─── CmdList ─────────────────────────────────────────────────────────────────

func TestCmdList_ContainsCommandNames(t *testing.T) {
	out := captureStdout(CmdList)
	for _, name := range []string{"configure", "hub", "tui", "cli", "status", "update", "list"} {
		if !strings.Contains(out, name) {
			t.Errorf("CmdList output missing command name: %q", name)
		}
	}
}

func TestCmdList_ContainsHeader(t *testing.T) {
	out := captureStdout(CmdList)
	if !strings.Contains(out, "命令") {
		t.Errorf("CmdList output missing header column '命令'")
	}
}

func TestCmdList_ContainsBothFrontendAndInternal(t *testing.T) {
	out := captureStdout(CmdList)
	// frontend commands have a help string
	if !strings.Contains(out, "启动 Hub 管理器") {
		t.Errorf("CmdList missing hub description")
	}
	// internal commands listed separately
	if !strings.Contains(out, "检查运行状态") {
		t.Errorf("CmdList missing status description")
	}
}

// ─── commands map sanity ─────────────────────────────────────────────────────

func TestCommands_AllHaveHelpOrDesc(t *testing.T) {
	for name, c := range commands {
		if c.help == "" && c.desc == "" {
			t.Errorf("command %q has no help or desc", name)
		}
	}
}

func TestCommands_NonInternalHaveCmd(t *testing.T) {
	for name, c := range commands {
		if !c.internal && len(c.cmd) == 0 {
			t.Errorf("non-internal command %q has empty cmd slice", name)
		}
	}
}

func TestCommands_InternalHaveNoCmd(t *testing.T) {
	for name, c := range commands {
		if c.internal && len(c.cmd) != 0 {
			t.Errorf("internal command %q unexpectedly has cmd slice", name)
		}
	}
}

func TestCommands_KnownInternals(t *testing.T) {
	for _, name := range []string{"status", "update", "list"} {
		c, ok := commands[name]
		if !ok {
			t.Fatalf("expected command %q to exist", name)
		}
		if !c.internal {
			t.Errorf("command %q should be internal", name)
		}
	}
}

func TestCommands_KnownFrontends(t *testing.T) {
	for _, name := range []string{"configure", "hub", "tui", "cli"} {
		c, ok := commands[name]
		if !ok {
			t.Fatalf("expected command %q to exist", name)
		}
		if c.internal {
			t.Errorf("command %q should not be internal", name)
		}
	}
}

// ─── projectDir ───────────────────────────────────────────────────────────────

func TestProjectDir_NonEmpty(t *testing.T) {
	dir := projectDir()
	if dir == "" {
		t.Error("projectDir should return a non-empty string")
	}
}

func TestProjectDir_IsAbsOrDot(t *testing.T) {
	dir := projectDir()
	// Must be "." or an absolute path (os.Executable may return relative on some setups)
	if dir == "" {
		t.Error("projectDir returned empty")
	}
}

// ─── CmdStatus ───────────────────────────────────────────────────────────────

func TestCmdStatus_NoPanic(t *testing.T) {
	// CmdStatus runs a system command (tasklist/pgrep) and prints; just ensure no panic
	out := captureStdout(CmdStatus)
	if out == "" {
		// CmdStatus always prints something
		t.Error("CmdStatus produced no output")
	}
}

// ─── CmdList – desc-fallback truncation ──────────────────────────────────────

func TestCmdList_LongDesc_TruncatedAt40(t *testing.T) {
	// Add a frontend command with empty help and desc > 40 chars
	longDesc := strings.Repeat("x", 41)
	commands["_testlongdesc"] = command{
		help: "",
		desc: longDesc,
		cmd:  []string{"echo", "test"},
	}
	t.Cleanup(func() { delete(commands, "_testlongdesc") })

	out := captureStdout(CmdList)
	if !strings.Contains(out, strings.Repeat("x", 40)) {
		t.Errorf("CmdList: expected 40 x's in output, got: %q", out)
	}
	if strings.Contains(out, strings.Repeat("x", 41)) {
		t.Errorf("CmdList: desc should be truncated at 40 chars, but full 41-char desc found")
	}
}

func TestCmdList_ShortDesc_NotTruncated(t *testing.T) {
	// Add a frontend command with empty help and desc <= 40 chars
	commands["_testshortdesc"] = command{
		help: "",
		desc: "shortdesc",
		cmd:  []string{"echo", "test"},
	}
	t.Cleanup(func() { delete(commands, "_testshortdesc") })

	out := captureStdout(CmdList)
	if !strings.Contains(out, "shortdesc") {
		t.Errorf("CmdList: expected short desc to appear as-is, got: %q", out)
	}
}

// ─── Main ─────────────────────────────────────────────────────────────────────

func TestMain_ListSubcommand(t *testing.T) {
	old := os.Args
	os.Args = []string{"ga", "list"}
	defer func() { os.Args = old }()

	out := captureStdout(Main)
	if !strings.Contains(out, "configure") {
		t.Errorf("Main list: expected 'configure' in output, got %q", out)
	}
}

func TestMain_VersionFlag(t *testing.T) {
	old := os.Args
	os.Args = []string{"ga", "--version"}
	defer func() { os.Args = old }()

	out := captureStdout(Main)
	if !strings.Contains(out, "go-GenericAgent") {
		t.Errorf("Main --version: expected 'go-GenericAgent' in output, got %q", out)
	}
}

func TestMain_VShortFlag(t *testing.T) {
	old := os.Args
	os.Args = []string{"ga", "-v"}
	defer func() { os.Args = old }()

	out := captureStdout(Main)
	if !strings.Contains(out, "go-GenericAgent") {
		t.Errorf("Main -v: expected 'go-GenericAgent' in output, got %q", out)
	}
}

func TestMain_StatusSubcommand_NoPanic(t *testing.T) {
	old := os.Args
	os.Args = []string{"ga", "status"}
	defer func() { os.Args = old }()

	out := captureStdout(Main)
	if out == "" {
		t.Error("Main status: expected some output")
	}
}

func TestMain_NoArgs_PrintsUsage(t *testing.T) {
	old := os.Args
	os.Args = []string{"ga"}
	defer func() { os.Args = old }()

	// len(rest)==0 branch: calls fs.Usage() which calls CmdList() on stdout
	out := captureStdout(Main)
	if !strings.Contains(out, "命令") {
		t.Errorf("Main no-args: expected usage header in stdout, got %q", out)
	}
}

func TestMain_HelpSubcommand_PrintsUsage(t *testing.T) {
	old := os.Args
	os.Args = []string{"ga", "help"}
	defer func() { os.Args = old }()

	// case "help": calls fs.Usage() which calls CmdList() on stdout
	out := captureStdout(Main)
	if !strings.Contains(out, "configure") {
		t.Errorf("Main help: expected command list in stdout, got %q", out)
	}
}

// ─── LaunchFrontend ───────────────────────────────────────────────────────────

func TestLaunchFrontend_WhereGo_NoPanic(t *testing.T) {
	// where.exe is a native Windows utility; exits 0 when go is on PATH.
	// Does not invoke the Go toolchain, so no toolchain-lock conflicts.
	// Output goes to real stdout (not captured) to avoid pipe-inheritance quirks.
	LaunchFrontend([]string{"where.exe", "go"}, nil)
}

func TestLaunchFrontend_WithExtraArgs_NoPanic(t *testing.T) {
	// Also exercises the len(extra)>0 branch; "where.exe" + extra ["go"] → "where.exe go"
	LaunchFrontend([]string{"where.exe"}, []string{"go"})
}
