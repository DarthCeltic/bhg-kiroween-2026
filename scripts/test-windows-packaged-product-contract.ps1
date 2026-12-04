[CmdletBinding()]
param(
    [string]$ActualPrivateProductPackagePath = '',
    [string]$ActualPrivateProductPackageSha256 = '',
    [string]$ActualPrivateProductSourceCommit = ''
)

$ErrorActionPreference = 'Stop'
Import-Module (Join-Path $PSScriptRoot 'BhgPackagedProductAcceptance.psm1') -Force
Add-Type -AssemblyName System.IO.Compression
Add-Type -AssemblyName System.IO.Compression.FileSystem

function Assert-True {
    param([bool]$Condition, [string]$Message)
    if (-not $Condition) { throw $Message }
}

function Assert-Rejected {
    param([scriptblock]$Action, [string]$ExpectedMessage)
    try { & $Action }
    catch {
        if ($_.Exception.Message -notlike "*$ExpectedMessage*") {
            throw "Rejected for an unexpected reason. Expected '$ExpectedMessage'; got '$($_.Exception.Message)'"
        }
        return
    }
    throw "Expected candidate rejection containing '$ExpectedMessage'."
}

function Add-ZipEntryBytes {
    param([System.IO.Compression.ZipArchive]$Archive, [string]$Name, [byte[]]$Bytes)
    $entry = $Archive.CreateEntry($Name, [System.IO.Compression.CompressionLevel]::Optimal)
    $stream = $entry.Open()
    try { $stream.Write($Bytes, 0, $Bytes.Length) }
    finally { $stream.Dispose() }
}

function New-SyntheticPrivateProductPackage {
    param(
        [string]$Directory,
        [string]$BuildKind = 'private-product',
        [string]$RepositoryCommit = 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
        [string]$EmbeddedManifestMutation = '',
        [switch]$CorruptBrokerPayload,
        [switch]$CorruptOpenSslPayload
    )

    [System.IO.Directory]::CreateDirectory($Directory) | Out-Null
    $packagePath = Join-Path $Directory 'BHG-1.0.0.0-unsigned.msix'
    $brokerBytes = [System.Text.Encoding]::UTF8.GetBytes('synthetic normal product broker')
    $opensslBytes = [System.Text.Encoding]::UTF8.GetBytes('synthetic pinned OpenSSL runtime')
    $packagedBrokerBytes = if ($CorruptBrokerPayload) { [System.Text.Encoding]::UTF8.GetBytes('tampered broker payload') } else { $brokerBytes }
    $packagedOpenSslBytes = if ($CorruptOpenSslPayload) { [System.Text.Encoding]::UTF8.GetBytes('tampered OpenSSL payload') } else { $opensslBytes }
    $hostBytes = [System.Text.Encoding]::UTF8.GetBytes('synthetic packaged UI host')
    $sha = [System.Security.Cryptography.SHA256]::Create()
    try {
        $brokerHash = ([BitConverter]::ToString($sha.ComputeHash($brokerBytes))).Replace('-', '').ToLowerInvariant()
        $opensslHash = ([BitConverter]::ToString($sha.ComputeHash($opensslBytes))).Replace('-', '').ToLowerInvariant()
    }
    finally { $sha.Dispose() }
    $manifest = [ordered]@{
        schema_version = 1
        repository_commit = $RepositoryCommit
        product = 'BHG'
        package_version = '1.0.0.0'
        build_kind = $BuildKind
        go_build_tags = if ($BuildKind -eq 'private-product') { @('bhg_sqlcipher') } else { @('bhg_sqlcipher', 'bhgproductacceptance') }
        protected_store_opener = 'internal/platform/windowsprotectedstore.OpenProtectedStore'
        sqlcipher_release = 'v4.20.0'
        sqlcipher_source_commit = 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb'
        sqlcipher_static_library_sha256 = 'd' * 64
        broker = 'bhg.exe'
        broker_sha256 = $brokerHash
        openssl_runtime = 'libcrypto-3-x64.dll'
        openssl_runtime_sha256 = $opensslHash
    }
    if ($EmbeddedManifestMutation) { $manifest.test_mutation = $EmbeddedManifestMutation }
    $manifestBytes = [System.Text.UTF8Encoding]::new($false).GetBytes(($manifest | ConvertTo-Json -Depth 6) + "`n")
    $appxManifestBytes = [System.Text.UTF8Encoding]::new($false).GetBytes('<Package xmlns="http://schemas.microsoft.com/appx/manifest/foundation/windows10"><Identity Name="DarthCeltic.BHG" Publisher="CN=BHG Test" Version="1.0.0.0" ProcessorArchitecture="x64" /></Package>')
    $archive = [System.IO.Compression.ZipFile]::Open($packagePath, [System.IO.Compression.ZipArchiveMode]::Create)
    try {
        Add-ZipEntryBytes -Archive $archive -Name 'AppxManifest.xml' -Bytes $appxManifestBytes
        Add-ZipEntryBytes -Archive $archive -Name '[Content_Types].xml' -Bytes ([System.Text.Encoding]::UTF8.GetBytes('<Types />'))
        Add-ZipEntryBytes -Archive $archive -Name 'AppxBlockMap.xml' -Bytes ([System.Text.Encoding]::UTF8.GetBytes('<BlockMap />'))
        Add-ZipEntryBytes -Archive $archive -Name 'BHG.AppHost.exe' -Bytes $hostBytes
        Add-ZipEntryBytes -Archive $archive -Name 'bhg-build-manifest.json' -Bytes $manifestBytes
        Add-ZipEntryBytes -Archive $archive -Name 'bhg.exe' -Bytes $packagedBrokerBytes
        Add-ZipEntryBytes -Archive $archive -Name 'libcrypto-3-x64.dll' -Bytes $packagedOpenSslBytes
    }
    finally { $archive.Dispose() }

    $sidecarBytes = $manifestBytes
    if (-not $EmbeddedManifestMutation) {
        $sidecarManifest = $manifest | ConvertTo-Json -Depth 6
        $sidecarBytes = [System.Text.UTF8Encoding]::new($false).GetBytes($sidecarManifest + "`n")
    }
    [System.IO.File]::WriteAllBytes($packagePath + '.bhg-build-manifest.json', $sidecarBytes)
    $packageHash = (Get-FileHash -LiteralPath $packagePath -Algorithm SHA256).Hash.ToLowerInvariant()
    [System.IO.File]::WriteAllText($packagePath + '.sha256', "$packageHash  $(Split-Path -Leaf $packagePath)`n", [System.Text.UTF8Encoding]::new($false))
    return $packagePath
}

$temporaryRoot = Join-Path ([System.IO.Path]::GetTempPath()) ('bhg-f14-contract-' + [Guid]::NewGuid().ToString('N'))
$resolvedTempRoot = [System.IO.Path]::GetFullPath([System.IO.Path]::GetTempPath()).TrimEnd('\') + '\'
$resolvedTestRoot = [System.IO.Path]::GetFullPath($temporaryRoot)
if (-not $resolvedTestRoot.StartsWith($resolvedTempRoot, [System.StringComparison]::OrdinalIgnoreCase)) {
    throw 'Refusing to create the contract fixtures outside the current user temp directory.'
}

try {
    $commit = 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'
    $validPackage = New-SyntheticPrivateProductPackage -Directory (Join-Path $temporaryRoot 'valid')
    $identity = Assert-BhgPrivateProductPackage -PackagePath $validPackage -ExpectedSourceCommit $commit
    Assert-True ($identity.build_kind -eq 'private-product') 'The valid normal private-product package was not accepted.'
    Assert-True ($identity.go_build_tags.Count -eq 1 -and $identity.go_build_tags[0] -ceq 'bhg_sqlcipher') 'The private-product tag identity was not retained exactly.'
    Assert-True ($identity.repository_commit -eq $commit) 'The exact source commit was not returned.'
    Assert-True ($identity.broker_sha256 -match '^[0-9a-f]{64}$' -and $identity.openssl_runtime_sha256 -match '^[0-9a-f]{64}$') 'The broker and runtime hashes were not returned.'

    $sourceDeltaRepo = Join-Path $temporaryRoot 'source-delta-repo'
    New-Item -ItemType Directory -Path $sourceDeltaRepo | Out-Null
    & git -C $sourceDeltaRepo init -q
    if ($LASTEXITCODE -ne 0) { throw 'Could not initialize the disposable source-delta contract repository.' }
    & git -C $sourceDeltaRepo config user.name 'BHG Contract Test'
    if ($LASTEXITCODE -ne 0) { throw 'Could not configure the disposable source-delta contract repository identity.' }
    & git -C $sourceDeltaRepo config user.email 'bhg-contract-test@example.invalid'
    if ($LASTEXITCODE -ne 0) { throw 'Could not configure the disposable source-delta contract repository identity.' }
    & git -C $sourceDeltaRepo config commit.gpgSign false
    if ($LASTEXITCODE -ne 0) { throw 'Could not disable signing in the disposable source-delta contract repository.' }
    $testHooks = Join-Path $temporaryRoot 'empty-git-hooks'
    New-Item -ItemType Directory -Path $testHooks | Out-Null
    & git -C $sourceDeltaRepo config core.hooksPath $testHooks
    if ($LASTEXITCODE -ne 0) { throw 'Could not isolate hooks in the disposable source-delta contract repository.' }
    New-Item -ItemType Directory -Path (Join-Path $sourceDeltaRepo 'scripts') | Out-Null
    New-Item -ItemType Directory -Path (Join-Path $sourceDeltaRepo 'cmd/bhg') | Out-Null
    [System.IO.File]::WriteAllText((Join-Path $sourceDeltaRepo 'scripts/test-windows-packaged-product.ps1'), 'baseline harness', [System.Text.UTF8Encoding]::new($false))
    [System.IO.File]::WriteAllText((Join-Path $sourceDeltaRepo 'cmd/bhg/product.go'), 'baseline product', [System.Text.UTF8Encoding]::new($false))
    & git -C $sourceDeltaRepo add --all
    if ($LASTEXITCODE -ne 0) { throw 'Could not stage the disposable source-delta baseline.' }
    & git -C $sourceDeltaRepo commit -q -m 'baseline product source'
    if ($LASTEXITCODE -ne 0) { throw 'Could not commit the disposable source-delta baseline.' }
    $productSourceCommit = ([string](& git -C $sourceDeltaRepo rev-parse HEAD)).Trim()
    [System.IO.File]::WriteAllText((Join-Path $sourceDeltaRepo 'scripts/test-windows-packaged-product.ps1'), 'reviewed external harness update', [System.Text.UTF8Encoding]::new($false))
    & git -C $sourceDeltaRepo add --all
    if ($LASTEXITCODE -ne 0) { throw 'Could not stage the allowed source-delta update.' }
    & git -C $sourceDeltaRepo commit -q -m 'reviewed harness update'
    if ($LASTEXITCODE -ne 0) { throw 'Could not commit the allowed source-delta update.' }
    $harnessSourceCommit = ([string](& git -C $sourceDeltaRepo rev-parse HEAD)).Trim()
    $allowedSourceDelta = Get-BhgPrivateProductSourceDelta -RepositoryPath $sourceDeltaRepo -ProductCommit $productSourceCommit -HarnessCommit $harnessSourceCommit -AllowedPaths @('scripts/test-windows-packaged-product.ps1')
    Assert-True ($allowedSourceDelta.status -eq 'verified' -and $allowedSourceDelta.paths.Count -eq 1 -and $allowedSourceDelta.unapproved_paths.Count -eq 0) 'The reviewed harness-only source delta was not accepted.'
    [System.IO.File]::WriteAllText((Join-Path $sourceDeltaRepo 'cmd/bhg/product.go'), 'changed product input', [System.Text.UTF8Encoding]::new($false))
    & git -C $sourceDeltaRepo add --all
    if ($LASTEXITCODE -ne 0) { throw 'Could not stage the unapproved product-input source change.' }
    & git -C $sourceDeltaRepo commit -q -m 'change product input'
    if ($LASTEXITCODE -ne 0) { throw 'Could not commit the unapproved product-input source change.' }
    $changedProductCommit = ([string](& git -C $sourceDeltaRepo rev-parse HEAD)).Trim()
    $rejectedSourceDelta = Get-BhgPrivateProductSourceDelta -RepositoryPath $sourceDeltaRepo -ProductCommit $productSourceCommit -HarnessCommit $changedProductCommit -AllowedPaths @('scripts/test-windows-packaged-product.ps1')
    Assert-True ($rejectedSourceDelta.status -eq 'rejected' -and
        $rejectedSourceDelta.reason -eq 'source_delta_contains_unreviewed_product_or_build_input' -and
        $rejectedSourceDelta.unapproved_paths -contains 'cmd/bhg/product.go') 'A changed product/build input was accepted for source-revision reuse.'

    $runnerTemp = Join-Path $temporaryRoot 'runner-temp'
    New-Item -ItemType Directory -Path $runnerTemp -Force | Out-Null
    $preexistingRunID = 'b' * 32
    $preexistingRunRoot = Join-Path $runnerTemp ('bhg-product-acceptance-' + $preexistingRunID)
    New-Item -ItemType Directory -Path $preexistingRunRoot | Out-Null
    $preexistingSentinel = Join-Path $preexistingRunRoot 'preserve.txt'
    [System.IO.File]::WriteAllText($preexistingSentinel, 'pre-existing user data')
    Assert-Rejected { New-BhgProductAcceptanceRunRoot -RunnerTemp $runnerTemp -RunID $preexistingRunID } 'already exists'
    Assert-True ((Test-Path -LiteralPath $preexistingSentinel -PathType Leaf) -and
        [System.IO.File]::ReadAllText($preexistingSentinel) -ceq 'pre-existing user data') 'A pre-existing acceptance root or its sentinel was removed or changed.'

    $ownedRunID = 'c' * 32
    $ownedClaim = New-BhgProductAcceptanceRunRoot -RunnerTemp $runnerTemp -RunID $ownedRunID
    Assert-True ($ownedClaim.Created -and (Test-Path -LiteralPath $ownedClaim.MarkerPath -PathType Leaf)) 'The run-root claim did not create an ownership marker.'
    Assert-True ((Remove-BhgProductAcceptanceRunRoot -Claim $ownedClaim) -and -not (Test-Path -LiteralPath $ownedClaim.Path)) 'The exact owned run root was not safely removed.'

    $unmarkedRunID = 'd' * 32
    $unmarkedClaim = New-BhgProductAcceptanceRunRoot -RunnerTemp $runnerTemp -RunID $unmarkedRunID
    Remove-Item -LiteralPath $unmarkedClaim.MarkerPath -Force
    Assert-Rejected { Remove-BhgProductAcceptanceRunRoot -Claim $unmarkedClaim } 'without its ownership marker'
    Assert-True (Test-Path -LiteralPath $unmarkedClaim.Path -PathType Container) 'A run root without its marker was removed.'

    foreach ($denialResult in @('access-denied', 'connected-no-response')) {
        $peerOutput = @"
=== RUN   TestInstalledProductServiceRejectsSamePackageUIPeer
product_service_acceptance_windows_test.go:111: installed package family=DarthCeltic.BHG_123 same-package AppContainer peer PID=456 result=$denialResult
--- PASS: TestInstalledProductServiceRejectsSamePackageUIPeer (0.01s)
PASS
"@
        $peerResult = Get-BhgSamePackagePeerTestResult -ExitCode 0 -OutputText $peerOutput
        Assert-True ($peerResult.status -eq 'passed' -and $peerResult.denial_result -eq $denialResult) "The explicit same-package $denialResult observation was not retained."
    }
    Assert-Rejected {
        Get-BhgSamePackagePeerTestResult -ExitCode 0 -OutputText "--- SKIP: TestInstalledProductServiceRejectsSamePackageUIPeer (host unavailable)`nPASS"
    } 'was skipped'
    Assert-Rejected {
        Get-BhgSamePackagePeerTestResult -ExitCode 0 -OutputText "--- PASS: TestInstalledProductServiceRejectsSamePackageUIPeer (0.01s)`nPASS"
    } 'without a retained access-denied'
    Assert-Rejected {
        Get-BhgSamePackagePeerTestResult -ExitCode 1 -OutputText "--- PASS: TestInstalledProductServiceRejectsSamePackageUIPeer (0.01s)`nPASS"
    } 'exited 1'
    Assert-Rejected {
        Get-BhgSamePackagePeerTestResult -ExitCode 0 -OutputText 'PASS'
    } 'did not report an explicit PASS'

    if ($ActualPrivateProductPackagePath -or $ActualPrivateProductPackageSha256 -or $ActualPrivateProductSourceCommit) {
        Assert-True (-not [string]::IsNullOrWhiteSpace($ActualPrivateProductPackagePath) -and
            $ActualPrivateProductPackageSha256 -match '^[0-9a-fA-F]{64}$' -and
            $ActualPrivateProductSourceCommit -match '^[0-9a-fA-F]{40}$') 'The optional actual-package check requires a path, full SHA-256, and full source commit.'
        $actualIdentity = Assert-BhgPrivateProductPackage -PackagePath $ActualPrivateProductPackagePath -ExpectedSourceCommit $ActualPrivateProductSourceCommit
        Assert-True ($actualIdentity.package_sha256 -eq $ActualPrivateProductPackageSha256.ToLowerInvariant()) 'The actual private-product MSIX did not match its independently supplied SHA-256.'
        Write-Output ("Actual private-product MSIX validated: package_source={0}; package_sha256={1}; broker_sha256={2}; openssl_sha256={3}" -f $actualIdentity.repository_commit, $actualIdentity.package_sha256, $actualIdentity.broker_sha256, $actualIdentity.openssl_runtime_sha256)
    }

    $testOnlyPackage = New-SyntheticPrivateProductPackage -Directory (Join-Path $temporaryRoot 'acceptance-only') -BuildKind 'product-acceptance-only'
    Assert-Rejected { Assert-BhgPrivateProductPackage -PackagePath $testOnlyPackage -ExpectedSourceCommit $commit } 'private-product SQLCipher build'

    $wrongCommitPackage = New-SyntheticPrivateProductPackage -Directory (Join-Path $temporaryRoot 'wrong-commit') -RepositoryCommit 'cccccccccccccccccccccccccccccccccccccccc'
    Assert-Rejected { Assert-BhgPrivateProductPackage -PackagePath $wrongCommitPackage -ExpectedSourceCommit $commit } 'private-product SQLCipher build'

    $mismatchedManifestPackage = New-SyntheticPrivateProductPackage -Directory (Join-Path $temporaryRoot 'manifest-mismatch')
    $sidecarPath = $mismatchedManifestPackage + '.bhg-build-manifest.json'
    $sidecarManifest = Get-Content -LiteralPath $sidecarPath -Raw -Encoding utf8 | ConvertFrom-Json
    $sidecarManifest | Add-Member -NotePropertyName go_toolchain -NotePropertyValue 'tampered sidecar metadata'
    [System.IO.File]::WriteAllText($sidecarPath, ($sidecarManifest | ConvertTo-Json -Depth 6) + "`n", [System.Text.UTF8Encoding]::new($false))
    Assert-Rejected { Assert-BhgPrivateProductPackage -PackagePath $mismatchedManifestPackage -ExpectedSourceCommit $commit } 'not byte-identical'

    $tamperedPackage = New-SyntheticPrivateProductPackage -Directory (Join-Path $temporaryRoot 'package-tamper')
    [System.IO.File]::AppendAllText($tamperedPackage, 'tampered')
    Assert-Rejected { Assert-BhgPrivateProductPackage -PackagePath $tamperedPackage -ExpectedSourceCommit $commit } 'SHA-256 sidecar'

    $wrongBrokerPackage = New-SyntheticPrivateProductPackage -Directory (Join-Path $temporaryRoot 'broker-hash-mismatch') -CorruptBrokerPayload
    Assert-Rejected { Assert-BhgPrivateProductPackage -PackagePath $wrongBrokerPackage -ExpectedSourceCommit $commit } 'broker or OpenSSL runtime bytes'
    $wrongOpenSslPackage = New-SyntheticPrivateProductPackage -Directory (Join-Path $temporaryRoot 'openssl-hash-mismatch') -CorruptOpenSslPayload
    Assert-Rejected { Assert-BhgPrivateProductPackage -PackagePath $wrongOpenSslPackage -ExpectedSourceCommit $commit } 'broker or OpenSSL runtime bytes'

    $itemID = 'synthetic-item-001'
    $state = [ordered]@{
        status = 'in_progress'
        initial_readback_asserted = $true
        recovery_readback_asserted = $true
        service_stopped_before_restart = $true
        service_restarted = $true
        initial_readback = [ordered]@{ item_id = $itemID; exact_item_and_citation_asserted_by_operator = $true }
        recovery_readback = [ordered]@{ item_id = $itemID; exact_item_and_citation_asserted_by_operator = $true }
    }
    $failedResult = [ordered]@{
        status = 'failed'
        commit = $commit
        expected_source_commit = $commit
        package_source_commit = $identity.repository_commit
        expected_private_product_source_commit = $identity.repository_commit
        private_product_source_delta_status = 'verified'
        private_product_source_delta_paths = @('scripts/test-windows-packaged-product.ps1')
        private_product_source_delta_unapproved_paths = @()
        source_worktree_clean = $true
        package_source_file = $identity.package_file
        package_source_sha256 = $identity.package_sha256
        expected_private_product_package_sha256 = $identity.package_sha256
        package_sha256 = 'e' * 64
        package_name = $identity.package_name
        package_version = $identity.package_version
        package_publisher = $identity.package_publisher
        package_build_kind = $identity.build_kind
        package_go_build_tags = $identity.go_build_tags
        package_manifest_sha256 = $identity.manifest_sha256
        expected_passport_source_commit = $identity.repository_commit
        expected_passport_sqlcipher_release = $identity.sqlcipher_release
        expected_passport_sqlcipher_source_commit = $identity.sqlcipher_source_commit
        expected_passport_sqlcipher_static_library_sha256 = $identity.sqlcipher_static_library_sha256
        package_broker_sha256 = $identity.broker_sha256
        package_openssl_runtime = $identity.openssl_runtime
        package_openssl_sha256 = $identity.openssl_runtime_sha256
        service_executable_sha256 = $identity.broker_sha256
        service_openssl_runtime_sha256 = $identity.openssl_runtime_sha256
        failure_stage = 'post_restart_deny_same_user_execution'
        failure = 'synthetic failure after the operator-attested readback'
        authorized_disposable_windows_host_asserted = $true
        real_owner_ceremony_available_asserted = $true
        passport_restart_acceptance = $state
    }
    $failureReceipt = New-BhgPassportAcceptanceReceipt -Result $failedResult
    Assert-True ($failureReceipt.status -eq 'failed') 'A failure after readback was incorrectly reported as a Passport pass.'
    Assert-True ($failureReceipt.first_failing_operation -eq $failedResult.failure_stage) 'The first failing operation was omitted from the Passport receipt.'
    Assert-True ($failureReceipt.source_commit -eq $commit -and
        $failureReceipt.package_source_commit -eq $identity.repository_commit -and
        $failureReceipt.expected_private_product_source_commit -eq $identity.repository_commit -and
        $failureReceipt.private_product_source_delta_status -eq 'verified' -and
        $failureReceipt.private_product_source_delta_paths.Count -eq 1 -and
        $failureReceipt.private_product_source_delta_unapproved_paths.Count -eq 0 -and
        $failureReceipt.package_source_sha256 -eq $identity.package_sha256) 'Harness/package identity was lost after the later failure.'
    Assert-True ($failureReceipt.passport.initial_readback.item_id -ceq $itemID) 'The initial operator item identifier was not retained.'

    $prePassportFailure = [ordered]@{}
    foreach ($key in $failedResult.Keys) { $prePassportFailure[$key] = $failedResult[$key] }
    $prePassportFailure.status = 'failed'
    $prePassportFailure.failure_stage = 'install_packaged_app'
    $prePassportFailure.failure = 'synthetic package installation failure before the Passport flow starts'
    $prePassportFailure.passport_restart_acceptance = $null
    $prePassportReceipt = New-BhgPassportAcceptanceReceipt -Result $prePassportFailure
    Assert-True ($prePassportReceipt.status -eq 'not_started') 'A pre-Passport package failure was incorrectly attributed to the Passport flow.'
    Assert-True ($prePassportReceipt.failure_stage -eq 'install_packaged_app' -and $prePassportReceipt.package_source_sha256 -eq $identity.package_sha256) 'A pre-Passport failure receipt lost its first failing operation or pinned package identity.'

    $cleanupFailedResult = [ordered]@{}
    foreach ($key in $failedResult.Keys) { $cleanupFailedResult[$key] = $failedResult[$key] }
    $cleanupFailedResult.status = 'failed'
    $cleanupFailedResult.failure_stage = 'cleanup'
    $cleanupFailedResult.failure = 'synthetic cleanup failure after successful readback'
    $cleanupFailedResult.cleanup_status = 'failed'
    $cleanupFailedResult.cleanup_failure = 'synthetic owned-root removal refusal'
    $cleanupReceipt = New-BhgPassportAcceptanceReceipt -Result $cleanupFailedResult
    Assert-True ($cleanupReceipt.status -eq 'failed' -and $cleanupReceipt.cleanup_status -eq 'failed' -and
        $cleanupReceipt.cleanup_failure -eq 'synthetic owned-root removal refusal') 'A cleanup failure after readback was not retained as a failed outcome.'

    $passedResult = [ordered]@{}
    foreach ($key in $failedResult.Keys) { $passedResult[$key] = $failedResult[$key] }
    $passedResult.status = 'passed'
    $passedResult.failure_stage = ''
    $passedResult.failure = ''
    $successReceipt = New-BhgPassportAcceptanceReceipt -Result $passedResult
    Assert-True ($successReceipt.status -eq 'passed_operator_attested_synthetic_unqualified') 'A fully completed operator-attested run did not receive its scoped pass status.'

    $activeResult = [ordered]@{}
    foreach ($key in $failedResult.Keys) { $activeResult[$key] = $failedResult[$key] }
    $activeResult.status = 'started'
    $activeResult.passport_restart_acceptance.initial_readback_asserted = $false
    $activeResult.passport_restart_acceptance.recovery_readback_asserted = $false
    $activeResult.passport_restart_acceptance.service_stopped_before_restart = $false
    $activeResult.passport_restart_acceptance.service_restarted = $false
    $activeReceipt = New-BhgPassportAcceptanceReceipt -Result $activeResult
    Assert-True ($activeReceipt.status -eq 'in_progress') 'An interrupted started Passport ceremony was incorrectly reported as not started.'

    $repoRoot = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).Path
    foreach ($relativePath in @(
        'scripts/BhgPackagedProductAcceptance.psm1',
        'scripts/test-windows-packaged-product.ps1',
        'scripts/enable-bhg-protected-service.ps1',
        'scripts/test-windows-packaged-passport-restart-preflight.ps1'
    )) {
        $tokens = $null
        $parseErrors = $null
        [System.Management.Automation.Language.Parser]::ParseFile((Join-Path $repoRoot $relativePath), [ref]$tokens, [ref]$parseErrors) | Out-Null
        $parseErrorText = (@($parseErrors | ForEach-Object { $_.Message }) -join '; ')
        Assert-True ($parseErrors.Count -eq 0) "PowerShell parse failed for $($relativePath): $parseErrorText"
    }

    $python = Get-Command python -ErrorAction Stop | Select-Object -First 1
    & $python.Source (Join-Path $PSScriptRoot 'test_owner_ceremony_packaging.py')
    if ($LASTEXITCODE -ne 0) { throw "Owner packaging static regressions failed with exit code $LASTEXITCODE." }

    $preflightArguments = @(
        '-NoProfile',
        '-ExecutionPolicy', 'Bypass',
        '-File', (Join-Path $PSScriptRoot 'test-windows-packaged-passport-restart-preflight.ps1')
    )
    if ($ActualPrivateProductPackagePath -or $ActualPrivateProductPackageSha256 -or $ActualPrivateProductSourceCommit) {
        $preflightArguments += @(
            '-ActualPrivateProductPackagePath', $ActualPrivateProductPackagePath,
            '-ActualPrivateProductPackageSha256', $ActualPrivateProductPackageSha256,
            '-ActualPrivateProductSourceCommit', $ActualPrivateProductSourceCommit
        )
    }
    & (Join-Path $PSHOME 'powershell.exe') @preflightArguments
    if ($LASTEXITCODE -ne 0) { throw "Packaged Passport fail-closed preflight regressions failed with exit code $LASTEXITCODE." }

    Write-Output 'F14 contract checks passed: private-product package binding, acceptance-only rejection, source/hash tamper rejection, and final receipt failure/pass semantics.'
}
finally {
    if (Test-Path -LiteralPath $resolvedTestRoot -PathType Container) {
        Remove-Item -LiteralPath $resolvedTestRoot -Recurse -Force
    }
}
