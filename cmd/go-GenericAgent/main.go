package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-GenericAgent/go-GenericAgent/internal/agent"
	"github.com/go-GenericAgent/go-GenericAgent/internal/configure"
	"github.com/go-GenericAgent/go-GenericAgent/internal/frontends/acp"
	"github.com/go-GenericAgent/go-GenericAgent/internal/frontends/conductor"
	"github.com/go-GenericAgent/go-GenericAgent/internal/frontends/dingtalk"
	"github.com/go-GenericAgent/go-GenericAgent/internal/frontends/discord"
	"github.com/go-GenericAgent/go-GenericAgent/internal/frontends/feishu"
	"github.com/go-GenericAgent/go-GenericAgent/internal/frontends/qq"
	"github.com/go-GenericAgent/go-GenericAgent/internal/frontends/telegram"
	"github.com/go-GenericAgent/go-GenericAgent/internal/frontends/tui"
	"github.com/go-GenericAgent/go-GenericAgent/internal/frontends/wecom"
	"github.com/go-GenericAgent/go-GenericAgent/internal/llm"
	"github.com/go-GenericAgent/go-GenericAgent/internal/memory/ljqctrl"
	reflectmod "github.com/go-GenericAgent/go-GenericAgent/internal/reflect"
	"github.com/spf13/cobra"
)

func main() {
	// Set GA_LANG if not already set
	if os.Getenv("GA_LANG") == "" {
		// Default to zh (Chinese), override with --lang flag
		os.Setenv("GA_LANG", "zh")
	}

	rootCmd := &cobra.Command{
		Use:   "go-GenericAgent",
		Short: "go-GenericAgent — GenericAgent in Go",
		Long:  "go-GenericAgent is a self-evolving AI agent framework, ported from GenericAgent (Python).",
	}

	var (
		llmNo   int
		verbose bool
		input   string
		taskDir string
		langEN  bool
	)

	// chat (interactive / one-shot)
	chatCmd := &cobra.Command{
		Use:   "chat",
		Short: "Interactive chat or one-shot task",
		RunE: func(cmd *cobra.Command, args []string) error {
			if langEN {
				os.Setenv("GA_LANG", "en")
			}
			a := agent.NewGenericAgent()
			a.NextLLM(llmNo)
			go a.Run()

			if input != "" {
				return runSingleTask(a, input, verbose)
			}
			return runInteractive(a, verbose)
		},
	}
	chatCmd.Flags().IntVarP(&llmNo, "llm", "n", 0, "LLM index to use")
	chatCmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "Verbose output")
	chatCmd.Flags().StringVarP(&input, "input", "i", "", "One-shot input prompt")
	chatCmd.Flags().BoolVar(&langEN, "en", false, "Use English prompts")
	rootCmd.AddCommand(chatCmd)

	// task (file I/O task mode)
	taskCmd := &cobra.Command{
		Use:   "task [IODIR]",
		Short: "Run a one-shot task using file I/O",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if langEN {
				os.Setenv("GA_LANG", "en")
			}
			taskDir = args[0]
			return runTaskMode(taskDir, llmNo, verbose)
		},
	}
	taskCmd.Flags().IntVarP(&llmNo, "llm", "n", 0, "LLM index to use")
	taskCmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "Verbose output")
	taskCmd.Flags().BoolVar(&langEN, "en", false, "Use English prompts")
	rootCmd.AddCommand(taskCmd)

	// list-llms
	listCmd := &cobra.Command{
		Use:   "list-llms",
		Short: "List available LLM configurations",
		RunE: func(cmd *cobra.Command, args []string) error {
			a := agent.NewGenericAgent()
			llms := a.ListLLMs()
			if len(llms) == 0 {
				fmt.Println("No LLM configurations found in mykey.json")
				return nil
			}
			for _, l := range llms {
				marker := "  "
				if l.Current {
					marker = "▶ "
				}
				fmt.Printf("%s[%d] %s\n", marker, l.Index, l.Name)
			}
			return nil
		},
	}
	rootCmd.AddCommand(listCmd)

	// conductor server
	var (
		conductorHost string
		conductorPort int
	)
	conductorCmd := &cobra.Command{
		Use:   "conductor",
		Short: "Start the HTTP+WebSocket conductor server",
		RunE: func(cmd *cobra.Command, args []string) error {
			if langEN {
				os.Setenv("GA_LANG", "en")
			}
			return conductor.New(conductorHost, conductorPort).Start()
		},
	}
	conductorCmd.Flags().StringVar(&conductorHost, "host", "127.0.0.1", "Listen host")
	conductorCmd.Flags().IntVar(&conductorPort, "port", 8900, "Listen port")
	conductorCmd.Flags().BoolVar(&langEN, "en", false, "Use English prompts")
	rootCmd.AddCommand(conductorCmd)

	// acp bridge (JSON-RPC over stdio)
	var acpLLMNo int
	acpCmd := &cobra.Command{
		Use:   "acp",
		Short: "Start ACP JSON-RPC bridge over stdio",
		RunE: func(cmd *cobra.Command, args []string) error {
			acp.New(acpLLMNo).Serve()
			return nil
		},
	}
	acpCmd.Flags().IntVarP(&acpLLMNo, "llm", "n", 0, "LLM index to use")
	rootCmd.AddCommand(acpCmd)

	// fast-ask
	fastAskCmd := &cobra.Command{
		Use:   "fast-ask <cfg> <prompt>",
		Short: "Single-turn raw LLM ask without history",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfgName, prompt := args[0], args[1]
			sess, err := llm.ResolveSession(cfgName)
			if err != nil {
				return fmt.Errorf("resolve session %q: %w", cfgName, err)
			}
			ctx := context.Background()
			out := make(chan string, 512)
			done := make(chan struct{})
			go func() {
				defer close(done)
				for chunk := range out {
					fmt.Print(chunk)
				}
			}()
			userMsg := llm.Message{
				Role:    "user",
				Content: []llm.ContentBlock{{Type: "text", Text: prompt}},
			}
			_, err = sess.AskNative(ctx, userMsg, out)
			close(out)
			<-done
			fmt.Println()
			return err
		},
	}
	rootCmd.AddCommand(fastAskCmd)

	// telegram bot
	var tgLLMNo int
	tgCmd := &cobra.Command{
		Use:   "tg",
		Short: "Start Telegram bot frontend",
		RunE: func(cmd *cobra.Command, args []string) error {
			return telegram.StartFromMykeys(tgLLMNo)
		},
	}
	tgCmd.Flags().IntVarP(&tgLLMNo, "llm", "n", 0, "LLM index to use")
	rootCmd.AddCommand(tgCmd)

	// feishu bot
	var fsLLMNo int
	fsCmd := &cobra.Command{
		Use:   "feishu",
		Short: "Start Feishu (Lark) bot frontend",
		RunE: func(cmd *cobra.Command, args []string) error {
			return feishu.StartFromMykeys(fsLLMNo)
		},
	}
	fsCmd.Flags().IntVarP(&fsLLMNo, "llm", "n", 0, "LLM index to use")
	rootCmd.AddCommand(fsCmd)

	// configure wizard
	configureCmd := &cobra.Command{
		Use:   "configure",
		Short: "交互式配置向导 — 生成 mykey.json",
		RunE: func(cmd *cobra.Command, args []string) error {
			return configure.Run(agent.ScriptDir())
		},
	}
	rootCmd.AddCommand(configureCmd)

	// tui — Bubble Tea terminal UI
	var tuiLLMNo int
	tuiCmd := &cobra.Command{
		Use:   "tui",
		Short: "Start Bubble Tea terminal UI",
		RunE: func(cmd *cobra.Command, args []string) error {
			return tui.Start(tuiLLMNo)
		},
	}
	tuiCmd.Flags().IntVarP(&tuiLLMNo, "llm", "n", 0, "LLM index to use")
	rootCmd.AddCommand(tuiCmd)

	// discord bot
	var dcLLMNo int
	dcCmd := &cobra.Command{
		Use:   "discord",
		Short: "Start Discord bot frontend",
		RunE: func(cmd *cobra.Command, args []string) error {
			return discord.StartFromMykeys(dcLLMNo)
		},
	}
	dcCmd.Flags().IntVarP(&dcLLMNo, "llm", "n", 0, "LLM index to use")
	rootCmd.AddCommand(dcCmd)

	// dingtalk bot
	var dtLLMNo int
	dtCmd := &cobra.Command{
		Use:   "dingtalk",
		Short: "Start DingTalk (钉钉) bot frontend",
		RunE: func(cmd *cobra.Command, args []string) error {
			return dingtalk.StartFromMykeys(dtLLMNo)
		},
	}
	dtCmd.Flags().IntVarP(&dtLLMNo, "llm", "n", 0, "LLM index to use")
	rootCmd.AddCommand(dtCmd)

	// wecom bot
	var wcLLMNo int
	wcCmd := &cobra.Command{
		Use:   "wecom",
		Short: "Start WeCom (企业微信) bot frontend (HTTP callback)",
		RunE: func(cmd *cobra.Command, args []string) error {
			return wecom.StartFromMykeys(wcLLMNo)
		},
	}
	wcCmd.Flags().IntVarP(&wcLLMNo, "llm", "n", 0, "LLM index to use")
	rootCmd.AddCommand(wcCmd)

	// qq bot
	var qqLLMNo int
	qqCmd := &cobra.Command{
		Use:   "qq",
		Short: "Start QQ official bot frontend",
		RunE: func(cmd *cobra.Command, args []string) error {
			return qq.StartFromMykeys(qqLLMNo)
		},
	}
	qqCmd.Flags().IntVarP(&qqLLMNo, "llm", "n", 0, "LLM index to use")
	rootCmd.AddCommand(qqCmd)

	// reflect — run a reflector module (scheduler, autonomous, goal_mode, team_worker)
	var (
		reflectName  string
		reflectLLMNo int
		reflectArgs  []string
	)
	reflectCmd := &cobra.Command{
		Use:   "reflect",
		Short: "Run a reflect module (scheduler|autonomous|goal_mode|team_worker)",
		RunE: func(cmd *cobra.Command, args []string) error {
			argsMap := make(map[string]string)
			for _, kv := range reflectArgs {
				parts := strings.SplitN(kv, "=", 2)
				if len(parts) == 2 {
					argsMap[parts[0]] = parts[1]
				}
			}
			a := agent.NewGenericAgent()
			a.NextLLM(reflectLLMNo)
			go a.Run()
			time.Sleep(100 * time.Millisecond)
			sd := agent.ScriptDir()
			var r reflectmod.Reflector
			switch reflectName {
			case "autonomous":
				r = &reflectmod.Autonomous{}
			case "scheduler":
				r = reflectmod.NewScheduler(sd)
			case "goal_mode":
				r = reflectmod.NewGoalMode(sd)
			case "team_worker":
				r = reflectmod.NewTeamWorker(sd)
			default:
				return fmt.Errorf("unknown reflector: %q (choices: autonomous, scheduler, goal_mode, team_worker)", reflectName)
			}
			reflectmod.Run(a, r, argsMap, sd)
			return nil
		},
	}
	reflectCmd.Flags().StringVarP(&reflectName, "module", "m", "scheduler", "Reflector to run")
	reflectCmd.Flags().IntVarP(&reflectLLMNo, "llm", "n", 0, "LLM index to use")
	reflectCmd.Flags().StringSliceVar(&reflectArgs, "args", nil, "Key=value args for the reflector (e.g. goal_state=/tmp/g.json)")
	rootCmd.AddCommand(reflectCmd)

	// ljqctrl — keyboard/mouse automation (Windows-only; non-Windows returns ErrNotSupported)
	ljqctrlCmd := &cobra.Command{
		Use:   "ljqctrl",
		Short: "Keyboard and mouse automation (Windows only)",
	}

	// info
	ljqctrlCmd.AddCommand(&cobra.Command{
		Use:   "info",
		Short: "Print screen info as JSON",
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Printf(`{"dpi_scale":%g,"screen_width":%d,"screen_height":%d}`+"\n",
				ljqctrl.DPIScale, ljqctrl.ScreenWidth, ljqctrl.ScreenHeight)
			return nil
		},
	})

	// press <combo> [--stay <ms>]
	var ljqPressStay int
	ljqPressCmd := &cobra.Command{
		Use:   "press <combo>",
		Short: "Simulate key combo (e.g. ctrl+c, win+d, escape)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return ljqctrl.Press(args[0], time.Duration(ljqPressStay)*time.Millisecond)
		},
	}
	ljqPressCmd.Flags().IntVar(&ljqPressStay, "stay", 50, "Key hold duration in ms")
	ljqctrlCmd.AddCommand(ljqPressCmd)

	// click <x> <y>
	ljqctrlCmd.AddCommand(&cobra.Command{
		Use:   "click <x> <y>",
		Short: "Move cursor to physical coords and click",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			x, err := strconv.Atoi(args[0])
			if err != nil {
				return fmt.Errorf("invalid x: %v", err)
			}
			y, err := strconv.Atoi(args[1])
			if err != nil {
				return fmt.Errorf("invalid y: %v", err)
			}
			return ljqctrl.Click(x, y)
		},
	})

	// moveto <x> <y>
	ljqctrlCmd.AddCommand(&cobra.Command{
		Use:   "moveto <x> <y>",
		Short: "Move cursor without clicking",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			x, err := strconv.Atoi(args[0])
			if err != nil {
				return fmt.Errorf("invalid x: %v", err)
			}
			y, err := strconv.Atoi(args[1])
			if err != nil {
				return fmt.Errorf("invalid y: %v", err)
			}
			return ljqctrl.SetCursorPos(x, y)
		},
	})

	// mouseclick [--stay <ms>]
	var ljqMclickStay int
	ljqMclickCmd := &cobra.Command{
		Use:   "mouseclick",
		Short: "Press and release mouse button at current cursor position",
		RunE: func(cmd *cobra.Command, args []string) error {
			return ljqctrl.MouseClick(time.Duration(ljqMclickStay) * time.Millisecond)
		},
	}
	ljqMclickCmd.Flags().IntVar(&ljqMclickStay, "stay", 50, "Hold duration in ms")
	ljqctrlCmd.AddCommand(ljqMclickCmd)

	// dclick
	ljqctrlCmd.AddCommand(&cobra.Command{
		Use:   "dclick",
		Short: "Double-click at current cursor position",
		RunE: func(cmd *cobra.Command, args []string) error {
			return ljqctrl.MouseDClick()
		},
	})

	// mousedown / mouseup
	ljqctrlCmd.AddCommand(&cobra.Command{
		Use:   "mousedown",
		Short: "Hold left mouse button down",
		RunE: func(cmd *cobra.Command, args []string) error {
			return ljqctrl.MouseDown()
		},
	})
	ljqctrlCmd.AddCommand(&cobra.Command{
		Use:   "mouseup",
		Short: "Release left mouse button",
		RunE: func(cmd *cobra.Command, args []string) error {
			return ljqctrl.MouseUp()
		},
	})

	rootCmd.AddCommand(ljqctrlCmd)

	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

// runSingleTask runs a single one-shot task and exits.
func runSingleTask(a *agent.GenericAgent, input string, verbose bool) error {
	out := a.PutTask(input, "user", nil)
	for result := range out {
		if result.Done != "" {
			fmt.Print(result.Done)
			fmt.Println()
			return nil
		}
		if result.Next != "" && verbose {
			fmt.Print(result.Next)
		}
	}
	return nil
}

// runInteractive runs an interactive REPL loop.
func runInteractive(a *agent.GenericAgent, verbose bool) error {
	fmt.Println("go-GenericAgent interactive chat. Type /quit to exit, /llm N to switch LLM.")
	scanner := bufio.NewScanner(os.Stdin)
	for {
		fmt.Print("> ")
		if !scanner.Scan() {
			break
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if line == "/quit" || line == "/exit" {
			fmt.Println("Bye!")
			break
		}
		if strings.HasPrefix(line, "/llm ") {
			n, err := strconv.Atoi(strings.TrimSpace(line[5:]))
			if err != nil {
				fmt.Println("[Error] Usage: /llm <number>")
				continue
			}
			a.NextLLM(n)
			llms := a.ListLLMs()
			for _, l := range llms {
				if l.Current {
					fmt.Printf("Switched to [%d] %s\n", l.Index, l.Name)
				}
			}
			continue
		}
		if line == "/llms" {
			for _, l := range a.ListLLMs() {
				marker := "  "
				if l.Current {
					marker = "▶ "
				}
				fmt.Printf("%s[%d] %s\n", marker, l.Index, l.Name)
			}
			continue
		}
		if line == "/abort" {
			a.Abort()
			continue
		}

		out := a.PutTask(line, "user", nil)
		for result := range out {
			if result.Done != "" {
				if !verbose {
					fmt.Println(result.Done)
				}
				break
			}
			if result.Next != "" && verbose {
				fmt.Print(result.Next)
			}
		}
	}
	return scanner.Err()
}

// runTaskMode runs a file-based I/O task.
// Reads query from <dir>/query.txt, writes output to <dir>/output.txt.
// Mirrors agentmain.py --task mode.
func runTaskMode(taskDir string, llmNo int, verbose bool) error {
	absDir, err := filepath.Abs(taskDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return err
	}

	queryFile := filepath.Join(absDir, "query.txt")
	outputFile := filepath.Join(absDir, "output.txt")

	queryBytes, err := os.ReadFile(queryFile)
	if err != nil {
		return fmt.Errorf("cannot read query file %s: %w", queryFile, err)
	}
	query := strings.TrimSpace(string(queryBytes))
	if query == "" {
		return fmt.Errorf("query file is empty")
	}

	a := agent.NewGenericAgent()
	a.NextLLM(llmNo)
	go a.Run()

	// Give agent a moment to start
	time.Sleep(100 * time.Millisecond)

	outCh := a.PutTask(query, "task", nil)
	var fullResp strings.Builder
	for result := range outCh {
		if result.Next != "" && verbose {
			fmt.Print(result.Next)
		}
		if result.Done != "" {
			fullResp.WriteString(result.Done)
			break
		}
	}

	if err := os.WriteFile(outputFile, []byte(fullResp.String()), 0o644); err != nil {
		return fmt.Errorf("cannot write output: %w", err)
	}
	fmt.Printf("Output written to %s\n", outputFile)
	return nil
}
