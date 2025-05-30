@echo off
setlocal

:: Check input
if "%~1"=="" (
    echo [ERROR] No JDK version specified.
    echo Usage: switch-jdk.bat [8^|11^|17^|21^|23^|24]
    goto :eof
)

set "VERSION=%~1"
set "JDK_PATH="

:: Search for JDK in common directories
for %%D in (
    "C:\Program Files\Java"
    "C:\Program Files\AdoptOpenJDK"
    "C:\Program Files\OpenLogic"
) do (
    for /d %%J in ("%%~D\jdk-%VERSION%*") do (
        set "JDK_PATH=%%~fJ"
        goto :found
    )
)

:found
if defined JDK_PATH (
    echo Found JDK at: %JDK_PATH%
    echo Switching to JDK %VERSION%...
    setx JAVA_HOME "%JDK_PATH%" /M
    setx PATH "%JDK_PATH%\bin;%PATH%" /M
    echo Switched to JDK %VERSION%.
) else (
    echo [ERROR] Could not find JDK version %VERSION%.
    echo Please ensure it is installed in a known path.
)

endlocal
