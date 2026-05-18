@echo off
chcp 65001 >nul
:: scripts\install_windows.bat — Windows installer for go-GenericAgent.
:: Mirrors assets/install_python_windows.bat (adapted for Go).
::
:: Builds the go-GenericAgent binary (requires Go on PATH) and registers it.
:: Usage: double-click, or run as administrator for system-wide PATH.

cd /d "%~dp0.."
set "PROJECT_DIR=%CD%"

echo.
echo  ╔══════════════════════════════════════════╗
echo  ║      go-GenericAgent Windows Installer          ║
echo  ╚══════════════════════════════════════════╝
echo.
echo  项目目录: %PROJECT_DIR%
echo.

REM ── Check Go ──────────────────────────────────────────────────────────────
where go >nul 2>&1
if errorlevel 1 (
    echo  [!] 未找到 Go。请先安装: https://go.dev/dl/
    echo      安装后重新运行本脚本。
    pause
    exit /b 1
)
for /f "tokens=*" %%v in ('go version') do echo  Go: %%v

REM ── Build ─────────────────────────────────────────────────────────────────
echo.
echo  正在编译 go-GenericAgent.exe...
go build -o "%PROJECT_DIR%\go-GenericAgent.exe" .\cmd\go-GenericAgent\...
if errorlevel 1 (
    echo  [!] 编译失败，请检查 Go 版本和依赖
    pause
    exit /b 1
)
echo  [✓] 编译完成: %PROJECT_DIR%\go-GenericAgent.exe

REM ── PATH registration ─────────────────────────────────────────────────────
echo.
echo %%PATH%% | find /I "%PROJECT_DIR%" >nul
if not errorlevel 1 (
    echo  [✓] 项目目录已在 PATH 中
    goto :done
)

set /p "YN=是否将 %PROJECT_DIR% 添加到用户 PATH？(Y/n): "
if /I "%YN%"=="n" goto :done

for /f "skip=2 tokens=3*" %%a in ('reg query "HKCU\Environment" /v PATH 2^>nul') do set "CURRENT_PATH=%%a %%b"
if not defined CURRENT_PATH (
    reg add "HKCU\Environment" /v PATH /t REG_EXPAND_SZ /d "%PROJECT_DIR%;%PROJECT_DIR%\scripts" /f >nul
) else (
    reg add "HKCU\Environment" /v PATH /t REG_EXPAND_SZ /d "%PROJECT_DIR%;%PROJECT_DIR%\scripts;%CURRENT_PATH%" /f >nul
)
if %errorlevel% equ 0 (
    echo  [✓] PATH 注册成功
) else (
    echo  [!] 注册失败，请以管理员身份运行本脚本
    pause
    exit /b 1
)

:done
echo.
echo  ────────────────────────────────────────────
echo  安装完成！打开新终端后可以使用:
echo    go-GenericAgent          # 启动 CLI agent
echo    ga list           # 列出所有子命令
echo  ────────────────────────────────────────────
pause
