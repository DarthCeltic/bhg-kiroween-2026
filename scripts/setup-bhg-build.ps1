[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$BuildRoot,

    [ValidateRange(1, 4096)]
    [double]$MinCFreeGiB = 50,

    [ValidateRange(1, 4096)]
    [double]$ReclaimBelowCFreeGiB = 65,

    [ValidateRange(1, 600)]
    [int]$QueuePollSeconds = 15,

    [ValidateRange(0, 86400)]
    [int]$QueueTimeoutSeconds = 3600
)

$ErrorActionPreference = 'Stop'
if ($ReclaimBelowCFreeGiB -lt $MinCFreeGiB) {
    throw 'ReclaimBelowCFreeGiB must be at least MinCFreeGiB.'
}

$root = [System.IO.Path]::GetFullPath($BuildRoot).TrimEnd('\')
if ($root.StartsWith('\\', [System.StringComparison]::OrdinalIgnoreCase)) {
    throw 'Use a local NTFS volume for private build storage.'
}
if (-not (Test-Path -LiteralPath $root -PathType Container)) {
    New-Item -ItemType Directory -Path $root -Force | Out-Null
}
$rootItem = Get-Item -LiteralPath $root -Force
if (([int]$rootItem.Attributes -band [int][System.IO.FileAttributes]::ReparsePoint) -ne 0) {
    throw "Build root cannot be a junction or symbolic link: $root"
}

$identity = [System.Security.Principal.WindowsIdentity]::GetCurrent().Name
$grantArgs = @(
    $root,
    '/inheritance:r',
    '/grant:r',
    "${identity}:(OI)(CI)F",
    'NT AUTHORITY\SYSTEM:(OI)(CI)F',
    'BUILTIN\Administrators:(OI)(CI)F'
)
$aclOutput = & icacls.exe @grantArgs 2>&1
if ($LASTEXITCODE -ne 0) {
    throw "Could not protect build root '$root': $($aclOutput -join ' ')"
}

$requiredDirectories = @(
    'archive', 'cache\go', 'cache\npm', 'cache\nuget\packages', 'cache\nuget-http', 'cache\dotnet-cli',
    'dev-data', 'logs', 'outputs', 'runs', 'staging', 'state', 'unpacked'
)
foreach ($relative in $requiredDirectories) {
    $directory = Join-Path $root $relative
    if (-not (Test-Path -LiteralPath $directory -PathType Container)) {
        New-Item -ItemType Directory -Path $directory -Force | Out-Null
    }
}

$configDirectory = Join-Path $env:LOCALAPPDATA 'BHG'
if (-not (Test-Path -LiteralPath $configDirectory -PathType Container)) {
    New-Item -ItemType Directory -Path $configDirectory -Force | Out-Null
}
$configAclOutput = & icacls.exe $configDirectory /inheritance:r /grant:r "${identity}:(OI)(CI)F" 'NT AUTHORITY\SYSTEM:(OI)(CI)F' 'BUILTIN\Administrators:(OI)(CI)F' 2>&1
if ($LASTEXITCODE -ne 0) {
    throw "Could not protect local BHG build settings: $($configAclOutput -join ' ')"
}

$settings = [pscustomobject]@{
    buildRoot = $root
    minCFreeGiB = $MinCFreeGiB
    reclaimBelowCFreeGiB = $ReclaimBelowCFreeGiB
    queuePollSeconds = $QueuePollSeconds
    queueTimeoutSeconds = $QueueTimeoutSeconds
}
$settingsPath = Join-Path $configDirectory 'build-settings.json'
$tempPath = $settingsPath + '.' + [Guid]::NewGuid().ToString('N') + '.tmp'
$json = $settings | ConvertTo-Json -Depth 3
[System.IO.File]::WriteAllText($tempPath, $json, [System.Text.UTF8Encoding]::new($false))
if (Test-Path -LiteralPath $settingsPath -PathType Leaf) {
    [System.IO.File]::Replace($tempPath, $settingsPath, $null)
}
else {
    [System.IO.File]::Move($tempPath, $settingsPath)
}

$rootAcl = Get-Acl -LiteralPath $root
$broadAccess = @($rootAcl.Access | Where-Object { $_.IdentityReference.Value -match '(?i)(^Everyone$|Authenticated Users|^BUILTIN\\Users$|\\Guests$)' })
if ($broadAccess.Count -gt 0 -or $rootAcl.Owner -ine $identity) {
    throw "Build root '$root' did not pass private-owner ACL readback."
}

Write-Output "Configured BHG local build root: $root"
Write-Output "C: reserve: $MinCFreeGiB GiB; reclaim threshold: $ReclaimBelowCFreeGiB GiB"
Write-Output "Local settings: $settingsPath"
Write-Output 'Build root access is restricted to the current owner, SYSTEM, and Administrators.'
