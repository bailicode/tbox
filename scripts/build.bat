@echo off
setlocal EnableDelayedExpansion
chcp 65001 >nul
cd /d "%~dp0.."

set "APP_NAME=tbox"
set "OUT_DIR=output"
set "PKG=github.com/bailicode/tbox/internal/cli"

set "GIT_COMMIT=dev"
for /f "delims=" %%i in ('git rev-parse --short HEAD 2^>nul') do set "GIT_COMMIT=%%i"

set "BUILD_DATE=unknown"
for /f "delims=" %%i in ('powershell -NoProfile -Command "(Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')" 2^>nul') do set "BUILD_DATE=%%i"

set "LDFLAGS=-s -w -X %PKG%.Commit=%GIT_COMMIT% -X %PKG%.BuildDate=%BUILD_DATE%"

if not "%~1"=="" (
    call :dispatch "%~1"
    exit /b !ERRORLEVEL!
)

:menu
echo.
echo ============================================
echo   Tbox v2 Build Tool
echo ============================================
echo   [1] build  - Build native binary to %OUT_DIR%\
echo   [2] all    - Cross-build all 6 platforms to %OUT_DIR%\
echo   [3] test   - Run vet and unit tests
echo   [4] fmt    - Format all Go source files
echo   [5] clean  - Clean %OUT_DIR%\ directory
echo   [0] exit   - Exit
echo ============================================
set "CHOICE="
set /p "CHOICE=Select task [0-5]: "

if "%CHOICE%"=="1" ( call :do_build ) else if "%CHOICE%"=="2" ( call :do_all ) else if "%CHOICE%"=="3" ( call :do_test ) else if "%CHOICE%"=="4" ( call :do_fmt ) else if "%CHOICE%"=="5" ( call :do_clean ) else if "%CHOICE%"=="0" ( exit /b 0 ) else ( echo Invalid selection: %CHOICE% )
goto :menu

:dispatch
set "CMD=%~1"
if /i "%CMD%"=="build" goto :do_build
if /i "%CMD%"=="all"   goto :do_all
if /i "%CMD%"=="test"  goto :do_test
if /i "%CMD%"=="fmt"   goto :do_fmt
if /i "%CMD%"=="clean" goto :do_clean
echo Unknown command: %CMD%
echo Usage: scripts/build.bat [build^|all^|test^|fmt^|clean]
exit /b 2

:do_build
if not exist "%OUT_DIR%" mkdir "%OUT_DIR%"
echo [BUILD] Building %OUT_DIR%\%APP_NAME%.exe (CGO_ENABLED=0)...
set "CGO_ENABLED=0"
go build -trimpath -ldflags "%LDFLAGS%" -o "%OUT_DIR%\%APP_NAME%.exe" ./cmd/tbox
if errorlevel 1 (
    echo [FAIL] Build failed.
    exit /b 1
)
echo [OK] Built %OUT_DIR%\%APP_NAME%.exe
exit /b 0

:do_all
if not exist "%OUT_DIR%" mkdir "%OUT_DIR%"
set "CGO_ENABLED=0"
call :cross_one windows amd64 .exe || exit /b 1
call :cross_one windows arm64 .exe || exit /b 1
call :cross_one linux   amd64 ""   || exit /b 1
call :cross_one linux   arm64 ""   || exit /b 1
call :cross_one darwin  amd64 ""   || exit /b 1
call :cross_one darwin  arm64 ""   || exit /b 1
set "GOOS="
set "GOARCH="
echo [OK] All 6 platform binaries written to %OUT_DIR%\
exit /b 0

:cross_one
set "GOOS=%~1"
set "GOARCH=%~2"
set "EXT=%~3"
set "TARGET_BIN=%OUT_DIR%\%APP_NAME%-%~1-%~2%EXT%"
echo [BUILD] %~1/%~2 -^> %TARGET_BIN%
go build -trimpath -ldflags "%LDFLAGS%" -o "%TARGET_BIN%" ./cmd/tbox
if errorlevel 1 (
    set "GOOS="
    set "GOARCH="
    echo [FAIL] Cross-build failed for %~1/%~2
    exit /b 1
)
exit /b 0

:do_test
echo [TEST] Running go vet and unit tests...
go vet ./...
if errorlevel 1 exit /b 1
go test -v -count=1 ./...
if errorlevel 1 exit /b 1
echo [OK] Tests passed.
exit /b 0

:do_fmt
echo [FMT] Running gofmt -w .
gofmt -w .
if errorlevel 1 exit /b 1
echo [OK] Formatting complete.
exit /b 0

:do_clean
if exist "%OUT_DIR%" (
    echo [CLEAN] Removing %OUT_DIR%\...
    rmdir /s /q "%OUT_DIR%"
) else (
    echo [CLEAN] %OUT_DIR%\ does not exist.
)
exit /b 0
