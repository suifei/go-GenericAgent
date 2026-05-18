// Package reflect — scheduler module.
// Mirrors reflect/scheduler.py.
// Reads JSON task files from <scriptDir>/sche_tasks/ and fires them on schedule.
package reflect

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Scheduler implements Reflector for cron-style task scheduling.
type Scheduler struct {
	scriptDir string
	l4LastRun time.Time
}

// NewScheduler creates a Scheduler with the given script directory.
func NewScheduler(scriptDir string) *Scheduler {
	return &Scheduler{scriptDir: scriptDir}
}

func (s *Scheduler) Init(_ map[string]string) {}
func (s *Scheduler) Interval() time.Duration  { return 120 * time.Second }
func (s *Scheduler) Once() bool               { return false }
func (s *Scheduler) Name() string             { return "scheduler" }
func (s *Scheduler) OnDone(_ string)          {}

const defaultMaxDelay = 6 // hours

// Check mirrors scheduler.py::check.
func (s *Scheduler) Check() *string {
	if s.scriptDir == "" {
		// Attempt to resolve lazily from working dir
		wd, _ := os.Getwd()
		s.scriptDir = wd
	}
	tasksDir := filepath.Join(s.scriptDir, "sche_tasks")
	doneDir := filepath.Join(tasksDir, "done")

	if _, err := os.Stat(tasksDir); os.IsNotExist(err) {
		return nil
	}
	_ = os.MkdirAll(doneDir, 0o755)

	doneEntries, _ := os.ReadDir(doneDir)
	doneNames := make(map[string]bool, len(doneEntries))
	for _, e := range doneEntries {
		doneNames[e.Name()] = true
	}

	entries, err := os.ReadDir(tasksDir)
	if err != nil {
		return nil
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })

	now := time.Now()

	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		tid := strings.TrimSuffix(e.Name(), ".json")

		raw, err := os.ReadFile(filepath.Join(tasksDir, e.Name()))
		if err != nil {
			continue
		}
		var task map[string]any
		if err := json.Unmarshal(raw, &task); err != nil {
			fmt.Printf("[scheduler] JSON parse error for %s: %v\n", e.Name(), err)
			continue
		}
		if enabled, _ := task["enabled"].(bool); !enabled {
			continue
		}

		repeat, _ := task["repeat"].(string)
		if repeat == "" {
			repeat = "daily"
		}
		sched, _ := task["schedule"].(string)
		if sched == "" {
			sched = "00:00"
		}

		var h, m int
		if _, err := fmt.Sscanf(sched, "%d:%d", &h, &m); err != nil {
			fmt.Printf("[scheduler] Invalid schedule %q in %s: %v\n", sched, e.Name(), err)
			continue
		}

		// weekday: skip weekends
		if repeat == "weekday" && now.Weekday() >= time.Saturday {
			continue
		}

		// Not yet at schedule time
		if now.Hour() < h || (now.Hour() == h && now.Minute() < m) {
			continue
		}

		// Max delay window
		maxDelay := defaultMaxDelay
		if md, ok := task["max_delay_hours"].(float64); ok {
			maxDelay = int(md)
		}
		nowMins := now.Hour()*60 + now.Minute()
		schedMins := h*60 + m
		if nowMins-schedMins > maxDelay*60 {
			fmt.Printf("[scheduler] SKIP %s: %dmin past schedule, exceeds max_delay=%dh\n",
				tid, nowMins-schedMins, maxDelay)
			continue
		}

		// Check cooldown
		cooldown := parseCooldown(repeat)
		last := lastRun(tid, doneNames)
		if !last.IsZero() && time.Since(last) < cooldown {
			continue
		}

		// Fire!
		fmt.Printf("[scheduler] TRIGGER %s (repeat=%s, schedule=%s, last_run=%v)\n",
			tid, repeat, sched, last)
		ts := now.Format("2006-01-02_1504")
		rpt := filepath.Join(doneDir, fmt.Sprintf("%s_%s.md", ts, tid))
		prompt, _ := task["prompt"].(string)
		msg := fmt.Sprintf("[定时任务] %s\n[报告路径] %s\n\n"+
			"先读 scheduled_task_sop 了解执行流程，然后执行以下任务：\n\n%s\n\n"+
			"完成后将执行报告写入 %s。",
			tid, rpt, prompt, rpt)
		return &msg
	}
	return nil
}

func parseCooldown(repeat string) time.Duration {
	switch repeat {
	case "once":
		return 87600 * time.Hour // ~10 years
	case "daily", "weekday":
		return 20 * time.Hour
	case "weekly":
		return 6 * 24 * time.Hour
	case "monthly":
		return 27 * 24 * time.Hour
	}
	if strings.HasPrefix(repeat, "every_") {
		parts := strings.Split(repeat, "_")
		if len(parts) >= 2 {
			unit := parts[1]
			var n int
			if _, err := fmt.Sscanf(unit, "%d", &n); err == nil && n > 0 {
				switch unit[len(unit)-1] {
				case 'h':
					return time.Duration(n) * time.Hour
				case 'm':
					return time.Duration(n) * time.Minute
				case 'd':
					return time.Duration(n) * 24 * time.Hour
				}
			}
		}
	}
	fmt.Printf("[scheduler] Unknown repeat type: %s, fallback 20h cooldown\n", repeat)
	return 20 * time.Hour
}

func lastRun(tid string, doneFiles map[string]bool) time.Time {
	suffix := "_" + tid + ".md"
	var latest time.Time
	for name := range doneFiles {
		if !strings.HasSuffix(name, suffix) {
			continue
		}
		if len(name) < 15 {
			continue
		}
		t, err := time.ParseInLocation("2006-01-02_1504", name[:15], time.Local)
		if err != nil {
			continue
		}
		if t.After(latest) {
			latest = t
		}
	}
	return latest
}
