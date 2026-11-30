param(
 [string]$Cache=(Join-Path $PSScriptRoot '../../artifacts/go/downloads'),
 [string]$Manifest=(Join-Path $PSScriptRoot 'vc-runtime.json')
)
# Extract signed redistributable files for app-local deployment. Never execute
# the installer or modify the machine's centrally installed VC runtime.
$ErrorActionPreference='Stop'
$Cache=[IO.Path]::GetFullPath($Cache)
$taskPlan=Get-Content -LiteralPath $Manifest -Raw|ConvertFrom-Json
if($taskPlan.version -notmatch '^14\.\d+\.\d+\.\d+$' -or $taskPlan.archiveSha256 -notmatch '^[a-f0-9]{64}$'){throw 'Invalid VC runtime metadata'}
$taskURI=[Uri]$taskPlan.source
if($taskURI.Scheme -ne 'https' -or $taskURI.Host -ne 'download.visualstudio.microsoft.com'){throw 'Use the official Microsoft runtime source'}
$taskTarget=Join-Path $Cache ('vc-runtime-'+$taskPlan.version)
function Test-RuntimeFiles([string]$directory){
 foreach($taskFile in $taskPlan.files){
  if($taskFile.name -notmatch '^[a-zA-Z0-9_]+\.dll$' -or $taskFile.sha256 -notmatch '^[a-f0-9]{64}$'){throw 'Invalid runtime file metadata'}
  $taskPath=Join-Path $directory $taskFile.name
  if(!(Test-Path -LiteralPath $taskPath) -or (Get-FileHash -LiteralPath $taskPath).Hash -ne $taskFile.sha256){return $false}
 }
 return $true
}
if(Test-RuntimeFiles $taskTarget){Write-Output $taskTarget;return}
New-Item -ItemType Directory -Force $Cache|Out-Null
$taskInstaller=Join-Path $Cache ('vc-redist-x64-'+$taskPlan.version+'.exe')
if(!(Test-Path -LiteralPath $taskInstaller)){Invoke-WebRequest $taskPlan.source -OutFile $taskInstaller}
if((Get-FileHash -LiteralPath $taskInstaller).Hash -ne $taskPlan.archiveSha256){throw 'Microsoft runtime archive checksum mismatch'}
$taskSignature=Get-AuthenticodeSignature -LiteralPath $taskInstaller
if($taskSignature.Status -ne 'Valid' -or $taskSignature.SignerCertificate.Subject -notlike '*Microsoft Corporation*'){throw 'Valid Microsoft runtime signature required'}
$taskStage=Join-Path $Cache ('vc-extract-'+[Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Force $taskStage|Out-Null
if(!('YikaiRuntimeCabArchive' -as [type])){
 Add-Type -TypeDefinition @'
using System;using System.Collections.Generic;
public static class YikaiRuntimeCabArchive {
 public static long[][] Find(byte[] data) {
  var found=new List<long[]>();
  for(int i=0;i+36<data.Length;i++) {
   if(data[i]==77&&data[i+1]==83&&data[i+2]==67&&data[i+3]==70) {
    uint length=BitConverter.ToUInt32(data,i+8);
    if(length>=36&&(long)i+length<=data.Length&&data[i+24]==3&&data[i+25]==1)found.Add(new long[]{i,length});
   }
  }
  return found.ToArray();
 }
}
'@
}
$taskBytes=[IO.File]::ReadAllBytes($taskInstaller)
$taskIndex=0
foreach($taskCab in [YikaiRuntimeCabArchive]::Find($taskBytes)){
 $taskDirectory=Join-Path $taskStage ('container-'+$taskIndex)
 New-Item -ItemType Directory -Force $taskDirectory|Out-Null
 $taskData=New-Object byte[] $taskCab[1]
 [Array]::Copy($taskBytes,$taskCab[0],$taskData,0,$taskCab[1])
 $taskCabPath=Join-Path $taskDirectory 'payload.cab'
 [IO.File]::WriteAllBytes($taskCabPath,$taskData)
 & expand.exe $taskCabPath '-F:*' $taskDirectory|Out-Null
 if($LASTEXITCODE -ne 0){throw 'Microsoft runtime container extraction failed'}
 $taskIndex++
}
$taskManifests=@(Get-ChildItem -LiteralPath $taskStage -Recurse -File|Where-Object Name -eq '0')
if($taskManifests.Count -ne 1){throw 'Microsoft bundle manifest missing'}
[xml]$taskBurn=Get-Content -LiteralPath $taskManifests[0].FullName -Raw
$taskPayloads=@($taskBurn.BurnManifest.Payload|Where-Object {$_.FilePath -eq 'packages\vcRuntimeMinimum_amd64\cab1.cab'})
if($taskPayloads.Count -ne 1 -or $taskPayloads[0].SourcePath -notmatch '^a\d+$'){throw 'Microsoft x64 runtime payload missing'}
$taskPayload=@(Get-ChildItem -LiteralPath $taskStage -Recurse -File|Where-Object Name -eq $taskPayloads[0].SourcePath)
if($taskPayload.Count -ne 1){throw 'Microsoft x64 runtime payload is ambiguous'}
$taskExpanded=Join-Path $taskStage 'x64'
New-Item -ItemType Directory -Force $taskExpanded|Out-Null
& expand.exe $taskPayload[0].FullName '-F:*' $taskExpanded|Out-Null
if($LASTEXITCODE -ne 0){throw 'Microsoft x64 runtime DLL extraction failed'}
New-Item -ItemType Directory -Force $taskTarget|Out-Null
foreach($taskFile in $taskPlan.files){
 $taskSource=Join-Path $taskExpanded ($taskFile.name+'_amd64')
 if((Get-FileHash -LiteralPath $taskSource).Hash -ne $taskFile.sha256){throw 'Extracted runtime DLL checksum mismatch'}
 $taskSignature=Get-AuthenticodeSignature -LiteralPath $taskSource
 if($taskSignature.Status -ne 'Valid' -or $taskSignature.SignerCertificate.Subject -notlike '*Microsoft Corporation*'){throw 'Valid Microsoft DLL signature required'}
 Copy-Item -LiteralPath $taskSource -Destination (Join-Path $taskTarget $taskFile.name)
}
if(!(Test-RuntimeFiles $taskTarget)){throw 'Runtime DLL cache verification failed'}
Write-Output $taskTarget
