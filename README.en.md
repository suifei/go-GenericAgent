# go-GenericAgent

[简体中文](README.md) | English

**go-GenericAgent** is a Go port of [GenericAgent](https://github.com/lsdefine/GenericAgent), a minimal self-evolving autonomous agent framework.

> **Status**: Production-equivalent migration is complete. See [MIGRATION_NOTES.md](MIGRATION_NOTES.md) for audit details, accepted gaps, and test evidence.

---

## AI-Driven Migration (Key Fact)

This repository was rewritten from Python to Go with the open-source skill:

- [suifei/lang-migration-skill](https://github.com/suifei/lang-migration-skill)

Why it matters:

- Structural equivalence first (module/class/function mapping before coding)
- Full asset coverage (code + configs + templates + resources)
- Persistent YAML checkpoints across sessions
- Strict no-mock verification policy
- Human-gated review on ambiguous decisions

This is practical and repeatable for real-world codebases, not only demos.

---

## Quick Start

### 1. Build

```powershell
# Windows (PowerShell)
git clone https://github.com/go-GenericAgent/go-GenericAgent.git
cd go-GenericAgent
go build -o go-GenericAgent.exe ./cmd/go-GenericAgent
go build -o ga.exe ./cmd/ga
go build -o hub.exe ./cmd/hub
go build -o launch.exe ./cmd/launch
go build -o desktoppet.exe ./cmd/desktoppet
go build -o skillsearch.exe ./cmd/skillsearch
go build -o ga_cli.exe ./cmd/ga_cli
```

```bash
# Linux / macOS
git clone https://github.com/go-GenericAgent/go-GenericAgent.git
cd go-GenericAgent
go build -o go-GenericAgent ./cmd/go-GenericAgent
go build -o ga ./cmd/ga
go build -o hub ./cmd/hub
go build -o launch ./cmd/launch
go build -o desktoppet ./cmd/desktoppet
go build -o skillsearch ./cmd/skillsearch
go build -o ga_cli ./cmd/ga_cli
```

Or build everything (Windows Powershell):

```bash
bun .\scripts\release\build-dist.js
```

Under Windows, cgo is required, and mingw64 is used. This configuration and installation can be automatically completed by AI

```bash
// ─── CGO / ONNX Runtime Detection ────────────────────────────────────────────
// CGO is only enabled during native compilation for windows-amd64 on this machine (cross-compilation does not support CGO).
// The onnxruntime path will first read the environment variable ORT_LIB_LOCATION, otherwise it will attempt to use the default installation path.
const ORT_BASE_DEFAULT = 'C:\\devtools\\onnxruntime\\onnxruntime-win-x64-1.21.0';
const MINGW_BIN        = 'C:\\msys64\\mingw64\\bin';
```

### 2. Configure API Key

```bash
cp mykey_template.json mykey.json
```

Edit `mykey.json` and fill one LLM config:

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

### 3. Run

```bash
./go-GenericAgent chat
./go-GenericAgent tui
./go-GenericAgent conductor --port 8900
./hub --list
```

---

## Typical Usage

### Local chat

```bash
./go-GenericAgent chat
./go-GenericAgent chat -i "Summarize this codebase"
```

### Web conductor

```bash
./launch
# or
./go-GenericAgent conductor --port 8900
```

### Multi-service daemon mode

```bash
./hub --start frontends/conductor,frontends/telegram,reflect/scheduler
# or
./hub --all
```

### IDE integration (ACP)

```bash
./go-GenericAgent acp -n 0
```

### Autonomous modes

```bash
./go-GenericAgent reflect -m scheduler
./go-GenericAgent reflect -m autonomous
./go-GenericAgent reflect -m goal_mode
./go-GenericAgent reflect -m team_worker
```

---

## Binaries

| Binary | Entry | Description |
|---|---|---|
| `go-GenericAgent` | `cmd/go-GenericAgent/` | Primary binary with all subcommands |
| `ga` | `cmd/ga/` | Legacy command dispatcher |
| `hub` | `cmd/hub/` | Multi-service process manager |
| `launch` | `cmd/launch/` | One-click web launcher |
| `desktoppet` | `cmd/desktoppet/` | Desktop pet + HTTP control |
| `skillsearch` | `cmd/skillsearch/` | Skill search CLI |
| `ga_cli` | `cmd/ga_cli/` | Minimal flag-based dispatcher |

---

## Session Types

`mykey.json` keys determine backend session type:

| Key pattern | Session type | Tool protocol |
|---|---|---|
| `native` + `claude` | `NativeClaudeSession` | Native API tool field |
| `native` + `oai` | `NativeOAISession` | Native API tool field |
| `mixin` | `MixinSession` | Failover wrapper |
| `claude` (without `native`) | `ClaudeSession` | Legacy text protocol |
| `oai` (without `native`) | `LLMSession` | Legacy text protocol |

Recommended: `native_claude_config` or `native_oai_config`.

---

## Project Structure

```text
cmd/
  go-GenericAgent/
  ga/
  hub/
  launch/
  desktoppet/
  skillsearch/
  ga_cli/
internal/
  agent/
  llm/
  loop/
  frontends/
  bbs/
  configure/
  memory/
  plugins/langfuse/
  reflect/
  simphtml/
  tmwebdriver/
assets/
  tmwd_cdp_bridge/
```

---

## Requirements

- Go 1.25+
- `mykey.json` in the same directory as the binary (or set `GA_CONFIG_DIR`)
- Chrome + unpacked `tmwd_cdp_bridge` extension for `tmwebdriver`

---

## Testing

```bash
go test ./...
go test ./... -v -run TestSpecificFunction
```

---

## Chinese Documentation

For full Chinese documentation and operational details, see:

- [README.zh-CN.md](README.zh-CN.md)

---

## License

Same as GenericAgent upstream: [LICENSE](../genericagent/LICENSE)
