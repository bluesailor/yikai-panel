param(
    [Parameter(Mandatory=$true)][string]$Root,
    [string]$Cache = (Join-Path $PSScriptRoot '../../artifacts/go/downloads')
)
$ErrorActionPreference = 'Stop'
$manifestPath = Join-Path $PSScriptRoot 'sftpgo-component.json'
$component = Get-Content -LiteralPath $manifestPath -Raw | ConvertFrom-Json
$target = [IO.Path]::GetFullPath((Join-Path $Root 'soft/sftpgo'))
if (Test-Path -LiteralPath $target) { throw 'Package SFTPGo into a fresh bundle' }
New-Item -ItemType Directory -Force -Path $Cache | Out-Null
$Cache = [IO.Path]::GetFullPath($Cache)

function Get-VerifiedArchive([string]$uri, [string]$file, [string]$sha256) {
    $path = Join-Path $Cache $file
    if (!(Test-Path -LiteralPath $path)) {
        $partial = $path + '.' + [Guid]::NewGuid().ToString('N') + '.part'
        try {
            Invoke-WebRequest -Uri $uri -OutFile $partial
            if ((Get-FileHash -LiteralPath $partial).Hash -ne $sha256) { throw "Checksum mismatch: $file" }
            Move-Item -LiteralPath $partial -Destination $path
        } finally {
            if (Test-Path -LiteralPath $partial) { Remove-Item -LiteralPath $partial }
        }
    }
    if ((Get-FileHash -LiteralPath $path).Hash -ne $sha256) { throw "Cached archive checksum mismatch: $file" }
    return $path
}

$binaryArchive = Get-VerifiedArchive $component.archive "sftpgo_v$($component.version)_windows_portable.zip" $component.archiveSha256
$sourceArchive = Get-VerifiedArchive $component.sourceArchive "sftpgo-v$($component.version)-source.tar.gz" $component.sourceSha256
Add-Type -AssemblyName System.IO.Compression.FileSystem
New-Item -ItemType Directory -Force -Path $target | Out-Null
$zip = [IO.Compression.ZipFile]::OpenRead($binaryArchive)
try {
    foreach ($entry in $zip.Entries) {
        if (!$entry.Name) { continue }
        $name = $entry.FullName.Replace('\', '/')
        if ($name -notin @('sftpgo.exe', 'sftpgo.json', 'LICENSE.txt', 'NOTICE.txt') -and $name -notmatch '^(templates|static|openapi)/') { continue }
        $destination = [IO.Path]::GetFullPath((Join-Path $target $name))
        if (!$destination.StartsWith($target + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase)) {
            throw "Invalid SFTPGo archive path: $name"
        }
        New-Item -ItemType Directory -Force -Path (Split-Path $destination) | Out-Null
        [IO.Compression.ZipFileExtensions]::ExtractToFile($entry, $destination)
    }
} finally {
    $zip.Dispose()
}
if ((Get-FileHash -LiteralPath (Join-Path $target 'sftpgo.exe')).Hash -ne $component.binarySha256) { throw 'SFTPGo executable checksum mismatch' }
foreach ($required in @('LICENSE.txt', 'NOTICE.txt', 'templates/email/reset-password.html')) {
    if (!(Test-Path -LiteralPath (Join-Path $target $required) -PathType Leaf)) { throw "Missing SFTPGo distribution file: $required" }
}
Copy-Item -LiteralPath $sourceArchive -Destination $target
Copy-Item -LiteralPath $manifestPath -Destination (Join-Path $target 'Yikai-SFTPGo-Source.json')
Write-Output "Bundled official SFTPGo $($component.version) x64 with source and notices"
