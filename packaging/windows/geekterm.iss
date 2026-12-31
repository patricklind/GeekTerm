; Inno Setup script. Build with:
;   iscc /DAppVersion=0.1.0 packaging\windows\geekterm.iss
; One installer for x64 and ARM64. Installs for the current user by default,
; which needs no administrator rights.
#ifndef AppVersion
  #error Pass /DAppVersion=x.y.z
#endif

[Setup]
AppId={{7D3E0F0B-5B0C-4E39-9C1E-6A0C3B6E52D1}
AppName=GeekTerm
AppVersion={#AppVersion}
AppPublisher=GeekTerm contributors
DefaultDirName={autopf}\GeekTerm
DefaultGroupName=GeekTerm
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
ArchitecturesAllowed=x64compatible or arm64
ArchitecturesInstallIn64BitMode=x64compatible or arm64
MinVersion=10.0.17763
AppMutex=wails-app-io.github.geekterm.desktop-sim
SetupIconFile=GeekTerm.ico
UninstallDisplayIcon={app}\GeekTerm.exe
LicenseFile=..\..\LICENSE
OutputDir=..\..\build
OutputBaseFilename=GeekTerm-{#AppVersion}-setup
Compression=lzma2
SolidCompression=yes
WizardStyle=modern

[Languages]
Name: "en"; MessagesFile: "compiler:Default.isl"
Name: "da"; MessagesFile: "compiler:Languages\Danish.isl"
Name: "sv"; MessagesFile: "compiler:Languages\Swedish.isl"
Name: "nb"; MessagesFile: "compiler:Languages\Norwegian.isl"
Name: "fi"; MessagesFile: "compiler:Languages\Finnish.isl"
Name: "de"; MessagesFile: "compiler:Languages\German.isl"
Name: "fr"; MessagesFile: "compiler:Languages\French.isl"
Name: "es"; MessagesFile: "compiler:Languages\Spanish.isl"
Name: "it"; MessagesFile: "compiler:Languages\Italian.isl"
Name: "nl"; MessagesFile: "compiler:Languages\Dutch.isl"
Name: "pl"; MessagesFile: "compiler:Languages\Polish.isl"
Name: "pt"; MessagesFile: "compiler:Languages\BrazilianPortuguese.isl"
; Inno Setup has no Faroese, and no Icelandic since 6.5. They get English here.

[CustomMessages]
en.WebView=Installing the Microsoft Edge WebView2 Runtime...
da.WebView=Installerer Microsoft Edge WebView2 Runtime...
sv.WebView=Installerar Microsoft Edge WebView2 Runtime...
nb.WebView=Installerer Microsoft Edge WebView2 Runtime...
fi.WebView=Asennetaan Microsoft Edge WebView2 Runtime...
de.WebView=Microsoft Edge WebView2 Runtime wird installiert...
fr.WebView=Installation de Microsoft Edge WebView2 Runtime...
es.WebView=Instalando Microsoft Edge WebView2 Runtime...
it.WebView=Installazione di Microsoft Edge WebView2 Runtime...
nl.WebView=Microsoft Edge WebView2 Runtime installeren...
pl.WebView=Instalowanie Microsoft Edge WebView2 Runtime...
pt.WebView=Instalando o Microsoft Edge WebView2 Runtime...

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; Flags: unchecked

[Files]
Source: "..\..\build\windows\amd64\GeekTerm.exe"; DestDir: "{app}"; Check: not IsArm64; Flags: ignoreversion
Source: "..\..\build\windows\arm64\GeekTerm.exe"; DestDir: "{app}"; Check: IsArm64; Flags: ignoreversion
Source: "..\..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\build\THIRD-PARTY-LICENSES.txt"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\build\windows\MicrosoftEdgeWebview2Setup.exe"; DestDir: "{tmp}"; Check: NeedsWebView; Flags: deleteafterinstall

[Icons]
Name: "{group}\GeekTerm"; Filename: "{app}\GeekTerm.exe"
Name: "{autodesktop}\GeekTerm"; Filename: "{app}\GeekTerm.exe"; Tasks: desktopicon

[Run]
; Downloads the runtime from Microsoft. Windows 11 already has it.
Filename: "{tmp}\MicrosoftEdgeWebview2Setup.exe"; Parameters: "/silent /install"; StatusMsg: "{cm:WebView}"; Check: NeedsWebView
Filename: "{app}\GeekTerm.exe"; Description: "{cm:LaunchProgram,GeekTerm}"; Flags: nowait postinstall skipifsilent

[Code]
function HasWebView(Root: Integer; Key: String): Boolean;
var
  V: String;
begin
  Result := RegQueryStringValue(Root, Key + '\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}', 'pv', V)
    and (V <> '') and (V <> '0.0.0.0');
end;

function NeedsWebView: Boolean;
begin
  Result := not (HasWebView(HKLM32, 'SOFTWARE') or HasWebView(HKLM64, 'SOFTWARE') or HasWebView(HKCU, 'Software'));
end;
