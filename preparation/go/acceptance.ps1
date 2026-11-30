param(
    [string]$Panel = (Join-Path $PSScriptRoot '../../artifacts/go/YikaiPanel-Go.exe'),
    [string]$Components = 'D:/yikai',
    [string]$Root = (Join-Path $PSScriptRoot ('../../artifacts/go/acceptance-' + (Get-Date -Format 'yyyyMMdd-HHmmss')))
)
$ErrorActionPreference = 'Stop'
$Panel = [IO.Path]::GetFullPath($Panel)
$Components = [IO.Path]::GetFullPath($Components)
$Root = [IO.Path]::GetFullPath($Root)
if (Test-Path -LiteralPath $Root) { throw 'Acceptance root must be a new directory' }
if ($Root -eq $Components -or $Root.StartsWith($Components + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase)) { throw 'Test root must be separate from component installation' }
$taskPassed = [Collections.Generic.List[string]]::new()
function Assert-Panel([bool]$condition, [string]$label) {
    if (!$condition) { throw "FAIL: $label" }
    $taskPassed.Add($label)
    Write-Output "PASS: $label"
}
function Invoke-Panel([string[]]$PanelArgs) {
    $taskOutput = & $Panel --root $Root @PanelArgs 2>&1
    if ($LASTEXITCODE -ne 0) { throw "Panel failed ($LASTEXITCODE): $($PanelArgs -join ' ')`n$taskOutput" }
    $taskOutput | Write-Output
}
New-Item -ItemType Directory -Force $Root | Out-Null
foreach ($taskComponent in @('soft/nginx', 'soft/mysql/8.0')) {
    $taskSource = Join-Path $Components $taskComponent
    $taskDestination = Join-Path $Root $taskComponent
    New-Item -ItemType Directory -Force (Split-Path $taskDestination) | Out-Null
    if($taskComponent -like 'soft/mysql/*'){ & robocopy $taskSource $taskDestination /E /XD data logs temp backups /XF *.log *.pid /NFL /NDL /NJH /NJS /NP | Out-Null; if($LASTEXITCODE -ge 8){throw 'MySQL component copy failed'} }else{Copy-Item -LiteralPath $taskSource -Destination $taskDestination -Recurse}
}
if (Test-Path -LiteralPath (Join-Path $Components 'soft/db-manager/vendor')) {
    New-Item -ItemType Directory -Force (Join-Path $Root 'soft/db-manager') | Out-Null
    Copy-Item -LiteralPath (Join-Path $Components 'soft/db-manager/vendor') -Destination (Join-Path $Root 'soft/db-manager/vendor') -Recurse
}
& (Join-Path $PSScriptRoot 'prepare-php.ps1') -Root $Root
$taskStarted = $false
try {
    Invoke-Panel @('--ports')
    Assert-Panel (!(Test-Path -LiteralPath (Join-Path $Root 'config/panel.json'))) 'diagnostics are read-only'
    Invoke-Panel @('--create-site','alpha','--template','php','--database','sqlite','--no-auto-install')
    Invoke-Panel @('--create-site','beta','--template','php','--database','mysql80','--no-auto-install')
    $taskConfigPath = Join-Path $Root 'config/panel.json'
    $taskConfig = Get-Content -LiteralPath $taskConfigPath -Raw | ConvertFrom-Json
    $taskConfig.autoStart = $false
    $taskConfig.minimizeToTray = $false
    $taskConfig.sharedHttpPort = 0
    $taskConfig.dbManagerPort = 18878
    $taskConfig.dbFastCgiPort = 19084
    $taskConfig.mysql57Port = 13307
    $taskConfig.mysql80Port = 13308
    $taskConfig.sites[0].httpPort = 18081
    $taskConfig.sites[1].httpPort = 18082
    $taskConfig.sites[0].enabled = $true
    $taskConfig.sites[1].enabled = $true
    $taskConfig.sites[1].databaseUser = 'beta_user'
    $taskConfig.sites[1].databasePassword = 'test-acceptance-42'
    [IO.File]::WriteAllText($taskConfigPath,($taskConfig | ConvertTo-Json -Depth 30),[Text.UTF8Encoding]::new($false))
    foreach ($taskSite in $taskConfig.sites) {
        [IO.File]::WriteAllText((Join-Path $taskSite.directory 'index.php'), '<?php header("Content-Type: text/plain"); echo "go-panel-ok PHP=".PHP_VERSION;', [Text.UTF8Encoding]::new($false))
        [IO.File]::WriteAllText((Join-Path $taskSite.directory 'storage/secret.txt'), 'must-not-be-public', [Text.UTF8Encoding]::new($false))
    }
    $taskStarted = $true
    Invoke-Panel @('--start')
    $taskConfig = Get-Content -LiteralPath $taskConfigPath -Raw | ConvertFrom-Json
    foreach ($taskSite in $taskConfig.sites) {
        $taskResponse = Invoke-WebRequest "http://127.0.0.1:$($taskSite.httpPort)/" -UseBasicParsing
        Assert-Panel ($taskResponse.Content -like 'go-panel-ok PHP=*') "PHP request: $($taskSite.domain)"
        $taskStatus = (Invoke-WebRequest "http://127.0.0.1:$($taskSite.httpPort)/storage/secret.txt" -SkipHttpErrorCheck).StatusCode
        Assert-Panel ($taskStatus -eq 403) "storage denied: $($taskSite.domain)"
    }
    Assert-Panel ($taskConfig.phpPools.'8.6'.Count -eq 2) 'two projects share a two-worker PHP 8.6 pool'
    Assert-Panel (Test-Path -LiteralPath (Join-Path $taskConfig.sites[0].directory 'storage/database.sqlite')) 'SQLite database created'
    $taskDbResponse = Invoke-WebRequest "http://127.0.0.1:$($taskConfig.dbManagerPort)/?site=$($taskConfig.sites[0].id)" -UseBasicParsing
    Assert-Panel ($taskDbResponse.StatusCode -eq 200) 'database manager HTTP page'
    $taskHelperStatus = (Invoke-WebRequest "http://127.0.0.1:$($taskConfig.dbManagerPort)/root-config-sync.php" -SkipHttpErrorCheck).StatusCode
    Assert-Panel ($taskHelperStatus -eq 403) 'CLI database helper blocked over HTTP'
    Invoke-Panel @('--stop-site','alpha.localhost')
    $taskStoppedStatus = (Invoke-WebRequest "http://127.0.0.1:$($taskConfig.sites[0].httpPort)/" -SkipHttpErrorCheck).StatusCode
    Assert-Panel ($taskStoppedStatus -eq 503) 'individual stopped project returns 503'
    $taskBeta = Invoke-WebRequest "http://127.0.0.1:$($taskConfig.sites[1].httpPort)/" -UseBasicParsing
    Assert-Panel ($taskBeta.Content -like 'go-panel-ok PHP=*') 'stopping one project preserves another project in the same pool'
    Invoke-Panel @('--start-site','alpha.localhost')
    Invoke-Panel @('--https', $taskConfig.sites[0].id, 'on')
    $taskConfig = Get-Content -LiteralPath $taskConfigPath -Raw | ConvertFrom-Json
    $taskTLS = Invoke-WebRequest "https://127.0.0.1:$($taskConfig.sites[0].httpsPort)/" -SkipCertificateCheck
    Assert-Panel ($taskTLS.Content -like 'go-panel-ok PHP=*') 'real HTTPS request using generated local certificate (trust not installed)'
    Invoke-Panel @('--status')
    Invoke-Panel @('--stop')
    $taskStarted = $false
    $taskProcesses = @((Get-Content -LiteralPath (Join-Path $Root 'temp/panel-processes.json') -Raw | ConvertFrom-Json))
    Assert-Panel ($taskProcesses.Count -eq 0) 'all owned services stopped and process state empty'
    Assert-Panel (Test-Path -LiteralPath (Join-Path $Root 'data/mysql80/mysql')) 'MySQL data preserved after stop'
    $taskReport = @{root=$Root;passed=$taskPassed;completed=(Get-Date -Format o);note='Isolated official PHP 8.6 (sites) / 8.4 (tools) / Nginx / MySQL 8.0 tests; does not cover real CMS/WordPress download or installation, Apache, other PHP versions, or production data migration.'}
    [IO.File]::WriteAllText((Join-Path $Root 'acceptance.json'), ($taskReport | ConvertTo-Json -Depth 10), [Text.UTF8Encoding]::new($false))
    Write-Output "Acceptance evidence: $Root"
} finally {
    if ($taskStarted) { & $Panel --root $Root --stop }
}
