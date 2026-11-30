param(
 [string]$Panel=(Join-Path $PSScriptRoot '../../artifacts/go/updated-console/YikaiPanel-Go.exe'),
 [string]$Components=(Join-Path $PSScriptRoot '../../artifacts/go/official-php-preview'),
 [string]$Root=(Join-Path $PSScriptRoot ('../../artifacts/go/project-install-'+(Get-Date -Format 'yyyyMMdd-HHmmss')))
)
$ErrorActionPreference='Stop'
$Panel=[IO.Path]::GetFullPath($Panel);$Components=[IO.Path]::GetFullPath($Components);$Root=[IO.Path]::GetFullPath($Root)
if(Test-Path -LiteralPath $Root){throw 'Use a new isolated root'}
if($Root -eq $Components -or $Root.StartsWith($Components+'\',[StringComparison]::OrdinalIgnoreCase)){throw 'Use a separate root'}
$taskPassed=[Collections.Generic.List[string]]::new()
function Assert-Workflow([bool]$ok,[string]$name){if(!$ok){throw "FAIL: $name"};$taskPassed.Add($name);Write-Output "PASS: $name"}
function Invoke-Workflow([string[]]$PanelArgs){$taskOutput=& $Panel --root $Root @PanelArgs 2>&1;if($LASTEXITCODE -ne 0){throw "Panel failed: $($PanelArgs[0])`n$taskOutput"};$taskOutput|Write-Output}
foreach($taskComponent in @('soft/php/8.4','soft/php/8.6','soft/nginx','soft/mysql/8.0','soft/db-manager/vendor')){
 $taskTarget=Join-Path $Root $taskComponent;New-Item -ItemType Directory -Force (Split-Path $taskTarget)|Out-Null;if($taskComponent -like 'soft/mysql/*'){ & robocopy (Join-Path $Components $taskComponent) $taskTarget /E /XD data logs temp backups /XF *.log *.pid /NFL /NDL /NJH /NJS /NP | Out-Null; if($LASTEXITCODE -ge 8){throw 'MySQL component copy failed'} }else{Copy-Item -LiteralPath (Join-Path $Components $taskComponent) -Destination $taskTarget -Recurse}
}
foreach($taskVersion in @('8.4','8.6')){$taskIni=Join-Path $Root ('soft/php/'+$taskVersion+'/php.ini');$taskText=[IO.File]::ReadAllText($taskIni).Replace($Components.Replace('\','/')+'/', $Root.Replace('\','/')+'/');[IO.File]::WriteAllText($taskIni,$taskText,[Text.UTF8Encoding]::new($false))}
try{
 Invoke-Workflow @('--create-site','workflowcms','--database','sqlite')
 $taskConfigPath=Join-Path $Root 'config/panel.json';$taskConfig=Get-Content -LiteralPath $taskConfigPath -Raw|ConvertFrom-Json
 Assert-Workflow ($taskConfig.sites[0].template -eq 'php' -and !$taskConfig.sites[0].enabled) 'new project defaults to blank and stopped'
 $taskConfig.autoStart=$false;$taskConfig.sharedHttpPort=0;$taskConfig.dbManagerPort=19578;$taskConfig.dbFastCgiPort=19584;$taskConfig.mysql57Port=15557;$taskConfig.mysql80Port=15558
 [IO.File]::WriteAllText($taskConfigPath,($taskConfig|ConvertTo-Json -Depth 30),[Text.UTF8Encoding]::new($false))
 Invoke-Workflow @('--install-app','workflowcms.localhost','--application','yikaicms')
 $taskConfig=Get-Content -LiteralPath $taskConfigPath -Raw|ConvertFrom-Json;$taskCms=$taskConfig.sites|Where-Object domain -eq 'workflowcms.localhost'
 Assert-Workflow ($taskCms.template -eq 'yikaicms' -and (Test-Path -LiteralPath (Join-Path $taskCms.directory 'installed.lock'))) 'YikaiCMS installed from existing blank project'
 Assert-Workflow ((Invoke-WebRequest "http://127.0.0.1:$($taskCms.httpPort)/" -SkipHttpErrorCheck).StatusCode -eq 200) 'installed CMS frontend responds'
 Assert-Workflow (@(Get-ChildItem -LiteralPath (Split-Path $taskCms.directory) -Directory|Where-Object Name -like 'workflowcms.localhost.before-install-*').Count -eq 1) 'blank scaffold preserved as installation backup'
 Invoke-Workflow @('--create-site','workflowwp','--database','mysql80')
 Invoke-Workflow @('--install-app','workflowwp.localhost','--application','wordpress')
 $taskConfig=Get-Content -LiteralPath $taskConfigPath -Raw|ConvertFrom-Json;$taskWP=$taskConfig.sites|Where-Object domain -eq 'workflowwp.localhost'
 Assert-Workflow ($taskWP.template -eq 'wordpress' -and (Test-Path -LiteralPath (Join-Path $taskWP.directory 'wp-config.php'))) 'WordPress files and database configuration prepared inside project'
 $taskWizard=Invoke-WebRequest "http://127.0.0.1:$($taskWP.httpPort)/wp-admin/install.php" -SkipHttpErrorCheck
 Assert-Workflow ($taskWizard.StatusCode -eq 200 -and $taskWizard.Content -match 'WordPress') 'WordPress browser installation wizard responds (not submitted)'
 Invoke-Workflow @('--stop')
 [IO.File]::WriteAllText((Join-Path $Root 'project-install-acceptance.json'),(@{root=$Root;passed=$taskPassed;completed=(Get-Date -Format o);note='Real downloads and project-local installation. YikaiCMS installed; WordPress wizard opened by HTTP, no administrator form submitted.'}|ConvertTo-Json -Depth 10),[Text.UTF8Encoding]::new($false))
}finally{& $Panel --root $Root --stop}
