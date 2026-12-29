#define Version GetEnv("VERSION")
#ifdef CLI
  #define Product "Synlink CLI"
#else
  #define Product "Synlink"
#endif

[Setup]
AppName={#Product}
AppVersion={#Version}
AppPublisher=Synlink contributors
AppPublisherURL=https://github.com/Nazumeki/synlink
VersionInfoVersion={#GetEnv("BUILD_NAME")}.{#GetEnv("GITHUB_RUN_NUMBER")}
DefaultDirName={autopf}\{#Product}
PrivilegesRequired=lowest
DisableProgramGroupPage=yes
WizardStyle=modern
SourceDir=..\..
SetupIconFile=gui\windows\runner\resources\app_icon.ico
OutputDir=dist
Compression=lzma2
SolidCompression=yes
#ifdef CLI
OutputBaseFilename=synlink-cli-{#Version}-windows-setup
ArchitecturesAllowed=x64os or arm64
ArchitecturesInstallIn64BitMode=x64os or arm64
ChangesEnvironment=yes
DisableDirPage=yes
#else
OutputBaseFilename=synlink-app-{#Version}-windows-amd64-setup
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
UninstallDisplayIcon={app}\synlink.exe
#endif

[Files]
Source: "LICENSE"; DestDir: "{app}"; Flags: ignoreversion
Source: "THIRD-PARTY-NOTICES"; DestDir: "{app}"; Flags: ignoreversion
#ifdef CLI
Source: "{#CliDir}\amd64\synlink.exe"; DestDir: "{app}"; Check: not IsArm64; Flags: ignoreversion
Source: "{#CliDir}\arm64\synlink.exe"; DestDir: "{app}"; Check: IsArm64; Flags: ignoreversion
#else
Source: "gui\build\windows\x64\runner\Release\*"; DestDir: "{app}"; Excludes: "\LICENSE,\THIRD-PARTY-NOTICES,*.pdb"; Flags: ignoreversion recursesubdirs
Source: "{#CrtDir}\*.dll"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\Synlink"; Filename: "{app}\synlink.exe"

[Run]
Filename: "{app}\synlink.exe"; Description: "{cm:LaunchProgram,Synlink}"; Flags: nowait postinstall skipifsilent
#endif

#ifdef CLI
[Code]
// Match a whole PATH entry, including when it is the first or last one.
procedure UpdatePath(Installing: Boolean);
var
  Path, Dir: String;
  Index: Integer;
begin
  Path := '';
  if RegValueExists(HKCU, 'Environment', 'Path') and
     not RegQueryStringValue(HKCU, 'Environment', 'Path', Path) then
    RaiseException('Cannot read the user PATH.');
  Dir := ExpandConstant('{app}');
  Index := Pos(';' + Uppercase(Dir) + ';', ';' + Uppercase(Path) + ';');
  if Installing and (Index = 0) then begin
    if Path <> '' then Path := Path + ';';
    Path := Path + Dir;
  end else if not Installing and (Index > 0) then begin
    if Index > 1 then Delete(Path, Index - 1, Length(Dir) + 1)
    else Delete(Path, 1, Length(Dir) + 1);
  end else Exit;
  if not RegWriteExpandStringValue(HKCU, 'Environment', 'Path', Path) then
    RaiseException('Cannot update the user PATH.');
end;

procedure CurStepChanged(Step: TSetupStep);
begin
  if Step = ssPostInstall then UpdatePath(True);
end;

procedure CurUninstallStepChanged(Step: TUninstallStep);
begin
  if Step = usUninstall then UpdatePath(False);
end;
#endif
