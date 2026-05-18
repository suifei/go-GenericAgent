// Package main implements the ga-cli dispatcher.
// Mirrors genericagent/ga_cli/cli.py — maps legacy "ga <cmd>" to go-GenericAgent subcommands.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/spf13/cobra"
)

// binaryName returns the go-GenericAgent binary name for the current platform.
func binaryName() string {
	if runtime.GOOS == "windows" {
		return "go-GenericAgent.exe"
	}
	return "go-GenericAgent"
}

func hubBinaryName() string {
	if runtime.GOOS == "windows" {
		return "hub.exe"
	}
	return "hub"
}

// findBinary looks for a binary next to the ga binary or on PATH.
func findBinary(name string) string {
	self, err := os.Executable()
	if err == nil {
		candidate := filepath.Join(filepath.Dir(self), name)
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	if path, err := exec.LookPath(name); err == nil {
		return path
	}
	return name
}

// run launches go-GenericAgent with the given args, inheriting stdio.
func run(args ...string) error {
	bin := findBinary(binaryName())
	fmt.Printf("🚀 %s %s\n", bin, strings.Join(args, " "))
	cmd := exec.Command(bin, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// runHub launches the hub binary.
func runHub(args ...string) error {
	bin := findBinary(hubBinaryName())
	fmt.Printf("🚀 %s %s\n", bin, strings.Join(args, " "))
	cmd := exec.Command(bin, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func main() {
	rootCmd := &cobra.Command{
		Use:   "ga",
		Short: "GenericAgent 全局命令入口",
		Long:  "ga 是 go-GenericAgent 的便捷命令行入口，映射常用前端命令。",
	}

	// cli — interactive chat
	rootCmd.AddCommand(&cobra.Command{
		Use:   "cli",
		Short: "启动 CLI 对话 (最轻量的使用方式)",
		RunE: func(cmd *cobra.Command, args []string) error {
			return run(append([]string{"chat"}, args...)...)
		},
	})

	// web — conductor HTTP server
	rootCmd.AddCommand(&cobra.Command{
		Use:   "web",
		Short: "启动 Web 界面 (conductor HTTP+WebSocket 服务器)",
		RunE: func(cmd *cobra.Command, args []string) error {
			return run(append([]string{"conductor"}, args...)...)
		},
	})

	// tui — Bubble Tea TUI
	rootCmd.AddCommand(&cobra.Command{
		Use:   "tui",
		Short: "启动终端 TUI (Bubble Tea)",
		RunE: func(cmd *cobra.Command, args []string) error {
			return run(append([]string{"tui"}, args...)...)
		},
	})

	// hub — service manager
	rootCmd.AddCommand(&cobra.Command{
		Use:   "hub",
		Short: "启动 Hub 服务管理器",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runHub(args...)
		},
	})

	// configure — setup wizard
	rootCmd.AddCommand(&cobra.Command{
		Use:   "configure",
		Short: "运行初始配置向导 (生成 mykey.json)",
		RunE: func(cmd *cobra.Command, args []string) error {
			return run(append([]string{"configure"}, args...)...)
		},
	})

	// tg — Telegram bot
	rootCmd.AddCommand(&cobra.Command{
		Use:   "tg",
		Short: "启动 Telegram Bot 前端",
		RunE: func(cmd *cobra.Command, args []string) error {
			return run(append([]string{"tg"}, args...)...)
		},
	})

	// feishu — Feishu/Lark bot
	rootCmd.AddCommand(&cobra.Command{
		Use:   "feishu",
		Short: "启动飞书 Bot 前端",
		RunE: func(cmd *cobra.Command, args []string) error {
			return run(append([]string{"feishu"}, args...)...)
		},
	})

	// discord bot
	rootCmd.AddCommand(&cobra.Command{
		Use:   "discord",
		Short: "启动 Discord Bot 前端",
		RunE: func(cmd *cobra.Command, args []string) error {
			return run(append([]string{"discord"}, args...)...)
		},
	})

	// dingtalk bot
	rootCmd.AddCommand(&cobra.Command{
		Use:   "dingtalk",
		Short: "启动钉钉 Bot 前端",
		RunE: func(cmd *cobra.Command, args []string) error {
			return run(append([]string{"dingtalk"}, args...)...)
		},
	})

	// wecom bot
	rootCmd.AddCommand(&cobra.Command{
		Use:   "wecom",
		Short: "启动企业微信 Bot 前端",
		RunE: func(cmd *cobra.Command, args []string) error {
			return run(append([]string{"wecom"}, args...)...)
		},
	})

	// qq bot
	rootCmd.AddCommand(&cobra.Command{
		Use:   "qq",
		Short: "启动 QQ 官方 Bot 前端",
		RunE: func(cmd *cobra.Command, args []string) error {
			return run(append([]string{"qq"}, args...)...)
		},
	})

	// acp — ACP JSON-RPC bridge
	rootCmd.AddCommand(&cobra.Command{
		Use:   "acp",
		Short: "启动 ACP JSON-RPC Bridge (stdio)",
		RunE: func(cmd *cobra.Command, args []string) error {
			return run(append([]string{"acp"}, args...)...)
		},
	})

	// reflect
	rootCmd.AddCommand(&cobra.Command{
		Use:   "reflect",
		Short: "运行反射模块 (scheduler|autonomous|goal_mode|team_worker)",
		RunE: func(cmd *cobra.Command, args []string) error {
			return run(append([]string{"reflect"}, args...)...)
		},
	})

	// status — check if go-GenericAgent is running
	rootCmd.AddCommand(&cobra.Command{
		Use:   "status",
		Short: "检查运行状态",
		Run: func(cmd *cobra.Command, args []string) {
			bin := binaryName()
			out, err := exec.Command("pgrep", "-fl", bin).Output()
			if err != nil || len(strings.TrimSpace(string(out))) == 0 {
				// Windows: use tasklist
				out2, err2 := exec.Command("tasklist", "/FI",
					"IMAGENAME eq "+bin, "/FO", "CSV", "/NH").Output()
				if err2 == nil && strings.Contains(string(out2), bin) {
					fmt.Printf("🟢 %s 运行中\n%s", bin, string(out2))
					return
				}
				fmt.Printf("⚫ %s 未运行\n", bin)
				return
			}
			fmt.Printf("🟢 运行中:\n%s\n", strings.TrimSpace(string(out)))
		},
	})

	// update — git pull
	rootCmd.AddCommand(&cobra.Command{
		Use:   "update",
		Short: "更新项目 (git pull)",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Println("🔄 git pull...")
			c := exec.Command("git", "pull")
			c.Stdin = os.Stdin
			c.Stdout = os.Stdout
			c.Stderr = os.Stderr
			if err := c.Run(); err != nil {
				fmt.Fprintf(os.Stderr, "git pull failed: %v\n", err)
				os.Exit(1)
			}
		},
	})

	// list — list available commands
	rootCmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "列出所有可用命令",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Println()
			fmt.Printf("  %-20s  %s\n", "命令", "说明")
			fmt.Printf("  %-20s  %s\n", strings.Repeat("─", 20), strings.Repeat("─", 40))
			rows := [][2]string{
				{"cli", "启动 CLI 对话"},
				{"web", "启动 Web 界面 (conductor)"},
				{"tui", "启动终端 TUI (Bubble Tea)"},
				{"hub", "启动 Hub 服务管理器"},
				{"configure", "运行初始配置向导"},
				{"tg", "启动 Telegram Bot"},
				{"feishu", "启动飞书 Bot"},
				{"discord", "启动 Discord Bot"},
				{"dingtalk", "启动钉钉 Bot"},
				{"wecom", "启动企业微信 Bot"},
				{"qq", "启动 QQ 官方 Bot"},
				{"acp", "启动 ACP JSON-RPC Bridge"},
				{"reflect", "运行反射模块"},
				{"status", "检查运行状态"},
				{"update", "更新项目 (git pull)"},
				{"list", "列出所有命令"},
			}
			for _, r := range rows {
				fmt.Printf("  %-20s  %s\n", r[0], r[1])
			}
			fmt.Println()
		},
	})

	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}
