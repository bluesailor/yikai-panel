; Yikai Panel release installer (Go panel). Inno Setup 6.
;
; One installer covers three cases:
;   * clean install into a new directory;
;   * upgrade of the .NET panel (0.9.3 and earlier) in place: the same AppId
;     continues the existing product entry, the environment is backed up,
;     stopped, handed to the Go panel and verified, and a failed verification
;     returns to the old panel automatically;
;   * reinstall/update of an existing Go panel.
;
; Existing data is reused where it is. Components that are already installed
; (web servers, MySQL, PHP branches including legacy 8.0/8.2/8.3 and a legacy
; 8.5) are left untouched; only missing components are added. The old
; executable stays in soft\panel for rollback.
#ifndef Payload
 #error Payload is required
#endif
#ifndef OutputDir
 #error OutputDir is required
#endif
#ifndef AppVersion
 #error AppVersion is required
#endif
#ifndef Compress
 #define Compress "lzma2/max"
#endif
#define AppName "易开面板"
#define AppExeName "YikaiPanel-Go.exe"
[Setup]
AppId={{8F1C0A64-7B2E-4E6B-9C3A-5D1E7F2A9B44}
AppName={#AppName}
AppVersion={#AppVersion}
AppVerName={#AppName} {#AppVersion}
AppPublisher={#AppName}
VersionInfoVersion={#AppVersion}.0
VersionInfoProductName={#AppName}
VersionInfoProductVersion={#AppVersion}
VersionInfoDescription={#AppName} {#AppVersion} Setup
DefaultDirName={code:GetDefaultDir}
DisableDirPage=no
UsePreviousAppDir=yes
DisableProgramGroupPage=yes
ShowLanguageDialog=no
LanguageDetectionMethod=uilanguage
DefaultGroupName={#AppName}
AllowNoIcons=yes
PrivilegesRequired=lowest
; The bundled Go executable requires Windows 10 or Windows Server 2016.
MinVersion=10.0
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
WizardStyle=modern
SetupLogging=yes
Compression={#Compress}
SolidCompression=yes
OutputDir={#OutputDir}
OutputBaseFilename=YikaiPanel-{#AppVersion}-setup-x64
SetupIconFile=..\..\src\Assets\app.ico
UninstallDisplayName={#AppName} {#AppVersion}
UninstallDisplayIcon={app}\soft\panel\{#AppExeName}
; Each installation writes a fresh uninstall log. The log of the .NET
; package listed its PHP 8.0 / 8.2 branches and would delete them; the
; uninstall code below removes this product's directories explicitly instead.
UninstallLogMode=overwrite
; Inno Setup 6.5 and later enable Windows RedirectionGuard on Setup and
; Uninstall, and every process they start inherits it. Under that restriction
; a web server, PHP or the old panel cannot enter project folders that are
; junctions created by an ordinary user, a common way to keep sites on
; another disk. This installer starts the environment to verify an upgrade and
; runs without elevation, so the guard is switched off. The migration also
; refuses to begin when a project folder is unreachable from its process.
RedirectionGuard=no
CloseApplications=no
RestartApplications=no
[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"
Name: "chinese"; MessagesFile: "..\release-0.7.0\installer\ChineseSimplified.isl"
Name: "japanese"; MessagesFile: "compiler:Languages\Japanese.isl"
[CustomMessages]
english.CreateDesktopIcon=Create a desktop shortcut
english.LaunchApp=Start Yikai Panel
english.ConfirmUpgrade=An existing Yikai Panel installation was found in this folder.%n%nSetup will back up its configuration and databases, stop the running websites and databases for a short time, switch to the new panel and check that every project still works. Your projects, databases, certificates and PHP versions are kept. If the check fails, the previous panel is restored automatically.%n%nContinue?
english.UpgradeCancelled=The existing installation was not changed.
english.PrepareFailed=The existing installation could not be prepared, so nothing was changed and the previous panel keeps running.%n%nDetails: %1
english.FinishFailed=The new panel did not pass verification. The previous panel was restored and your data is unchanged.%n%nDetails: %1
english.ShutdownFailed=Yikai Panel could not stop the running environment. Close the panel from its tray menu and try again.
english.KeepData=Keep your websites and databases?%n%nYes: remove only the Yikai Panel programs. wwwroot (websites), data (databases), backups, config and the PHP versions your projects use are kept.%nNo: delete websites, databases and backups as well. This cannot be undone.
chinese.CreateDesktopIcon=创建桌面快捷方式
chinese.LaunchApp=启动易开面板
chinese.ConfirmUpgrade=此文件夹中已有易开面板。%n%n安装程序会先备份配置和数据库，短暂停止正在运行的网站和数据库，切换到新版面板，并检查每个项目是否仍然正常。项目、数据库、证书和 PHP 版本都会保留；如果检查未通过，会自动恢复到原来的面板。%n%n是否继续？
chinese.UpgradeCancelled=现有安装没有任何改动。
chinese.PrepareFailed=无法完成升级前的准备，因此没有做任何改动，原来的面板继续运行。%n%n详情：%1
chinese.FinishFailed=新版面板未通过检查，已恢复到原来的面板，数据没有变化。%n%n详情：%1
chinese.ShutdownFailed=易开面板无法停止正在运行的环境。请从托盘菜单退出面板后重试。
chinese.KeepData=是否保留网站文件和数据库？%n%n是：只移除易开面板程序，保留 wwwroot（网站）、data（数据库）、backups（备份）、config（配置）以及项目正在使用的 PHP 版本。%n否：连同网站、数据库和备份一起删除，无法恢复。
japanese.CreateDesktopIcon=デスクトップにショートカットを作成
japanese.LaunchApp=易开面板を起動
japanese.ConfirmUpgrade=このフォルダーには既に易开面板がインストールされています。%n%nセットアップは設定とデータベースをバックアップし、実行中のサイトとデータベースを短時間停止して新しいパネルへ切り替え、すべてのプロジェクトが動作することを確認します。プロジェクト、データベース、証明書、PHP バージョンは保持されます。確認に失敗した場合は、以前のパネルへ自動的に戻します。%n%n続行しますか？
japanese.UpgradeCancelled=既存のインストールは変更されていません。
japanese.PrepareFailed=既存のインストールを準備できなかったため、何も変更していません。以前のパネルはそのまま動作します。%n%n詳細: %1
japanese.FinishFailed=新しいパネルは確認に合格しませんでした。以前のパネルへ戻し、データは変更されていません。%n%n詳細: %1
japanese.ShutdownFailed=易开面板は実行中の環境を停止できませんでした。トレイメニューからパネルを終了して、もう一度お試しください。
japanese.KeepData=サイトとデータベースを残しますか？%n%nはい: 易开面板のプログラムだけを削除します。wwwroot（サイト）、data（データベース）、backups、config、プロジェクトが使用している PHP バージョンは残ります。%nいいえ: サイト、データベース、バックアップも削除します。元に戻せません。
[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"
[Files]
; Extracted before anything else to prepare an existing installation.
Source: "{#Payload}\soft\panel\{#AppExeName}"; Flags: dontcopy
Source: "{#Payload}\soft\panel\*"; DestDir: "{app}\soft\panel"; Flags: ignoreversion recursesubdirs createallsubdirs
Source: "{#Payload}\THIRD-PARTY-NOTICES.md"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#Payload}\soft\php\8.4\*"; DestDir: "{app}\soft\php\8.4"; Flags: ignoreversion recursesubdirs createallsubdirs; Check: Wanted('php84')
Source: "{#Payload}\soft\php\8.5\*"; DestDir: "{app}\soft\php\8.5"; Flags: ignoreversion recursesubdirs createallsubdirs; Check: Wanted('php85')
Source: "{#Payload}\soft\php\8.6\*"; DestDir: "{app}\soft\php\8.6"; Flags: ignoreversion recursesubdirs createallsubdirs; Check: Wanted('php86')
Source: "{#Payload}\soft\nginx\*"; DestDir: "{app}\soft\nginx"; Flags: ignoreversion recursesubdirs createallsubdirs; Check: Wanted('nginx')
Source: "{#Payload}\soft\mysql\8.0\*"; DestDir: "{app}\soft\mysql\8.0"; Flags: ignoreversion recursesubdirs createallsubdirs; Check: Wanted('mysql80')
Source: "{#Payload}\soft\mysql\5.7\*"; DestDir: "{app}\soft\mysql\5.7"; Flags: ignoreversion recursesubdirs createallsubdirs skipifsourcedoesntexist; Check: Wanted('mysql57')
Source: "{#Payload}\soft\apache\2.4.39\*"; DestDir: "{app}\soft\apache\2.4.39"; Flags: ignoreversion recursesubdirs createallsubdirs skipifsourcedoesntexist; Check: Wanted('apache')
Source: "{#Payload}\soft\heidisql\*"; DestDir: "{app}\soft\heidisql"; Flags: ignoreversion recursesubdirs createallsubdirs skipifsourcedoesntexist; Check: Wanted('heidisql')
Source: "{#Payload}\soft\sftpgo\*"; DestDir: "{app}\soft\sftpgo"; Flags: ignoreversion recursesubdirs createallsubdirs; Check: Wanted('sftpgo')
Source: "{#Payload}\soft\db-manager\vendor\*"; DestDir: "{app}\soft\db-manager\vendor"; Flags: ignoreversion recursesubdirs createallsubdirs; Check: Wanted('dbvendor')
[Dirs]
Name: "{app}\soft\nginx\logs"
Name: "{app}\soft\nginx\temp"
#if FileExists(Payload + "\soft\apache\2.4.39\bin\httpd.exe")
Name: "{app}\soft\apache\2.4.39\logs"
#endif
Name: "{app}\config"; Flags: uninsneveruninstall
Name: "{app}\config\ssl"; Flags: uninsneveruninstall
Name: "{app}\wwwroot"; Flags: uninsneveruninstall
Name: "{app}\data"; Flags: uninsneveruninstall
Name: "{app}\backups"; Flags: uninsneveruninstall
Name: "{app}\logs"
Name: "{app}\temp"
[Icons]
Name: "{group}\{#AppName}"; Filename: "{app}\soft\panel\{#AppExeName}"; IconFilename: "{app}\soft\panel\{#AppExeName}"
Name: "{autodesktop}\{#AppName}"; Filename: "{app}\soft\panel\{#AppExeName}"; IconFilename: "{app}\soft\panel\{#AppExeName}"; Tasks: desktopicon
[Run]
Filename: "{app}\soft\panel\{#AppExeName}"; Description: "{cm:LaunchApp}"; Flags: nowait postinstall skipifsilent; Check: MigrationSucceeded
[Code]
const
  ComponentNames = 'php84,php85,php86,nginx,mysql80,mysql57,apache,heidisql,dbvendor,sftpgo';
var
  Decided, Prepared, MigrationFailed, DeleteUserData: Boolean;
  Present: TStringList;

function GetDefaultDir(Param: String): String;
begin
  if DirExists('D:\') then Result := 'D:\yikai' else Result := ExpandConstant('{sd}\yikai');
end;

function Marker(const Name: String): String;
begin
  Result := '';
  if Name = 'php84' then Result := 'soft\php\8.4\php-cgi.exe';
  if Name = 'php85' then Result := 'soft\php\8.5\php-cgi.exe';
  if Name = 'php86' then Result := 'soft\php\8.6\php-cgi.exe';
  if Name = 'nginx' then Result := 'soft\nginx\nginx.exe';
  if Name = 'mysql80' then Result := 'soft\mysql\8.0\bin\mysqld.exe';
  if Name = 'mysql57' then Result := 'soft\mysql\5.7\bin\mysqld.exe';
  if Name = 'apache' then Result := 'soft\apache\2.4.39\bin\httpd.exe';
  if Name = 'heidisql' then Result := 'soft\heidisql\heidisql.exe';
  if Name = 'sftpgo' then Result := 'soft\sftpgo\sftpgo.exe';
  if Name = 'dbvendor' then Result := 'soft\db-manager\vendor\adminer.php';
end;

// Components already present when installation starts are never overwritten.
// The decision is taken once, before any file is copied.
procedure Decide();
var
  Names: TStringList;
  I: Integer;
begin
  Present := TStringList.Create;
  Names := TStringList.Create;
  Names.CommaText := ComponentNames;
  for I := 0 to Names.Count - 1 do
    if FileExists(ExpandConstant('{app}\') + Marker(Names[I])) then
    begin
      Present.Add(Names[I]);
      Log('Existing component kept: ' + Names[I]);
    end;
  Names.Free;
  Decided := True;
end;

function Wanted(Name: String): Boolean;
begin
  if not Decided then begin Result := True; Exit; end;
  Result := Present.IndexOf(Name) < 0;
end;

function MigrationSucceeded(): Boolean;
begin
  Result := not MigrationFailed;
end;

function MigrationLog(): String;
begin
  Result := ExpandConstant('{app}\logs\panel-migration.log');
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  Code: Integer;
  App, Tool, Args, Incoming: String;
begin
  Result := '';
  App := ExpandConstant('{app}');
  Decide();
  if not (FileExists(App + '\config\panel.json') or DirExists(App + '\soft\panel')) then Exit;
  if (not WizardSilent()) and (MsgBox(CustomMessage('ConfirmUpgrade'), mbConfirmation, MB_YESNO) <> IDYES) then
  begin
    Result := CustomMessage('UpgradeCancelled');
    Exit;
  end;
  ExtractTemporaryFile('{#AppExeName}');
  Tool := ExpandConstant('{tmp}\{#AppExeName}');
  ForceDirectories(App + '\logs');
  Args := '--root "' + App + '" --migrate-legacy --phase prepare --log "' + MigrationLog() + '" --data-backup ' + ExpandConstant('{param:DATABACKUP|copy}');
  // Bundled components that are missing now arrive with this installation.
  Incoming := '';
  if Wanted('php84') then Incoming := Incoming + 'php8.4,';
  if Wanted('php85') then Incoming := Incoming + 'php8.5,';
  if Wanted('php86') then Incoming := Incoming + 'php8.6,';
  if Wanted('nginx') then Incoming := Incoming + 'nginx,';
  if Wanted('mysql80') then Incoming := Incoming + 'mysql80,';
#if FileExists(Payload + "\soft\mysql\5.7\bin\mysqld.exe")
  if Wanted('mysql57') then Incoming := Incoming + 'mysql57,';
#endif
#if FileExists(Payload + "\soft\apache\2.4.39\bin\httpd.exe")
  if Wanted('apache') then Incoming := Incoming + 'apache,';
#endif
  if Incoming <> '' then Args := Args + ' --incoming ' + Incoming;
  if ExpandConstant('{param:NOLAUNCH|0}') <> '0' then Args := Args + ' --no-launch';
  if (not Exec(Tool, Args, '', SW_HIDE, ewWaitUntilTerminated, Code)) or (Code <> 0) then
  begin
    Log('Preparation of the existing installation failed with code ' + IntToStr(Code));
    Result := FmtMessage(CustomMessage('PrepareFailed'), [MigrationLog()]);
    Exit;
  end;
  Prepared := True;
end;

// Newly installed PHP branches carry a portable root token in php.ini.
function RewriteNewPHP(): Boolean;
var
  Branches, Lines: TArrayOfString;
  I, J, Replaced: Integer;
  Path, NewRoot: String;
begin
  Result := True;
  SetArrayLength(Branches, 3);
  Branches[0] := '8.4'; Branches[1] := '8.5'; Branches[2] := '8.6';
  NewRoot := ExpandConstant('{app}');
  StringChangeEx(NewRoot, '\', '/', True);
  for I := 0 to 2 do
  begin
    if Present.IndexOf('php8' + Copy(Branches[I], 3, 1)) >= 0 then Continue;
    Path := ExpandConstant('{app}\soft\php\') + Branches[I] + '\php.ini';
    if not LoadStringsFromFile(Path, Lines) then begin Result := False; Continue; end;
    Replaced := 0;
    for J := 0 to GetArrayLength(Lines) - 1 do Replaced := Replaced + StringChangeEx(Lines[J], '@YIKAI_ROOT@', NewRoot, True);
    if (Replaced = 0) or (not SaveStringsToUTF8FileWithoutBOM(Path, Lines, False)) then Result := False;
  end;
end;

procedure CurStepChanged(CurStep: TSetupStep);
var
  Code: Integer;
  Args: String;
begin
  if CurStep <> ssPostInstall then Exit;
  if not RewriteNewPHP() then RaiseException('Installed PHP configuration could not be prepared.');
  if not Prepared then Exit;
  Args := '--root "' + ExpandConstant('{app}') + '" --migrate-legacy --phase finish --log "' + MigrationLog() + '"';
  if ExpandConstant('{param:NOLAUNCH|0}') <> '0' then Args := Args + ' --no-launch';
  if (not Exec(ExpandConstant('{app}\soft\panel\{#AppExeName}'), Args, '', SW_HIDE, ewWaitUntilTerminated, Code)) or (Code <> 0) then
  begin
    MigrationFailed := True;
    Log('Verification of the upgraded installation failed with code ' + IntToStr(Code));
    if not WizardSilent() then MsgBox(FmtMessage(CustomMessage('FinishFailed'), [MigrationLog()]), mbError, MB_OK);
  end;
end;

// Automation can tell a rolled-back upgrade from a successful one.
function GetCustomSetupExitCode(): Integer;
begin
  if MigrationFailed then Result := 3 else Result := 0;
end;

function InitializeUninstall(): Boolean;
var
  Code: Integer;
  Exe: String;
begin
  Result := True;
  DeleteUserData := False;
  Exe := ExpandConstant('{app}\soft\panel\{#AppExeName}');
  if FileExists(Exe) then
    if (not Exec(Exe, '--root "' + ExpandConstant('{app}') + '" --shutdown', '', SW_HIDE, ewWaitUntilTerminated, Code)) or (Code <> 0) then
    begin
      if not UninstallSilent() then MsgBox(CustomMessage('ShutdownFailed'), mbError, MB_OK);
      Result := False;
      Exit;
    end;
  // Deleting data is irreversible: a silent uninstall always keeps it.
  if UninstallSilent() then Exit;
  DeleteUserData := (MsgBox(CustomMessage('KeepData'), mbConfirmation, MB_YESNO) = IDNO);
end;

procedure RemoveTree(const Relative: String);
begin
  DelTree(ExpandConstant('{app}\') + Relative, True, True, True);
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
var
  Names: TStringList;
  I: Integer;
begin
  if CurUninstallStep <> usUninstall then Exit;
  // Programs and bundled components go. PHP branches that are not part of
  // this package (8.0 / 8.2 / 8.3 from earlier releases) stay with the kept
  // projects, so a later reinstall can run them again.
  Names := TStringList.Create;
  Names.CommaText := 'soft\panel,soft\nginx,soft\apache,soft\mysql,soft\db-manager,soft\heidisql,soft\cache,soft\packages,soft\phpmyadmin,soft\prerequisites,soft\php\8.4,soft\php\8.5,soft\php\8.6,logs,temp';
  for I := 0 to Names.Count - 1 do RemoveTree(Names[I]);
  Names.Free;
  if DeleteUserData then
  begin
    RemoveTree('soft');
    RemoveTree('wwwroot');
    RemoveTree('data');
    RemoveTree('backups');
    RemoveTree('config');
  end;
  RemoveDir(ExpandConstant('{app}\soft\php'));
  RemoveDir(ExpandConstant('{app}\soft'));
end;
