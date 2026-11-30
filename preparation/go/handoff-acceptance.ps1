param(
 [Parameter(Mandatory=$true)][string]$Root,
 [string]$Panel=(Join-Path $PSScriptRoot '../../artifacts/go/handoff-console/YikaiPanel-Go.exe'),
 [string]$Legacy='D:/yikai/soft/panel/YikaiLocal.exe'
)
$ErrorActionPreference='Stop'
$Root=[IO.Path]::GetFullPath($Root);$Panel=[IO.Path]::GetFullPath($Panel);$Legacy=[IO.Path]::GetFullPath($Legacy)
$taskAllowed=[IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../../artifacts/go'))+'\'
if(!$Root.StartsWith($taskAllowed,[StringComparison]::OrdinalIgnoreCase) -or !(Test-Path -LiteralPath (Join-Path $Root 'setup-acceptance.json'))){throw 'Use a completed isolated setup acceptance root only'}
$taskPassed=[Collections.Generic.List[string]]::new()
$taskRewrite=Join-Path $Root 'config/yikaicms-rewrite.conf'
if(!(Test-Path -LiteralPath $taskRewrite)){
 # Legacy packages ship this shared rules file; Go can also derive rules
 # directly from the CMS. Copy the legacy dependency only into the test root.
 $taskLegacyRoot=[IO.Path]::GetFullPath((Join-Path (Split-Path $Legacy) '../..'))
 Copy-Item -LiteralPath (Join-Path $taskLegacyRoot 'config/yikaicms-rewrite.conf') -Destination $taskRewrite
}
$taskSequence=0
function Assert-Handoff([bool]$ok,[string]$name){if(!$ok){throw "FAIL: $name"};$taskPassed.Add($name);Write-Output "PASS: $name"}
function Invoke-Legacy([string]$Action){
 $script:taskSequence++
 $taskLog=Join-Path $Root ('temp/handoff-legacy-'+$script:taskSequence)
 # Start-Process -Wait waits for the entire process tree, including the
 # intentionally persistent database/PHP services. Wait only for the CLI.
 $taskProcess=Start-Process -FilePath $Legacy -ArgumentList @('--root',('"'+$Root+'"'),$Action) -PassThru -WindowStyle Hidden -RedirectStandardOutput ($taskLog+'.out') -RedirectStandardError ($taskLog+'.err')
 if(!$taskProcess.WaitForExit(120000)){throw 'Legacy CLI timed out; isolated services are preserved for inspection'}
 if($taskProcess.ExitCode -ne 0){throw "Legacy failed: $Action. See isolated handoff logs."}
}
function Invoke-Go([string[]]$PanelArgs){$taskOutput=& $Panel --root $Root @PanelArgs 2>&1;if($LASTEXITCODE -ne 0){throw "Go failed: $($PanelArgs[0])`n$taskOutput"};$taskOutput|Write-Output}
function Get-Records(){@(Get-Content -LiteralPath (Join-Path $Root 'temp/panel-processes.json') -Raw|ConvertFrom-Json)}
function Assert-Web(){
 $taskConfig=Get-Content -LiteralPath (Join-Path $Root 'config/panel.json') -Raw|ConvertFrom-Json
 $taskSite=$taskConfig.sites|Where-Object domain -eq 'yikaicms.localhost'
 Assert-Handoff ((Invoke-WebRequest "http://127.0.0.1:$($taskSite.httpPort)/" -SkipHttpErrorCheck).StatusCode -eq 200) 'existing CMS homepage responds after handoff'
}
$taskProbe=Join-Path $Root 'temp/handoff-probe.php'
@'
<?php
mysqli_report(MYSQLI_REPORT_ERROR|MYSQLI_REPORT_STRICT);
$root=$argv[1];$mode=$argv[2];$s=json_decode(file_get_contents($root.'/config/panel.json'),true,512,JSON_THROW_ON_ERROR);
$site=array_values(array_filter($s['sites'],fn($v)=>$v['domain']==='yikaicms.localhost'))[0];
$db=new mysqli('127.0.0.1',$s['mysqlUser'],$s['mysql80Password']??$s['mysqlPassword'],$site['databaseName'],$s['mysql80Port']);
$sqlite=new SQLite3($root.'/data/handoff.sqlite');
if($mode==='seed'){
 $db->query('CREATE TABLE IF NOT EXISTS panel_handoff_probe (id INT PRIMARY KEY, marker VARCHAR(50) NOT NULL)');
 $db->query("INSERT INTO panel_handoff_probe VALUES (1,'preserved') ON DUPLICATE KEY UPDATE marker='preserved'");
 $sqlite->exec('CREATE TABLE IF NOT EXISTS probe (id INTEGER PRIMARY KEY, marker TEXT NOT NULL)');
 $sqlite->exec("INSERT OR REPLACE INTO probe VALUES (1,'preserved')");
}
if($db->query('SELECT marker FROM panel_handoff_probe WHERE id=1')->fetch_row()[0]!=='preserved'||$sqlite->querySingle('SELECT marker FROM probe WHERE id=1')!=='preserved'){throw new Exception('Database sentinel mismatch');}
echo "mysql+sqlite preserved\n";
'@|Set-Content -LiteralPath $taskProbe -Encoding UTF8
function Assert-Data([string]$mode){
 $taskOutput=& (Join-Path $Root 'soft/php/8.5/php.exe') -c (Join-Path $Root 'soft/php/8.5/php.ini') $taskProbe $Root $mode 2>&1
 Assert-Handoff ($LASTEXITCODE -eq 0 -and ($taskOutput -join '') -match 'mysql\+sqlite preserved') ('MySQL and SQLite sentinel rows survive '+$mode)
}
try{
 Invoke-Go @('--stop')
 Invoke-Legacy '--start'
 $taskOriginal=@(Get-Records)
 Assert-Handoff ($taskOriginal.Count -ge 4 -and @($taskOriginal|Where-Object {$_.Executable.StartsWith($Root+'\',[StringComparison]::OrdinalIgnoreCase)}).Count -eq $taskOriginal.Count) 'legacy starts only isolated service processes'
 Assert-Web
 Assert-Data 'seed'
 $taskStatus=Join-Path $Root 'temp/handoff-go-status.json'
 Invoke-Go @('--status','--out',$taskStatus)
 $taskAdopted=@(Get-Content -LiteralPath $taskStatus -Raw|ConvertFrom-Json)
 $taskIdentities=@($taskOriginal|ForEach-Object {"$($_.Key)|$($_.Pid)|$($_.Started)"}|Sort-Object)
 $taskGoIdentities=@($taskAdopted|ForEach-Object {"$($_.Key)|$($_.Pid)|$($_.Started)"}|Sort-Object)
 Assert-Handoff (($taskIdentities -join ';') -eq ($taskGoIdentities -join ';')) 'Go adopts exact legacy PIDs and creation times without restarting'
 Invoke-Go @('--reload')
 Assert-Web
 Assert-Data 'check'
 Assert-Handoff ((Get-Records|Where-Object Key -eq 'mysql80').Pid -eq ($taskOriginal|Where-Object Key -eq 'mysql80').Pid) 'Go reload preserves legacy MySQL process'
 Invoke-Go @('--stop')
 Assert-Handoff ((Get-Records).Count -eq 0) 'Go cleanly stops adopted legacy processes'
 Invoke-Go @('--start')
 Assert-Web
 Assert-Data 'check'
 $taskGoStarted=@(Get-Records)
 Invoke-Legacy '--reload'
 Assert-Web
 Assert-Data 'check'
 Assert-Handoff ((Get-Records|Where-Object Key -eq 'mysql80').Pid -eq ($taskGoStarted|Where-Object Key -eq 'mysql80').Pid) 'legacy adopts Go MySQL without restarting it'
 Invoke-Legacy '--stop'
 Assert-Handoff ((Get-Records).Count -eq 0) 'legacy cleanly stops Go-started processes for rollback'
 @{root=$Root;passed=$taskPassed;completed=(Get-Date -Format o);note='Isolated service handoff and rollback only; original installation unchanged.'}|ConvertTo-Json -Depth 8|Set-Content -LiteralPath (Join-Path $Root 'handoff-acceptance.json') -Encoding UTF8
}finally{& $Panel --root $Root --stop}
