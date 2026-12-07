@echo off
chcp 65001 >nul
setlocal
cd /d "%~dp0"

if exist "%~dp0studyhub.exe" goto run

echo Building StudyHub...
where go >nul 2>nul
if errorlevel 1 (
  echo Go 1.25+ not found. Please install Go and try again.
  pause
  exit /b 1
)
go build -o "%~dp0studyhub.exe" .
if errorlevel 1 (
  echo Build failed. Please check your Go installation.
  pause
  exit /b 1
)

:run
start "" powershell -NoProfile -WindowStyle Hidden -Command "Start-Sleep 2; Start-Process 'http://127.0.0.1:18787'"
echo StudyHub is starting at http://127.0.0.1:18787
echo Close this window to stop the server.
"%~dp0studyhub.exe"
