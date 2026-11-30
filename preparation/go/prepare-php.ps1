param(
    [Parameter(Mandatory=$true)][string]$Root,
    [string]$Manifest = (Join-Path $PSScriptRoot 'php-components.json'),
    [string]$Cache = (Join-Path $PSScriptRoot '../../artifacts/go/downloads'),
    [string]$MirrorBaseUrl
)
$ErrorActionPreference='Stop'
$Root=[IO.Path]::GetFullPath($Root)
$Cache=[IO.Path]::GetFullPath($Cache)
$taskRootPrefix=$Root.TrimEnd('\','/')+[IO.Path]::DirectorySeparatorChar
$taskPlan=Get-Content -LiteralPath $Manifest -Raw|ConvertFrom-Json
$taskVCRuntime=$null
if(@($taskPlan.components|Where-Object toolchain -eq 'vs18').Count -gt 0){
    $taskVCRuntime=& (Join-Path $PSScriptRoot 'prepare-vc-runtime.ps1') -Cache $Cache
}
if(!$MirrorBaseUrl){$MirrorBaseUrl=$taskPlan.mirrorBaseUrl}
if($MirrorBaseUrl){$taskMirror=[Uri]($MirrorBaseUrl.TrimEnd('/')+'/');if($taskMirror.Scheme -ne 'https' -or $taskMirror.UserInfo -or $taskMirror.Query){throw 'Mirror base must be a plain HTTPS base URL'}}
New-Item -ItemType Directory -Force $Cache,(Join-Path $Root 'temp'),(Join-Path $Root 'backups')|Out-Null
$taskLock=[IO.File]::Open((Join-Path $Root 'temp/panel-operation.lock'),[IO.FileMode]::OpenOrCreate,[IO.FileAccess]::ReadWrite,[IO.FileShare]::None)
$taskRecord=[Collections.Generic.List[object]]::new()
try {
    foreach($taskComponent in $taskPlan.components){
        if($taskComponent.branch -notmatch '^8\.[456]$' -or $taskComponent.archiveSha256 -notmatch '^[a-f0-9]{64}$'){throw 'Invalid PHP manifest'}
        $taskUri=[Uri]$taskComponent.source
        if($taskUri.Scheme -ne 'https' -or $taskUri.Host -ne 'downloads.php.net'){throw 'PHP source must use the official download host'}
        $taskZip=Join-Path $Cache ([IO.Path]::GetFileName($taskUri.AbsolutePath))
        $taskDownloadSource=$taskComponent.source
        if($MirrorBaseUrl){
            if($taskComponent.objectKey -notmatch '^components/php/8\.[456]/[a-zA-Z0-9./_-]+\.zip$' -or $taskComponent.objectKey.Contains('..')){throw 'Invalid versioned component object key'}
            $taskDownloadSource=([Uri]::new($taskMirror,$taskComponent.objectKey)).AbsoluteUri
        }
        if(!(Test-Path -LiteralPath $taskZip)){
            Write-Output "Downloading official PHP $($taskComponent.windowsBuild) x64 NTS"
            Invoke-WebRequest $taskDownloadSource -OutFile ($taskZip+'.part')
            if((Get-FileHash -LiteralPath ($taskZip+'.part') -Algorithm SHA256).Hash -ne $taskComponent.archiveSha256){throw 'PHP archive checksum mismatch'}
            Move-Item -LiteralPath ($taskZip+'.part') -Destination $taskZip
        }
        if((Get-FileHash -LiteralPath $taskZip -Algorithm SHA256).Hash -ne $taskComponent.archiveSha256){throw 'Cached PHP archive checksum mismatch'}
        $taskTarget=[IO.Path]::GetFullPath((Join-Path $Root ('soft/php/'+$taskComponent.branch)))
        if(!$taskTarget.StartsWith($taskRootPrefix,[StringComparison]::OrdinalIgnoreCase)){throw 'PHP target escapes root'}
        $taskBusy=@(Get-Process -Name php,php-cgi -ErrorAction SilentlyContinue|Where-Object {$_.Path -and $_.Path.StartsWith($taskTarget+'\',[StringComparison]::OrdinalIgnoreCase)})
        if($taskBusy.Count -ne 0){throw "Stop PHP $($taskComponent.branch) in this environment before replacing it"}
        $taskStage=Join-Path $Root ('temp/php-'+$taskComponent.branch+'-'+[Guid]::NewGuid().ToString('N'))
        Expand-Archive -LiteralPath $taskZip -DestinationPath $taskStage
        if($taskComponent.toolchain -eq 'vs18'){
            foreach($taskDLL in Get-ChildItem -LiteralPath $taskVCRuntime -Filter '*.dll' -File){Copy-Item -LiteralPath $taskDLL.FullName -Destination (Join-Path $taskStage $taskDLL.Name)}
            Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'vc-runtime.json') -Destination (Join-Path $taskStage 'VC-RUNTIME-MANIFEST.json')
            [IO.File]::WriteAllText((Join-Path $taskStage 'VC-RUNTIME-NOTICE.txt'),"Microsoft Visual C++ v14 x64 runtime; app-local deployment. Copyright Microsoft Corporation. License: https://aka.ms/VCRedistLicense`r`nSource and checksums: preparation/go/vc-runtime.json`r`n",[Text.UTF8Encoding]::new($false))
        }
        $taskRootSlash=$Root.Replace('\','/')
        $taskBranch=$taskComponent.branch
        foreach($taskFolder in @('logs','temp/uploads',('temp/sessions-'+$taskBranch))){New-Item -ItemType Directory -Force (Join-Path $Root $taskFolder)|Out-Null}
        $taskIni=@"
[PHP]
engine=On
short_open_tag=Off
expose_php=Off
max_execution_time=120
max_input_time=120
max_input_vars=10000
memory_limit=256M
error_reporting=E_ALL
display_errors=Off
display_startup_errors=Off
log_errors=On
error_log="$taskRootSlash/logs/php-$taskBranch.log"
variables_order="GPCS"
request_order="GP"
default_charset="UTF-8"
extension_dir="$taskRootSlash/soft/php/$taskBranch/ext"
file_uploads=On
upload_tmp_dir="$taskRootSlash/temp/uploads"
upload_max_filesize=128M
post_max_size=160M
date.timezone=Asia/Tokyo
session.save_path="$taskRootSlash/temp/sessions-$taskBranch"
cgi.fix_pathinfo=0
opcache.enable=0
extension=mbstring
extension=fileinfo
extension=curl
extension=openssl
extension=gd
extension=pdo_mysql
extension=pdo_sqlite
extension=sqlite3
extension=zip
extension=mysqli
extension=sodium
extension=intl
extension=exif
"@
        [IO.File]::WriteAllText((Join-Path $taskStage 'php.ini'),$taskIni,[Text.UTF8Encoding]::new($false))
        # Probe the unmodified official binary before replacing a component directory.
        $taskVersion=& (Join-Path $taskStage 'php.exe') -n -r 'echo PHP_VERSION;' 2>&1
        if($LASTEXITCODE -ne 0 -or $taskVersion -ne $taskComponent.version){throw "PHP executable version check failed: $taskVersion"}
        if(Test-Path -LiteralPath $taskTarget){
            $taskBackup=[IO.Path]::GetFullPath((Join-Path $Root ('backups/php-'+$taskBranch+'-'+(Get-Date -Format 'yyyyMMdd-HHmmssffff'))))
            if(!$taskBackup.StartsWith($taskRootPrefix,[StringComparison]::OrdinalIgnoreCase)){throw 'PHP backup escapes root'}
            Move-Item -LiteralPath $taskTarget -Destination $taskBackup
        }
        New-Item -ItemType Directory -Force (Split-Path $taskTarget)|Out-Null
        Move-Item -LiteralPath $taskStage -Destination $taskTarget
        $taskProbe=& (Join-Path $taskTarget 'php.exe') -c (Join-Path $taskTarget 'php.ini') -r 'echo extension_loaded(''pdo_mysql'') && extension_loaded(''sqlite3'') && extension_loaded(''openssl'') && extension_loaded(''curl'') ? ''extensions-ok'' : ''extensions-missing'';' 2>&1
        if($LASTEXITCODE -ne 0 -or ($taskProbe -join '') -ne 'extensions-ok'){throw "Official PHP extension check failed: $taskProbe; previous directory preserved in backups"}
        $taskRecord.Add(@{branch=$taskBranch;version=$taskVersion;windowsBuild=$taskComponent.windowsBuild;source=$taskComponent.source;archiveSha256=$taskComponent.archiveSha256;probeSha256=(Get-FileHash -LiteralPath (Join-Path $taskTarget 'php.exe') -Algorithm SHA256).Hash.ToLowerInvariant();extensions='verified'})
        Write-Output "Verified PHP $taskVersion x64 NTS and database/crypto extensions"
    }
    [IO.File]::WriteAllText((Join-Path $Root 'php-components-verified.json'),(@{preparedAt=(Get-Date -Format o);components=$taskRecord}|ConvertTo-Json -Depth 10),[Text.UTF8Encoding]::new($false))
} finally {$taskLock.Dispose()}
