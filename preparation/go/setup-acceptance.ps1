param(
 [string]$Panel=(Join-Path $PSScriptRoot '../../artifacts/go/candidate-console/YikaiPanel-Go.exe'),
 [string]$Components=(Join-Path $PSScriptRoot '../../artifacts/go/official-php-preview'),
 [string]$Root=(Join-Path $PSScriptRoot ('../../artifacts/go/setup-'+(Get-Date -Format 'yyyyMMdd-HHmmss')))
)
$ErrorActionPreference='Stop'
$Panel=[IO.Path]::GetFullPath($Panel);$Components=[IO.Path]::GetFullPath($Components);$Root=[IO.Path]::GetFullPath($Root)
if(Test-Path -LiteralPath $Root){throw 'Use a new isolated root'}
if($Root -eq $Components -or $Root.StartsWith($Components+'\',[StringComparison]::OrdinalIgnoreCase)){throw 'Use a separate root'}
$taskPassed=[Collections.Generic.List[string]]::new()
function Assert-Setup([bool]$ok,[string]$name){if(!$ok){throw "FAIL: $name"};$taskPassed.Add($name);Write-Output "PASS: $name"}
function Invoke-Setup([string[]]$PanelArgs){$taskOutput=& $Panel --root $Root @PanelArgs 2>&1;if($LASTEXITCODE -ne 0){throw "Panel failed: $($PanelArgs[0])`n$taskOutput"};$taskOutput|Write-Output}
foreach($taskComponent in @('soft/php/8.4','soft/php/8.6','soft/nginx','soft/mysql/8.0','soft/db-manager/vendor')){
 $taskTarget=Join-Path $Root $taskComponent
 New-Item -ItemType Directory -Force (Split-Path $taskTarget)|Out-Null
 if($taskComponent -like 'soft/mysql/*'){
  & robocopy (Join-Path $Components $taskComponent) $taskTarget /E /XD data logs temp backups /XF *.log *.pid /NFL /NDL /NJH /NJS /NP | Out-Null
  if($LASTEXITCODE -ge 8){throw 'MySQL component copy failed'}
 }else{Copy-Item -LiteralPath (Join-Path $Components $taskComponent) -Destination $taskTarget -Recurse}
}
foreach($taskVersion in @('8.4','8.6')){
 $taskIni=Join-Path $Root ('soft/php/'+$taskVersion+'/php.ini')
 $taskText=[IO.File]::ReadAllText($taskIni).Replace($Components.Replace('\','/')+'/', $Root.Replace('\','/')+'/')
 [IO.File]::WriteAllText($taskIni,$taskText,[Text.UTF8Encoding]::new($false))
}
$taskConfigPath=Join-Path $Root 'config/panel.json'
$taskSetupPath=Join-Path $Root 'config/setup-site.txt'
New-Item -ItemType Directory -Force (Split-Path $taskConfigPath)|Out-Null
$taskConfig=@{schemaVersion=2;autoStart=$false;minimizeToTray=$false;phpDefault='8.6';sharedHttpPort=0;dbManagerPort=19678;dbFastCgiPort=19684;mysql57Port=15657;mysql80Port=15658;sites=@()}
[IO.File]::WriteAllText($taskConfigPath,($taskConfig|ConvertTo-Json -Depth 20),[Text.UTF8Encoding]::new($false))
[IO.File]::WriteAllText($taskSetupPath,"siteName=Go setup acceptance`r`nadminUser=SetupOwner`r`nadminPassword=SetupTest123`r`n",[Text.UTF8Encoding]::new($true))
try{
 $taskBefore=(Get-FileHash -LiteralPath $taskConfigPath).Hash
 Invoke-Setup @('--status')
 Assert-Setup ((Test-Path -LiteralPath $taskSetupPath) -and (Get-FileHash -LiteralPath $taskConfigPath).Hash -eq $taskBefore) 'diagnostics preserve installer handoff and configuration'
 Invoke-Setup @('--start')
 $taskConfig=Get-Content -LiteralPath $taskConfigPath -Raw|ConvertFrom-Json
 $taskSite=$taskConfig.sites|Where-Object domain -eq 'yikaicms.localhost'
 Assert-Setup (!(Test-Path -LiteralPath $taskSetupPath) -and !$taskConfig.setupInstallPending) 'installer handoff durably consumed once'
 Assert-Setup ($taskConfig.cmsAdminUser -eq 'SetupOwner' -and $taskConfig.cmsAdminPassword -eq 'SetupTest123' -and $taskSite.title -eq 'Go setup acceptance') 'installer site title and credentials carried into settings'
 Assert-Setup ($taskSite.template -eq 'yikaicms' -and $taskSite.enabled -and (Test-Path -LiteralPath (Join-Path $taskSite.directory 'installed.lock'))) 'default YikaiCMS site installed and running'
 Assert-Setup ((Invoke-WebRequest "http://127.0.0.1:$($taskSite.httpPort)/" -SkipHttpErrorCheck).StatusCode -eq 200) 'default CMS homepage responds'
 $taskLock=(Get-FileHash -LiteralPath (Join-Path $taskSite.directory 'installed.lock')).Hash
 Invoke-Setup @('--start')
 $taskAgain=Get-Content -LiteralPath $taskConfigPath -Raw|ConvertFrom-Json
 Assert-Setup ($taskAgain.sites.Count -eq 1 -and (Get-FileHash -LiteralPath (Join-Path $taskSite.directory 'installed.lock')).Hash -eq $taskLock) 'second start does not recreate or reinstall default site'
 Invoke-Setup @('--stop')
 $taskProcesses=Get-Content -LiteralPath (Join-Path $Root 'temp/panel-processes.json') -Raw|ConvertFrom-Json
 Assert-Setup (@($taskProcesses).Count -eq 0 -and (Test-Path -LiteralPath (Join-Path $Root 'data/mysql80'))) 'clean shutdown preserves initialized database'
 [IO.File]::WriteAllText((Join-Path $Root 'setup-acceptance.json'),(@{passed=$taskPassed;completed=(Get-Date -Format o);root=$Root}|ConvertTo-Json -Depth 10),[Text.UTF8Encoding]::new($false))
}finally{& $Panel --root $Root --stop}
