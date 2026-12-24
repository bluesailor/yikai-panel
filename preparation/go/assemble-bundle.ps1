param(
    [Parameter(Mandatory=$true)][string]$Destination,
    [string]$Components='D:/yikai',
    [string]$Go='go'
)
$ErrorActionPreference='Stop'
. (Join-Path $PSScriptRoot 'bundle-files.ps1')
$Destination=[IO.Path]::GetFullPath($Destination)
$Components=[IO.Path]::GetFullPath($Components)
$componentPrefix=(Join-Path $Components 'soft')+'\'
if(Test-Path -LiteralPath $Destination){throw 'Bundle destination must be new; do not assemble over an existing installation'}
if($Destination.StartsWith($Components+'\',[StringComparison]::OrdinalIgnoreCase)){throw 'Bundle must be separate from the component installation'}
New-Item -ItemType Directory -Force $Destination|Out-Null
function Copy-BundleTree([string]$source,[string]$target){
    $taskFullTarget=[IO.Path]::GetFullPath($target)
    if(!$taskFullTarget.StartsWith($Destination+'\',[StringComparison]::OrdinalIgnoreCase)){throw 'Bundle target escapes destination'}
    $taskInfo=Get-Item -LiteralPath $source
    if($taskInfo.Attributes -band [IO.FileAttributes]::ReparsePoint){throw 'Resolve linked component folders before packaging'}
    foreach($taskItem in Get-ChildItem -LiteralPath $source -Force){
        if($taskItem.Attributes -band [IO.FileAttributes]::ReparsePoint){throw 'Linked component files are not packaged'}
        if($taskItem.PSIsContainer){
            if($taskItem.Name -notin @('data','logs','temp','backups','.git','vhosts','ssl','htdocs','Snippets')){
                Copy-BundleTree $taskItem.FullName (Join-Path $taskFullTarget $taskItem.Name)
            }
        } elseif(Test-BundleComponentFile $taskItem.FullName.Substring($componentPrefix.Length)){
            New-Item -ItemType Directory -Force $taskFullTarget|Out-Null
            Copy-Item -LiteralPath $taskItem.FullName -Destination (Join-Path $taskFullTarget $taskItem.Name)
        }
    }
}
foreach($taskComponent in @('soft/nginx','soft/mysql/8.0','soft/db-manager/vendor')){
    Copy-BundleTree (Join-Path $Components $taskComponent) (Join-Path $Destination $taskComponent)
}
foreach($taskOptional in @('soft/apache/2.4.39','soft/mysql/5.7','soft/heidisql')){
    if(Test-Path -LiteralPath (Join-Path $Components $taskOptional)){Copy-BundleTree (Join-Path $Components $taskOptional) (Join-Path $Destination $taskOptional)}
}
& (Join-Path $PSScriptRoot 'prepare-php.ps1') -Root $Destination
& (Join-Path $PSScriptRoot 'prepare-sftpgo.ps1') -Root $Destination
& (Join-Path $PSScriptRoot 'build.ps1') -Go $Go -Output (Join-Path $Destination 'soft/panel/YikaiPanel-Go.exe')
if($LASTEXITCODE -ne 0){throw 'Panel build failed'}
$taskBranches=@(Get-ChildItem -LiteralPath (Join-Path $Destination 'soft/php') -Directory|Select-Object -ExpandProperty Name|Sort-Object)
if(($taskBranches -join ',') -ne '8.4,8.5,8.6'){throw 'Bundle must contain exactly the three official PHP branches'}
Write-Output "Go bundle ready: $Destination"
Write-Output 'PHP 8.4 / 8.5 / 8.6 official Windows x64 NTS; default PHP 8.6'
Write-Output 'PHP 8.6 includes the signed Microsoft VC++ v14 x64 runtime locally; PHP 8.4/8.5 use the existing system runtime.'
