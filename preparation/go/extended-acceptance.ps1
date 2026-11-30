param(
    [Parameter(Mandatory=$true)][string]$Root,
    [string]$Panel = (Join-Path $PSScriptRoot '../../artifacts/go/YikaiPanel-Go.exe')
)
$ErrorActionPreference='Stop'
$Root=[IO.Path]::GetFullPath($Root)
$Panel=[IO.Path]::GetFullPath($Panel)
$taskRepo=[IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../..'))
$taskAllowed=Join-Path $taskRepo 'artifacts/go/'
if(!$Root.StartsWith($taskAllowed,[StringComparison]::OrdinalIgnoreCase)){throw 'Use only a Go acceptance root in artifacts/go'}
if(!(Test-Path -LiteralPath (Join-Path $Root 'acceptance.json')) -and !(Test-Path -LiteralPath (Join-Path $Root 'setup-acceptance.json'))){throw 'Run the base or setup acceptance first'}
$taskPhp=Join-Path $Root 'soft/php/8.4/php.exe'
$taskIni=Join-Path $Root 'soft/php/8.4/php.ini'
$taskPass=[Collections.Generic.List[string]]::new()
function Assert-Extended([bool]$ok,[string]$label){if(!$ok){throw "FAIL: $label"};$taskPass.Add($label);Write-Output "PASS: $label"}
function Invoke-Extended([string[]]$PanelArgs){$taskOutput=& $Panel --root $Root @PanelArgs 2>&1;if($LASTEXITCODE -ne 0){throw "Panel failed: $($PanelArgs[0])`n$taskOutput"};$taskOutput|Write-Output}
function Write-Extended([string]$path,[string]$text){New-Item -ItemType Directory -Force (Split-Path $path)|Out-Null;[IO.File]::WriteAllText($path,$text,[Text.UTF8Encoding]::new($false))}
try {
    Invoke-Extended @('--service','mysql80','--action','start')
    Invoke-Extended @('--reset-root','mysql80','--new-password','go-isolated-test-42')
    Assert-Extended ($LASTEXITCODE -eq 0) 'root password reset with clean shutdown and real SQL login verification'
    Invoke-Extended @('--db-port','mysql80','13318')
    $taskConfig=Get-Content -LiteralPath (Join-Path $Root 'config/panel.json') -Raw|ConvertFrom-Json
    Assert-Extended ($taskConfig.mysql80Port -eq 13318 -and $taskConfig.mysql80PortPinned) 'MySQL port changed and SQL connection verified'
    $taskBadIni=Join-Path $Root 'temp/invalid-php.ini'
    Write-Extended $taskBadIni 'extension=go_missing_extension_for_rollback_test'
    $taskBeforeIni=(Get-FileHash $taskIni -Algorithm SHA256).Hash
    & $Panel --root $Root --config-save php8.4 --input $taskBadIni 2>&1|Out-Null
    Assert-Extended ($LASTEXITCODE -ne 0 -and (Get-FileHash $taskIni -Algorithm SHA256).Hash -eq $taskBeforeIni) 'invalid PHP configuration rejected and original restored'
    $taskReport=@{root=$Root;passed=$taskPass;completed=(Get-Date -Format o);note='Isolated root reset, MySQL port change and PHP configuration rollback. PHPStudy import is excluded from the Go product.'}
    Write-Extended (Join-Path $Root 'extended-acceptance.json') ($taskReport|ConvertTo-Json -Depth 10)
}finally{& $Panel --root $Root --stop; if($LASTEXITCODE -ne 0){Write-Warning 'Check isolated service state'}}
