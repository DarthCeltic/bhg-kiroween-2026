$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'BhgBuildEnvironment.ps1')

$settings = Get-BhgBuildSettings
if ([string]::IsNullOrWhiteSpace($env:BHG_BUILD_OUTPUT_DIR)) {
    throw 'Run the build-guard regression through scripts/bhg-build.ps1 so its fixture stays in the private T: output directory.'
}
$fixtureRoot = Join-Path $env:BHG_BUILD_OUTPUT_DIR ('reservation-state-' + [Guid]::NewGuid().ToString('N'))
$fixtureState = Join-Path $fixtureRoot 'state'
New-Item -ItemType Directory -Path $fixtureState -Force | Out-Null
$fixtureSettings = [pscustomobject]@{ BuildRoot = $fixtureRoot }
$fixtureReservationsPath = Join-Path $fixtureState 'reservations.json'
[System.IO.File]::WriteAllText($fixtureReservationsPath, '[]', [System.Text.UTF8Encoding]::new($false))
$emptyReservations = @(Read-BhgReservations -Settings $fixtureSettings)
if ($emptyReservations.Count -ne 0) {
    throw "Guard parsed an empty reservation list as $($emptyReservations.Count) entries."
}

[System.IO.File]::WriteAllText($fixtureReservationsPath, 'null', [System.Text.UTF8Encoding]::new($false))
$explicitNullRejected = $false
try {
    $null = Read-BhgReservations -Settings $fixtureSettings
}
catch {
    $explicitNullRejected = $_.Exception.Message -like '*reservation state is null*'
    if (-not $explicitNullRejected) { throw }
}
if (-not $explicitNullRejected) {
    throw 'Guard accepted explicit JSON null as a reservation list.'
}

$blocked = Get-BhgCapacityDecision -CFreeGiB 51 -ExpectedCUseGiB 2 -OtherReservationsGiB 0 -MinimumGiB $settings.MinCFreeGiB -ReclaimThresholdGiB $settings.ReclaimBelowCFreeGiB
if ($blocked.CanStart) {
    throw 'Guard admitted a job that would project C: below the 50 GiB reserve.'
}
if ($blocked.ProjectedFreeGiB -ne 49) {
    throw "Guard projected $($blocked.ProjectedFreeGiB) GiB; expected 49 GiB."
}

$atFloor = Get-BhgCapacityDecision -CFreeGiB 52 -ExpectedCUseGiB 2 -OtherReservationsGiB 0 -MinimumGiB $settings.MinCFreeGiB -ReclaimThresholdGiB $settings.ReclaimBelowCFreeGiB
if (-not $atFloor.CanStart -or $atFloor.ProjectedFreeGiB -ne 50) {
    throw 'Guard did not admit a job that lands exactly on the 50 GiB reserve.'
}

$belowReclaimThreshold = Get-BhgCapacityDecision -CFreeGiB 64 -ExpectedCUseGiB 2 -OtherReservationsGiB 0 -MinimumGiB $settings.MinCFreeGiB -ReclaimThresholdGiB $settings.ReclaimBelowCFreeGiB
if (-not $belowReclaimThreshold.CanStart -or -not $belowReclaimThreshold.BelowReclaimThreshold) {
    throw 'Guard did not flag the 65 GiB reclaim threshold while routing the job through the configured build root.'
}

$concurrent = Get-BhgCapacityDecision -CFreeGiB 53 -ExpectedCUseGiB 2 -OtherReservationsGiB 2 -MinimumGiB $settings.MinCFreeGiB -ReclaimThresholdGiB $settings.ReclaimBelowCFreeGiB
if ($concurrent.CanStart -or $concurrent.ProjectedFreeGiB -ne 49) {
    throw 'Guard did not account for a concurrent builder reservation.'
}

Write-Output 'BHG build guard simulation passed: empty reservations remain valid, explicit JSON null fails closed, 51 GiB/2 GiB request queued, 52 GiB/2 GiB request admitted at the floor, 64 GiB flagged reclaim, and concurrent reservations stayed below the floor.'
