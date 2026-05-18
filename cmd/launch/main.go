// cmd/launch — go-GenericAgent one-click launcher.
//
// Mirrors launch.pyw 1:1, replacing the Streamlit+webview stack with the
// Go conductor server + system default browser.
//
// What it does:
//  1. Start the conductor HTTP server on a free port (or --port).
//  2. Wait up to 3 s for the server to respond, then open the URL in the
//     system default browser.
//  3. Optionally start bot services as child processes (--tg, --feishu, etc.).
//  4. Block until SIGINT/SIGTERM, then kill all children and exit.
//
// Usage:
//
//	go-GenericAgent-launch [--port PORT] [--host HOST] [--tg] [--feishu] [--discord]
//	                [--wecom] [--dingtalk] [--qq] [--sched] [--llm N]
package main

import (
	"flag"
	"fmt"
	"math/rand"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
)

func main() {
	// ── flags ──────────────────────────────────────────────────────────────────
	port := flag.Int("port", 0, "Conductor port (0 = auto-pick from 18501-18599)")
	host := flag.String("host", "127.0.0.1", "Conductor listen host")
	llmNo := flag.Int("llm", 0, "LLM index to use")
	startTG := flag.Bool("tg", false, "Start Telegram bot")
	startFS := flag.Bool("feishu", false, "Start Feishu bot")
	startDC := flag.Bool("discord", false, "Start Discord bot")
	startWX := flag.Bool("wechat", false, "Start WeChat bot")
	startWC := flag.Bool("wecom", false, "Start WeCom bot")
	startDT := flag.Bool("dingtalk", false, "Start DingTalk bot")
	startQQ := flag.Bool("qq", false, "Start QQ bot")
	startSched := flag.Bool("sched", false, "Start task scheduler (reflect/scheduler)")
	flag.Parse()

	// ── locate the go-GenericAgent binary (sits next to this executable) ─────────────
	selfBin, err := os.Executable()
	if err != nil {
		selfBin = "go-GenericAgent"
	}
	dir := filepath.Dir(selfBin)
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	go-GenericAgent := filepath.Join(dir, "go-GenericAgent"+ext)
	if _, statErr := os.Stat(go-GenericAgent); statErr != nil {
		// Fallback: search PATH
		if p, lookErr := exec.LookPath("go-GenericAgent"); lookErr == nil {
			go-GenericAgent = p
		}
	}

	// ── pick a free port ──────────────────────────────────────────────────────
	listenPort := *port
	if listenPort == 0 {
		listenPort = findFreePort(18501, 18599)
	}
	url := fmt.Sprintf("http://%s:%d", *host, listenPort)

	// ── start conductor ───────────────────────────────────────────────────────
	conductorArgs := []string{"conductor", "--host", *host, "--port", fmt.Sprintf("%d", listenPort)}
	conductorProc := startService(go-GenericAgent, conductorArgs, "conductor")
	defer conductorProc.Process.Kill() //nolint:errcheck

	// ── wait for server to accept connections (max 5 s) ──────────────────────
	fmt.Printf("[Launch] Waiting for conductor at %s ...\n", url)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(url) //nolint:noctx
		if err == nil {
			resp.Body.Close()
			break
		}
		time.Sleep(250 * time.Millisecond)
	}

	// ── open in default browser ───────────────────────────────────────────────
	fmt.Printf("[Launch] Opening %s in browser\n", url)
	openBrowser(url)

	// ── optional services ─────────────────────────────────────────────────────
	var children []*exec.Cmd

	spawn := func(label string, args []string) {
		p := startService(go-GenericAgent, args, label)
		children = append(children, p)
	}

	if *startTG {
		spawn("telegram", []string{"tg"})
	} else {
		fmt.Println("[Launch] Telegram Bot not enabled (use --tg)")
	}
	if *startFS {
		spawn("feishu", []string{"feishu"})
	} else {
		fmt.Println("[Launch] Feishu Bot not enabled (use --feishu)")
	}
	if *startDC {
		spawn("discord", []string{"discord"})
	} else {
		fmt.Println("[Launch] Discord Bot not enabled (use --discord)")
	}
	if *startWX {
		spawn("wechat", []string{"wechat"})
	} else {
		fmt.Println("[Launch] WeChat Bot not enabled (use --wechat)")
	}
	if *startWC {
		spawn("wecom", []string{"wecom"})
	} else {
		fmt.Println("[Launch] WeCom Bot not enabled (use --wecom)")
	}
	if *startDT {
		spawn("dingtalk", []string{"dingtalk"})
	} else {
		fmt.Println("[Launch] DingTalk Bot not enabled (use --dingtalk)")
	}
	if *startQQ {
		spawn("qq", []string{"qq"})
	} else {
		fmt.Println("[Launch] QQ Bot not enabled (use --qq)")
	}
	if *startSched {
		spawn("scheduler", []string{"reflect", "-m", "scheduler", "--llm", fmt.Sprintf("%d", *llmNo)})
		fmt.Println("[Launch] Task Scheduler started")
	} else {
		fmt.Println("[Launch] Task Scheduler not enabled (use --sched)")
	}

	// ── wait for signal ───────────────────────────────────────────────────────
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig

	fmt.Println("\n[Launch] Shutting down...")
	for _, p := range children {
		if p.Process != nil {
			p.Process.Kill() //nolint:errcheck
		}
	}
}

// startService launches go-GenericAgent with the given sub-command args.
// stdout/stderr are inherited so logs appear in the terminal.
func startService(bin string, args []string, label string) *exec.Cmd {
	cmd := exec.Command(bin, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "[Launch] Failed to start %s: %v\n", label, err)
	} else {
		fmt.Printf("[Launch] Started %s (pid %d)\n", label, cmd.Process.Pid)
	}
	return cmd
}

// openBrowser opens a URL in the system's default browser.
// Mirrors launch.pyw webview → browser upgrade.
func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default: // linux, etc.
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "[Launch] Could not open browser: %v\n", err)
		fmt.Printf("[Launch] Please open manually: %s\n", url)
	}
}

// findFreePort picks a random free TCP port in [lo, hi].
// Mirrors launch.pyw::find_free_port.
func findFreePort(lo, hi int) int {
	ports := rand.Perm(hi-lo+1) // shuffle
	for _, offset := range ports {
		p := lo + offset
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err == nil {
			ln.Close()
			return p
		}
	}
	// Fallback: let OS pick
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 18501
	}
	p := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return p
}
