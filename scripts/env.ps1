# MSYS2 UCRT64 environment for building memer on Windows 11.
# Usage:  . .\scripts\env.ps1
# This script only sets environment variables for the current PowerShell session.

$MsysRoot = "C:\msys64"
$Ucrt = Join-Path $MsysRoot "ucrt64"

# Put the UCRT64 tools first: gcc, pkg-config, Go (MSYS2 package), gst-inspect.
$env:PATH = "$Ucrt\bin;$env:PATH"
if (Test-Path "$MsysRoot\usr\bin") {
    $env:PATH = "$env:PATH;$MsysRoot\usr\bin"
}

# cgo needs gcc and pkg-config.
$env:CGO_ENABLED = "1"
$env:CC = "gcc"
$env:CXX = "g++"
$env:PKG_CONFIG_PATH = "$Ucrt\lib\pkgconfig"
if (Test-Path "$Ucrt\bin\pkg-config.exe") {
    $env:PKG_CONFIG = "$Ucrt\bin\pkg-config.exe"
} else {
    $env:PKG_CONFIG = "$Ucrt\bin\pkgconf.exe"
}

# MSYS2 Go is a trimmed binary: it needs GOROOT set.
$env:GOROOT = "$Ucrt\lib\go"
# Keep Go local: go.mod asks for 1.26.7, MSYS2 Go is newer. No toolchain download.
$env:GOTOOLCHAIN = "local"
$env:GOTELEMETRY = "off"
$env:GOOS = "windows"
$env:GOARCH = "amd64"

# GStreamer and GDK runtime used when memer.exe runs outside an MSYS2 shell.
$env:GST_PLUGIN_PATH = "$Ucrt\lib\gstreamer-1.0"
$env:GST_PLUGIN_SYSTEM_PATH = "$Ucrt\lib\gstreamer-1.0"
$env:GST_PLUGIN_SCANNER = "$Ucrt\bin\gst-plugin-scanner.exe"
$env:GDK_PIXBUF_MODULE_FILE = "$Ucrt\lib\gdk-pixbuf-2.0\2.10.0\loaders.cache"
$env:GSETTINGS_SCHEMA_DIR = "$Ucrt\share\glib-2.0\schemas"
