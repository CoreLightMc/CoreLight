@echo off
title CoreLight
cd /d "%~dp0"
set "PATH=%PATH%;%USERPROFILE%\go-sdk\go1.27.5\bin"
rem The two modules of CoreLight are not public yet, so Go must ask GitHub for them itself.
set "GOPRIVATE=github.com/CoreLightMc/*"
echo Building the server, this takes a moment...
go run ./tools/plugins
if not errorlevel 1 go build -o bin\corelight.exe .
if errorlevel 1 (
  echo.
  echo The server could not be built.
  pause
  exit /b 1
)
echo Join with 127.0.0.1 port 19134. Type stop and press Enter to stop the server.
echo.
bin\corelight.exe run
pause
