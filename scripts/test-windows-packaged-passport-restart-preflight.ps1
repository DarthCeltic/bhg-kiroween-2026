[CmdletBinding()]
param(
    [string]$ActualPrivateProductPackagePath = '',
    [string]$ActualPrivateProductPackageSha256 = '',
    [string]$ActualPrivateProductSourceCommit = ''
)

$ErrorActionPreference = 'Stop'
$harnessPath = Join-Path $PSScriptRoot 'test-windows-packaged-product.ps1'
$repoRoot = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).Path
$sourceCommit = ([string](& git -C $repoRoot rev-parse --verify HEAD)).Trim().ToLowerInvariant()
$sourceStatus = @(& git -C $repoRoot status --porcelain=v1 --untracked-files=all)
$sourceWorktreeClean = ($LASTEXITCODE -eq 0 -and $sourceStatus.Count -eq 0)
$testRoot = Join-Path $env:TEMP ('bhg-passport-preflight-test-' + [Guid]::NewGuid().ToString('N'))
[System.IO.Directory]::CreateDirectory($testRoot) | Out-Null

function Assert-BlockedPreflight {
    param(
        [Parameter(Mandatory = $true)][string]$Name,
        [Parameter(Mandatory = $true)][string[]]$Arguments,
        [Parameter(Mandatory = $true)][string]$ExpectedSourceCommit,
        [Parameter(Mandatory = $true)][bool]$SourceWorktreeClean,
        [Parameter(Mandatory = $true)][string]$ExpectedBlocker
    )

    $evidencePath = Join-Path $testRoot $Name
    $command = @(
        '-NoProfile',
        '-ExecutionPolicy', 'Bypass',
        '-File', $harnessPath,
        '-EvidenceDirectory', $evidencePath,
        '-PassportRestartAcceptance'
    ) + $Arguments
    & (Join-Path $PSHOME 'powershell.exe') @command
    if ($LASTEXITCODE -ne 0) {
        throw "The blocked $Name preflight exited $LASTEXITCODE."
    }

    $reportPath = Join-Path $evidencePath 'passport-restart-acceptance.json'
    if (-not (Test-Path -LiteralPath $reportPath -PathType Leaf)) {
        throw "The blocked $Name preflight did not write its report."
    }
    $report = Get-Content -LiteralPath $reportPath -Raw -Encoding utf8 | ConvertFrom-Json
    if ($report.status -ne 'blocked' -or $report.scenario -ne 'F14-packaged-passport-save-stop-restart-readback' -or
        $report.source_commit -ne $sourceCommit -or
        $report.expected_source_commit -ne $ExpectedSourceCommit -or
        $report.source_worktree_clean -ne $SourceWorktreeClean -or
        $report.package_or_service_mutation_started -ne $false -or
        $report.harness_virtual_authenticator_added -ne $false -or
        $report.harness_performed_writes -ne $false -or
        $report.blockers -notcontains $ExpectedBlocker) {
        throw "The $Name preflight report did not preserve its required fail-closed blocker: $($report | ConvertTo-Json -Depth 6 -Compress)"
    }
}

function Invoke-ActualPackagePreflight {
    param(
        [Parameter(Mandatory = $true)][string]$Name,
        [Parameter(Mandatory = $true)][string]$ExpectedPackageSourceCommit,
        [Parameter(Mandatory = $true)][string]$ExpectedBlocker,
        [string]$ExpectedPackageSha256 = ''
    )

    if ([string]::IsNullOrWhiteSpace($ExpectedPackageSha256)) { $ExpectedPackageSha256 = $ActualPrivateProductPackageSha256 }
    $evidencePath = Join-Path $testRoot $Name
    $arguments = @(
        '-NoProfile',
        '-ExecutionPolicy', 'Bypass',
        '-File', $harnessPath,
        '-EvidenceDirectory', $evidencePath,
        '-ExpectedSourceCommit', $sourceCommit,
        '-ExpectedPrivateProductSourceCommit', $ExpectedPackageSourceCommit,
        '-PrivateProductPackagePath', $ActualPrivateProductPackagePath,
        '-ExpectedPrivateProductPackageSha256', $ExpectedPackageSha256,
        '-PassportRestartAcceptance'
    )
    & (Join-Path $PSHOME 'powershell.exe') @arguments
    if ($LASTEXITCODE -ne 0) {
        throw "The actual-package $Name preflight exited $LASTEXITCODE."
    }

    $reportPath = Join-Path $evidencePath 'passport-restart-acceptance.json'
    if (-not (Test-Path -LiteralPath $reportPath -PathType Leaf)) {
        throw "The actual-package $Name preflight did not write its report."
    }
    $report = Get-Content -LiteralPath $reportPath -Raw -Encoding utf8 | ConvertFrom-Json
    if ($report.status -ne 'blocked' -or
        $report.source_commit -ne $sourceCommit -or
        $report.expected_source_commit -ne $sourceCommit -or
        $report.expected_private_product_source_commit -ne $ExpectedPackageSourceCommit -or
        $report.source_worktree_clean -ne $sourceWorktreeClean -or
        $report.package_or_service_mutation_started -ne $false -or
        $report.harness_virtual_authenticator_added -ne $false -or
        $report.harness_performed_writes -ne $false) {
        throw "The actual-package $Name report did not preserve the expected blocked result: $($report | ConvertTo-Json -Depth 6 -Compress)"
    }

    $expectedBlockerPresent = if ($ExpectedBlocker.EndsWith('*')) {
        @($report.blockers | Where-Object { $_ -like $ExpectedBlocker }).Count -gt 0
    }
    else {
        $report.blockers -contains $ExpectedBlocker
    }
    if (-not $expectedBlockerPresent) {
        throw "The actual-package $Name report omitted blocker '$ExpectedBlocker': $($report | ConvertTo-Json -Depth 6 -Compress)"
    }

    if ($Name -eq 'distinct-source-pins-valid-package') {
        $approvedPaths = @(
            'scripts/BhgPackagedProductAcceptance.psm1',
            'scripts/enable-bhg-protected-service.ps1',
            'scripts/test-windows-packaged-passport-restart-preflight.ps1',
            'scripts/test-windows-packaged-product-contract.ps1',
            'scripts/test-windows-packaged-product.ps1',
            'scripts/test_owner_ceremony_packaging.py'
        )
        if ($report.package_source_commit -ne $ExpectedPackageSourceCommit -or
            $report.package_source_sha256 -ne $ActualPrivateProductPackageSha256.ToLowerInvariant() -or
            $report.expected_private_product_package_sha256 -ne $ActualPrivateProductPackageSha256.ToLowerInvariant() -or
            $report.private_product_source_delta_status -ne 'verified' -or
            @($report.private_product_source_delta_unapproved_paths).Count -ne 0 -or
            @($report.private_product_source_delta_paths | Where-Object { $_ -notin $approvedPaths }).Count -ne 0 -or
            $report.blockers -contains 'source_commit_mismatch' -or
            $report.blockers -contains 'private_product_package_sha256_mismatch' -or
            @($report.blockers | Where-Object { $_ -like 'private_product_package_rejected:*' }).Count -ne 0) {
            throw "The harness/package pin split did not accept the exact package independently: $($report | ConvertTo-Json -Depth 6 -Compress)"
        }

        $receiptBeforeRetry = (Get-FileHash -LiteralPath $reportPath -Algorithm SHA256).Hash
        $savedErrorActionPreference = $ErrorActionPreference
        try {
            $ErrorActionPreference = 'Continue'
            $retryOutput = & (Join-Path $PSHOME 'powershell.exe') @arguments 2>&1
            $retryExitCode = $LASTEXITCODE
        }
        finally {
            $ErrorActionPreference = $savedErrorActionPreference
        }
        $receiptAfterRetry = (Get-FileHash -LiteralPath $reportPath -Algorithm SHA256).Hash
        if ($retryExitCode -eq 0 -or $receiptAfterRetry -ne $receiptBeforeRetry) {
            throw "Retrying the same F14 EvidenceDirectory must refuse without changing its first receipt (exit=$retryExitCode). Output: $($retryOutput -join ' ')"
        }
    }
    elseif ($Name -eq 'distinct-source-pins-wrong-package-source') {
        if ($report.package_source_commit -ne '' -or
            @($report.blockers | Where-Object { $_ -like 'private_product_package_rejected:*' }).Count -eq 0) {
            throw "The wrong embedded package source pin was not rejected: $($report | ConvertTo-Json -Depth 6 -Compress)"
        }
    }
    else {
        if ($report.package_source_commit -ne $ActualPrivateProductSourceCommit.ToLowerInvariant() -or
            $report.expected_private_product_package_sha256 -ne $ExpectedPackageSha256.ToLowerInvariant() -or
            $report.package_source_sha256 -ne $ActualPrivateProductPackageSha256.ToLowerInvariant() -or
            $report.blockers -notcontains 'private_product_package_sha256_mismatch' -or
            @($report.blockers | Where-Object { $_ -like 'private_product_package_rejected:*' }).Count -ne 0) {
            throw "The wrong MSIX digest pin was not rejected independently: $($report | ConvertTo-Json -Depth 6 -Compress)"
        }
    }
}

try {
    Assert-BlockedPreflight -Name 'missing-host-authorization' -Arguments @('-ExpectedSourceCommit', $sourceCommit, '-OwnerAvailableForRealCeremony') -ExpectedSourceCommit $sourceCommit -SourceWorktreeClean $sourceWorktreeClean -ExpectedBlocker 'authorized_disposable_windows_host_not_confirmed'
    Assert-BlockedPreflight -Name 'missing-real-ceremony' -Arguments @('-ExpectedSourceCommit', $sourceCommit, '-AuthorizedDisposableWindowsHost') -ExpectedSourceCommit $sourceCommit -SourceWorktreeClean $sourceWorktreeClean -ExpectedBlocker 'real_owner_hello_or_fido_ceremony_unavailable'
    Assert-BlockedPreflight -Name 'source-commit-mismatch' -Arguments @('-ExpectedSourceCommit', ('0' * 40), '-AuthorizedDisposableWindowsHost', '-OwnerAvailableForRealCeremony') -ExpectedSourceCommit ('0' * 40) -SourceWorktreeClean $sourceWorktreeClean -ExpectedBlocker 'source_commit_mismatch'
    Assert-BlockedPreflight -Name 'missing-package-pin' -Arguments @('-ExpectedSourceCommit', $sourceCommit, '-AuthorizedDisposableWindowsHost', '-OwnerAvailableForRealCeremony') -ExpectedSourceCommit $sourceCommit -SourceWorktreeClean $sourceWorktreeClean -ExpectedBlocker 'hash_pinned_private_product_package_path_required'
    if ($ActualPrivateProductPackagePath -or $ActualPrivateProductPackageSha256 -or $ActualPrivateProductSourceCommit) {
        if ([string]::IsNullOrWhiteSpace($ActualPrivateProductPackagePath) -or
            $ActualPrivateProductPackageSha256 -notmatch '^[0-9a-fA-F]{64}$' -or
            $ActualPrivateProductSourceCommit -notmatch '^[0-9a-fA-F]{40}$') {
            throw 'The optional actual-package preflight requires a path, full SHA-256, and full embedded source commit.'
        }
        Invoke-ActualPackagePreflight -Name 'distinct-source-pins-valid-package' -ExpectedPackageSourceCommit $ActualPrivateProductSourceCommit.ToLowerInvariant() -ExpectedBlocker 'authorized_disposable_windows_host_not_confirmed'
        Invoke-ActualPackagePreflight -Name 'distinct-source-pins-wrong-package-source' -ExpectedPackageSourceCommit ('0' * 40) -ExpectedBlocker 'private_product_package_rejected:*'
        Invoke-ActualPackagePreflight -Name 'distinct-source-pins-wrong-package-hash' -ExpectedPackageSourceCommit $ActualPrivateProductSourceCommit.ToLowerInvariant() -ExpectedBlocker 'private_product_package_sha256_mismatch' -ExpectedPackageSha256 ('0' * 64)
    }
    Write-Output 'Packaged Passport preflight: exact source revision is recorded; host, ceremony, source-mismatch, and missing package-pin cases block before package/service mutation.'
}
finally {
    $resolvedTemp = [System.IO.Path]::GetFullPath($env:TEMP).TrimEnd('\') + '\'
    $resolvedTestRoot = [System.IO.Path]::GetFullPath($testRoot)
    if ($resolvedTestRoot.StartsWith($resolvedTemp, [System.StringComparison]::OrdinalIgnoreCase) -and
        (Split-Path -Leaf $resolvedTestRoot).StartsWith('bhg-passport-preflight-test-', [System.StringComparison]::OrdinalIgnoreCase) -and
        (Test-Path -LiteralPath $resolvedTestRoot)) {
        Remove-Item -LiteralPath $resolvedTestRoot -Recurse -Force
    }
}
