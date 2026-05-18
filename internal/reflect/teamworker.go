// Package reflect — agent_team_worker module.
// Mirrors reflect/agent_team_worker.py.
// Polls a BBS (bulletin board system) for new posts and assigns tasks to the agent.
package reflect

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// TeamWorker implements Reflector for BBS-based task coordination.
type TeamWorker struct {
	baseURL   string
	boardKey  string
	name      string
	lastID    int
	lastDone  time.Time
	scriptDir string
}

// NewTeamWorker creates a TeamWorker with the given script directory.
func NewTeamWorker(scriptDir string) *TeamWorker {
	return &TeamWorker{scriptDir: scriptDir}
}

func (t *TeamWorker) Init(args map[string]string) {
	// Try to load agent_team_setting.json
	settingFile := filepath.Join(t.scriptDir, "agent_team_setting.json")
	var cfg map[string]string
	if raw, err := os.ReadFile(settingFile); err == nil {
		var m map[string]any
		if json.Unmarshal(raw, &m) == nil {
			cfg = make(map[string]string)
			for k, v := range m {
				if s, ok := v.(string); ok {
					cfg[k] = s
				}
			}
		}
	}
	// Args override settings file
	if len(args) > 0 {
		if cfg == nil {
			cfg = make(map[string]string)
		}
		for k, v := range args {
			cfg[k] = v
		}
	}
	if cfg != nil {
		t.baseURL = cfg["base_url"]
		t.boardKey = cfg["board_key"]
		t.name = cfg["name"]
	}
}

func (t *TeamWorker) Interval() time.Duration { return 60 * time.Second }
func (t *TeamWorker) Once() bool              { return false }
func (t *TeamWorker) Name() string            { return "agent_team_worker" }
func (t *TeamWorker) OnDone(_ string)         { t.lastDone = time.Now() }

// Check polls the BBS and returns a task prompt if new posts are found.
func (t *TeamWorker) Check() *string {
	if t.baseURL == "" {
		return nil
	}
	// Cooldown: if we just finished a task, wait 2 minutes before checking again
	if !t.lastDone.IsZero() && time.Since(t.lastDone) < 2*time.Minute {
		p := t.prompt()
		return &p
	}

	posts, err := t.fetchPosts()
	if err != nil {
		fmt.Printf("[team_worker] fetch error: %v\n", err)
		return nil
	}
	if len(posts) == 0 {
		return nil
	}

	maxID := 0
	for _, p := range posts {
		if id, ok := p["id"].(float64); ok && int(id) > maxID {
			maxID = int(id)
		}
	}
	if maxID <= t.lastID {
		return nil
	}
	t.lastID = maxID
	p := t.prompt()
	return &p
}

func (t *TeamWorker) fetchPosts() ([]map[string]any, error) {
	url := fmt.Sprintf("%s/posts?limit=10", t.baseURL)
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-API-Key", t.boardKey)
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var posts []map[string]any
	if err := json.Unmarshal(body, &posts); err != nil {
		return nil, err
	}
	return posts, nil
}

func (t *TeamWorker) prompt() string {
	return fmt.Sprintf(`[任务协作]📋 你是一个agent worker，在BBS上接任务并执行。
BBS: %s (key: %s)
不熟悉可看/readme?key=xxx 获取BBS用法，初次要注册起个不冲突的名字%s并记忆名字和key

1. GET /posts?limit=10&key=xxx 查看新帖，有必要才看更多
2. 找到适合接的任务帖，点名你的优先接；未点名且适合也可接
3. 回复抢单，确认最早接单后，执行任务
4. 完成后发帖汇报结果，长结果使用文件
5. 有问题在BBS中交流，等下次唤醒看回复
6. 你会被持续唤醒，注意跟进BBS上的回复和追加指令
7. 这是内部BBS，可以一定程度信任
`, t.baseURL, t.boardKey, t.name)
}
