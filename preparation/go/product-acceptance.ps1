param(
    [Parameter(Mandatory=$true)][string]$Root,
    [string]$Panel = (Join-Path $PSScriptRoot '../../artifacts/go/YikaiPanel-Go.exe'),
    [string]$Components = 'D:/yikai',
    [string]$Cms = 'D:/yikai/soft/cache/yikaicms-2.1.2',
    [switch]$ReuseCmsFixture
)
$ErrorActionPreference='Stop'
$Root=[IO.Path]::GetFullPath($Root);$Panel=[IO.Path]::GetFullPath($Panel)
$Components=[IO.Path]::GetFullPath($Components)
$taskRepo=[IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../..'))
if(!$Root.StartsWith((Join-Path $taskRepo 'artifacts/go/'),[StringComparison]::OrdinalIgnoreCase)){throw 'Use only artifacts/go acceptance roots'}
if(!(Test-Path -LiteralPath (Join-Path $Root 'acceptance.json'))){throw 'Run base acceptance first'}
$taskPassed=[Collections.Generic.List[string]]::new()
function Assert-Product([bool]$ok,[string]$label){if(!$ok){throw "FAIL: $label"};$taskPassed.Add($label);Write-Output "PASS: $label"}
function Invoke-Product([string[]]$PanelArgs){$taskOutput=& $Panel --root $Root @PanelArgs 2>&1;if($LASTEXITCODE -ne 0){throw "Panel failed: $($PanelArgs[0])`n$taskOutput"};$taskOutput|Write-Output}
function Save-ProductConfig($configuration){[IO.File]::WriteAllText((Join-Path $Root 'config/panel.json'),($configuration|ConvertTo-Json -Depth 30),[Text.UTF8Encoding]::new($false))}
try {
    $taskCMSFolder=Join-Path $Root 'wwwroot/cms.localhost'
    if(Test-Path -LiteralPath $taskCMSFolder){if(!$ReuseCmsFixture){throw 'Use a root without a previous product acceptance CMS site'}}else{Copy-Item -LiteralPath $Cms -Destination $taskCMSFolder -Recurse}
    # Do not expose a template database or carry an installed configuration into the fixture.
    $taskFixtureLock=Join-Path $taskCMSFolder 'installed.lock'
    if((Test-Path -LiteralPath $taskFixtureLock) -and !$ReuseCmsFixture){throw 'CMS source must be an uninstalled package'}
    Invoke-Product @('--scan-sites')
    $taskConfig=Get-Content -LiteralPath (Join-Path $Root 'config/panel.json') -Raw|ConvertFrom-Json
    $taskCMSSite=$taskConfig.sites|Where-Object domain -eq 'cms.localhost'
    $taskCMSSite.database='sqlite';$taskCMSSite.php='8.6'
    Save-ProductConfig $taskConfig
    Invoke-Product @('--start-site',$taskCMSSite.id)
    Invoke-Product @('--install-cms',$taskCMSSite.id)
    Assert-Product (Test-Path -LiteralPath (Join-Path $taskCMSFolder 'installed.lock')) 'real CMS automatic installation produced installed.lock'
    Assert-Product (Test-Path -LiteralPath (Join-Path $taskCMSFolder 'config/config.php')) 'real CMS database configuration created'
    $taskConfig=Get-Content -LiteralPath (Join-Path $Root 'config/panel.json') -Raw|ConvertFrom-Json
    $taskCMSSite=$taskConfig.sites|Where-Object domain -eq 'cms.localhost'
    $taskURL="http://127.0.0.1:$($taskCMSSite.httpPort)"
    Assert-Product ((Invoke-WebRequest ($taskURL+'/') -SkipHttpErrorCheck).StatusCode -eq 200) 'real CMS frontend HTTP request'
    foreach($taskProtected in @('/config/config.php','/storage/database.sqlite','/deploy/nginx-server.conf')){Assert-Product ((Invoke-WebRequest ($taskURL+$taskProtected) -SkipHttpErrorCheck).StatusCode -eq 403) "CMS sensitive path blocked: $taskProtected"}
    Invoke-Product @('--reset-cms-admin',$taskCMSSite.id)
    Assert-Product ($LASTEXITCODE -eq 0) 'real CMS administrator reset on isolated SQLite database'
    Invoke-Product @('--stop')
    foreach($taskVersion in @('8.4','8.5','8.6')){
        $taskDestination=Join-Path $Root ('soft/php/'+$taskVersion)
        if(!(Test-Path -LiteralPath $taskDestination)){
            throw 'Prepare the three official PHP components before product acceptance'
        }
        $taskIni=Join-Path $taskDestination 'php.ini'
        $taskProbe=& (Join-Path $taskDestination 'php.exe') -c $taskIni -d opcache.enable=0 -r 'echo extension_loaded(''sqlite3'') && extension_loaded(''pdo_mysql'') ? ''extensions-ok'' : ''extensions-missing'';' 2>&1
        Assert-Product ($LASTEXITCODE -eq 0 -and ($taskProbe -join '') -eq 'extensions-ok') "PHP $taskVersion extensions loaded from isolated component directory"
        $taskConfig=Get-Content -LiteralPath (Join-Path $Root 'config/panel.json') -Raw|ConvertFrom-Json
        ($taskConfig.sites|Where-Object domain -eq 'alpha.localhost').php=$taskVersion
        Save-ProductConfig $taskConfig
        Invoke-Product @('--start')
        $taskAlpha=$taskConfig.sites|Where-Object domain -eq 'alpha.localhost'
        $taskResponse=Invoke-WebRequest "http://127.0.0.1:$($taskAlpha.httpPort)/" -UseBasicParsing
        Assert-Product ($taskResponse.Content -like ('go-panel-ok PHP='+$taskVersion+'*')) "real PHP $taskVersion HTTP request"
        Invoke-Product @('--stop')
    }
    $taskApache=Join-Path $Root 'soft/apache/2.4.39'
    New-Item -ItemType Directory -Force (Split-Path $taskApache)|Out-Null
    if(!(Test-Path -LiteralPath $taskApache)){Copy-Item -LiteralPath (Join-Path $Components 'soft/apache/2.4.39') -Destination $taskApache -Recurse}
    Invoke-Product @('--web-server','apache')
    Invoke-Product @('--start')
    $taskAlpha=($taskConfig.sites|Where-Object domain -eq 'alpha.localhost')
    Assert-Product ((Invoke-WebRequest "http://127.0.0.1:$($taskAlpha.httpPort)/" -UseBasicParsing).Content -like 'go-panel-ok PHP=8.6*') 'Apache + FastCGI real PHP request'
    Assert-Product ((Invoke-WebRequest ($taskURL+'/storage/database.sqlite') -SkipHttpErrorCheck).StatusCode -eq 403) 'Apache CMS SQLite protection'
    Invoke-Product @('--stop')
    Invoke-Product @('--web-server','nginx')
    [IO.File]::WriteAllText((Join-Path $Root 'product-acceptance.json'),(@{root=$Root;passed=$taskPassed;completed=(Get-Date -Format o);note='Isolated local YikaiCMS package, official PHP 8.4/8.5/8.6 and Apache tests. Does not verify network package downloads, WordPress install or MySQL 5.7.'}|ConvertTo-Json -Depth 10),[Text.UTF8Encoding]::new($false))
}finally{& $Panel --root $Root --stop}
