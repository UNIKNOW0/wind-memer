# Build the self-contained installer installer-out\memer-setup.exe.
# Needs Inno Setup 6 (ISCC.exe). Usage: .\scripts\installer.ps1 [-SkipPackage]
param([switch]$SkipPackage)

$ErrorActionPreference = "Continue"
. "$PSScriptRoot\env.ps1"
$Root = Split-Path $PSScriptRoot -Parent
Set-Location $Root

if (-not $SkipPackage) {
    & "$PSScriptRoot\package.ps1"
}

$Iscc = Join-Path $env:LOCALAPPDATA "Programs\Inno Setup 6\ISCC.exe"
if (-not (Test-Path $Iscc)) {
    $Iscc = Join-Path ${env:ProgramFiles(x86)} "Inno Setup 6\ISCC.exe"
}
if (-not (Test-Path $Iscc)) {
    $Iscc = Join-Path $env:ProgramFiles "Inno Setup 6\ISCC.exe"
}
if (-not (Test-Path $Iscc)) { throw "ISCC.exe not found; install Inno Setup 6" }

New-Item -ItemType Directory -Force -Path installer-out | Out-Null
& $Iscc installer.iss
if ($LASTEXITCODE -ne 0) { throw "ISCC failed (exit $LASTEXITCODE)" }

$out = Get-ChildItem installer-out -Filter "memer-setup*.exe" | Select-Object -First 1
if (-not $out) { throw "installer file not found in installer-out" }
Write-Host "installer: $($out.FullName) ($([math]::Round($out.Length / 1MB, 1)) MB)"
