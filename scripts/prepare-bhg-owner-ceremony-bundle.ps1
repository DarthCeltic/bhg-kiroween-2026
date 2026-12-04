[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$PackagePath,

    [Parameter(Mandatory = $true)]
    [string]$BundleDirectory,

    [Parameter(Mandatory = $true)]
    [ValidatePattern('^CN=[^<>"\r\n]+$')]
    [string]$Publisher,

    [Parameter(Mandatory = $true)]
    [ValidatePattern('^\d+\.\d+\.\d+\.\d+$')]
    [string]$PackageVersion,

    [Parameter(Mandatory = $true)]
    [ValidatePattern('^[0-9a-fA-F]{40}$')]
    [string]$Revision,

    [ValidatePattern('^10\.0\.\d+\.\d+$')]
    [string]$WindowsSdkVersion = '10.0.26100.0'
)

$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true') {
    throw 'This bundle step temporarily trusts and deploys a test-signed MSIX; run it only on the disposable GitHub Actions Windows runner.'
}
$resolvedPackage = (Resolve-Path -LiteralPath $PackagePath).Path
$resolvedBundle = [System.IO.Path]::GetFullPath($BundleDirectory)
$tempRoot = [System.IO.Path]::GetFullPath($env:RUNNER_TEMP).TrimEnd('\') + '\'
$scratchRoot = Join-Path $env:RUNNER_TEMP ('bhg-owner-ceremony-build-' + [Guid]::NewGuid().ToString('N'))
$unpackedRoot = Join-Path $scratchRoot 'unpacked'
$certificate = $null
$runnerTrustedCertificateImported = $false
$packageInstalledByThisRun = $false
$verifiedPackageFamily = ''
$verifiedSignatureKind = ''

if (-not $resolvedBundle.StartsWith($tempRoot, [System.StringComparison]::OrdinalIgnoreCase)) {
    throw 'The owner-ceremony bundle must be created under the isolated runner temporary directory.'
}
if (Test-Path -LiteralPath $resolvedBundle) {
    throw "Bundle directory already exists; refusing to overwrite it: $resolvedBundle"
}
if ([System.IO.Path]::GetFileName($resolvedPackage) -ne "BHG-$PackageVersion-unsigned.msix") {
    throw 'The input must be the unsigned Release MSIX built by the standard package step.'
}
$inputSignature = Get-AuthenticodeSignature -LiteralPath $resolvedPackage
if ($inputSignature.Status -ne [System.Management.Automation.SignatureStatus]::NotSigned) {
    throw 'The bundle input must be unsigned so this step can bind it to a fresh ephemeral test certificate.'
}

$versionParts = $PackageVersion.Split('.') | ForEach-Object { [int]$_ }
if ($versionParts.Count -ne 4 -or ($versionParts | Where-Object { $_ -gt 65535 }).Count -gt 0) {
    throw 'PackageVersion must contain four numeric parts from 0 through 65535.'
}
$makeAppxPath = Join-Path ${env:ProgramFiles(x86)} "Windows Kits\10\bin\$WindowsSdkVersion\x64\MakeAppx.exe"
$signToolPath = Join-Path ${env:ProgramFiles(x86)} "Windows Kits\10\bin\$WindowsSdkVersion\x64\SignTool.exe"
foreach ($toolPath in @($makeAppxPath, $signToolPath)) {
    if (-not (Test-Path -LiteralPath $toolPath -PathType Leaf)) {
        throw "Pinned Windows SDK tool is unavailable: $toolPath"
    }
}

New-Item -ItemType Directory -Path $scratchRoot | Out-Null
try {
    & $makeAppxPath unpack /p $resolvedPackage /d $unpackedRoot /o 2>&1 | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "MakeAppx could not inspect the unsigned Release package (exit $LASTEXITCODE)." }
    $manifestPath = Join-Path $unpackedRoot 'AppxManifest.xml'
    $manifest = [xml](Get-Content -LiteralPath $manifestPath -Raw -Encoding utf8)
    $identity = $manifest.SelectSingleNode('/*[local-name()="Package"]/*[local-name()="Identity"]')
    if ($null -eq $identity -or $identity.GetAttribute('Name') -ne 'DarthCeltic.BHG' -or $identity.GetAttribute('Publisher') -ne $Publisher -or $identity.GetAttribute('Version') -ne $PackageVersion) {
        throw 'Unsigned Release package identity does not match the declared BHG name, publisher, and version.'
    }
    $brokerFromPackage = Join-Path $unpackedRoot 'bhg.exe'
    if (-not (Test-Path -LiteralPath $brokerFromPackage -PathType Leaf)) {
        throw 'Unsigned Release package does not contain the broker/service executable.'
    }

    New-Item -ItemType Directory -Path $resolvedBundle | Out-Null
    New-Item -ItemType Directory -Path (Join-Path $resolvedBundle 'service') | Out-Null
    $signedPackage = Join-Path $resolvedBundle "BHG-$PackageVersion-test-signed.msix"
    $signedService = Join-Path (Join-Path $resolvedBundle 'service') 'bhg.exe'
    $certificatePath = Join-Path $resolvedBundle 'BHG-GitHub-CI-Test.cer'
    Copy-Item -LiteralPath $resolvedPackage -Destination $signedPackage
    Copy-Item -LiteralPath $brokerFromPackage -Destination $signedService

    $certificate = New-SelfSignedCertificate -Type CodeSigningCert -Subject $Publisher `
        -CertStoreLocation 'Cert:\CurrentUser\My' -KeyAlgorithm RSA -KeyLength 3072 `
        -HashAlgorithm SHA256 -KeyExportPolicy NonExportable -NotAfter (Get-Date).AddDays(30)
    Export-Certificate -Cert $certificate -FilePath $certificatePath | Out-Null
    $runnerTrustedCertificatePath = "Cert:\LocalMachine\TrustedPeople\$($certificate.Thumbprint)"
    if (-not (Test-Path -LiteralPath $runnerTrustedCertificatePath)) {
        $runnerTrustedCertificateImported = $true
        Import-Certificate -FilePath $certificatePath -CertStoreLocation 'Cert:\LocalMachine\TrustedPeople' | Out-Null
    }

    & $signToolPath sign /fd SHA256 /s My /sha1 $certificate.Thumbprint /v $signedPackage
    if ($LASTEXITCODE -ne 0) { throw "SignTool failed to sign the owner-ceremony MSIX (exit $LASTEXITCODE)." }
    & $signToolPath verify /pa /v $signedPackage
    if ($LASTEXITCODE -ne 0) { throw "SignTool did not verify the owner-ceremony MSIX (exit $LASTEXITCODE)." }
    & $signToolPath sign /fd SHA256 /s My /sha1 $certificate.Thumbprint /v $signedService
    if ($LASTEXITCODE -ne 0) { throw "SignTool failed to sign the LocalService executable (exit $LASTEXITCODE)." }
    & $signToolPath verify /pa /v $signedService
    if ($LASTEXITCODE -ne 0) { throw "SignTool did not verify the LocalService executable (exit $LASTEXITCODE)." }

    $serviceSignature = Get-AuthenticodeSignature -LiteralPath $signedService
    if ($serviceSignature.Status -ne [System.Management.Automation.SignatureStatus]::Valid -or
        $serviceSignature.SignerCertificate.Thumbprint -ne $certificate.Thumbprint) {
        throw 'Signed service executable does not verify against the exact ephemeral package publisher certificate.'
    }
    $existingPackages = @(Get-AppxPackage -Name 'DarthCeltic.BHG' -ErrorAction SilentlyContinue)
    if ($existingPackages.Count -ne 0) {
        throw 'Disposable owner-bundle verification found an existing BHG package; refusing to replace or remove it.'
    }
    # Windows package deployment checks the complete MSIX signature/block map and
    # publisher identity. This disposable-runner install verifies the exact
    # Release MSIX in addition to SignTool; only this newly installed package
    # is removed, before the separate acceptance job installs its test build.
    Add-AppxPackage -Path $signedPackage -ErrorAction Stop
    $packageInstalledByThisRun = $true
    $installedPackage = Get-AppxPackage -Name 'DarthCeltic.BHG' | Where-Object {
        $_.Publisher -eq $Publisher -and $_.Version.ToString() -eq $PackageVersion
    } | Select-Object -First 1
    if ($null -eq $installedPackage) {
        throw 'Windows installed the owner-bundle package but did not return its exact publisher/version identity.'
    }
    $verifiedPackageFamily = $installedPackage.PackageFamilyName
    $verifiedSignatureKind = [string]$installedPackage.SignatureKind
    Remove-AppxPackage -Package $installedPackage.PackageFullName -ErrorAction Stop
    $packageInstalledByThisRun = $false
    $remainingPackages = @(Get-AppxPackage -Name 'DarthCeltic.BHG' -ErrorAction SilentlyContinue | Where-Object {
        $_.PackageFullName -eq $installedPackage.PackageFullName
    })
    if ($remainingPackages.Count -ne 0) {
        throw 'The temporary owner-bundle package remained registered after removal.'
    }
    $publicCertificate = [System.Security.Cryptography.X509Certificates.X509Certificate2]::new($certificatePath)
    if ($publicCertificate.HasPrivateKey -or $publicCertificate.Thumbprint -ne $certificate.Thumbprint) {
        throw 'Exported public certificate unexpectedly contains a private key or has a different identity.'
    }

    $serviceInstaller = Join-Path $PSScriptRoot 'enable-bhg-protected-service.ps1'
    $ownerInstaller = Join-Path $PSScriptRoot 'install-bhg-owner-ceremony.ps1'
    if (-not (Test-Path -LiteralPath $serviceInstaller -PathType Leaf) -or -not (Test-Path -LiteralPath $ownerInstaller -PathType Leaf)) {
        throw 'Required reviewed service/owner installer scripts are missing.'
    }
    Copy-Item -LiteralPath $serviceInstaller -Destination $resolvedBundle
    Copy-Item -LiteralPath $ownerInstaller -Destination $resolvedBundle

    $bundledServiceInstaller = Join-Path $resolvedBundle 'enable-bhg-protected-service.ps1'
    $bundledOwnerInstaller = Join-Path $resolvedBundle 'install-bhg-owner-ceremony.ps1'
    foreach ($scriptPath in @($bundledServiceInstaller, $bundledOwnerInstaller)) {
        $scriptSignature = Set-AuthenticodeSignature -LiteralPath $scriptPath -Certificate $certificate -HashAlgorithm SHA256
        if ($scriptSignature.Status -ne [System.Management.Automation.SignatureStatus]::Valid -or
            $scriptSignature.SignerCertificate.Thumbprint -ne $certificate.Thumbprint) {
            throw "PowerShell helper signature does not verify against the exact bundle certificate: $scriptPath"
        }
        $signatureReadback = Get-AuthenticodeSignature -LiteralPath $scriptPath
        if ($signatureReadback.Status -ne [System.Management.Automation.SignatureStatus]::Valid -or
            $signatureReadback.SignerCertificate.Thumbprint -ne $certificate.Thumbprint) {
            throw "PowerShell helper signature readback does not verify against the exact bundle certificate: $scriptPath"
        }
    }

    $fileDigests = [ordered]@{
        package = (Get-FileHash -LiteralPath $signedPackage -Algorithm SHA256).Hash.ToLowerInvariant()
        service_executable = (Get-FileHash -LiteralPath $signedService -Algorithm SHA256).Hash.ToLowerInvariant()
        public_certificate = (Get-FileHash -LiteralPath $certificatePath -Algorithm SHA256).Hash.ToLowerInvariant()
        owner_installer = (Get-FileHash -LiteralPath $bundledOwnerInstaller -Algorithm SHA256).Hash.ToLowerInvariant()
        service_installer = (Get-FileHash -LiteralPath $bundledServiceInstaller -Algorithm SHA256).Hash.ToLowerInvariant()
    }
    $bundleManifest = [ordered]@{
        schema_version = 1
        commit = $Revision.ToLowerInvariant()
        package_name = 'DarthCeltic.BHG'
        package_version = $PackageVersion
        publisher = $Publisher
        publisher_thumbprint = $certificate.Thumbprint.ToUpperInvariant()
        certificate_not_after_utc = $certificate.NotAfter.ToUniversalTime().ToString('o')
        build_configuration = 'Release'
        product_acceptance_build = $false
        test_artifact = $true
        provider_writes_enabled = $false
        invoice_sending_enabled = $false
        payment_recording_enabled = $false
        windows_package_deployment_check = 'passed; Add-AppxPackage accepted the signed MSIX and the installed publisher/version matched the manifest'
        package_family = $verifiedPackageFamily
        signature_kind = $verifiedSignatureKind
        files = $fileDigests
    }
    $manifestJson = $bundleManifest | ConvertTo-Json -Depth 6
    [System.IO.File]::WriteAllText((Join-Path $resolvedBundle 'bundle-manifest.json'), $manifestJson + "`n", [System.Text.UTF8Encoding]::new($false))

    $readme = @"
# BHG owner-ceremony test bundle

This private, test-signed bundle was built from commit ``$($Revision.ToLowerInvariant())``.
It contains the normal **Release** package, not the debug ProductAcceptance package.
It is for one supervised owner-verification ceremony only; it is not a production release.

- Package: ``BHG-$PackageVersion-test-signed.msix``
- Publisher: ``$Publisher``
- Public certificate thumbprint: ``$($certificate.Thumbprint.ToUpperInvariant())``
- Certificate expires: ``$($certificate.NotAfter.ToUniversalTime().ToString('u'))``
- Release MSIX SHA-256: ``$($fileDigests.package)``
- LocalService executable SHA-256: ``$($fileDigests.service_executable)``
- Provider writes, invoice sending, and payment recording: disabled
- The ephemeral signing private key is not in this bundle; only the public ``.cer`` is included.

## Install and owner walkthrough

1. Keep the entire downloaded artifact directory together. In the private Actions run summary, verify the commit and record the external manifest SHA-256, installer SHA-256, and public certificate thumbprint. Use the staging commands in that external summary; the downloaded ``OWNER-WALKTHROUGH.md`` is reference material, not a command source.
2. Sign in to the Windows account that will own BHG. Open native 64-bit **Windows PowerShell as Administrator** for that same account and use ``Set-Location`` to enter the extracted artifact directory. Paste the summary's **Pre-stage and verify** built-in command block. It rejects a Program Files parent that grants standard-user write access, creates a unique directory with explicit Administrators/SYSTEM-only ACLs, copies the allowlisted files, then compares the staged manifest and installer to the two independent Actions-summary hashes and checks the staged certificate thumbprint against the summary. No script from the downloaded bundle is executed in this step. Continue only when the command prints the protected path, both matching hashes, and the matching thumbprint; otherwise stop and preserve the error.
3. **Owner trust handoff: BLOCKED.** This bundle contains no retained same-run diagnostic evidence that qualifies a CurrentUser trust-store write. Do not add the certificate to a trust store or run the installer from these instructions. Use only a future Actions summary for this exact commit and certificate thumbprint that cites retained diagnostic evidence and states the exact qualified trust steps. If it does not, stop. The private key is never in the bundle. PowerShell AllSigned is supplementary; protected staging and independent hash checks remain required but do not qualify trust by themselves.
4. Do not run the installer while the owner trust handoff is blocked. Only after a qualified same-run Actions summary cites the retained diagnostic evidence and states exact trust and installation steps, launch the protected, hash-verified installer from that same elevated session. Never run a helper from the extracted directory. The installer repeats external hash and exact-signature checks, re-stages allowlisted files under protected ACLs, and preserves existing state. It refuses an existing package, service, LocalService data root, or runtime marker root. Its success/recovery receipt is under Program Files with read-only owner access.
5. Launch **BHG** from Start. In **Owner verification and recovery**, choose **Set up Windows Hello or a security key** and complete the real physical Windows Hello/FIDO2 prompt. Choose **Continue to synthetic Passport save** to open the focused, service-backed F14 screen while the general workspace stays locked. **Prepare this Passport save here** in the owner panel is a separate fixed synthetic action; do not use it as evidence for the F14 ceremony. The focused screen remains synthetic-only and store-unqualified.
6. Confirm the card shows an empty service store and inspect the exact quote ``The service term is 30 days,``, source ``synth-passport-agreement-001``, message ``synth-passport-message-001``, UTF-8 byte range 26 through 54, and displayed digests. The service-side acceptance report checks source ID ``synth-passport-source-001``. Choose **Verify owner to recover Passport** and complete the fresh owner-session authenticator prompt. Check **I reviewed the exact synthetic wording, source citation, and empty store**, then choose **Prepare fresh owner confirmation**. Review the exact action and payload/evidence digests. Check **I reviewed this exact one-time save action and confirm it with Windows Hello or my FIDO authenticator**, choose **Confirm exact action**, and complete the separate action-bound prompt. Expected service readback: one item titled **BHG synthetic Passport restart acceptance**, its exact body and citation, matching source/message/quote digests, and an owner-verification receipt. Capture only this synthetic screen; do not include personal data.
7. Close BHG and wait for its UI/broker process to exit. In the same elevated PowerShell window, run ``Stop-Service -Name BHGProtectedState -Force`` and wait for **Stopped**, then run ``Start-Service -Name BHGProtectedState`` and wait for **Running**. Reopen BHG, choose **Continue to synthetic Passport save**, then choose **Verify owner to recover Passport** and complete a new physical authenticator prompt. Confirm the same nonempty item and exact citation with matching source/message/quote digests and UTF-8 byte range 26 through 54. Do not repeat or resubmit the save action.
8. If qualified same-run instructions caused temporary user trust entries to be added, retire only those entries using that summary and this run's exact thumbprint. Remove only the exact pre-stage directory after its files are no longer needed. Keep machine Trusted People trust while the signed test package/service remains installed. Preserve LocalService data and marker roots.
9. Report the artifact commit, external manifest and installer SHA-256 values, package SHA-256, protected installer receipt path/content including ``recorded_at_utc``, displayed F14 item ID and exact citation fields, immediate owner-action evidence including ``verified_at`` when present, restart result, and exact UI/authenticator errors. The stored F14 item version carries ``saved_at``, but this screen does not render it; report it only from retained authorized service evidence. No separate F14 receipt ID is exposed. No PayPal or other provider action is part of this walkthrough.

## Scope

This ceremony does not qualify production signing, protected vault/key storage, resistance to same-user code injection, the mapped P0 suite, live PayPal, or release readiness. Test signing is temporary. Do not publish this bundle or rely on it as an update channel.

The public test certificate remains in LocalMachine Trusted People after successful installation because the package and service use that signer. Only a qualified same-run summary may authorize temporary user trust entries; retire only entries actually added. After recording owner evidence and deciding to retire this test installation, stop/remove only the service whose image is under Program Files for this commit, uninstall only the matching test package, then remove only the manifest thumbprint from LocalMachine Trusted People. Preserve the LocalService data/marker roots and service executable directory; protected-state migration is not yet qualified.
"@
    [System.IO.File]::WriteAllText((Join-Path $resolvedBundle 'OWNER-WALKTHROUGH.md'), $readme + "`n", [System.Text.UTF8Encoding]::new($false))

    $hashFiles = @(
        'BHG-' + $PackageVersion + '-test-signed.msix',
        'BHG-GitHub-CI-Test.cer',
        'service/bhg.exe',
        'bundle-manifest.json',
        'OWNER-WALKTHROUGH.md',
        'install-bhg-owner-ceremony.ps1',
        'enable-bhg-protected-service.ps1'
    )
    $hashLines = foreach ($relative in $hashFiles) {
        $path = Join-Path $resolvedBundle $relative
        $digest = (Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash.ToLowerInvariant()
        "$digest  $relative"
    }
    [System.IO.File]::WriteAllLines((Join-Path $resolvedBundle 'SHA256SUMS.txt'), [string[]]$hashLines, [System.Text.UTF8Encoding]::new($false))
    $privateKeyFiles = @(Get-ChildItem -LiteralPath $resolvedBundle -Recurse -File | Where-Object { $_.Extension -match '^\.(pfx|p12|pem|key)$' })
    if ($privateKeyFiles.Count -ne 0) { throw 'Owner-ceremony bundle unexpectedly contains a private-key file.' }

    Write-Output "Owner-ceremony bundle: $resolvedBundle"
    Write-Output "Commit: $Revision"
    Write-Output "Release MSIX SHA-256: $($fileDigests.package)"
    Write-Output "Signed LocalService SHA-256: $($fileDigests.service_executable)"
    Write-Output "Public test certificate thumbprint: $($certificate.Thumbprint.ToUpperInvariant())"
    Write-Output 'No private signing key or acceptance/debug package was included.'
    $manifestDigest = (Get-FileHash -LiteralPath (Join-Path $resolvedBundle 'bundle-manifest.json') -Algorithm SHA256).Hash.ToLowerInvariant()
    $installerDigest = (Get-FileHash -LiteralPath $bundledOwnerInstaller -Algorithm SHA256).Hash.ToLowerInvariant()
    $prestageCommands = @'
$ErrorActionPreference = 'Stop'
if (-not [System.Environment]::Is64BitProcess) { throw 'Use native 64-bit Windows PowerShell.' }
$currentLocation = Get-Location
if ($currentLocation.Provider.Name -ne 'FileSystem' -or [string]::IsNullOrWhiteSpace($currentLocation.ProviderPath)) {
    throw 'Use Set-Location to enter the extracted bundle directory before pre-staging.'
}
$sourceBundleRoot = (Resolve-Path -LiteralPath $currentLocation.ProviderPath).Path
$sourceRootItem = Get-Item -LiteralPath $sourceBundleRoot -Force
if (-not $sourceRootItem.PSIsContainer -or ($sourceRootItem.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) {
    throw 'The extracted bundle root must be a normal directory.'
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
    if (-not (Test-Path -LiteralPath $sourcePath -PathType Leaf)) { throw "Missing bundle file: $relativeFile" }
    $sourceItem = Get-Item -LiteralPath $sourcePath -Force
    if (($sourceItem.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) { throw "Reparse-point source file: $relativeFile" }
}
$sourceServiceDirectory = Get-Item -LiteralPath (Join-Path $sourceBundleRoot 'service') -Force
if (-not $sourceServiceDirectory.PSIsContainer -or ($sourceServiceDirectory.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) {
    throw 'The service source directory must be a normal directory.'
}
$programFilesRoot = [System.Environment]::GetFolderPath([System.Environment+SpecialFolder]::ProgramFiles)
$programFilesItem = Get-Item -LiteralPath $programFilesRoot -Force
if (-not $programFilesItem.PSIsContainer -or ($programFilesItem.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) {
    throw 'Program Files must be a normal directory.'
}
$administratorsSID = [System.Security.Principal.SecurityIdentifier]::new('S-1-5-32-544')
$programFilesACL = Get-Acl -LiteralPath $programFilesRoot
$currentIdentity = [System.Security.Principal.WindowsIdentity]::GetCurrent()
$nonAdminSIDs = @($currentIdentity.User.Value) + @($currentIdentity.Groups | ForEach-Object { $_.Value } | Where-Object { $_ -ne $administratorsSID.Value }) + @(
    [System.Security.Principal.SecurityIdentifier]::new('S-1-1-0').Value,
    [System.Security.Principal.SecurityIdentifier]::new('S-1-5-11').Value,
    [System.Security.Principal.SecurityIdentifier]::new('S-1-5-32-545').Value,
    [System.Security.Principal.SecurityIdentifier]::new('S-1-5-4').Value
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
$writableBroadPrincipals = @($programFilesACL.GetAccessRules($true, $true, [System.Security.Principal.SecurityIdentifier]) | Where-Object {
    $_.IdentityReference.Value -in $nonAdminSIDs -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and
    ([int]$_.FileSystemRights -band $writeRights) -ne 0
})
if ($writableBroadPrincipals.Count -gt 0) {
    throw 'Program Files grants a standard-user principal write access; refusing protected pre-staging.'
}
$bhgStageRoot = Join-Path $programFilesRoot ('BHG-Owner-Ceremony-PreStage-' + [Guid]::NewGuid().ToString('N'))
if (Test-Path -LiteralPath $bhgStageRoot) { throw 'The unique protected staging path already exists.' }
$systemSID = [System.Security.Principal.SecurityIdentifier]::new('S-1-5-18')
$stageACL = [System.Security.AccessControl.DirectorySecurity]::new()
$stageACL.SetAccessRuleProtection($true, $false)
$stageACL.SetOwner($administratorsSID)
$stageInheritance = [System.Security.AccessControl.InheritanceFlags]::ContainerInherit -bor [System.Security.AccessControl.InheritanceFlags]::ObjectInherit
$stageACL.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($administratorsSID, [System.Security.AccessControl.FileSystemRights]::FullControl, $stageInheritance, [System.Security.AccessControl.PropagationFlags]::None, [System.Security.AccessControl.AccessControlType]::Allow))
$stageACL.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($systemSID, [System.Security.AccessControl.FileSystemRights]::FullControl, $stageInheritance, [System.Security.AccessControl.PropagationFlags]::None, [System.Security.AccessControl.AccessControlType]::Allow))
$stageCreated = $false
try {
    [System.IO.Directory]::CreateDirectory($bhgStageRoot, $stageACL) | Out-Null
    $stageCreated = $true
    $stageItem = Get-Item -LiteralPath $bhgStageRoot -Force
    if (($stageItem.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) {
        throw 'The protected staging root is a reparse point.'
    }
    $stageReadback = Get-Acl -LiteralPath $bhgStageRoot
    $stageRules = @($stageReadback.GetAccessRules($true, $true, [System.Security.Principal.SecurityIdentifier]))
    if (-not $stageReadback.AreAccessRulesProtected -or
        $stageReadback.GetOwner([System.Security.Principal.SecurityIdentifier]).Value -ne $administratorsSID.Value -or
        $stageRules.Count -ne 2 -or
        @($stageRules | Where-Object { $_.IdentityReference.Value -eq $administratorsSID.Value -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl }).Count -ne 1 -or
        @($stageRules | Where-Object { $_.IdentityReference.Value -eq $systemSID.Value -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl }).Count -ne 1) {
        throw 'Windows did not apply the expected Administrators/SYSTEM-only staging ACL.'
    }
    foreach ($relativeFile in $sourceRelativeFiles) {
        $stagedPath = Join-Path $bhgStageRoot $relativeFile
        $stagedParent = [System.IO.Path]::GetDirectoryName($stagedPath)
        if (-not (Test-Path -LiteralPath $stagedParent -PathType Container)) {
            $directoryACL = [System.Security.AccessControl.DirectorySecurity]::new()
            $directoryACL.SetAccessRuleProtection($true, $false)
            $directoryACL.SetOwner($administratorsSID)
            $directoryACL.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($administratorsSID, [System.Security.AccessControl.FileSystemRights]::FullControl, $stageInheritance, [System.Security.AccessControl.PropagationFlags]::None, [System.Security.AccessControl.AccessControlType]::Allow))
            $directoryACL.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($systemSID, [System.Security.AccessControl.FileSystemRights]::FullControl, $stageInheritance, [System.Security.AccessControl.PropagationFlags]::None, [System.Security.AccessControl.AccessControlType]::Allow))
            [System.IO.Directory]::CreateDirectory($stagedParent, $directoryACL) | Out-Null
            $stagedParentItem = Get-Item -LiteralPath $stagedParent -Force
            if (($stagedParentItem.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) {
                throw 'The protected service staging directory is a reparse point.'
            }
            $stagedParentACL = Get-Acl -LiteralPath $stagedParent
            $stagedParentRules = @($stagedParentACL.GetAccessRules($true, $true, [System.Security.Principal.SecurityIdentifier]))
            if (-not $stagedParentACL.AreAccessRulesProtected -or
                $stagedParentACL.GetOwner([System.Security.Principal.SecurityIdentifier]).Value -ne $administratorsSID.Value -or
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
        if (($stagedItem.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) { throw "Reparse-point staged file: $relativeFile" }
        $stagedFileACL = Get-Acl -LiteralPath $stagedPath
        $stagedFileRules = @($stagedFileACL.GetAccessRules($true, $true, [System.Security.Principal.SecurityIdentifier]))
        if (-not $stagedFileACL.AreAccessRulesProtected -or
            $stagedFileACL.GetOwner([System.Security.Principal.SecurityIdentifier]).Value -ne $administratorsSID.Value -or
            $stagedFileRules.Count -ne 2 -or
            @($stagedFileRules | Where-Object { $_.IdentityReference.Value -eq $administratorsSID.Value -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl }).Count -ne 1 -or
            @($stagedFileRules | Where-Object { $_.IdentityReference.Value -eq $systemSID.Value -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl }).Count -ne 1) {
            throw "Windows did not apply the expected protected file ACL: $relativeFile"
        }
    }
    $actualManifestSHA256 = (Get-FileHash -LiteralPath (Join-Path $bhgStageRoot 'bundle-manifest.json') -Algorithm SHA256).Hash.ToLowerInvariant()
    $actualInstallerSHA256 = (Get-FileHash -LiteralPath (Join-Path $bhgStageRoot 'install-bhg-owner-ceremony.ps1') -Algorithm SHA256).Hash.ToLowerInvariant()
    $actualCertificateThumbprint = (Get-PfxCertificate -FilePath (Join-Path $bhgStageRoot 'BHG-GitHub-CI-Test.cer')).Thumbprint.ToUpperInvariant()
    if ($actualManifestSHA256 -ne '__BHG_EXPECTED_MANIFEST_SHA256__') { throw 'Staged manifest SHA-256 does not match the independent Actions summary.' }
    if ($actualInstallerSHA256 -ne '__BHG_EXPECTED_INSTALLER_SHA256__') { throw 'Staged installer SHA-256 does not match the independent Actions summary.' }
    if ($actualCertificateThumbprint -ne '__BHG_EXPECTED_CERT_THUMBPRINT__') { throw 'Staged public certificate thumbprint does not match the independent Actions summary.' }
    Write-Output "BHG_PRESTAGE_ROOT=$bhgStageRoot"
    Write-Output "BHG_PRESTAGE_MANIFEST_SHA256=$actualManifestSHA256"
    Write-Output "BHG_PRESTAGE_INSTALLER_SHA256=$actualInstallerSHA256"
    Write-Output "BHG_PRESTAGE_CERT_THUMBPRINT=$actualCertificateThumbprint"
}
catch {
    if ($stageCreated -and (Test-Path -LiteralPath $bhgStageRoot)) {
        $resolvedProgramFiles = [System.IO.Path]::GetFullPath($programFilesRoot).TrimEnd('\') + '\'
        $resolvedStageRoot = [System.IO.Path]::GetFullPath($bhgStageRoot)
        if ($resolvedStageRoot.StartsWith($resolvedProgramFiles, [System.StringComparison]::OrdinalIgnoreCase) -and
            (Split-Path -Leaf $resolvedStageRoot).StartsWith('BHG-Owner-Ceremony-PreStage-', [System.StringComparison]::OrdinalIgnoreCase)) {
            Remove-Item -LiteralPath $resolvedStageRoot -Recurse -Force
        }
    }
    throw
}
'@
    $prestageCommands = $prestageCommands.Replace('__BHG_EXPECTED_MANIFEST_SHA256__', $manifestDigest).Replace('__BHG_EXPECTED_INSTALLER_SHA256__', $installerDigest).Replace('__BHG_EXPECTED_CERT_THUMBPRINT__', $certificate.Thumbprint.ToUpperInvariant())
    if (-not [string]::IsNullOrWhiteSpace($env:GITHUB_STEP_SUMMARY)) {
        $summary = @"
## BHG private owner-ceremony bundle

- Commit: ``$($Revision.ToLowerInvariant())``
- External manifest verification SHA-256: ``$manifestDigest``
- Installer SHA-256: ``$installerDigest``
- Release MSIX SHA-256: ``$($fileDigests.package)``
- LocalService executable SHA-256: ``$($fileDigests.service_executable)``
- Public certificate thumbprint: ``$($certificate.Thumbprint.ToUpperInvariant())``

The manifest and installer hashes above are independent of the downloaded archive. Verify the run commit and these two values first. Do not run any PowerShell helper from the extracted archive.

### Pre-stage and verify before running a bundle helper

Open native 64-bit Windows PowerShell **as Administrator for the same account that will own BHG**, change to the extracted artifact directory with ``Set-Location -LiteralPath <extracted-directory>``, and paste this block. It uses PowerShell/Windows built-ins only: it rejects a Program Files parent that grants standard-user write access, creates a protected directory, copies the allowlisted files, then verifies the staged manifest and installer SHA-256 values and certificate thumbprint against the independent Actions-summary values. It does not execute any bundle script.

<!-- BHG_OWNER_PRESTAGE_BEGIN -->
```powershell
$prestageCommands
```
<!-- BHG_OWNER_PRESTAGE_END -->

Continue only if the block prints ``BHG_PRESTAGE_ROOT``, both exact SHA-256 values, and the certificate thumbprint matching this summary. The staging directory is protected against standard-user writes. PowerShell ``AllSigned`` is an additional policy check; it does not pin the signer or act as an OS security boundary.

### Owner trust handoff: BLOCKED

This owner-bundle preparation has no retained diagnostic evidence binding a qualified CurrentUser trust path to this exact run, commit, and certificate thumbprint. This summary therefore provides no trust-store write command. Do not add the test certificate to CurrentUser Root, CurrentUser TrustedPublisher, or another store from this summary; do not run the installer. The protected pre-stage hashes and signature checks above remain required, but they do not qualify a trust path.

First complete the dedicated AllSigned trust diagnostic and retain its result. A later exact-head owner-bundle qualification must issue a new same-run summary that cites that evidence and provides the exact supported trust steps. If it cannot, owner installation remains blocked.
"@
        [System.IO.File]::AppendAllText($env:GITHUB_STEP_SUMMARY, $summary + "`n", [System.Text.UTF8Encoding]::new($false))
    }
}
finally {
    if ($packageInstalledByThisRun) {
        $temporaryPackages = @(Get-AppxPackage -Name 'DarthCeltic.BHG' -ErrorAction SilentlyContinue | Where-Object {
            $_.Publisher -eq $Publisher -and $_.Version.ToString() -eq $PackageVersion
        })
        foreach ($temporaryPackage in $temporaryPackages) {
            Remove-AppxPackage -Package $temporaryPackage.PackageFullName -ErrorAction Stop
        }
    }
    if ($runnerTrustedCertificateImported -and $null -ne $certificate) {
        Remove-Item -LiteralPath ("Cert:\LocalMachine\TrustedPeople\" + $certificate.Thumbprint) -Force -ErrorAction Stop
    }
    if ($null -ne $certificate) {
        Remove-Item -LiteralPath ("Cert:\CurrentUser\My\" + $certificate.Thumbprint) -Force -ErrorAction SilentlyContinue
    }
    $resolvedTemp = $tempRoot
    $resolvedScratch = [System.IO.Path]::GetFullPath($scratchRoot)
    if ($resolvedScratch.StartsWith($resolvedTemp, [System.StringComparison]::OrdinalIgnoreCase) -and
        (Split-Path -Leaf $resolvedScratch).StartsWith('bhg-owner-ceremony-build-', [System.StringComparison]::OrdinalIgnoreCase) -and
        (Test-Path -LiteralPath $resolvedScratch)) {
        Remove-Item -LiteralPath $resolvedScratch -Recurse -Force
    }
}
