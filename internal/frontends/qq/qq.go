// Package qq provides a QQ Bot frontend for GenericAgent.
// Mirrors genericagent/frontends/qqapp.py.
//
// Uses QQ Open Platform (官方机器人) via tencent-connect/botgo SDK.
//
// Configuration (mykey.json):
//
//	"qq_app_id":     "your_app_id"
//	"qq_app_secret": "your_app_secret"
//	"qq_allowed_users": ["user_openid_1"]   // optional whitelist
package qq

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/go-GenericAgent/go-GenericAgent/internal/agent"
	chatcommon "github.com/go-GenericAgent/go-GenericAgent/internal/frontends/chatcommon"
	"github.com/go-GenericAgent/go-GenericAgent/internal/llm"
	botgo "github.com/tencent-connect/botgo"
	"github.com/tencent-connect/botgo/dto"
	"github.com/tencent-connect/botgo/openapi"
	bottoken "github.com/tencent-connect/botgo/token"
)

const splitLimit = 1500

// App is the QQ bot frontend.
type App struct {
	appID    string
	appSec   string
	allowed  map[string]bool
	ag       *agent.GenericAgent
	chat     *chatcommon.AgentChat
	api      openapi.OpenAPI
	seenMu   sync.Mutex
	seenIDs  map[string]bool
	msgSeq   int
	msgSeqMu sync.Mutex
}

// New creates a QQ App.
func New(appID, appSecret string, allowed []string, llmNo int) *App {
	ag := agent.NewGenericAgent()
	ag.NextLLM(llmNo)
	allowedSet := make(map[string]bool)
	for _, u := range allowed {
		if t := strings.TrimSpace(u); t != "" {
			allowedSet[t] = true
		}
	}
	return &App{
		appID:   appID,
		appSec:  appSecret,
		allowed: allowedSet,
		ag:      ag,
		chat:    chatcommon.NewAgentChat(ag, "QQ", "qq"),
		seenIDs: make(map[string]bool),
	}
}

func (a *App) isAllowed(userID string) bool {
	if len(a.allowed) == 0 || a.allowed["*"] {
		return true
	}
	return a.allowed[userID]
}

func (a *App) nextSeq() int {
	a.msgSeqMu.Lock()
	defer a.msgSeqMu.Unlock()
	a.msgSeq++
	return a.msgSeq
}

func (a *App) dedup(msgID string) bool {
	a.seenMu.Lock()
	defer a.seenMu.Unlock()
	if a.seenIDs[msgID] {
		return false
	}
	a.seenIDs[msgID] = true
	// Simple bounded eviction
	if len(a.seenIDs) > 1000 {
		for k := range a.seenIDs {
			delete(a.seenIDs, k)
			break
		}
	}
	return true
}

// sendC2C sends a C2C (private) message.
func (a *App) sendC2C(ctx context.Context, openID, content, msgID string) {
	if a.api == nil {
		return
	}
	for _, part := range chatcommon.SplitText(content, splitLimit) {
		msg := &dto.MessageToCreate{
			Content: part,
			MsgType: dto.TextMsg,
			MsgID:   msgID,
			MsgSeq:  uint32(a.nextSeq()),
		}
		_, _ = a.api.PostC2CMessage(ctx, openID, msg)
	}
}

// sendGroup sends a group AT message.
func (a *App) sendGroup(ctx context.Context, groupID, content, msgID string) {
	if a.api == nil {
		return
	}
	for _, part := range chatcommon.SplitText(content, splitLimit) {
		msg := &dto.MessageToCreate{
			Content: part,
			MsgType: dto.TextMsg,
			MsgID:   msgID,
			MsgSeq:  uint32(a.nextSeq()),
		}
		_, _ = a.api.PostGroupMessage(ctx, groupID, msg)
	}
}

// handleC2CMessage handles a C2C message event.
func (a *App) handleC2CMessage(_ *dto.WSPayload, raw []byte) error {
	var m dto.WSC2CMessageData
	if err := json.Unmarshal(raw, &m); err != nil {
		return err
	}
	if !a.dedup(m.ID) {
		return nil
	}
	text := strings.TrimSpace(m.Content)
	if text == "" {
		return nil
	}
	userID := ""
	if m.Author != nil {
		userID = m.Author.UnionOpenID
		if userID == "" {
			userID = m.Author.ID
		}
	}
	if !a.isAllowed(userID) {
		a.sendC2C(context.Background(), userID, "⛔ 您没有使用权限", m.ID)
		return nil
	}
	go a.processText(context.Background(), userID, text, m.ID, false)
	return nil
}

// handleGroupMessage handles a group AT message event.
func (a *App) handleGroupMessage(_ *dto.WSPayload, raw []byte) error {
	var m dto.WSGroupATMessageData
	if err := json.Unmarshal(raw, &m); err != nil {
		return err
	}
	if !a.dedup(m.ID) {
		return nil
	}
	text := strings.TrimSpace(m.Content)
	if text == "" {
		return nil
	}
	userID := ""
	if m.Author != nil {
		userID = m.Author.UnionOpenID
		if userID == "" {
			userID = m.Author.ID
		}
	}
	groupID := m.GroupID
	if !a.isAllowed(userID) {
		a.sendGroup(context.Background(), groupID, "⛔ 您没有使用权限", m.ID)
		return nil
	}
	chatID := "group:" + groupID
	go func() {
		if reply, handled := a.chat.HandleCommandText(chatID, text); handled {
			a.sendGroup(context.Background(), groupID, reply, m.ID)
			return
		}
		a.sendGroup(context.Background(), groupID, "⏳ 思考中...", m.ID)
		outCh := a.ag.PutTask(text, "qq", nil)
		for result := range outCh {
			if result.Done != "" {
				a.sendGroup(context.Background(), groupID,
					chatcommon.BuildDoneText(result.Done), m.ID)
				return
			}
		}
	}()
	return nil
}

func (a *App) processText(ctx context.Context, userID, text, msgID string, isGroup bool) {
	// /btw
	if strings.HasPrefix(text, "/btw") {
		go func() {
			reply := chatcommon.HandleBtw(a.ag, text)
			a.sendC2C(context.Background(), userID, reply, msgID)
		}()
		return
	}

	if reply, handled := a.chat.HandleCommandText(userID, text); handled {
		a.sendC2C(ctx, userID, reply, msgID)
		return
	}

	a.sendC2C(ctx, userID, "⏳ 思考中...", msgID)
	outCh := a.ag.PutTask(text, "qq", nil)
	for result := range outCh {
		if result.Done != "" {
			a.sendC2C(context.Background(), userID,
				chatcommon.BuildDoneText(result.Done), msgID)
			return
		}
	}
}

// Start connects the QQ bot and blocks.
func (a *App) Start() error {
	go a.ag.Run()
	fmt.Println("[QQ] Starting bot...")

	creds := &bottoken.QQBotCredentials{
		AppID:     a.appID,
		AppSecret: a.appSec,
	}
	tokenSource := bottoken.NewQQBotTokenSource(creds)
	if err := bottoken.StartRefreshAccessToken(context.Background(), tokenSource); err != nil {
		return fmt.Errorf("start token refresh: %w", err)
	}

	_ = botgo.SelectOpenAPIVersion(openapi.APIv1)
	a.api = botgo.NewOpenAPI(a.appID, tokenSource)

	intent := dto.EventToIntent(
		dto.EventC2CMessageCreate,
		dto.EventGroupAtMessageCreate,
	)

	botgo.RegisterDispatchEventHandler(dto.EventC2CMessageCreate, a.handleC2CMessage)
	botgo.RegisterDispatchEventHandler(dto.EventGroupAtMessageCreate, a.handleGroupMessage)

	mgr := botgo.NewSessionManager()
	ws, err := a.api.WS(context.Background(), nil, "")
	if err != nil {
		return fmt.Errorf("get ws endpoint: %w", err)
	}

	return mgr.Start(ws, tokenSource, &intent)
}

// StartFromMykeys starts the bot from mykey.json.
func StartFromMykeys(llmNo int) error {
	mk, _, _ := llm.ReloadMykeys()
	appID := llm.GetStr(mk, "qq_app_id", "")
	appSec := llm.GetStr(mk, "qq_app_secret", "")
	if appID == "" || appSec == "" {
		return fmt.Errorf("qq_app_id and qq_app_secret must be set in mykey.json")
	}
	var allowed []string
	if v, ok := mk["qq_allowed_users"]; ok {
		if arr, ok := v.([]any); ok {
			for _, u := range arr {
				allowed = append(allowed, fmt.Sprint(u))
			}
		}
	}
	return New(appID, appSec, allowed, llmNo).Start()
}

func init() { _ = os.Stderr }
