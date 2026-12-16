# Package a self-contained dist\ folder for memer (AGENT.md §2).
# Contains memer.exe (frontend embedded), the GStreamer fallback plugins for
# the native video window, gst-plugin-scanner, ffmpeg/ffprobe, the icon and
# all runtime DLLs. GTK is not shipped: the UI is WebView2, which comes with
# Windows 11.
# Usage: .\scripts\package.ps1 [-SkipBuild]
param([switch]$SkipBuild)

# Native tools print warnings to stderr, so check $LASTEXITCODE explicitly
# instead of turning stderr into a terminating error.
$ErrorActionPreference = "Continue"
. "$PSScriptRoot\env.ps1"
$Root = Split-Path $PSScriptRoot -Parent
Set-Location $Root

$Ucrt = "C:\msys64\ucrt64"
$Dist = Join-Path $Root "dist"

if (-not $SkipBuild) {
    & "$PSScriptRoot\build.ps1"
}

if (Test-Path $Dist) { Remove-Item $Dist -Recurse -Force }
$GstDir = Join-Path $Dist "lib\gstreamer-1.0"
New-Item -ItemType Directory -Force -Path $Dist, $GstDir | Out-Null

# 1) Main exe, icon, ffmpeg tools.
Copy-Item "bin\memer.exe" "$Dist\memer.exe"
Copy-Item "assets\memer.ico" "$Dist\memer.ico"
if (-not (Test-Path "$Ucrt\bin\ffmpeg.exe")) { throw "ffmpeg.exe not found in $Ucrt\bin" }
Copy-Item "$Ucrt\bin\ffmpeg.exe" "$Dist\ffmpeg.exe"
Copy-Item "$Ucrt\bin\ffprobe.exe" "$Dist\ffprobe.exe"

# 2) GStreamer plugins for the native fallback player (R7). WebView2 plays
#    mp4/webm/mkv itself; this set covers HEVC and other codecs the WebView2
#    cannot decode: playbin, demuxers/parsers, decoders, WASAPI audio and the
#    Direct3D11 video sink (d3d11videosink, renders into a child HWND).
$gstPlugins = @(
    "libgstcoreelements.dll", "libgstplayback.dll", "libgsttypefindfunctions.dll",
    "libgstaudioconvert.dll", "libgstaudioresample.dll", "libgstvideoconvertscale.dll",
    "libgstautodetect.dll", "libgstapp.dll", "libgstaudioparsers.dll", "libgstid3tag.dll",
    "libgstisomp4.dll", "libgstmatroska.dll", "libgstogg.dll", "libgstopus.dll",
    "libgstopusparse.dll", "libgstvorbis.dll", "libgstvpx.dll", "libgstlibav.dll",
    "libgstdav1d.dll", "libgstd3d11.dll", "libgstvideoparsersbad.dll",
    "libgstwasapi2.dll", "libgstwasapi.dll", "libgstflac.dll", "libgstwavparse.dll"
)
foreach ($name in $gstPlugins) {
    $src = Join-Path "$Ucrt\lib\gstreamer-1.0" $name
    if (Test-Path $src) {
        Copy-Item $src (Join-Path $GstDir $name)
    } else {
        Write-Host "WARN: gst plugin missing: $name"
    }
}

# 3) GStreamer plugin scanner.
$scanner = Join-Path "$Ucrt\libexec\gstreamer-1.0" "gst-plugin-scanner.exe"
if (Test-Path $scanner) { Copy-Item $scanner "$Dist\gst-plugin-scanner.exe" }

# 4) DLL dependency closure: everything the exe, tools, scanner and plugins
#    need. System DLLs (KERNEL32, user32, d3d11, ...) are not bundled.
$objdump = "$Ucrt\bin\objdump.exe"
$seen = @{}
$queue = New-Object System.Collections.Generic.Queue[string]

function Add-File([string]$path) {
    if (-not (Test-Path $path)) { return }
    $name = [System.IO.Path]::GetFileName($path)
    $key = $name.ToLower()
    if ($seen.ContainsKey($key)) { return }
    $seen[$key] = $true
    $dest = Join-Path $Dist $name
    if ($path -ne $dest) { Copy-Item $path $dest -Force }
    $queue.Enqueue($dest)
}

Add-File (Join-Path $Dist "memer.exe")
Add-File (Join-Path $Dist "ffmpeg.exe")
Add-File (Join-Path $Dist "ffprobe.exe")
Add-File (Join-Path $Dist "gst-plugin-scanner.exe")
Get-ChildItem $GstDir -Filter *.dll | ForEach-Object { Add-File $_.FullName }

while ($queue.Count -gt 0) {
    $file = $queue.Dequeue()
    $lines = & $objdump -p $file 2>$null
    $deps = $lines | Select-String 'DLL Name:\s*(\S+)' | ForEach-Object { $_.Matches[0].Groups[1].Value }
    foreach ($dep in $deps) {
        $low = $dep.ToLower()
        if ($seen.ContainsKey($low)) { continue }
        $cand = Join-Path "$Ucrt\bin" $dep
        if (Test-Path $cand) {
            Add-File $cand
            continue
        }
        # System DLL (KERNEL32, user32, d3d11, ...) - not bundled.
    }
}

$count = (Get-ChildItem $Dist -Filter *.dll).Count
$totalMb = [math]::Round(((Get-ChildItem $Dist -Recurse -File | Measure-Object Length -Sum).Sum) / 1MB, 1)
Write-Host "dist ready: $count DLLs, $totalMb MB total"
