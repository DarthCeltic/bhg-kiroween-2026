Set-StrictMode -Version Latest

function Read-BhgZipEntryBytes {
    param(
        [Parameter(Mandatory = $true)]
        [System.IO.Compression.ZipArchive]$Archive,

        [Parameter(Mandatory = $true)]
        [string]$EntryName
    )

    $matches = @($Archive.Entries | Where-Object { [string]::Equals($_.FullName, $EntryName, [System.StringComparison]::Ordinal) })
    if ($matches.Count -ne 1) {
        throw "MSIX must contain exactly one '$EntryName' entry."
    }

    $entryStream = $matches[0].Open()
    $output = [System.IO.MemoryStream]::new()
    try {
        $entryStream.CopyTo($output)
        return ,$output.ToArray()
    }
    finally {
        $entryStream.Dispose()
        $output.Dispose()
    }
}

function Get-BhgSha256Bytes {
    param([Parameter(Mandatory = $true)][byte[]]$Bytes)
    $sha = [System.Security.Cryptography.SHA256]::Create()
    try { return ([BitConverter]::ToString($sha.ComputeHash($Bytes))).Replace('-', '').ToLowerInvariant() }
    finally { $sha.Dispose() }
}

function Get-BhgPrivateProductSourceDelta {
    [CmdletBinding()]
    param(
        [Parameter(Mandatory = $true)][string]$RepositoryPath,
        [Parameter(Mandatory = $true)][ValidatePattern('^[0-9a-fA-F]{40}$')][string]$ProductCommit,
        [Parameter(Mandatory = $true)][ValidatePattern('^[0-9a-fA-F]{40}$')][string]$HarnessCommit,
        [Parameter(Mandatory = $true)][string[]]$AllowedPaths
    )

    $repo = (Resolve-Path -LiteralPath $RepositoryPath -ErrorAction Stop).Path
    $product = $ProductCommit.ToLowerInvariant()
    $harness = $HarnessCommit.ToLowerInvariant()
    $null = & git -C $repo merge-base --is-ancestor $product $harness 2>$null
    if ($LASTEXITCODE -ne 0) {
        return [ordered]@{ status = 'rejected'; paths = @(); unapproved_paths = @(); reason = 'product_source_is_not_an_ancestor_of_harness_source' }
    }

    $changedPaths = @(& git -C $repo diff --name-only --no-renames $product $harness -- 2>$null)
    if ($LASTEXITCODE -ne 0) {
        return [ordered]@{ status = 'rejected'; paths = @(); unapproved_paths = @(); reason = 'git_diff_failed' }
    }
    $changedPaths = @($changedPaths | ForEach-Object { ([string]$_).Replace([char]92, [char]47) } | Where-Object { -not [string]::IsNullOrWhiteSpace($_) })
    $allowed = @($AllowedPaths | ForEach-Object { ([string]$_).Replace([char]92, [char]47) })
    $unapprovedPaths = @($changedPaths | Where-Object { $_ -notin $allowed })
    if ($unapprovedPaths.Count -gt 0) {
        return [ordered]@{ status = 'rejected'; paths = $changedPaths; unapproved_paths = $unapprovedPaths; reason = 'source_delta_contains_unreviewed_product_or_build_input' }
    }
    return [ordered]@{ status = 'verified'; paths = $changedPaths; unapproved_paths = @(); reason = '' }
}

function New-BhgProductAcceptanceRunRoot {
    [CmdletBinding()]
    param(
        [Parameter(Mandatory = $true)][string]$RunnerTemp,
        [Parameter(Mandatory = $true)][ValidatePattern('^[0-9a-fA-F]{32}$')][string]$RunID
    )

    $runnerRoot = [System.IO.Path]::GetFullPath($RunnerTemp).TrimEnd('\')
    if (-not (Test-Path -LiteralPath $runnerRoot -PathType Container)) {
        throw 'The product acceptance runner temp directory is unavailable.'
    }
    $runIDValue = $RunID.ToLowerInvariant()
    $rootPath = [System.IO.Path]::GetFullPath((Join-Path $runnerRoot ('bhg-product-acceptance-' + $runIDValue)))
    if (-not [string]::Equals([System.IO.Path]::GetDirectoryName($rootPath), $runnerRoot, [System.StringComparison]::OrdinalIgnoreCase) -or
        -not (Split-Path -Leaf $rootPath).Equals(('bhg-product-acceptance-' + $runIDValue), [System.StringComparison]::OrdinalIgnoreCase)) {
        throw 'The product acceptance run root must be a uniquely named direct child of RUNNER_TEMP.'
    }
    if (Test-Path -LiteralPath $rootPath) {
        throw 'The unique packaged-product acceptance scratch root already exists; refusing to reuse or delete it.'
    }

    $createdRoot = $false
    $markerPath = Join-Path $rootPath '.bhg-product-acceptance-owned.json'
    try {
        New-Item -ItemType Directory -Path $rootPath -ErrorAction Stop | Out-Null
        $createdRoot = $true
        $marker = [ordered]@{ product = 'BHG'; run_id = $runIDValue; role = 'product-acceptance-run-root' }
        $markerBytes = [System.Text.UTF8Encoding]::new($false).GetBytes(($marker | ConvertTo-Json -Compress) + "`n")
        $stream = [System.IO.File]::Open($markerPath, [System.IO.FileMode]::CreateNew, [System.IO.FileAccess]::Write, [System.IO.FileShare]::None)
        try { $stream.Write($markerBytes, 0, $markerBytes.Length) }
        finally { $stream.Dispose() }
    }
    catch {
        if ($createdRoot -and (Test-Path -LiteralPath $rootPath -PathType Container)) {
            Remove-Item -LiteralPath $rootPath -Recurse -Force -ErrorAction SilentlyContinue
        }
        throw
    }

    return [pscustomobject]@{
        Path = $rootPath
        RunnerTemp = $runnerRoot
        RunID = $runIDValue
        MarkerPath = $markerPath
        Created = $true
    }
}

function Remove-BhgProductAcceptanceRunRoot {
    [CmdletBinding()]
    param([Parameter(Mandatory = $true)]$Claim)

    if (-not $Claim.Created) { return $false }
    $runnerRoot = [System.IO.Path]::GetFullPath([string]$Claim.RunnerTemp).TrimEnd('\')
    $runIDValue = ([string]$Claim.RunID).ToLowerInvariant()
    if ($runIDValue -notmatch '^[0-9a-f]{32}$') { throw 'The product acceptance run-root claim has an invalid run ID.' }
    $expectedPath = [System.IO.Path]::GetFullPath((Join-Path $runnerRoot ('bhg-product-acceptance-' + $runIDValue)))
    $resolvedPath = [System.IO.Path]::GetFullPath([string]$Claim.Path)
    $expectedMarker = Join-Path $expectedPath '.bhg-product-acceptance-owned.json'
    if (-not [string]::Equals($resolvedPath, $expectedPath, [System.StringComparison]::OrdinalIgnoreCase) -or
        -not [string]::Equals([System.IO.Path]::GetDirectoryName($resolvedPath), $runnerRoot, [System.StringComparison]::OrdinalIgnoreCase) -or
        -not [string]::Equals([System.IO.Path]::GetFullPath([string]$Claim.MarkerPath), $expectedMarker, [System.StringComparison]::OrdinalIgnoreCase)) {
        throw 'The product acceptance run-root claim does not match its exact RUNNER_TEMP child.'
    }
    if (-not (Test-Path -LiteralPath $resolvedPath -PathType Container)) { return $true }
    $rootItem = Get-Item -LiteralPath $resolvedPath -Force
    if (([int]$rootItem.Attributes -band [int][System.IO.FileAttributes]::ReparsePoint) -ne 0) {
        throw 'Refusing to remove a product acceptance run root that became a reparse point.'
    }
    if (-not (Test-Path -LiteralPath $expectedMarker -PathType Leaf)) {
        throw 'Refusing to remove a product acceptance run root without its ownership marker.'
    }
    $marker = Get-Content -LiteralPath $expectedMarker -Raw -Encoding utf8 | ConvertFrom-Json -ErrorAction Stop
    if ($marker.product -ne 'BHG' -or $marker.run_id -ne $runIDValue -or $marker.role -ne 'product-acceptance-run-root') {
        throw 'Refusing to remove a product acceptance run root whose ownership marker does not match this run.'
    }

    $pending = [System.Collections.Generic.Stack[string]]::new()
    $pending.Push($resolvedPath)
    while ($pending.Count -gt 0) {
        $current = $pending.Pop()
        foreach ($entry in Get-ChildItem -LiteralPath $current -Force -ErrorAction Stop) {
            if (([int]$entry.Attributes -band [int][System.IO.FileAttributes]::ReparsePoint) -ne 0) {
                throw "Refusing to remove a product acceptance run root containing a reparse point: $($entry.FullName)"
            }
            if ($entry.PSIsContainer) { $pending.Push($entry.FullName) }
        }
    }
    Remove-Item -LiteralPath $resolvedPath -Recurse -Force -ErrorAction Stop
    if (Test-Path -LiteralPath $resolvedPath) { throw 'The owned product acceptance run root remained after cleanup.' }
    return $true
}

function Assert-BhgPrivateProductPackage {
    [CmdletBinding()]
    param(
        [Parameter(Mandatory = $true)]
        [string]$PackagePath,

        [Parameter(Mandatory = $true)]
        [ValidatePattern('^[0-9a-fA-F]{40}$')]
        [string]$ExpectedSourceCommit
    )

    $resolvedPackage = (Resolve-Path -LiteralPath $PackagePath -ErrorAction Stop).Path
    if ([System.IO.Path]::GetExtension($resolvedPackage) -ne '.msix') {
        throw 'The F14 source artifact must be an MSIX package.'
    }

    $packageDigest = (Get-FileHash -LiteralPath $resolvedPackage -Algorithm SHA256).Hash.ToLowerInvariant()
    $shaSidecarPath = $resolvedPackage + '.sha256'
    $manifestSidecarPath = $resolvedPackage + '.bhg-build-manifest.json'
    if (-not (Test-Path -LiteralPath $shaSidecarPath -PathType Leaf) -or
        -not (Test-Path -LiteralPath $manifestSidecarPath -PathType Leaf)) {
        throw 'The F14 source MSIX requires its adjacent SHA-256 and build-manifest sidecars.'
    }

    $expectedLeaf = [System.IO.Path]::GetFileName($resolvedPackage)
    $sidecarText = (Get-Content -LiteralPath $shaSidecarPath -Raw -Encoding utf8).Trim()
    $sidecarMatch = [regex]::Match($sidecarText, '^([0-9a-fA-F]{64})\s+' + [regex]::Escape($expectedLeaf) + '$')
    if (-not $sidecarMatch.Success -or $sidecarMatch.Groups[1].Value.ToLowerInvariant() -ne $packageDigest) {
        throw 'The F14 source MSIX SHA-256 sidecar does not bind the exact package bytes.'
    }

    $manifestSidecarBytes = [System.IO.File]::ReadAllBytes($manifestSidecarPath)
    try {
        $manifest = [System.Text.Encoding]::UTF8.GetString($manifestSidecarBytes) | ConvertFrom-Json -ErrorAction Stop
    }
    catch {
        throw "The F14 package build-manifest sidecar is invalid JSON: $($_.Exception.Message)"
    }

    $expectedCommit = $ExpectedSourceCommit.ToLowerInvariant()
    $manifestTags = @($manifest.go_build_tags | ForEach-Object { [string]$_ })
    if ($manifest.product -ne 'BHG' -or
        $manifest.repository_commit -ne $expectedCommit -or
        $manifest.build_kind -ne 'private-product' -or
        ($manifestTags -join ',') -cne 'bhg_sqlcipher' -or
        $manifest.sqlcipher_release -ne 'v4.20.0' -or
        $manifest.sqlcipher_source_commit -notmatch '^[0-9a-fA-F]{40}$' -or
        $manifest.sqlcipher_static_library_sha256 -notmatch '^[0-9a-fA-F]{64}$' -or
        $manifest.protected_store_opener -ne 'internal/platform/windowsprotectedstore.OpenProtectedStore' -or
        $manifest.broker -cne 'bhg.exe' -or
        $manifest.broker_sha256 -notmatch '^[0-9a-fA-F]{64}$' -or
        $manifest.openssl_runtime -cne 'libcrypto-3-x64.dll' -or
        $manifest.openssl_runtime_sha256 -notmatch '^[0-9a-fA-F]{64}$' -or
        $manifest.package_version -notmatch '^\d+\.\d+\.\d+\.\d+$') {
        throw 'The F14 source package manifest is not the exact expected private-product SQLCipher build for the requested source commit.'
    }

    Add-Type -AssemblyName System.IO.Compression
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archive = [System.IO.Compression.ZipFile]::OpenRead($resolvedPackage)
    try {
        $entryNames = [System.Collections.Generic.HashSet[string]]::new([System.StringComparer]::OrdinalIgnoreCase)
        foreach ($entry in $archive.Entries) {
            $name = [string]$entry.FullName
            if ([string]::IsNullOrWhiteSpace($name) -or $name.StartsWith('/') -or $name.StartsWith('\\') -or
                $name.Contains(':') -or $name -match '(^|[\\/])\.\.([\\/]|$)' -or
                -not $entryNames.Add($name)) {
                throw 'The F14 MSIX contains an unsafe or duplicate package entry name.'
            }
        }

        foreach ($requiredEntry in @('[Content_Types].xml', 'AppxBlockMap.xml', 'BHG.AppHost.exe')) {
            $null = Read-BhgZipEntryBytes -Archive $archive -EntryName $requiredEntry
        }
        if (@($archive.Entries | Where-Object { [string]::Equals($_.FullName, 'AppxSignature.p7x', [System.StringComparison]::OrdinalIgnoreCase) }).Count -ne 0) {
            throw 'The F14 source artifact must be the unsigned private-product MSIX produced by the normal package build.'
        }

        $embeddedManifestBytes = Read-BhgZipEntryBytes -Archive $archive -EntryName 'bhg-build-manifest.json'
        if ([Convert]::ToBase64String($embeddedManifestBytes) -cne [Convert]::ToBase64String($manifestSidecarBytes)) {
            throw 'The F14 package manifest sidecar is not byte-identical to the manifest embedded in the MSIX.'
        }

        $brokerBytes = Read-BhgZipEntryBytes -Archive $archive -EntryName 'bhg.exe'
        $opensslBytes = Read-BhgZipEntryBytes -Archive $archive -EntryName 'libcrypto-3-x64.dll'
        if ((Get-BhgSha256Bytes -Bytes $brokerBytes) -ne $manifest.broker_sha256.ToLowerInvariant() -or
            (Get-BhgSha256Bytes -Bytes $opensslBytes) -ne $manifest.openssl_runtime_sha256.ToLowerInvariant()) {
            throw 'The F14 package broker or OpenSSL runtime bytes do not match its embedded build manifest.'
        }

        $appxBytes = Read-BhgZipEntryBytes -Archive $archive -EntryName 'AppxManifest.xml'
        $appxStream = [System.IO.MemoryStream]::new($appxBytes)
        try {
            $appx = [System.Xml.XmlDocument]::new()
            $appx.XmlResolver = $null
            $appx.Load($appxStream)
        }
        finally { $appxStream.Dispose() }

        $identity = $appx.SelectSingleNode('//*[local-name()="Identity"]')
        if ($null -eq $identity -or $identity.GetAttribute('Name') -cne 'DarthCeltic.BHG' -or
            $identity.GetAttribute('Version') -cne [string]$manifest.package_version -or
            [string]::IsNullOrWhiteSpace($identity.GetAttribute('Publisher'))) {
            throw 'The F14 MSIX identity does not match the BHG build-manifest package version.'
        }
        if ($appx.SelectNodes('//*[local-name()="Extension" and @Category="windows.service"]').Count -ne 0 -or
            $appx.SelectNodes('//*[local-name()="Service"]').Count -ne 0 -or
            $appx.SelectNodes('//*[local-name()="Capability" and (@Name="packagedServices" or @Name="localSystemServices")]').Count -ne 0) {
            throw 'The F14 MSIX must not declare a packaged service or service capability.'
        }
        if (@($archive.Entries | Where-Object { $_.FullName -match '(?i)\.pdb$' }).Count -ne 0) {
            throw 'The F14 MSIX unexpectedly contains debug symbols.'
        }

        return [pscustomobject]@{
            package_path = $resolvedPackage
            package_file = $expectedLeaf
            package_sha256 = $packageDigest
            package_version = [string]$manifest.package_version
            package_publisher = $identity.GetAttribute('Publisher')
            package_name = $identity.GetAttribute('Name')
            build_kind = [string]$manifest.build_kind
            go_build_tags = $manifestTags
            repository_commit = [string]$manifest.repository_commit
            manifest_sha256 = Get-BhgSha256Bytes -Bytes $manifestSidecarBytes
            broker_sha256 = [string]$manifest.broker_sha256.ToLowerInvariant()
            openssl_runtime = [string]$manifest.openssl_runtime
            openssl_runtime_sha256 = [string]$manifest.openssl_runtime_sha256.ToLowerInvariant()
            sqlcipher_release = [string]$manifest.sqlcipher_release
            sqlcipher_source_commit = [string]$manifest.sqlcipher_source_commit.ToLowerInvariant()
            sqlcipher_static_library_sha256 = [string]$manifest.sqlcipher_static_library_sha256.ToLowerInvariant()
            build_manifest = $manifest
        }
    }
    finally { $archive.Dispose() }
}

function Get-BhgPassportAcceptanceStatus {
    [CmdletBinding()]
    param(
        [Parameter(Mandatory = $true)][ValidateSet('started', 'passed', 'failed', 'blocked')][string]$OverallStatus,
        [bool]$PassportFlowStarted = $false,
        [bool]$InitialReadbackAsserted = $false,
        [bool]$RecoveryReadbackAsserted = $false,
        [bool]$ServiceStoppedBeforeRestart = $false,
        [bool]$ServiceRestarted = $false
    )

    if ($OverallStatus -eq 'failed') {
        if ($PassportFlowStarted) { return 'failed' }
        return 'not_started'
    }
    if ($OverallStatus -eq 'blocked') { return 'blocked' }
    if ($OverallStatus -ne 'passed') {
        if ($PassportFlowStarted -or $InitialReadbackAsserted -or $RecoveryReadbackAsserted -or $ServiceStoppedBeforeRestart -or $ServiceRestarted) { return 'in_progress' }
        return 'not_started'
    }
    if ($InitialReadbackAsserted -and $RecoveryReadbackAsserted -and $ServiceStoppedBeforeRestart -and $ServiceRestarted) {
        return 'passed_operator_attested_synthetic_unqualified'
    }
    return 'failed'
}

function Get-BhgSamePackagePeerTestResult {
    [CmdletBinding()]
    param(
        [Parameter(Mandatory = $true)][int]$ExitCode,
        [Parameter(Mandatory = $true)][AllowEmptyString()][string]$OutputText
    )

    if ($ExitCode -ne 0) {
        throw "The same-package AppContainer peer test exited $ExitCode; a denial result was not accepted as a pass."
    }
    if ($OutputText -match '(?m)^\s*--- SKIP: TestInstalledProductServiceRejectsSamePackageUIPeer(?:\s|\()') {
        throw 'The same-package AppContainer peer test was skipped; no positive denial was measured.'
    }
    if ($OutputText -notmatch '(?m)^\s*--- PASS: TestInstalledProductServiceRejectsSamePackageUIPeer(?:\s|\()') {
        throw 'The same-package AppContainer peer test did not report an explicit PASS; no positive denial was measured.'
    }

    $denial = [regex]::Match(
        $OutputText,
        '(?im)^\s*(?:[^\r\n]*?:\d+:\s*)?installed package family=[^\r\n]*same-package AppContainer peer PID=\d+ result=(access-denied|connected-no-response)\s*$'
    )
    if (-not $denial.Success) {
        throw 'The same-package AppContainer peer test passed without a retained access-denied or connected-no-response observation.'
    }

    return [pscustomobject]@{
        status = 'passed'
        denial_result = $denial.Groups[1].Value.ToLowerInvariant()
    }
}

function New-BhgPassportAcceptanceReceipt {
    [CmdletBinding()]
    param([Parameter(Mandatory = $true)][System.Collections.IDictionary]$Result)

    $passport = $Result.passport_restart_acceptance
    if ($null -eq $passport) {
        $passport = [ordered]@{
            status = 'not_started'
            initial_readback = $null
            recovery_readback = $null
            initial_readback_asserted = $false
            recovery_readback_asserted = $false
            service_stopped_before_restart = $false
            service_restarted = $false
        }
    }
    $finalStatus = Get-BhgPassportAcceptanceStatus `
        -OverallStatus ([string]$Result.status) `
        -PassportFlowStarted ($null -ne $Result.passport_restart_acceptance) `
        -InitialReadbackAsserted ([bool]$passport.initial_readback_asserted) `
        -RecoveryReadbackAsserted ([bool]$passport.recovery_readback_asserted) `
        -ServiceStoppedBeforeRestart ([bool]$passport.service_stopped_before_restart) `
        -ServiceRestarted ([bool]$passport.service_restarted)
    $passport.status = $finalStatus

    return [ordered]@{
        schema_version = 2
        status = $finalStatus
        overall_status = [string]$Result.status
        scenario = 'F14-packaged-passport-save-stop-restart-readback'
        evidence_class = 'operator_attested_synthetic_packaged_evidence_unqualified'
        source_commit = [string]$Result.commit
        expected_source_commit = [string]$Result.expected_source_commit
        package_source_commit = [string]$Result.package_source_commit
        expected_private_product_source_commit = [string]$Result.expected_private_product_source_commit
        private_product_source_delta_status = [string]$Result.private_product_source_delta_status
        private_product_source_delta_paths = @($Result.private_product_source_delta_paths)
        private_product_source_delta_unapproved_paths = @($Result.private_product_source_delta_unapproved_paths)
        source_worktree_clean = [bool]$Result.source_worktree_clean
        package_source_file = [string]$Result.package_source_file
        package_source_sha256 = [string]$Result.package_source_sha256
        expected_private_product_package_sha256 = [string]$Result.expected_private_product_package_sha256
        package_signed_sha256 = [string]$Result.package_sha256
        package_name = [string]$Result.package_name
        package_version = [string]$Result.package_version
        package_publisher = [string]$Result.package_publisher
        package_build_kind = [string]$Result.package_build_kind
        package_go_build_tags = @($Result.package_go_build_tags)
        package_manifest_sha256 = [string]$Result.package_manifest_sha256
        expected_passport_source_commit = [string]$Result.expected_passport_source_commit
        expected_passport_sqlcipher_release = [string]$Result.expected_passport_sqlcipher_release
        expected_passport_sqlcipher_source_commit = [string]$Result.expected_passport_sqlcipher_source_commit
        expected_passport_sqlcipher_static_library_sha256 = [string]$Result.expected_passport_sqlcipher_static_library_sha256
        broker_sha256 = [string]$Result.package_broker_sha256
        openssl_runtime = [string]$Result.package_openssl_runtime
        openssl_runtime_sha256 = [string]$Result.package_openssl_sha256
        service_executable_sha256 = [string]$Result.service_executable_sha256
        service_openssl_runtime_sha256 = [string]$Result.service_openssl_runtime_sha256
        failure_stage = [string]$Result.failure_stage
        first_failing_operation = [string]$Result.failure_stage
        failure = [string]$Result.failure
        cleanup_status = [string]$Result['cleanup_status']
        cleanup_failure = [string]$Result['cleanup_failure']
        service_stopped_before_restart = [bool]$passport.service_stopped_before_restart
        service_restarted = [bool]$passport.service_restarted
        same_package_peer_test = $Result['same_package_peer_test']
        broker_to_service_authenticated = $Result['broker_to_service_authenticated']
        broker_service_interaction_observation = [string]$Result['broker_service_interaction_observation']
        broker_service_interaction_observations = @($Result['broker_service_interaction_observations'])
        owner_ceremony_automation = 'none; visible normal release UI and real owner action are manual'
        authorized_disposable_windows_host_asserted = [bool]$Result.authorized_disposable_windows_host_asserted
        real_owner_ceremony_available_asserted = [bool]$Result.real_owner_ceremony_available_asserted
        operator_assertions_verified_by_harness = $false
        physical_owner_presence_claimed = $false
        provider_writes_enabled = $false
        invoice_send_enabled = $false
        payment_recording_enabled = $false
        passport = $passport
    }
}

Export-ModuleMember -Function Assert-BhgPrivateProductPackage, Get-BhgPrivateProductSourceDelta, New-BhgProductAcceptanceRunRoot, Remove-BhgProductAcceptanceRunRoot, Get-BhgPassportAcceptanceStatus, Get-BhgSamePackagePeerTestResult, New-BhgPassportAcceptanceReceipt
