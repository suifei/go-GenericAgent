// Package ga_cli implements the GenericAgent CLI command dispatcher.
// Mirrors ga_cli/cli.py — launch frontends and built-in utility commands.
package ga_cli

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// command describes one dispatchable sub-command.
type command struct {
	help     string
	desc     string
	cmd      []string // nil = internal handler
	internal bool
	flags    map[string]flagOverride
}

// flagOverride replaces the base cmd when a named flag is present.
type flagOverride struct {
	help string
	cmd  []string
}

// projectDir returns the directory containing the go-GenericAgent binary.
func projectDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(exe)
}

func expandParts(parts []string, projDir string) []string {
	out := make([]string, len(parts))
	for i, p := range parts {
		p = strings.ReplaceAll(p, "{PROJECT_DIR}", projDir)
		out[i] = p
	}
	return out
}

// commands is the registry of all CLI sub-commands.
// Python-side commands that relied on Python frontends now point to the
// equivalent go-GenericAgent sub-command or the compiled binary directly.
var commands = map[string]command{
	"configure": {
		help: "运行初始配置向导",
		desc: "配置 API Key、模型参数等基础设置",
		cmd:  []string{"{PROJECT_DIR}/go-GenericAgent", "configure"},
	},
	"hub": {
		help: "启动 Hub 管理器",
		desc: "启动 hub 前端管理面板",
		cmd:  []string{"{PROJECT_DIR}/go-GenericAgent", "hub"},
	},
	"tui": {
		help: "启动终端 TUI",
		desc: "启动终端图形界面（bubbletea），适合纯终端环境",
		cmd:  []string{"{PROJECT_DIR}/go-GenericAgent", "tui"},
	},
	"cli": {
		help: "启动 CLI 对话",
		desc: "启动命令行交互对话模式，最轻量的使用方式",
		cmd:  []string{"{PROJECT_DIR}/go-GenericAgent"},
	},
	"status": {
		help:     "检查运行状态",
		desc:     "检查当前是否已有 go-GenericAgent 进程在运行",
		internal: true,
	},
	"update": {
		help:     "更新项目 (git pull + go build)",
		desc:     "从 Git 拉取最新代码并重新编译",
		internal: true,
	},
	"list": {
		help:     "列出所有可用前端/服务",
		desc:     "显示所有注册的命令",
		internal: true,
	},
}

// CmdList prints all registered commands.
func CmdList() {
	fmt.Println()
	fmt.Printf("  %-20s  %s\n", "命令", "说明")
	fmt.Printf("  %-20s  %s\n", strings.Repeat("━", 20), strings.Repeat("━", 40))

	var front, internal []string
	for name, c := range commands {
		if c.internal {
			internal = append(internal, name)
		} else {
			front = append(front, name)
		}
	}
	slices.Sort(front)
	slices.Sort(internal)

	for _, name := range front {
		c := commands[name]
		help := c.help
		if help == "" {
			if len(c.desc) > 40 {
				help = c.desc[:40]
			} else {
				help = c.desc
			}
		}
		fmt.Printf("  %-20s  %s\n", name, help)
	}
	fmt.Println()
	for _, name := range internal {
		c := commands[name]
		fmt.Printf("  %-20s  %s\n", name, c.help)
	}
	fmt.Println()
}

// CmdStatus checks for running go-GenericAgent processes.
func CmdStatus() {
	var checkCmd *exec.Cmd
	if runtime.GOOS == "windows" {
		checkCmd = exec.Command("tasklist", "/FI", "IMAGENAME eq go-GenericAgent.exe")
	} else {
		checkCmd = exec.Command("pgrep", "-l", "go-GenericAgent")
	}
	out, err := checkCmd.Output()
	if err != nil || strings.TrimSpace(string(out)) == "" {
		fmt.Println("⚫ go-GenericAgent 进程未运行")
		return
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	fmt.Printf("🟢 运行中: %d 个进程\n", len(lines))
	for _, l := range lines {
		fmt.Printf("   %s\n", l)
	}
}

// CmdUpdate runs git pull and go build.
func CmdUpdate() {
	projDir := projectDir()
	fmt.Println("🔄 git pull...")
	pull := exec.Command("git", "pull")
	pull.Dir = projDir
	pull.Stdout = os.Stdout
	pull.Stderr = os.Stderr
	if err := pull.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "git pull failed: %v\n", err)
	}
	fmt.Println("🔨 go build...")
	build := exec.Command("go", "build", "-o", "go-GenericAgent", "./cmd/go-GenericAgent/...")
	build.Dir = projDir
	build.Stdout = os.Stdout
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "go build failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("✅ 更新完成")
}

// LaunchFrontend expands and runs a command list, forwarding extra args.
func LaunchFrontend(parts []string, extra []string) {
	projDir := projectDir()
	full := expandParts(parts, projDir)
	if len(extra) > 0 {
		full = append(full, extra...)
	}
	fmt.Printf("🚀 %s\n", strings.Join(full, " "))
	os.Stdout.Sync()

	cmd := exec.Command(full[0], full[1:]...)
	cmd.Dir = projDir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	if err := cmd.Run(); err != nil {
		os.Exit(cmd.ProcessState.ExitCode())
	}
}

// Main is the CLI entrypoint — mirrors ga_cli/cli.py::main().
func Main() {
	fs := flag.NewFlagSet("ga", flag.ContinueOnError)
	version := fs.Bool("version", false, "显示版本")
	vshort := fs.Bool("v", false, "显示版本")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "用法: ga <命令> [参数...]\n\n示例:\n")
		fmt.Fprintf(os.Stderr, "  ga cli               启动 CLI 对话\n")
		fmt.Fprintf(os.Stderr, "  ga tui               启动终端 TUI\n")
		fmt.Fprintf(os.Stderr, "  ga list              列出所有命令\n\n")
		CmdList()
	}

	args := os.Args[1:]
	// Separate the subcommand from any flags that come after it
	if err := fs.Parse(args); err != nil && err != flag.ErrHelp {
		os.Exit(2)
	}

	if *version || *vshort {
		fmt.Println("go-GenericAgent v0.1.0")
		return
	}

	rest := fs.Args()
	if len(rest) == 0 {
		fs.Usage()
		return
	}

	cmdName := rest[0]
	extra := rest[1:]

	switch cmdName {
	case "help", "":
		fs.Usage()
		return
	case "list":
		CmdList()
		return
	case "status":
		CmdStatus()
		return
	case "update":
		CmdUpdate()
		return
	}

	c, ok := commands[cmdName]
	if !ok {
		fmt.Fprintf(os.Stderr, "❌ 未知命令: %s\n   使用 'ga list' 查看可用命令\n", cmdName)
		os.Exit(1)
	}
	if c.internal {
		fmt.Fprintf(os.Stderr, "❌ 命令 %s 没有配置启动命令\n", cmdName)
		os.Exit(1)
	}

	// Handle per-command flags (e.g. --native)
	parts := append([]string(nil), c.cmd...)
	for flagName, override := range c.flags {
		idx := slices.Index(extra, flagName)
		if idx >= 0 {
			parts = override.cmd
			extra = slices.Delete(extra, idx, idx+1)
			break
		}
	}

	LaunchFrontend(parts, extra)
}
