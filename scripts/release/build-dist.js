#!/usr/bin/env node
/**
 * scripts/release/build-dist.js
 * go-GenericAgent 发布打包脚本 — 交叉编译 + 组装 dist 目录
 *
 * 用法：
 *   node scripts/release/build-dist.js [--os windows|linux|darwin] [--arch amd64|arm64] [--no-cross]
 *
 * 默认：构建全部目标平台 (windows-amd64 / linux-amd64 / darwin-amd64 / darwin-arm64)
 * --no-cross：只构建当前平台（适合本机快速打包）
 *
 * 输出目录结构：
 *   dist/
 *     windows-amd64/
 *       go-GenericAgent.exe  ga.exe  hub.exe  launch.exe  desktoppet.exe
 *       skillsearch.exe  ga_cli.exe
 *       mykey_template.json  README.md
 *       assets/   memory/   temp/
 *     linux-amd64/
 *       go-GenericAgent  ga  hub  launch  desktoppet  skillsearch  ga_cli
 *       ...
 *     darwin-amd64/ ...
 *     darwin-arm64/ ...
 *
 * 复制 dist/<platform>/ 到任意位置后，直接运行 ./go-GenericAgent 即可使用。
 */

'use strict';
const fs   = require('fs');
const path = require('path');
const { execSync, spawnSync } = require('child_process');

// ─── 路径解析 ──────────────────────────────────────────────────────────────────
const PROJECT_ROOT = path.resolve(__dirname, '../..');
const DIST_ROOT    = path.join(PROJECT_ROOT, 'dist');

// ─── 目标平台 ──────────────────────────────────────────────────────────────────
const ALL_TARGETS = [
  { goos: 'windows', goarch: 'amd64', ext: '.exe' },
  { goos: 'linux',   goarch: 'amd64', ext: ''      },
  { goos: 'darwin',  goarch: 'amd64', ext: ''      },
  { goos: 'darwin',  goarch: 'arm64', ext: ''      },
];

// ─── 需要编译的二进制 ──────────────────────────────────────────────────────────
const BINARIES = [
  'go-GenericAgent',
  'ga',
  'hub',
  'launch',
  'desktoppet',
  'skillsearch',
  'ga_cli',
];

// ─── 需要复制的 assets 文件 (相对于 PROJECT_ROOT) ───────────────────────────────
const ASSET_FILES = [
  'assets/sys_prompt.txt',
  'assets/sys_prompt_en.txt',
  'assets/tools_schema.json',
  'assets/tools_schema_cn.json',
  'assets/insight_fixed_structure.txt',
  'assets/insight_fixed_structure_en.txt',
  'assets/global_mem_insight_template.txt',
  'assets/global_mem_insight_template_en.txt',
  'assets/tool_usable_history.json',
];

// tmwd_cdp_bridge 整目录复制
const ASSET_DIRS = [
  { src: 'assets/tmwd_cdp_bridge', dst: 'assets/tmwd_cdp_bridge' },
  { src: 'memory',                 dst: 'memory'                 },
];

// 根目录文件
const ROOT_FILES = [
  'mykey_template.json',
  'README.md',
  'MIGRATION_NOTES.md',
];

// 空目录（运行时需要存在）
const EMPTY_DIRS = [
  'temp',
];

// ─── 参数解析 ──────────────────────────────────────────────────────────────────
const argv = process.argv.slice(2);
const noCross   = argv.includes('--no-cross');
const osFilter  = getArg('--os');
const archFilter = getArg('--arch');

function getArg(flag) {
  const idx = argv.indexOf(flag);
  return idx !== -1 && argv[idx + 1] ? argv[idx + 1] : null;
}

function selectTargets() {
  if (noCross) {
    const currentOS   = process.platform === 'win32' ? 'windows' : process.platform === 'darwin' ? 'darwin' : 'linux';
    const currentArch = process.arch === 'arm64' ? 'arm64' : 'amd64';
    return ALL_TARGETS.filter(t => t.goos === currentOS && t.goarch === currentArch);
  }
  return ALL_TARGETS.filter(t =>
    (!osFilter   || t.goos   === osFilter)   &&
    (!archFilter || t.goarch === archFilter)
  );
}

// ─── 工具函数 ──────────────────────────────────────────────────────────────────
function ensureDir(dir) {
  fs.mkdirSync(dir, { recursive: true });
}

function copyFile(src, dst) {
  ensureDir(path.dirname(dst));
  fs.copyFileSync(src, dst);
}

function copyDir(src, dst) {
  if (!fs.existsSync(src)) {
    console.warn(`  [skip] 目录不存在: ${src}`);
    return;
  }
  ensureDir(dst);
  for (const entry of fs.readdirSync(src, { withFileTypes: true })) {
    const s = path.join(src, entry.name);
    const d = path.join(dst, entry.name);
    if (entry.isDirectory()) copyDir(s, d);
    else fs.copyFileSync(s, d);
  }
}

function run(cmd, env = {}) {
  console.log(`  $ ${cmd}`);
  const result = spawnSync(cmd, { shell: true, cwd: PROJECT_ROOT, env: { ...process.env, ...env }, encoding: 'utf8' });
  if (result.status !== 0) {
    console.error(result.stderr || result.stdout || '（无输出）');
    throw new Error(`命令失败 (exit ${result.status}): ${cmd}`);
  }
  return result.stdout.trim();
}

function platformDir(target) {
  return `${target.goos}-${target.goarch}`;
}

// ─── 版本号 ───────────────────────────────────────────────────────────────────
function getVersion() {
  try {
    const tag = execSync('git describe --tags --abbrev=0 2>/dev/null', { cwd: PROJECT_ROOT, encoding: 'utf8' }).trim();
    if (tag) return tag;
  } catch {}
  try {
    const sha = execSync('git rev-parse --short HEAD 2>/dev/null', { cwd: PROJECT_ROOT, encoding: 'utf8' }).trim();
    const date = new Date().toISOString().slice(0, 10).replace(/-/g, '');
    return `dev-${date}-${sha}`;
  } catch {}
  return `dev-${new Date().toISOString().slice(0, 10).replace(/-/g, '')}`;
}

// ─── CGO / ONNX Runtime 检测 ──────────────────────────────────────────────────
// CGO 仅在本机 windows-amd64 原生编译时启用（交叉编译不支持 CGO）。
// onnxruntime 路径优先读取环境变量 ORT_LIB_LOCATION，否则尝试默认安装路径。
const ORT_BASE_DEFAULT = 'C:\\devtools\\onnxruntime\\onnxruntime-win-x64-1.21.0';
const MINGW_BIN        = 'C:\\msys64\\mingw64\\bin';

function detectOrtBase() {
  const loc = process.env.ORT_LIB_LOCATION; // 允许外部覆盖
  if (loc) {
    // ORT_LIB_LOCATION 通常指向 lib 子目录，向上一级取 base
    const base = loc.endsWith('\\lib') || loc.endsWith('/lib') ? loc.replace(/[/\\]lib$/, '') : loc;
    if (fs.existsSync(path.join(base, 'lib', 'onnxruntime.dll'))) return base;
  }
  if (fs.existsSync(path.join(ORT_BASE_DEFAULT, 'lib', 'onnxruntime.dll'))) return ORT_BASE_DEFAULT;
  return null;
}

/**
 * 返回给定编译目标的 CGO 配置。
 * @returns {{ env: object, tags: string, ortDll: string|null }}
 */
function getCGOConfig(target) {
  // 只有在当前机器是 Windows 且编译目标也是 windows-amd64 时才启用 CGO
  if (process.platform !== 'win32' || target.goos !== 'windows' || target.goarch !== 'amd64') {
    return { env: { CGO_ENABLED: '0' }, tags: '', ortDll: null };
  }
  const ortBase = detectOrtBase();
  if (!ortBase) {
    console.warn('  [cgo] onnxruntime.dll 未找到，uidetect 将以 stub 模式编译');
    return { env: { CGO_ENABLED: '0' }, tags: '', ortDll: null };
  }
  const gccOk = fs.existsSync(path.join(MINGW_BIN, 'gcc.exe'));
  if (!gccOk) {
    console.warn(`  [cgo] MinGW gcc 未找到 (${MINGW_BIN})，uidetect 将以 stub 模式编译`);
    return { env: { CGO_ENABLED: '0' }, tags: '', ortDll: null };
  }
  const ortDll = path.join(ortBase, 'lib', 'onnxruntime.dll');
  console.log(`  [cgo] CGO 已启用，ORT = ${ortBase}`);
  return {
    env: {
      CGO_ENABLED: '1',
      CGO_CFLAGS:  `-I${ortBase}\\include`,
      CGO_LDFLAGS: `-L${ortBase}\\lib -lonnxruntime`,
      PATH:        `${MINGW_BIN};${process.env.PATH}`,
    },
    tags:   '-tags cgo',
    ortDll,
  };
}


function buildTarget(target, version) {
  const { goos, goarch, ext } = target;
  const dir = path.join(DIST_ROOT, platformDir(target));
  console.log(`\n▶  构建 ${goos}/${goarch} → dist/${platformDir(target)}/`);
  ensureDir(dir);

  const ldflags = `-s -w -X main.Version=${version}`;
  const cgo = getCGOConfig(target);
  const baseEnv = { GOOS: goos, GOARCH: goarch, ...cgo.env };

  for (const bin of BINARIES) {
    const outName = bin + ext;
    const outPath = path.join(dir, outName);
    const cmd = `go build ${cgo.tags} -ldflags="${ldflags}" -o "${outPath}" ./cmd/${bin}/`;
    try {
      run(cmd, baseEnv);
      console.log(`  [✓] ${outName}`);
    } catch (e) {
      console.error(`  [✗] ${outName}: ${e.message}`);
      // 继续其他二进制，不中断整体构建
    }
  }

  // CGO 构建时把 onnxruntime.dll 复制到输出目录
  if (cgo.ortDll) {
    const dst = path.join(dir, 'onnxruntime.dll');
    try {
      fs.copyFileSync(cgo.ortDll, dst);
      console.log(`  [✓] onnxruntime.dll`);
    } catch (e) {
      console.warn(`  [skip] onnxruntime.dll 复制失败: ${e.message}`);
    }
  }
}

// ─── 复制资源到目标目录 ───────────────────────────────────────────────────────
function copyAssets(target, version) {
  const dir = path.join(DIST_ROOT, platformDir(target));
  console.log(`  复制 assets...`);

  // 单个 asset 文件
  for (const rel of ASSET_FILES) {
    const src = path.join(PROJECT_ROOT, rel);
    const dst = path.join(dir, rel);
    if (fs.existsSync(src)) {
      copyFile(src, dst);
    } else {
      console.warn(`  [skip] ${rel} 不存在`);
    }
  }

  // asset 目录
  for (const { src, dst } of ASSET_DIRS) {
    copyDir(path.join(PROJECT_ROOT, src), path.join(dir, dst));
  }

  // 根目录文件
  for (const rel of ROOT_FILES) {
    const src = path.join(PROJECT_ROOT, rel);
    const dst = path.join(dir, rel);
    if (fs.existsSync(src)) {
      copyFile(src, dst);
      console.log(`  [✓] ${rel}`);
    } else {
      console.warn(`  [skip] ${rel} 不存在`);
    }
  }

  // mykey_template.json → mykey.json（仅当用户没有 mykey.json 时提示）
  const tplSrc = path.join(PROJECT_ROOT, 'mykey_template.json');
  const tplDst = path.join(dir, 'mykey_template.json');
  if (!fs.existsSync(tplDst) && fs.existsSync(tplSrc)) {
    copyFile(tplSrc, tplDst);
  }

  // 空目录（运行时必须存在）
  for (const d of EMPTY_DIRS) {
    ensureDir(path.join(dir, d));
    // .gitkeep 让 git 跟踪空目录
    const keep = path.join(dir, d, '.gitkeep');
    if (!fs.existsSync(keep)) fs.writeFileSync(keep, '');
  }

  // 写入版本文件
  fs.writeFileSync(path.join(dir, 'VERSION'), version + '\n');
  console.log(`  [✓] VERSION = ${version}`);

  // 写入 GETTING_STARTED.md（快速开始说明）
  writeGettingStarted(dir, target);
}

// ─── 写入开箱即用说明 ─────────────────────────────────────────────────────────
function writeGettingStarted(dir, target) {
  const isWin = target.goos === 'windows';
  const exe = isWin ? '.exe' : '';
  const run = isWin ? 'go-GenericAgent.exe' : './go-GenericAgent';
  const cp  = isWin ? 'copy' : 'cp';

  const content = `# Getting Started — go-GenericAgent

## 1. 配置 API Key

${cp} mykey_template.json mykey.json

编辑 \`mykey.json\`，填写一个 LLM 配置块：

\`\`\`json
{
  "native_oai_config": {
    "name": "gpt",
    "apikey": "sk-YOUR_KEY",
    "apibase": "https://api.openai.com/v1",
    "model": "gpt-4o"
  }
}
\`\`\`

## 2. 运行

\`\`\`
${run} chat           # 命令行交互对话
${run} conductor      # 启动 Web 界面 (http://localhost:8900)
\`\`\`

## 3. 常用命令

| 命令 | 功能 |
|------|------|
| \`${run} chat\`        | 交互对话 |
| \`${run} chat -i "…"\` | 单次任务 |
| \`${run} list-llms\`   | 查看已配置的 LLM |
| \`${run} conductor\`   | Web 界面 |
| \`${run} tui\`         | 终端 TUI |

完整说明见 README.md。
`;
  fs.writeFileSync(path.join(dir, 'GETTING_STARTED.md'), content);
  console.log(`  [✓] GETTING_STARTED.md`);
}

// ─── 压缩打包（可选，需要系统有 zip / tar） ────────────────────────────────────
function archive(target, version) {
  const dir   = platformDir(target);
  const base  = path.basename(dir);
  const isWin = target.goos === 'windows';

  if (isWin) {
    // Windows: 用 PowerShell Compress-Archive (Windows 自带，无需额外工具)
    const zipName = `go-GenericAgent-${version}-${base}.zip`;
    const zipPath = path.join(DIST_ROOT, zipName);
    if (process.platform === 'win32') {
      try {
        run(`powershell -NoProfile -Command "Compress-Archive -Path '${path.join(DIST_ROOT, base)}' -DestinationPath '${zipPath}' -Force"`);
        console.log(`  [✓] ${zipName}`);
      } catch { console.warn(`  [skip] 压缩失败，跳过 ${zipName}`); }
    } else {
      try {
        run(`cd "${DIST_ROOT}" && zip -r "${zipName}" "${base}"`, {});
        console.log(`  [✓] ${zipName}`);
      } catch { console.warn(`  [skip] zip 不可用，跳过 ${zipName}`); }
    }
  } else {
    const tarName = `go-GenericAgent-${version}-${base}.tar.gz`;
    const tarPath = path.join(DIST_ROOT, tarName);
    try {
      run(`cd "${DIST_ROOT}" && tar -czf "${tarName}" "${base}"`, {});
      console.log(`  [✓] ${tarName}`);
    } catch { console.warn(`  [skip] tar 不可用，跳过 ${tarName}`); }
  }
}

// ─── 主流程 ───────────────────────────────────────────────────────────────────
async function main() {
  console.log('');
  console.log('╔══════════════════════════════════════════╗');
  console.log('║    go-GenericAgent  build-dist                  ║');
  console.log('╚══════════════════════════════════════════╝');

  // 检查 Go
  try {
    const goVer = run('go version');
    console.log(`\nGo: ${goVer}`);
  } catch {
    console.error('\n[ERROR] 未找到 Go，请先安装: https://go.dev/dl/');
    process.exit(1);
  }

  const version = getVersion();
  console.log(`版本: ${version}`);

  const targets = selectTargets();
  if (targets.length === 0) {
    console.error('\n[ERROR] 没有匹配的目标平台，检查 --os / --arch 参数');
    process.exit(1);
  }
  console.log(`目标平台: ${targets.map(t => platformDir(t)).join(', ')}`);
  console.log(`输出目录: ${DIST_ROOT}\n`);

  ensureDir(DIST_ROOT);

  const errors = [];
  for (const target of targets) {
    try {
      buildTarget(target, version);
      copyAssets(target, version);
      archive(target, version);
    } catch (e) {
      errors.push({ target: platformDir(target), error: e.message });
    }
  }

  // ── 汇总 ──────────────────────────────────────────────────────────────────
  console.log('\n══════════════════════════════════════════');
  console.log('构建完成');
  console.log('══════════════════════════════════════════');
  for (const target of targets) {
    const dir = path.join(DIST_ROOT, platformDir(target));
    const failed = errors.find(e => e.target === platformDir(target));
    if (failed) {
      console.log(`  ✗ ${platformDir(target)}  (${failed.error})`);
    } else {
      const bins = BINARIES.filter(b => {
        const ext = target.goos === 'windows' ? '.exe' : '';
        return fs.existsSync(path.join(dir, b + ext));
      });
      console.log(`  ✓ ${platformDir(target)}  [${bins.length}/${BINARIES.length} 个二进制]`);
    }
  }

  if (errors.length > 0) {
    console.warn(`\n  ⚠ ${errors.length} 个平台有错误，详见上方输出`);
    process.exit(1);
  }
  console.log('\n复制 dist/<平台>/ 到任意位置即可使用。\n');
}

main().catch(e => { console.error(e); process.exit(1); });
