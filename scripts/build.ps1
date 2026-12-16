# Build memer.exe for Windows 11 (WebView2 + Wails v3, GUI subsystem, no
# console) and the exe icon. The frontend is embedded into the exe.
# Usage: .\scripts\build.ps1            (from any folder)
param([string]$Tag = "sqlite_fts5")

# Native tools print warnings to stderr (cgo "free" warnings, GStreamer
# pkg-config notes), so do not turn stderr into a terminating error: check
# $LASTEXITCODE after each tool.
$ErrorActionPreference = "Continue"
. "$PSScriptRoot\env.ps1"
$Root = Split-Path $PSScriptRoot -Parent
Set-Location $Root

New-Item -ItemType Directory -Force -Path bin | Out-Null

# Windows resource with the exe icon (window, taskbar, Explorer). The main
# package lives in this folder and picks up rsrc.syso next to its .go files.
& windres -I assets cmd\memer\memer.rc -O coff -o rsrc.syso
if ($LASTEXITCODE -ne 0) { throw "windres failed" }

& go build -tags $Tag -ldflags "-H=windowsgui" -o bin\memer.exe .
if ($LASTEXITCODE -ne 0) { throw "go build failed" }

Copy-Item assets\memer.ico bin\memer.ico -Force
$mb = [math]::Round((Get-Item bin\memer.exe).Length / 1MB, 1)
Write-Host "built bin\memer.exe ($mb MB)"
