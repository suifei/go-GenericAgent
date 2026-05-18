// Package chatcommon implements /btw side question handling.
// Mirrors genericagent/frontends/btw_cmd.py.
package chatcommon

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/go-GenericAgent/go-GenericAgent/internal/agent"
)

const btwTimeoutSec = 120

// BtwHelpText returns the help text for /btw command.
func BtwHelpText() string {
	return "**/btw 用法**：side question — 临时问主 agent 当前进展，不打断主线\n\n" +
		"`/btw <你的问题>`\n\n" +
		"行为：抓取当前对话上下文 → 单轮纯文本作答（无工具）→ 主 agent 历史不变。"
}

// HandleBtw processes a /btw command and returns the formatted reply.
// Never mutates agent history. Blocks until the LLM responds or times out.
func HandleBtw(ag *agent.GenericAgent, query string) string {
	q := strings.TrimPrefix(strings.TrimSpace(query), "/btw")
	q = strings.TrimSpace(q)
	if q == "" || q == "help" || q == "帮助" {
		return BtwHelpText()
	}

	start := time.Now()
	deadline := start.Add(btwTimeoutSec * time.Second)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()

	out := make(chan string, 256)
	var errChan = make(chan error, 1)
	var acc strings.Builder
	done := make(chan struct{})

	go func() {
		defer close(done)
		for chunk := range out {
			acc.WriteString(chunk)
		}
	}()

	go func() {
		errChan <- ag.AskSideQuestion(ctx, q, out)
		close(out)
	}()

	<-done
	err := <-errChan
	took := time.Since(start).Seconds()

	var body string
	if err != nil {
		body = fmt.Sprintf("❌ /btw 失败: %v", err)
	} else {
		body = acc.String()
		if body == "" {
			body = "*(空回复)*"
		}
	}

	return fmt.Sprintf("> 🟡 /btw %s\n\n%s\n\n*(%.1fs)*", q, strings.TrimSpace(body), took)
}
