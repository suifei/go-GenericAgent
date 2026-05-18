@echo off
chcp 65001 >nul
:: ga-cli-install.cmd — 将 go-GenericAgent 命令注册到系统 PATH
:: 运行一次后，即可在任意位置敲 ga <command>
:: 建议以管理员身份运行。
::
:: Mirrors ga_cli/ga-cli-install.cmd for the Go-native go-GenericAgent binary.

cd /d "%~dp0.."
set "TARGET_DIR=%CD%"

echo.
echo  ╔══════════════════════════════════════════╗
echo  ║      go-GenericAgent 命令行安装向导              ║
echo  ╚══════════════════════════════════════════╝
echo.
echo  项目目录: %TARGET_DIR%
echo.

REM 检查二进制是否存在
if not exist "%TARGET_DIR%\go-GenericAgent.exe" (
    echo  [!] 未找到 go-GenericAgent.exe，请先编译:
    echo      go build -o go-GenericAgent.exe ./cmd/go-GenericAgent
    pause
    exit /b 1
)

REM 检查是否已在 PATH 中
echo %%PATH%% | find /I "%TARGET_DIR%" >nul
if not errorlevel 1 (
    echo  [✓] 项目目录已在 PATH 中
    echo  你可以在任意位置敲: go-GenericAgent  或  ga list
    pause
    exit /b 0
)

set /p "YN=是否将项目目录添加到用户 PATH？(Y/n): "
if /I "%YN%"=="n" (
    echo  已取消
    pause
    exit /b 0
)

REM 尝试添加到当前用户 PATH（不需要管理员）
for /f "skip=2 tokens=3*" %%a in ('reg query "HKCU\Environment" /v PATH 2^>nul') do set "CURRENT_PATH=%%a %%b"
if not defined CURRENT_PATH (
    reg add "HKCU\Environment" /v PATH /t REG_EXPAND_SZ /d "%TARGET_DIR%;%TARGET_DIR%\scripts" /f >nul
) else (
    echo %%CURRENT_PATH%% | find /I "%TARGET_DIR%" >nul
    if errorlevel 1 (
        reg add "HKCU\Environment" /v PATH /t REG_EXPAND_SZ /d "%TARGET_DIR%;%TARGET_DIR%\scripts;%CURRENT_PATH%" /f >nul
    )
)
if %errorlevel% equ 0 (
    echo  [✓] PATH 添加成功
) else (
    echo  [!] 添加失败，请以管理员身份运行
    pause
    exit /b 1
)

echo.
echo  ────────────────────────────────────────────
echo  安装完成！
echo.
echo  现在你可以：
echo    - 打开新的终端窗口
echo    - 在任意位置敲: go-GenericAgent
echo    - 使用 scripts\ga.cmd 的快捷方式: ga list
echo    - 使用子命令分发器: ga_cli list
echo  ────────────────────────────────────────────
pause
