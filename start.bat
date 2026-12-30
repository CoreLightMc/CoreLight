@echo off
title CoreLight
cd /d "%~dp0"
set "PATH=%PATH%;%USERPROFILE%\go-sdk\go1.27.5\bin"
rem The two modules of CoreLight are not public yet, so Go must ask GitHub for them itself.
set "GOPRIVATE=github.com/CoreLightMc/*"
go run ./tools/plugins
if not errorlevel 1 go run ./tools/bundle -o bin\corelight.exe
if errorlevel 1 (
  echo.
  echo The server could not be built.
  pause
  exit /b 1
)
bin\corelight.exe run
pause
