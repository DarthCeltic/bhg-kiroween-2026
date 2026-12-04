[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [ValidatePattern('^[0-9a-f]{40}$')]
    [string]$ExpectedRevision,

    [Parameter(Mandatory = $true)]
    [ValidateRange(12, 4096)]
    [double]$ExpectedCUseGiB
)

$ErrorActionPreference = 'Stop'
$repoRoot = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).Path
. (Join-Path $PSScriptRoot 'BhgBuildEnvironment.ps1')

$reportRoot = $null
$transcriptPath = $null
$transcriptStarted = $false
$pushedLocation = $false
$reportDirectorySafe = $false
$exitCode = 1
$script:combinedResults = New-Object System.Collections.Generic.List[object]
$script:combinedReportRoot = $null

$expectedStages = @(
    'go-module-diff',
    'p0-candidate-integrity',
    'go-all-packages',
    'owner-workflow-recovery',
    'synthetic-source-and-unknown-recovery',
    'synthetic-amendment-invalidation',
    'synthetic-webauthn-approval',
    'mcp-stdio-integration',
    'windows-appcontainer-package-integration',
    'go-vet',
    'go-build',
    'npm-ci',
    'commitments-ui-tests',
    'continuity-ui-tests',
    'embedded-ui-build',
    'text-integrity',
    'text-integrity-unit-tests'
)

$sensitiveEnvironmentVariables = @(
    'BHG_PAYPAL_ENV', 'BHG_PAYPAL_CLIENT_ID', 'BHG_PAYPAL_CLIENT_SECRET',
    'BHG_PAYPAL_REDIRECT_URI', 'BHG_PAYPAL_SANDBOX_OAUTH_PROBE',
    'PAYPAL_CLIENT_ID', 'PAYPAL_CLIENT_SECRET', 'OPENAI_API_KEY', 'ANTHROPIC_API_KEY',
    'NEBIUS_API_KEY', 'AWS_ACCESS_KEY_ID', 'AWS_SECRET_ACCESS_KEY',
    'AWS_SHARED_CREDENTIALS_FILE', 'BHG_RESEARCH_COMMAND_TOKEN_FILE',
    'BHG_RESEARCH_READ_URL', 'BHG_RESEARCH_PLAN_URL'
)
$evidenceVariables = @(
    'BHG_OWNER_WORKFLOW_REVISION', 'BHG_OWNER_WORKFLOW_EVIDENCE',
    'BHG_SYNTHETIC_INTEGRATION_REVISION', 'BHG_SYNTHETIC_INTEGRATION_EVIDENCE',
    'BHG_SYNTHETIC_UNKNOWN_INTEGRATION_EVIDENCE', 'BHG_SYNTHETIC_AMENDMENT_REVISION',
    'BHG_SYNTHETIC_AMENDMENT_EVIDENCE', 'BHG_SYNTHETIC_DRAFT_APPROVAL_EVIDENCE',
    'BHG_SYNTHETIC_DRAFT_APPROVAL_REVISION'
)
$environmentToRestore = @{}

function Get-GitRevision {
    param([Parameter(Mandatory = $true)][string]$Path)
    $value = (& git.exe -C $Path rev-parse HEAD).Trim()
    if ($LASTEXITCODE -ne 0) {
        throw 'Could not read the candidate Git revision.'
    }
    return $value
}

function Get-GitStatus {
    param([Parameter(Mandatory = $true)][string]$Path)
    $value = @(git.exe -C $Path status --porcelain=v1 --untracked-files=all)
    if ($LASTEXITCODE -ne 0) {
        throw 'Could not read the candidate Git status.'
    }
    return ,$value
}

function Write-CombinedSummary {
    param(
        [Parameter(Mandatory = $true)][string]$Root,
        [Parameter(Mandatory = $true)][string]$CandidateRevision,
        [Parameter(Mandatory = $true)][string]$EndRevision,
        [Parameter(Mandatory = $true)][bool]$StartClean,
        [Parameter(Mandatory = $true)][bool]$EndClean,
        [Parameter(Mandatory = $true)][bool]$Complete,
        [Parameter(Mandatory = $true)][AllowEmptyCollection()][string[]]$EndStatus,
        [string]$PreflightFailure = ''
    )
    $actualNames = @($script:combinedResults | ForEach-Object { $_.name })
    $stageNamesMatch = $actualNames.Count -eq $expectedStages.Count -and
        [string]::Join('|', $actualNames) -ceq [string]::Join('|', $expectedStages)
    $failed = @($script:combinedResults | Where-Object { $_.exit_code -ne 0 })
    $failedCount = [int]$failed.Count
    $packageAuthorized = $StartClean -and $EndClean -and $Complete -and $stageNamesMatch -and
        $CandidateRevision -eq $ExpectedRevision -and $EndRevision -eq $ExpectedRevision -and
        $failedCount -eq 0

    $summary = [ordered]@{
        schema_version = 'bhg.combined-suite.v1'
        candidate_revision = $CandidateRevision
        end_revision = $EndRevision
        start_clean = [bool]$StartClean
        end_clean = [bool]$EndClean
        end_status = @($EndStatus)
        complete = [bool]$Complete
        expected_stages = @($expectedStages)
        stages = @($script:combinedResults.ToArray())
        failed_stage_count = $failedCount
        package_authorized = [bool]$packageAuthorized
        skipped_host_only = @('Disposable-runner-only LocalService service-SID installation probe was not run on the physical owner PC.')
        provider_calls = 0
        provider_writes = 0
        environment_variables_cleared_in_test_process = @($sensitiveEnvironmentVariables)
        completed_utc = [DateTime]::UtcNow.ToString('o')
    }
    if ($PreflightFailure) {
        $summary.preflight_failure = $PreflightFailure
    }

    $summaryPath = Join-Path $Root 'combined-summary.json'
    if (Test-Path -LiteralPath $summaryPath -PathType Leaf) {
        throw "Refusing to overwrite combined summary: $summaryPath"
    }
    $temporarySummaryPath = Join-Path $Root 'combined-summary.json.tmp'
    $json = ConvertTo-Json -InputObject $summary -Depth 8
    $utf8 = New-Object System.Text.UTF8Encoding($false)
    [System.IO.File]::WriteAllText($temporarySummaryPath, $json, $utf8)
    Move-Item -LiteralPath $temporarySummaryPath -Destination $summaryPath
    Write-Host "Combined summary: $summaryPath"
    Write-Host "Stages=$($script:combinedResults.Count)/$($expectedStages.Count); failed=$failedCount; complete=$Complete; package_authorized=$packageAuthorized"
    return [bool]$packageAuthorized
}

function Invoke-CombinedStage {
    param([Parameter(Mandatory = $true)]$Stage)

    $logPath = Join-Path $script:combinedReportRoot ($Stage.Name + '.log')
    Write-Output "===== $($Stage.Name) ====="
    $status = 1
    try {
        $global:LASTEXITCODE = 0
        $action = $Stage.Action
        $priorErrorActionPreference = $ErrorActionPreference
        try {
            # Windows PowerShell 5.1 promotes native stderr to error records. Keep
            # ordinary compiler/test/build diagnostics in the stage log; use the
            # native exit code, not stderr presence, to decide stage success.
            $ErrorActionPreference = 'Continue'
            & $action *> $logPath
            $commandSucceeded = $?
            $nativeExitCode = [int]$global:LASTEXITCODE
        }
        finally {
            $ErrorActionPreference = $priorErrorActionPreference
        }
        if ($nativeExitCode -ne 0) {
            $status = $nativeExitCode
        }
        elseif (-not $commandSucceeded) {
            $status = 1
        }
        else {
            $status = 0
        }
    }
    catch {
        $_ | Out-String | Add-Content -LiteralPath $logPath -Encoding utf8
        $status = 1
    }

    if (-not (Test-Path -LiteralPath $logPath -PathType Leaf)) {
        [System.IO.File]::WriteAllText($logPath, '', [System.Text.UTF8Encoding]::new($false))
    }
    $requiredPassSymbols = @()
    $requiredProperty = $Stage.PSObject.Properties['RequiredPassSymbols']
    if ($null -ne $requiredProperty -and $null -ne $requiredProperty.Value) {
        $requiredPassSymbols = @($requiredProperty.Value)
    }
    $passedRequiredSymbols = @()
    $missingRequiredSymbols = @()
    $skippedRequiredSymbols = @()
    foreach ($testName in $requiredPassSymbols) {
        $passPattern = '^--- PASS: ' + [regex]::Escape([string]$testName) + '(\s|$)'
        $skipPattern = '^--- SKIP: ' + [regex]::Escape([string]$testName) + '(\s|$)'
        $hasPass = [bool](Select-String -LiteralPath $logPath -Pattern $passPattern -Quiet)
        $hasSkip = [bool](Select-String -LiteralPath $logPath -Pattern $skipPattern -Quiet)
        if ($hasPass -and -not $hasSkip) {
            $passedRequiredSymbols += [string]$testName
        }
        else {
            if (-not $hasPass) { $missingRequiredSymbols += [string]$testName }
            if ($hasSkip) { $skippedRequiredSymbols += [string]$testName }
            Add-Content -LiteralPath $logPath -Value "Required test $testName did not emit an explicit PASS result."
            $status = 1
        }
    }
    Get-Content -LiteralPath $logPath | ForEach-Object { Write-Output $_ }
    $script:combinedResults.Add([pscustomobject]@{
        name = $Stage.Name
        exit_code = [int]$status
        log = $logPath
        command = $Stage.Command
        required_pass_symbols = @($requiredPassSymbols)
        required_passed_symbols = @($passedRequiredSymbols)
        required_missing_symbols = @($missingRequiredSymbols)
        required_skipped_symbols = @($skippedRequiredSymbols)
    })
    Write-Output "===== $($Stage.Name) exit=$status ====="
}

try {
    # Invoke this script through scripts/bhg-build.ps1 with JobName combined-suite,
    # ExpectedCUseGiB 12, and NoWait. The 12 GiB floor is from retained suite receipts.
    if ($env:BHG_BUILD_SCOPE_ACTIVE -ne '1') {
        throw 'Run the combined suite through scripts/bhg-build.ps1; no guarded reservation is active.'
    }
    $settings = Get-BhgBuildSettings
    $liveReservations = @(Get-BhgLiveReservations -Reservations (Read-BhgReservations -Settings $settings))
    $matchingReservation = @($liveReservations | Where-Object {
        $_.RunId -eq $env:BHG_BUILD_RUN_ID -and
        $_.JobName -eq 'combined-suite' -and
        [double]$_.ExpectedCUseGiB -ge $ExpectedCUseGiB -and
        $_.Owner -ieq $settings.Owner
    }) | Select-Object -First 1
    if ($null -eq $matchingReservation) {
        throw 'BHG build-scope variables do not match a live combined-suite reservation with the required C: estimate.'
    }

    $buildRoot = [System.IO.Path]::GetFullPath([string]$env:BHG_BUILD_ROOT).TrimEnd('\')
    $reportRoot = [System.IO.Path]::GetFullPath([string]$env:BHG_BUILD_OUTPUT_DIR).TrimEnd('\')
    if ([string]::IsNullOrWhiteSpace($buildRoot) -or [string]::IsNullOrWhiteSpace($reportRoot)) {
        throw 'The guarded T: build root and output directory are required.'
    }
    $buildRootPrefix = $buildRoot + '\'
    if (-not $reportRoot.StartsWith($buildRootPrefix, [System.StringComparison]::OrdinalIgnoreCase)) {
        throw 'Combined-suite logs and outputs must remain inside the configured private build root.'
    }
    $systemDriveRoot = [System.IO.Path]::GetPathRoot(($env:SystemDrive.TrimEnd('\') + '\'))
    $buildDriveRoot = [System.IO.Path]::GetPathRoot($buildRoot + '\')
    if ($buildDriveRoot -ieq $systemDriveRoot) {
        throw 'The configured private build root is on the system drive; combined-suite outputs must use the private non-system volume.'
    }
    if (-not (Test-Path -LiteralPath $reportRoot -PathType Container)) {
        New-Item -ItemType Directory -Path $reportRoot -Force | Out-Null
    }
    elseif (@(Get-ChildItem -LiteralPath $reportRoot -Force).Count -ne 0) {
        throw "Refusing to reuse combined-suite output directory with prior files: $reportRoot"
    }
    $reportDirectorySafe = $true
    $script:combinedReportRoot = $reportRoot
    $transcriptPath = Join-Path $reportRoot 'combined-transcript.txt'

    $initialRevision = Get-GitRevision -Path $repoRoot
    $initialStatus = Get-GitStatus -Path $repoRoot
    if ($initialRevision -ne $ExpectedRevision) {
        $failure = "Candidate revision $initialRevision does not match expected revision $ExpectedRevision. No stage ran."
        [System.IO.File]::WriteAllText((Join-Path $reportRoot 'preflight-failure.txt'), $failure, [System.Text.UTF8Encoding]::new($false))
        $null = Write-CombinedSummary -Root $reportRoot -CandidateRevision $initialRevision -EndRevision $initialRevision -StartClean ($initialStatus.Count -eq 0) -EndClean ($initialStatus.Count -eq 0) -Complete $false -EndStatus $initialStatus -PreflightFailure $failure
        throw $failure
    }
    if ($initialStatus.Count -ne 0) {
        $failure = 'Repository was not clean before the combined suite. No stage ran.'
        [System.IO.File]::WriteAllText((Join-Path $reportRoot 'preflight-failure.txt'), $failure, [System.Text.UTF8Encoding]::new($false))
        $null = Write-CombinedSummary -Root $reportRoot -CandidateRevision $initialRevision -EndRevision $initialRevision -StartClean $false -EndClean $false -Complete $false -EndStatus $initialStatus -PreflightFailure $failure
        throw $failure
    }

    $targetSymbols = @(
        @{ Path = 'cmd/bhg/owner_workflow_integration_test.go'; Name = 'TestServiceRuntimeCompletesAndRecoversProtectedSyntheticAction' },
        @{ Path = 'internal/experience/api/synthetic_prechallenge_integration_test.go'; Name = 'TestSyntheticSourceDraftReviewPersistsAcrossLedgerReopen' },
        @{ Path = 'internal/experience/api/synthetic_source_to_result_integration_test.go'; Name = 'TestSyntheticSourceToResultWorkflowPersistsAndRecovers' },
        @{ Path = 'internal/experience/api/synthetic_unknown_recovery_integration_test.go'; Name = 'TestSyntheticSourceToUnknownRecoveryAfterRestart' },
        @{ Path = 'internal/execution/watch_corrected_draft_unknown_integration_test.go'; Name = 'TestSyntheticFaultInjection_WatchAmendmentCorrectedDraftLostReplyRecovery' },
        @{ Path = 'internal/experience/api/synthetic_approval_invalidation_integration_test.go'; Name = 'TestSyntheticApprovedDraftIsInvalidatedByAmendmentBeforeFreshResult' },
        @{ Path = 'internal/execution/paypal_amendment_provider_boundary_test.go'; Name = 'TestSyntheticV1FourHundredApprovalIsRefusedBeforeTransportAfterV2NinetyRateAmendment' },
        @{ Path = 'internal/execution/paypal_qualification_evidence_test.go'; Name = 'TestPayPalQualificationEvidenceBlocksMissingStaleMismatchedAndUnknown' },
        @{ Path = 'internal/execution/paypal_qualification_evidence_test.go'; Name = 'TestPayPalQualificationEvidenceRequiresCreateAndSameIDReadback' },
        @{ Path = 'internal/execution/paypal_qualification_evidence_test.go'; Name = 'TestListRunsUnreadableNewerReportBlocksOlderCandidate' },
        @{ Path = 'internal/execution/paypal_qualification_evidence_test.go'; Name = 'TestPayPalDraftQualificationGuardFailsClosedBeforeTransport' },
        @{ Path = 'internal/execution/paypal_qualification_test.go'; Name = 'TestPayPalSandboxQualificationRunsBoundedBaselineAndKeepsReceiptRedacted' },
        @{ Path = 'internal/execution/draft_ledger_test.go'; Name = 'TestQualificationBlockPreservesApprovalAndDoesNotReplayAfterReopen' },
        @{ Path = 'internal/execution/draft_ledger_test.go'; Name = 'TestQualificationBlockOutcomePersistenceFailureIsReturned' },
        @{ Path = 'internal/execution/paypal_composite_seller_binding_test.go'; Name = 'TestPayPalFirstPartyCompositeSellerBindingIsOperationScopedAndFailsClosed' },
        @{ Path = 'internal/execution/paypal_client_test.go'; Name = 'TestPayPalCreateTopLevelHrefResponseUsesExactReadbackContract' },
        @{ Path = 'internal/execution/paypal_client_test.go'; Name = 'TestPayPalCreateLinkOnlyRejectsMalformedOrAmbiguousSelfLinksWithoutRetry' },
        @{ Path = 'internal/experience/api/draft_approval_api_test.go'; Name = 'TestSyntheticDraftApprovalRequiresExactConfirmationBeforeReadingDraft' },
        @{ Path = 'internal/experience/api/draft_approval_readiness_api_test.go'; Name = 'TestExactActionApprovalReadinessAPIIsOperationBoundAndReadOnly' },
        @{ Path = 'internal/experience/api/draft_approval_readiness_api_test.go'; Name = 'TestExactActionApprovalReadinessAPIRequiresOwnerAuthorizationBeforeReading' },
        @{ Path = 'internal/learning/ollama_test.go'; Name = 'TestRecurringDateStartMarkerAndStalePriorDate' },
        @{ Path = 'internal/experience/api/synthetic_prechallenge_integration_test.go'; Name = 'TestSyntheticDraftApprovalStopsBeforeChallengeWithoutFourQualifiedPrerequisites' },
        @{ Path = 'internal/experience/api/synthetic_draft_approval_ownerauth_integration_test.go'; Name = 'TestSyntheticDraftApprovalUsesServiceWebAuthnManager' },
        @{ Path = 'cmd/bhg/mcp_command_integration_test.go'; Name = 'TestMCPCommandStdioIntegration' }
    )
    foreach ($target in $targetSymbols) {
        $sourcePath = Join-Path $repoRoot $target.Path
        if (-not (Test-Path -LiteralPath $sourcePath -PathType Leaf) -or
            -not (Select-String -Path $sourcePath -Pattern ("^func\s+" + [regex]::Escape($target.Name) + "\s*\(") -Quiet)) {
            throw "Exact targeted Go test symbol is missing: $($target.Name) in $($target.Path)"
        }
    }

    foreach ($name in @($sensitiveEnvironmentVariables) + @($evidenceVariables)) {
        $environmentToRestore[$name] = [Environment]::GetEnvironmentVariable($name, 'Process')
    }
    foreach ($name in $sensitiveEnvironmentVariables) {
        [Environment]::SetEnvironmentVariable($name, $null, 'Process')
    }
    $env:BHG_OWNER_WORKFLOW_REVISION = $ExpectedRevision
    $env:BHG_OWNER_WORKFLOW_EVIDENCE = Join-Path $reportRoot 'owner-workflow-recovery.json'
    $env:BHG_SYNTHETIC_INTEGRATION_REVISION = $ExpectedRevision
    $env:BHG_SYNTHETIC_INTEGRATION_EVIDENCE = Join-Path $reportRoot 'synthetic-source-to-result.json'
    $env:BHG_SYNTHETIC_UNKNOWN_INTEGRATION_EVIDENCE = Join-Path $reportRoot 'synthetic-unknown-recovery.json'
    $env:BHG_SYNTHETIC_AMENDMENT_REVISION = $ExpectedRevision
    $env:BHG_SYNTHETIC_AMENDMENT_EVIDENCE = Join-Path $reportRoot 'synthetic-amendment-invalidation.json'
    $env:BHG_SYNTHETIC_DRAFT_APPROVAL_EVIDENCE = Join-Path $reportRoot 'synthetic-draft-owner-approval.json'
    $env:BHG_SYNTHETIC_DRAFT_APPROVAL_REVISION = $ExpectedRevision

    Start-Transcript -Path $transcriptPath -Force | Out-Null
    $transcriptStarted = $true
    Push-Location -LiteralPath $repoRoot
    $pushedLocation = $true

    $stages = @(
        [pscustomobject]@{ Name = 'go-module-diff'; Command = 'go.exe mod tidy -diff'; Action = { & go.exe mod tidy -diff } },
        [pscustomobject]@{ Name = 'p0-candidate-integrity'; Command = 'npm.cmd run check:p0-review'; Action = { & npm.cmd run check:p0-review } },
        [pscustomobject]@{ Name = 'go-all-packages'; Command = 'go.exe test -p 1 -parallel 1 -count=1 -timeout 600s ./...'; Action = { & go.exe test -p 1 -parallel 1 -count=1 -timeout 600s ./... } },
        [pscustomobject]@{ Name = 'owner-workflow-recovery'; Command = 'go.exe test -count=1 -timeout 60s -run ^TestServiceRuntimeCompletesAndRecoversProtectedSyntheticAction$ -v ./cmd/bhg'; RequiredPassSymbols = @('TestServiceRuntimeCompletesAndRecoversProtectedSyntheticAction'); Action = { & go.exe test -count=1 -timeout 60s -run '^TestServiceRuntimeCompletesAndRecoversProtectedSyntheticAction$' -v ./cmd/bhg } },
        [pscustomobject]@{ Name = 'synthetic-source-and-unknown-recovery'; Command = 'go.exe test -tags=bhg_synthetic_integration -count=1 -timeout 300s -run ^(TestSyntheticSourceDraftReviewPersistsAcrossLedgerReopen|TestSyntheticSourceToResultWorkflowPersistsAndRecovers|TestSyntheticSourceToUnknownRecoveryAfterRestart|TestSyntheticFaultInjection_WatchAmendmentCorrectedDraftLostReplyRecovery)$ -v ./internal/experience/api ./internal/execution'; RequiredPassSymbols = @('TestSyntheticSourceDraftReviewPersistsAcrossLedgerReopen','TestSyntheticSourceToResultWorkflowPersistsAndRecovers','TestSyntheticSourceToUnknownRecoveryAfterRestart','TestSyntheticFaultInjection_WatchAmendmentCorrectedDraftLostReplyRecovery'); Action = { & go.exe test -tags=bhg_synthetic_integration -count=1 -timeout 300s -run '^(TestSyntheticSourceDraftReviewPersistsAcrossLedgerReopen|TestSyntheticSourceToResultWorkflowPersistsAndRecovers|TestSyntheticSourceToUnknownRecoveryAfterRestart|TestSyntheticFaultInjection_WatchAmendmentCorrectedDraftLostReplyRecovery)$' -v ./internal/experience/api ./internal/execution } },
        [pscustomobject]@{ Name = 'synthetic-amendment-invalidation'; Command = 'go.exe test -tags=bhg_synthetic_integration -count=1 -timeout 360s -run ^(TestSyntheticApprovedDraftIsInvalidatedByAmendmentBeforeFreshResult|TestSyntheticV1FourHundredApprovalIsRefusedBeforeTransportAfterV2NinetyRateAmendment|TestPayPalQualificationEvidenceBlocksMissingStaleMismatchedAndUnknown|TestPayPalQualificationEvidenceRequiresCreateAndSameIDReadback|TestListRunsUnreadableNewerReportBlocksOlderCandidate|TestPayPalDraftQualificationGuardFailsClosedBeforeTransport|TestPayPalSandboxQualificationRunsBoundedBaselineAndKeepsReceiptRedacted|TestQualificationBlockPreservesApprovalAndDoesNotReplayAfterReopen|TestQualificationBlockOutcomePersistenceFailureIsReturned|TestPayPalFirstPartyCompositeSellerBindingIsOperationScopedAndFailsClosed|TestPayPalCreateTopLevelHrefResponseUsesExactReadbackContract|TestPayPalCreateLinkOnlyRejectsMalformedOrAmbiguousSelfLinksWithoutRetry|TestSyntheticDraftApprovalRequiresExactConfirmationBeforeReadingDraft|TestExactActionApprovalReadinessAPIIsOperationBoundAndReadOnly|TestExactActionApprovalReadinessAPIRequiresOwnerAuthorizationBeforeReading|TestRecurringDateStartMarkerAndStalePriorDate)$ -v ./internal/experience/api ./internal/execution ./internal/learning'; RequiredPassSymbols = @('TestSyntheticApprovedDraftIsInvalidatedByAmendmentBeforeFreshResult','TestSyntheticV1FourHundredApprovalIsRefusedBeforeTransportAfterV2NinetyRateAmendment','TestPayPalQualificationEvidenceBlocksMissingStaleMismatchedAndUnknown','TestPayPalQualificationEvidenceRequiresCreateAndSameIDReadback','TestListRunsUnreadableNewerReportBlocksOlderCandidate','TestPayPalDraftQualificationGuardFailsClosedBeforeTransport','TestPayPalSandboxQualificationRunsBoundedBaselineAndKeepsReceiptRedacted','TestQualificationBlockPreservesApprovalAndDoesNotReplayAfterReopen','TestQualificationBlockOutcomePersistenceFailureIsReturned','TestPayPalFirstPartyCompositeSellerBindingIsOperationScopedAndFailsClosed','TestPayPalCreateTopLevelHrefResponseUsesExactReadbackContract','TestPayPalCreateLinkOnlyRejectsMalformedOrAmbiguousSelfLinksWithoutRetry','TestSyntheticDraftApprovalRequiresExactConfirmationBeforeReadingDraft','TestExactActionApprovalReadinessAPIIsOperationBoundAndReadOnly','TestExactActionApprovalReadinessAPIRequiresOwnerAuthorizationBeforeReading','TestRecurringDateStartMarkerAndStalePriorDate'); Action = { & go.exe test -tags=bhg_synthetic_integration -count=1 -timeout 360s -run '^(TestSyntheticApprovedDraftIsInvalidatedByAmendmentBeforeFreshResult|TestSyntheticV1FourHundredApprovalIsRefusedBeforeTransportAfterV2NinetyRateAmendment|TestPayPalQualificationEvidenceBlocksMissingStaleMismatchedAndUnknown|TestPayPalQualificationEvidenceRequiresCreateAndSameIDReadback|TestListRunsUnreadableNewerReportBlocksOlderCandidate|TestPayPalDraftQualificationGuardFailsClosedBeforeTransport|TestPayPalSandboxQualificationRunsBoundedBaselineAndKeepsReceiptRedacted|TestQualificationBlockPreservesApprovalAndDoesNotReplayAfterReopen|TestQualificationBlockOutcomePersistenceFailureIsReturned|TestPayPalFirstPartyCompositeSellerBindingIsOperationScopedAndFailsClosed|TestPayPalCreateTopLevelHrefResponseUsesExactReadbackContract|TestPayPalCreateLinkOnlyRejectsMalformedOrAmbiguousSelfLinksWithoutRetry|TestSyntheticDraftApprovalRequiresExactConfirmationBeforeReadingDraft|TestExactActionApprovalReadinessAPIIsOperationBoundAndReadOnly|TestExactActionApprovalReadinessAPIRequiresOwnerAuthorizationBeforeReading|TestRecurringDateStartMarkerAndStalePriorDate)$' -v ./internal/experience/api ./internal/execution ./internal/learning } },
        [pscustomobject]@{ Name = 'synthetic-webauthn-approval'; Command = 'go.exe test -tags=bhg_synthetic_integration -count=1 -timeout 180s -run ^(TestSyntheticDraftApprovalStopsBeforeChallengeWithoutFourQualifiedPrerequisites|TestSyntheticDraftApprovalUsesServiceWebAuthnManager)$ -v ./internal/experience/api'; RequiredPassSymbols = @('TestSyntheticDraftApprovalStopsBeforeChallengeWithoutFourQualifiedPrerequisites','TestSyntheticDraftApprovalUsesServiceWebAuthnManager'); Action = { & go.exe test -tags=bhg_synthetic_integration -count=1 -timeout 180s -run '^(TestSyntheticDraftApprovalStopsBeforeChallengeWithoutFourQualifiedPrerequisites|TestSyntheticDraftApprovalUsesServiceWebAuthnManager)$' -v ./internal/experience/api } },
        [pscustomobject]@{ Name = 'mcp-stdio-integration'; Command = 'go.exe test -tags=integration -count=1 -timeout 120s -run ^TestMCPCommandStdioIntegration$ -v ./cmd/bhg'; RequiredPassSymbols = @('TestMCPCommandStdioIntegration'); Action = { & go.exe test -tags=integration -count=1 -timeout 120s -run '^TestMCPCommandStdioIntegration$' -v ./cmd/bhg } },
        [pscustomobject]@{ Name = 'windows-appcontainer-package-integration'; Command = 'powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/test-windows-isolation-package.ps1'; Action = { & powershell.exe -NoProfile -ExecutionPolicy Bypass -File (Join-Path $repoRoot 'scripts/test-windows-isolation-package.ps1') } },
        [pscustomobject]@{ Name = 'go-vet'; Command = 'go.exe vet ./...'; Action = { & go.exe vet ./... } },
        [pscustomobject]@{ Name = 'go-build'; Command = 'go.exe build -buildvcs=false ./...'; Action = { & go.exe build -buildvcs=false ./... } },
        [pscustomobject]@{ Name = 'npm-ci'; Command = 'npm.cmd ci'; Action = { & npm.cmd ci } },
        [pscustomobject]@{ Name = 'commitments-ui-tests'; Command = 'npm.cmd test --workspace @bhg/commitments -- --test-concurrency=1'; Action = { & npm.cmd test --workspace @bhg/commitments -- --test-concurrency=1 } },
        [pscustomobject]@{ Name = 'continuity-ui-tests'; Command = 'npm.cmd test --workspace @bhg/continuity'; Action = { & npm.cmd test --workspace @bhg/continuity } },
        [pscustomobject]@{ Name = 'embedded-ui-build'; Command = 'npm.cmd run build'; Action = { & npm.cmd run build } },
        [pscustomobject]@{ Name = 'text-integrity'; Command = 'python.exe scripts/check_text_integrity.py'; Action = { & python.exe (Join-Path $repoRoot 'scripts/check_text_integrity.py') } },
        [pscustomobject]@{ Name = 'text-integrity-unit-tests'; Command = 'python.exe -m unittest discover -s scripts -p test_*.py'; Action = { & python.exe -m unittest discover -s scripts -p 'test_*.py' } }
    )

    if ([string]::Join('|', @($stages | ForEach-Object { $_.Name })) -cne [string]::Join('|', $expectedStages)) {
        throw 'Combined-stage command map no longer matches the strict verifier stage order.'
    }
    foreach ($stage in $stages) {
        Invoke-CombinedStage -Stage $stage
    }

    $finalRevision = Get-GitRevision -Path $repoRoot
    $finalStatus = Get-GitStatus -Path $repoRoot
    $startClean = $initialStatus.Count -eq 0
    $endClean = $finalStatus.Count -eq 0 -and $finalRevision -eq $initialRevision
    $complete = $script:combinedResults.Count -eq $expectedStages.Count
    $authorized = Write-CombinedSummary -Root $reportRoot -CandidateRevision $initialRevision -EndRevision $finalRevision -StartClean $startClean -EndClean $endClean -Complete $complete -EndStatus $finalStatus
    $exitCode = if ($authorized) { 0 } else { 1 }
}
catch {
    $failure = $_.Exception.Message
    Write-Output "Combined suite stopped before authorization: $failure"
    if ($reportDirectorySafe -and $reportRoot -and -not (Test-Path -LiteralPath (Join-Path $reportRoot 'combined-summary.json') -PathType Leaf)) {
        try {
            $candidateRevision = ''
            $endRevision = ''
            $status = @()
            try {
                $candidateRevision = Get-GitRevision -Path $repoRoot
                $endRevision = $candidateRevision
                $status = Get-GitStatus -Path $repoRoot
            }
            catch { $failure = $failure + '; candidate state could not be read: ' + $_.Exception.Message }
            $null = Write-CombinedSummary -Root $reportRoot -CandidateRevision $candidateRevision -EndRevision $endRevision -StartClean $false -EndClean $false -Complete $false -EndStatus $status -PreflightFailure $failure
        }
        catch {
            Write-Output ('Combined summary could not be written: ' + $_.Exception.Message)
        }
    }
    if ($reportDirectorySafe -and $reportRoot) {
        try { [System.IO.File]::WriteAllText((Join-Path $reportRoot 'runner-failure.txt'), $failure, [System.Text.UTF8Encoding]::new($false)) } catch {}
    }
    $exitCode = 1
}
finally {
    if ($transcriptStarted) {
        try { Stop-Transcript | Out-Null } catch {}
    }
    if ($pushedLocation) {
        Pop-Location
    }
    foreach ($name in $environmentToRestore.Keys) {
        [Environment]::SetEnvironmentVariable($name, $environmentToRestore[$name], 'Process')
    }
}

exit $exitCode
