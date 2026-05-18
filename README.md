# go-GenericAgent

[English](README.en.md) | 简体中文

**go-GenericAgent** 是 [GenericAgent](https://github.com/lsdefine/GenericAgent) 的 Go 版本迁移实现。原项目是一个极简的自进化自治智能体框架；本仓库对其约 3K 行 Python 核心进行了 1:1 级别复刻。

> **状态**：已完成与原项目生产等价的迁移。功能已全部覆盖。偏差项与已接受缺口见 [MIGRATION_NOTES.md](MIGRATION_NOTES.md)。

---

## 🤖 AI 驱动迁移（由 lang-migration-skill 提供工作流）

> 本仓库由 AI 智能体在 **[lang-migration-skill](https://github.com/suifei/lang-migration-skill)** 的端到端工作流指导下，完成了从 Python 到 Go 的完整重写。该技能包可复用、开源，面向全项目语言迁移。

`lang-migration-skill` 通过结构化流程，让 AI 智能体可以在几乎零人工逐行翻译的前提下，执行 **大规模、结构等价** 的语言迁移：

- **结构等价优先**：先完成模块、类、函数级映射，再落代码，避免架构漂移。
- **全资产覆盖**：不仅迁移代码，还覆盖配置、模板、资源文件，不漏文件。
- **YAML 状态持久化**：支持跨会话检查点，任务中断后可无损续跑。
- **严格禁用 mock 验证**：要求对齐原行为，禁止用占位实现掩盖问题。
- **人工门控决策**：遇到歧义设计时显式上抛给开发者，不做静默拍板。

**这件事为什么重要**：将约 3K 行 Python 智能体基础设施（并发模型、LLM 会话、流式解析、浏览器自动化、多平台机器人适配）迁移为惯用 Go，人工通常需要数天到数周；借助 `lang-migration-skill`，AI 可在受控流程下完成生产可用级复刻，并通过行为测试验证。

> 如果你也需要做跨语言迁移，可直接复用该技能包到你的项目： [suifei/lang-migration-skill](https://github.com/suifei/lang-migration-skill)。

---

## 快速开始

### 1. 构建

```powershell
# Windows（PowerShell）
git clone https://github.com/go-GenericAgent/go-GenericAgent.git
cd go-GenericAgent
go build -o go-GenericAgent.exe   ./cmd/go-GenericAgent
go build -o ga.exe         ./cmd/ga
go build -o hub.exe        ./cmd/hub
go build -o launch.exe     ./cmd/launch
go build -o desktoppet.exe ./cmd/desktoppet
go build -o skillsearch.exe ./cmd/skillsearch
go build -o ga_cli.exe     ./cmd/ga_cli
```

```bash
# Linux / macOS
git clone https://github.com/go-GenericAgent/go-GenericAgent.git
cd go-GenericAgent
go build -o go-GenericAgent    ./cmd/go-GenericAgent
go build -o ga          ./cmd/ga
go build -o hub         ./cmd/hub
go build -o launch      ./cmd/launch
go build -o desktoppet  ./cmd/desktoppet
go build -o skillsearch ./cmd/skillsearch
go build -o ga_cli      ./cmd/ga_cli
```

或一次性构建全部组件 (Windows Powershell)：

```bash
bun .\scripts\release\build-dist.js
```

Windows 下需要 cgo，采用的mingw64，此配置和安装可以要AI自行完成

```bash
// ─── CGO / ONNX Runtime 检测 ──────────────────────────────────────────────────
// CGO 仅在本机 windows-amd64 原生编译时启用（交叉编译不支持 CGO）。
// onnxruntime 路径优先读取环境变量 ORT_LIB_LOCATION，否则尝试默认安装路径。
const ORT_BASE_DEFAULT = 'C:\\devtools\\onnxruntime\\onnxruntime-win-x64-1.21.0';
const MINGW_BIN        = 'C:\\msys64\\mingw64\\bin';
```

### 2. 配置 API Key

```bash
cp mykey_template.json mykey.json
```

编辑 `mykey.json`，填写 **一个** LLM 会话配置。最简示例：

```json
{
  "native_oai_config": {
    "name": "gpt",
    "apikey": "sk-YOUR_OPENAI_KEY",
    "apibase": "https://api.openai.com/v1",
    "model": "gpt-5.4"
  }
}
```

完整字段说明见 `mykey_template.json`。

### 3. 运行

```bash
./go-GenericAgent            # 交互式智能体（终端 Chat UI）
./go-GenericAgent tui        # 终端 TUI 界面
./go-GenericAgent web        # Web conductor 界面（HTTP）
./hub                        # 服务管理器
```

---

## 使用场景与启动顺序

**唯一前置条件**：`mykey.json` 与 `go-GenericAgent` 二进制在同一目录（或设 `GA_CONFIG_DIR`）。其余服务互相独立，按需启动，没有强依赖顺序。

### 场景 1：个人本地对话（最简单）

```bash
./go-GenericAgent chat
```

无需提前启动任何服务，直接交互。`-i` 可做单次任务：

```bash
./go-GenericAgent chat -i "帮我总结这段代码"
```

### 场景 2：Web 界面对话

```bash
# 方式 A：一键启动（自动选端口，自动打开浏览器）
./launch

# 方式 B：手动指定端口
./go-GenericAgent conductor --port 8900
# 浏览器访问 http://localhost:8900
```

### 场景 3：长期挂机 + 多平台机器人

先在 `mykey.json` 填好对应平台的 token，再用 `hub` 统一管理：

```bash
# 启动指定服务（逗号分隔）
./hub --start frontends/conductor,frontends/telegram,reflect/scheduler

# 或全部启动
./hub --all
```

`hub` 监控子进程、打印带前缀的日志，Ctrl-C 统一关闭所有子进程。

### 场景 4：嵌入 IDE / VS Code（ACP 协议）

由 IDE 插件自动拉起，无需手动启动：

```bash
./go-GenericAgent acp -n 0    # JSON-RPC 2.0 over stdio
```

### 场景 5：自治定时任务

```bash
./go-GenericAgent reflect -m scheduler      # 定时调度
./go-GenericAgent reflect -m autonomous     # 自主运行
./go-GenericAgent reflect -m goal_mode      # 目标模式
./go-GenericAgent reflect -m team_worker    # 团队协作模式
```

### 启动路径速查

```
配置（一次性）：./go-GenericAgent configure  →  生成 mykey.json
       │
       ├─ 命令行对话        →  ./go-GenericAgent chat
       ├─ Web 浏览器        →  ./launch  或  ./go-GenericAgent conductor
       ├─ 多服务挂机        →  ./hub --start / --all
       ├─ 机器人集成         →  ./hub --start frontends/tg  （需 mykey.json 含 token）
       ├─ 定时/自治         →  ./go-GenericAgent reflect -m scheduler|autonomous|goal_mode
       └─ IDE 集成          →  ./go-GenericAgent acp  （由插件拉起）
```

---

## 二进制程序

| 程序名 | 入口路径 | 说明 |
|--------|----------|------|
| `go-GenericAgent` | `cmd/go-GenericAgent/` | 主程序，包含全部子命令 |
| `ga` | `cmd/ga/` | 兼容旧版的命令分发器（镜像 `ga` CLI） |
| `hub` | `cmd/hub/` | 服务管理器，统一启动/停止各前端服务 |
| `launch` | `cmd/launch/` | 一键启动器：自动选端口并打开浏览器 |
| `desktoppet` | `cmd/desktoppet/` | 桌面宠物程序，提供 HTTP 控制 API |
| `skillsearch` | `cmd/skillsearch/` | Skill 搜索引擎 CLI 客户端 |
| `ga_cli` | `cmd/ga_cli/` | 极简 CLI 分发器（flag 风格，无 cobra） |

### `go-GenericAgent` 子命令

```
go-GenericAgent              交互式智能体（默认）
go-GenericAgent tui          终端 UI（bubbletea）
go-GenericAgent web          Web conductor（SSE + HTML）
go-GenericAgent tg           Telegram bot
go-GenericAgent feishu       飞书（Lark）bot
go-GenericAgent discord      Discord bot
go-GenericAgent dingtalk     DingTalk bot
go-GenericAgent wecom        WeCom bot
go-GenericAgent qq           QQ bot
go-GenericAgent acp          ACP 桥接（Codeg 集成）
go-GenericAgent reflect      自治反思循环
go-GenericAgent configure    交互式密钥配置向导
```

### `ga` 子命令

```
ga chat / ga web / ga tui / ga hub / ga configure / ga tg / ga feishu
ga discord / ga dingtalk / ga wecom / ga qq / ga acp / ga reflect
ga status   显示正在运行的 agent 进程
ga update   从 origin/main 拉取并更新
ga list     显示全部命令
```

---

## 会话类型

`mykey.json` 中的 key 决定使用哪一种 LLM 后端。key 名称会编码会话类型：

| Key 名称包含 | 会话类型 | 工具协议 |
|--------------|----------|----------|
| `native` + `claude` | `NativeClaudeSession` | API 原生工具字段 |
| `native` + `oai` | `NativeOAISession` | API 原生工具字段 |
| `mixin` | `MixinSession` | 故障转移封装 |
| `claude`（不含 `native`） | `ClaudeSession` | 文本协议（兼容） |
| `oai`（不含 `native`） | `LLMSession` | 文本协议（兼容） |

**推荐**：优先使用 `native_claude_config` 或 `native_oai_config`。文本协议会话仅用于兼容场景。

### Mixin 故障转移

```json
{
  "native_claude_config": { "name": "claude", "apikey": "...", "apibase": "...", "model": "..." },
  "native_oai_config":    { "name": "gpt",    "apikey": "...", "apibase": "...", "model": "..." },
  "mixin_config": {
    "llm_nos": ["claude", "gpt"],
    "max_retries": 10,
    "base_delay": 0.5
  }
}
```

---

## 聊天平台集成

在 `mykey.json` 中加入以下字段即可启用对应机器人前端：

```json
{
  "tg_bot_token": "...",
  "tg_allowed_users": [123456789],

  "feishu_app_id": "cli_...",
  "feishu_app_secret": "...",

  "discord_token": "...",
  "discord_channel_id": 0,

  "dingtalk_client_id": "...",
  "dingtalk_client_secret": "...",

  "wecom_corp_id": "...",
  "wecom_agent_id": 0,
  "wecom_secret": "...",

  "qq_appid": "...",
  "qq_secret": "..."
}
```

---

## 可选：Langfuse 可观测性

在 `mykey.json` 中加入以下配置，可自动追踪每次工具调用与 LLM 生成：

```json
{
  "langfuse_config": {
    "public_key": "pk-lf-...",
    "secret_key": "sk-lf-...",
    "host": "https://cloud.langfuse.com"
  }
}
```

检测到配置后，插件会在启动时自动激活，无需修改代码。

---

## 运行时 REPL 命令

在交互式会话中，以 `/` 前缀输入命令：

```
/session.temperature=0.3
/session.reasoning_effort=high
/session.thinking_type=adaptive
/session.max_tokens=16384
/session.thinking_budget_tokens=32768
/help
/exit
```

---

## Agent 核心架构与长任务设计

本章节回答三个问题：agent 的工作原理是什么？它如何在 ~32k token 的上下文窗口内完成几百轮迭代的长任务？任务状态和记忆如何在会话之间传递而不丢失？

### 整体运行模型

```
                    ┌─────────────────────────────────────────┐
 任务投递           │            GenericAgent                  │
 PutTask(query) ──▶│  taskQueue chan TaskRequest               │
                    │         │                                 │
                    │         ▼                                 │
                    │   Run() goroutine                         │
                    │   ┌────────────────────────────────────┐ │
                    │   │  agent_runner_loop(max_turns=70)   │ │
                    │   │                                    │ │
                    │   │  每轮：                            │ │
                    │   │  1. LLMClient.Chat(messages, tools)│ │
                    │   │  2. 解析 tool_calls                │ │
                    │   │  3. handler.Dispatch(tool, args)   │ │
                    │   │  4. 收集 tool_results              │ │
                    │   │  5. _get_anchor_prompt()           │ │◀── 核心
                    │   │  6. messages = [新的 user 消息]   │ │
                    │   └────────────────────────────────────┘ │
                    │         │                                 │
                    │         ▼ TaskResult{Done/Next}           │
                    └─────────────────────────────────────────┘
                              │
                    输出 channel ──▶ 调用方(REPL/Web/Bot/ACP)
```

**关键设计**：每轮循环结束时 `messages` 被重置为**仅含一条新 user 消息**（工具结果 + 重建上下文），而不是追加到历史中。完整的对话历史由 LLM 客户端（`NativeClaudeSession` / `NativeOAISession`）在 backend 内部维护〔FACT｜genericagent/agentmain.py:151〕。

---

### 上下文窗口管理：`_get_anchor_prompt()`

这是整个长任务能力的核心机制〔FACT｜genericagent/ga.py:535〕。每次工具调用返回后，下一轮的 `user` 消息不是空的，而是包含**完整的重建上下文**：

```
### [WORKING MEMORY]
<earlier_context>
  [USER]: 任务描述（永远保留）
  [Agent]（47 turns）          ← 早期 agent 动作被折叠为计数
  [USER]: 中途用户指令（保留）
  [Agent]（12 turns）
</earlier_context>
<history>
  [USER]: 最近用户输入         ← 最近 30 条 history_info 完整保留
  [Agent] 读取了配置文件
  [Agent] 执行了构建脚本，exit 0
  ...
</history>
Current turn: 58

<key_info>
  目标：完成 X 功能
  当前状态：Y 模块已完成，Z 模块待处理
  关键约束：需要先执行 A 再执行 B
</key_info>
```

`_fold_earlier()` 的折叠逻辑〔FACT｜genericagent/ga.py:582〕：
- `[USER]` 行：**永远完整保留**（用户意图不可丢弃）
- `[Agent]` 行：早期连续 agent 动作折叠为 `[Agent]（N turns）`，仅保留最后一条摘要

这使得即使任务已执行数百轮，注入到每轮提示的历史摘要也控制在可预测的 token 范围内。

---

### 三层记忆架构

```
 L0  memory_management_sop.md  ─── 记忆操作规程（agent 读取后按 SOP 更新记忆）
  │
  ├── L1  系统提示 + working checkpoint（会话内）
  │       sys_prompt.txt  +  key_info（每轮注入）
  │       生命周期：单次 agent_runner_loop 内
  │
  ├── L2  global_mem.txt / global_mem_insight.txt（跨会话持久）
  │       路径：memory/global_mem.txt
  │       注入时机：每次 get_system_prompt() + 每隔 10 轮重注入
  │       内容：环境事实、用户偏好、验证过的路径/凭证
  │
  └── L3  memory/*.md SOP 文件（长期过程知识）
          按需 file_read 读取
          内容：复杂任务 SOP、关键坑点、前置条件
```

**L2 注入频率**〔FACT｜genericagent/ga.py:565〕：

| 轮次条件 | 触发动作 |
|---------|---------|
| 每次任务开始 | 系统提示携带 L2 全局记忆 |
| 每 10 轮 | 向 next_prompt 重注入 `get_global_memory()` |
| agent 调用 `file_read(memory/*)` | 额外提示"若决定按 SOP 执行，先 update working memory" |

---

### Working Checkpoint：跨会话状态传递

这是"不丢失超大轮次任务核心状态"的关键机制。

#### 会话内：`update_working_checkpoint` 工具

当 agent 判断当前任务状态需要记录时，主动调用此工具〔FACT｜genericagent/ga.py:435〕：

```json
{
  "tool": "update_working_checkpoint",
  "args": {
    "key_info": "目标：重构 X 模块\n当前：已完成 A/B，下步 C\n约束：必须保持 API 兼容",
    "related_sop": "memory/refactor_sop.md"
  }
}
```

存储在 `handler.working['key_info']`，之后每轮都通过 `_get_anchor_prompt()` 自动注入。

#### 跨任务/会话：key_info 继承

当用户发起新任务时，`GenericAgent.run()` 创建新的 handler，但**检查前一个 handler 是否有 key_info**，如有则继承〔FACT｜genericagent/agentmain.py:143〕：

```go
// Go 等价逻辑（internal/agent/agent.go）
if prev.Working["key_info"] != "" {
    newHandler.Working["key_info"] = cleanedKeyInfo
    newHandler.Working["passed_sessions"] = prevPassedSessions + 1
    // 并附加提示："此为 N 个对话前设置的 key_info，若已在新任务，先更新或清除"
}
```

`passed_sessions` 计数器告知 agent 这段记忆已经"老化"了多少轮，让 agent 自行判断是否还有效。

#### 长期固化：`start_long_term_update` 工具

任务完成后，若 agent 判断有值得保留的信息，调用此工具触发记忆结算流程：

```
start_long_term_update
  → 读取 memory/memory_management_sop.md（L0）
  → 按 SOP 判断信息类型：
      环境事实（路径/配置/凭证）→ file_patch 更新 global_mem.txt (L2)
      复杂任务经验（坑点/步骤）  → 写入/更新 memory/xxx_sop.md (L3)
  → 禁止写入：临时变量、推理过程、未验证信息、通用常识
```

---

### Token 压力调控机制

agent_runner_loop 内置多个压力调控点，防止 agent 陷入无效循环〔FACT｜genericagent/ga.py:558〕：

```
每 7 轮   → next_prompt 注入警告："禁止无效重试，若无进展切换策略"
每 10 轮  → client.last_tools = ''（重置工具描述缓存，防退化）
           → 重注入全局记忆（确保 L2 始终可见）
每 65 轮  → 强制 next_prompt："必须 ask_user 汇报进度，不允许继续重试"
Plan模式  → 每 5 轮 file_read(plan.md)，确认当前步骤
           → 90 轮上限：强制 ask_user
```

**工具描述缓存重置的原因**：LLM 在长对话后对早期注入的工具定义理解会退化（上下文干扰），每 10 轮清空缓存，强制 LLM 重新关注工具 schema。

---

### 单次 agent_runner_loop 的完整流程

```mermaid
flowchart TD
    A[用户任务 PutTask] --> B[创建 Handler\n继承上一个 key_info]
    B --> C[构建系统提示\nL2全局记忆 + 今日日期]
    C --> D{turn < max_turns}
    D -->|否| Z[MAX_TURNS_EXCEEDED]
    D -->|是| E[LLMClient.Chat\n发送 messages + tools]
    E --> F{有 tool_calls?}
    F -->|否| G[dispatch no_tool\n检测空响应/大代码块拦截]
    F -->|是| H[逐个 dispatch 工具\n执行 code_run/file_read/...\n流式 yield 输出]
    G --> I{next_prompt 为空?}
    H --> I
    I -->|是| J[CURRENT_TASK_DONE]
    I -->|否| K[turn_end_callback\n提取 summary 到 history_info\n每7/10/65轮插入警告\n检查注入文件 _intervene/_keyinfo]
    K --> L[_get_anchor_prompt\n折叠历史 + key_info + related_sop]
    L --> M[messages = 新 user 消息\n含 tool_results + 重建上下文]
    M --> D
    J --> N[handler.history_info\n保存到 agent.history]
    N --> O{agent 认为有价值信息?}
    O -->|是| P[start_long_term_update\n结算 L2/L3 记忆]
    O -->|否| Q[任务结束\nTaskResult Done]
    P --> Q
```

---

### 为什么不用传统记忆压缩（summarization）

传统做法是用另一个 LLM 调用来"总结"历史，GenericAgent 选择了不同的路径：

| 方案 | 风险 | GenericAgent 的选择 |
|------|------|-------------------|
| LLM 总结历史 | 总结本身消耗 token，且可能遗漏细节 | 不依赖总结 |
| 维护完整消息历史 | 超长任务必然超窗口 | LLM 客户端内部维护，框架层不感知 |
| 每轮重建上下文 | 每轮注入代价固定可控 | **✓ 选此方案** |

框架的核心假设：**重建上下文的代价（固定大小）远小于让 LLM 从零推理任务状态的代价**。agent 的 `history_info` 是一个紧凑的事件日志（每条 ≤ 80 字符），不是完整对话，因此注入 30 条约占 ~2400 字符，可接受。

---

## cmd 模块详解

本章节从**功能原理、执行方法、架构、功能点**四个维度，对 `cmd/` 目录下的每个可执行程序做完整说明。

### 整体架构

```
                         ┌──── 用户接入层 ────────────────────────────────┐
                         │                                                │
     go-GenericAgent            ga          hub        launch   desktoppet ga_cli│
     (主程序)           (快捷入口)  (服务管家)  (一键启动) (桌面宠物)(CLI分发)│
         │               │           │            │                       │
         └───────────────┴─────┬─────┘            │                       │
                               │                  │                       │
                 ┌─────────────▼──────────────┐   │                       │
                 │     internal/agent          │◄──┘                       │
                 │     GenericAgent            │                           │
                 │  ┌──────────────────────┐  │                           │
                 │  │ taskQueue (chan)      │  │                           │
                 │  │ PutTask()            │  │                           │
                 │  │ Run() goroutine      │  │                           │
                 │  └──────────────────────┘  │                           │
                 └──────────┬─────────────────┘                           │
                            │                                             │
         ┌──────────────────┼───────────────────────────┐                │
         │                  │                           │                │
         ▼                  ▼                           ▼                │
 internal/llm      internal/frontends          internal/memory/          │
 (LLM会话类型)     conductor / acp / tui        skillsearch              ◄┘
 NativeClaudeSession bots (tg/fs/dc/qq...)      (skill API 客户端)
 NativeOAISession  HTTP+WS / JSON-RPC
 MixinSession
```

**关键数据流**（以 `go-GenericAgent chat` 为例）：

```
用户输入
  → main.go:runInteractive()
  → agent.PutTask(query) → TaskRequest{} → taskQueue chan
  → agent.Run() goroutine → loop.RunLoop() → LLMClient.AskNative()
  → 流式 chunk → TaskResult{Next} → 调用方 stdout
  → 完整回复 → TaskResult{Done} → REPL 显示
```

---

### `go-GenericAgent` — 主程序

**入口**：`cmd/go-GenericAgent/main.go`　　**框架**：[cobra](https://github.com/spf13/cobra)

#### 功能原理

`go-GenericAgent` 是整个框架的核心二进制。每次启动一个子命令时，程序通过 `agent.NewGenericAgent()` 创建智能体实例并在 goroutine 中调用 `a.Run()`（任务循环），然后通过 `PutTask()` 向任务队列投递请求，结果通过 channel 异步返回。

**任务队列机制**：
```go
// PutTask 将任务投递到 taskQueue，返回一个结果 channel
out := a.PutTask(query, "user", nil)
for result := range out {
    if result.Done != "" { /* 完成 */ }
    if result.Next != "" { /* 流式中间块 */ }
}
```

#### 子命令一览

| 子命令 | 功能 | 关键标志 |
|--------|------|---------|
| `chat` (默认) | 交互对话 / 单次任务 | `-n`(LLM索引) `-i`(单次输入) `-v`(详细) `--en`(英文) |
| `task <IODIR>` | 文件 I/O 任务模式 | `-n` `-v` `--en` |
| `list-llms` | 列出 mykey.json 中所有 LLM 配置 | — |
| `conductor` | HTTP+WebSocket 服务器 | `--host`(默认127.0.0.1) `--port`(默认8900) `--en` |
| `acp` | ACP JSON-RPC over stdio | `-n` |
| `fast-ask <cfg> <prompt>` | 单轮无历史 LLM 直连 | — |
| `tui` | Bubble Tea 终端界面 | `-n` |
| `tg` | Telegram 机器人 | `-n` |
| `feishu` | 飞书机器人 | `-n` |
| `discord` | Discord 机器人 | `-n` |
| `dingtalk` | 钉钉机器人 | `-n` |
| `wecom` | 企业微信机器人 | `-n` |
| `qq` | QQ 官方机器人 | `-n` |
| `reflect` | 自治反思模块 | `-m`(模块名) `-n` `--args key=value` |
| `configure` | 交互式配置向导 | — |

#### 执行方法

```bash
# 交互对话（最常用）
./go-GenericAgent chat

# 单次任务输出
./go-GenericAgent chat -i "请总结这段代码" -v

# 指定 LLM（mykey.json 中的第2个配置）
./go-GenericAgent chat -n 1

# 文件 I/O 任务（IODIR 目录内读取 input.txt，写出 output.txt）
./go-GenericAgent task ./myiodir

# 查看所有 LLM 配置
./go-GenericAgent list-llms

# 启动 Web 界面
./go-GenericAgent conductor --port 9000

# 单轮直接问 LLM（不走 agent 工具循环）
./go-GenericAgent fast-ask native_claude_config "解释什么是协程"

# 运行调度器反思模块
./go-GenericAgent reflect -m scheduler

# 运行目标模式
./go-GenericAgent reflect -m goal_mode --args goal_state=/tmp/goals.json
```

#### REPL 内置命令

在 `chat` 交互模式下，以 `/` 前缀输入运行时命令：

| 命令 | 作用 |
|------|------|
| `/llm N` | 切换到第 N 号 LLM |
| `/llms` | 列出所有 LLM 并标记当前 |
| `/abort` | 中止正在运行的任务 |
| `/quit` / `/exit` | 退出程序 |
| `/session.temperature=0.3` | 调整采样温度 |
| `/session.reasoning_effort=high` | 调整推理强度 |
| `/session.max_tokens=16384` | 调整最大生成长度 |
| `/help` | 显示帮助 |

#### `conductor` 子命令详解

`go-GenericAgent conductor` 启动 HTTP + WebSocket 服务器，向浏览器暴露完整的智能体接口。

**HTTP 路由表**〔FACT｜internal/frontends/conductor/conductor.go:113〕：

| 路由 | 方法 | 说明 |
|------|------|------|
| `/` | GET | 返回内嵌的 `conductor.html` Web 界面 |
| `/readme` | GET | 返回项目 README 内容 |
| `/subagent` | POST/GET | 创建/列出子智能体 |
| `/subagent/{id}` | GET/DELETE | 查询/中止指定子智能体 |
| `/chat` | POST | 单次 chat 消息，返回流式 SSE |
| `/ws` | WS | WebSocket 双向实时通道 |

**子智能体生命周期**：
```
POST /subagent {prompt} → 分配唯一 ID，创建 GenericAgent 实例，异步运行
GET  /subagent/{id}    → 查询 {status, reply, last_done}
DELETE /subagent/{id}  → 调用 agent.Abort()，状态变为 "aborted"
```

#### `acp` 子命令详解

`go-GenericAgent acp` 通过 **stdio** 实现 JSON-RPC 2.0 协议，供 VS Code 插件（Copilot Agent 等）调用。

**支持的方法**〔FACT｜internal/frontends/acp/bridge.go〕：

| 方法 | 说明 |
|------|------|
| `initialize` | 握手，返回 `{protocol_version, name}` |
| `session/new` | 创建新会话（需要 `cwd` 参数） |
| `session/close` | 关闭会话并释放 GenericAgent |
| `prompts/run` | 投递任务，流式返回 `session/update` 通知 |
| 其他 | 返回 `-32601 Method not found` |

---

### `ga` — 快捷命令入口

**入口**：`cmd/ga/main.go`　　**框架**：cobra

#### 功能原理

`ga` 是对 `go-GenericAgent` 命令的**代理转发层**，镜像 Python 版 `ga_cli/cli.py` 的行为。所有子命令都通过 `exec.Command(go-GenericAgent, ...)` 或 `exec.Command(hub, ...)` 将调用透传给对应的主程序。

**二进制查找策略**：先在自身所在目录查找，找不到则 fallback 到 `$PATH`。

#### 子命令映射

| `ga` 命令 | 等价于 |
|-----------|--------|
| `ga cli` | `go-GenericAgent chat` |
| `ga web` | `go-GenericAgent conductor` |
| `ga tui` | `go-GenericAgent tui` |
| `ga hub` | `hub` 二进制 |
| `ga configure` | `go-GenericAgent configure` |
| `ga tg` | `go-GenericAgent tg` |
| `ga feishu` | `go-GenericAgent feishu` |
| `ga discord` | `go-GenericAgent discord` |
| `ga dingtalk` | `go-GenericAgent dingtalk` |
| `ga wecom` | `go-GenericAgent wecom` |
| `ga qq` | `go-GenericAgent qq` |
| `ga acp` | `go-GenericAgent acp` |
| `ga reflect` | `go-GenericAgent reflect` |
| `ga status` | 内置：检查 go-GenericAgent 进程是否在运行 |
| `ga update` | 内置：`git pull` + `go build` |
| `ga list` | 内置：列出所有可用命令 |

#### 执行方法

```bash
ga cli                   # 最轻量的对话方式
ga web                   # 启动 Web 界面
ga status                # 检查是否有 go-GenericAgent 进程运行
ga update                # 拉取最新代码并重新编译
ga list                  # 列出所有命令
```

---

### `hub` — 服务管家

**入口**：`cmd/hub/main.go`　　**框架**：Go 标准库 (`os/exec`, `sync`)

#### 功能原理

`hub` 是一个**进程管理器**，负责统一启动/停止所有后台服务（reflect 模块 + 各平台 bot）。每个服务以 `exec.Command(go-GenericAgent, ...)` 作为子进程运行，stdout/stderr 通过 `io.Pipe` 捕获后附带服务名前缀打印，同时保留最近 500 行日志缓冲〔FACT｜cmd/hub/main.go〕。

**内置服务清单**：

| 服务名 | 启动命令 |
|--------|---------|
| `reflect/scheduler` | `go-GenericAgent reflect -m scheduler` |
| `reflect/autonomous` | `go-GenericAgent reflect -m autonomous` |
| `reflect/goal_mode` | `go-GenericAgent reflect -m goal_mode` |
| `reflect/team_worker` | `go-GenericAgent reflect -m team_worker` |
| `frontends/telegram` | `go-GenericAgent tg` |
| `frontends/feishu` | `go-GenericAgent feishu` |
| `frontends/discord` | `go-GenericAgent discord` |
| `frontends/dingtalk` | `go-GenericAgent dingtalk` |
| `frontends/wecom` | `go-GenericAgent wecom` |
| `frontends/qq` | `go-GenericAgent qq` |
| `frontends/conductor` | `go-GenericAgent conductor` |
| `frontends/acp` | `go-GenericAgent acp` |

#### 命令行标志

| 标志 | 说明 |
|------|------|
| `--list` | 列出所有可用服务名称后退出 |
| `--start <svc1,svc2>` | 直接启动指定服务（逗号分隔） |
| `--all` | 启动所有内置服务 |
| _(无参数)_ | 交互模式：逐一显示服务，按 Enter 切换启停 |

#### 执行方法

```bash
hub --list                                     # 查看所有服务
hub --start frontends/conductor                # 仅启动 web 前端
hub --start reflect/scheduler,frontends/tg     # 启动多个服务
hub --all                                      # 启动全部服务
hub                                            # 交互模式（逐行选择）
```

**信号处理**：收到 `SIGINT`/`SIGTERM` 时，向所有子进程发送 `SIGTERM` 并等待退出。

---

### `launch` — 一键启动器

**入口**：`cmd/launch/main.go`　　**框架**：Go 标准库 (`flag`, `net/http`)

#### 功能原理

`launch` 的设计目标是"双击即用"：自动选端口、拉起 conductor 服务器、等待其就绪、调用系统默认浏览器打开界面，同时可选地启动 bot 子进程。程序阻塞直到收到 Ctrl-C，然后 Kill 全部子进程。

**端口选取**：若 `--port 0`（默认），从 18501–18599 范围随机抽取，找到可绑定的空闲端口〔FACT｜cmd/launch/main.go〕。

**就绪检测**：每 200 ms 发一次 `GET http://<host>:<port>/`，最多等待 5 秒。

#### 命令行标志

| 标志 | 类型 | 默认 | 说明 |
|------|------|------|------|
| `-port` | int | 0 (自动) | conductor 监听端口 |
| `-host` | string | `127.0.0.1` | conductor 监听地址 |
| `-llm` | int | 0 | LLM 索引 |
| `-tg` | bool | false | 同时启动 Telegram bot |
| `-feishu` | bool | false | 同时启动飞书 bot |
| `-discord` | bool | false | 同时启动 Discord bot |
| `-wechat` | bool | false | 同时启动微信 bot |
| `-wecom` | bool | false | 同时启动企业微信 bot |
| `-dingtalk` | bool | false | 同时启动钉钉 bot |
| `-qq` | bool | false | 同时启动 QQ bot |
| `-sched` | bool | false | 同时启动定时任务调度器 |

> **注意**：`launch` 使用 Go 标准 `flag` 包（单横线），而非 cobra（双横线）。

#### 执行方法

```bash
launch                        # 自动选端口，打开浏览器
launch -port 9000             # 固定端口
launch -tg -feishu            # 启动时顺带拉起 bot
launch -host 0.0.0.0 -port 8080  # 对外暴露
```

---

### `desktoppet` — 桌面宠物

**入口**：`cmd/desktoppet/main.go`　　**框架**：`flag` + `internal/frontends/desktoppet`

#### 功能原理

`desktoppet` 渲染一个透明背景的动画精灵（像素风格皮肤），固定在桌面角落。皮肤由精灵帧图（PNG 序列）和配置 JSON 描述动画状态机（idle / walk / run / sprint）。同时启动一个内嵌 HTTP 控制服务器，供其他程序（如 agent 工具）触发动画状态切换或显示气泡文字。

#### 命令行标志

| 标志 | 类型 | 默认 | 说明 |
|------|------|------|------|
| `-skin` | string | 自动（首个可用） | 皮肤名称（对应 skins/ 子目录） |
| `-scale` | int | 3 | 像素缩放倍率 |
| `-port` | int | 41983 | HTTP 控制端口 |
| `-skins-dir` | string | 自动 | 自定义皮肤目录路径 |

#### HTTP 控制 API〔FACT｜cmd/desktoppet/main.go〕

| 请求 | 说明 |
|------|------|
| `GET /?state=idle` | 切换动画状态（idle/walk/run/sprint） |
| `GET /?msg=hello` | 显示气泡文字 3 秒 |
| `POST / <body>` | 将请求体内容作为气泡文字显示 |

#### 执行方法

```bash
desktoppet                        # 默认皮肤，3× 缩放
desktoppet -skin glube -scale 4   # 指定皮肤和缩放
desktoppet -port 12345            # 自定义控制端口

# 让桌面宠物说话
curl "http://localhost:41983/?msg=任务完成！"
# 切换动画状态
curl "http://localhost:41983/?state=run"
```

---

### `skillsearch` — 技能搜索引擎

**入口**：`cmd/skillsearch/main.go`　　**框架**：`flag` + `internal/memory/skillsearch`

#### 功能原理

`skillsearch` 是技能索引服务的命令行客户端。它连接到中央 Skill API（默认 `http://www.fudankw.cn:58787`，可通过 `SKILL_SEARCH_API` 环境变量或 `--api-url` 覆盖），先检测本地运行环境（OS / Shell / 运行时），再将查询和环境信息一并发送给服务端进行语义匹配搜索。

**评分机制**：每个匹配结果包含 `relevance`（相关度）、`quality`（质量分 = clarity×0.3 + completeness×0.3 + actionability×0.4）和 `final_score`（综合分）。

#### 命令行标志

| 标志 | 类型 | 默认 | 说明 |
|------|------|------|------|
| `--top` | int | 10 | 返回结果数 |
| `--category` | string | — | 限定 skill 类别 |
| `--json` | bool | false | JSON 格式输出 |
| `--env` | bool | false | 仅显示检测到的环境信息 |
| `--stats` | bool | false | 显示索引统计（总数、类别） |
| `--api-url` | string | — | 指定 API 地址 |

#### 执行方法

```bash
skillsearch "如何做代码审查"              # 搜索 skill
skillsearch --top 5 "自动化测试"         # 只返回 5 条
skillsearch --json "数据库迁移"          # JSON 输出
skillsearch --stats                      # 查看索引统计
skillsearch --env                        # 查看当前环境检测结果
skillsearch --category devops "部署"     # 限定类别搜索
```

---

### `ga_cli` — CLI 分发器

**入口**：`cmd/ga_cli/main.go` → `internal/ga_cli/Main()`

#### 功能原理

`ga_cli` 是一个**精简命令注册表**，镜像 Python 版 `ga_cli/cli.py`。与 `ga` 不同，`ga_cli` 使用 `flag` 包而非 cobra，适合作为 shell alias 替代品。所有命令定义在 `internal/ga_cli/cli.go` 的 `commands` map 中，分为两类：

- **外部命令**：`cmd []string` 非 nil，通过 `exec.Command` 启动对应进程（`{PROJECT_DIR}` 占位符会被替换为二进制所在目录）
- **内置命令**：`internal: true`，直接在进程内执行（`status`、`update`、`list`）

#### 内置命令功能

| 命令 | 实现 | 说明 |
|------|------|------|
| `list` | `CmdList()` | 以表格格式列出所有注册命令（前端命令 + 内置命令分组） |
| `status` | `CmdStatus()` | 用 `tasklist`(Windows) / `pgrep`(Unix) 检测 go-GenericAgent 进程 |
| `update` | `CmdUpdate()` | 执行 `git pull` 后执行 `go build ./cmd/go-GenericAgent` |

#### 执行方法

```bash
ga_cli list               # 列出所有命令
ga_cli status             # 检查进程
ga_cli update             # 自动更新并编译
ga_cli cli                # 启动 CLI 对话
ga_cli hub                # 启动 Hub 管理器
```

---

## 项目结构

```
cmd/
  go-GenericAgent/       主程序入口（全部子命令）
  ga/                    旧版 ga CLI 分发器（cobra，代理到 go-GenericAgent）
  hub/                   Hub 服务管理器（进程监督）
  launch/                一键启动器（自动端口 + 浏览器）
  desktoppet/            桌面宠物（带 HTTP 控制 API）
  skillsearch/           Skill 搜索 CLI 客户端
  ga_cli/                极简 flag 风格 CLI 分发器
internal/
  agent/                 核心 agent 循环 + handler + 工具分发
  llm/                   LLM 会话类型（Claude、OAI、Mixin、Mux）
  loop/                  Agent runner 循环
  frontends/             各平台前端适配（tg、feishu、discord、dingtalk、wecom、qq、tui、web、acp）
  bbs/                   Agent BBS 协作模块
  configure/             交互式配置向导
  memory/                Memory 工具集（ADB UI、autonomous、keychain、procmem、skillsearch、ljqctrl）
  plugins/
    langfuse/            可选 Langfuse tracing 插件
  reflect/               自治反思循环（scheduler、goal mode、team worker）
  simphtml/              HTML 优化器 + DOM 差分引擎
  tmwebdriver/           Chrome WebSocket 桥接（基于 CDP 的浏览器控制）
assets/                  运行时配置（sys_prompt、tools_schema、memory 模板）
  tmwd_cdp_bridge/       浏览器自动化用 Chrome 扩展
```

---

## 运行要求

- Go 1.25+
- `mykey.json` 与二进制位于同一目录（或设置 `GA_CONFIG_DIR`）

运行时浏览器自动化（`tmwebdriver`）需要安装 Google Chrome，并以“开发者模式加载已解压扩展”的方式加载 `tmwd_cdp_bridge`。

---

## 测试

```bash
go test ./...
go test ./... -v -run TestSpecificFunction
```

当前行为测试覆盖：LLM 客户端逻辑、HTML 优化器、流式解析器、continue-block 解析器。

---

## 许可证

与 GenericAgent 上游保持一致： [LICENSE](LICENSE)
