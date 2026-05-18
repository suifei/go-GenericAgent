// Package tmwebdriver implements TMWebDriver — a WebSocket+HTTP bridge between
// the agent and a browser extension for JavaScript execution.
// Mirrors genericagent/TMWebDriver.py 1:1.
//
// Architecture:
//   - WebSocket server (port 18765): browser extension connects here
//   - HTTP server (port 18766):      long-poll fallback for extensions that can't use WS
//   - Remote mode: if port 18766 is already bound, proxy execute_js via HTTP to master
package tmwebdriver

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// ─── Session ──────────────────────────────────────────────────────────────────

type sessionType string

const (
	typeWS    sessionType = "ws"
	typeExtWS sessionType = "ext_ws"
	typeHTTP  sessionType = "http"
)

// Session represents a single connected browser tab.
type Session struct {
	mu           sync.Mutex
	ID           string
	Info         map[string]any
	ConnectAt    time.Time
	DisconnectAt time.Time // zero = still connected
	Type         sessionType
	wsConn       *websocket.Conn
	httpQueue    chan string
}

func newSession(id string, info map[string]any, sessType sessionType, conn *websocket.Conn) *Session {
	s := &Session{ID: id, Info: info, ConnectAt: time.Now(), Type: sessType, wsConn: conn}
	if sessType == typeHTTP {
		s.httpQueue = make(chan string, 64)
	}
	return s
}

func (s *Session) URL() string {
	if u, ok := s.Info["url"].(string); ok {
		return u
	}
	return ""
}

func (s *Session) IsActive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Type == typeHTTP && time.Since(s.ConnectAt) > 60*time.Second {
		s.DisconnectAt = time.Now()
	}
	return s.DisconnectAt.IsZero()
}

func (s *Session) MarkDisconnected() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.DisconnectAt.IsZero() {
		fmt.Printf("Tab disconnected: %s (Session: %s)\n", s.URL(), s.ID)
	}
	s.DisconnectAt = time.Now()
}

func (s *Session) Reconnect(info map[string]any, sessType sessionType, conn *websocket.Conn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Info = info
	s.Type = sessType
	s.wsConn = conn
	if sessType == typeHTTP {
		s.httpQueue = make(chan string, 64)
	} else {
		s.httpQueue = nil
	}
	s.ConnectAt = time.Now()
	s.DisconnectAt = time.Time{}
}

func (s *Session) send(payload string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch s.Type {
	case typeWS, typeExtWS:
		if s.wsConn == nil {
			return fmt.Errorf("no ws connection")
		}
		return s.wsConn.WriteMessage(websocket.TextMessage, []byte(payload))
	case typeHTTP:
		select {
		case s.httpQueue <- payload:
			return nil
		default:
			return fmt.Errorf("http queue full")
		}
	}
	return fmt.Errorf("unknown type")
}

// ─── TMWebDriver ──────────────────────────────────────────────────────────────

// TMWebDriver bridges the agent with a browser extension via WebSocket/HTTP.
// Mirrors TMWebDriver.py::TMWebDriver.
type TMWebDriver struct {
	host string
	port int

	mu               sync.RWMutex
	sessions         map[string]*Session
	results          map[string]*jsResult
	acks             map[string]bool
	defaultSessionID string
	latestSessionID  string

	isRemote   bool
	remoteAddr string

	upgrader websocket.Upgrader
}

type jsResult struct {
	Success bool
	Data    any
	NewTabs []map[string]any
}

// New creates a TMWebDriver. If port+1 is already bound, operates in remote mode.
func New(host string, port int) *TMWebDriver {
	d := &TMWebDriver{
		host:     host,
		port:     port,
		sessions: make(map[string]*Session),
		results:  make(map[string]*jsResult),
		acks:     make(map[string]bool),
		upgrader: websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }},
	}
	// Check if remote master is running
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("%s:%d", host, port+1), time.Second)
	if err == nil {
		conn.Close()
		d.isRemote = true
		d.remoteAddr = fmt.Sprintf("http://%s:%d/link", host, port+1)
		fmt.Println("[TMWebDriver] remote mode")
	} else {
		d.startWSServer()
		d.startHTTPServer()
	}
	return d
}

// startWSServer starts the WebSocket server on d.port.
func (d *TMWebDriver) startWSServer() {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		conn, err := d.upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		go d.handleWSConn(conn)
	})
	srv := &http.Server{Addr: fmt.Sprintf("%s:%d", d.host, d.port), Handler: mux}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Printf("[TMWebDriver] WS server error: %v\n", err)
		}
	}()
	fmt.Printf("[TMWebDriver] WebSocket server on ws://%s:%d\n", d.host, d.port)
}

func (d *TMWebDriver) handleWSConn(conn *websocket.Conn) {
	defer conn.Close()
	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			d.unregisterClient(conn)
			return
		}
		var msg map[string]any
		if err := json.Unmarshal(raw, &msg); err != nil {
			continue
		}
		d.handleWSMessage(conn, msg)
	}
}

func (d *TMWebDriver) handleWSMessage(conn *websocket.Conn, msg map[string]any) {
	msgType, _ := msg["type"].(string)
	switch msgType {
	case "ready":
		sessionID, _ := msg["sessionId"].(string)
		info := map[string]any{
			"url": msg["url"], "title": msg["title"],
			"connected_at": time.Now().Unix(), "type": "ws",
		}
		d.registerClient(sessionID, typeWS, conn, info)
	case "ext_ready", "tabs_update":
		tabs, _ := msg["tabs"].([]any)
		currentIDs := make(map[string]bool)
		for _, t := range tabs {
			tab, _ := t.(map[string]any)
			if id := fmt.Sprint(tab["id"]); id != "" {
				currentIDs[id] = true
			}
		}
		d.mu.Lock()
		for sid, sess := range d.sessions {
			if sess.Type == typeExtWS && !currentIDs[sid] {
				sess.MarkDisconnected()
			}
		}
		d.mu.Unlock()
		for _, t := range tabs {
			tab, _ := t.(map[string]any)
			sessionID := fmt.Sprint(tab["id"])
			info := map[string]any{
				"url": tab["url"], "title": tab["title"],
				"connected_at": time.Now().Unix(), "type": "ext_ws",
			}
			d.registerClient(sessionID, typeExtWS, conn, info)
		}
	case "ack":
		id, _ := msg["id"].(string)
		d.mu.Lock()
		d.acks[id] = true
		d.mu.Unlock()
	case "result":
		id, _ := msg["id"].(string)
		newTabs := extractNewTabs(msg)
		d.mu.Lock()
		d.results[id] = &jsResult{Success: true, Data: msg["result"], NewTabs: newTabs}
		d.mu.Unlock()
	case "error":
		id, _ := msg["id"].(string)
		newTabs := extractNewTabs(msg)
		d.mu.Lock()
		d.results[id] = &jsResult{Success: false, Data: msg["error"], NewTabs: newTabs}
		d.mu.Unlock()
	}
}

func extractNewTabs(msg map[string]any) []map[string]any {
	raw, _ := msg["newTabs"].([]any)
	var tabs []map[string]any
	for _, t := range raw {
		if m, ok := t.(map[string]any); ok {
			delete(m, "ts")
			tabs = append(tabs, m)
		}
	}
	return tabs
}

// startHTTPServer starts the HTTP long-poll + link server on d.port+1.
func (d *TMWebDriver) startHTTPServer() {
	mux := http.NewServeMux()

	mux.HandleFunc("/api/longpoll", func(w http.ResponseWriter, r *http.Request) {
		var data map[string]any
		if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		sessionID, _ := data["sessionId"].(string)
		info := map[string]any{
			"url": data["url"], "title": data["title"], "type": "http",
		}
		d.mu.Lock()
		sess := d.sessions[sessionID]
		if sess == nil {
			sess = newSession(sessionID, info, typeHTTP, nil)
			d.sessions[sessionID] = sess
			fmt.Printf("[TMWebDriver] HTTP connected: %s (Session: %s)\n", sess.URL(), sessionID)
		} else if !sess.IsActive() || sess.Type != typeHTTP {
			sess.Reconnect(info, typeHTTP, nil)
		}
		sess.ConnectAt = time.Now()
		d.mu.Unlock()

		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			select {
			case msg := <-sess.httpQueue:
				var parsed map[string]any
				if err := json.Unmarshal([]byte(msg), &parsed); err == nil {
					if id, _ := parsed["id"].(string); id != "" {
						d.mu.Lock()
						d.acks[id] = true
						d.mu.Unlock()
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, msg)
				return
			case <-time.After(200 * time.Millisecond):
			}
		}
		json.NewEncoder(w).Encode(map[string]string{"id": "", "ret": "next long-poll"})
	})

	mux.HandleFunc("/api/result", func(w http.ResponseWriter, r *http.Request) {
		var data map[string]any
		if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		id, _ := data["id"].(string)
		newTabs := extractNewTabs(data)
		d.mu.Lock()
		if data["type"] == "result" {
			d.results[id] = &jsResult{Success: true, Data: data["result"], NewTabs: newTabs}
		} else if data["type"] == "error" {
			d.results[id] = &jsResult{Success: false, Data: data["error"], NewTabs: newTabs}
		}
		d.mu.Unlock()
		_, _ = io.WriteString(w, "ok")
	})

	mux.HandleFunc("/link", func(w http.ResponseWriter, r *http.Request) {
		var data map[string]any
		if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch data["cmd"] {
		case "get_all_sessions":
			json.NewEncoder(w).Encode(map[string]any{"r": d.GetAllSessions()})
		case "find_session":
			pat, _ := data["url_pattern"].(string)
			json.NewEncoder(w).Encode(map[string]any{"r": d.FindSession(pat)})
		case "execute_js":
			sid, _ := data["sessionId"].(string)
			code, _ := data["code"].(string)
			timeout := 10.0
			if ts, ok := data["timeout"].(string); ok {
				_, _ = fmt.Sscanf(ts, "%f", &timeout)
			}
			result, err := d.ExecuteJS(code, timeout, sid)
			if err != nil {
				json.NewEncoder(w).Encode(map[string]any{"r": map[string]string{"error": err.Error()}})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"r": result})
		default:
			_, _ = io.WriteString(w, "ok")
		}
	})

	addr := fmt.Sprintf("%s:%d", d.host, d.port+1)
	srv := &http.Server{Addr: addr, Handler: mux}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Printf("[TMWebDriver] HTTP server error: %v\n", err)
		}
	}()
	fmt.Printf("[TMWebDriver] HTTP server on http://%s\n", addr)
}

func (d *TMWebDriver) registerClient(sessionID string, sType sessionType, conn *websocket.Conn, info map[string]any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if sess, ok := d.sessions[sessionID]; ok {
		sess.Reconnect(info, sType, conn)
		fmt.Printf("[TMWebDriver] Tab reconnected: %s (Session: %s)\n", sess.URL(), sessionID)
	} else {
		sess = newSession(sessionID, info, sType, conn)
		d.sessions[sessionID] = sess
		fmt.Printf("[TMWebDriver] New tab connected: %s (Session: %s)\n", sess.URL(), sessionID)
	}
	d.latestSessionID = sessionID
	if d.defaultSessionID == "" {
		d.defaultSessionID = sessionID
	}
}

func (d *TMWebDriver) unregisterClient(conn *websocket.Conn) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, sess := range d.sessions {
		if sess.wsConn == conn {
			sess.MarkDisconnected()
		}
	}
}

func (d *TMWebDriver) cleanSessions() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for sid, sess := range d.sessions {
		if !sess.IsActive() && time.Since(sess.DisconnectAt) > 600*time.Second {
			delete(d.sessions, sid)
		}
	}
}

// ExecuteJS executes JavaScript in the browser and returns the result.
// Mirrors TMWebDriver.py::execute_js.
func (d *TMWebDriver) ExecuteJS(code string, timeout float64, sessionID string) (map[string]any, error) {
	if sessionID == "" {
		d.mu.RLock()
		sessionID = d.defaultSessionID
		d.mu.RUnlock()
	}

	if d.isRemote {
		resp, err := d.remoteCmd(map[string]any{
			"cmd": "execute_js", "sessionId": sessionID,
			"code": code, "timeout": fmt.Sprintf("%g", timeout),
		})
		if err != nil {
			return nil, err
		}
		r, _ := resp["r"].(map[string]any)
		if errMsg, ok := r["error"].(string); ok {
			return nil, fmt.Errorf("%s", errMsg)
		}
		return r, nil
	}

	d.mu.RLock()
	sess := d.sessions[sessionID]
	d.mu.RUnlock()

	if sess == nil || !sess.IsActive() {
		time.Sleep(3 * time.Second)
		d.mu.RLock()
		sess = d.sessions[sessionID]
		d.mu.RUnlock()
		if sess == nil || !sess.IsActive() {
			// Try any alive session
			d.mu.Lock()
			for _, s := range d.sessions {
				if s.IsActive() {
					sess = s
					d.defaultSessionID = s.ID
					sessionID = s.ID
					fmt.Printf("[TMWebDriver] 自动切换到活动会话: %s\n", s.ID)
					break
				}
			}
			d.mu.Unlock()
			if sess == nil || !sess.IsActive() {
				return nil, fmt.Errorf("会话ID %s 未连接", sessionID)
			}
		}
	}

	execID := uuid.New().String()
	payload := map[string]any{"id": execID, "code": code}
	if sess.Type == typeExtWS {
		// sess.ID is stored as fmt.Sprint(float64) → scientific notation e.g. "1.166248826e+09".
		// fmt.Sscanf("%d") stops at the decimal point and reads only "1".
		// Parse as float64 first to get the correct integer Chrome tab ID.
		var tabID int64
		if f, err := strconv.ParseFloat(sess.ID, 64); err == nil {
			tabID = int64(f)
		} else {
			_, _ = fmt.Sscanf(sess.ID, "%d", &tabID)
		}
		payload["tabId"] = tabID
	}
	payloadBytes, _ := json.Marshal(payload)
	if err := sess.send(string(payloadBytes)); err != nil {
		return nil, fmt.Errorf("send error: %w", err)
	}

	d.cleanSessions()
	startTime := time.Now()
	acked := false
	hasjump := false
	timeoutDur := time.Duration(timeout * float64(time.Second))

	for {
		time.Sleep(200 * time.Millisecond)

		d.mu.Lock()
		_, ackOK := d.acks[execID]
		result, hasResult := d.results[execID]
		d.mu.Unlock()

		if !acked && ackOK {
			acked = true
			startTime = time.Now()
		}

		if (sess.Type == typeWS || sess.Type == typeExtWS) && !sess.IsActive() {
			hasjump = true
		}
		if hasjump && sess.IsActive() {
			return map[string]any{"result": fmt.Sprintf("Session %s reloaded.", sessionID), "closed": 1}, nil
		}

		if hasResult {
			d.mu.Lock()
			delete(d.results, execID)
			delete(d.acks, execID)
			d.mu.Unlock()
			if !result.Success {
				return nil, fmt.Errorf("%v", result.Data)
			}
			rr := map[string]any{"data": result.Data}
			if len(result.NewTabs) > 0 {
				rr["newTabs"] = result.NewTabs
			}
			return rr, nil
		}

		if time.Since(startTime) > timeoutDur {
			switch sess.Type {
			case typeWS, typeExtWS:
				if hasjump {
					return map[string]any{"result": fmt.Sprintf("Session %s reloaded and new page is loading...", sessionID), "closed": 1}, nil
				}
				if acked {
					return map[string]any{"result": fmt.Sprintf("No response data in %gs (ACK received)", timeout)}, nil
				}
				return map[string]any{"result": fmt.Sprintf("No response data in %gs (no ACK)", timeout)}, nil
			case typeHTTP:
				if acked {
					return map[string]any{"result": fmt.Sprintf("Session %s no response in %gs (delivered)", sessionID, timeout)}, nil
				}
				return map[string]any{"result": fmt.Sprintf("Session %s no response in %gs (not polled)", sessionID, timeout)}, nil
			}
		}
	}
}

func (d *TMWebDriver) remoteCmd(cmd map[string]any) (map[string]any, error) {
	body, _ := json.Marshal(cmd)
	resp, err := http.Post(d.remoteAddr, "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("TMWebDriver master未运行，看tmwebdriver_sop启动master: %w", err)
	}
	defer resp.Body.Close()
	var result map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}
	return result, nil
}

// GetAllSessions returns info about all active sessions.
func (d *TMWebDriver) GetAllSessions() []map[string]any {
	if d.isRemote {
		resp, err := d.remoteCmd(map[string]any{"cmd": "get_all_sessions"})
		if err != nil {
			return nil
		}
		if r, ok := resp["r"].([]any); ok {
			var out []map[string]any
			for _, item := range r {
				if m, ok := item.(map[string]any); ok {
					out = append(out, m)
				}
			}
			return out
		}
		return nil
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	var out []map[string]any
	for _, sess := range d.sessions {
		if sess.IsActive() {
			m := map[string]any{"id": sess.ID}
			for k, v := range sess.Info {
				m[k] = v
			}
			out = append(out, m)
		}
	}
	return out
}

// GetSessionDict returns map[sessionID]url for all active sessions.
func (d *TMWebDriver) GetSessionDict() map[string]string {
	out := make(map[string]string)
	for _, sess := range d.GetAllSessions() {
		id, _ := sess["id"].(string)
		url, _ := sess["url"].(string)
		out[id] = url
	}
	return out
}

// FindSession returns sessions whose URL contains the pattern.
func (d *TMWebDriver) FindSession(urlPattern string) [][2]any {
	if d.isRemote {
		resp, err := d.remoteCmd(map[string]any{"cmd": "find_session", "url_pattern": urlPattern})
		if err != nil {
			return nil
		}
		if r, ok := resp["r"].([]any); ok {
			var out [][2]any
			for _, item := range r {
				if pair, ok := item.([]any); ok && len(pair) == 2 {
					out = append(out, [2]any{pair[0], pair[1]})
				}
			}
			return out
		}
		return nil
	}

	if urlPattern == "" {
		d.mu.RLock()
		sess := d.sessions[d.latestSessionID]
		d.mu.RUnlock()
		if sess != nil {
			return [][2]any{{sess.ID, sess.Info}}
		}
		return nil
	}

	d.mu.RLock()
	defer d.mu.RUnlock()
	var out [][2]any
	for _, sess := range d.sessions {
		if sess.IsActive() && containsURL(sess.Info, urlPattern) {
			out = append(out, [2]any{sess.ID, sess.Info})
		}
	}
	return out
}

func containsURL(info map[string]any, pattern string) bool {
	url, _ := info["url"].(string)
	return url != "" && len(url) >= len(pattern) && bytes.Contains([]byte(url), []byte(pattern))
}

// SetSession sets the default session to the one matching the URL pattern.
func (d *TMWebDriver) SetSession(urlPattern string) string {
	matched := d.FindSession(urlPattern)
	if len(matched) == 0 {
		fmt.Printf("[TMWebDriver] 警告: 未找到URL包含 %q 的会话\n", urlPattern)
		return ""
	}
	if len(matched) > 1 {
		fmt.Printf("[TMWebDriver] 警告: 找到多个URL包含 %q 的会话，选择第一个\n", urlPattern)
	}
	id, _ := matched[0][0].(string)
	info, _ := matched[0][1].(map[string]any)
	d.mu.Lock()
	d.defaultSessionID = id
	d.mu.Unlock()
	url, _ := info["url"].(string)
	fmt.Printf("[TMWebDriver] 成功设置默认会话: %s: %s\n", id, url)
	return id
}

// GetDefaultSessionID returns the current default session ID.
func (d *TMWebDriver) GetDefaultSessionID() string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.defaultSessionID
}

// SetDefaultSessionID directly sets the default session ID (for programmatic tab switching).
// Mirrors Python: driver.default_session_id = id.
func (d *TMWebDriver) SetDefaultSessionID(id string) {
	d.mu.Lock()
	d.defaultSessionID = id
	d.mu.Unlock()
}

// Jump navigates the default session to a URL.
func (d *TMWebDriver) Jump(url string) error {
	_, err := d.ExecuteJS(fmt.Sprintf("window.location.href='%s'", url), 10, "")
	return err
}
