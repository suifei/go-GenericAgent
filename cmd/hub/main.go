// cmd/hub — GenericAgent service hub launcher (CLI mode).
// Mirrors hub.pyw (tkinter GUI) without the graphical interface.
// Manages background processes for all enabled reflect modules and frontend bots.
//
// Usage:
//
//	go-GenericAgent-hub [--start service1,service2] [--list]
//	go-GenericAgent-hub                    # interactive: shows services, toggle with Enter
package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
)

var selfBin string // path to go-GenericAgent binary

func init() {
	// Locate the go-GenericAgent binary next to this executable
	exeDir := filepath.Dir(os.Args[0])
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	selfBin = filepath.Join(exeDir, "go-GenericAgent"+ext)
	if _, err := os.Stat(selfBin); err != nil {
		// Fallback: search PATH
		if p, err := exec.LookPath("go-GenericAgent"); err == nil {
			selfBin = p
		}
	}
}

// service describes a manageable subprocess.
type service struct {
	Name string
	Args []string
}

// builtinServices returns all known services that can be started.
func builtinServices() []service {
	return []service{
		{Name: "reflect/scheduler", Args: []string{"reflect", "-m", "scheduler"}},
		{Name: "reflect/autonomous", Args: []string{"reflect", "-m", "autonomous"}},
		{Name: "reflect/goal_mode", Args: []string{"reflect", "-m", "goal_mode"}},
		{Name: "reflect/team_worker", Args: []string{"reflect", "-m", "team_worker"}},
		{Name: "frontends/telegram", Args: []string{"tg"}},
		{Name: "frontends/feishu", Args: []string{"feishu"}},
		{Name: "frontends/discord", Args: []string{"discord"}},
		{Name: "frontends/dingtalk", Args: []string{"dingtalk"}},
		{Name: "frontends/wecom", Args: []string{"wecom"}},
		{Name: "frontends/qq", Args: []string{"qq"}},
		{Name: "frontends/conductor", Args: []string{"conductor"}},
		{Name: "frontends/acp", Args: []string{"acp"}},
	}
}

type manager struct {
	mu      sync.Mutex
	procs   map[string]*exec.Cmd
	logBufs map[string][]string
}

func newManager() *manager {
	return &manager{
		procs:   make(map[string]*exec.Cmd),
		logBufs: make(map[string][]string),
	}
}

func (m *manager) isRunning(name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	cmd := m.procs[name]
	return cmd != nil && cmd.ProcessState == nil
}

func (m *manager) start(svc service) {
	m.mu.Lock()
	if cmd := m.procs[svc.Name]; cmd != nil && cmd.ProcessState == nil {
		m.mu.Unlock()
		fmt.Printf("[hub] %s already running\n", svc.Name)
		return
	}
	cmd := exec.Command(selfBin, svc.Args...)
	cmd.Env = os.Environ()
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	m.procs[svc.Name] = cmd
	m.mu.Unlock()

	if err := cmd.Start(); err != nil {
		fmt.Printf("[hub] start %s failed: %v\n", svc.Name, err)
		return
	}
	fmt.Printf("[hub] started %s (pid %d)\n", svc.Name, cmd.Process.Pid)
	go func() {
		scanner := bufio.NewScanner(pr)
		for scanner.Scan() {
			line := scanner.Text()
			m.mu.Lock()
			buf := m.logBufs[svc.Name]
			buf = append(buf, line)
			if len(buf) > 500 {
				buf = buf[len(buf)-500:]
			}
			m.logBufs[svc.Name] = buf
			m.mu.Unlock()
			fmt.Printf("[%s] %s\n", svc.Name, line)
		}
		_ = pw.Close()
	}()
	go func() {
		_ = cmd.Wait()
		fmt.Printf("[hub] %s exited\n", svc.Name)
	}()
}

func (m *manager) stop(name string) {
	m.mu.Lock()
	cmd := m.procs[name]
	m.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return
	}
	fmt.Printf("[hub] stopping %s\n", name)
	_ = cmd.Process.Signal(syscall.SIGTERM)
}

func (m *manager) stopAll() {
	m.mu.Lock()
	names := make([]string, 0, len(m.procs))
	for n := range m.procs {
		names = append(names, n)
	}
	m.mu.Unlock()
	for _, n := range names {
		m.stop(n)
	}
}

func main() {
	services := builtinServices()
	mgr := newManager()

	// Parse --start flag
	var toStart []string
	listOnly := false
	for i := 1; i < len(os.Args); i++ {
		switch os.Args[i] {
		case "--list":
			listOnly = true
		case "--start":
			if i+1 < len(os.Args) {
				i++
				toStart = strings.Split(os.Args[i], ",")
			}
		case "--all":
			for _, s := range services {
				toStart = append(toStart, s.Name)
			}
		}
	}

	if listOnly {
		fmt.Println("Available services:")
		for _, s := range services {
			fmt.Printf("  %s\n", s.Name)
		}
		return
	}

	if len(toStart) > 0 {
		// Start specified services then wait for Ctrl-C
		for _, name := range toStart {
			for _, svc := range services {
				if svc.Name == name || strings.HasSuffix(svc.Name, "/"+name) {
					mgr.start(svc)
					break
				}
			}
		}
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
		<-sigCh
		mgr.stopAll()
		return
	}

	// Interactive mode: list services and prompt
	fmt.Println("GenericAgent Hub — service manager")
	fmt.Println("Commands: start <name>, stop <name>, status, all, quit")
	for _, s := range services {
		fmt.Printf("  - %s\n", s.Name)
	}
	fmt.Println()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	scanner := bufio.NewScanner(os.Stdin)
	for {
		fmt.Print("hub> ")
		select {
		case <-sigCh:
			mgr.stopAll()
			return
		default:
		}
		if !scanner.Scan() {
			break
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		parts := strings.Fields(line)
		cmd := parts[0]
		switch cmd {
		case "quit", "exit":
			mgr.stopAll()
			return
		case "all":
			for _, s := range services {
				mgr.start(s)
			}
		case "status":
			for _, s := range services {
				state := "stopped"
				if mgr.isRunning(s.Name) {
					state = "running"
				}
				fmt.Printf("  %-40s %s\n", s.Name, state)
			}
		case "start":
			if len(parts) < 2 {
				fmt.Println("Usage: start <name>")
				continue
			}
			arg := parts[1]
			found := false
			for _, s := range services {
				if s.Name == arg || strings.HasSuffix(s.Name, "/"+arg) {
					mgr.start(s)
					found = true
					break
				}
			}
			if !found {
				fmt.Printf("Unknown service: %s\n", arg)
			}
		case "stop":
			if len(parts) < 2 {
				fmt.Println("Usage: stop <name>")
				continue
			}
			mgr.stop(parts[1])
		default:
			fmt.Printf("Unknown command: %s\n", cmd)
		}
	}

	mgr.stopAll()
}
