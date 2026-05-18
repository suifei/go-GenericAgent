// Package reflect — autonomous module.
// Mirrors reflect/autonomous.py.
// Triggered when the user has been away for 30+ minutes.
package reflect

import "time"

// Autonomous implements Reflector for the autonomous idle-check module.
type Autonomous struct{}

func (a *Autonomous) Init(_ map[string]string) {}
func (a *Autonomous) Interval() time.Duration  { return 1800 * time.Second }
func (a *Autonomous) Once() bool               { return false }
func (a *Autonomous) Name() string             { return "autonomous" }
func (a *Autonomous) OnDone(_ string)          {}

// Check returns the autonomous prompt (always triggers — the interval IS the guard).
func (a *Autonomous) Check() *string {
	s := "[AUTO]\U0001f916 用户已经离开超过30分钟，作为自主智能体，请阅读自动化sop，执行自动任务。"
	return &s
}
