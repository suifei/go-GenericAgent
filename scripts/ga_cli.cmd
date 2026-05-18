@echo off
REM scripts\ga_cli.cmd — Windows entry-point for the ga_cli sub-command dispatcher.
REM Mirrors ga_cli/ga_cli.cmd — invokes the compiled ga_cli binary.
REM
REM Usage:
REM   ga_cli <command> [args...]
REM   ga_cli list
REM   ga_cli status

setlocal
set "SCRIPT_DIR=%~dp0"
set "BINARY=%SCRIPT_DIR%ga_cli.exe"

if not exist "%BINARY%" (
    REM Fallback: look for ga_cli on PATH
    set "BINARY=ga_cli.exe"
)

"%BINARY%" %*
endlocal
