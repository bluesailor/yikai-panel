param(
 [string]$Installer,
 [string]$Root=(Join-Path $PSScriptRoot ('../../artifacts/go/installer-check-'+(Get-Date -Format 'yyyyMMdd-HHmmss'))),
 [int]$PortBase=18300
)
# Clean installation of the release package into a new, isolated directory:
# version identity, the three bundled PHP branches, a real PHP 8.6 project
# with MySQL and SQLite, data-preserving uninstall and reinstall over the kept
# data. The upgrade from the .NET panel is covered by upgrade-acceptance.ps1.
# Works in Windows PowerShell 5.1 and PowerShell 7.
$ErrorActionPreference='Stop'
if([IO.File]::ReadAllText((Join-Path $PSScriptRoot '../../internal/version/version.go')) -notmatch 'const Number = "(\d+\.\d+\.\d+)"'){throw 'No release version'}
$taskVersion=$Matches[1]
if(!$Installer){$Installer=Join-Path $PSScriptRoot "../../artifacts/go/release-$taskVersion/YikaiPanel-$taskVersion-setup-x64.exe"}
$Root=[IO.Path]::GetFullPath($Root);$Installer=[IO.Path]::GetFullPath($Installer)
$taskAllowed=[IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../../artifacts/go'))+'\'
if(!$Root.StartsWith($taskAllowed,[StringComparison]::OrdinalIgnoreCase) -or (Test-Path -LiteralPath $Root)){throw 'Use a new isolated installer test directory'}
$taskUninstallKey='HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\{8F1C0A64-7B2E-4E6B-9C3A-5D1E7F2A9B44}_is1'
if(Test-Path -LiteralPath $taskUninstallKey){throw 'A Yikai Panel installation is registered for this user; the test would replace its uninstall entry'}
$taskGo=Join-Path $Root 'soft\panel\YikaiPanel-Go.exe'
$taskPassed=[Collections.Generic.List[string]]::new()
function Assert-Installer([bool]$ok,[string]$name){if(!$ok){throw "FAIL: $name"};$taskPassed.Add($name);Write-Output "PASS: $name"}
function Invoke-Tool([string]$exe,[string[]]$ToolArgs){$taskProcess=Start-Process -FilePath $exe -ArgumentList $ToolArgs -PassThru -WindowStyle Hidden;if(!$taskProcess.WaitForExit(900000)){throw 'Timed out'};$taskProcess.ExitCode}
function Invoke-Go([string[]]$PanelArgs){Invoke-Tool $taskGo (@('--root',('"'+$Root+'"'))+$PanelArgs)}
function Invoke-Setup([string]$log){Invoke-Tool $Installer @('/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART','/NOICONS','/MERGETASKS="!desktopicon"','/NOLAUNCH=1',('/DIR="'+$Root+'"'),('/LOG="'+$log+'"'))}
function Get-RootProcesses(){@(Get-CimInstance Win32_Process|Where-Object {$_.ExecutablePath -and $_.ExecutablePath.StartsWith($Root+'\',[StringComparison]::OrdinalIgnoreCase)})}
function Get-Page([string]$Domain){
 $taskSite=(Get-Content -LiteralPath (Join-Path $Root 'config\panel.json') -Raw -Encoding UTF8|ConvertFrom-Json).sites|Where-Object domain -eq $Domain
 # Only talk to a port whose listening process belongs to this test installation.
 $taskPort=0
 foreach($taskCandidate in @(($PortBase+80),$taskSite.httpPort)){
  $taskListener=Get-NetTCPConnection -State Listen -LocalPort $taskCandidate -ErrorAction SilentlyContinue|Select-Object -First 1
  if($taskListener){$taskOwner=Get-CimInstance Win32_Process -Filter ("ProcessId="+$taskListener.OwningProcess);if($taskOwner.ExecutablePath -and $taskOwner.ExecutablePath.StartsWith($Root+'\',[StringComparison]::OrdinalIgnoreCase)){$taskPort=$taskCandidate;break}}
 }
 if($taskPort -eq 0){return 'not served by this installation [000]'}
 (& curl.exe -s -m 60 -w ' [%{http_code}]' -H ('Host: '+$Domain) ('http://127.0.0.1:'+$taskPort+'/')) -join ''
}
try{
 $taskCode=Invoke-Setup ($Root+'-install.log')
 $taskInfo=(Get-Item -LiteralPath $taskGo).VersionInfo
 Assert-Installer ($taskCode -eq 0 -and $taskInfo.FileVersion -eq "$taskVersion.0" -and $taskInfo.ProductVersion -eq $taskVersion) "clean installation delivers panel executable $taskVersion"
 Assert-Installer ((Get-ItemProperty -LiteralPath $taskUninstallKey).DisplayVersion -eq $taskVersion -and (Get-Item -LiteralPath $Installer).VersionInfo.ProductVersion.Trim() -eq $taskVersion) "installer and registered product version are $taskVersion"
 Assert-Installer (!(Test-Path -LiteralPath (Join-Path $Root 'soft\panel\YikaiLocal.exe')) -and !(Test-Path -LiteralPath (Join-Path $Root 'config\migration.json'))) 'clean installation contains no .NET panel and runs no migration'
 foreach($taskBranch in @('8.4','8.5','8.6')){
  $taskIni=Join-Path $Root ('soft\php\'+$taskBranch+'\php.ini')
  $taskText=[IO.File]::ReadAllText($taskIni)
  Assert-Installer (!$taskText.Contains('@YIKAI_ROOT@') -and $taskText.Contains($Root.Replace('\','/')+'/soft/php/'+$taskBranch+'/ext')) ('PHP '+$taskBranch+' paths point to the installed directory')
  $taskOutput=& (Join-Path $Root ('soft\php\'+$taskBranch+'\php.exe')) -c $taskIni -r 'echo extension_loaded(''mysqli'')&&extension_loaded(''sqlite3'')&&extension_loaded(''openssl'')?PHP_VERSION:''missing'';' 2>&1
  Assert-Installer (($taskOutput -join '') -match ('^'+[regex]::Escape($taskBranch)+'\.\d+$')) ('installed PHP '+$taskBranch+' loads its extensions')
 }
 $taskStatus=Join-Path $Root 'status.json'
 Assert-Installer ((Invoke-Go @('--status','--out',('"'+$taskStatus+'"'))) -eq 0 -and (Test-Path -LiteralPath $taskStatus) -and !(Test-Path -LiteralPath (Join-Path $Root 'config\panel.json'))) 'diagnostics run without creating configuration'
 # Own ports so the test never meets another installation on this machine.
 $taskConfig=@{schemaVersion=2;autoStart=$false;sharedHttpPort=($PortBase+80);dbManagerPort=($PortBase+78);dbFastCgiPort=($PortBase+84);mysql57Port=($PortBase+57);mysql80Port=($PortBase+58);sites=@()}
 [IO.File]::WriteAllText((Join-Path $Root 'config\panel.json'),($taskConfig|ConvertTo-Json -Depth 20),[Text.UTF8Encoding]::new($false))
 Assert-Installer ((Invoke-Go @('--create-site','fresh','--template','php','--database','mysql80','--no-auto-install')) -eq 0 -and (Invoke-Go @('--create-site','lite','--template','php','--database','sqlite','--no-auto-install')) -eq 0) 'projects are created on a clean installation'
 $taskSites=(Get-Content -LiteralPath (Join-Path $Root 'config\panel.json') -Raw -Encoding UTF8|ConvertFrom-Json).sites
 Assert-Installer (@($taskSites|Where-Object php -eq '8.6').Count -eq 2) 'new projects default to PHP 8.6'
 foreach($taskSite in $taskSites){[IO.File]::WriteAllText((Join-Path $taskSite.directory 'index.php'),'<?php echo "ok php=".PHP_VERSION." mysqli=".(int)extension_loaded("mysqli");',[Text.UTF8Encoding]::new($false))}
 Assert-Installer ((Invoke-Go @('--start-site','fresh.localhost')) -eq 0 -and (Invoke-Go @('--start-site','lite.localhost')) -eq 0) 'environment starts: MySQL 8.0 initialized, PHP 8.6 pool and web server running'
 Assert-Installer ((Get-Page 'fresh.localhost') -match '^ok php=8\.6\.\d+ mysqli=1 \[200\]$' -and (Get-Page 'lite.localhost') -match '^ok php=8\.6\.\d+ mysqli=1 \[200\]$') 'both projects answer 200 on PHP 8.6'
 # Another program takes the port of a project that is created but not yet started. Starting the project must
 # move it to a free port instead of restarting the web server onto a port it cannot bind.
 Assert-Installer ((Invoke-Go @('--create-site','clash','--template','php','--database','sqlite','--no-auto-install')) -eq 0) 'a third project is created while the environment runs'
 $taskClash=(Get-Content -LiteralPath (Join-Path $Root 'config\panel.json') -Raw -Encoding UTF8|ConvertFrom-Json).sites|Where-Object domain -eq 'clash.localhost'
 [IO.File]::WriteAllText((Join-Path $taskClash.directory 'index.php'),'<?php echo "ok php=".PHP_VERSION." mysqli=".(int)extension_loaded("mysqli");',[Text.UTF8Encoding]::new($false))
 $taskForeign=[Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback,$taskClash.httpPort);$taskForeign.Start()
 try{
  $taskCode=Invoke-Go @('--start-site','clash.localhost')
  $taskMoved=((Get-Content -LiteralPath (Join-Path $Root 'config\panel.json') -Raw -Encoding UTF8|ConvertFrom-Json).sites|Where-Object domain -eq 'clash.localhost').httpPort
  Assert-Installer ($taskCode -eq 0 -and $taskMoved -ne $taskClash.httpPort -and (Get-Page 'clash.localhost') -match ' \[200\]$' -and (Get-Page 'fresh.localhost') -match ' \[200\]$') 'a project whose port is taken by another program moves to a free port and every project keeps answering'
 }finally{$taskForeign.Stop()}
 # A project .htaccess that uses mod_headers, mod_expires, mod_env and mod_filter/mod_deflate outside <IfModule>.
 $taskFresh=($taskSites|Where-Object domain -eq 'fresh.localhost').directory
 [IO.File]::WriteAllText((Join-Path $taskFresh '.htaccess'),"Header set X-Yikai-Acceptance `"htaccess`"`nExpiresActive On`nExpiresDefault `"access plus 1 minute`"`nSetEnv YIKAI_ACCEPTANCE 1`nAddOutputFilterByType DEFLATE text/plain`n",[Text.UTF8Encoding]::new($false))
 New-Item -ItemType Directory -Force (Join-Path $Root 'wwwroot\empty-check')|Out-Null
 Assert-Installer ((Invoke-Go @('--web-server','apache')) -eq 0 -and (Get-Page 'fresh.localhost') -match ' \[200\]$') 'bundled Apache serves a project whose .htaccess uses headers, expires, env and filter directives'
 $taskListener=Get-NetTCPConnection -State Listen -LocalPort ($PortBase+80) -ErrorAction SilentlyContinue|Select-Object -First 1
 $taskOwner=if($taskListener){(Get-CimInstance Win32_Process -Filter ("ProcessId="+$taskListener.OwningProcess)).ExecutablePath}else{''}
 $taskHeaders=''
 if($taskOwner -and $taskOwner.StartsWith($Root+'\',[StringComparison]::OrdinalIgnoreCase)){
  $taskHeaderFile=Join-Path $Root 'temp\acceptance-headers.txt'
  [void](& curl.exe -s -m 60 -D $taskHeaderFile -o NUL -H 'Host: fresh.localhost' ('http://127.0.0.1:'+($PortBase+80)+'/'))
  if(Test-Path -LiteralPath $taskHeaderFile){$taskHeaders=[IO.File]::ReadAllText($taskHeaderFile)}
 }
 Assert-Installer ($taskHeaders -match '(?im)^X-Yikai-Acceptance:\s*htaccess' -and $taskHeaders -match '(?im)^Expires:') 'the .htaccess response headers are present under the bundled Apache'
 $taskLog=Join-Path $Root 'logs\panel-apache-access.log'
 Assert-Installer ((Test-Path -LiteralPath $taskLog) -and (Get-Item -LiteralPath $taskLog).Length -gt 0) 'bundled Apache writes an access log'
 Assert-Installer ((Invoke-Go @('--web-server','nginx')) -eq 0 -and (Get-Page 'fresh.localhost') -match ' \[200\]$') 'bundled Nginx serves the same project'
 $taskListener=Get-NetTCPConnection -State Listen -LocalPort ($PortBase+80) -ErrorAction SilentlyContinue|Select-Object -First 1
 $taskOwner=if($taskListener){(Get-CimInstance Win32_Process -Filter ("ProcessId="+$taskListener.OwningProcess)).ExecutablePath}else{''}
 Assert-Installer ($taskOwner -eq (Join-Path $Root 'soft\nginx\nginx.exe')) 'the shared HTTP port stays served after switching web servers in both directions'
 $taskSentinel=Join-Path $Root 'backups\preserve.txt'
 [IO.File]::WriteAllText($taskSentinel,'preserve-this-test-data')
 $taskPanelHash=(Get-FileHash -LiteralPath (Join-Path $Root 'config\panel.json') -Algorithm SHA256).Hash
 $taskCode=Invoke-Tool (Join-Path $Root 'unins000.exe') @('/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART',('/LOG="'+$Root+'-uninstall.log"'))
 Start-Sleep -Seconds 3
 Assert-Installer ($taskCode -eq 0 -and @(Get-RootProcesses).Count -eq 0 -and !(Test-Path -LiteralPath $taskGo) -and !(Test-Path -LiteralPath (Join-Path $Root 'soft')) -and !(Test-Path -LiteralPath $taskUninstallKey)) 'uninstall stops the running environment and removes programs and the product entry'
 Assert-Installer ((Get-FileHash -LiteralPath (Join-Path $Root 'config\panel.json') -Algorithm SHA256).Hash -eq $taskPanelHash -and [IO.File]::ReadAllText($taskSentinel) -eq 'preserve-this-test-data' -and (Test-Path -LiteralPath (Join-Path $Root 'data\mysql80\ibdata1')) -and (Test-Path -LiteralPath (Join-Path ($taskSites|Where-Object domain -eq 'lite.localhost').directory 'index.php'))) 'uninstall keeps configuration, site files, MySQL data and backups'
 $taskCode=Invoke-Setup ($Root+'-reinstall.log')
 Assert-Installer ($taskCode -eq 0 -and (Invoke-Go @('--start')) -eq 0 -and (Get-Page 'fresh.localhost') -match '^ok php=8\.6\.\d+ mysqli=1 \[200\]$') 'reinstalling over kept data brings the projects back'
 [void](Invoke-Tool (Join-Path $Root 'unins000.exe') @('/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART',('/LOG="'+$Root+'-uninstall-2.log"')))
 Assert-Installer (@(Get-RootProcesses).Count -eq 0 -and !(Test-Path -LiteralPath $taskUninstallKey)) 'test ends with no process and no product entry left'
 @{root=$Root;version=$taskVersion;passed=$taskPassed;completed=(Get-Date -Format o);note='Clean installation in an isolated directory with its own ports; no other installation was read or changed.'}|ConvertTo-Json -Depth 8|Set-Content -LiteralPath (Join-Path $Root 'installer-acceptance.json') -Encoding UTF8
 Write-Output "ALL PASSED: $($taskPassed.Count) checks"
}finally{
 if(Test-Path -LiteralPath $taskGo){try{[void](Invoke-Go @('--shutdown'))}catch{}}
 Start-Sleep -Seconds 2
 foreach($taskProcess in Get-RootProcesses){Stop-Process -Id $taskProcess.ProcessId -Force -ErrorAction SilentlyContinue}
 if(Test-Path -LiteralPath $taskUninstallKey){
  $taskLocation=(Get-ItemProperty -LiteralPath $taskUninstallKey).InstallLocation
  if($taskLocation -and $taskLocation.TrimEnd('\') -eq $Root){Remove-Item -LiteralPath $taskUninstallKey -Recurse -Force}
 }
}
