; Inno Setup script for memer (Windows 11).
; Build: scripts\installer.ps1  (runs ISCC.exe installer.iss)
; Output: installer-out\memer-setup.exe
;
; The installer is self-contained: memer.exe (UI is WebView2, which ships with
; Windows 11), GStreamer fallback plugins for the native video window,
; ffmpeg.exe and ffprobe.exe.
; Per-user install: no admin rights needed.

#define AppName "memer"
#define AppVersion "1.0.0"

[Setup]
AppId={{6C1B7E2A-5D43-4B8F-9A21-0F5B2C7D9E41}
AppName={#AppName}
AppVersion={#AppVersion}
AppPublisher=memer
DefaultDirName={localappdata}\Programs\memer
DefaultGroupName=memer
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
OutputDir=installer-out
OutputBaseFilename=memer-setup
SetupIconFile=assets\memer.ico
UninstallDisplayIcon={app}\memer.exe
Compression=lzma2/max
SolidCompression=yes
WizardStyle=modern
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
VersionInfoVersion=1.0.0
VersionInfoDescription=memer installer
ShowLanguageDialog=auto

[Languages]
Name: "russian"; MessagesFile: "compiler:Languages\Russian.isl"
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked

[Files]
Source: "dist\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs

[Icons]
Name: "{group}\memer"; Filename: "{app}\memer.exe"
Name: "{autodesktop}\memer"; Filename: "{app}\memer.exe"; Tasks: desktopicon

[Run]
Filename: "{app}\memer.exe"; Description: "{cm:LaunchProgram,memer}"; Flags: nowait postinstall skipifsilent
