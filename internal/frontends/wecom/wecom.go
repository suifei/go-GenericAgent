// Package wecom provides a WeCom (企业微信) bot frontend for GenericAgent.
// Mirrors genericagent/frontends/wecomapp.py.
//
// Uses WeCom Enterprise Chatbot HTTP callback mode (standard webhook).
//
// Configuration (mykey.json):
//
//	"wecom_bot_id":       "botxxx"
//	"wecom_secret":       "xxx"
//	"wecom_token":        "webhook verification token"
//	"wecom_allowed_users": ["user_id_1"]   // optional whitelist
//	"wecom_port":         19531            // default listen port
package wecom

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-GenericAgent/go-GenericAgent/internal/agent"
	chatcommon "github.com/go-GenericAgent/go-GenericAgent/internal/frontends/chatcommon"
	"github.com/go-GenericAgent/go-GenericAgent/internal/llm"
)

const defaultPort = 19531
const splitLimit = 1200

// App is the WeCom bot frontend.
type App struct {
	botID   string
	secret  string
	allowed map[string]bool
	ag      *agent.GenericAgent
	chat    *chatcommon.AgentChat
	port    int
}

// New creates a WeCom App.
func New(botID, secret string, allowed []string, port, llmNo int) *App {
	if port == 0 {
		port = defaultPort
	}
	ag := agent.NewGenericAgent()
	ag.NextLLM(llmNo)
	allowedSet := make(map[string]bool)
	for _, u := range allowed {
		if t := strings.TrimSpace(u); t != "" {
			allowedSet[t] = true
		}
	}
	return &App{
		botID:   botID,
		secret:  secret,
		allowed: allowedSet,
		ag:      ag,
		chat:    chatcommon.NewAgentChat(ag, "WeCom", "wecom"),
		port:    port,
	}
}

func (a *App) isAllowed(userID string) bool {
	if len(a.allowed) == 0 || a.allowed["*"] {
		return true
	}
	return a.allowed[userID]
}

// sendText sends a text message via WeCom outgoing webhook.
func (a *App) sendText(chatID, content string) {
	for _, part := range chatcommon.SplitText(content, splitLimit) {
		a.postToWeCom(chatID, map[string]any{
			"msgtype": "markdown",
			"markdown": map[string]string{
				"content": part,
			},
		})
	}
}

func (a *App) postToWeCom(chatID string, payload map[string]any) {
	if a.botID == "" || a.secret == "" {
		return
	}
	// Get access token
	token, err := a.getAccessToken()
	if err != nil {
		fmt.Fprintf(os.Stderr, "[WeCom] token error: %v\n", err)
		return
	}
	payload["touser"] = chatID
	payload["agentid"] = a.botID
	body, _ := json.Marshal(payload)
	url := fmt.Sprintf("https://qyapi.weixin.qq.com/cgi-bin/message/send?access_token=%s", token)
	resp, err := http.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		fmt.Fprintf(os.Stderr, "[WeCom] send error: %v\n", err)
		return
	}
	resp.Body.Close()
}

var (
	wecomToken       string
	wecomTokenExpiry time.Time
)

func (a *App) getAccessToken() (string, error) {
	if wecomToken != "" && time.Now().Before(wecomTokenExpiry) {
		return wecomToken, nil
	}
	url := fmt.Sprintf("https://qyapi.weixin.qq.com/cgi-bin/gettoken?corpid=%s&corpsecret=%s",
		a.botID, a.secret)
	resp, err := http.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var data map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return "", err
	}
	token, _ := data["access_token"].(string)
	expiresIn, _ := data["expires_in"].(float64)
	if expiresIn == 0 {
		expiresIn = 7200
	}
	wecomToken = token
	wecomTokenExpiry = time.Now().Add(time.Duration(expiresIn-60) * time.Second)
	return token, nil
}

// incomingMsg is the WeCom callback XML message (simplified).
type incomingMsg struct {
	ToUserName   string `json:"ToUserName"`
	FromUserName string `json:"FromUserName"`
	CreateTime   int64  `json:"CreateTime"`
	MsgType      string `json:"MsgType"`
	Content      string `json:"Content"`
	MsgID        string `json:"MsgId"`
}

// Start starts the HTTP callback server.
func (a *App) Start() error {
	go a.ag.Run()

	mux := http.NewServeMux()
	mux.HandleFunc("/wecom", a.handleCallback)

	addr := fmt.Sprintf(":%d", a.port)
	fmt.Printf("[WeCom] Listening on %s\n", addr)
	return http.ListenAndServe(addr, mux)
}

func (a *App) handleCallback(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		// Verification request
		echoStr := r.URL.Query().Get("echostr")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, echoStr)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Parse JSON body (WeCom callback format)
	var msg incomingMsg
	if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "ok")

	if msg.MsgType != "text" || msg.Content == "" {
		return
	}

	userID := msg.FromUserName
	if !a.isAllowed(userID) {
		a.sendText(userID, "⛔ 您没有使用权限")
		return
	}

	text := strings.TrimSpace(msg.Content)

	// /btw
	if strings.HasPrefix(text, "/btw") {
		go func() {
			reply := chatcommon.HandleBtw(a.ag, text)
			a.sendText(userID, reply)
		}()
		return
	}

	// Slash commands
	if reply, handled := a.chat.HandleCommandText(userID, text); handled {
		a.sendText(userID, reply)
		return
	}

	// Agent task
	a.sendText(userID, "⏳ 思考中...")
	go func() {
		outCh := a.ag.PutTask(text, "wecom", nil)
		for result := range outCh {
			if result.Done != "" {
				a.sendText(userID, chatcommon.BuildDoneText(result.Done))
				return
			}
		}
	}()
}

// StartFromMykeys starts the bot from mykey.json.
func StartFromMykeys(llmNo int) error {
	mk, _, _ := llm.ReloadMykeys()
	botID := llm.GetStr(mk, "wecom_bot_id", "")
	secret := llm.GetStr(mk, "wecom_secret", "")
	if botID == "" || secret == "" {
		return fmt.Errorf("wecom_bot_id and wecom_secret must be set in mykey.json")
	}
	var allowed []string
	if v, ok := mk["wecom_allowed_users"]; ok {
		if arr, ok := v.([]any); ok {
			for _, u := range arr {
				allowed = append(allowed, fmt.Sprint(u))
			}
		}
	}
	port := defaultPort
	if v, ok := mk["wecom_port"]; ok {
		if p, ok := v.(float64); ok {
			port = int(p)
		}
	}
	return New(botID, secret, allowed, port, llmNo).Start()
}
