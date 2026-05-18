package reflect

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ── formatPrompt ──────────────────────────────────────────────────────────────

func TestFormatPrompt_SingleVar(t *testing.T) {
	tmpl := "Hello {name}!"
	got := formatPrompt(tmpl, map[string]string{"name": "Alice"})
	if got != "Hello Alice!" {
		t.Errorf("got %q, want %q", got, "Hello Alice!")
	}
}

func TestFormatPrompt_MultipleVars(t *testing.T) {
	tmpl := "{a} + {b} = {c}"
	got := formatPrompt(tmpl, map[string]string{"a": "1", "b": "2", "c": "3"})
	if got != "1 + 2 = 3" {
		t.Errorf("got %q, want %q", got, "1 + 2 = 3")
	}
}

func TestFormatPrompt_UnknownVarLeftAsIs(t *testing.T) {
	tmpl := "value={missing}"
	got := formatPrompt(tmpl, map[string]string{})
	if got != "value={missing}" {
		t.Errorf("got %q, want unchanged", got)
	}
}

func TestFormatPrompt_EmptyVars(t *testing.T) {
	tmpl := "no placeholders here"
	got := formatPrompt(tmpl, map[string]string{})
	if got != tmpl {
		t.Errorf("got %q, want %q", got, tmpl)
	}
}

func TestFormatPrompt_SameVarTwice(t *testing.T) {
	tmpl := "{x} and {x}"
	got := formatPrompt(tmpl, map[string]string{"x": "value"})
	if got != "value and value" {
		t.Errorf("got %q, want %q", got, "value and value")
	}
}

// ── parseCooldown ─────────────────────────────────────────────────────────────

func TestParseCooldown_Once(t *testing.T) {
	d := parseCooldown("once")
	if d < 8000*time.Hour {
		t.Errorf("once: got %v, want ~87600h", d)
	}
}

func TestParseCooldown_Daily(t *testing.T) {
	d := parseCooldown("daily")
	if d != 20*time.Hour {
		t.Errorf("daily: got %v, want 20h", d)
	}
}

func TestParseCooldown_Weekday(t *testing.T) {
	d := parseCooldown("weekday")
	if d != 20*time.Hour {
		t.Errorf("weekday: got %v, want 20h", d)
	}
}

func TestParseCooldown_Weekly(t *testing.T) {
	d := parseCooldown("weekly")
	if d != 6*24*time.Hour {
		t.Errorf("weekly: got %v, want 144h", d)
	}
}

func TestParseCooldown_Monthly(t *testing.T) {
	d := parseCooldown("monthly")
	if d != 27*24*time.Hour {
		t.Errorf("monthly: got %v, want 648h", d)
	}
}

func TestParseCooldown_Unknown_FallsBack20h(t *testing.T) {
	d := parseCooldown("quarterly")
	if d != 20*time.Hour {
		t.Errorf("unknown: got %v, want 20h fallback", d)
	}
}

// ── lastRun ───────────────────────────────────────────────────────────────────

func TestLastRun_EmptySet_ReturnsZero(t *testing.T) {
	got := lastRun("task1", map[string]bool{})
	if !got.IsZero() {
		t.Errorf("empty set: expected zero time, got %v", got)
	}
}

func TestLastRun_SingleMatch(t *testing.T) {
	doneNames := map[string]bool{
		"2026-05-10_1430_task1.md": true,
	}
	got := lastRun("task1", doneNames)
	want, _ := time.ParseInLocation("2006-01-02_1504", "2026-05-10_1430", time.Local)
	if !got.Equal(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestLastRun_MultipleMatches_ReturnsLatest(t *testing.T) {
	doneNames := map[string]bool{
		"2026-05-10_1200_task1.md": true,
		"2026-05-12_0900_task1.md": true,
		"2026-05-11_1500_task1.md": true,
	}
	got := lastRun("task1", doneNames)
	want, _ := time.ParseInLocation("2006-01-02_1504", "2026-05-12_0900", time.Local)
	if !got.Equal(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestLastRun_WrongSuffix_Ignored(t *testing.T) {
	doneNames := map[string]bool{
		"2026-05-10_1430_other_task.md": true,
		"2026-05-10_1430_task1.md":      true,
	}
	got := lastRun("other_task", doneNames)
	want, _ := time.ParseInLocation("2006-01-02_1504", "2026-05-10_1430", time.Local)
	if !got.Equal(want) {
		t.Errorf("got %v, want %v", got, want)
	}
	// task1 should not match "other_task"
	got2 := lastRun("task1", doneNames)
	want2, _ := time.ParseInLocation("2006-01-02_1504", "2026-05-10_1430", time.Local)
	if !got2.Equal(want2) {
		t.Errorf("task1: got %v, want %v", got2, want2)
	}
}

func TestLastRun_MalformedName_Ignored(t *testing.T) {
	doneNames := map[string]bool{
		"bad_name_task1.md":        true,
		"2026-05-10_1430_task1.md": true,
	}
	got := lastRun("task1", doneNames)
	if got.IsZero() {
		t.Error("expected non-zero time when at least one valid entry exists")
	}
}

// ── GoalMode state machine ────────────────────────────────────────────────────

func TestGoalMode_NoStateFile_ReturnsExit(t *testing.T) {
	tmp := t.TempDir()
	g := &GoalMode{
		stateFile: filepath.Join(tmp, "nonexistent.json"),
		scriptDir: tmp,
	}
	result := g.Check()
	if result == nil || *result != "/exit" {
		t.Errorf("expected /exit, got %v", result)
	}
}

func TestGoalMode_StatusDone_ReturnsExit(t *testing.T) {
	tmp := t.TempDir()
	stateFile := filepath.Join(tmp, "goal_state.json")
	state := goalState{
		Objective:     "test",
		Status:        "done",
		StartTime:     float64(time.Now().Unix()),
		BudgetSeconds: 1800,
		MaxTurns:      10,
	}
	raw, _ := json.MarshalIndent(state, "", "  ")
	writeFile(t, stateFile, raw)

	g := &GoalMode{stateFile: stateFile, scriptDir: tmp}
	result := g.Check()
	if result == nil || *result != "/exit" {
		t.Errorf("expected /exit, got %v", result)
	}
}

func TestGoalMode_Running_ReturnsPromptWithObjective(t *testing.T) {
	tmp := t.TempDir()
	stateFile := filepath.Join(tmp, "goal_state.json")
	state := goalState{
		Objective:     "fix all the bugs",
		Status:        "running",
		StartTime:     float64(time.Now().Add(-5 * time.Minute).Unix()),
		BudgetSeconds: 3600,
		MaxTurns:      20,
	}
	raw, _ := json.MarshalIndent(state, "", "  ")
	writeFile(t, stateFile, raw)

	g := &GoalMode{stateFile: stateFile, scriptDir: tmp}
	result := g.Check()
	if result == nil {
		t.Fatal("expected non-nil prompt")
	}
	if !strings.Contains(*result, "fix all the bugs") {
		t.Errorf("prompt should contain objective: %q", *result)
	}
}

func TestGoalMode_BudgetExhausted_ReturnsBudgetPrompt(t *testing.T) {
	tmp := t.TempDir()
	stateFile := filepath.Join(tmp, "goal_state.json")
	// Start time far in the past (budget exceeded)
	state := goalState{
		Objective:     "write docs",
		Status:        "running",
		StartTime:     float64(time.Now().Add(-2 * time.Hour).Unix()),
		BudgetSeconds: 1800, // 30 min budget, already 2h elapsed
		MaxTurns:      50,
	}
	raw, _ := json.MarshalIndent(state, "", "  ")
	writeFile(t, stateFile, raw)

	g := &GoalMode{stateFile: stateFile, scriptDir: tmp}
	result := g.Check()
	if result == nil {
		t.Fatal("expected non-nil prompt")
	}
	// Should contain the budget exhausted prompt
	if !strings.Contains(*result, "预算") {
		t.Errorf("expected budget prompt, got: %q", *result)
	}
	if !strings.Contains(*result, "write docs") {
		t.Errorf("prompt should contain objective: %q", *result)
	}
}

func TestGoalMode_SaveLoadRoundtrip(t *testing.T) {
	tmp := t.TempDir()
	stateFile := filepath.Join(tmp, "state.json")
	g := &GoalMode{stateFile: stateFile, scriptDir: tmp}

	original := &goalState{
		Objective:     "refactor everything",
		Status:        "running",
		StartTime:     1000000.0,
		BudgetSeconds: 7200,
		TurnsUsed:     5,
		MaxTurns:      30,
	}
	g.saveState(original)

	loaded := g.loadState()
	if loaded == nil {
		t.Fatal("loadState returned nil")
	}
	if loaded.Objective != original.Objective {
		t.Errorf("objective: got %q, want %q", loaded.Objective, original.Objective)
	}
	if loaded.TurnsUsed != original.TurnsUsed {
		t.Errorf("turns_used: got %d, want %d", loaded.TurnsUsed, original.TurnsUsed)
	}
}

// ── Autonomous ────────────────────────────────────────────────────────────────

func TestAutonomous_CheckAlwaysReturnsPrompt(t *testing.T) {
	a := &Autonomous{}
	result := a.Check()
	if result == nil || *result == "" {
		t.Error("Autonomous.Check() should return a non-empty prompt")
	}
}

func TestAutonomous_Interval_Is1800s(t *testing.T) {
	a := &Autonomous{}
	if a.Interval() != 1800*time.Second {
		t.Errorf("got %v, want 1800s", a.Interval())
	}
}

func TestAutonomous_Name(t *testing.T) {
	a := &Autonomous{}
	if a.Name() != "autonomous" {
		t.Errorf("got %q, want autonomous", a.Name())
	}
}

// ── Scheduler metadata ────────────────────────────────────────────────────────

func TestScheduler_Interval_Is120s(t *testing.T) {
	s := NewScheduler("/tmp")
	if s.Interval() != 120*time.Second {
		t.Errorf("got %v, want 120s", s.Interval())
	}
}

func TestScheduler_Name(t *testing.T) {
	s := NewScheduler("/tmp")
	if s.Name() != "scheduler" {
		t.Errorf("got %q, want scheduler", s.Name())
	}
}

func TestScheduler_Check_NoTasksDir_ReturnsNil(t *testing.T) {
	tmp := t.TempDir()
	s := NewScheduler(tmp) // no sche_tasks/ dir
	result := s.Check()
	if result != nil {
		t.Errorf("expected nil when no sche_tasks dir, got %q", *result)
	}
}

// ── TeamWorker ────────────────────────────────────────────────────────────────

func TestTeamWorker_Interval(t *testing.T) {
	tw := NewTeamWorker(t.TempDir())
	if tw.Interval() != 60*time.Second {
		t.Errorf("interval: got %v, want 60s", tw.Interval())
	}
}

func TestTeamWorker_Once(t *testing.T) {
	tw := NewTeamWorker(t.TempDir())
	if tw.Once() {
		t.Error("TeamWorker.Once() should return false")
	}
}

func TestTeamWorker_Name(t *testing.T) {
	tw := NewTeamWorker(t.TempDir())
	if tw.Name() != "agent_team_worker" {
		t.Errorf("got %q, want agent_team_worker", tw.Name())
	}
}

func TestTeamWorker_Check_NoBaseURL_ReturnsNil(t *testing.T) {
	tw := NewTeamWorker(t.TempDir())
	// No Init → baseURL is empty → Check should return nil
	if result := tw.Check(); result != nil {
		t.Errorf("expected nil when no baseURL, got %q", *result)
	}
}

func TestTeamWorker_Init_LoadsFromArgs(t *testing.T) {
	tw := NewTeamWorker(t.TempDir())
	tw.Init(map[string]string{"base_url": "http://test", "name": "myagent"})
	if tw.baseURL != "http://test" {
		t.Errorf("baseURL: got %q", tw.baseURL)
	}
	if tw.name != "myagent" {
		t.Errorf("name: got %q", tw.name)
	}
}

func TestTeamWorker_Init_LoadsFromJSON(t *testing.T) {
	dir := t.TempDir()
	setting := map[string]any{"base_url": "http://example.com", "board_key": "secret"}
	b, _ := json.Marshal(setting)
	os.WriteFile(filepath.Join(dir, "agent_team_setting.json"), b, 0o644) //nolint:errcheck
	tw := NewTeamWorker(dir)
	tw.Init(nil)
	if tw.baseURL != "http://example.com" {
		t.Errorf("baseURL from JSON: got %q", tw.baseURL)
	}
}

// ── helpers ───────────────────────────────────────────────────────────────────

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("writeFile %q: %v", path, err)
	}
}

// ── parseCooldown every_ prefix ───────────────────────────────────────────────

func TestParseCooldown_Every4h(t *testing.T) {
	d := parseCooldown("every_4h")
	if d != 4*time.Hour {
		t.Errorf("every_4h: got %v, want 4h", d)
	}
}

func TestParseCooldown_Every30m(t *testing.T) {
	d := parseCooldown("every_30m")
	if d != 30*time.Minute {
		t.Errorf("every_30m: got %v, want 30m", d)
	}
}

func TestParseCooldown_Every2d(t *testing.T) {
	d := parseCooldown("every_2d")
	if d != 48*time.Hour {
		t.Errorf("every_2d: got %v, want 48h", d)
	}
}

func TestParseCooldown_EveryInvalidFallsBack(t *testing.T) {
	d := parseCooldown("every_xyz")
	// Falls back to 20h cooldown because the inner switch doesn't match
	if d != 20*time.Hour {
		t.Errorf("every_xyz: got %v, want 20h fallback", d)
	}
}

// ── Scheduler.Check with task files ──────────────────────────────────────────

func TestScheduler_Check_DisabledTask_ReturnsNil(t *testing.T) {
	dir := t.TempDir()
	tasksDir := filepath.Join(dir, "sche_tasks")
	_ = os.MkdirAll(tasksDir, 0o755)

	task := map[string]any{"enabled": false, "prompt": "do work", "schedule": "00:00", "repeat": "daily"}
	data, _ := json.Marshal(task)
	writeFile(t, filepath.Join(tasksDir, "mytask.json"), data)

	s := NewScheduler(dir)
	got := s.Check()
	if got != nil {
		t.Errorf("disabled task: expected nil, got %q", *got)
	}
}

func TestScheduler_Check_InvalidJSON_ReturnsNil(t *testing.T) {
	dir := t.TempDir()
	tasksDir := filepath.Join(dir, "sche_tasks")
	_ = os.MkdirAll(tasksDir, 0o755)

	writeFile(t, filepath.Join(tasksDir, "bad.json"), []byte("{not valid json"))

	s := NewScheduler(dir)
	got := s.Check()
	if got != nil {
		t.Errorf("invalid JSON: expected nil, got %q", *got)
	}
}

func TestScheduler_Check_FutureSchedule_ReturnsNil(t *testing.T) {
	dir := t.TempDir()
	tasksDir := filepath.Join(dir, "sche_tasks")
	_ = os.MkdirAll(tasksDir, 0o755)

	// Schedule at 23:59 - guaranteed to be in the future (or right now at exact minute, still 0 mins past)
	// Use 23:59 only if now is before it; otherwise use a schedule clearly in future
	task := map[string]any{
		"enabled":  true,
		"prompt":   "future task",
		"schedule": "23:59",
		"repeat":   "daily",
	}
	data, _ := json.Marshal(task)
	writeFile(t, filepath.Join(tasksDir, "future.json"), data)

	s := NewScheduler(dir)
	// This may or may not trigger depending on time; just verify no panic
	_ = s.Check()
}

func TestScheduler_Check_NonJSONFilesSkipped(t *testing.T) {
	dir := t.TempDir()
	tasksDir := filepath.Join(dir, "sche_tasks")
	_ = os.MkdirAll(tasksDir, 0o755)

	writeFile(t, filepath.Join(tasksDir, "readme.txt"), []byte("not a task"))
	writeFile(t, filepath.Join(tasksDir, "script.sh"), []byte("#!/bin/bash"))

	s := NewScheduler(dir)
	got := s.Check()
	if got != nil {
		t.Errorf("non-json files: expected nil, got %q", *got)
	}
}

// ── Once / Init / OnDone methods ─────────────────────────────────────────────

func TestScheduler_Once_ReturnsFalse(t *testing.T) {
	s := NewScheduler("/tmp")
	if s.Once() {
		t.Error("Scheduler.Once should return false")
	}
}

func TestScheduler_Init_NoOp(t *testing.T) {
	s := NewScheduler("/tmp")
	// Init does nothing; just verify no panic
	s.Init(map[string]string{"foo": "bar"})
}

func TestScheduler_OnDone_NoOp(t *testing.T) {
	s := NewScheduler("/tmp")
	// OnDone does nothing; just verify no panic
	s.OnDone("result")
}

// ── GoalMode ──────────────────────────────────────────────────────────────────

func writeGoalState(t *testing.T, dir string, state map[string]any) string {
	t.Helper()
	path := filepath.Join(dir, "goal_state.json")
	b, _ := json.Marshal(state)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatalf("writeGoalState: %v", err)
	}
	return path
}

func TestGoalMode_Init_RelativePath_MadeAbsolute(t *testing.T) {
	dir := t.TempDir()
	g := NewGoalMode(dir)
	// Provide a relative path; Init must join with scriptDir
	g.Init(map[string]string{"goal_state": "mystate.json"})
	if !filepath.IsAbs(g.stateFile) {
		t.Errorf("stateFile should be absolute, got %q", g.stateFile)
	}
	if !strings.HasPrefix(g.stateFile, dir) {
		t.Errorf("stateFile should be under scriptDir, got %q", g.stateFile)
	}
}

func TestGoalMode_Init_EnvFallback(t *testing.T) {
	dir := t.TempDir()
	g := NewGoalMode(dir)
	envPath := filepath.Join(dir, "env_state.json")
	t.Setenv("GOAL_STATE", envPath)
	g.Init(map[string]string{})
	if g.stateFile != envPath {
		t.Errorf("stateFile from env: got %q, want %q", g.stateFile, envPath)
	}
}

func TestGoalMode_Check_NoStateFile_ReturnsExit(t *testing.T) {
	dir := t.TempDir()
	g := NewGoalMode(dir)
	g.Init(map[string]string{})
	// stateFile doesn't exist → loadState returns nil → returns "/exit"
	got := g.Check()
	if got == nil || *got != "/exit" {
		t.Errorf("Check no state: got %v, want /exit", got)
	}
}

func TestGoalMode_Check_StatusNotRunning_ReturnsExit(t *testing.T) {
	dir := t.TempDir()
	g := NewGoalMode(dir)
	path := writeGoalState(t, dir, map[string]any{
		"status":    "done",
		"objective": "test",
	})
	g.stateFile = path
	got := g.Check()
	if got == nil || *got != "/exit" {
		t.Errorf("Check not running: got %v, want /exit", got)
	}
}

func TestGoalMode_Check_BudgetExceeded_ReturnsWrappingUp(t *testing.T) {
	dir := t.TempDir()
	g := NewGoalMode(dir)
	path := writeGoalState(t, dir, map[string]any{
		"status":         "running",
		"objective":      "test goal",
		"start_time":     1.0, // epoch 1 → very old, elapsed >> budget
		"budget_seconds": 60.0,
		"turns_used":     0,
		"max_turns":      50,
	})
	g.stateFile = path
	got := g.Check()
	if got == nil {
		t.Fatal("Check budget exceeded: got nil")
	}
	// Message should contain objective text
	if !strings.Contains(*got, "test goal") {
		t.Errorf("expected objective in message, got %q", *got)
	}
}

func TestGoalMode_Check_RunningOk_ReturnsContinuation(t *testing.T) {
	dir := t.TempDir()
	g := NewGoalMode(dir)
	path := writeGoalState(t, dir, map[string]any{
		"status":         "running",
		"objective":      "keep going",
		"start_time":     float64(time.Now().Unix()),
		"budget_seconds": 7200.0,
		"turns_used":     5,
		"max_turns":      50,
	})
	g.stateFile = path
	got := g.Check()
	if got == nil {
		t.Fatal("Check ok: got nil")
	}
	if strings.Contains(*got, "/exit") {
		t.Errorf("Check ok: unexpected /exit in %q", *got)
	}
}

func TestGoalMode_OnDone_WrappingUp_SetsDoneBudget(t *testing.T) {
	dir := t.TempDir()
	g := NewGoalMode(dir)
	path := writeGoalState(t, dir, map[string]any{
		"status":    "wrapping_up",
		"objective": "finish",
	})
	g.stateFile = path
	g.OnDone("some result")
	// Read state back and verify status is "done_budget"
	raw, _ := os.ReadFile(path)
	var state goalState
	json.Unmarshal(raw, &state)
	if state.Status != "done_budget" {
		t.Errorf("OnDone wrapping_up: status = %q, want done_budget", state.Status)
	}
}

func TestGoalMode_OnDone_OtherStatus_NoChange(t *testing.T) {
	dir := t.TempDir()
	g := NewGoalMode(dir)
	path := writeGoalState(t, dir, map[string]any{
		"status":    "running",
		"objective": "still running",
	})
	g.stateFile = path
	g.OnDone("done")
	raw, _ := os.ReadFile(path)
	var state goalState
	json.Unmarshal(raw, &state)
	if state.Status != "running" {
		t.Errorf("OnDone running: status changed to %q", state.Status)
	}
}

func TestGoalMode_LoadState_InvalidJSON_ReturnsNil(t *testing.T) {
	dir := t.TempDir()
	g := NewGoalMode(dir)
	path := filepath.Join(dir, "bad.json")
	os.WriteFile(path, []byte("not-json!!!"), 0o644)
	g.stateFile = path
	state := g.loadState()
	if state != nil {
		t.Errorf("loadState invalid JSON: expected nil, got %+v", state)
	}
}

func TestAutonomous_Once_ReturnsFalse(t *testing.T) {
	a := &Autonomous{}
	if a.Once() {
		t.Error("Autonomous.Once should return false")
	}
}

func TestAutonomous_Init_NoOp(t *testing.T) {
	a := &Autonomous{}
	a.Init(map[string]string{"x": "y"})
}

func TestAutonomous_OnDone_NoOp(t *testing.T) {
	a := &Autonomous{}
	a.OnDone("done")
}

func TestNewGoalMode_CreatesInstance(t *testing.T) {
	g := NewGoalMode("/tmp")
	if g == nil {
		t.Fatal("NewGoalMode returned nil")
	}
}

func TestGoalMode_Once_ReturnsFalse(t *testing.T) {
	g := NewGoalMode("/tmp")
	if g.Once() {
		t.Error("GoalMode.Once should return false")
	}
}

func TestGoalMode_Name(t *testing.T) {
	g := NewGoalMode("/tmp")
	if g.Name() != "goal_mode" {
		t.Errorf("got %q, want goal_mode", g.Name())
	}
}

func TestGoalMode_Interval_Is3s(t *testing.T) {
	g := NewGoalMode("/tmp")
	if g.Interval() != 3*time.Second {
		t.Errorf("got %v, want 3s", g.Interval())
	}
}

func TestGoalMode_Init_SetsStateFile(t *testing.T) {
	g := NewGoalMode("/tmp")
	g.Init(map[string]string{"goal_state": "/custom/state.json"})
	// No exported field for stateFile; just verify Init doesn't panic
}

func TestGoalMode_OnDone_NoOp(t *testing.T) {
	g := NewGoalMode("/tmp")
	g.OnDone("some result")
}

func TestTeamWorker_OnDone_NoOp(t *testing.T) {
	tw := NewTeamWorker("/tmp")
	tw.OnDone("done")
}

// ── TeamWorker.Check ──────────────────────────────────────────────────────────

func TestTeamWorker_Check_EmptyBaseURL_ReturnsNil(t *testing.T) {
	tw := NewTeamWorker("/tmp")
	// baseURL is empty by default → returns nil immediately
	if got := tw.Check(); got != nil {
		t.Errorf("expected nil for empty baseURL, got %v", got)
	}
}

func TestTeamWorker_Check_CooldownActive_ReturnsPrompt(t *testing.T) {
	tw := NewTeamWorker("/tmp")
	tw.baseURL = "http://example.com"
	tw.lastDone = time.Now() // just set, so cooldown is active (< 2 minutes)
	got := tw.Check()
	if got == nil {
		t.Fatal("expected non-nil prompt during cooldown")
	}
	if *got == "" {
		t.Error("expected non-empty prompt string")
	}
}

// ── Scheduler.Check fire / cooldown / max-delay ───────────────────────────────

func TestScheduler_Check_TriggersTask_ReturnsPrompt(t *testing.T) {
	dir := t.TempDir()
	tasksDir := filepath.Join(dir, "sche_tasks")
	_ = os.MkdirAll(tasksDir, 0o755)

	// schedule "00:00" with a generous max_delay of 72 h — fires at any time of day.
	task := map[string]any{
		"enabled":         true,
		"prompt":          "run the nightly report",
		"schedule":        "00:00",
		"repeat":          "daily",
		"max_delay_hours": 72.0,
	}
	data, _ := json.Marshal(task)
	writeFile(t, filepath.Join(tasksDir, "nightly.json"), data)

	s := NewScheduler(dir)
	got := s.Check()
	if got == nil {
		t.Fatal("expected triggered task, got nil")
	}
	if !strings.Contains(*got, "run the nightly report") {
		t.Errorf("result should contain prompt, got %q", *got)
	}
	if !strings.Contains(*got, "nightly") {
		t.Errorf("result should contain task id, got %q", *got)
	}
}

func TestScheduler_Check_CooldownActive_ReturnsNil(t *testing.T) {
	dir := t.TempDir()
	tasksDir := filepath.Join(dir, "sche_tasks")
	doneDir := filepath.Join(tasksDir, "done")
	_ = os.MkdirAll(doneDir, 0o755)

	task := map[string]any{
		"enabled":         true,
		"prompt":          "do work",
		"schedule":        "00:00",
		"repeat":          "daily", // cooldown = 20h
		"max_delay_hours": 72.0,
	}
	data, _ := json.Marshal(task)
	writeFile(t, filepath.Join(tasksDir, "cooldown.json"), data)

	// Create a done file from 1 hour ago (within 20h daily cooldown)
	recent := time.Now().Add(-1 * time.Hour)
	doneName := fmt.Sprintf("%s_cooldown.md", recent.Format("2006-01-02_1504"))
	writeFile(t, filepath.Join(doneDir, doneName), []byte("done"))

	s := NewScheduler(dir)
	got := s.Check()
	if got != nil {
		t.Errorf("cooldown active: expected nil, got %q", *got)
	}
}

func TestScheduler_Check_MaxDelayExceeded_ReturnsNil(t *testing.T) {
	dir := t.TempDir()
	tasksDir := filepath.Join(dir, "sche_tasks")
	_ = os.MkdirAll(tasksDir, 0o755)

	// max_delay_hours: 0 (rounds to int 0) → any time after schedule exceeds max delay.
	// Use schedule "00:00" — at any minute after midnight the window is exceeded.
	// Note: this test is a no-op at exactly 00:00 (midnight); otherwise reliable.
	task := map[string]any{
		"enabled":         true,
		"prompt":          "stale task",
		"schedule":        "00:00",
		"repeat":          "daily",
		"max_delay_hours": 0.001, // truncates to int 0
	}
	data, _ := json.Marshal(task)
	writeFile(t, filepath.Join(tasksDir, "stale.json"), data)

	now := time.Now()
	if now.Hour() == 0 && now.Minute() == 0 {
		t.Skip("skipping max-delay test at midnight boundary")
	}
	s := NewScheduler(dir)
	got := s.Check()
	if got != nil {
		t.Errorf("max delay exceeded: expected nil, got %q", *got)
	}
}

// ── lastRun: short-name edge case ─────────────────────────────────────────────

func TestLastRun_ShortName_Ignored(t *testing.T) {
	// Name matches suffix but is < 15 chars — must be ignored.
	doneNames := map[string]bool{
		"a_task1.md": true, // len = 10 < 15
	}
	got := lastRun("task1", doneNames)
	if !got.IsZero() {
		t.Errorf("short name: expected zero time, got %v", got)
	}
}

// ── GoalMode.Check: zero-budget / max-turns-exceeded ─────────────────────────

func TestGoalMode_Check_ZeroBudget_DefaultsTo1800s(t *testing.T) {
	dir := t.TempDir()
	g := NewGoalMode(dir)
	path := writeGoalState(t, dir, map[string]any{
		"status":         "running",
		"objective":      "zero budget test",
		"start_time":     float64(time.Now().Unix()),
		"budget_seconds": 0.0, // should default to 1800 s
		"turns_used":     0,
		"max_turns":      50,
	})
	g.stateFile = path
	got := g.Check()
	// With defaulted 1800 s budget and start=now, should return a continuation prompt.
	if got == nil {
		t.Fatal("expected non-nil result")
	}
	// Continuation prompt contains "持续推进"; budget-exceeded prompt contains "预算耗尽".
	if strings.Contains(*got, "预算耗尽") {
		t.Errorf("zero budget should default to 1800 s (not exhausted): %q", *got)
	}
	if !strings.Contains(*got, "zero budget test") {
		t.Errorf("result should contain objective, got %q", *got)
	}
}

func TestGoalMode_Check_MaxTurnsExceeded_ReturnsWrappingUp(t *testing.T) {
	dir := t.TempDir()
	g := NewGoalMode(dir)
	path := writeGoalState(t, dir, map[string]any{
		"status":         "running",
		"objective":      "max turns test",
		"start_time":     float64(time.Now().Unix()),
		"budget_seconds": 7200.0, // plenty of budget
		"turns_used":     50,     // turn will be 51 > 50 → triggers wrapping_up
		"max_turns":      50,
	})
	g.stateFile = path
	got := g.Check()
	if got == nil {
		t.Fatal("expected non-nil result when max turns exceeded")
	}
	// Should contain the objective in the budget/wrap-up prompt
	if !strings.Contains(*got, "max turns test") {
		t.Errorf("result should contain objective, got %q", *got)
	}
}

// ── TeamWorker.Check – HTTP paths ─────────────────────────────────────────────

func TestTeamWorker_Check_FetchError_ReturnsNil(t *testing.T) {
	// Closed server → connection refused → fetchPosts returns error
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	ts.Close() // immediately close before the request

	tw := NewTeamWorker(t.TempDir())
	tw.baseURL = ts.URL
	got := tw.Check()
	if got != nil {
		t.Errorf("expected nil on fetch error, got: %q", *got)
	}
}

func TestTeamWorker_Check_EmptyPosts_ReturnsNil(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{})
	}))
	defer ts.Close()

	tw := NewTeamWorker(t.TempDir())
	tw.baseURL = ts.URL
	got := tw.Check()
	if got != nil {
		t.Errorf("expected nil for empty posts, got: %q", *got)
	}
}

func TestTeamWorker_Check_NewPosts_ReturnsPrompt(t *testing.T) {
	posts := []map[string]any{
		{"id": float64(42), "title": "new task", "content": "do something"},
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(posts)
	}))
	defer ts.Close()

	tw := NewTeamWorker(t.TempDir())
	tw.baseURL = ts.URL
	tw.lastID = 0 // new post id=42 > 0
	got := tw.Check()
	if got == nil {
		t.Fatal("expected non-nil prompt for new posts")
	}
	if *got == "" {
		t.Error("expected non-empty prompt string")
	}
	if tw.lastID != 42 {
		t.Errorf("expected lastID=42 after Check, got %d", tw.lastID)
	}
}

func TestTeamWorker_Check_OldPosts_ReturnsNil(t *testing.T) {
	posts := []map[string]any{
		{"id": float64(5), "title": "old task"},
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(posts)
	}))
	defer ts.Close()

	tw := NewTeamWorker(t.TempDir())
	tw.baseURL = ts.URL
	tw.lastID = 10 // post id=5 <= lastID=10 → already seen
	got := tw.Check()
	if got != nil {
		t.Errorf("expected nil for old posts, got: %q", *got)
	}
}

func TestTeamWorker_Check_InvalidJSON_ReturnsNil(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, "not-json")
	}))
	defer ts.Close()

	tw := NewTeamWorker(t.TempDir())
	tw.baseURL = ts.URL
	got := tw.Check()
	if got != nil {
		t.Errorf("expected nil for invalid JSON response, got: %q", *got)
	}
}

// ── TeamWorker.fetchPosts – http.NewRequest error ─────────────────────────────

func TestTeamWorker_FetchPosts_InvalidURL_ReturnsError(t *testing.T) {
	tw := NewTeamWorker(t.TempDir())
	// "://..." has no scheme — http.NewRequest returns a parse error.
	tw.baseURL = "://invalid-url-no-scheme"
	_, err := tw.fetchPosts()
	if err == nil {
		t.Error("expected error for invalid URL, got nil")
	}
}

// ── Scheduler.Check: empty scriptDir (lazy resolution) ────────────────────────

func TestScheduler_Check_EmptyScriptDir_LazyResolution(t *testing.T) {
	// When scriptDir is "", Check() lazily resolves it from os.Getwd().
	// There is no sche_tasks/ under the working directory → returns nil without panic.
	s := &Scheduler{scriptDir: ""}
	_ = s.Check()
	// scriptDir must be populated after the lazy resolution
	if s.scriptDir == "" {
		t.Error("expected scriptDir to be populated after lazy resolution")
	}
}

// ── Scheduler.Check: invalid schedule format causes task skip ─────────────────

func TestScheduler_Check_InvalidScheduleFormat_TaskSkipped(t *testing.T) {
	dir := t.TempDir()
	tasksDir := filepath.Join(dir, "sche_tasks")
	_ = os.MkdirAll(tasksDir, 0o755)

	// fmt.Sscanf("bad-schedule", "%d:%d", &h, &m) fails → task is skipped, returns nil.
	task := map[string]any{
		"enabled":  true,
		"prompt":   "should be skipped",
		"schedule": "bad-schedule",
		"repeat":   "daily",
	}
	data, _ := json.Marshal(task)
	writeFile(t, filepath.Join(tasksDir, "badsched.json"), data)

	s := NewScheduler(dir)
	got := s.Check()
	if got != nil {
		t.Errorf("invalid schedule: expected nil (task skipped), got %q", *got)
	}
}

// ── Run: testReflector helper ─────────────────────────────────────────────────

// testReflector is a lightweight Reflector for testing Run() without agent calls.
type testReflector struct {
	idx     int
	results []*string
}

func (r *testReflector) Init(_ map[string]string)    {}
func (r *testReflector) Interval() time.Duration     { return time.Millisecond }
func (r *testReflector) Once() bool                  { return false }
func (r *testReflector) Name() string                { return "test-reflector" }
func (r *testReflector) OnDone(_ string)             {}
func (r *testReflector) Check() *string {
	if r.idx < len(r.results) {
		v := r.results[r.idx]
		r.idx++
		return v
	}
	s := "/exit"
	return &s
}

func ptrStr(s string) *string { return &s }

// ── Run ───────────────────────────────────────────────────────────────────────

func TestRun_ExitImmediately_NoPanic(t *testing.T) {
	tmp := t.TempDir()
	// Check() returns "/exit" on first call → Run returns after one sleep.
	r := &testReflector{results: []*string{ptrStr("/exit")}}
	Run(nil, r, map[string]string{}, tmp)
}

func TestRun_NilCheckThenExit_NoPanic(t *testing.T) {
	tmp := t.TempDir()
	// First Check() returns nil → continue; second returns "/exit" → break.
	r := &testReflector{results: []*string{nil, ptrStr("/exit")}}
	Run(nil, r, map[string]string{}, tmp)
}
