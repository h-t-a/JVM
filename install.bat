@echo off
setlocal

:: Verified Windows CMD bootstrapper for jvm.
:: Delegates to install.ps1 using TLS 1.2+ and SHA-256 verification (never invokes setx /M).
set "SCRIPT_DIR=%~dp0"
if exist "%SCRIPT_DIR%install.ps1" (
    powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%SCRIPT_DIR%install.ps1" %*
    exit /b %ERRORLEVEL%
)

echo [ERROR] install.ps1 not found next to install.bat.
echo Run from PowerShell instead:
echo   irm https://raw.githubusercontent.com/h-t-a/JVM/master/install.ps1 ^| iex
exit /b 1
