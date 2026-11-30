@echo off
setlocal
cd /d "%~dp0.."

rem Stop any running ytmix.exe processes (e.g. background ytmix mcp or ytmix ui) that lock the binary on Windows.
taskkill /F /IM ytmix.exe >nul 2>&1
if exist ytmix.exe~ del /f /q ytmix.exe~ >nul 2>&1

go build -o ytmix.exe ./cmd/ytmix
if errorlevel 1 exit /b %errorlevel%

if not "%~1"=="" (
    .\ytmix.exe %*
)
