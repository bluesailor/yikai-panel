param(
    [string]$Go = 'go',
    [string]$Output = (Join-Path $PSScriptRoot '../../artifacts/go/YikaiPanel-Go.exe'),
    [switch]$Console
)
# Builds the panel executable. The release number comes from
# internal/version/version.go only; the Windows version resource and the
# manifest must agree with it or the build fails.
$ErrorActionPreference = 'Stop'
$taskRepo = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../..'))
$Output = [IO.Path]::GetFullPath($Output)
$taskVersionSource = [IO.File]::ReadAllText((Join-Path $taskRepo 'internal/version/version.go'))
if ($taskVersionSource -notmatch 'const Number = "(\d+)\.(\d+)\.(\d+)"') { throw 'internal/version/version.go has no numeric release version' }
$taskVersion = '{0}.{1}.{2}' -f $Matches[1], $Matches[2], $Matches[3]
$taskParts = @([int]$Matches[1], [int]$Matches[2], [int]$Matches[3])
$taskManifest = Join-Path $taskRepo 'cmd/yikai-panel/app.manifest'
if (![IO.File]::ReadAllText($taskManifest).Contains('assemblyIdentity version="' + $taskVersion + '.0"')) { throw "app.manifest does not declare $taskVersion.0" }
Push-Location $taskRepo
try {
    & $Go mod download
    if ($LASTEXITCODE -ne 0) { throw 'Go dependency restore failed' }
    $taskResourceTool = Join-Path ((& $Go env GOPATH).Trim()) 'bin/goversioninfo.exe'
    if (!(Test-Path -LiteralPath $taskResourceTool)) {
        & $Go install github.com/josephspurrier/goversioninfo/cmd/goversioninfo@v1.4.1
        if ($LASTEXITCODE -ne 0) { throw 'Resource compiler installation failed' }
    }
    $taskResource = Join-Path $taskRepo 'cmd/yikai-panel/rsrc_windows_amd64.syso'
    $taskInfo = Join-Path ([IO.Path]::GetTempPath()) ('yikai-versioninfo-' + [guid]::NewGuid().ToString('N') + '.json')
    $taskFixed = @{ Major = $taskParts[0]; Minor = $taskParts[1]; Patch = $taskParts[2]; Build = 0 }
    @{
        FixedFileInfo  = @{ FileVersion = $taskFixed; ProductVersion = $taskFixed; FileFlagsMask = '3f'; FileFlags = '00'; FileOS = '040004'; FileType = '01'; FileSubType = '00' }
        StringFileInfo = @{ CompanyName = 'Yikai'; FileDescription = 'Yikai Panel'; FileVersion = "$taskVersion.0"; InternalName = 'YikaiPanel'; LegalCopyright = 'Copyright Yikai. Apache License 2.0.'; OriginalFilename = 'YikaiPanel-Go.exe'; ProductName = 'Yikai Panel'; ProductVersion = $taskVersion }
        VarFileInfo    = @{ Translation = @{ LangID = '0409'; CharsetID = '04B0' } }
    } | ConvertTo-Json -Depth 5 | Set-Content -LiteralPath $taskInfo -Encoding ascii
    & $taskResourceTool -64 -manifest $taskManifest -icon (Join-Path $taskRepo 'src/Assets/app.ico') -o $taskResource $taskInfo
    if ($LASTEXITCODE -ne 0) { throw 'Windows resource generation failed' }
    New-Item -ItemType Directory -Force ([IO.Path]::GetDirectoryName($Output)) | Out-Null
    $taskFlags = '-s -w'
    if (!$Console) { $taskFlags += ' -H windowsgui' }
    & $Go build -trimpath -ldflags $taskFlags -o $Output ./cmd/yikai-panel
    if ($LASTEXITCODE -ne 0) { throw 'Go build failed' }
    $taskFileVersion = (Get-Item -LiteralPath $Output).VersionInfo.FileVersion
    if ($taskFileVersion -ne "$taskVersion.0") { throw "Executable file version is '$taskFileVersion', expected $taskVersion.0" }
    $taskLicenseDirectory = Join-Path ([IO.Path]::GetDirectoryName($Output)) 'licenses/go'
    New-Item -ItemType Directory -Force $taskLicenseDirectory | Out-Null
    Get-ChildItem -LiteralPath (Join-Path $taskRepo 'docs/licenses/go') -File | ForEach-Object {
        Copy-Item -LiteralPath $_.FullName -Destination (Join-Path $taskLicenseDirectory $_.Name) -Force
    }
    Copy-Item -LiteralPath (Join-Path $taskRepo 'THIRD-PARTY-NOTICES.md') -Destination (Join-Path ([IO.Path]::GetDirectoryName($Output)) 'THIRD-PARTY-NOTICES.md') -Force
    Get-Item -LiteralPath $Output | Select-Object FullName, Length, @{ n = 'FileVersion'; e = { $_.VersionInfo.FileVersion } }
} finally {
    if ($taskInfo -and (Test-Path -LiteralPath $taskInfo)) { Remove-Item -LiteralPath $taskInfo }
    if ($taskResource -and (Test-Path -LiteralPath $taskResource)) { Remove-Item -LiteralPath $taskResource }
    Pop-Location
}
