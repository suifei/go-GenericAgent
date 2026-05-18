// Package discord provides a Discord bot frontend for GenericAgent.
// Mirrors genericagent/frontends/dcapp.py.
//
// Configuration (mykey.json):
//
//	"discord_bot_token": "Bot xxxxx"
//	"discord_allowed_users": ["user_id_1"]   // optional whitelist
//
// ⚠️  Enable "Message Content Intent" in Discord Developer Portal:
//
//	Bot → Privileged Gateway Intents → MESSAGE CONTENT INTENT
package discord

import (
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	dg "github.com/bwmarrin/discordgo"
	"github.com/go-GenericAgent/go-GenericAgent/internal/agent"
	chatcommon "github.com/go-GenericAgent/go-GenericAgent/internal/frontends/chatcommon"
	"github.com/go-GenericAgent/go-GenericAgent/internal/llm"
)

const (
	splitLimit    = 1900 // Discord message char limit
	agentCacheCap = 200  // max per-channel agent cache entries
)

// App is the Discord bot frontend.
type App struct {
	session  *dg.Session
	allowed  map[string]bool
	agents   map[string]*agent.GenericAgent // chat_id → agent
	agentsMu sync.Mutex
	llmNo    int
}

// New creates a Discord App.
func New(token string, allowed []string, llmNo int) (*App, error) {
	s, err := dg.New("Bot " + strings.TrimPrefix(token, "Bot "))
	if err != nil {
		return nil, fmt.Errorf("discord session: %w", err)
	}
	s.Identify.Intents = dg.IntentsGuildMessages | dg.IntentsDirectMessages | dg.IntentsMessageContent

	allowedSet := make(map[string]bool)
	for _, u := range allowed {
		if t := strings.TrimSpace(u); t != "" {
			allowedSet[t] = true
		}
	}

	return &App{session: s, allowed: allowedSet, agents: make(map[string]*agent.GenericAgent), llmNo: llmNo}, nil
}

func (a *App) isAllowed(userID string) bool {
	if len(a.allowed) == 0 || a.allowed["*"] {
		return true
	}
	return a.allowed[userID]
}

// chatID returns a canonical chat_id string.
func chatID(m *dg.MessageCreate) string {
	if m.GuildID == "" {
		return "dm:" + m.Author.ID
	}
	return "ch:" + m.ChannelID
}

// getAgent returns (or creates) the per-channel GenericAgent.
func (a *App) getAgent(id string) *agent.GenericAgent {
	a.agentsMu.Lock()
	defer a.agentsMu.Unlock()
	if ag, ok := a.agents[id]; ok {
		return ag
	}
	// Evict oldest if over cap
	if len(a.agents) >= agentCacheCap {
		for k := range a.agents {
			delete(a.agents, k)
			break
		}
	}
	ag := agent.NewGenericAgent()
	ag.NextLLM(a.llmNo)
	go ag.Run()
	a.agents[id] = ag
	return ag
}

// Start connects the bot and blocks until a SIGINT/SIGTERM is received.
func (a *App) Start() error {
	a.session.AddHandler(func(s *dg.Session, m *dg.MessageCreate) {
		if m.Author == nil || m.Author.Bot {
			return
		}
		a.handleMessage(s, m)
	})

	if err := a.session.Open(); err != nil {
		return fmt.Errorf("discord open: %w", err)
	}
	defer a.session.Close()

	fmt.Printf("[Discord] bot ready: %s\n", a.session.State.User.Username)

	sc := make(chan os.Signal, 1)
	signal.Notify(sc, syscall.SIGINT, syscall.SIGTERM)
	<-sc
	return nil
}

func (a *App) handleMessage(s *dg.Session, m *dg.MessageCreate) {
	if !a.isAllowed(m.Author.ID) {
		return
	}

	text := strings.TrimSpace(m.Content)
	if text == "" {
		return
	}

	id := chatID(m)
	ag := a.getAgent(id)
	chat := chatcommon.NewAgentChat(ag, "Discord", "discord")

	// Handle /btw separately
	if strings.HasPrefix(text, "/btw") {
		go func() {
			reply := chatcommon.HandleBtw(ag, text)
			sendSplit(s, m.ChannelID, reply, splitLimit)
		}()
		return
	}

	// Other slash commands
	if reply, handled := chat.HandleCommandText(id, text); handled {
		sendSplit(s, m.ChannelID, reply, splitLimit)
		return
	}

	// Send typing indicator
	_ = s.ChannelTyping(m.ChannelID)

	// Show "thinking" placeholder
	placeholder, _ := s.ChannelMessageSend(m.ChannelID, "⏳ 思考中...")

	var acc strings.Builder
	lastEdit := time.Now()
	outCh := ag.PutTask(text, "discord", nil)

	for result := range outCh {
		if result.Next != "" {
			acc.WriteString(result.Next)
			if placeholder != nil && time.Since(lastEdit) > 2*time.Second {
				preview := acc.String()
				if len(preview) > 600 {
					preview = "..." + preview[len(preview)-600:]
				}
				_, _ = s.ChannelMessageEdit(m.ChannelID, placeholder.ID, "⏳ "+preview)
				lastEdit = time.Now()
			}
		}
		if result.Done != "" {
			finalText := chatcommon.BuildDoneText(result.Done)
			if placeholder != nil {
				_ = s.ChannelMessageDelete(m.ChannelID, placeholder.ID)
			}
			sendSplit(s, m.ChannelID, finalText, splitLimit)
			return
		}
	}
}

// sendSplit sends a long message split into chunks.
func sendSplit(s *dg.Session, channelID, text string, limit int) {
	for _, part := range chatcommon.SplitText(text, limit) {
		_, _ = s.ChannelMessageSend(channelID, part)
	}
}

// StartFromMykeys starts the bot from mykey.json.
func StartFromMykeys(llmNo int) error {
	mk, _, _ := llm.ReloadMykeys()
	token := llm.GetStr(mk, "discord_bot_token", "")
	if token == "" {
		return fmt.Errorf("discord_bot_token not set in mykey.json")
	}
	var allowed []string
	if v, ok := mk["discord_allowed_users"]; ok {
		if arr, ok := v.([]any); ok {
			for _, u := range arr {
				allowed = append(allowed, fmt.Sprint(u))
			}
		}
	}
	app, err := New(token, allowed, llmNo)
	if err != nil {
		return err
	}
	return app.Start()
}
