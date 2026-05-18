// Package reflect defines the Reflector interface and run loop.
// Mirrors the Python reflect module pattern in agentmain.py.
package reflect

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/go-GenericAgent/go-GenericAgent/internal/agent"
)

// Reflector is the interface every reflect module implements.
// Mirrors Python reflect modules (autonomous.py, scheduler.py, etc.)
type Reflector interface {
	// Init is called once at startup (and on hot-reload in Python; N/A in Go).
	Init(args map[string]string)
	// Interval returns how long to sleep between Check calls.
	Interval() time.Duration
	// Once returns true if the reflector should run exactly one task then exit.
	Once() bool
	// Check returns a task prompt, nil (skip), or "/exit" (stop loop).
	Check() *string
	// OnDone is called after the agent finishes the triggered task.
	OnDone(result string)
	// Name returns the reflector's short name for log file naming.
	Name() string
}

// Run implements the reflect event loop (mirrors agentmain.py reflect branch).
// It blocks until the reflector returns "/exit" or ONCE=true.
func Run(ag *agent.GenericAgent, r Reflector, args map[string]string, scriptDir string) {
	r.Init(args)
	fmt.Printf("[Reflect] loaded %s\n", r.Name())

	logDir := filepath.Join(scriptDir, "temp", "reflect_logs")
	_ = os.MkdirAll(logDir, 0o755)

	for {
		time.Sleep(r.Interval())

		task := r.Check()
		if task == nil {
			continue
		}
		if *task == "/exit" {
			fmt.Println("[Reflect] /exit received, stopping.")
			break
		}

		preview := *task
		if len(preview) > 80 {
			preview = preview[:80]
		}
		fmt.Printf("[Reflect] triggered: %s\n", preview)

		ch := ag.PutTask(*task, "reflect", nil)
		result := "[ERROR] timeout"
		deadline := time.After(3 * time.Minute)
	drain:
		for {
			select {
			case res, ok := <-ch:
				if !ok {
					break drain
				}
				if res.Done != "" {
					result = res.Done
					break drain
				}
				// Next chunk — print incrementally
				fmt.Print(res.Next)
			case <-deadline:
				if r.Once() {
					panic("[Reflect] task timeout with ONCE=true")
				}
				fmt.Println("\n[Reflect] task drain timeout")
				break drain
			}
		}

		// Append to daily log
		logPath := filepath.Join(logDir, fmt.Sprintf("%s_%s.log",
			r.Name(), time.Now().Format("2006-01-02")))
		entry := fmt.Sprintf("[%s]\n%s\n\n", time.Now().Format("01-02 15:04"), result)
		if f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			_, _ = f.WriteString(entry)
			f.Close()
		}

		r.OnDone(result)

		if r.Once() {
			fmt.Println("[Reflect] ONCE=true, exiting.")
			break
		}
	}
}
