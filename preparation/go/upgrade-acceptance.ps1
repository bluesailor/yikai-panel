param(
 [ValidateSet('upgrade','failures')][string]$Scenario='upgrade',
 [ValidateSet('apache','nginx')][string]$WebServer='apache',
 [string]$Installer,
 [string]$LegacyInstaller='D:/yikai/packages/YikaiPanel-0.9.3-setup-x64.exe',
 [string]$Root=(Join-Path $PSScriptRoot ('../../artifacts/go/upgrade-check-'+(Get-Date -Format 'yyyyMMdd-HHmmss'))),
 [int]$PortBase=18100,
 [switch]$AbortAfterSetup
)
# Real upgrade rehearsal: installs the published .NET 0.9.3 package into an
# isolated directory, builds projects on PHP 8.0 / 8.2 / 8.5 with MySQL 8.0,
# MySQL 5.7, SQLite and HTTPS, then runs the Go release installer over it.
#
#   upgrade   in-place upgrade with a panel window open, verification, Go
#             operation, rollback to 0.9.3, second upgrade, data-preserving
#             uninstall, reinstall over the kept data
#   failures  blocked preparation, a locked database file during backup, data
#             changed while stopped, a service that cannot start: each must
#             leave the 0.9.3 environment running
#
# Works in Windows PowerShell 5.1 and PowerShell 7. Uses its own ports and
# never touches another installation. The report holds check names only.
$ErrorActionPreference='Stop'
if([IO.File]::ReadAllText((Join-Path $PSScriptRoot '../../internal/version/version.go')) -notmatch 'const Number = "(\d+\.\d+\.\d+)"'){throw 'No release version'}
$taskVersion=$Matches[1]
if(!$Installer){$Installer=Join-Path $PSScriptRoot "../../artifacts/go/release-$taskVersion/YikaiPanel-$taskVersion-setup-x64.exe"}
$Root=[IO.Path]::GetFullPath($Root);$Installer=[IO.Path]::GetFullPath($Installer);$LegacyInstaller=[IO.Path]::GetFullPath($LegacyInstaller)
$taskAllowed=[IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../../artifacts/go'))+'\'
if(!$Root.StartsWith($taskAllowed,[StringComparison]::OrdinalIgnoreCase) -or (Test-Path -LiteralPath $Root)){throw 'Use a new isolated directory below artifacts/go'}
foreach($taskFile in @($Installer,$LegacyInstaller)){if(!(Test-Path -LiteralPath $taskFile)){throw "Missing installer: $taskFile"}}
$taskUninstallKey='HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\{8F1C0A64-7B2E-4E6B-9C3A-5D1E7F2A9B44}_is1'
if(Test-Path -LiteralPath $taskUninstallKey){throw 'A Yikai Panel installation is registered for this user; the rehearsal would replace its uninstall entry'}
$taskLegacy=Join-Path $Root 'soft\panel\YikaiLocal.exe'
$taskGo=Join-Path $Root 'soft\panel\YikaiPanel-Go.exe'
$taskShared=$PortBase+80
$taskPassed=[Collections.Generic.List[string]]::new()
$taskTimings=[ordered]@{}
function Assert-Upgrade([bool]$ok,[string]$name){if(!$ok){throw "FAIL: $name"};$taskPassed.Add($name);Write-Output "PASS: $name"}
function Invoke-Tool([string]$exe,[string[]]$ToolArgs,[int]$Seconds=900){
 # Both panels are GUI-subsystem programs and leave services running, so wait
 # for the launched process only, never for its process tree.
 $taskProcess=Start-Process -FilePath $exe -ArgumentList $ToolArgs -PassThru -WindowStyle Hidden
 if(!$taskProcess.WaitForExit($Seconds*1000)){throw "Timed out: $([IO.Path]::GetFileName($exe)) $($ToolArgs[0])"}
 $taskProcess.ExitCode
}
function Invoke-Legacy([string[]]$PanelArgs){$taskCode=Invoke-Tool $taskLegacy (@('--root',('"'+$Root+'"'))+$PanelArgs);if($taskCode -ne 0){throw "Legacy panel failed: $($PanelArgs[0])"}}
function Invoke-Go([string[]]$PanelArgs){Invoke-Tool $taskGo (@('--root',('"'+$Root+'"'))+$PanelArgs)}
function Invoke-Setup([string]$exe,[string]$log,[string[]]$Extra=@()){
 Invoke-Tool $exe (@('/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART','/NOICONS','/MERGETASKS="!desktopicon"',('/DIR="'+$Root+'"'),('/LOG="'+$log+'"'))+$Extra) 1800
}
function Get-Config(){Get-Content -LiteralPath (Join-Path $Root 'config\panel.json') -Raw -Encoding UTF8|ConvertFrom-Json}
function Get-Ledger(){
 # Windows PowerShell 5.1 emits a JSON array as one object; enumerate it explicitly.
 $taskPath=Join-Path $Root 'temp\panel-processes.json';if(!(Test-Path -LiteralPath $taskPath)){return}
 $taskEntries=Get-Content -LiteralPath $taskPath -Raw|ConvertFrom-Json
 foreach($taskEntry in $taskEntries){$taskEntry}
}
function Get-RootProcesses(){@(Get-CimInstance Win32_Process|Where-Object {$_.ExecutablePath -and $_.ExecutablePath.StartsWith($Root+'\',[StringComparison]::OrdinalIgnoreCase)})}
function Get-Phase(){$taskPath=Join-Path $Root 'config\migration.json';if(!(Test-Path -LiteralPath $taskPath)){return ''};(Get-Content -LiteralPath $taskPath -Raw|ConvertFrom-Json).phase}
function Get-TreeHash([string]$Path,[string[]]$Exclude=@()){
 # One hash over relative names, sizes and contents.
 $taskSha=[Security.Cryptography.SHA256]::Create();$taskLines=[Collections.Generic.List[string]]::new()
 foreach($taskItem in Get-ChildItem -LiteralPath $Path -Recurse -File -Force|Sort-Object FullName){
  $taskRelative=$taskItem.FullName.Substring($Path.Length)
  if($Exclude|Where-Object {$taskRelative -like $_}){continue}
  $taskLines.Add($taskRelative+'|'+$taskItem.Length+'|'+(Get-FileHash -LiteralPath $taskItem.FullName -Algorithm SHA256).Hash)
 }
 [BitConverter]::ToString($taskSha.ComputeHash([Text.Encoding]::UTF8.GetBytes($taskLines -join "`n"))).Replace('-','')
}
function Test-OwnListener([int]$Port){
 # Another installation on this machine may listen on the same default port; never talk to it.
 $taskListener=Get-NetTCPConnection -State Listen -LocalPort $Port -ErrorAction SilentlyContinue|Select-Object -First 1
 if(!$taskListener){return $false}
 $taskOwner=Get-CimInstance Win32_Process -Filter ("ProcessId="+$taskListener.OwningProcess)
 [bool]($taskOwner -and $taskOwner.ExecutablePath -and $taskOwner.ExecutablePath.StartsWith($Root+'\',[StringComparison]::OrdinalIgnoreCase))
}
function Get-OwnPort($Site){
 # Shared port when this fixture's web server owns it, else the project port when owned, else 0 (no request possible).
 if($Site.https){if(Test-OwnListener $Site.httpsPort){return $Site.httpsPort};return 0}
 if(Test-OwnListener $taskShared){return $taskShared}
 if(Test-OwnListener $Site.httpPort){return $Site.httpPort}
 0
}
function Get-Site([string]$Name){
 # Requests go to this fixture's own web server; the Host header selects the project.
 $taskSite=(Get-Config).sites|Where-Object {$_.id -eq $Name -or $_.domain -eq ($Name+'.localhost')}|Select-Object -First 1
 if(!$taskSite){return @{code='000';body=''}}
 $taskBody=Join-Path $Root ('temp\acceptance-'+$Name+'.txt')
 if(Test-Path -LiteralPath $taskBody){Remove-Item -LiteralPath $taskBody}
 if((Get-OwnPort $taskSite) -eq 0){return @{code='000';body=''}}
 if($taskSite.https){$taskCode=& curl.exe -s -k -m 60 -o $taskBody -w '%{http_code}' --resolve ($taskSite.domain+':'+$taskSite.httpsPort+':127.0.0.1') ('https://'+$taskSite.domain+':'+$taskSite.httpsPort+'/')}
 else{
  $taskPort=$taskSite.httpPort
  $taskPort=Get-OwnPort $taskSite
  $taskCode=& curl.exe -s -m 60 -o $taskBody -w '%{http_code}' -H ('Host: '+$taskSite.domain) ('http://127.0.0.1:'+$taskPort+'/')
 }
 $taskText='';if(Test-Path -LiteralPath $taskBody){$taskText=[IO.File]::ReadAllText($taskBody)}
 @{code=($taskCode -join '');body=$taskText}
}
$taskSites=[ordered]@{a80='8.0';b82='8.2';c85='8.5';d82='8.2';j82='8.2'}
# j82 lives outside the installation behind a junction created by an ordinary user,
# the way sites are often kept on another disk.
$taskExternal=$Root+'-external'
$taskJunction=Join-Path $taskExternal 'www\j82.localhost'
$taskJunctionTarget=Join-Path $taskExternal 'real\j82.localhost'
$taskEmptyCode=''
function Assert-Sites([string]$stage,[hashtable]$Expect=$null){
 # The project with an empty document root must keep answering the way it did under 0.9.3.
 $taskEmpty=(Get-Site 'e00').code
 if(!$script:taskEmptyCode){$script:taskEmptyCode=$taskEmpty}
 Assert-Upgrade ($taskEmpty -match '^[1-5]\d\d$' -and $taskEmpty -eq $script:taskEmptyCode) ("$stage`: project with an empty document root answers "+$script:taskEmptyCode+' as under 0.9.3')
 if((Get-Config).webServer -eq 'apache'){
  $taskHt=(Get-Config).sites|Where-Object domain -eq 'b82.localhost';$taskHtPort=Get-OwnPort $taskHt
  $taskHeaders='';$taskDenied='000'
  if($taskHtPort -ne 0){$taskHeaderFile=Join-Path $Root 'temp\acceptance-headers.txt';[void](& curl.exe -s -m 60 -D $taskHeaderFile -o NUL -H 'Host: b82.localhost' ('http://127.0.0.1:'+$taskHtPort+'/'));if(Test-Path -LiteralPath $taskHeaderFile){$taskHeaders=[IO.File]::ReadAllText($taskHeaderFile)};$taskDenied=(& curl.exe -s -m 60 -o NUL -w '%{http_code}' -H 'Host: b82.localhost' ('http://127.0.0.1:'+$taskHtPort+'/asset.txt')) -join ''}
  Assert-Upgrade ($taskHeaders -match '(?im)^X-Yikai-Acceptance:\s*htaccess' -and $taskHeaders -match '(?im)^Expires:' -and $taskDenied -eq '403') "$stage`: .htaccess directives of headers, expires, env, filter and access_compat modules are honoured"
 }
 foreach($taskName in $taskSites.Keys){
  $taskBranch=$taskSites[$taskName];if($Expect -and $Expect[$taskName]){$taskBranch=$Expect[$taskName]}
  $taskAnswer=Get-Site $taskName
  Assert-Upgrade ($taskAnswer.code -eq '200' -and $taskAnswer.body -match ('^ok php='+[regex]::Escape($taskBranch)+'\.\d+ marker=preserved-'+$taskName+'\.localhost$')) "$stage`: $taskName answers 200 on PHP $taskBranch with its database row"
 }
}
function Get-Snapshot(){
 @{
  panel=(Get-FileHash -LiteralPath (Join-Path $Root 'config\panel.json') -Algorithm SHA256).Hash
  ssl=Get-TreeHash (Join-Path $Root 'config\ssl')
  sites=Get-TreeHash (Join-Path $Root 'wwwroot') @('*\storage\*','*.sqlite*','*\cache\*','*\runtime\*','*\logs\*')
  external=Get-TreeHash $taskJunctionTarget @('*\storage\*','*.sqlite*')
  php80=Get-TreeHash (Join-Path $Root 'soft\php\8.0');php82=Get-TreeHash (Join-Path $Root 'soft\php\8.2');php85=Get-TreeHash (Join-Path $Root 'soft\php\8.5')
  legacy=(Get-FileHash -LiteralPath $taskLegacy -Algorithm SHA256).Hash
 }
}
function Assert-NoSecrets([string]$stage){
 $taskConfig=Get-Config
 $taskSecrets=@($taskConfig.mysqlPassword,$taskConfig.mysql80Password,$taskConfig.mysql57Password,$taskConfig.cmsAdminPassword)+@($taskConfig.sites|ForEach-Object {$_.databasePassword})|Where-Object {$_ -and $_.Length -ge 8}|Sort-Object -Unique
 $taskFiles=@(Get-ChildItem -LiteralPath (Join-Path $Root 'logs') -Filter 'panel-migration.log')+@(Get-ChildItem -LiteralPath (Join-Path $Root 'backups') -Filter 'state.json' -Recurse)+@(Get-ChildItem -LiteralPath (Split-Path $Root) -Filter ((Split-Path $Root -Leaf)+'-*.log'))
 $taskLeaks=0
 foreach($taskFile in $taskFiles){$taskText=[IO.File]::ReadAllText($taskFile.FullName);foreach($taskSecret in $taskSecrets){if($taskText.Contains($taskSecret)){$taskLeaks++}}}
 Assert-Upgrade ($taskSecrets.Count -gt 0 -and $taskFiles.Count -ge 2 -and $taskLeaks -eq 0) "$stage`: migration log, state and installer logs contain no stored password"
}
function Stop-Fixture(){
 # Only processes whose executable is inside this fixture are ever stopped.
 if(Test-Path -LiteralPath $taskGo){try{[void](Invoke-Go @('--shutdown'))}catch{}}
 elseif(Test-Path -LiteralPath $taskLegacy){
  # The .NET panel stops every process its ledger lists without checking where the executable lives.
  if(@(Get-Ledger|Where-Object {!$_.Executable.StartsWith($Root+'\',[StringComparison]::OrdinalIgnoreCase)}).Count -eq 0){try{Invoke-Legacy @('--stop')}catch{}}
 }
 Start-Sleep -Seconds 2
 foreach($taskProcess in Get-RootProcesses){Stop-Process -Id $taskProcess.ProcessId -Force -ErrorAction SilentlyContinue}
}
function New-Fixture(){
 $taskCode=Invoke-Setup $LegacyInstaller ($Root+'-legacy-install.log')
 Assert-Upgrade ($taskCode -eq 0 -and (Get-Item -LiteralPath $taskLegacy).VersionInfo.FileVersion -eq '0.9.3.0') 'published 0.9.3 package installs the .NET panel'
 Assert-Upgrade ((Get-ItemProperty -LiteralPath $taskUninstallKey).DisplayVersion -eq '0.9.3') '0.9.3 is the registered product version'
 $taskConfig=@{schemaVersion=2;autoStart=$false;webServer=$WebServer;sharedHttpPort=$taskShared;dbManagerPort=($PortBase+78);dbFastCgiPort=($PortBase+84);mysql57Port=($PortBase+57);mysql80Port=($PortBase+58);sites=@()}
 [IO.File]::WriteAllText((Join-Path $Root 'config\panel.json'),($taskConfig|ConvertTo-Json -Depth 20),[Text.UTF8Encoding]::new($false))
 Invoke-Legacy @('--create-site','a80','--template','php','--php','8.0','--database','sqlite','--no-auto-install')
 Invoke-Legacy @('--create-site','b82','--template','php','--php','8.2','--database','mysql80','--no-auto-install')
 Invoke-Legacy @('--create-site','c85','--template','php','--php','8.5','--database','mysql57','--no-auto-install')
 Invoke-Legacy @('--create-site','d82','--template','php','--php','8.2','--database','sqlite','--no-auto-install')
 New-Item -ItemType Directory -Force $taskJunctionTarget,(Split-Path $taskJunction)|Out-Null
 & cmd.exe /c mklink /J $taskJunction $taskJunctionTarget|Out-Null
 if($LASTEXITCODE -ne 0 -or (Get-Item -LiteralPath $taskJunction -Force).LinkType -ne 'Junction'){throw 'Cannot create the junction for the external project'}
 Invoke-Legacy @('--create-site','j82','--template','import','--php','8.2','--database','sqlite','--directory',('"'+$taskJunction+'"'),'--no-auto-install')
 Invoke-Legacy @('--create-site','e00','--template','php','--php','8.2','--database','sqlite','--no-auto-install')
 $taskPage=@'
<?php
// Acceptance page: proves the PHP branch, the project settings and the
// project's own database row through the real web server.
mysqli_report(MYSQLI_REPORT_ERROR|MYSQLI_REPORT_STRICT);
try {
    $root = dirname(__DIR__, 2);
    $panel = json_decode(preg_replace('/^\xEF\xBB\xBF/', '', file_get_contents($root.'/config/panel.json')), true, 512, JSON_THROW_ON_ERROR);
    $site = null;
    foreach ($panel['sites'] as $candidate) { if (strcasecmp(basename($candidate['directory']), basename(__DIR__)) === 0) { $site = $candidate; } }
    if (!$site) { throw new Exception('project not registered'); }
    $marker = 'preserved-'.basename(__DIR__);
    if ($site['database'] === 'sqlite') {
        $db = new SQLite3(__DIR__.'/storage/acceptance.sqlite');
        $db->exec('CREATE TABLE IF NOT EXISTS probe (id INTEGER PRIMARY KEY, marker TEXT NOT NULL)');
        if (isset($_GET['seed'])) { $db->exec("INSERT OR REPLACE INTO probe VALUES (1,'".$marker."')"); }
        $value = $db->querySingle('SELECT marker FROM probe WHERE id=1');
    } else {
        $port = $site['database'] === 'mysql57' ? $panel['mysql57Port'] : $panel['mysql80Port'];
        $rootPassword = $panel[$site['database'].'Password'] ?? $panel['mysqlPassword'];
        $db = new mysqli('127.0.0.1', $site['databaseUser'] ?? $panel['mysqlUser'], $site['databasePassword'] ?? $rootPassword, $site['databaseName'], $port);
        $db->query('CREATE TABLE IF NOT EXISTS acceptance_probe (id INT PRIMARY KEY, marker VARCHAR(64) NOT NULL)');
        if (isset($_GET['seed'])) { $db->query("REPLACE INTO acceptance_probe VALUES (1,'".$marker."')"); }
        $value = $db->query('SELECT marker FROM acceptance_probe WHERE id=1')->fetch_row()[0] ?? '';
    }
    echo 'ok php='.PHP_VERSION.' marker='.$value;
} catch (Throwable $error) {
    http_response_code(500);
    echo 'failed';
}
'@
 foreach($taskSite in (Get-Config).sites){
  New-Item -ItemType Directory -Force (Join-Path $taskSite.directory 'storage')|Out-Null
  if($taskSite.domain -eq 'e00.localhost'){
   # Empty document root: how the web server answers a directory without an index file must not change.
   Get-ChildItem -LiteralPath $taskSite.directory -Force|Where-Object Name -ne 'storage'|Remove-Item -Recurse -Force
   continue
  }
  # The page of a project outside the installation cannot derive the root from its own location.
  [IO.File]::WriteAllText((Join-Path $taskSite.directory 'index.php'),$taskPage.Replace('dirname(__DIR__, 2)',("'"+$Root.Replace('\','/')+"'")),[Text.UTF8Encoding]::new($false))
  [IO.File]::WriteAllText((Join-Path $taskSite.directory 'asset.txt'),('static file of '+$taskSite.domain),[Text.UTF8Encoding]::new($false))
  # Directives of mod_headers, mod_expires, mod_env, mod_filter/mod_deflate and mod_access_compat, used the way
  # real projects use them: outside <IfModule>. Apache answers 500 when one of these modules is not loaded.
  [IO.File]::WriteAllText((Join-Path $taskSite.directory '.htaccess'),"Header set X-Yikai-Acceptance `"htaccess`"`nExpiresActive On`nExpiresDefault `"access plus 1 minute`"`nSetEnv YIKAI_ACCEPTANCE 1`nAddOutputFilterByType DEFLATE text/plain`n<Files `"asset.txt`">`nOrder allow,deny`nDeny from all`n</Files>`n",[Text.UTF8Encoding]::new($false))
 }
 Invoke-Legacy @('--https','d82_localhost','on')
 foreach($taskSite in (Get-Config).sites){Invoke-Legacy @('--start-site',$taskSite.id)}
 foreach($taskSite in (Get-Config).sites){
  $taskPort=$taskSite.httpPort;$taskPort=Get-OwnPort $taskSite
  if((Get-OwnPort $taskSite) -eq 0){throw 'A fixture project is not served by this fixture; refusing to send a request to another installation'}
  if($taskSite.https){[void](& curl.exe -s -k -m 60 -o NUL --resolve ($taskSite.domain+':'+$taskSite.httpsPort+':127.0.0.1') ('https://'+$taskSite.domain+':'+$taskSite.httpsPort+'/?seed=1'))}
  else{[void](& curl.exe -s -m 60 -o NUL -H ('Host: '+$taskSite.domain) ('http://127.0.0.1:'+$taskPort+'/?seed=1'))}
 }
 $taskConfig=Get-Config
 Assert-Upgrade ($taskConfig.sites.Count -eq 6 -and $taskConfig.webServer -eq $WebServer -and @($taskConfig.sites|Where-Object https).Count -eq 1 -and (Get-Item -LiteralPath ($taskConfig.sites|Where-Object domain -eq 'j82.localhost').directory -Force).LinkType -eq 'Junction') "0.9.3 fixture has six projects on $WebServer, one with HTTPS, one behind a junction outside the installation"
 Assert-Upgrade (@(Get-ChildItem -LiteralPath (Join-Path $Root 'config\ssl') -Recurse -File).Count -ge 2) '0.9.3 fixture has certificate files'
 Assert-Sites '0.9.3 baseline'
 $taskKeys=@(Get-Ledger|ForEach-Object Key)
 Assert-Upgrade (($taskKeys -contains 'mysql80') -and ($taskKeys -contains 'mysql57') -and ($taskKeys -contains $WebServer)) '0.9.3 runs both MySQL versions and the web server'
}
function Assert-LegacyRunning([string]$stage,$Before){
 $taskLedger=@(Get-Ledger)
 Assert-Upgrade ($taskLedger.Count -ge 5 -and (Get-Phase) -ne 'completed') "$stage`: installation is still owned by the 0.9.3 panel"
 Assert-Sites $stage
 Assert-Upgrade ((Get-Snapshot).legacy -eq $Before.legacy -and (Get-Item -LiteralPath $taskLegacy).VersionInfo.FileVersion -eq '0.9.3.0') "$stage`: 0.9.3 executable is intact"
}
New-Item -ItemType Directory -Force (Split-Path $Root)|Out-Null
# Service processes of any other installation on this machine must survive the rehearsal untouched.
$taskForeign=@(Get-CimInstance Win32_Process|Where-Object {$_.ExecutablePath -and !$_.ExecutablePath.StartsWith($Root+'\',[StringComparison]::OrdinalIgnoreCase) -and $_.Name -in @('mysqld.exe','httpd.exe','nginx.exe','php-cgi.exe')}|ForEach-Object {"$($_.ProcessId)|$($_.ExecutablePath)"})
try{
 New-Fixture
 if($AbortAfterSetup){throw 'Aborted after fixture setup on request, to exercise the failure cleanup path'}
 $taskBefore=Get-Snapshot
 if($Scenario -eq 'upgrade'){
  # A panel window is open during the upgrade, as on a real desktop.
  [void](Start-Process -FilePath $taskLegacy -ArgumentList @('--root',('"'+$Root+'"'),'--no-autostart') -PassThru)
  Start-Sleep -Seconds 6
  Assert-Upgrade (@(Get-RootProcesses|Where-Object Name -eq 'YikaiLocal.exe').Count -eq 1) '0.9.3 panel window is open before the upgrade'
  $taskOldPids=@(Get-Ledger|ForEach-Object Pid)
  $taskWatch=[Diagnostics.Stopwatch]::StartNew()
  $taskCode=Invoke-Setup $Installer ($Root+'-upgrade.log') @('/NOLAUNCH=1')
  $taskTimings.upgradeSeconds=[int]$taskWatch.Elapsed.TotalSeconds
  Assert-Upgrade ($taskCode -eq 0 -and (Get-Phase) -eq 'completed') "$taskVersion installer upgrades the running 0.9.3 installation"
  $taskLog=[IO.File]::ReadAllLines((Join-Path $Root 'logs\panel-migration.log'))
  $taskStop=$taskLog|Where-Object {$_ -match '^\d\d:\d\d:\d\d Recorded HTTP'}|Select-Object -First 1
  $taskStart=$taskLog|Where-Object {$_ -match '^\d\d:\d\d:\d\d Environment started by the Go panel'}|Select-Object -First 1
  if($taskStop -and $taskStart){$taskTimings.downtimeSeconds=[int]([TimeSpan]::Parse($taskStart.Substring(0,8))-[TimeSpan]::Parse($taskStop.Substring(0,8))).TotalSeconds}
  Assert-Upgrade ((Get-Item -LiteralPath $taskGo).VersionInfo.FileVersion -eq "$taskVersion.0" -and (Get-ItemProperty -LiteralPath $taskUninstallKey).DisplayVersion -eq $taskVersion) "executable and registered product version are $taskVersion"
  Assert-Upgrade (@(Get-RootProcesses|Where-Object Name -eq 'YikaiLocal.exe').Count -eq 0) 'the open 0.9.3 window was closed, releasing its file lock'
  $taskAfter=Get-Snapshot
  Assert-Upgrade ($taskAfter.legacy -eq $taskBefore.legacy) '0.9.3 executable is kept unchanged for rollback'
  Assert-Upgrade ($taskAfter.php80 -eq $taskBefore.php80 -and $taskAfter.php82 -eq $taskBefore.php82 -and $taskAfter.php85 -eq $taskBefore.php85) 'existing PHP 8.0 / 8.2 / 8.5 directories are byte-identical'
  foreach($taskBranch in @('8.4','8.6')){
   $taskIni=Join-Path $Root ('soft\php\'+$taskBranch+'\php.ini')
   $taskLoaded=& (Join-Path $Root ('soft\php\'+$taskBranch+'\php.exe')) -c $taskIni -r 'echo extension_loaded(''mysqli'')&&extension_loaded(''sqlite3'')&&extension_loaded(''openssl'')?PHP_VERSION:''missing'';' 2>&1
   Assert-Upgrade (($taskLoaded -join '') -match ('^'+[regex]::Escape($taskBranch)+'\.\d+$') -and ![IO.File]::ReadAllText($taskIni).Contains('@YIKAI_ROOT@')) "PHP $taskBranch was added with working extensions"
  }
  Assert-Upgrade ($taskAfter.ssl -eq $taskBefore.ssl) 'certificate files are byte-identical'
  Assert-Upgrade ($taskAfter.sites -eq $taskBefore.sites -and $taskAfter.external -eq $taskBefore.external -and (Get-Item -LiteralPath $taskJunction -Force).LinkType -eq 'Junction') 'site files are byte-identical, including the project behind the junction'
  $taskConfig=Get-Config
  Assert-Upgrade (($taskConfig.sites|ForEach-Object {$_.domain.Split('.')[0]+'='+$_.php+'/'+$_.database}) -join ',' -eq 'a80=8.0/sqlite,b82=8.2/mysql80,c85=8.5/mysql57,d82=8.2/sqlite,j82=8.2/sqlite,e00=8.2/sqlite' -and $taskConfig.webServer -eq $WebServer) 'projects keep their PHP version, database and web server'
  $taskNewLedger=@(Get-Ledger)
  Assert-Upgrade ($taskNewLedger.Count -ge 5 -and @($taskNewLedger|Where-Object {$taskOldPids -contains $_.Pid}).Count -eq 0) 'services were restarted cleanly under the Go panel'
  Assert-Sites 'after upgrade'
  $taskBackup=Get-ChildItem -LiteralPath (Join-Path $Root 'backups') -Directory -Filter "migration-$taskVersion-*"|Select-Object -First 1
  Assert-Upgrade ((Test-Path -LiteralPath (Join-Path $taskBackup.FullName 'config\panel.json')) -and (Test-Path -LiteralPath (Join-Path $taskBackup.FullName 'panel\YikaiLocal.exe')) -and (Test-Path -LiteralPath (Join-Path $taskBackup.FullName 'data\mysql80\ibdata1')) -and (Test-Path -LiteralPath (Join-Path $taskBackup.FullName 'data\mysql57\ibdata1')) -and @(Get-ChildItem -LiteralPath (Join-Path $taskBackup.FullName 'sqlite') -File).Count -ge 2) 'backup holds configuration, the 0.9.3 executable, both MySQL data directories and SQLite files'
  $taskLogText=[IO.File]::ReadAllText((Join-Path $Root 'logs\panel-migration.log'))
  Assert-Upgrade ($taskLogText -match 'MySQL 8\.0: [1-9]\d* table\(s\), names and row counts identical' -and $taskLogText -match 'MySQL 5\.7: [1-9]\d* table\(s\), names and row counts identical' -and $taskLogText -match 'HTTP: 6 project\(s\) answer with the same status as before' -and $taskLogText -match 'SQLite: 7 database file\(s\) copied') 'installer verified table names, row counts and HTTP status of every project'
  Assert-NoSecrets 'after upgrade'

  # The upgraded installation is a normal Go panel.
  Assert-Upgrade ((Invoke-Go @('--create-site','e86','--template','php','--php','8.6','--database','sqlite','--no-auto-install')) -eq 0) 'Go panel creates a PHP 8.6 project in the upgraded installation'
  $taskNewSite=((Get-Config).sites|Where-Object domain -eq 'e86.localhost').directory
  [IO.File]::WriteAllText((Join-Path $taskNewSite 'index.php'),'<?php echo "ok php=".PHP_VERSION;',[Text.UTF8Encoding]::new($false))
  Assert-Upgrade ((Invoke-Go @('--start-site','e86.localhost')) -eq 0 -and (Get-Site 'e86').body -match '^ok php=8\.6\.') 'PHP 8.6 project answers beside the legacy branches'
  Assert-Upgrade ((Invoke-Go @('--stop')) -eq 0 -and @(Get-Ledger).Count -eq 0 -and (Invoke-Go @('--start')) -eq 0) 'Go panel stops and starts the upgraded environment'
  Assert-Sites 'after Go restart'

  # Rollback to the .NET panel.
  $taskWatch.Restart()
  Assert-Upgrade ((Invoke-Go @('--migrate-rollback','--no-launch','--log',('"'+(Join-Path $Root 'logs\panel-migration.log')+'"'))) -eq 0 -and (Get-Phase) -eq 'rolled-back') 'rollback command returns the installation to 0.9.3'
  $taskTimings.rollbackSeconds=[int]$taskWatch.Elapsed.TotalSeconds
  # The .NET panel rewrites panel.json when it starts, so compare its content.
  $taskKeptConfig=Get-ChildItem -LiteralPath (Join-Path $Root 'backups') -Recurse -Filter 'panel.json'|Where-Object {$_.FullName -match '\\rollback-[^\\]+\\config\\panel\.json$'}|Select-Object -First 1
  Assert-Upgrade ((((Get-Config).sites|ForEach-Object {$_.domain.Split('.')[0]+'='+$_.php+'/'+$_.database}) -join ',') -eq 'a80=8.0/sqlite,b82=8.2/mysql80,c85=8.5/mysql57,d82=8.2/sqlite,j82=8.2/sqlite,e00=8.2/sqlite' -and $taskKeptConfig -and [IO.File]::ReadAllText($taskKeptConfig.FullName).Contains('e86.localhost')) 'rollback restores the 0.9.3 project list and keeps the replaced Go configuration'
  Assert-LegacyRunning 'after rollback' $taskBefore
  Invoke-Legacy @('--reload')
  Assert-Sites 'after 0.9.3 reload'
  Assert-Upgrade (Test-Path -LiteralPath (Join-Path $taskNewSite 'index.php')) 'files of the project created under Go are kept after rollback'

  # Upgrade again after a rollback.
  $taskCode=Invoke-Setup $Installer ($Root+'-upgrade-2.log') @('/NOLAUNCH=1')
  Assert-Upgrade ($taskCode -eq 0 -and (Get-Phase) -eq 'completed' -and @(Get-ChildItem -LiteralPath (Join-Path $Root 'backups') -Directory -Filter "migration-$taskVersion-*").Count -eq 2) 'a rolled-back installation upgrades again with a second backup'
  Assert-Sites 'after second upgrade'

  # Updating a Go installation with the same installer keeps it running.
  $taskCode=Invoke-Setup $Installer ($Root+'-update.log') @('/NOLAUNCH=1')
  Assert-Upgrade ($taskCode -eq 0 -and (Get-Phase) -eq 'completed' -and @(Get-Ledger).Count -ge 5) "reinstalling $taskVersion over $taskVersion restarts the environment"
  Assert-Sites "after $taskVersion reinstall"

  # Data-preserving uninstall.
  $taskKept=Get-Snapshot
  $taskConfig=Get-Config;$taskData=@{mysql80=($taskConfig.sites|Where-Object domain -eq 'b82.localhost').databaseName;mysql57=($taskConfig.sites|Where-Object domain -eq 'c85.localhost').databaseName}
  $taskCode=Invoke-Tool (Join-Path $Root 'unins000.exe') @('/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART',('/LOG="'+$Root+'-uninstall.log"'))
  Start-Sleep -Seconds 3
  Assert-Upgrade ($taskCode -eq 0 -and @(Get-RootProcesses).Count -eq 0) 'uninstall stops every service of the running environment'
  Assert-Upgrade (!(Test-Path -LiteralPath $taskGo) -and !(Test-Path -LiteralPath $taskLegacy) -and !(Test-Path -LiteralPath (Join-Path $Root 'soft\mysql')) -and !(Test-Path -LiteralPath (Join-Path $Root 'soft\php\8.6')) -and !(Test-Path -LiteralPath $taskUninstallKey)) 'uninstall removes programs, bundled components and the product entry'
  Assert-Upgrade ((Get-FileHash -LiteralPath (Join-Path $Root 'config\panel.json') -Algorithm SHA256).Hash -eq $taskKept.panel -and (Get-TreeHash (Join-Path $Root 'config\ssl')) -eq $taskKept.ssl) 'uninstall keeps panel.json and certificates'
  Assert-Upgrade ((Get-TreeHash (Join-Path $Root 'wwwroot') @('*\storage\*','*.sqlite*','*\cache\*','*\runtime\*','*\logs\*')) -eq $taskKept.sites -and (Test-Path -LiteralPath (Join-Path $Root 'wwwroot\a80.localhost\storage\acceptance.sqlite'))) 'uninstall keeps site files and SQLite databases'
  # A running server has temporary files, so check the durable ones: the system tablespace and each project's schema directory.
  Assert-Upgrade ((Test-Path -LiteralPath (Join-Path $Root 'data\mysql80\ibdata1')) -and (Test-Path -LiteralPath (Join-Path $Root ('data\mysql80\'+$taskData.mysql80))) -and (Test-Path -LiteralPath (Join-Path $Root 'data\mysql57\ibdata1')) -and (Test-Path -LiteralPath (Join-Path $Root ('data\mysql57\'+$taskData.mysql57)))) 'uninstall keeps both MySQL data directories with the project schemas'
  Assert-Upgrade (@(Get-ChildItem -LiteralPath (Join-Path $Root 'backups') -Directory -Filter "migration-$taskVersion-*").Count -ge 2) 'uninstall keeps backups'
  Assert-Upgrade ((Get-TreeHash (Join-Path $Root 'soft\php\8.0')) -eq $taskBefore.php80 -and (Get-TreeHash (Join-Path $Root 'soft\php\8.2')) -eq $taskBefore.php82) 'uninstall keeps the legacy PHP 8.0 / 8.2 branches used by kept projects'

  # Reinstall over the kept data: bundled components return, data is reused.
  $taskCode=Invoke-Setup $Installer ($Root+'-reinstall.log') @('/NOLAUNCH=1')
  Assert-Upgrade ($taskCode -eq 0 -and (Test-Path -LiteralPath $taskGo) -and !(Test-Path -LiteralPath $taskLegacy)) "$taskVersion installs over kept data without the .NET panel"
  Assert-Upgrade ((Invoke-Go @('--start')) -eq 0) 'Go panel starts the kept projects after reinstall'
  Assert-Sites 'after reinstall over kept data'
  [void](Invoke-Tool (Join-Path $Root 'unins000.exe') @('/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART',('/LOG="'+$Root+'-uninstall-2.log"')))
 }
 else{
  $taskOldPids=@(Get-Ledger|ForEach-Object Pid|Sort-Object)
  $taskMigrationLog='"'+(Join-Path $Root 'logs\panel-migration.log')+'"'
  $taskConsole=[IO.Path]::GetFullPath((Join-Path $PSScriptRoot "../../artifacts/go/release-$taskVersion/bundle/soft/panel/YikaiPanel-Go.exe"))
  function Invoke-Candidate([string[]]$PanelArgs){Invoke-Tool $taskConsole (@('--root',('"'+$Root+'"'))+$PanelArgs+@('--log',$taskMigrationLog))}

  # 0. The installer is forced to keep Windows RedirectionGuard on. Processes it starts cannot enter the
  # junction project, so the upgrade must be refused before anything is stopped.
  $taskCode=Invoke-Setup $Installer ($Root+'-guarded.log') @('/NOLAUNCH=1','/REDIRECTIONGUARD')
  Assert-Upgrade ($taskCode -ne 0 -and !(Test-Path -LiteralPath $taskGo) -and (Get-Phase) -eq '' -and (@(Get-Ledger|ForEach-Object Pid|Sort-Object) -join ',') -eq ($taskOldPids -join ',') -and [IO.File]::ReadAllText((Join-Path $Root 'logs\panel-migration.log')) -match 'cannot be accessed from this process') 'with RedirectionGuard forced on, an unreachable junction project blocks the upgrade before any service stops'
  Assert-LegacyRunning 'after guarded installer' $taskBefore

  # 1. An unmanaged process holds component files: nothing may be touched.
  $taskStray=Start-Process -FilePath (Join-Path $Root 'soft\php\8.2\php.exe') -ArgumentList @('-n','-r','sleep(900);') -PassThru -WindowStyle Hidden
  Start-Sleep -Seconds 2
  $taskCode=Invoke-Setup $Installer ($Root+'-blocked.log') @('/NOLAUNCH=1')
  Assert-Upgrade ($taskCode -ne 0 -and !(Test-Path -LiteralPath $taskGo) -and !(Test-Path -LiteralPath (Join-Path $Root 'config\migration.json'))) 'installer refuses to upgrade while an unmanaged process holds component files'
  Assert-Upgrade ((@(Get-Ledger|ForEach-Object Pid|Sort-Object) -join ',') -eq ($taskOldPids -join ',')) 'blocked upgrade leaves every 0.9.3 service process running untouched'
  Stop-Process -Id $taskStray.Id -Force
  Assert-LegacyRunning 'after blocked upgrade' $taskBefore

  # 2a. A database file is already locked by another program: refused before anything stops.
  $taskDatabase=Join-Path $Root 'wwwroot/a80.localhost/storage/acceptance.sqlite'
  $taskLocked=[IO.File]::Open($taskDatabase,[IO.FileMode]::Open,[IO.FileAccess]::ReadWrite,[IO.FileShare]::None)
  try{$taskCode=Invoke-Candidate @('--migrate-legacy','--phase','prepare','--no-launch')}finally{$taskLocked.Dispose()}
  Assert-Upgrade ($taskCode -ne 0 -and (Get-Phase) -eq '' -and (@(Get-Ledger|ForEach-Object Pid|Sort-Object) -join ',') -eq ($taskOldPids -join ',')) 'a locked database file is refused before any service is stopped'

  # 2b. The file becomes locked after the environment was stopped: the backup
  # fails instead of skipping it, and the 0.9.3 environment is started again.
  $taskLogFile=Join-Path $Root 'logs/panel-migration.log'
  $taskSeen=@(Select-String -LiteralPath $taskLogFile -Pattern 'Recorded HTTP status').Count
  $taskRun=Start-Process -FilePath $taskConsole -ArgumentList @('--root',('"'+$Root+'"'),'--migrate-legacy','--phase','prepare','--no-launch','--log',$taskMigrationLog) -PassThru -WindowStyle Hidden
  $taskLocked=$null
  try{
   for($taskTry=0;$taskTry -lt 600 -and !$taskRun.HasExited;$taskTry++){
    if(@(Select-String -LiteralPath $taskLogFile -Pattern 'Recorded HTTP status').Count -gt $taskSeen){$taskLocked=[IO.File]::Open($taskDatabase,[IO.FileMode]::Open,[IO.FileAccess]::ReadWrite,[IO.FileShare]::None);break}
    Start-Sleep -Milliseconds 50
   }
   if(!$taskRun.WaitForExit(600000)){throw 'Preparation timed out'}
  }finally{if($taskLocked){$taskLocked.Dispose()}}
  Assert-Upgrade ($taskLocked -and $taskRun.ExitCode -ne 0 -and (Get-Phase) -eq '') 'a database file locked during the backup fails the preparation instead of being skipped'
  Assert-LegacyRunning 'after failed backup' $taskBefore
  Assert-Upgrade ((Get-Config).sites.Count -eq 6 -and [IO.File]::ReadAllText($taskLogFile) -match 'The previous environment was started again; nothing was migrated' -and ![IO.File]::ReadAllText($taskLogFile).Contains('a80.localhost')) 'failed preparation restarts 0.9.3, keeps its projects and logs no project path'

  # 3. Data changes while the environment is stopped: verification must refuse and roll back.
  Assert-Upgrade ((Invoke-Candidate @('--migrate-legacy','--phase','prepare','--no-launch')) -eq 0 -and (Get-Phase) -eq 'prepared' -and @(Get-RootProcesses).Count -eq 0) 'preparation stops the environment and releases all file locks'
  $taskBackup=Get-ChildItem -LiteralPath (Join-Path $Root 'backups') -Directory -Filter "migration-$taskVersion-*"|Sort-Object Name|Select-Object -Last 1
  Assert-Upgrade ((Get-FileHash -LiteralPath (Join-Path $Root 'data\mysql80\ibdata1') -Algorithm SHA256).Hash -eq (Get-FileHash -LiteralPath (Join-Path $taskBackup.FullName 'data\mysql80\ibdata1') -Algorithm SHA256).Hash -and (Get-TreeHash (Join-Path $Root 'data\mysql57')) -eq (Get-TreeHash (Join-Path $taskBackup.FullName 'data\mysql57'))) 'cold copies of the MySQL data directories match the stopped originals'
  $taskStrayFile=Join-Path $Root 'data\mysql80\changed-while-stopped.tmp'
  [IO.File]::WriteAllText($taskStrayFile,'not part of the recorded state')
  $taskCode=Invoke-Candidate @('--migrate-legacy','--phase','finish','--no-launch')
  Remove-Item -LiteralPath $taskStrayFile
  Assert-Upgrade ($taskCode -ne 0 -and (Get-Phase) -eq 'rolled-back') 'a database directory changed while stopped is detected and the migration rolls back by itself'
  Assert-LegacyRunning 'after automatic rollback' $taskBefore

  # 4. A service cannot start under the Go panel: automatic rollback, configuration restored.
  Assert-Upgrade ((Invoke-Candidate @('--migrate-legacy','--phase','prepare','--no-launch')) -eq 0 -and (Get-Phase) -eq 'prepared') 'second preparation succeeds after a rollback'
  $taskCustom=Join-Path $Root 'config\custom-mysql80.ini'
  $taskCustomBefore='';if(Test-Path -LiteralPath $taskCustom){$taskCustomBefore=[IO.File]::ReadAllText($taskCustom)}
  [IO.File]::WriteAllText($taskCustom,$taskCustomBefore+"`nthis_option_does_not_exist=1`n",[Text.UTF8Encoding]::new($false))
  $taskCode=Invoke-Candidate @('--migrate-legacy','--phase','finish','--no-launch')
  Assert-Upgrade ($taskCode -ne 0 -and (Get-Phase) -eq 'rolled-back') 'a database that cannot start triggers the automatic rollback'
  $taskNow='';if(Test-Path -LiteralPath $taskCustom){$taskNow=[IO.File]::ReadAllText($taskCustom)}
  Assert-Upgrade ($taskNow -eq $taskCustomBefore -and (Get-Config).sites.Count -eq 6) 'rollback restores the recorded configuration files'
  Assert-LegacyRunning 'after failed start' $taskBefore

  # 5. Explicit rollback with data restore after a completed migration.
  Assert-Upgrade ((Invoke-Candidate @('--migrate-legacy','--no-launch')) -eq 0 -and (Get-Phase) -eq 'completed') 'migration completes once the faults are removed'
  Assert-Sites 'after completed migration'
  $taskSeed=Get-Site 'b82'
  $taskConfig=Get-Config;$taskSite=$taskConfig.sites|Where-Object domain -eq 'b82.localhost'
  $taskPort=$taskSite.httpPort;$taskPort=Get-OwnPort $taskSite
  [IO.File]::WriteAllText((Join-Path $taskSite.directory 'change.php'),'<?php $p=json_decode(preg_replace("/^\xEF\xBB\xBF/","",file_get_contents(dirname(__DIR__,2)."/config/panel.json")),true);foreach($p["sites"] as $s){if($s["domain"]==="b82.localhost"){$d=new mysqli("127.0.0.1",$s["databaseUser"]??$p["mysqlUser"],$s["databasePassword"]??($p["mysql80Password"]??$p["mysqlPassword"]),$s["databaseName"],$p["mysql80Port"]);$d->query("UPDATE acceptance_probe SET marker=\"changed-after-migration\" WHERE id=1");echo "changed";}}',[Text.UTF8Encoding]::new($false))
  if($taskPort -eq 0){throw 'Project is not served by this fixture'}
  $taskChanged=& curl.exe -s -m 60 -H ('Host: '+$taskSite.domain) ('http://127.0.0.1:'+$taskPort+'/change.php')
  Remove-Item -LiteralPath (Join-Path $taskSite.directory 'change.php')
  Assert-Upgrade (($taskChanged -join '') -eq 'changed' -and (Get-Site 'b82').body -match 'marker=changed-after-migration$') 'a row is changed under the Go panel after the migration'
  Assert-Upgrade ((Invoke-Candidate @('--migrate-rollback','--restore-data','--no-launch')) -eq 0 -and (Get-Phase) -eq 'rolled-back') 'rollback with data restore succeeds'
  Assert-LegacyRunning 'after rollback with data restore' $taskBefore
  Assert-Upgrade (@(Get-ChildItem -LiteralPath (Join-Path $Root 'backups') -Directory -Recurse -Filter 'mysql80'|Where-Object {$_.FullName -match '\\rollback-[^\\]+\\data\\mysql80$'}).Count -eq 1) 'the database files replaced by the restore are kept, not deleted'
  Assert-NoSecrets 'after failures'
  Invoke-Legacy @('--stop')
  # The 0.9.3 uninstaller closes panel windows by executable name on the whole machine when its own panel is open.
  if(@(Get-RootProcesses|Where-Object Name -eq 'YikaiLocal.exe').Count -ne 0){throw 'Fixture panel window still open; refusing to run the 0.9.3 uninstaller'}
  [void](Invoke-Tool (Join-Path $Root 'unins000.exe') @('/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART',('/LOG="'+$Root+'-uninstall.log"')))
 }
 Assert-Upgrade (@(Get-RootProcesses).Count -eq 0 -and !(Test-Path -LiteralPath $taskUninstallKey)) 'rehearsal ends with no process and no product entry left'
 $taskAlive=@(Get-CimInstance Win32_Process|ForEach-Object {"$($_.ProcessId)|$($_.ExecutablePath)"})
 Assert-Upgrade (@($taskForeign|Where-Object {$taskAlive -notcontains $_}).Count -eq 0) ('service processes of other installations are untouched ('+$taskForeign.Count+' watched)')
 @{scenario=$Scenario;webServer=$WebServer;root=$Root;passed=$taskPassed;timings=$taskTimings;completed=(Get-Date -Format o);note='Isolated 0.9.3 fixture built from the published installer; no other installation was read or changed.'}|ConvertTo-Json -Depth 8|Set-Content -LiteralPath (Join-Path $Root ($Scenario+'-acceptance.json')) -Encoding UTF8
 Write-Output "ALL PASSED: $($taskPassed.Count) checks"
}finally{
 Stop-Fixture
 if(Test-Path -LiteralPath $taskUninstallKey){
  $taskLocation=(Get-ItemProperty -LiteralPath $taskUninstallKey).InstallLocation
  if($taskLocation -and $taskLocation.TrimEnd('\') -eq $Root){Remove-Item -LiteralPath $taskUninstallKey -Recurse -Force}
 }
}
