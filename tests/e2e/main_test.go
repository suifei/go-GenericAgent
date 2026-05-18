//go:build e2e

// Package e2e provides end-to-end tests for all go-GenericAgent cmd binaries.
//
// Run with:
//
//	cd go-GenericAgent
//	go test -tags e2e -v -timeout 120s ./tests/e2e/
//
// TestMain builds all cmd binaries to a temp directory before any test runs.
// Tests then exercise each binary via exec.Command and check exit codes, stdout
// and stderr content, and HTTP responses for server binaries.
package e2e

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// ── package-level binary paths ───────────────────────────────────────────────

var (
	projectRoot    string
	binDir         string // temp dir holding all built binaries
	go-GenericAgentBin    string
	gaBin          string
	gaCliBin       string
	hubBin         string
	launchBin      string
	skillsearchBin string
	desktoppetBin  string
)

// ext returns ".exe" on Windows, "" on other platforms.
func ext() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// findProjectRoot walks up from this file's directory until it finds go.mod.
func findProjectRoot() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("runtime.Caller failed")
	}
	dir := filepath.Dir(file)
	for i := 0; i < 10; i++ {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		dir = filepath.Dir(dir)
	}
	return "", fmt.Errorf("go.mod not found")
}

// buildBin runs `go build -o <dst> <pkg>` from projectRoot.
func buildBin(pkg, dst string) error {
	cmd := exec.Command("go", "build", "-o", dst, pkg)
	cmd.Dir = projectRoot
	cmd.Env = os.Environ()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go build %s: %w\n%s", pkg, err, stderr.String())
	}
	return nil
}

// TestMain builds all cmd binaries into a temp dir, runs the tests, then cleans up.
func TestMain(m *testing.M) {
	var err error
	projectRoot, err = findProjectRoot()
	if err != nil {
		fmt.Fprintf(os.Stderr, "[e2e] cannot find project root: %v\n", err)
		os.Exit(1)
	}

	binDir, err = os.MkdirTemp("", "go-GenericAgent-e2e-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "[e2e] cannot create temp dir: %v\n", err)
		os.Exit(1)
	}

	type buildTarget struct {
		pkg string
		dst *string
		bin string
	}

	targets := []buildTarget{
		{"./cmd/go-GenericAgent", &go-GenericAgentBin, "go-GenericAgent" + ext()},
		{"./cmd/ga", &gaBin, "ga" + ext()},
		{"./cmd/ga_cli", &gaCliBin, "ga_cli" + ext()},
		{"./cmd/hub", &hubBin, "hub" + ext()},
		{"./cmd/launch", &launchBin, "launch" + ext()},
		{"./cmd/skillsearch", &skillsearchBin, "skillsearch" + ext()},
		// desktoppet requires Windows GUI; still build on all platforms
		{"./cmd/desktoppet", &desktoppetBin, "desktoppet" + ext()},
	}

	buildErrs := false
	for _, t := range targets {
		dst := filepath.Join(binDir, t.bin)
		fmt.Printf("[e2e] building %s → %s\n", t.pkg, t.bin)
		if err := buildBin(t.pkg, dst); err != nil {
			fmt.Fprintf(os.Stderr, "[e2e] BUILD FAILED: %v\n", err)
			buildErrs = true
			continue
		}
		*t.dst = dst
		fmt.Printf("[e2e] ✓ %s\n", t.bin)
	}
	if buildErrs {
		fmt.Fprintln(os.Stderr, "[e2e] one or more builds failed, aborting tests")
		os.RemoveAll(binDir)
		os.Exit(2)
	}

	code := m.Run()
	os.RemoveAll(binDir)
	os.Exit(code)
}

// ── helpers ──────────────────────────────────────────────────────────────────

// runCmd runs the binary at path with args and a timeout.
// Returns stdout, stderr, and exit error.
func runCmd(timeout time.Duration, path string, args ...string) (string, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = projectRoot
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

// mustContain fails the test if the combined output does not contain want.
func mustContain(t *testing.T, where, want string) {
	t.Helper()
	if !strings.Contains(where, want) {
		t.Errorf("expected output to contain %q, got:\n%s", want, where)
	}
}

// mustNotContain fails the test if the combined output contains unwanted.
func mustNotContain(t *testing.T, where, unwanted string) {
	t.Helper()
	if strings.Contains(where, unwanted) {
		t.Errorf("expected output NOT to contain %q, got:\n%s", unwanted, where)
	}
}

// skipIfMissing skips the test when the binary path is empty (build failed).
func skipIfMissing(t *testing.T, binPath string, name string) {
	t.Helper()
	if binPath == "" {
		t.Skipf("binary %s was not built, skipping", name)
	}
}

// findFreePort returns an available TCP port in the range [low, high].
func findFreePort(low, high int) int {
	for p := low; p <= high; p++ {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err == nil {
			ln.Close()
			return p
		}
	}
	return low // fallback
}

// waitHTTP polls url until it returns a non-error response or the deadline passes.
func waitHTTP(url string, deadline time.Duration) bool {
	end := time.Now().Add(deadline)
	client := &http.Client{Timeout: 2 * time.Second}
	for time.Now().Before(end) {
		resp, err := client.Get(url) //nolint:noctx
		if err == nil {
			resp.Body.Close()
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}
