# setup-cgo-windows.ps1
# 一键配置 Windows CGo 环境（MinGW-w64 + ONNX Runtime）
# 运行方式：以管理员 PowerShell 执行，或普通用户执行（安装到用户目录）
#
#   .\setup-cgo-windows.ps1
#
# 完成后请重新启动 PowerShell 以使 PATH 生效。

$ErrorActionPreference = "Stop"

# ─── 安装路径 ─────────────────────────────────────────────────────────────────
$InstallRoot = "C:\devtools"
$W64DevKit   = "$InstallRoot\w64devkit"
$OrtRoot     = "$InstallRoot\onnxruntime"
$OrtVer      = "1.21.0"
$OrtDir      = "$OrtRoot\onnxruntime-win-x64-$OrtVer"
$ProfileFile = $PROFILE   # 添加到当前用户 PowerShell profile

# ─── 下载 helper ──────────────────────────────────────────────────────────────
function Download-File($url, $dest) {
    if (Test-Path $dest) { Write-Host "  已存在: $dest"; return }
    Write-Host "  下载: $url"
    Invoke-WebRequest -Uri $url -OutFile $dest -UseBasicParsing
}

New-Item -ItemType Directory -Force -Path $InstallRoot | Out-Null

# ─── 步骤 1：w64devkit (MinGW-w64 GCC，无需管理员) ───────────────────────────
Write-Host "`n[1/4] w64devkit (MinGW-w64 GCC)" -ForegroundColor Cyan

$w64Url = "https://github.com/skeeto/w64devkit/releases/download/v2.2.0/w64devkit-x64-2.2.0.zip"
$w64Zip = "$InstallRoot\w64devkit.zip"

Download-File $w64Url $w64Zip

if (-not (Test-Path $W64DevKit)) {
    Write-Host "  解压 w64devkit..."
    Expand-Archive -Path $w64Zip -DestinationPath $InstallRoot -Force
    # Archive may extract as w64devkit-2.2.0 or w64devkit
    $extracted = Get-ChildItem $InstallRoot -Directory | Where-Object { $_.Name -like "w64devkit*" } | Select-Object -First 1
    if ($extracted.FullName -ne $W64DevKit) {
        Rename-Item $extracted.FullName $W64DevKit
    }
}
$gccPath = "$W64DevKit\bin\gcc.exe"
if (Test-Path $gccPath) {
    Write-Host "  GCC: $(& $gccPath --version | Select-Object -First 1)"
} else {
    Write-Warning "  w64devkit gcc 未找到，请手动检查路径: $W64DevKit"
}

# ─── 步骤 2：ONNX Runtime ─────────────────────────────────────────────────────
Write-Host "`n[2/4] ONNX Runtime $OrtVer" -ForegroundColor Cyan

$ortUrl = "https://github.com/microsoft/onnxruntime/releases/download/v$OrtVer/onnxruntime-win-x64-$OrtVer.zip"
$ortZip = "$OrtRoot\ort.zip"
New-Item -ItemType Directory -Force -Path $OrtRoot | Out-Null
Download-File $ortUrl $ortZip

if (-not (Test-Path $OrtDir)) {
    Write-Host "  解压 ONNX Runtime..."
    Expand-Archive -Path $ortZip -DestinationPath $OrtRoot -Force
}
Write-Host "  ONNX Runtime 位置: $OrtDir"

# ─── 步骤 3：设置环境变量 ─────────────────────────────────────────────────────
Write-Host "`n[3/4] 配置环境变量" -ForegroundColor Cyan

# 将 w64devkit\bin 和 ORT lib 加入用户 PATH（持久化）
$userPath = [Environment]::GetEnvironmentVariable("PATH", "User")
$additions = @("$W64DevKit\bin", "$OrtDir\lib")
$changed = $false
foreach ($add in $additions) {
    if ($userPath -notlike "*$add*") {
        $userPath = "$add;$userPath"
        $changed = $true
        Write-Host "  PATH += $add"
    }
}
if ($changed) {
    [Environment]::SetEnvironmentVariable("PATH", $userPath, "User")
}

# ORT_LIB_LOCATION (用于 onnxruntime_go 的 CGo 链接)
[Environment]::SetEnvironmentVariable("ORT_LIB_LOCATION", "$OrtDir\lib", "User")
Write-Host "  ORT_LIB_LOCATION = $OrtDir\lib"

# ─── 步骤 4：写 PowerShell profile（CGo 编译开关） ────────────────────────────
Write-Host "`n[4/4] 更新 PowerShell profile: $ProfileFile" -ForegroundColor Cyan

$snippet = @"

# ── go-GenericAgent CGo 环境 ──────────────────────────────────────────────────────────
`$env:PATH               = "$W64DevKit\bin;$OrtDir\lib;" + `$env:PATH
`$env:ORT_LIB_LOCATION   = "$OrtDir\lib"
`$env:CGO_ENABLED        = "1"
`$env:CGO_CFLAGS         = "-I$OrtDir\include"
`$env:CGO_LDFLAGS        = "-L$OrtDir\lib -lonnxruntime"
# ─────────────────────────────────────────────────────────────────────────────
"@

New-Item -ItemType File -Force -Path $ProfileFile | Out-Null
$existing = Get-Content $ProfileFile -Raw -ErrorAction SilentlyContinue
if ($existing -notlike "*go-GenericAgent CGo*") {
    Add-Content -Path $ProfileFile -Value $snippet
    Write-Host "  已写入 profile"
} else {
    Write-Host "  profile 已包含 CGo 配置，跳过"
}

# ─── 步骤 5：复制 DLL 到 Go bin（方便运行时查找） ────────────────────────────
Write-Host "`n[5/4] 复制 onnxruntime.dll 到 GOPATH\bin" -ForegroundColor Cyan
$dllSrc = "$OrtDir\lib\onnxruntime.dll"
$goBin  = "$(go env GOPATH)\bin"
if (Test-Path $dllSrc) {
    New-Item -ItemType Directory -Force -Path $goBin | Out-Null
    Copy-Item $dllSrc -Destination $goBin -Force
    Write-Host "  已复制 $dllSrc → $goBin"
} else {
    Write-Warning "  onnxruntime.dll 未找到: $dllSrc"
}

# ─── 验证 ─────────────────────────────────────────────────────────────────────
Write-Host "`n──────────────────────────────────────────────────────" -ForegroundColor Green
Write-Host " 设置完成！请执行以下命令激活本次会话的 CGo 环境：" -ForegroundColor Green
Write-Host ""
Write-Host '  $env:PATH          = "' + $W64DevKit + '\bin;' + $OrtDir + '\lib;" + $env:PATH'
Write-Host '  $env:CGO_ENABLED   = "1"'
Write-Host '  $env:CGO_CFLAGS    = "-I' + $OrtDir + '\include"'
Write-Host '  $env:CGO_LDFLAGS   = "-L' + $OrtDir + '\lib -lonnxruntime"'
Write-Host ""
Write-Host " 然后在 go-GenericAgent 目录运行：" -ForegroundColor Green
Write-Host '  cd d:\works\GenericAgent\go-GenericAgent'
Write-Host '  go build -tags cgo ./internal/memory/uidetect/...'
Write-Host '  go test  -tags cgo ./internal/memory/uidetect/...'
Write-Host ""
Write-Host " 导出 PyTorch 模型为 ONNX（一次性，需要 Python + ultralytics）：" -ForegroundColor Yellow
Write-Host '  python -c "from ultralytics import YOLO; YOLO(''temp/weights/icon_detect/model.pt'').export(format=''onnx'', imgsz=640, opset=12)"'
Write-Host "──────────────────────────────────────────────────────" -ForegroundColor Green
