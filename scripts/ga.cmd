@echo off
REM scripts\ga.cmd — Windows entry-point for go-GenericAgent CLI.
REM Mirrors ga.cmd — invokes the compiled go-GenericAgent.exe binary.
REM Add the directory containing this script to PATH, or copy to a folder already on PATH.

setlocal
set "SCRIPT_DIR=%~dp0"
set "BINARY=%SCRIPT_DIR%..\go-GenericAgent.exe"

if not exist "%BINARY%" (
    REM Fallback: look for go-GenericAgent on PATH
    set "BINARY=go-GenericAgent.exe"
)

"%BINARY%" %*
endlocal
