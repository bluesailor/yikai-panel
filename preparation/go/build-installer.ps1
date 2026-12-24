param(
 [Parameter(Mandatory=$true)][string]$Bundle,
 [string]$Output=(Join-Path $PSScriptRoot '../../artifacts/go/release'),
 [string]$ISCC=(Join-Path $env:LOCALAPPDATA 'Programs/Inno Setup 6/ISCC.exe'),
 [switch]$Fast
)
# Builds the release installer from a fresh bundle (assemble-bundle.ps1).
# The version is taken from internal/version/version.go and must match the
# file version of the bundled executable. Nothing is uploaded or copied to a
# publishing directory.
$ErrorActionPreference='Stop'
. (Join-Path $PSScriptRoot 'bundle-files.ps1')
$Bundle=[IO.Path]::GetFullPath($Bundle);$Output=[IO.Path]::GetFullPath($Output)
$taskRepo=[IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../..'))
if([IO.File]::ReadAllText((Join-Path $taskRepo 'internal/version/version.go')) -notmatch 'const Number = "(\d+\.\d+\.\d+)"'){throw 'internal/version/version.go has no numeric release version'}
$Version=$Matches[1]
if(!(Test-Path -LiteralPath $ISCC)){throw 'Inno Setup 6 compiler is required'}
$taskPanel=Join-Path $Bundle 'soft/panel/YikaiPanel-Go.exe'
if(!(Test-Path -LiteralPath $taskPanel)){throw 'Use a fresh Go bundle from assemble-bundle.ps1'}
if((Get-Item -LiteralPath $taskPanel).VersionInfo.FileVersion -ne "$Version.0"){throw "Bundled executable is not version $Version"}
foreach($taskName in @('config','wwwroot','data')){if(Test-Path -LiteralPath (Join-Path $Bundle $taskName)){throw "Runtime directory cannot be packaged: $taskName"}}
if(Get-ChildItem -LiteralPath (Join-Path $Bundle 'soft/panel') -Filter 'YikaiLocal*.exe'){throw 'The .NET panel is not part of the release package'}
$taskSoft=Join-Path $Bundle 'soft'
foreach($taskFile in Get-ChildItem -LiteralPath $taskSoft -Recurse -Force -File){
 $taskRelative=$taskFile.FullName.Substring($taskSoft.Length+1).Replace('\','/')
 if($taskFile.Extension -in @('.key','.pfx','.p12','.pem','.db','.sqlite','.sqlite3','.pid','.log','.bak') -or
    $taskFile.Name -in @('.env','panel.json','tabs.ini','portable_settings.txt')){
  throw "Runtime data or key file in installer: $taskRelative"
 }
 if($taskRelative -notmatch '^(php|panel|sftpgo)/' -and !(Test-BundleComponentFile $taskRelative)){
  throw "Unexpected component file in installer: $taskRelative"
 }
}
$taskSFTPGo=Get-Content -LiteralPath (Join-Path $PSScriptRoot 'sftpgo-component.json') -Raw | ConvertFrom-Json
$taskSFTPGoDir=Join-Path $Bundle 'soft/sftpgo'
foreach($taskName in @('LICENSE.txt','NOTICE.txt','Yikai-SFTPGo-Source.json','templates/email/reset-password.html')) {
 if(!(Test-Path -LiteralPath (Join-Path $taskSFTPGoDir $taskName) -PathType Leaf)){throw "Missing bundled SFTPGo file: $taskName"}
}
if((Get-FileHash -LiteralPath (Join-Path $taskSFTPGoDir 'sftpgo.exe')).Hash -ne $taskSFTPGo.binarySha256 -or
   (Get-FileHash -LiteralPath (Join-Path $taskSFTPGoDir "sftpgo-v$($taskSFTPGo.version)-source.tar.gz")).Hash -ne $taskSFTPGo.sourceSha256){
 throw 'Bundled SFTPGo binary or corresponding source checksum mismatch'
}
if(Test-Path -LiteralPath (Join-Path $taskSFTPGoDir 'sftpgo.db')){throw 'An SFTPGo database cannot be installed from the bundle'}
New-Item -ItemType Directory -Force $Output|Out-Null
$taskStage=Join-Path $Output ('payload-'+(Get-Date -Format 'yyyyMMdd-HHmmssffff'))
New-Item -ItemType Directory -Force $taskStage|Out-Null
try{
 Copy-Item -LiteralPath (Join-Path $Bundle 'soft') -Destination (Join-Path $taskStage 'soft') -Recurse
 Copy-Item -LiteralPath (Join-Path $Bundle 'soft/panel/THIRD-PARTY-NOTICES.md') -Destination (Join-Path $taskStage 'THIRD-PARTY-NOTICES.md')
 $taskBranches=@('8.4','8.5','8.6');$taskPHP=@{}
 foreach($taskVersion in $taskBranches){
  $taskIni=Join-Path $taskStage ('soft/php/'+$taskVersion+'/php.ini')
  $taskOriginal=[IO.File]::ReadAllText($taskIni)
  $taskText=$taskOriginal.Replace($Bundle.Replace('\','/')+'/', '@YIKAI_ROOT@/').Replace($Bundle+'\','@YIKAI_ROOT@/')
  if($taskText -eq $taskOriginal -or !$taskText.Contains('@YIKAI_ROOT@/')){throw "PHP $taskVersion is not rooted in the supplied bundle"}
  [IO.File]::WriteAllText($taskIni,$taskText,[Text.UTF8Encoding]::new($false))
  $taskPHP[$taskVersion]=((& (Join-Path $Bundle ('soft/php/'+$taskVersion+'/php.exe')) -n -r 'echo PHP_VERSION;') -join '')
 }
 $taskDefines=@("/DPayload=$taskStage","/DOutputDir=$Output","/DAppVersion=$Version")
 if($Fast){$taskDefines+='/DCompress=lzma2/fast'}
 & $ISCC @taskDefines (Join-Path $PSScriptRoot 'installer.iss')|Select-Object -Last 5
 if($LASTEXITCODE -ne 0){throw 'Installer compilation failed'}
}finally{
 Remove-Item -LiteralPath $taskStage -Recurse -Force -ErrorAction SilentlyContinue
}
$taskInstaller=Join-Path $Output ('YikaiPanel-'+$Version+'-setup-x64.exe')
$taskInfo=(Get-Item -LiteralPath $taskInstaller).VersionInfo
if($taskInfo.FileVersion.Trim() -ne "$Version.0" -or $taskInfo.ProductVersion.Trim() -ne $Version){throw 'Installer version resource does not match the release version'}
$taskHash=(Get-FileHash -LiteralPath $taskInstaller -Algorithm SHA256).Hash
[IO.File]::WriteAllText($taskInstaller+'.sha256',($taskHash+'  '+[IO.Path]::GetFileName($taskInstaller)+"`n"),[Text.UTF8Encoding]::new($false))
$taskReport=[ordered]@{product='Yikai Panel';runtime='go';version=$Version;fileName=[IO.Path]::GetFileName($taskInstaller);sha256=$taskHash.ToLowerInvariant();size=(Get-Item -LiteralPath $taskInstaller).Length;panelSha256=(Get-FileHash -LiteralPath $taskPanel -Algorithm SHA256).Hash.ToLowerInvariant();panelFileVersion="$Version.0";php=$taskPHP;sftpgo=$taskSFTPGo.version;upgradesFrom='0.9.3 and earlier (.NET panel, in place)';cleanInstall=$true;compression=$(if($Fast){'fast (test build)'}else{'max'});published=$false}
$taskReport|ConvertTo-Json|Set-Content -LiteralPath (Join-Path $Output 'artifact.json') -Encoding UTF8
$taskReport|ConvertTo-Json
