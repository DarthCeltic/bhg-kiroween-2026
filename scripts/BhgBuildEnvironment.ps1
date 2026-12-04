function Get-BhgBuildSettings {
    $settingsPath = if ($env:BHG_BUILD_SETTINGS_PATH) {
        [System.IO.Path]::GetFullPath($env:BHG_BUILD_SETTINGS_PATH)
    }
    else {
        Join-Path $env:LOCALAPPDATA 'BHG\build-settings.json'
    }

    if (-not (Test-Path -LiteralPath $settingsPath -PathType Leaf)) {
        throw "BHG local build settings are missing at '$settingsPath'. Run scripts/setup-bhg-build.ps1 with a protected local build root before starting a heavy build."
    }

    try {
        $settings = Get-Content -LiteralPath $settingsPath -Raw -Encoding UTF8 | ConvertFrom-Json
    }
    catch {
        throw "BHG local build settings could not be read safely: $($_.Exception.Message)"
    }

    foreach ($required in @('buildRoot', 'minCFreeGiB', 'reclaimBelowCFreeGiB', 'queuePollSeconds', 'queueTimeoutSeconds')) {
        if ($null -eq $settings.PSObject.Properties[$required]) {
            throw "BHG local build settings are missing '$required'."
        }
    }

    $buildRoot = [System.IO.Path]::GetFullPath([string]$settings.buildRoot).TrimEnd('\')
    if ($buildRoot.StartsWith('\\', [System.StringComparison]::OrdinalIgnoreCase)) {
        throw 'BHG build storage must be a local volume, not a network path.'
    }
    if (-not (Test-Path -LiteralPath $buildRoot -PathType Container)) {
        throw "BHG build volume is unavailable at '$buildRoot'. Heavy work is paused before the command starts."
    }

    $rootItem = Get-Item -LiteralPath $buildRoot -Force
    if (([int]$rootItem.Attributes -band [int][System.IO.FileAttributes]::ReparsePoint) -ne 0) {
        throw "BHG build root must not be a junction or symbolic link: '$buildRoot'."
    }

    $identity = [System.Security.Principal.WindowsIdentity]::GetCurrent().Name
    $acl = Get-Acl -LiteralPath $buildRoot
    if ($acl.Owner -ine $identity) {
        throw "BHG build root owner '$($acl.Owner)' does not match the current owner '$identity'."
    }
    $broadRules = @($acl.Access | Where-Object {
        $_.IdentityReference.Value -match '(?i)(^Everyone$|Authenticated Users|^BUILTIN\\Users$|\\Guests$)'
    })
    if ($broadRules.Count -gt 0) {
        throw "BHG build root is not private. Remove broad access from '$buildRoot' before building."
    }
    $ownerRule = @($acl.Access | Where-Object {
        $_.IdentityReference.Value -ieq $identity -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and $_.FileSystemRights.ToString().Contains('FullControl')
    })
    if ($ownerRule.Count -eq 0) {
        throw "Current owner '$identity' lacks FullControl on BHG build root '$buildRoot'."
    }

    $volumeRoot = [System.IO.Path]::GetPathRoot($buildRoot)
    $driveLetter = $volumeRoot.Substring(0, 1)
    $volume = Get-Volume -DriveLetter $driveLetter -ErrorAction Stop
    if ($volume.HealthStatus -ne 'Healthy') {
        throw "BHG build volume '$driveLetter`:' is not healthy ($($volume.HealthStatus))."
    }

    $minCFreeGiB = [double]$settings.minCFreeGiB
    $reclaimBelowCFreeGiB = [double]$settings.reclaimBelowCFreeGiB
    if ($minCFreeGiB -le 0 -or $reclaimBelowCFreeGiB -lt $minCFreeGiB) {
        throw 'BHG build thresholds are invalid; reclaimBelowCFreeGiB must be at least minCFreeGiB.'
    }

    return [pscustomobject]@{
        SettingsPath = $settingsPath
        BuildRoot = $buildRoot
        MinCFreeGiB = $minCFreeGiB
        ReclaimBelowCFreeGiB = $reclaimBelowCFreeGiB
        QueuePollSeconds = [Math]::Max(1, [int]$settings.queuePollSeconds)
        QueueTimeoutSeconds = [Math]::Max(0, [int]$settings.queueTimeoutSeconds)
        Owner = $identity
    }
}

function Get-BhgCFreeGiB {
    $systemDrive = $env:SystemDrive.Substring(0, 1)
    $volume = Get-Volume -DriveLetter $systemDrive -ErrorAction Stop
    return [double]$volume.SizeRemaining / 1GB
}

function Get-BhgCapacityDecision {
    param(
        [Parameter(Mandatory = $true)][double]$CFreeGiB,
        [Parameter(Mandatory = $true)][double]$ExpectedCUseGiB,
        [Parameter(Mandatory = $true)][double]$OtherReservationsGiB,
        [Parameter(Mandatory = $true)][double]$MinimumGiB,
        [Parameter(Mandatory = $true)][double]$ReclaimThresholdGiB
    )

    $projected = $CFreeGiB - $ExpectedCUseGiB - $OtherReservationsGiB
    return [pscustomobject]@{
        CFreeGiB = [Math]::Round($CFreeGiB, 2)
        ExpectedCUseGiB = [Math]::Round($ExpectedCUseGiB, 2)
        OtherReservationsGiB = [Math]::Round($OtherReservationsGiB, 2)
        ProjectedFreeGiB = [Math]::Round($projected, 2)
        MinimumGiB = $MinimumGiB
        BelowReclaimThreshold = ($CFreeGiB -lt $ReclaimThresholdGiB)
        CanStart = ($projected -ge $MinimumGiB)
    }
}

function Get-BhgStateLock {
    param([Parameter(Mandatory = $true)]$Settings)

    $stateDirectory = Join-Path $Settings.BuildRoot 'state'
    if (-not (Test-Path -LiteralPath $stateDirectory -PathType Container)) {
        New-Item -ItemType Directory -Path $stateDirectory -Force | Out-Null
    }
    $lockPath = Join-Path $stateDirectory 'reservations.lock'
    $deadline = [DateTime]::UtcNow.AddSeconds(60)
    while ([DateTime]::UtcNow -lt $deadline) {
        try {
            return [System.IO.File]::Open($lockPath, [System.IO.FileMode]::OpenOrCreate, [System.IO.FileAccess]::ReadWrite, [System.IO.FileShare]::None)
        }
        catch [System.IO.IOException] {
            Start-Sleep -Milliseconds 200
        }
    }
    throw 'Could not obtain the shared BHG build reservation lock within 60 seconds.'
}

function Read-BhgReservations {
    param([Parameter(Mandatory = $true)]$Settings)

    $statePath = Join-Path (Join-Path $Settings.BuildRoot 'state') 'reservations.json'
    if (-not (Test-Path -LiteralPath $statePath -PathType Leaf)) {
        return @()
    }
    try {
        $content = Get-Content -LiteralPath $statePath -Raw -Encoding UTF8
        if ([string]::IsNullOrWhiteSpace($content)) {
            throw 'empty reservation state'
        }
        # Windows PowerShell 5.1 unwraps an empty JSON array to $null when
        # assigning ConvertFrom-Json output. An empty reservation list is
        # valid; distinguish it from an explicit JSON null and fail closed for
        # every other malformed state.
        if ($content -match '^\s*\[\s*\]\s*$') {
            return @()
        }
        $parsed = ConvertFrom-Json -InputObject $content
        if ($null -eq $parsed) {
            throw 'reservation state is null'
        }
        foreach ($entry in @($parsed)) {
            foreach ($required in @('ReservationId', 'ProcessId', 'ProcessStartUtcTicks', 'ExpectedCUseGiB')) {
                if ($null -eq $entry.PSObject.Properties[$required]) {
                    throw "reservation is missing '$required'"
                }
            }
            if ([double]$entry.ExpectedCUseGiB -lt 0) {
                throw 'reservation has negative expected C: use'
            }
        }
        return $parsed
    }
    catch {
        throw "Shared BHG reservation state is corrupt; failing closed at '$statePath': $($_.Exception.Message)"
    }
}

function Write-BhgReservations {
    param(
        [Parameter(Mandatory = $true)]$Settings,
        [Parameter(Mandatory = $true)][AllowNull()][AllowEmptyCollection()][object[]]$Reservations
    )

    $statePath = Join-Path (Join-Path $Settings.BuildRoot 'state') 'reservations.json'
    $tempPath = $statePath + '.' + [Guid]::NewGuid().ToString('N') + '.tmp'
    try {
        $json = ConvertTo-Json -InputObject @($Reservations) -Depth 5
        [System.IO.File]::WriteAllText($tempPath, $json, [System.Text.UTF8Encoding]::new($false))
        if (Test-Path -LiteralPath $statePath -PathType Leaf) {
            $backupPath = $statePath + '.' + [Guid]::NewGuid().ToString('N') + '.bak'
            try {
                [System.IO.File]::Replace($tempPath, $statePath, $backupPath)
            }
            finally {
                if (Test-Path -LiteralPath $backupPath -PathType Leaf) {
                    [System.IO.File]::Delete($backupPath)
                }
            }
        }
        else {
            [System.IO.File]::Move($tempPath, $statePath)
        }
    }
    finally {
        if (Test-Path -LiteralPath $tempPath -PathType Leaf) {
            [System.IO.File]::Delete($tempPath)
        }
    }
}

function Get-BhgLiveReservations {
    param([Parameter(Mandatory = $true)][AllowNull()][AllowEmptyCollection()][object[]]$Reservations)

    $live = [System.Collections.Generic.List[object]]::new()
    foreach ($reservation in $Reservations) {
        $process = Get-Process -Id ([int]$reservation.ProcessId) -ErrorAction SilentlyContinue
        if ($null -eq $process) {
            continue
        }
        try {
            if ([long]$process.StartTime.ToUniversalTime().Ticks -eq [long]$reservation.ProcessStartUtcTicks) {
                $live.Add($reservation)
            }
        }
        catch {
            # If process identity cannot be checked, retain its reservation fail-closed.
            $live.Add($reservation)
        }
    }
    return $live.ToArray()
}

function Clear-BhgOwnedLegacyScratch {
    param([Parameter(Mandatory = $true)]$Settings)

    $tempRoot = Join-Path $env:LOCALAPPDATA 'Temp'
    if (-not (Test-Path -LiteralPath $tempRoot -PathType Container)) {
        return 0
    }
    $resolvedTempRoot = (Resolve-Path -LiteralPath $tempRoot).Path.TrimEnd('\')
    $processes = Get-CimInstance Win32_Process
    $removed = 0
    $candidates = Get-ChildItem -LiteralPath $resolvedTempRoot -Directory -Force | Where-Object { $_.Name -like 'BHG-build-scratch-*' }
    foreach ($candidate in $candidates) {
        $resolved = (Resolve-Path -LiteralPath $candidate.FullName).Path.TrimEnd('\')
        if (-not $resolved.StartsWith($resolvedTempRoot + '\', [System.StringComparison]::OrdinalIgnoreCase)) {
            continue
        }
        if (([int]$candidate.Attributes -band [int][System.IO.FileAttributes]::ReparsePoint) -ne 0) {
            continue
        }
        $markerPath = Join-Path $resolved '.bhg-build-owned.json'
        if (-not (Test-Path -LiteralPath $markerPath -PathType Leaf)) {
            continue
        }
        try {
            $marker = Get-Content -LiteralPath $markerPath -Raw -Encoding UTF8 | ConvertFrom-Json
        }
        catch {
            continue
        }
        if ($marker.Product -ne 'BHG' -or $marker.Owner -ine $Settings.Owner -or $marker.Role -ne 'build-scratch') {
            continue
        }
        $references = @($processes | Where-Object {
            ($_.ExecutablePath -and $_.ExecutablePath.StartsWith($resolved, [System.StringComparison]::OrdinalIgnoreCase)) -or
            ($_.CommandLine -and $_.CommandLine.IndexOf($resolved, [System.StringComparison]::OrdinalIgnoreCase) -ge 0)
        })
        if ($references.Count -gt 0) {
            continue
        }
        if (Test-BhgContainsReparsePoint -Path $resolved) {
            continue
        }
        Remove-Item -LiteralPath $resolved -Recurse -Force
        if (-not (Test-Path -LiteralPath $resolved)) {
            $removed++
        }
    }
    return $removed
}

function Test-BhgContainsReparsePoint {
    param([Parameter(Mandatory = $true)][string]$Path)

    $pending = [System.Collections.Generic.Stack[string]]::new()
    $pending.Push($Path)
    while ($pending.Count -gt 0) {
        $current = $pending.Pop()
        try {
            foreach ($item in Get-ChildItem -LiteralPath $current -Force -ErrorAction Stop) {
                if (([int]$item.Attributes -band [int][System.IO.FileAttributes]::ReparsePoint) -ne 0) {
                    return $true
                }
                if ($item.PSIsContainer) {
                    $pending.Push($item.FullName)
                }
            }
        }
        catch {
            return $true
        }
    }
    return $false
}

function Test-BhgScratchReferenced {
    param(
        [Parameter(Mandatory = $true)][string]$ScratchPath,
        [Parameter(Mandatory = $true)][object[]]$Processes
    )

    $prefix = [System.IO.Path]::GetFullPath($ScratchPath).TrimEnd('\') + '\'
    foreach ($process in $Processes) {
        if (($process.ExecutablePath -and $process.ExecutablePath.StartsWith($prefix, [System.StringComparison]::OrdinalIgnoreCase)) -or
            ($process.CommandLine -and $process.CommandLine.IndexOf($prefix, [System.StringComparison]::OrdinalIgnoreCase) -ge 0)) {
            return $true
        }
    }
    return $false
}

function Clear-BhgStaleRunScratch {
    param([Parameter(Mandatory = $true)]$Settings)

    $runsRoot = Join-Path $Settings.BuildRoot 'runs'
    if (-not (Test-Path -LiteralPath $runsRoot -PathType Container)) {
        return 0
    }
    $resolvedRunsRoot = (Resolve-Path -LiteralPath $runsRoot).Path.TrimEnd('\')
    $processes = Get-CimInstance Win32_Process -ErrorAction Stop
    $removed = 0
    foreach ($candidate in Get-ChildItem -LiteralPath $resolvedRunsRoot -Directory -Force) {
        $candidateRoot = [System.IO.Path]::GetFullPath($candidate.FullName).TrimEnd('\')
        if (-not $candidateRoot.StartsWith($resolvedRunsRoot + '\', [System.StringComparison]::OrdinalIgnoreCase) -or
            ([int]$candidate.Attributes -band [int][System.IO.FileAttributes]::ReparsePoint) -ne 0) {
            continue
        }
        $markerPath = Join-Path $candidateRoot '.bhg-build-owned.json'
        if (-not (Test-Path -LiteralPath $markerPath -PathType Leaf)) {
            continue
        }
        try {
            $marker = Get-Content -LiteralPath $markerPath -Raw -Encoding UTF8 | ConvertFrom-Json
        }
        catch {
            continue
        }
        if ($marker.Product -ne 'BHG' -or $marker.Role -ne 'build-scratch' -or $marker.Owner -ine $Settings.Owner -or
            $candidate.Name -ne $marker.RunId -or -not $marker.ProcessId -or -not $marker.ProcessStartUtcTicks) {
            continue
        }
        $ownerProcess = Get-Process -Id ([int]$marker.ProcessId) -ErrorAction SilentlyContinue
        if ($null -ne $ownerProcess) {
            try {
                if ([long]$ownerProcess.StartTime.ToUniversalTime().Ticks -eq [long]$marker.ProcessStartUtcTicks) {
                    continue
                }
            }
            catch {
                continue
            }
        }
        if ((Test-BhgScratchReferenced -ScratchPath $candidateRoot -Processes $processes) -or
            (Test-BhgContainsReparsePoint -Path $candidateRoot)) {
            continue
        }
        Remove-Item -LiteralPath $candidateRoot -Recurse -Force
        if (-not (Test-Path -LiteralPath $candidateRoot)) {
            $removed++
        }
    }
    return $removed
}

function Enter-BhgBuildScope {
    [CmdletBinding()]
    param(
        [Parameter(Mandatory = $true)][string]$JobName,
        [double]$ExpectedCUseGiB = 2.0,
        [string]$OutputDirectory,
        [switch]$DryRun,
        [switch]$NoWait,
        [Nullable[double]]$SimulatedCFreeGiB,
        [int]$QueueTimeoutSeconds = -1
    )

    if ($env:GITHUB_ACTIONS -eq 'true') {
        return [pscustomobject]@{ Mode = 'ci'; IsNested = $false; OutputDirectory = $OutputDirectory; ReservationId = $null }
    }
    if ($env:BHG_BUILD_SCOPE_ACTIVE -eq '1') {
        return [pscustomobject]@{ Mode = 'local'; IsNested = $true; OutputDirectory = $env:BHG_BUILD_OUTPUT_DIR; UnpackedDirectory = $env:BHG_BUILD_UNPACKED_DIR; ReservationId = $null }
    }
    if ($ExpectedCUseGiB -lt 0) {
        throw 'ExpectedCUseGiB cannot be negative.'
    }
    $hasSimulatedFreeSpace = $PSBoundParameters.ContainsKey('SimulatedCFreeGiB') -and $null -ne $SimulatedCFreeGiB
    if ($hasSimulatedFreeSpace -and -not $DryRun) {
        throw 'SimulatedCFreeGiB is supported only with DryRun.'
    }

    $settings = Get-BhgBuildSettings
    $requiredDirectories = @(
        'cache\go', 'cache\npm', 'cache\nuget\packages', 'cache\nuget-http', 'cache\dotnet-cli',
        'runs', 'dev-data', 'staging', 'unpacked', 'outputs', 'logs', 'state'
    )
    if (-not $DryRun) {
        foreach ($relative in $requiredDirectories) {
            $directory = Join-Path $settings.BuildRoot $relative
            if (-not (Test-Path -LiteralPath $directory -PathType Container)) {
                New-Item -ItemType Directory -Path $directory -Force | Out-Null
            }
        }
    }

    $reclaimedStaleRunScratch = if ($DryRun) { 0 } else { Clear-BhgStaleRunScratch -Settings $settings }

    if ($OutputDirectory) {
        $requestedOutput = [System.IO.Path]::GetFullPath($OutputDirectory)
        if (-not $requestedOutput.StartsWith($settings.BuildRoot + '\', [System.StringComparison]::OrdinalIgnoreCase)) {
            throw "Local BHG outputs must stay inside the private build root '$($settings.BuildRoot)'."
        }
    }

    $runId = [Guid]::NewGuid().ToString('N')
    $scratchRoot = Join-Path (Join-Path $settings.BuildRoot 'runs') $runId
    $outputRoot = if ($OutputDirectory) { [System.IO.Path]::GetFullPath($OutputDirectory) } else { Join-Path (Join-Path $settings.BuildRoot 'outputs') $runId }
    $unpackedRoot = Join-Path (Join-Path $settings.BuildRoot 'unpacked') $runId
    $reservationId = [Guid]::NewGuid().ToString('N')
    $startTime = (Get-Process -Id $PID).StartTime.ToUniversalTime()
    $startTicks = [long]$startTime.Ticks
    $queueTimeout = if ($QueueTimeoutSeconds -ge 0) { $QueueTimeoutSeconds } else { $settings.QueueTimeoutSeconds }
    $queueDeadline = [DateTime]::UtcNow.AddSeconds($queueTimeout)
    $reclaimedLegacyScratch = 0
    $reservation = $null
    $capacity = $null

    if ($DryRun) {
        $live = @(Get-BhgLiveReservations -Reservations (Read-BhgReservations -Settings $settings))
        $otherUse = 0.0
        foreach ($entry in $live) {
            $otherUse += [double]$entry.ExpectedCUseGiB
        }
        if ($hasSimulatedFreeSpace) {
            $free = [double]$SimulatedCFreeGiB
        }
        else {
            $free = Get-BhgCFreeGiB
        }
        $capacity = Get-BhgCapacityDecision -CFreeGiB $free -ExpectedCUseGiB $ExpectedCUseGiB -OtherReservationsGiB $otherUse -MinimumGiB $settings.MinCFreeGiB -ReclaimThresholdGiB $settings.ReclaimBelowCFreeGiB
        return [pscustomobject]@{ Mode = 'dry-run'; JobName = $JobName; RunId = $runId; Capacity = $capacity; OutputDirectory = $outputRoot; UnpackedDirectory = $unpackedRoot; TAvailable = $true }
    }

    if ($env:TEMP -and $env:TEMP.StartsWith($settings.BuildRoot, [System.StringComparison]::OrdinalIgnoreCase)) {
        throw 'Nested BHG build scope was not detected but TEMP already points into a BHG build root.'
    }

    if ((Get-BhgCFreeGiB) -lt $settings.ReclaimBelowCFreeGiB) {
        $reclaimedLegacyScratch = Clear-BhgOwnedLegacyScratch -Settings $settings
    }

    while ($null -eq $reservation) {
        $stateLock = Get-BhgStateLock -Settings $settings
        try {
            $all = @(Read-BhgReservations -Settings $settings)
            $live = @(Get-BhgLiveReservations -Reservations $all)
            if ($live.Count -ne $all.Count) {
                Write-BhgReservations -Settings $settings -Reservations $live
            }
            $otherUse = 0.0
            foreach ($entry in $live) {
                $otherUse += [double]$entry.ExpectedCUseGiB
            }
            $free = Get-BhgCFreeGiB
            $capacity = Get-BhgCapacityDecision -CFreeGiB $free -ExpectedCUseGiB $ExpectedCUseGiB -OtherReservationsGiB $otherUse -MinimumGiB $settings.MinCFreeGiB -ReclaimThresholdGiB $settings.ReclaimBelowCFreeGiB
            if ($capacity.CanStart) {
                $reservation = [pscustomobject]@{
                    ReservationId = $reservationId
                    RunId = $runId
                    JobName = $JobName
                    ProcessId = $PID
                    ProcessStartUtcTicks = $startTicks
                    ExpectedCUseGiB = $ExpectedCUseGiB
                    StartedUtc = [DateTime]::UtcNow.ToString('o')
                    Owner = $settings.Owner
                }
                $live += $reservation
                Write-BhgReservations -Settings $settings -Reservations $live
            }
        }
        finally {
            $stateLock.Dispose()
        }

        if ($null -ne $reservation) {
            break
        }
        if ($NoWait) {
            throw "BHG build queued: current free space $($capacity.CFreeGiB) GiB minus this job and other reservations projects $($capacity.ProjectedFreeGiB) GiB, below the $($settings.MinCFreeGiB) GiB reserve."
        }
        if ($queueTimeout -gt 0 -and [DateTime]::UtcNow -ge $queueDeadline) {
            throw "BHG build queue timed out with projected C: free space $($capacity.ProjectedFreeGiB) GiB below the $($settings.MinCFreeGiB) GiB reserve."
        }
        Write-Warning "BHG build queued for C: capacity. C: free=$($capacity.CFreeGiB) GiB, other reservations=$($capacity.OtherReservationsGiB) GiB, requested=$($capacity.ExpectedCUseGiB) GiB, projected=$($capacity.ProjectedFreeGiB) GiB, required=$($capacity.MinimumGiB) GiB. Heavy writes remain on T:."
        Start-Sleep -Seconds $settings.QueuePollSeconds
    }

    $envNames = @(
        'GOCACHE', 'GOTMPDIR', 'TEMP', 'TMP', 'NUGET_PACKAGES', 'NUGET_HTTP_CACHE_PATH', 'DOTNET_CLI_HOME',
        'UseSharedCompilation', 'MSBUILDDISABLENODEREUSE', 'npm_config_cache', 'BHG_BUILD_SCOPE_ACTIVE', 'BHG_BUILD_ROOT', 'BHG_BUILD_RUN_ID', 'BHG_BUILD_OUTPUT_DIR',
        'BHG_BUILD_UNPACKED_DIR', 'BHG_BUILD_DATA_ROOT', 'BHG_BUILD_C_FREE_GIB', 'BHG_BUILD_RECLAIMED_SCRATCH'
    )
    $originalEnvironment = @{}
    foreach ($name in $envNames) {
        $originalEnvironment[$name] = [Environment]::GetEnvironmentVariable($name, 'Process')
    }

    $runTemp = Join-Path $scratchRoot 'tmp'
    $goTemp = Join-Path $scratchRoot 'go-tmp'
    foreach ($directory in @($scratchRoot, $runTemp, $goTemp)) {
        New-Item -ItemType Directory -Path $directory -Force | Out-Null
    }
    $markerPath = Join-Path $scratchRoot '.bhg-build-owned.json'
    $marker = [pscustomobject]@{ Product = 'BHG'; Role = 'build-scratch'; Owner = $settings.Owner; RunId = $runId; ProcessId = $PID; ProcessStartUtcTicks = $startTicks; CreatedUtc = [DateTime]::UtcNow.ToString('o') }
    $marker | ConvertTo-Json -Depth 3 | Set-Content -LiteralPath $markerPath -Encoding UTF8

    $env:GOCACHE = Join-Path $settings.BuildRoot 'cache\go'
    $env:GOTMPDIR = $goTemp
    $env:TEMP = $runTemp
    $env:TMP = $runTemp
    $env:NUGET_PACKAGES = (Join-Path $settings.BuildRoot 'cache\nuget\packages').TrimEnd('\') + '\'
    $env:NUGET_HTTP_CACHE_PATH = Join-Path $settings.BuildRoot 'cache\nuget-http'
    $env:DOTNET_CLI_HOME = Join-Path $settings.BuildRoot 'cache\dotnet-cli'
    $env:UseSharedCompilation = 'false'
    $env:MSBUILDDISABLENODEREUSE = '1'
    $env:npm_config_cache = Join-Path $settings.BuildRoot 'cache\npm'
    $env:BHG_BUILD_SCOPE_ACTIVE = '1'
    $env:BHG_BUILD_ROOT = $settings.BuildRoot
    $env:BHG_BUILD_RUN_ID = $runId
    $env:BHG_BUILD_OUTPUT_DIR = $outputRoot
    $env:BHG_BUILD_UNPACKED_DIR = $unpackedRoot
    $env:BHG_BUILD_DATA_ROOT = Join-Path $settings.BuildRoot 'dev-data'
    $env:BHG_BUILD_C_FREE_GIB = [string]$capacity.CFreeGiB
    $env:BHG_BUILD_RECLAIMED_SCRATCH = [string]$reclaimedLegacyScratch

    return [pscustomobject]@{
        Mode = 'local'
        IsNested = $false
        JobName = $JobName
        RunId = $runId
        ReservationId = $reservationId
        ProcessId = $PID
        ProcessStartUtcTicks = $startTicks
        Settings = $settings
        Capacity = $capacity
        ReclaimedLegacyScratch = $reclaimedLegacyScratch
        ReclaimedStaleRunScratch = $reclaimedStaleRunScratch
        ScratchRoot = $scratchRoot
        RetainScratch = $false
        OutputDirectory = $outputRoot
        UnpackedDirectory = $unpackedRoot
        OriginalEnvironment = $originalEnvironment
        StartedUtc = [DateTime]::UtcNow.ToString('o')
    }
}

function Exit-BhgBuildScope {
    [CmdletBinding()]
    param(
        [Parameter(Mandatory = $true)]$Scope,
        [int]$ExitCode = 0
    )

    if ($Scope.Mode -ne 'local' -or $Scope.IsNested) {
        return
    }

    $cleanupStatus = 'not-needed'
    try {
        $settings = $Scope.Settings
        $stateLock = Get-BhgStateLock -Settings $settings
        try {
            $live = @(Get-BhgLiveReservations -Reservations (Read-BhgReservations -Settings $settings))
            $remaining = @($live | Where-Object {$_.ReservationId -ne $Scope.ReservationId})
            Write-BhgReservations -Settings $settings -Reservations $remaining
        }
        finally {
            $stateLock.Dispose()
        }

        $scratch = [System.IO.Path]::GetFullPath($Scope.ScratchRoot).TrimEnd('\')
        $resolvedRoot = [System.IO.Path]::GetFullPath($settings.BuildRoot).TrimEnd('\')
        if (-not $scratch.StartsWith((Join-Path $resolvedRoot 'runs') + '\', [System.StringComparison]::OrdinalIgnoreCase)) {
            throw "Refusing to clean BHG scratch outside the configured runs directory: $scratch"
        }
        if (Test-Path -LiteralPath $scratch -PathType Container) {
            $item = Get-Item -LiteralPath $scratch -Force
            if (([int]$item.Attributes -band [int][System.IO.FileAttributes]::ReparsePoint) -ne 0) {
                throw "Refusing to clean BHG scratch reparse point: $scratch"
            }
            $markerPath = Join-Path $scratch '.bhg-build-owned.json'
            if (-not (Test-Path -LiteralPath $markerPath -PathType Leaf)) {
                throw "Refusing to clean unmarked BHG scratch: $scratch"
            }
            $marker = Get-Content -LiteralPath $markerPath -Raw -Encoding UTF8 | ConvertFrom-Json
            if ($marker.Product -ne 'BHG' -or $marker.Role -ne 'build-scratch' -or $marker.RunId -ne $Scope.RunId -or [int]$marker.ProcessId -ne [int]$Scope.ProcessId -or [long]$marker.ProcessStartUtcTicks -ne [long]$Scope.ProcessStartUtcTicks) {
                throw "BHG scratch ownership marker does not match this run: $scratch"
            }
            $procs = Get-CimInstance Win32_Process
            $refs = @($procs | Where-Object {
                $_.ProcessId -ne $PID -and ((($_.ExecutablePath) -and $_.ExecutablePath.StartsWith($scratch, [System.StringComparison]::OrdinalIgnoreCase)) -or (($_.CommandLine) -and $_.CommandLine.IndexOf($scratch, [System.StringComparison]::OrdinalIgnoreCase) -ge 0))
            })
            if ($Scope.RetainScratch) {
                $cleanupStatus = 'retained-registered-worktree'
            }
            elseif ($refs.Count -gt 0) {
                $cleanupStatus = 'retained-active-process-reference'
            }
            else {
                if (Test-BhgContainsReparsePoint -Path $scratch) {
                    $cleanupStatus = 'retained-nested-reparse-point'
                }
                else {
                    Remove-Item -LiteralPath $scratch -Recurse -Force
                    $cleanupStatus = if (Test-Path -LiteralPath $scratch) { 'cleanup-incomplete' } else { 'cleaned' }
                }
            }
        }
    }
    catch {
        $cleanupStatus = 'retained-error: ' + $_.Exception.Message
        Write-Warning "BHG build scope cleanup did not remove scratch: $cleanupStatus"
    }
    finally {
        foreach ($name in $Scope.OriginalEnvironment.Keys) {
            [Environment]::SetEnvironmentVariable($name, $Scope.OriginalEnvironment[$name], 'Process')
        }
        $receiptPath = Join-Path (Join-Path $Scope.Settings.BuildRoot 'logs') ($Scope.RunId + '.json')
        $runReceipt = [pscustomobject]@{
            Product = 'BHG'
            RunId = $Scope.RunId
            JobName = $Scope.JobName
            ProcessId = $Scope.ProcessId
            StartedUtc = $Scope.StartedUtc
            CompletedUtc = [DateTime]::UtcNow.ToString('o')
            ExitCode = $ExitCode
            CFreeAtStartGiB = $Scope.Capacity.CFreeGiB
            ExpectedCUseGiB = $Scope.Capacity.ExpectedCUseGiB
            OtherReservationsGiB = $Scope.Capacity.OtherReservationsGiB
            ProjectedCFreeGiB = $Scope.Capacity.ProjectedFreeGiB
            MinCFreeGiB = $Scope.Capacity.MinimumGiB
            ReclaimedLegacyScratch = $Scope.ReclaimedLegacyScratch
            ReclaimedStaleRunScratch = $Scope.ReclaimedStaleRunScratch
            GOCACHE = Join-Path $Scope.Settings.BuildRoot 'cache\go'
            GOTMPDIR = 'per-run T: scratch'
            TEMP = 'per-run T: scratch'
            TMP = 'per-run T: scratch'
            OutputDirectory = $Scope.OutputDirectory
            UnpackedDirectory = $Scope.UnpackedDirectory
            ScratchCleanup = $cleanupStatus
        }
        try {
            $runReceipt | ConvertTo-Json -Depth 4 | Set-Content -LiteralPath $receiptPath -Encoding UTF8
        }
        catch {
            Write-Warning "Could not retain BHG build receipt at '$receiptPath': $($_.Exception.Message)"
        }
    }
}
