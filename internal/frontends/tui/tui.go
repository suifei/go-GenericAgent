// Package tui implements a terminal UI frontend for GenericAgent using Bubble Tea.
// Mirrors genericagent/frontends/tuiapp_v2.py.
//
// Layout:
//
//	┌─────────────────────────────────┐
//	│ chat history (scrollable)       │
//	├─────────────────────────────────┤
//	│ status bar                      │
//	├─────────────────────────────────┤
//	│ input (multi-line TextArea)     │
//	└─────────────────────────────────┘
//
// Key bindings:
//
//	Enter        — send message
//	Ctrl+D       — quit
//	Ctrl+C       — interrupt agent
//	/help        — show help
//	/stop        — stop running task
//	/new         — new session
//	/llm N       — switch LLM
//	/status      — show status
//	/btw Q       — side question (non-interrupting)
package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/go-GenericAgent/go-GenericAgent/internal/agent"
	chatcommon "github.com/go-GenericAgent/go-GenericAgent/internal/frontends/chatcommon"
	"github.com/go-GenericAgent/go-GenericAgent/internal/llm"
)

// ─── Styles ──────────────────────────────────────────────────────────────────

var (
	titleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#A550E0")).
			Padding(0, 1)

	userMsgStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#5CCAF0")).
			Bold(true)

	aiBubbleStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#FFFFFF")).
			PaddingLeft(2)

	statusStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#888888")).
			Italic(true)

	dividerStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#333333"))

	errorStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#FF5555"))
)

// ─── Messages ─────────────────────────────────────────────────────────────────

type chunkMsg struct{ text string }
type doneMsg struct{ text string }
type errMsg struct{ err error }
type statusMsg struct{ text string }

// ─── Model ────────────────────────────────────────────────────────────────────

// Model is the Bubble Tea model for the TUI.
type Model struct {
	ag      *agent.GenericAgent
	chat    *chatcommon.AgentChat
	vp      viewport.Model
	ta      textarea.Model
	history []string // rendered lines
	status  string
	width   int
	height  int
	running bool
	taskCh  chan agent.TaskResult
	outChan chan tea.Msg
}

// New creates a new TUI Model with the given agent.
func New(ag *agent.GenericAgent) *Model {
	ta := textarea.New()
	ta.Placeholder = "> 输入消息，Enter 发送，Ctrl+D 退出"
	ta.Focus()
	ta.SetHeight(3)
	ta.CharLimit = 4000
	ta.ShowLineNumbers = false
	ta.KeyMap.InsertNewline.SetKeys("alt+enter", "ctrl+j")

	vp := viewport.New(80, 20)
	vp.SetContent("")

	return &Model{
		ag:      ag,
		chat:    chatcommon.NewAgentChat(ag, "TUI", "tui"),
		vp:      vp,
		ta:      ta,
		status:  "就绪 · Ctrl+D 退出 · /help 查看命令",
		outChan: make(chan tea.Msg, 256),
	}
}

// Init is the Bubble Tea init function.
func (m *Model) Init() tea.Cmd {
	return tea.Batch(textarea.Blink, m.listenChan())
}

func (m *Model) listenChan() tea.Cmd {
	return func() tea.Msg {
		msg := <-m.outChan
		return msg
	}
}

// Update handles events.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var (
		taCmd tea.Cmd
		vpCmd tea.Cmd
		cmds  []tea.Cmd
	)

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		inputH := 5
		statusH := 1
		vpH := m.height - inputH - statusH - 3
		if vpH < 3 {
			vpH = 3
		}
		m.vp.Width = m.width
		m.vp.Height = vpH
		m.ta.SetWidth(m.width)
		m.refreshViewport()

	case tea.KeyMsg:
		switch msg.Type {
		case tea.KeyCtrlD:
			return m, tea.Quit
		case tea.KeyCtrlC:
			if m.running {
				m.ag.Abort()
				m.status = "⛔ 已发送停止信号"
				m.appendLine(statusStyle.Render("⛔ 已中止"))
			}
		case tea.KeyEnter:
			text := strings.TrimSpace(m.ta.Value())
			if text == "" {
				break
			}
			m.ta.Reset()
			return m, m.handleInput(text)
		}

	case chunkMsg:
		if len(m.history) > 0 {
			m.history[len(m.history)-1] += msg.text
		} else {
			m.history = append(m.history, msg.text)
		}
		m.refreshViewport()
		cmds = append(cmds, m.listenChan())
		return m, tea.Batch(cmds...)

	case doneMsg:
		m.running = false
		m.status = "就绪 · Ctrl+D 退出 · /help 查看命令"
		if len(m.history) > 0 && m.history[len(m.history)-1] != "" {
			// Already streamed
		} else {
			m.appendLine(aiBubbleStyle.Render(msg.text))
		}
		m.refreshViewport()
		cmds = append(cmds, m.listenChan())
		return m, tea.Batch(cmds...)

	case errMsg:
		m.running = false
		m.appendLine(errorStyle.Render("❌ " + msg.err.Error()))
		m.status = "就绪"
		m.refreshViewport()
		cmds = append(cmds, m.listenChan())
		return m, tea.Batch(cmds...)

	case statusMsg:
		m.status = msg.text
		cmds = append(cmds, m.listenChan())
		return m, tea.Batch(cmds...)
	}

	m.ta, taCmd = m.ta.Update(msg)
	m.vp, vpCmd = m.vp.Update(msg)
	cmds = append(cmds, taCmd, vpCmd)
	return m, tea.Batch(cmds...)
}

// View renders the TUI.
func (m *Model) View() string {
	title := titleStyle.Render("🦅 go-GenericAgent")
	divider := dividerStyle.Render(strings.Repeat("─", m.width))
	status := statusStyle.Render(m.status)
	return fmt.Sprintf("%s\n%s\n%s\n%s\n%s\n%s",
		title, divider,
		m.vp.View(),
		divider,
		status,
		m.ta.View(),
	)
}

func (m *Model) appendLine(line string) {
	m.history = append(m.history, line)
	m.refreshViewport()
}

func (m *Model) refreshViewport() {
	m.vp.SetContent(strings.Join(m.history, "\n"))
	m.vp.GotoBottom()
}

func (m *Model) handleInput(text string) tea.Cmd {
	// Show user message
	m.appendLine(userMsgStyle.Render("You: ") + text)
	m.appendLine("") // placeholder for streaming

	// Handle /btw specially (non-blocking subquery)
	if strings.HasPrefix(text, "/btw") {
		return m.runBtw(text)
	}

	// Handle commands via chatcommon
	if reply, handled := m.chat.HandleCommandText("tui", text); handled {
		m.history[len(m.history)-1] = aiBubbleStyle.Render(reply)
		m.refreshViewport()
		return m.listenChan()
	}

	// Regular agent task
	m.running = true
	m.status = "⏳ 思考中..."

	outCh := m.ag.PutTask(text, "tui", nil)
	outChanRef := m.outChan
	go func() {
		for result := range outCh {
			if result.Next != "" {
				outChanRef <- chunkMsg{result.Next}
			}
			if result.Done != "" {
				outChanRef <- doneMsg{result.Done}
				return
			}
		}
	}()
	return m.listenChan()
}

func (m *Model) runBtw(text string) tea.Cmd {
	agRef := m.ag
	outChanRef := m.outChan
	go func() {
		reply := chatcommon.HandleBtw(agRef, text)
		outChanRef <- doneMsg{reply}
	}()
	return m.listenChan()
}

// ─── Entry point ─────────────────────────────────────────────────────────────

// Start starts the TUI app.
func Start(llmNo int) error {
	mk, _, _ := llm.ReloadMykeys()
	_ = mk

	ag := agent.NewGenericAgent()
	ag.NextLLM(llmNo)
	go ag.Run()

	m := New(ag)
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	_, err := p.Run()
	return err
}
