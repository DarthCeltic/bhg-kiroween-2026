param(
    [string]$BaseUrl = "http://127.0.0.1:8979"
)

$ErrorActionPreference = "Stop"

$base = $null
if (-not [Uri]::TryCreate($BaseUrl, [UriKind]::Absolute, [ref]$base) -or
    $base.Scheme -ne "http" -or $base.Host -ne "127.0.0.1" -or $base.UserInfo -ne "" -or
    $base.AbsolutePath -ne "/" -or $base.Query -ne "" -or $base.Fragment -ne "") {
    throw "BaseUrl must be an HTTP loopback URL such as http://127.0.0.1:8979."
}
$origin = $base.GetLeftPart([UriPartial]::Authority)

function Get-LocalResponse {
    param([string]$Path)

    Invoke-WebRequest -UseBasicParsing -Uri "$origin$Path" -TimeoutSec 5
}

function Assert-LocalResponse {
    param(
        [string]$Path,
        [int]$ExpectedStatus = 200
    )

    $response = Get-LocalResponse -Path $Path
    if ([int]$response.StatusCode -ne $ExpectedStatus) {
        throw "$Path returned HTTP $($response.StatusCode); expected $ExpectedStatus."
    }
    return $response
}

function Get-LocalPostStatus {
    param(
        [string]$Path,
        [string]$Body,
        [switch]$OwnerStarted
    )

    try {
        $headers = $requestHeaders
        if ($OwnerStarted) {
            $headers = @{} + $requestHeaders
            $headers["X-BHG-Owner-Started"] = "true"
        }
        $response = Invoke-WebRequest -UseBasicParsing -Method Post -Uri "$origin$Path" -Headers $headers -Body $Body -TimeoutSec 5
        return [int]$response.StatusCode
    }
    catch {
        if ($_.Exception.Response -eq $null) {
            throw
        }
        return [int]$_.Exception.Response.StatusCode
    }
}

function Get-LocalGetStatus {
    param([string]$Path)

    try {
        $response = Invoke-WebRequest -UseBasicParsing -Uri "$origin$Path" -TimeoutSec 5
        return [int]$response.StatusCode
    }
    catch {
        if ($_.Exception.Response -eq $null) {
            throw
        }
        return [int]$_.Exception.Response.StatusCode
    }
}

$healthResponse = Assert-LocalResponse -Path "/healthz"
$health = $healthResponse.Content | ConvertFrom-Json
if ($health.status -ne "local-session-workbench" -or $health.provider_dispatch -ne "disabled") {
    throw "Health response does not identify the local workbench with provider dispatch disabled."
}
if ($healthResponse.Headers["Cache-Control"] -notmatch "no-store") {
    throw "Health response must prevent cached build identity from surviving a core restart."
}
$repoRoot = Split-Path -Parent $PSScriptRoot
$expectedRevision = (& git -C $repoRoot rev-parse HEAD).Trim()
if ($LASTEXITCODE -ne 0 -or [string]::IsNullOrWhiteSpace($expectedRevision)) {
    throw "Could not resolve the current checkout revision for runtime identity verification."
}
if ($health.build_revision -ne $expectedRevision -or $health.build_modified -notin @("true", "false") -or $health.go_version -notmatch "^go\d+\.") {
    throw "Health response build identity does not match the current checkout or is incomplete."
}

$securityBoundaryResponse = Assert-LocalResponse -Path "/api/v1/security-boundary"
$securityBoundary = $securityBoundaryResponse.Content | ConvertFrom-Json
if ($securityBoundary.runtime_mode -ne "unpackaged-development" -or
	$securityBoundary.same_user_process_isolation -ne "not_qualified" -or
	$securityBoundary.owner_verification -ne "not_qualified" -or
	$securityBoundary.sensitive_authorization_available -ne $false -or
	$securityBoundary.provider_writes_enabled -ne $false -or
	$securityBoundary.host_capabilities.execution_location -ne "current-host" -or
	$securityBoundary.host_capabilities.core_owner -ne "BHG" -or
	$securityBoundary.host_capabilities.protected_storage -ne "not-qualified" -or
	$securityBoundary.host_capabilities.remote_execution -ne "not-available") {
	throw "Public security-boundary status must identify unqualified development mode with sensitive authorization and provider writes disabled."
}
$calendarReadinessResponse = Assert-LocalResponse -Path "/api/v1/google-calendar/readiness"
$calendarReadiness = $calendarReadinessResponse.Content | ConvertFrom-Json
if ($calendarReadinessResponse.Headers["Cache-Control"] -notmatch "no-store" -or
	$calendarReadiness.state -ne "blocked" -or
	$calendarReadiness.ready_to_connect -ne $false -or
	$calendarReadiness.first_blocker -ne "protected_storage_qualification" -or
	$calendarReadiness.steps.Count -ne 3 -or
	$calendarReadiness.steps[0].id -ne "protected_storage" -or
	$calendarReadiness.steps[0].state -ne "blocked" -or
	$calendarReadinessResponse.Content -match "HKLM|client_id|client_secret|registry details") {
	throw "Google Calendar public readiness must report the protected-storage blocker without exposing private setup and must be non-cacheable."
}
if ((Get-LocalGetStatus -Path "/api/v1/workbench") -ne 409) {
	throw "The private workbench API must be blocked until same-user process isolation and owner verification are qualified."
}

if ((Get-LocalGetStatus -Path "/api/v1/models/evaluations/policy") -ne 200) {
	throw "The synthetic model-evaluation policy metadata route must remain available."
}

foreach ($path in @(
	"/api/v1/execution/paypal/qualification",
	"/api/v1/execution/paypal/qualification/runs",
	"/api/v1/execution/gates",
	"/api/v1/execution/operations",
	"/api/v1/continuity/items",
	"/api/v1/google-calendar/account",
	"/api/v1/google-calendar/calendars",
	"/api/v1/google-calendar/events?time_min=2026-11-21T00:00:00Z&time_max=2026-11-22T00:00:00Z",
	"/api/v1/sources/synthetic-source",
	"/api/v1/context/discovery/synthetic?q=monthly+cap",
	"/api/v1/mcp/access-requests",
	"/api/v1/models",
	"/api/v1/wake-requests/wake_synthetic/analysis-preview",
	"/api/v1/family-sharing/v1/devices/fdevice_00000000000000000000000000000000/operations/fsyncop_00000000000000000000000000000000"
)) {
	if ((Get-LocalGetStatus -Path $path) -ne 409) {
		throw "$path must be blocked until same-user process isolation and owner verification are qualified."
	}
}

$payPalInvoiceReadSurfaceObserved = $false
$familyRestorePreviewSurfaceObserved = $false
foreach ($app in @("commitments", "continuity")) {
    $prefix = "/$app/"
    $page = Assert-LocalResponse -Path $prefix
    if ($page.Content -notmatch '<div id="root"></div>') {
        throw "$prefix did not serve the embedded application shell."
    }
    $assets = [regex]::Matches($page.Content, '(?:src|href)="\./(assets/[^\"]+)"')
    if ($assets.Count -lt 2) {
        throw "$prefix did not advertise both a JavaScript and CSS bundle."
    }
    foreach ($asset in $assets) {
        $relativeAssetPath = $asset.Groups[1].Value
        $assetPath = "$prefix$relativeAssetPath"
        $assetResponse = Assert-LocalResponse -Path $assetPath
        if ([string]::IsNullOrWhiteSpace($assetResponse.Content)) {
            throw "$assetPath returned an empty embedded asset."
        }
        $assetFilePath = Join-Path $repoRoot ("internal/experience/ui/static/$app/" + $relativeAssetPath.Replace('/', [System.IO.Path]::DirectorySeparatorChar))
        if (-not (Test-Path -LiteralPath $assetFilePath -PathType Leaf)) {
            throw "$assetPath has no matching embedded source file at the current checkout."
        }
        $expectedAssetBytes = [System.IO.File]::ReadAllBytes($assetFilePath)
        $receivedAssetBytes = [System.Text.Encoding]::UTF8.GetBytes([string]$assetResponse.Content)
        $declaredAssetLength = [long]0
        if (-not [long]::TryParse([string]$assetResponse.Headers['Content-Length'], [ref]$declaredAssetLength)) {
            throw "$assetPath did not return a valid Content-Length header."
        }
        if (-not [string]::IsNullOrWhiteSpace([string]$assetResponse.Headers['Content-Encoding'])) {
            throw "$assetPath unexpectedly used Content-Encoding; exact embedded bytes could not be compared."
        }
        $assetHasher = [System.Security.Cryptography.SHA256]::Create()
        try {
            $expectedAssetHash = [System.BitConverter]::ToString($assetHasher.ComputeHash($expectedAssetBytes)).Replace('-', '').ToLowerInvariant()
            $receivedAssetHash = [System.BitConverter]::ToString($assetHasher.ComputeHash($receivedAssetBytes)).Replace('-', '').ToLowerInvariant()
        }
        finally {
            $assetHasher.Dispose()
        }
        if ($declaredAssetLength -ne $expectedAssetBytes.Length -or
            [long]$assetResponse.RawContentLength -ne $expectedAssetBytes.Length -or
            $receivedAssetBytes.Length -ne $expectedAssetBytes.Length -or
            $receivedAssetHash -ne $expectedAssetHash) {
            throw "$assetPath response integrity mismatch: expected_bytes=$($expectedAssetBytes.Length), content_length=$declaredAssetLength, raw_bytes=$($assetResponse.RawContentLength), decoded_bytes=$($receivedAssetBytes.Length), sha256_match=$($receivedAssetHash -eq $expectedAssetHash)."
        }
        if ($app -eq "commitments" -and $asset.Groups[1].Value -match '\.css$' -and
            $assetResponse.Content -notmatch 'wb-shell-private-locked') {
            throw "The embedded Commitments stylesheet does not include the viewport-aware private-workspace launchpad."
        }
        if ($app -eq "commitments" -and $asset.Groups[1].Value -match '\.js$' -and
            ($assetResponse.Content -notmatch 'Prepare exact Sandbox review' -or
                $assetResponse.Content -notmatch 'Start exact Sandbox qualification' -or
                $assetResponse.Content -notmatch 'Unresolved imports block local draft review' -or
                $assetResponse.Content -notmatch 'The same draft operation was rechecked after the assertion-backed source classification' -or
                $assetResponse.Content -notmatch 'Same-user isolation not qualified' -or
                $assetResponse.Content -notmatch 'Development trust boundary' -or
                $assetResponse.Content -notmatch 'same-user process isolation and OS-backed owner verification are qualified' -or
                $assetResponse.Content -notmatch 'another process running under this operating-system account' -or
                $assetResponse.Content -notmatch 'do not import real personal or business records' -or
                $assetResponse.Content -notmatch 'does not isolate another process' -or
                $assetResponse.Content -notmatch 'credentials are not read from .env' -or
                $assetResponse.Content -notmatch 'Private workspace access is not qualified.' -or
                $assetResponse.Content -notmatch 'Browse the synthetic BHG overview' -or
                $assetResponse.Content -notmatch 'CURRENT ACCESS BOUNDARY' -or
                $assetResponse.Content -notmatch 'Sensitive workspace APIs remain blocked until the active host qualifies same-user process isolation and owner verification' -or
                $assetResponse.Content -notmatch 'Execution target: current BHG host' -or
                $assetResponse.Content -notmatch 'Paired-device approval and remote execution are ' -or
                $assetResponse.Content -notmatch 'not available' -or
                $assetResponse.Content -notmatch 'I grant this exact local model permission' -or
                $assetResponse.Content -notmatch 'Analyze this event locally' -or
                $assetResponse.Content -notmatch 'Nothing was added to Continuity, assertions, approvals, or provider operations')) {
            throw "The embedded Commitments JavaScript does not include the same-user privacy lockout, boundary disclosure, and current development trust-boundary notice."
        }
        if ($app -eq "commitments" -and $asset.Groups[1].Value -match '\.js$' -and $assetResponse.Content -notmatch 'checkout ') {
            throw "The embedded Commitments JavaScript does not include the running build identity status."
        }
        if ($app -eq "commitments" -and $asset.Groups[1].Value -match '\.js$' -and
            $assetResponse.Content -match 'Review invoice lists and details' -and
            $assetResponse.Content -match 'Confirm one exact synthetic invoice detail read') {
            $payPalInvoiceReadSurfaceObserved = $true
        }
        if ($app -eq "commitments" -and $asset.Groups[1].Value -match '\.js$' -and
            $assetResponse.Content -match 'COORDINATED RESTORE' -and
            $assetResponse.Content -match 'SyntheticCoordinatedFamilyRestorePreview') {
            $familyRestorePreviewSurfaceObserved = $true
        }
        if ($app -eq "commitments" -and $asset.Groups[1].Value -match '\.js$' -and
            ($assetResponse.Content -notmatch 'visibilitychange' -or
                $assetResponse.Content -notmatch 'setInterval' -or
                $assetResponse.Content -notmatch 'no-store' -or
                $assetResponse.Content -notmatch 'focus')) {
            throw "The embedded Commitments JavaScript does not refresh the health/build identity after tab return and on its periodic check."
        }
    }

    # Vite loads many panels from lazy chunks that are absent from index.html.
    # Check every embedded asset so a truncated response cannot escape the
    # probe simply because the entry bundle and stylesheet loaded successfully.
    $assetRoot = Join-Path $repoRoot "internal/experience/ui/static/$app/assets"
    $embeddedAssets = @(Get-ChildItem -LiteralPath $assetRoot -File -Recurse)
    if ($embeddedAssets.Count -eq 0) {
        throw "$prefix has no embedded assets to verify."
    }
    foreach ($embeddedAsset in $embeddedAssets) {
        if (($embeddedAsset.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) {
            throw "Embedded asset is a reparse point: $($embeddedAsset.FullName)"
        }
        $relativeAssetPath = $embeddedAsset.FullName.Substring($assetRoot.Length).TrimStart('\', '/').Replace('\', '/')
        if ($relativeAssetPath -notmatch '^[A-Za-z0-9._/-]+$') {
            throw "Embedded asset path has unsupported URL characters: $relativeAssetPath"
        }
        $assetPath = "$prefix" + "assets/$relativeAssetPath"
        $assetResponse = Assert-LocalResponse -Path $assetPath
        $expectedAssetBytes = [System.IO.File]::ReadAllBytes($embeddedAsset.FullName)
        $receivedAssetBytes = $assetResponse.RawContentStream.ToArray()
        $declaredAssetLength = [long]0
        if (-not [long]::TryParse([string]$assetResponse.Headers['Content-Length'], [ref]$declaredAssetLength) -or
            -not [string]::IsNullOrWhiteSpace([string]$assetResponse.Headers['Content-Encoding'])) {
            throw "$assetPath did not return an unencoded response with a valid Content-Length."
        }
        $assetHasher = [System.Security.Cryptography.SHA256]::Create()
        try {
            $expectedAssetHash = [System.BitConverter]::ToString($assetHasher.ComputeHash($expectedAssetBytes)).Replace('-', '').ToLowerInvariant()
            $receivedAssetHash = [System.BitConverter]::ToString($assetHasher.ComputeHash($receivedAssetBytes)).Replace('-', '').ToLowerInvariant()
        }
        finally {
            $assetHasher.Dispose()
        }
        if ($declaredAssetLength -ne $expectedAssetBytes.Length -or
            [long]$assetResponse.RawContentLength -ne $expectedAssetBytes.Length -or
            $receivedAssetBytes.Length -ne $expectedAssetBytes.Length -or
            $receivedAssetHash -ne $expectedAssetHash) {
            throw "$assetPath response integrity mismatch: expected_bytes=$($expectedAssetBytes.Length), content_length=$declaredAssetLength, raw_bytes=$($assetResponse.RawContentLength), received_bytes=$($receivedAssetBytes.Length), sha256_match=$($receivedAssetHash -eq $expectedAssetHash)."
        }
    }
    Write-Host "PASS: $app served $($embeddedAssets.Count) embedded assets with exact length and SHA-256."
}

if (-not $payPalInvoiceReadSurfaceObserved) {
	throw "The embedded Commitments application does not mount the synthetic PayPal invoice list/search/detail workflow."
}
if (-not $familyRestorePreviewSurfaceObserved) {
	throw "The embedded Commitments application does not mount the synthetic coordinated family restore preview."
}

$requestHeaders = @{ Origin = $origin; "Content-Type" = "application/json" }
$tmdbUnavailableStatus = Get-LocalPostStatus -Path "/api/v1/life-pulse/releases" -Body '{"mediaType":"movie","region":"US","startDate":"2026-11-20","endDate":"2026-11-30","topics":[{"category":"entertainment","term":"Synthetic release"}]}' -OwnerStarted
if ($tmdbUnavailableStatus -ne 503) {
	throw "TMDB release reader returned HTTP $tmdbUnavailableStatus; expected 503 with provider credentials cleared."
}
$tmdbReadStatus = 503
Write-Host "PASS: explicit TMDB release request remains unavailable after QA clears the provider token; no provider request was made."
$sportsResultsUnavailableStatus = Get-LocalPostStatus -Path "/api/v1/life-pulse/sports/results" -Body '{"sport":"basketball","competition":"usa-1","date":"2026-11-20","mode":"final","topics":[{"category":"sports","term":"Synthetic team"}]}' -OwnerStarted
if ($sportsResultsUnavailableStatus -ne 503) {
	throw "SportsDataIO results reader returned HTTP $sportsResultsUnavailableStatus; expected 503 with provider credentials cleared."
}
Write-Host "PASS: explicit sports results request remains unavailable after QA clears the provider key; no provider request was made."
$historyQueryBody = @{
	project_id = ""
	agreement_id = ""
	predicate = "qa-empty-history"
	valid_date = [DateTime]::UtcNow.ToString("yyyy-MM-dd")
	as_known_at = [DateTime]::UtcNow.ToString("o")
} | ConvertTo-Json -Compress
$historyStatus = Get-LocalPostStatus -Path "/api/v1/assertions/history/query" -Body $historyQueryBody
if ($historyStatus -ne 409) {
	throw "The protected assertion-history query returned HTTP $historyStatus; expected 409 before reading session data."
}

$scopeCheckStatus = Get-LocalPostStatus -Path "/api/v1/execution/paypal/sandbox-scopes" -Body "{}"
if ($scopeCheckStatus -notin @(403, 409)) {
	throw "PayPal app-scope check returned HTTP $scopeCheckStatus; expected a fail-closed 403/409 while packaged owner-session and same-user isolation are unqualified."
}

$webhookSubscriptionStatus = Get-LocalPostStatus -Path "/api/v1/execution/paypal/webhooks/subscriptions/read" -Body '{"confirm_synthetic_read":true,"acknowledge_broad_write_capable_scope":true}'
if ($webhookSubscriptionStatus -ne 409) {
    throw "PayPal webhook subscription preview returned HTTP $webhookSubscriptionStatus; expected 409 while same-user process isolation is unqualified."
}

$webhookEventTypeStatus = Get-LocalPostStatus -Path "/api/v1/execution/paypal/webhooks/event-types/read" -Body '{"confirm_synthetic_read":true,"acknowledge_unspecified_oauth_scope":true}'
if ($webhookEventTypeStatus -ne 409) {
    throw "PayPal webhook event-type preview returned HTTP $webhookEventTypeStatus; expected 409 while same-user process isolation is unqualified."
}

$webhookEventStatus = Get-LocalPostStatus -Path "/api/v1/execution/paypal/webhooks/events/read" -Body '{"start_time":"2026-11-01T00:00:00Z","end_time":"2026-11-01T23:59:59Z","confirm_synthetic_read":true,"acknowledge_broad_write_capable_scope":true}'
if ($webhookEventStatus -ne 409) {
    throw "PayPal webhook event preview returned HTTP $webhookEventStatus; expected 409 while same-user process isolation is unqualified."
}

$webhookEventDetailStatus = Get-LocalPostStatus -Path "/api/v1/execution/paypal/webhooks/events/detail/read" -Body '{"synthetic_alias":"SYNTHETIC-EVENT-001","confirm_synthetic_read":true,"acknowledge_broad_write_capable_scope":true}'
if ($webhookEventDetailStatus -ne 409) {
    throw "PayPal webhook event detail preview returned HTTP $webhookEventDetailStatus; expected 409 while same-user process isolation is unqualified."
}

$webhookSignatureVerifyStatus = Get-LocalPostStatus -Path "/api/v1/execution/paypal/webhooks/signature/verify-synthetic" -Body '{"variant":"valid","confirm_synthetic_only":true}'
if ($webhookSignatureVerifyStatus -ne 409) {
    throw "Synthetic PayPal webhook signature verification returned HTTP $webhookSignatureVerifyStatus; expected 409 while same-user process isolation is unqualified."
}

$invoiceReadCheckStatus = Get-LocalPostStatus -Path "/api/v1/execution/paypal/invoice-read-check" -Body '{"confirm":true}'
if ($invoiceReadCheckStatus -ne 409) {
    throw "PayPal invoice-read check returned HTTP $invoiceReadCheckStatus; expected 409 while same-user process isolation is unqualified."
}

foreach ($request in @(
	@{ Path = "/api/v1/execution/paypal/invoices/list"; Body = '{"page":1,"confirm_read_only_list":true}' },
	@{ Path = "/api/v1/execution/paypal/invoices/search"; Body = '{"page":1,"status":"DRAFT","confirm_read_only_search":true}' },
	@{ Path = "/api/v1/execution/paypal/invoices/show"; Body = '{"invoice_id":"SYNTHETIC-INVOICE-001","confirm_read_only_show":true}' }
)) {
	$status = Get-LocalPostStatus -Path $request.Path -Body $request.Body
	if ($status -ne 409) {
		throw "$($request.Path) returned HTTP $status; expected 409 while same-user process isolation and owner verification are unqualified."
	}
}

$identityLinkStatus = Get-LocalPostStatus -Path "/api/v1/execution/paypal/sandbox-account-identity/start" -Body "{}"
if ($identityLinkStatus -notin @(403, 409)) {
    throw "PayPal identity linking returned HTTP $identityLinkStatus; expected a fail-closed 403/409 while packaged owner-session and same-user isolation are unqualified."
}

$reservationStatus = Get-LocalPostStatus -Path "/api/v1/execution/drafts/reserve" -Body '{"synthetic_only_confirmed":false}'
if ($reservationStatus -ne 409) {
	throw "Protected local draft reservation returned HTTP $reservationStatus; expected 409 before processing session data."
}

$restorePreviewStatus = Get-LocalPostStatus -Path "/api/v1/storage/restore-preview" -Body '{"synthetic_only_confirmed":true}'
if ($restorePreviewStatus -ne 409) {
	throw "Owner-gated restore preview returned HTTP $restorePreviewStatus; expected 409 before accessing storage APIs."
}

$backupCreateStatus = Get-LocalPostStatus -Path "/api/v1/storage/managed-backups" -Body '{"confirm_synthetic_only":true,"confirm_local_snapshot":true}'
if ($backupCreateStatus -ne 409) {
	throw "Owner-gated local backup creation returned HTTP $backupCreateStatus; expected 409 before accessing storage APIs."
}

foreach ($request in @(
	@{ Path = "/api/v1/wake-requests/wake_synthetic/analysis-grants"; Body = '{}' },
	@{ Path = "/api/v1/wake-requests/wake_synthetic/analysis"; Body = '{}' }
)) {
	$status = Get-LocalPostStatus -Path $request.Path -Body $request.Body
	if ($status -ne 409) {
		throw "$($request.Path) returned HTTP $status; expected 409 before accessing an event or model."
	}
}

$qualificationPlanBody = '{"draft":{"invoicer_email":"sb-bhgmerchantqa@business.example.com","recipient_email":"sb-bhgbuyerqa@personal.example.com"}}'
$qualificationPlanStatus = Get-LocalPostStatus -Path "/api/v1/execution/paypal/qualification/plans" -Body $qualificationPlanBody
if ($qualificationPlanStatus -ne 409) {
	throw "Qualification plan creation while same-user process isolation is unqualified returned HTTP $qualificationPlanStatus; expected 409."
}

$reviewBody = '{"confirm_sensitive_review":false}'
$reviewStatus = Get-LocalPostStatus -Path "/api/v1/execution/operations/op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/draft-review" -Body $reviewBody
if ($reviewStatus -ne 409) {
	throw "Protected local payload review returned HTTP $reviewStatus; expected 409 before processing session data."
}

$port = $base.Port
$callback = "http://127.0.0.1:$port/api/v1/execution/paypal/sandbox-account-identity/callback"
Write-Host "PASS: health endpoint reports local session mode and provider dispatch disabled."
Write-Host "PASS: running core reports checkout $($health.build_revision), modified=$($health.build_modified), Go $($health.go_version)."
Write-Host "PASS: health/build identity is non-cacheable; the Commitments bundle refreshes it on focus, visibility return, and a periodic check."
Write-Host "PASS: public security-boundary metadata is available while the private workbench API remains blocked."
Write-Host "PASS: Google Calendar readiness reports the protected-storage blocker without making a provider read or exposing private setup."
Write-Host "PASS: protected session, Continuity, Google Calendar, source, assertion, restore-preview, MCP, model, execution, and PayPal routes all fail closed."
Write-Host "PASS: app-scope, invoice-read, account-identity, webhook-signature, reservation, review, and qualification actions are blocked before request processing."
Write-Host "PASS: Commitments and Continuity HTML, JavaScript, and CSS are served by the embedded core."
Write-Host "Stable Sandbox callback target: $callback"
Write-Host "Scope: local HTTP/API and asset checks only; no browser rendering, credentials, or PayPal endpoint was used."
