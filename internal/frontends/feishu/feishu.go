// Package feishu provides a Feishu (Lark) bot frontend for GenericAgent.
// Mirrors genericagent/frontends/fsapp.py.
//
// Configuration (mykey.json):
//
//	"fs_app_id": "cli_xxx"
//	"fs_app_secret": "xxx"
//	"fs_allowed_users": ["user_id_1"]   // optional whitelist
package feishu

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	lark "github.com/larksuite/oapi-sdk-go/v3"
	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	larkws "github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	larkwsclient "github.com/larksuite/oapi-sdk-go/v3/ws"
	"github.com/go-GenericAgent/go-GenericAgent/internal/agent"
	chatcommon "github.com/go-GenericAgent/go-GenericAgent/internal/frontends/chatcommon"
	"github.com/go-GenericAgent/go-GenericAgent/internal/llm"
)

// App is the Feishu bot frontend.
type App struct {
	client  *lark.Client
	ag      *agent.GenericAgent
	chat    *chatcommon.AgentChat
	allowed map[string]bool
	appID   string
	secret  string
}

// New creates a Feishu bot App.
func New(appID, appSecret string, allowed []string) *App {
	ag := agent.NewGenericAgent()
	allowedSet := make(map[string]bool)
	for _, u := range allowed {
		u = strings.TrimSpace(u)
		if u != "" {
			allowedSet[u] = true
		}
	}
	client := lark.NewClient(appID, appSecret, lark.WithLogLevel(larkcore.LogLevelInfo))
	return &App{
		client:  client,
		ag:      ag,
		chat:    chatcommon.NewAgentChat(ag, "Feishu", "feishu"),
		allowed: allowedSet,
		appID:   appID,
		secret:  appSecret,
	}
}

func (a *App) isAllowed(senderID string) bool {
	if len(a.allowed) == 0 || a.allowed["*"] {
		return true
	}
	return a.allowed[senderID]
}

// Start starts the bot and the agent runner.
func (a *App) Start() error {
	go a.ag.Run()
	fmt.Println("[Feishu] Starting bot...")

	dispatcher := larkws.NewEventDispatcher(
		"", // encrypt key (set if using encryption)
		"", // verification token
	).OnP2MessageReceiveV1(func(ctx context.Context, event *larkim.P2MessageReceiveV1) error {
		return a.handleMessage(ctx, event)
	})

	wsClient := larkwsclient.NewClient(a.appID, a.secret,
		larkwsclient.WithEventHandler(dispatcher),
		larkwsclient.WithLogLevel(larkcore.LogLevelInfo),
	)
	return wsClient.Start(context.Background())
}

func (a *App) handleMessage(ctx context.Context, event *larkim.P2MessageReceiveV1) error {
	if event.Event == nil || event.Event.Message == nil {
		return nil
	}
	msg := event.Event.Message
	sender := event.Event.Sender

	// Check sender ID
	senderID := ""
	if sender != nil && sender.SenderId != nil {
		senderID = *sender.SenderId.OpenId
	}
	if !a.isAllowed(senderID) {
		a.sendText(ctx, senderID, "open_id", "⛔ 您没有使用权限")
		return nil
	}

	// Extract text content
	text := extractText(msg)
	if text == "" {
		return nil
	}

	chatID := senderID
	receiveIDType := "open_id"
	// Use chat_id for group chats
	if msg.ChatId != nil && *msg.ChatId != "" {
		chatID = *msg.ChatId
		receiveIDType = "chat_id"
	}

	// Send thinking indicator and get message ID for updates
	msgID := a.sendCard(ctx, chatID, receiveIDType, "⏳ 思考中...")

	// Run agent
	var acc strings.Builder
	outCh := a.ag.PutTask(fmt.Sprintf("%s\n\n%s", chatcommon.FileHint, text), "feishu", nil)
	lastUpdate := time.Now()
	for result := range outCh {
		if result.Next != "" {
			acc.WriteString(result.Next)
			if time.Since(lastUpdate) > 2*time.Second && msgID != "" {
				preview := acc.String()
				if len(preview) > 600 {
					preview = "..." + preview[len(preview)-600:]
				}
				a.patchCard(ctx, msgID, "⏳ "+preview)
				lastUpdate = time.Now()
			}
		}
		if result.Done != "" {
			finalText := chatcommon.BuildDoneText(result.Done)
			if msgID != "" {
				a.patchCard(ctx, msgID, finalText)
			} else {
				a.sendCard(ctx, chatID, receiveIDType, finalText)
			}
			return nil
		}
	}
	return nil
}

func extractText(msg *larkim.EventMessage) string {
	if msg == nil || msg.Content == nil {
		return ""
	}
	var content map[string]any
	if err := json.Unmarshal([]byte(*msg.Content), &content); err != nil {
		return ""
	}
	if text, ok := content["text"].(string); ok {
		return strings.TrimSpace(text)
	}
	return ""
}

func (a *App) sendText(ctx context.Context, receiveID, receiveIDType, text string) string {
	body, _ := json.Marshal(map[string]string{"text": text})
	req := larkim.NewCreateMessageReqBuilder().
		ReceiveIdType(receiveIDType).
		Body(larkim.NewCreateMessageReqBodyBuilder().
			ReceiveId(receiveID).
			MsgType("text").
			Content(string(body)).
			Build()).
		Build()
	resp, err := a.client.Im.V1.Message.Create(ctx, req)
	if err != nil || !resp.Success() {
		fmt.Fprintf(os.Stderr, "[Feishu] send failed: %v\n", err)
		return ""
	}
	if resp.Data != nil && resp.Data.MessageId != nil {
		return *resp.Data.MessageId
	}
	return ""
}

func (a *App) sendCard(ctx context.Context, receiveID, receiveIDType, text string) string {
	cardJSON := buildCard(text)
	req := larkim.NewCreateMessageReqBuilder().
		ReceiveIdType(receiveIDType).
		Body(larkim.NewCreateMessageReqBodyBuilder().
			ReceiveId(receiveID).
			MsgType("interactive").
			Content(cardJSON).
			Build()).
		Build()
	resp, err := a.client.Im.V1.Message.Create(ctx, req)
	if err != nil || !resp.Success() {
		fmt.Fprintf(os.Stderr, "[Feishu] send card failed: %v\n", err)
		return ""
	}
	if resp.Data != nil && resp.Data.MessageId != nil {
		return *resp.Data.MessageId
	}
	return ""
}

func (a *App) patchCard(ctx context.Context, messageID, text string) bool {
	cardJSON := buildCard(text)
	req := larkim.NewPatchMessageReqBuilder().
		MessageId(messageID).
		Body(larkim.NewPatchMessageReqBodyBuilder().
			Content(cardJSON).
			Build()).
		Build()
	resp, err := a.client.Im.V1.Message.Patch(ctx, req)
	if err != nil || !resp.Success() {
		return false
	}
	return true
}

func buildCard(text string) string {
	card := map[string]any{
		"schema": "2.0",
		"config": map[string]any{"streaming_mode": false, "width_mode": "fill"},
		"body": map[string]any{
			"elements": []any{
				map[string]any{"tag": "markdown", "content": text},
			},
		},
	}
	data, _ := json.Marshal(card)
	return string(data)
}

// StartFromMykeys starts the bot from mykey.json configuration.
func StartFromMykeys(llmNo int) error {
	mk, _, _ := llm.ReloadMykeys()
	appID := llm.GetStr(mk, "fs_app_id", "")
	appSecret := llm.GetStr(mk, "fs_app_secret", "")
	if appID == "" || appSecret == "" {
		return fmt.Errorf("fs_app_id and fs_app_secret must be set in mykey.json")
	}
	app := New(appID, appSecret, nil)
	app.ag.NextLLM(llmNo)
	return app.Start()
}

// Ensure imports used
var _ = lark.Client{}
