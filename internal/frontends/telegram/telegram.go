// Package telegram provides a Telegram bot frontend for GenericAgent.
// Mirrors genericagent/frontends/tgapp.py.
//
// Configuration (mykey.json):
//
//	"tg_token": "your-bot-token"
//	"tg_allowed_users": ["username1", "123456789"]   // optional whitelist
package telegram

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/go-GenericAgent/go-GenericAgent/internal/agent"
	chatcommon "github.com/go-GenericAgent/go-GenericAgent/internal/frontends/chatcommon"
	"github.com/go-GenericAgent/go-GenericAgent/internal/llm"
	tele "gopkg.in/telebot.v3"
)

// App is the Telegram bot frontend.
type App struct {
	bot     *tele.Bot
	ag      *agent.GenericAgent
	chat    *chatcommon.AgentChat
	allowed map[string]bool
}

// New creates a Telegram bot App.
// token is the bot token from @BotFather.
// allowed is a list of allowed usernames or user IDs (empty = public).
func New(token string, allowed []string) (*App, error) {
	ag := agent.NewGenericAgent()

	pref := tele.Settings{
		Token:  token,
		Poller: &tele.LongPoller{Timeout: 10 * time.Second},
	}
	bot, err := tele.NewBot(pref)
	if err != nil {
		return nil, fmt.Errorf("telegram bot init: %w", err)
	}
	allowedSet := make(map[string]bool)
	for _, u := range allowed {
		allowedSet[strings.TrimSpace(strings.TrimPrefix(u, "@"))] = true
	}
	a := &App{
		bot:     bot,
		ag:      ag,
		chat:    chatcommon.NewAgentChat(ag, "TG", "telegram"),
		allowed: allowedSet,
	}
	return a, nil
}

// Start starts the bot and the agent loop.
func (a *App) Start() {
	go a.ag.Run()
	a.register()
	fmt.Println("[TG] Bot started.")
	a.bot.Start()
}

func (a *App) allowed_(user *tele.User) bool {
	if len(a.allowed) == 0 || a.allowed["*"] {
		return true
	}
	if a.allowed[user.Username] {
		return true
	}
	if a.allowed[fmt.Sprint(user.ID)] {
		return true
	}
	return false
}

func (a *App) register() {
	a.bot.Handle("/start", func(c tele.Context) error {
		return c.Send("👋 GenericAgent (go-GenericAgent) 已准备好。直接发消息即可。\n\n" + chatcommon.HelpText)
	})
	a.bot.Handle("/help", func(c tele.Context) error {
		return c.Send(chatcommon.HelpText)
	})
	a.bot.Handle(tele.OnText, a.handleMessage)
	a.bot.Handle(tele.OnPhoto, a.handleMessage)
	a.bot.Handle(tele.OnDocument, a.handleMessage)
}

func (a *App) handleMessage(c tele.Context) error {
	user := c.Sender()
	if !a.allowed_(user) {
		return c.Send("⛔ 您没有使用权限")
	}
	chatID := fmt.Sprint(c.Chat().ID)
	text := strings.TrimSpace(c.Text())
	if text == "" {
		text = c.Message().Caption
	}
	if text == "" {
		return nil
	}

	// Handle slash commands
	if strings.HasPrefix(text, "/") {
		if reply, ok := a.chat.HandleCommandText(chatID, text); ok {
			return c.Send(reply)
		}
	}

	// Send thinking indicator
	sent, err := a.bot.Send(c.Recipient(), "思考中...")
	if err != nil {
		return err
	}

	// Run agent and collect response
	var finalResp string
	outCh := a.ag.PutTask(fmt.Sprintf("%s\n\n%s", chatcommon.FileHint, text), "telegram", nil)
	lastEdit := time.Now()
	var acc strings.Builder
	for result := range outCh {
		if result.Next != "" {
			acc.WriteString(result.Next)
			// Edit message every 2s for streaming effect
			if time.Since(lastEdit) > 2*time.Second {
				preview := acc.String()
				if len(preview) > 800 {
					preview = preview[len(preview)-800:]
				}
				a.bot.Edit(sent, "⏳ "+preview+"...")
				lastEdit = time.Now()
			}
		}
		if result.Done != "" {
			finalResp = chatcommon.BuildDoneText(result.Done)
			break
		}
	}
	if finalResp == "" {
		finalResp = chatcommon.BuildDoneText(acc.String())
	}

	// Split long response across multiple messages
	parts := chatcommon.SplitText(finalResp, 4000)
	for i, part := range parts {
		if i == 0 {
			a.bot.Edit(sent, part)
		} else {
			a.bot.Send(c.Recipient(), part)
		}
	}
	return nil
}

// StartFromMykeys starts the bot using configuration from mykey.json.
func StartFromMykeys(llmNo int) error {
	llm.ReloadMykeys()
	mk, _, _ := llm.ReloadMykeys()
	token := llm.GetStr(mk, "tg_token", "")
	if token == "" {
		return fmt.Errorf("tg_token not set in mykey.json")
	}
	var allowed []string
	rawAllowed := os.Getenv("TG_ALLOWED_USERS") // fallback to env var
	if rawAllowed != "" {
		for _, u := range strings.Split(rawAllowed, ",") {
			if u = strings.TrimSpace(u); u != "" {
				allowed = append(allowed, u)
			}
		}
	}
	app, err := New(token, allowed)
	if err != nil {
		return err
	}
	app.ag.NextLLM(llmNo)
	app.Start()
	return nil
}
