// Package dingtalk provides a DingTalk bot frontend for GenericAgent.
// Mirrors genericagent/frontends/dingtalkapp.py.
//
// Configuration (mykey.json):
//
//	"dingtalk_client_id": "dingxxx"
//	"dingtalk_client_secret": "xxx"
//	"dingtalk_allowed_users": ["staff_id_1"]   // optional whitelist
package dingtalk

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-GenericAgent/go-GenericAgent/internal/agent"
	chatcommon "github.com/go-GenericAgent/go-GenericAgent/internal/frontends/chatcommon"
	"github.com/go-GenericAgent/go-GenericAgent/internal/llm"
	dtchatbot "github.com/open-dingtalk/dingtalk-stream-sdk-go/chatbot"
	dtclient "github.com/open-dingtalk/dingtalk-stream-sdk-go/client"
)

const splitLimit = 1800

// App is the DingTalk bot frontend.
type App struct {
	clientID     string
	clientSecret string
	allowed      map[string]bool
	ag           *agent.GenericAgent
	chat         *chatcommon.AgentChat
	accessToken  string
	tokenExpiry  time.Time
}

// New creates a DingTalk App.
func New(clientID, clientSecret string, allowed []string, llmNo int) *App {
	ag := agent.NewGenericAgent()
	ag.NextLLM(llmNo)
	allowedSet := make(map[string]bool)
	for _, u := range allowed {
		if t := strings.TrimSpace(u); t != "" {
			allowedSet[t] = true
		}
	}
	return &App{
		clientID:     clientID,
		clientSecret: clientSecret,
		allowed:      allowedSet,
		ag:           ag,
		chat:         chatcommon.NewAgentChat(ag, "DingTalk", "dingtalk"),
	}
}

func (a *App) isAllowed(senderID string) bool {
	if len(a.allowed) == 0 || a.allowed["*"] {
		return true
	}
	return a.allowed[senderID]
}

// getAccessToken fetches (or returns cached) DingTalk access token.
func (a *App) getAccessToken(ctx context.Context) (string, error) {
	if a.accessToken != "" && time.Now().Before(a.tokenExpiry) {
		return a.accessToken, nil
	}
	body, _ := json.Marshal(map[string]string{"appKey": a.clientID, "appSecret": a.clientSecret})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://api.dingtalk.com/v1.0/oauth2/accessToken", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var data map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return "", err
	}
	token, _ := data["accessToken"].(string)
	expireIn, _ := data["expireIn"].(float64)
	if expireIn == 0 {
		expireIn = 7200
	}
	a.accessToken = token
	a.tokenExpiry = time.Now().Add(time.Duration(expireIn-60) * time.Second)
	return token, nil
}

// sendText sends a message to the chat.
func (a *App) sendText(ctx context.Context, chatID, content string) {
	token, err := a.getAccessToken(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[DingTalk] token error: %v\n", err)
		return
	}
	for _, part := range chatcommon.SplitText(content, splitLimit) {
		var url string
		var payload map[string]any
		if strings.HasPrefix(chatID, "group:") {
			url = "https://api.dingtalk.com/v1.0/robot/groupMessages/send"
			payload = map[string]any{
				"robotCode":          a.clientID,
				"openConversationId": chatID[6:],
				"msgKey":             "sampleMarkdown",
				"msgParam":           mustJSON(map[string]string{"text": part, "title": "Agent Reply"}),
			}
		} else {
			url = "https://api.dingtalk.com/v1.0/robot/oToMessages/batchSend"
			payload = map[string]any{
				"robotCode": a.clientID,
				"userIds":   []string{chatID},
				"msgKey":    "sampleMarkdown",
				"msgParam":  mustJSON(map[string]string{"text": part, "title": "Agent Reply"}),
			}
		}
		body, _ := json.Marshal(payload)
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-acs-dingtalk-access-token", token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[DingTalk] send error: %v\n", err)
			continue
		}
		resp.Body.Close()
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func (a *App) replyWebhook(ctx context.Context, webhook, text string) {
	if webhook == "" {
		return
	}
	replier := dtchatbot.NewChatbotReplier()
	_ = replier.SimpleReplyMarkdown(ctx, webhook, []byte("Agent"), []byte(text))
}

func (a *App) handleMessage(ctx context.Context, data *dtchatbot.BotCallbackDataModel) ([]byte, error) {
	text := strings.TrimSpace(data.Text.Content)
	webhook := data.SessionWebhook

	if text == "" {
		return nil, nil
	}

	senderID := data.SenderStaffId
	if senderID == "" {
		senderID = data.SenderId
	}
	if !a.isAllowed(senderID) {
		fmt.Printf("[DingTalk] unauthorized: %s\n", senderID)
		a.replyWebhook(ctx, webhook, "⛔ 您没有使用权限")
		return nil, nil
	}

	chatID := senderID
	if data.ConversationType == "2" && data.ConversationId != "" {
		chatID = "group:" + data.ConversationId
	}

	// /btw non-blocking
	if strings.HasPrefix(text, "/btw") {
		a.replyWebhook(ctx, webhook, "🔄 processing...")
		go func() {
			reply := chatcommon.HandleBtw(a.ag, text)
			a.sendText(context.Background(), chatID, reply)
		}()
		return nil, nil
	}

	// Slash commands
	if reply, handled := a.chat.HandleCommandText(chatID, text); handled {
		a.replyWebhook(ctx, webhook, reply)
		return nil, nil
	}

	// Regular agent task (async) — ACK immediately, send result when done
	a.replyWebhook(ctx, webhook, "⏳ 处理中...")
	go func() {
		outCh := a.ag.PutTask(text, "dingtalk", nil)
		for result := range outCh {
			if result.Done != "" {
				a.sendText(context.Background(), chatID, chatcommon.BuildDoneText(result.Done))
				return
			}
		}
	}()

	return nil, nil
}

// Start connects the DingTalk stream client and blocks.
func (a *App) Start() error {
	go a.ag.Run()
	fmt.Println("[DingTalk] Starting bot...")

	cli := dtclient.NewStreamClient(
		dtclient.WithAppCredential(dtclient.NewAppCredentialConfig(a.clientID, a.clientSecret)),
		dtclient.WithAutoReconnect(true),
	)
	cli.RegisterChatBotCallbackRouter(a.handleMessage)

	delay, maxDelay := 5*time.Second, 5*time.Minute
	for {
		startedAt := time.Now()
		err := cli.Start(context.Background())
		if time.Since(startedAt) >= 60*time.Second {
			delay = 5 * time.Second
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "[DingTalk] stream error: %v\n", err)
		}
		fmt.Printf("[DingTalk] reconnect in %v...\n", delay)
		time.Sleep(delay)
		delay *= 2
		if delay > maxDelay {
			delay = maxDelay
		}
	}
}

// StartFromMykeys starts the bot from mykey.json.
func StartFromMykeys(llmNo int) error {
	mk, _, _ := llm.ReloadMykeys()
	clientID := llm.GetStr(mk, "dingtalk_client_id", "")
	clientSecret := llm.GetStr(mk, "dingtalk_client_secret", "")
	if clientID == "" || clientSecret == "" {
		return fmt.Errorf("dingtalk_client_id and dingtalk_client_secret must be set in mykey.json")
	}
	var allowed []string
	if v, ok := mk["dingtalk_allowed_users"]; ok {
		if arr, ok := v.([]any); ok {
			for _, u := range arr {
				allowed = append(allowed, fmt.Sprint(u))
			}
		}
	}
	return New(clientID, clientSecret, allowed, llmNo).Start()
}
