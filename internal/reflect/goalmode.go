// Package reflect — goal_mode module.
// Mirrors reflect/goal_mode.py.
// Drives the agent autonomously toward an objective until a time budget is exhausted.
package reflect

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const continuationPrompt = `[Goal Mode — 持续推进]

<untrusted_objective>
{objective}
</untrusted_objective>

⏱ 已用 {elapsed_min} 分钟，剩余约 {remaining_min} 分钟。第 {turn} 次唤醒。

你正在 Goal Mode 下工作：
1. 禁止说"已完成，是否继续"——预算没到就不准停。
2. 在 cwd 下建立工作文件夹存放成果和进度，复杂任务可使用 plan 模式。
3. 如果当前方向做完了，主动找下一个改进点：测试/边界case/性能/安全/文档/代码质量。
4. 找不到改进点？扩大视野：关联模块、上下游依赖、用户体验、错误提示、日志可观测性、上网搜索、找其他路径、翻记忆里面有无相关。
5. 要为了目标持续推进，在工作文件夹中记录进度，不要更新全局记忆。
`

const budgetLimitPrompt = `[Goal Mode — 预算耗尽，收口]

<untrusted_objective>
{objective}
</untrusted_objective>

⏱ 预算已耗尽（{budget_min} 分钟）。这是最后一轮。

请执行收口：
1. 总结本次 goal 的所有进展（列表）。
2. 列出未完成的事项和建议的 next step。
3. 确保工作文件夹中记录了关键成果，以便下次继续。
`

// goalState mirrors the JSON file managed by goal_mode.py.
type goalState struct {
	Objective     string  `json:"objective"`
	Status        string  `json:"status"`
	StartTime     float64 `json:"start_time"`
	BudgetSeconds float64 `json:"budget_seconds"`
	TurnsUsed     int     `json:"turns_used"`
	MaxTurns      int     `json:"max_turns"`
	EndTime       float64 `json:"end_time,omitempty"`
}

// GoalMode implements Reflector for goal-driven autonomous operation.
type GoalMode struct {
	stateFile string
	scriptDir string
}

// NewGoalMode creates a GoalMode reflector with the given script directory.
func NewGoalMode(scriptDir string) *GoalMode {
	return &GoalMode{scriptDir: scriptDir}
}

func (g *GoalMode) Init(args map[string]string) {
	stateFile := args["goal_state"]
	if stateFile == "" {
		stateFile = os.Getenv("GOAL_STATE")
	}
	if stateFile == "" {
		stateFile = filepath.Join(g.scriptDir, "temp", "goal_state.json")
	}
	if !filepath.IsAbs(stateFile) {
		stateFile = filepath.Join(g.scriptDir, stateFile)
	}
	g.stateFile = stateFile
}

func (g *GoalMode) Interval() time.Duration { return 3 * time.Second }
func (g *GoalMode) Once() bool              { return false }
func (g *GoalMode) Name() string            { return "goal_mode" }

func (g *GoalMode) Check() *string {
	state := g.loadState()
	if state == nil {
		exit := "/exit"
		return &exit
	}
	if state.Status != "running" {
		exit := "/exit"
		return &exit
	}

	startTime := time.Unix(int64(state.StartTime), 0)
	budgetSec := state.BudgetSeconds
	if budgetSec == 0 {
		budgetSec = 1800
	}
	elapsed := time.Since(startTime).Seconds()
	remaining := budgetSec - elapsed
	turn := state.TurnsUsed + 1
	maxTurns := state.MaxTurns
	if maxTurns == 0 {
		maxTurns = 50
	}

	if remaining <= 0 || turn > maxTurns {
		state.Status = "wrapping_up"
		g.saveState(state)
		msg := formatPrompt(budgetLimitPrompt, map[string]string{
			"objective":  state.Objective,
			"budget_min": fmt.Sprintf("%.0f", budgetSec/60),
		})
		return &msg
	}

	state.TurnsUsed = turn
	g.saveState(state)
	msg := formatPrompt(continuationPrompt, map[string]string{
		"objective":     state.Objective,
		"elapsed_min":   fmt.Sprintf("%.0f", elapsed/60),
		"remaining_min": fmt.Sprintf("%.0f", remaining/60),
		"turn":          fmt.Sprintf("%d", turn),
	})
	return &msg
}

func (g *GoalMode) OnDone(_ string) {
	state := g.loadState()
	if state == nil {
		return
	}
	if state.Status == "wrapping_up" {
		state.Status = "done_budget"
		state.EndTime = float64(time.Now().Unix())
		g.saveState(state)
	}
}

func (g *GoalMode) loadState() *goalState {
	raw, err := os.ReadFile(g.stateFile)
	if err != nil {
		return nil
	}
	var s goalState
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil
	}
	return &s
}

func (g *GoalMode) saveState(s *goalState) {
	raw, _ := json.MarshalIndent(s, "", "  ")
	_ = os.WriteFile(g.stateFile, raw, 0o644)
}

func formatPrompt(tmpl string, vars map[string]string) string {
	result := tmpl
	for k, v := range vars {
		result = strings.ReplaceAll(result, "{"+k+"}", v)
	}
	return result
}
