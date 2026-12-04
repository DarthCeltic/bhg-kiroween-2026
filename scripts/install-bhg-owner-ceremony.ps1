[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [ValidatePattern('^[0-9a-fA-F]{64}$')]
    [string]$ExpectedManifestSHA256,
    [Parameter(Mandatory = $true)]
    [ValidatePattern('^[0-9a-fA-F]{64}$')]
    [string]$ExpectedInstallerSHA256
)

$ErrorActionPreference = 'Stop'
$effectiveExecutionPolicy = Get-ExecutionPolicy
if ($effectiveExecutionPolicy -ne [Microsoft.PowerShell.ExecutionPolicy]::AllSigned) {
    throw "The owner installer requires effective AllSigned policy; current policy is '$effectiveExecutionPolicy'. Stop and follow the signed-bundle walkthrough."
}
$sourceBundleRoot = (Resolve-Path -LiteralPath $PSScriptRoot).Path
$programFilesRoot = [System.Environment]::GetFolderPath([System.Environment+SpecialFolder]::ProgramFiles)
$resolvedProgramFilesRoot = [System.IO.Path]::GetFullPath($programFilesRoot).TrimEnd('\') + '\'
$resolvedEntrypointRoot = [System.IO.Path]::GetFullPath($sourceBundleRoot)
$entrypointRootItem = Get-Item -LiteralPath $resolvedEntrypointRoot -Force
$entrypointRootACL = Get-Acl -LiteralPath $resolvedEntrypointRoot
$entrypointAdministratorsSID = [System.Security.Principal.SecurityIdentifier]::new('S-1-5-32-544')
$entrypointSystemSID = [System.Security.Principal.SecurityIdentifier]::new('S-1-5-18')
$entrypointRootRules = @($entrypointRootACL.GetAccessRules($true, $true, [System.Security.Principal.SecurityIdentifier]))
if (-not $resolvedEntrypointRoot.StartsWith($resolvedProgramFilesRoot, [System.StringComparison]::OrdinalIgnoreCase) -or
    -not (Split-Path -Leaf $resolvedEntrypointRoot).StartsWith('BHG-Owner-Ceremony-PreStage-', [System.StringComparison]::OrdinalIgnoreCase) -or
    ($entrypointRootItem.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0 -or
    -not $entrypointRootACL.AreAccessRulesProtected -or
    $entrypointRootACL.GetOwner([System.Security.Principal.SecurityIdentifier]).Value -ne $entrypointAdministratorsSID.Value -or
    $entrypointRootRules.Count -ne 2 -or
    @($entrypointRootRules | Where-Object { $_.IdentityReference.Value -eq $entrypointAdministratorsSID.Value -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl }).Count -ne 1 -or
    @($entrypointRootRules | Where-Object { $_.IdentityReference.Value -eq $entrypointSystemSID.Value -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl }).Count -ne 1) {
    throw 'The owner installer must run from the verified Administrators/SYSTEM-only Program Files pre-stage created from the private Actions summary. Never run it from the extracted bundle.'
}
$stageRoot = Join-Path $programFilesRoot ('BHG-Owner-Ceremony-Install-' + [Guid]::NewGuid().ToString('N'))
$stageCreated = $false
$bundleRoot = $stageRoot
$packageName = 'DarthCeltic.BHG'
$serviceName = 'BHGProtectedState'
$manifestPath = Join-Path $bundleRoot 'bundle-manifest.json'
$certificatePath = Join-Path $bundleRoot 'BHG-GitHub-CI-Test.cer'
$packagePath = Join-Path $bundleRoot 'BHG-1.0.0.0-test-signed.msix'
$servicePath = Join-Path (Join-Path $bundleRoot 'service') 'bhg.exe'
$serviceInstaller = Join-Path $bundleRoot 'enable-bhg-protected-service.ps1'
$hashListPath = Join-Path $bundleRoot 'SHA256SUMS.txt'
$certificateImportedByThisRun = $false
$serviceInstallRootCreated = $false
$packageInstalledByThisRun = $false
$packageInstallAttempted = $false
$installationStage = 'bundle validation'
$installReceiptPath = ''
$runningInstallerDigest = (Get-FileHash -LiteralPath $PSCommandPath -Algorithm SHA256).Hash.ToLowerInvariant()
if ($runningInstallerDigest -ne $ExpectedInstallerSHA256.ToLowerInvariant()) {
    throw 'The running owner installer does not match the independent GitHub Actions summary hash.'
}

function Write-BHGOwnerCeremonyReceipt {
    param(
        [Parameter(Mandatory = $true)]
        [ValidateSet('owner-install-receipt', 'owner-install-recovery')]
        [string]$Kind,
        [Parameter(Mandatory = $true)]
        [System.Collections.IDictionary]$Record,
        [Parameter(Mandatory = $true)]
        [ValidatePattern('^[0-9a-f]{40}$')]
        [string]$Commit,
        [Parameter(Mandatory = $true)]
        [string]$OwnerSID,
        [Parameter(Mandatory = $true)]
        [string]$ProgramFilesRoot
    )

    $administrators = [Security.Principal.SecurityIdentifier]::new('S-1-5-32-544')
    $system = [Security.Principal.SecurityIdentifier]::new('S-1-5-18')
    $owner = [Security.Principal.SecurityIdentifier]::new($OwnerSID)
    $directory = Join-Path $ProgramFilesRoot 'BHG-Owner-Ceremony-Receipts'
    if (-not (Test-Path -LiteralPath $directory)) {
        $directoryACL = [System.Security.AccessControl.DirectorySecurity]::new()
        $directoryACL.SetAccessRuleProtection($true, $false)
        $directoryACL.SetOwner($administrators)
        $inheritance = [System.Security.AccessControl.InheritanceFlags]::ContainerInherit -bor [System.Security.AccessControl.InheritanceFlags]::ObjectInherit
        $directoryACL.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($administrators, [System.Security.AccessControl.FileSystemRights]::FullControl, $inheritance, [System.Security.AccessControl.PropagationFlags]::None, [System.Security.AccessControl.AccessControlType]::Allow))
        $directoryACL.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($system, [System.Security.AccessControl.FileSystemRights]::FullControl, $inheritance, [System.Security.AccessControl.PropagationFlags]::None, [System.Security.AccessControl.AccessControlType]::Allow))
        [System.IO.Directory]::CreateDirectory($directory, $directoryACL) | Out-Null
    }
    $directoryItem = Get-Item -LiteralPath $directory -Force
    if (-not $directoryItem.PSIsContainer -or
        ($directoryItem.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) {
        throw 'The owner-ceremony receipt directory is not a normal directory.'
    }
    $directoryACL = Get-Acl -LiteralPath $directory
    $directoryRules = @($directoryACL.GetAccessRules($true, $true, [Security.Principal.SecurityIdentifier]))
    if (-not $directoryACL.AreAccessRulesProtected -or
        $directoryACL.GetOwner([Security.Principal.SecurityIdentifier]).Value -ne $administrators.Value -or
        $directoryRules.Count -ne 2 -or
        @($directoryRules | Where-Object { $_.IdentityReference.Value -eq $administrators.Value -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl }).Count -ne 1 -or
        @($directoryRules | Where-Object { $_.IdentityReference.Value -eq $system.Value -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl }).Count -ne 1) {
        throw 'The owner-ceremony receipt directory ACL is not restricted to Administrators and SYSTEM.'
    }

    $receiptPath = Join-Path $directory ($Kind + '-' + $Commit + '-' + [Guid]::NewGuid().ToString('N') + '.json')
    $json = ($Record | ConvertTo-Json -Depth 5) + "`n"
    $bytes = [System.Text.UTF8Encoding]::new($false).GetBytes($json)
    $stream = [System.IO.File]::Open($receiptPath, [System.IO.FileMode]::CreateNew, [System.IO.FileAccess]::Write, [System.IO.FileShare]::None)
    try {
        $stream.Write($bytes, 0, $bytes.Length)
        $stream.Flush()
    }
    finally {
        $stream.Dispose()
    }

    $fileACL = [System.Security.AccessControl.FileSecurity]::new()
    $fileACL.SetAccessRuleProtection($true, $false)
    $fileACL.SetOwner($administrators)
    $fileACL.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($administrators, [System.Security.AccessControl.FileSystemRights]::FullControl, [System.Security.AccessControl.AccessControlType]::Allow))
    $fileACL.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($system, [System.Security.AccessControl.FileSystemRights]::FullControl, [System.Security.AccessControl.AccessControlType]::Allow))
    $fileACL.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($owner, [System.Security.AccessControl.FileSystemRights]::Read, [System.Security.AccessControl.AccessControlType]::Allow))
    Set-Acl -LiteralPath $receiptPath -AclObject $fileACL
    $fileReadback = Get-Acl -LiteralPath $receiptPath
    $fileRules = @($fileReadback.GetAccessRules($true, $true, [Security.Principal.SecurityIdentifier]))
    $ownerReadOnlyRights = [int][System.Security.AccessControl.FileSystemRights]::Read -bor [int][System.Security.AccessControl.FileSystemRights]::Synchronize
    if (-not $fileReadback.AreAccessRulesProtected -or
        $fileReadback.GetOwner([Security.Principal.SecurityIdentifier]).Value -ne $administrators.Value -or
        $fileRules.Count -ne 3 -or
        @($fileRules | Where-Object { $_.IdentityReference.Value -eq $administrators.Value -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl -and -not $_.IsInherited }).Count -ne 1 -or
        @($fileRules | Where-Object { $_.IdentityReference.Value -eq $system.Value -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl -and -not $_.IsInherited }).Count -ne 1 -or
        @($fileRules | Where-Object { $_.IdentityReference.Value -eq $owner.Value -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq $ownerReadOnlyRights -and -not $_.IsInherited }).Count -ne 1) {
        throw 'The owner-ceremony receipt ACL readback did not grant the owner read-only access.'
    }
    return $receiptPath
}

try {
$environmentProgramFiles = [System.IO.Path]::GetFullPath(${env:ProgramFiles})
if (-not [System.Environment]::Is64BitProcess -or
    [string]::IsNullOrWhiteSpace($programFilesRoot) -or
    [System.IO.Path]::GetFullPath($programFilesRoot) -ne $environmentProgramFiles) {
    throw 'Use native 64-bit Windows PowerShell for the x64 BHG owner installation.'
}
$sourceRootItem = Get-Item -LiteralPath $sourceBundleRoot -Force
if (-not $sourceRootItem.PSIsContainer -or
    ($sourceRootItem.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) {
    throw 'The extracted owner-ceremony directory must be a normal directory, not a reparse point.'
}
$sourceRelativeFiles = @(
    'bundle-manifest.json',
    'BHG-GitHub-CI-Test.cer',
    'BHG-1.0.0.0-test-signed.msix',
    'service/bhg.exe',
    'install-bhg-owner-ceremony.ps1',
    'enable-bhg-protected-service.ps1',
    'SHA256SUMS.txt',
    'OWNER-WALKTHROUGH.md'
)
foreach ($relativeFile in $sourceRelativeFiles) {
    $sourcePath = Join-Path $sourceBundleRoot $relativeFile
    if (-not (Test-Path -LiteralPath $sourcePath -PathType Leaf)) {
        throw "The owner-ceremony bundle is incomplete: $relativeFile is missing."
    }
    $sourceItem = Get-Item -LiteralPath $sourcePath -Force
    if (($sourceItem.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) {
        throw "The owner-ceremony bundle contains a reparse-point file: $relativeFile."
    }
}
$sourceServiceDirectory = Get-Item -LiteralPath (Join-Path $sourceBundleRoot 'service') -Force
if (-not $sourceServiceDirectory.PSIsContainer -or
    ($sourceServiceDirectory.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) {
    throw 'The owner-ceremony service directory must be a normal directory, not a reparse point.'
}
$programFilesItem = Get-Item -LiteralPath $programFilesRoot -Force
if (-not $programFilesItem.PSIsContainer -or
    ($programFilesItem.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) {
    throw 'Program Files must be a normal directory before staging the verified owner bundle.'
}
$programFilesACL = Get-Acl -LiteralPath $programFilesRoot
$currentIdentity = [Security.Principal.WindowsIdentity]::GetCurrent()
$administratorsSID = [Security.Principal.SecurityIdentifier]::new('S-1-5-32-544')
$nonAdminSIDs = @($currentIdentity.User.Value) + @($currentIdentity.Groups | ForEach-Object { $_.Value } | Where-Object { $_ -ne $administratorsSID.Value }) + @(
    [Security.Principal.SecurityIdentifier]::new('S-1-1-0').Value,
    [Security.Principal.SecurityIdentifier]::new('S-1-5-11').Value,
    [Security.Principal.SecurityIdentifier]::new('S-1-5-32-545').Value,
    [Security.Principal.SecurityIdentifier]::new('S-1-5-4').Value
)
$writeRights = [int]([System.Security.AccessControl.FileSystemRights]::Write -bor
    [System.Security.AccessControl.FileSystemRights]::Modify -bor
    [System.Security.AccessControl.FileSystemRights]::FullControl -bor
    [System.Security.AccessControl.FileSystemRights]::CreateFiles -bor
    [System.Security.AccessControl.FileSystemRights]::CreateDirectories -bor
    [System.Security.AccessControl.FileSystemRights]::Delete -bor
    [System.Security.AccessControl.FileSystemRights]::DeleteSubdirectoriesAndFiles -bor
    [System.Security.AccessControl.FileSystemRights]::ChangePermissions -bor
    [System.Security.AccessControl.FileSystemRights]::TakeOwnership) -bor 0x10000000 -bor 0x40000000
$writableBroadPrincipals = @($programFilesACL.GetAccessRules($true, $true, [Security.Principal.SecurityIdentifier]) | Where-Object {
    $_.IdentityReference.Value -in $nonAdminSIDs -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and
    ([int]$_.FileSystemRights -band $writeRights) -ne 0
})
if ($writableBroadPrincipals.Count -gt 0) {
    throw 'Program Files grants a standard-user principal write access; refusing protected staging and receipt creation.'
}
$administratorsSID = [Security.Principal.SecurityIdentifier]::new('S-1-5-32-544')
$systemSID = [Security.Principal.SecurityIdentifier]::new('S-1-5-18')
$stageACL = [System.Security.AccessControl.DirectorySecurity]::new()
$stageACL.SetAccessRuleProtection($true, $false)
$stageACL.SetOwner($administratorsSID)
$stageInheritance = [System.Security.AccessControl.InheritanceFlags]::ContainerInherit -bor [System.Security.AccessControl.InheritanceFlags]::ObjectInherit
$stageACL.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($administratorsSID, [System.Security.AccessControl.FileSystemRights]::FullControl, $stageInheritance, [System.Security.AccessControl.PropagationFlags]::None, [System.Security.AccessControl.AccessControlType]::Allow))
$stageACL.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($systemSID, [System.Security.AccessControl.FileSystemRights]::FullControl, $stageInheritance, [System.Security.AccessControl.PropagationFlags]::None, [System.Security.AccessControl.AccessControlType]::Allow))
[System.IO.Directory]::CreateDirectory($stageRoot, $stageACL) | Out-Null
$stageCreated = $true
$stageReadback = Get-Acl -LiteralPath $stageRoot
$stageRules = @($stageReadback.GetAccessRules($true, $true, [Security.Principal.SecurityIdentifier]))
if (-not $stageReadback.AreAccessRulesProtected -or
    $stageReadback.GetOwner([Security.Principal.SecurityIdentifier]).Value -ne $administratorsSID.Value -or
    $stageRules.Count -ne 2 -or
    @($stageRules | Where-Object { $_.IdentityReference.Value -eq $administratorsSID.Value -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl }).Count -ne 1 -or
    @($stageRules | Where-Object { $_.IdentityReference.Value -eq $systemSID.Value -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl }).Count -ne 1) {
    throw 'Windows did not apply the expected protected staging ACL.'
}
foreach ($relativeFile in $sourceRelativeFiles) {
    $stagedPath = Join-Path $stageRoot $relativeFile
    $stagedParent = [System.IO.Path]::GetDirectoryName($stagedPath)
    if (-not (Test-Path -LiteralPath $stagedParent -PathType Container)) {
        $directoryACL = [System.Security.AccessControl.DirectorySecurity]::new()
        $directoryACL.SetAccessRuleProtection($true, $false)
        $directoryACL.SetOwner($administratorsSID)
        $directoryACL.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($administratorsSID, [System.Security.AccessControl.FileSystemRights]::FullControl, $stageInheritance, [System.Security.AccessControl.PropagationFlags]::None, [System.Security.AccessControl.AccessControlType]::Allow))
        $directoryACL.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($systemSID, [System.Security.AccessControl.FileSystemRights]::FullControl, $stageInheritance, [System.Security.AccessControl.PropagationFlags]::None, [System.Security.AccessControl.AccessControlType]::Allow))
        [System.IO.Directory]::CreateDirectory($stagedParent, $directoryACL) | Out-Null
        $stagedParentACL = Get-Acl -LiteralPath $stagedParent
        $stagedParentRules = @($stagedParentACL.GetAccessRules($true, $true, [Security.Principal.SecurityIdentifier]))
        if (-not $stagedParentACL.AreAccessRulesProtected -or
            $stagedParentACL.GetOwner([Security.Principal.SecurityIdentifier]).Value -ne $administratorsSID.Value -or
            $stagedParentRules.Count -ne 2 -or
            @($stagedParentRules | Where-Object { $_.IdentityReference.Value -eq $administratorsSID.Value -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl }).Count -ne 1 -or
            @($stagedParentRules | Where-Object { $_.IdentityReference.Value -eq $systemSID.Value -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl }).Count -ne 1) {
            throw 'Windows did not apply the expected protected service-directory ACL.'
        }
    }
    $sourcePath = Join-Path $sourceBundleRoot $relativeFile
    $fileACL = [System.Security.AccessControl.FileSecurity]::new()
    $fileACL.SetAccessRuleProtection($true, $false)
    $fileACL.SetOwner($administratorsSID)
    $fileACL.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($administratorsSID, [System.Security.AccessControl.FileSystemRights]::FullControl, [System.Security.AccessControl.AccessControlType]::Allow))
    $fileACL.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($systemSID, [System.Security.AccessControl.FileSystemRights]::FullControl, [System.Security.AccessControl.AccessControlType]::Allow))
    $sourceStream = [System.IO.FileStream]::new($sourcePath, [System.IO.FileMode]::Open, [System.IO.FileAccess]::Read, [System.IO.FileShare]::Read, 81920, [System.IO.FileOptions]::SequentialScan)
    $destinationStream = $null
    try {
        $destinationStream = [System.IO.FileStream]::new($stagedPath, [System.IO.FileMode]::CreateNew, [System.Security.AccessControl.FileSystemRights]::FullControl, [System.IO.FileShare]::None, 81920, [System.IO.FileOptions]::SequentialScan, $fileACL)
        $sourceStream.CopyTo($destinationStream)
        $destinationStream.Flush($true)
    }
    finally {
        if ($null -ne $destinationStream) { $destinationStream.Dispose() }
        $sourceStream.Dispose()
    }
    $stagedItem = Get-Item -LiteralPath $stagedPath -Force
    if (($stagedItem.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) {
        throw "Protected staging produced a reparse-point file: $relativeFile."
    }
    $stagedFileACL = Get-Acl -LiteralPath $stagedPath
    $stagedFileRules = @($stagedFileACL.GetAccessRules($true, $true, [Security.Principal.SecurityIdentifier]))
    if (-not $stagedFileACL.AreAccessRulesProtected -or
        $stagedFileACL.GetOwner([Security.Principal.SecurityIdentifier]).Value -ne $administratorsSID.Value -or
        $stagedFileRules.Count -ne 2 -or
        @($stagedFileRules | Where-Object { $_.IdentityReference.Value -eq $administratorsSID.Value -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl }).Count -ne 1 -or
        @($stagedFileRules | Where-Object { $_.IdentityReference.Value -eq $systemSID.Value -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl }).Count -ne 1) {
        throw "Windows did not apply the expected protected file ACL: $relativeFile"
    }
}
$manifestDigest = (Get-FileHash -LiteralPath (Join-Path $stageRoot 'bundle-manifest.json') -Algorithm SHA256).Hash
if ($manifestDigest -ne $ExpectedManifestSHA256) {
    throw 'The staged manifest does not match the independently supplied GitHub Actions verification digest.'
}
$stagedInstallerDigest = (Get-FileHash -LiteralPath (Join-Path $stageRoot 'install-bhg-owner-ceremony.ps1') -Algorithm SHA256).Hash.ToLowerInvariant()
if ($runningInstallerDigest -ne $stagedInstallerDigest -or $stagedInstallerDigest -ne $ExpectedInstallerSHA256.ToLowerInvariant()) {
    throw 'The installer changed while its protected bundle was being staged.'
}

$bundleRoot = $stageRoot
$manifestPath = Join-Path $bundleRoot 'bundle-manifest.json'
$certificatePath = Join-Path $bundleRoot 'BHG-GitHub-CI-Test.cer'
$packagePath = Join-Path $bundleRoot 'BHG-1.0.0.0-test-signed.msix'
$servicePath = Join-Path (Join-Path $bundleRoot 'service') 'bhg.exe'
$serviceInstaller = Join-Path $bundleRoot 'enable-bhg-protected-service.ps1'
$hashListPath = Join-Path $bundleRoot 'SHA256SUMS.txt'

if (-not (Test-Path -LiteralPath $manifestPath -PathType Leaf) -or
    -not (Test-Path -LiteralPath $certificatePath -PathType Leaf) -or
    -not (Test-Path -LiteralPath $packagePath -PathType Leaf) -or
    -not (Test-Path -LiteralPath $servicePath -PathType Leaf) -or
    -not (Test-Path -LiteralPath $serviceInstaller -PathType Leaf) -or
    -not (Test-Path -LiteralPath $hashListPath -PathType Leaf)) {
    throw 'The owner-ceremony bundle is incomplete. Extract the entire private artifact before running this installer.'
}

$bundle = Get-Content -LiteralPath $manifestPath -Raw -Encoding utf8 | ConvertFrom-Json
if ($bundle.schema_version -ne 1 -or $bundle.package_name -ne $packageName -or
    $bundle.package_version -ne '1.0.0.0' -or $bundle.test_artifact -ne $true -or
    $bundle.build_configuration -ne 'Release' -or $bundle.product_acceptance_build -ne $false -or
    $bundle.windows_package_deployment_check -notlike 'passed;*' -or [string]::IsNullOrWhiteSpace($bundle.package_family) -or
    $bundle.provider_writes_enabled -ne $false -or $bundle.invoice_sending_enabled -ne $false -or
    $bundle.payment_recording_enabled -ne $false) {
    throw 'Bundle metadata does not describe the expected private, non-acceptance, provider-disabled BHG test package.'
}
if ($bundle.commit -notmatch '^[0-9a-f]{40}$' -or $bundle.publisher -ne 'CN=BHG GitHub CI Test') {
    throw 'Bundle commit or test-publisher identity is malformed.'
}

$expectedFiles = [ordered]@{
    package = $packagePath
    service_executable = $servicePath
    public_certificate = $certificatePath
    owner_installer = Join-Path $bundleRoot 'install-bhg-owner-ceremony.ps1'
    service_installer = $serviceInstaller
}
foreach ($entry in $expectedFiles.GetEnumerator()) {
    $expectedDigest = [string]$bundle.files.PSObject.Properties[$entry.Key].Value
    $actualDigest = (Get-FileHash -LiteralPath $entry.Value -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($expectedDigest -notmatch '^[0-9a-f]{64}$' -or $actualDigest -ne $expectedDigest) {
        throw "Bundle file hash mismatch for $($entry.Key). Do not install this artifact."
    }
}
$hashLines = Get-Content -LiteralPath $hashListPath -Encoding utf8
foreach ($line in $hashLines) {
    if ($line -notmatch '^([0-9a-f]{64})  (.+)$') { throw 'SHA256SUMS.txt has a malformed row.' }
    $relativePath = $Matches[2]
    if ($relativePath.Contains('..') -or [System.IO.Path]::IsPathRooted($relativePath)) { throw 'SHA256SUMS.txt contains an unsafe file path.' }
    $filePath = [System.IO.Path]::GetFullPath((Join-Path $bundleRoot $relativePath))
    if (-not $filePath.StartsWith($bundleRoot.TrimEnd('\') + '\', [System.StringComparison]::OrdinalIgnoreCase) -or
        -not (Test-Path -LiteralPath $filePath -PathType Leaf)) {
        throw "SHA256SUMS.txt refers to a missing or out-of-bundle file: $relativePath"
    }
    $actualDigest = (Get-FileHash -LiteralPath $filePath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($actualDigest -ne $Matches[1]) { throw "SHA256SUMS.txt hash mismatch for $relativePath." }
}
$privateKeyFiles = @(Get-ChildItem -LiteralPath $bundleRoot -Recurse -File | Where-Object { $_.Extension -match '^\.(pfx|p12|pem|key)$' })
if ($privateKeyFiles.Count -ne 0) { throw 'The artifact contains a private-key file; refusing installation.' }

$certificate = [System.Security.Cryptography.X509Certificates.X509Certificate2]::new($certificatePath)
if ($certificate.HasPrivateKey -or $certificate.Subject -ne $bundle.publisher -or
    $certificate.Thumbprint -ne $bundle.publisher_thumbprint -or $certificate.NotAfter.ToUniversalTime() -le [DateTime]::UtcNow) {
    throw 'The public certificate is expired or does not match the bundle publisher/manifest.'
}
$ownerInstallerPath = Join-Path $bundleRoot 'install-bhg-owner-ceremony.ps1'
foreach ($scriptPath in @($PSCommandPath, $ownerInstallerPath, $serviceInstaller)) {
    $scriptSignature = Get-AuthenticodeSignature -LiteralPath $scriptPath
    if ($scriptSignature.Status -ne [System.Management.Automation.SignatureStatus]::Valid -or
        $scriptSignature.SignerCertificate.Thumbprint -ne $certificate.Thumbprint) {
        throw "Owner-ceremony PowerShell helper signature is invalid or has the wrong publisher: $scriptPath"
    }
}
$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$principal = [Security.Principal.WindowsPrincipal]::new($identity)
if ([string]::IsNullOrWhiteSpace($identity.User.Value) -or $identity.User.IsWellKnown([Security.Principal.WellKnownSidType]::LocalSystemSid) -or
    $identity.User.IsWellKnown([Security.Principal.WellKnownSidType]::LocalServiceSid) -or
    -not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    throw 'Run this installer elevated from the same signed-in interactive Windows account that will own BHG. Do not supply another administrator account.'
}
$existingPackages = @(Get-AppxPackage -Name $packageName -ErrorAction SilentlyContinue)
if ($existingPackages.Count -gt 0) {
    throw 'A BHG package is already installed for this account. This test installer will not replace or migrate it; preserve the existing package and data.'
}
$existingService = Get-CimInstance -ClassName Win32_Service -Filter "Name='$serviceName'" -ErrorAction SilentlyContinue
if ($null -ne $existingService) {
    throw 'BHGProtectedState already exists. This test installer will not replace a service or its data.'
}
$localServiceProfile = Get-CimInstance -ClassName Win32_UserProfile -Filter "SID='S-1-5-19'" | Select-Object -First 1
if ($null -eq $localServiceProfile -or [string]::IsNullOrWhiteSpace($localServiceProfile.LocalPath)) {
    throw 'The LocalService profile is unavailable; refusing to install against an unknown protected-state location.'
}
$serviceDataRoot = Join-Path $localServiceProfile.LocalPath 'AppData\Roaming\BrainHousingGroup\BHGProtectedService'
$serviceRuntimeMarkerRoot = Join-Path ([System.IO.Path]::GetDirectoryName($serviceDataRoot)) 'BHGProtectedServiceRuntime'
foreach ($protectedRoot in @($serviceDataRoot, $serviceRuntimeMarkerRoot)) {
    if (Test-Path -LiteralPath $protectedRoot) {
        throw "Protected BHG state already exists at '$protectedRoot'. This test installer will preserve it and will not reuse or delete it."
    }
}

$trustedCertificatePath = "Cert:\LocalMachine\TrustedPeople\$($certificate.Thumbprint)"
$serviceInstallRoot = Join-Path ${env:ProgramFiles} ('BHG-Owner-Ceremony-' + $bundle.commit.Substring(0, 10))
if (Test-Path -LiteralPath $serviceInstallRoot) {
    throw "The isolated service installation directory already exists; preserving it: $serviceInstallRoot"
}

try {
    $installationStage = 'test certificate trust'
    if (-not (Test-Path -LiteralPath $trustedCertificatePath)) {
        $certificateImportedByThisRun = $true
        Import-Certificate -FilePath $certificatePath -CertStoreLocation 'Cert:\LocalMachine\TrustedPeople' | Out-Null
    }
    $serviceSignature = Get-AuthenticodeSignature -LiteralPath $servicePath
    if ($serviceSignature.Status -ne [System.Management.Automation.SignatureStatus]::Valid -or
        $serviceSignature.SignerCertificate.Thumbprint -ne $certificate.Thumbprint) {
        throw 'The LocalService executable signature does not match the externally pinned bundle certificate.'
    }
    $installationStage = 'service executable staging'
    New-Item -ItemType Directory -Path $serviceInstallRoot | Out-Null
    $serviceInstallRootCreated = $true
    $installedServiceExecutable = Join-Path $serviceInstallRoot 'bhg.exe'
    Copy-Item -LiteralPath $servicePath -Destination $installedServiceExecutable

    # Add-AppxPackage enforces MSIX block-map/signature trust and publisher identity.
    # The post-install identity check below binds that Windows result to this bundle.
    $installationStage = 'MSIX package deployment'
    $packageInstallAttempted = $true
    Add-AppxPackage -Path $packagePath -ErrorAction Stop
    $packageInstalledByThisRun = $true
    $installationStage = 'installed package identity verification'
    $package = Get-AppxPackage -Name $packageName | Where-Object {
        $_.Publisher -eq $bundle.publisher -and $_.Publisher -eq $certificate.Subject -and
        $_.Version.ToString() -eq $bundle.package_version
    } | Select-Object -First 1
    if ($null -eq $package) { throw 'Windows did not install the package matching the exact test publisher and version.' }

    $installationStage = 'restricted LocalService installation'
    & $serviceInstaller -PackageFamilyName $package.PackageFamilyName -ServiceExecutablePath $installedServiceExecutable -OwnerSID $identity.User.Value
    $installationStage = 'restricted LocalService startup'
    $service = Get-Service -Name $serviceName
    $service.WaitForStatus([System.ServiceProcess.ServiceControllerStatus]::Running, [TimeSpan]::FromSeconds(30))
    if ((Get-Service -Name $serviceName).Status -ne [System.ServiceProcess.ServiceControllerStatus]::Running) {
        throw 'BHGProtectedState was not running after installation.'
    }

    $installationStage = 'install receipt write'
    $installReceipt = [ordered]@{
        schema_version = 1
        commit = $bundle.commit
        package_sha256 = $bundle.files.package
        publisher = $package.Publisher
        publisher_thumbprint = $certificate.Thumbprint.ToUpperInvariant()
        package_family = $package.PackageFamilyName
        package_version = $package.Version.ToString()
        signature_kind = [string]$package.SignatureKind
        package_deployment = 'Add-AppxPackage succeeded; Windows accepted the MSIX signature and the installed identity matched the bundle.'
        service_name = $serviceName
        service_status = (Get-Service -Name $serviceName).Status.ToString()
        recorded_at_utc = [DateTime]::UtcNow.ToString('o')
    }
    $installReceiptPath = Write-BHGOwnerCeremonyReceipt -Kind 'owner-install-receipt' -Record $installReceipt -Commit $bundle.commit -OwnerSID $identity.User.Value -ProgramFilesRoot $programFilesRoot
}
catch {
    $installFailure = $_
    $registeredService = Get-CimInstance -ClassName Win32_Service -Filter "Name='$serviceName'" -ErrorAction SilentlyContinue
    $matchingPackages = @()
    if ($packageInstallAttempted) {
        $matchingPackages = @(Get-AppxPackage -Name $packageName -ErrorAction SilentlyContinue | Where-Object {
            $_.Publisher -eq $bundle.publisher -and $_.Version.ToString() -eq $bundle.package_version
        })
    }
    $ambiguousPackageRegistration = $null -eq $registeredService -and -not $packageInstalledByThisRun -and $matchingPackages.Count -gt 0
    if ($null -ne $registeredService -or $ambiguousPackageRegistration) {
        $serviceStatus = 'not registered'
        if ($null -ne $registeredService) { $serviceStatus = [string]$registeredService.State }
        if ([string]::IsNullOrWhiteSpace($serviceStatus)) { $serviceStatus = 'unknown' }
        $recoveryMessage = 'Partial installation was preserved because the service may own protected state. Do not rerun this installer or remove service data; review the service and report this receipt.'
        if ($ambiguousPackageRegistration) {
            $recoveryMessage = 'A matching package appeared after deployment failed, but this run cannot attribute that registration safely. It was preserved. Do not rerun this installer; review the package and report this receipt.'
        }
        $recovery = [ordered]@{
            schema_version = 1
            commit = $bundle.commit
            package_sha256 = $bundle.files.package
            failed_stage = $installationStage
            service_name = $serviceName
            service_status = $serviceStatus
            package_registered = ($matchingPackages.Count -gt 0)
            recovery = $recoveryMessage
        }
        try {
            $recoveryReceiptPath = Write-BHGOwnerCeremonyReceipt -Kind 'owner-install-recovery' -Record $recovery -Commit $bundle.commit -OwnerSID $identity.User.Value -ProgramFilesRoot $programFilesRoot
            Write-Warning "Partial-install recovery receipt: $recoveryReceiptPath"
        }
        catch {
            Write-Warning 'Could not write the partial-install recovery receipt.'
        }
        Write-Warning "Installation failed during '$installationStage' with a partial package/service registration. Existing registrations, certificate trust, and all protected state are preserved. Do not rerun the installer; inspect BHGProtectedState and report the exact error."
    }
    else {
        foreach ($installedPackage in @($matchingPackages | Where-Object { $packageInstalledByThisRun })) {
            try {
                Remove-AppxPackage -Package $installedPackage.PackageFullName -ErrorAction Stop
            }
            catch {
                Write-Warning "Could not remove the package installed by this attempt: $($installedPackage.PackageFullName)."
            }
        }
        $remainingService = Get-CimInstance -ClassName Win32_Service -Filter "Name='$serviceName'" -ErrorAction SilentlyContinue
        if ($serviceInstallRootCreated -and $null -eq $remainingService) {
            $resolvedProgramFiles = [System.IO.Path]::GetFullPath(${env:ProgramFiles}).TrimEnd('\') + '\'
            $resolvedServiceRoot = [System.IO.Path]::GetFullPath($serviceInstallRoot)
            if ($resolvedServiceRoot.StartsWith($resolvedProgramFiles, [System.StringComparison]::OrdinalIgnoreCase) -and
                (Split-Path -Leaf $resolvedServiceRoot).StartsWith('BHG-Owner-Ceremony-', [System.StringComparison]::OrdinalIgnoreCase) -and
                (Test-Path -LiteralPath $resolvedServiceRoot)) {
                Remove-Item -LiteralPath $resolvedServiceRoot -Recurse -Force
            }
        }
        $remainingPackages = @(Get-AppxPackage -Name $packageName -ErrorAction SilentlyContinue | Where-Object {
            $_.Publisher -eq $bundle.publisher -and $_.Version.ToString() -eq $bundle.package_version
        })
        if ($certificateImportedByThisRun -and $remainingPackages.Count -eq 0) {
            Remove-Item -LiteralPath $trustedCertificatePath -Force -ErrorAction SilentlyContinue
        }
        if ($remainingPackages.Count -gt 0) {
            Write-Warning 'A package registration remains after rollback; its certificate trust is preserved. Review the package before retrying.'
        }
        # The LocalService data and marker roots are intentionally preserved, even
        # when package setup fails. The service may have initialized them before
        # returning an error, and this helper cannot prove they are disposable.
    }
    throw $installFailure
}

$applicationUserModelID = $package.PackageFamilyName + '!BHG'
Write-Output 'BHG owner-ceremony package and LocalService are installed.'
Write-Output "Package family: $($package.PackageFamilyName)"
Write-Output "Build commit: $($bundle.commit)"
Write-Output "Package SHA-256: $($bundle.files.package)"
Write-Output "Publisher certificate thumbprint: $($certificate.Thumbprint)"
Write-Output "Owner install receipt: $installReceiptPath"
Write-Output "Launch BHG from Start, or run: Start-Process explorer.exe -ArgumentList 'shell:AppsFolder\$applicationUserModelID'"
Write-Output 'Complete the owner-verification steps in OWNER-WALKTHROUGH.md. The installer does not launch or control the BHG window.'
}
finally {
    if ($stageCreated) {
        $resolvedProgramFiles = [System.IO.Path]::GetFullPath($programFilesRoot).TrimEnd('\') + '\'
        $resolvedStageRoot = [System.IO.Path]::GetFullPath($stageRoot)
        if ($resolvedStageRoot.StartsWith($resolvedProgramFiles, [System.StringComparison]::OrdinalIgnoreCase) -and
            (Split-Path -Leaf $resolvedStageRoot).StartsWith('BHG-Owner-Ceremony-Install-', [System.StringComparison]::OrdinalIgnoreCase) -and
            (Test-Path -LiteralPath $resolvedStageRoot)) {
            Remove-Item -LiteralPath $resolvedStageRoot -Recurse -Force
        }
    }
}
