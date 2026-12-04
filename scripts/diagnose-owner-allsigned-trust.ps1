[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [switch]$ConfirmSyntheticOnly,

    [Parameter(Mandatory = $true)]
    [string]$ReportPath
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$testId = [Guid]::NewGuid().ToString('N')
$tempRoot = $null
$storeWorkerPath = $null
$noPublisher = $null
$publisherOnly = $null
$policyAttribution = 'Inconclusive: execution-policy scopes were not read.'
$policies = @()
$groupPolicyOverrides = @()
$certificates = [System.Collections.Generic.List[object]]::new()
$publisherAddAttempted = $false
$publisherWorkerExited = $true
$trustWorkerAliveOrUnknown = $false
$cleanupVerified = $true
$preserveTempRoot = $false
$stage = 'startup'
$hardFailure = $null
$results = [ordered]@{
    no_publisher = $null
    trusted_publisher_only = $null
}
$storeOperations = [System.Collections.Generic.List[object]]::new()

function ConvertTo-WindowsArgument {
    param([Parameter(Mandatory = $true)][AllowEmptyString()][string]$Value)

    $builder = [System.Text.StringBuilder]::new()
    [void]$builder.Append('"')
    $backslashes = 0
    foreach ($character in $Value.ToCharArray()) {
        if ($character -eq '\') {
            $backslashes++
            continue
        }
        if ($character -eq '"') {
            [void]$builder.Append(('\' * ((2 * $backslashes) + 1)))
            [void]$builder.Append('"')
            $backslashes = 0
            continue
        }
        [void]$builder.Append(('\' * $backslashes))
        [void]$builder.Append($character)
        $backslashes = 0
    }
    [void]$builder.Append(('\' * (2 * $backslashes)))
    [void]$builder.Append('"')
    return $builder.ToString()
}

function Write-StoreWorker {
    $workerPath = Join-Path $tempRoot 'owner-trust-store-worker.ps1'
    $workerBody = @'
param(
    [Parameter(Mandatory = $true)][ValidateSet('My', 'Root', 'TrustedPublisher')][string]$StoreName,
    [Parameter(Mandatory = $true)][ValidateSet('Inspect', 'Add', 'Remove')][string]$Action,
    [Parameter(Mandatory = $true)][string]$CertificatePath,
    [Parameter(Mandatory = $true)][string]$Thumbprint
)

$ErrorActionPreference = 'Stop'
$script:currentStage = 'worker.start'
function Write-Stage([string]$Name) {
    $script:currentStage = $Name
    [Console]::Out.WriteLine("BHG_TRUST_STAGE=$Name")
}
function Write-ErrorDetail([string]$Name, [System.Exception]$Exception) {
    [Console]::Error.WriteLine("BHG_TRUST_ERROR_STAGE=$Name")
    [Console]::Error.WriteLine("BHG_TRUST_HRESULT=0x{0:X8}" -f ($Exception.HResult -band 0xffffffffL))
    if ($Exception -is [System.ComponentModel.Win32Exception]) {
        [Console]::Error.WriteLine("BHG_TRUST_WIN32=$($Exception.NativeErrorCode)")
    }
    [Console]::Error.WriteLine("BHG_TRUST_ERROR=$($Exception.GetType().FullName): $($Exception.Message)")
}

$store = $null
try {
    if ($Thumbprint -notmatch '^[0-9A-Fa-f]{40}$') { throw 'Expected a SHA-1 certificate thumbprint.' }
    if ($StoreName -eq 'Root' -and $Action -ne 'Inspect') {
        throw 'The CurrentUser Root store is read-only in this diagnostic.'
    }
    if ($StoreName -eq 'My' -and $Action -ne 'Inspect' -and $Action -ne 'Remove') {
        throw 'The CurrentUser My store is limited to inspection and exact cleanup.'
    }
    if ($StoreName -eq 'TrustedPublisher' -and $Action -ne 'Inspect' -and $Action -ne 'Add' -and $Action -ne 'Remove') {
        throw 'Unsupported TrustedPublisher operation.'
    }

    Write-Stage "$StoreName.$Action.open.begin"
    $openFlags = if ($Action -eq 'Inspect') {
        [System.Security.Cryptography.X509Certificates.OpenFlags]::ReadOnly
    }
    else {
        [System.Security.Cryptography.X509Certificates.OpenFlags]::ReadWrite
    }
    $store = [System.Security.Cryptography.X509Certificates.X509Store]::new(
        $StoreName,
        [System.Security.Cryptography.X509Certificates.StoreLocation]::CurrentUser)
    $store.Open($openFlags)
    Write-Stage "$StoreName.$Action.open.complete"

    $expected = [System.Security.Cryptography.X509Certificates.X509Certificate2]::new($CertificatePath)
    try {
        if ($expected.Thumbprint -ne $Thumbprint) { throw 'Certificate file thumbprint did not match the requested exact thumbprint.' }
        $matches = $store.Certificates.Find(
            [System.Security.Cryptography.X509Certificates.X509FindType]::FindByThumbprint,
            $Thumbprint,
            $false)
        if ($matches.Count -gt 1) { throw "Found $($matches.Count) certificates with the exact thumbprint." }
        if ($matches.Count -eq 1 -and
            [Convert]::ToBase64String($matches[0].RawData) -ne [Convert]::ToBase64String($expected.RawData)) {
            throw 'The exact thumbprint already exists with different certificate bytes.'
        }

        if ($Action -eq 'Inspect') {
            Write-Stage "$StoreName.$Action.readback.present=$($matches.Count -eq 1)"
            exit 0
        }

        if ($Action -eq 'Add') {
            if ($matches.Count -ne 0) { throw "Refusing to add a pre-existing certificate in CurrentUser\$StoreName." }
            Write-Stage "$StoreName.add.begin"
            $publicCertificate = [System.Security.Cryptography.X509Certificates.X509Certificate2]::new($expected.RawData)
            try { $store.Add($publicCertificate) } finally { $publicCertificate.Dispose() }
            Write-Stage "$StoreName.add.complete"
        }
        elseif ($Action -eq 'Remove') {
            if ($matches.Count -eq 1) {
                Write-Stage "$StoreName.remove.begin"
                if ($StoreName -eq 'My') {
                    $store.Close()
                    $store.Dispose()
                    $store = $null
                    $providerPath = "Cert:\CurrentUser\My\$Thumbprint"
                    $providerCertificate = Get-Item -LiteralPath $providerPath
                    if ([Convert]::ToBase64String($providerCertificate.RawData) -ne [Convert]::ToBase64String($expected.RawData)) {
                        throw 'The CurrentUser My certificate provider returned different certificate bytes.'
                    }
                    Remove-Item -LiteralPath $providerPath -Force
                }
                else {
                    $store.Remove($matches[0])
                }
                Write-Stage "$StoreName.remove.complete"
            }
        }
    }
    finally {
        $expected.Dispose()
    }
    if ($null -ne $store) {
        $store.Close()
        $store.Dispose()
        $store = $null
    }

    $verifyStore = [System.Security.Cryptography.X509Certificates.X509Store]::new(
        $StoreName,
        [System.Security.Cryptography.X509Certificates.StoreLocation]::CurrentUser)
    try {
        $verifyStore.Open([System.Security.Cryptography.X509Certificates.OpenFlags]::ReadOnly)
        Write-Stage "$StoreName.$Action.readback.begin"
        $remaining = $verifyStore.Certificates.Find(
            [System.Security.Cryptography.X509Certificates.X509FindType]::FindByThumbprint,
            $Thumbprint,
            $false)
        if ($remaining.Count -gt 1) { throw "Readback found $($remaining.Count) exact-thumbprint certificates." }
        if ($remaining.Count -eq 1) {
            $verifyExpected = [System.Security.Cryptography.X509Certificates.X509Certificate2]::new($CertificatePath)
            try {
                if ([Convert]::ToBase64String($remaining[0].RawData) -ne [Convert]::ToBase64String($verifyExpected.RawData)) {
                    throw 'Readback found different certificate bytes for the exact thumbprint.'
                }
            }
            finally {
                $verifyExpected.Dispose()
            }
        }
        $shouldBePresent = $Action -eq 'Add'
        if (($remaining.Count -eq 1) -ne $shouldBePresent) {
            throw "Exact-thumbprint readback mismatch: expected_present=$shouldBePresent count=$($remaining.Count)."
        }
        Write-Stage "$StoreName.$Action.readback.present=$($remaining.Count -eq 1)"
    }
    finally {
        $verifyStore.Close()
        $verifyStore.Dispose()
    }
    exit 0
}
catch {
    Write-ErrorDetail -Name $script:currentStage -Exception $_.Exception
    exit 1
}
finally {
    if ($null -ne $store) {
        $store.Close()
        $store.Dispose()
    }
}
'@
    [System.IO.File]::WriteAllText($workerPath, $workerBody, [System.Text.UTF8Encoding]::new($false))
    return $workerPath
}

function Invoke-StoreWorker {
    param(
        [Parameter(Mandatory = $true)][ValidateSet('My', 'Root', 'TrustedPublisher')][string]$StoreName,
        [Parameter(Mandatory = $true)][ValidateSet('Inspect', 'Add', 'Remove')][string]$Action,
        [Parameter(Mandatory = $true)][string]$CertificatePath,
        [Parameter(Mandatory = $true)][string]$Thumbprint,
        [int]$TimeoutMilliseconds = 20000
    )

    if ($StoreName -eq 'Root' -and $Action -ne 'Inspect') {
        throw 'Internal safety check: the CurrentUser Root store is read-only in this diagnostic.'
    }
    $stdoutPath = Join-Path $tempRoot ([Guid]::NewGuid().ToString('N') + '.stdout.txt')
    $stderrPath = Join-Path $tempRoot ([Guid]::NewGuid().ToString('N') + '.stderr.txt')
    $arguments = @(
        '-NoLogo', '-NoProfile', '-NonInteractive', '-ExecutionPolicy', 'Bypass', '-File', $storeWorkerPath,
        '-StoreName', $StoreName, '-Action', $Action, '-CertificatePath', $CertificatePath, '-Thumbprint', $Thumbprint
    ) | ForEach-Object { ConvertTo-WindowsArgument -Value $_ }
    $operation = [ordered]@{
        StoreName = $StoreName
        Action = $Action
        TimedOut = $false
        WorkerExited = $false
        ExitCode = $null
        WorkerProcessId = $null
        LastStage = $null
        Present = $null
        Stdout = ''
        Stderr = ''
        Win32ErrorCode = $null
        HResult = $null
        RejectionEvidence = $null
    }
    $process = $null
    try {
        $powerShellPath = Join-Path $env:WINDIR 'System32\WindowsPowerShell\v1.0\powershell.exe'
        $process = Start-Process -FilePath $powerShellPath -ArgumentList ($arguments -join ' ') -PassThru -NoNewWindow `
            -RedirectStandardOutput $stdoutPath -RedirectStandardError $stderrPath
        $operation.WorkerProcessId = $process.Id
        $operation.WorkerExited = $process.WaitForExit($TimeoutMilliseconds)
        if (-not $operation.WorkerExited) {
            $operation.TimedOut = $true
            try {
                $process.Kill()
                $operation.WorkerExited = $process.WaitForExit(5000)
            }
            catch {
                $operation.Stderr = "Worker termination error: $($_.Exception.Message)"
            }
        }
        if (-not $operation.WorkerExited) { $script:trustWorkerAliveOrUnknown = $true }
        if ($operation.WorkerExited) {
            $process.Refresh()
            $operation.ExitCode = $process.ExitCode
        }
        $operation.Stdout = if (Test-Path -LiteralPath $stdoutPath) { Get-Content -LiteralPath $stdoutPath -Raw } else { '' }
        $operation.Stderr += if (Test-Path -LiteralPath $stderrPath) { Get-Content -LiteralPath $stderrPath -Raw } else { '' }
        $stageMatches = [regex]::Matches($operation.Stdout, '(?m)^BHG_TRUST_STAGE=(?<stage>[^\r\n]+)')
        if ($stageMatches.Count -gt 0) { $operation.LastStage = $stageMatches[$stageMatches.Count - 1].Groups['stage'].Value }
        $presentMatch = [regex]::Match($operation.Stdout, '(?m)^' + [regex]::Escape($StoreName) + '\.' + [regex]::Escape($Action) + '\.(?:inspect|readback)\.present=(?<present>true|false)$')
        if ($presentMatch.Success) { $operation.Present = [bool]::Parse($presentMatch.Groups['present'].Value) }
        $win32Match = [regex]::Match($operation.Stderr, '(?m)^BHG_TRUST_WIN32=(?<code>\d+)')
        if ($win32Match.Success) { $operation.Win32ErrorCode = [int]$win32Match.Groups['code'].Value }
        $hresultMatch = [regex]::Match($operation.Stderr, '(?m)^BHG_TRUST_HRESULT=(?<code>0x[0-9A-Fa-f]{8})')
        if ($hresultMatch.Success) { $operation.HResult = $hresultMatch.Groups['code'].Value }
        $result = [pscustomobject]$operation
        $storeOperations.Add($result)
        return $result
    }
    catch {
        if ($null -ne $process) {
            try {
                if (-not $process.HasExited) {
                    $process.Kill()
                    $null = $process.WaitForExit(5000)
                }
                $operation.WorkerExited = $process.HasExited
                if (-not $operation.WorkerExited) {
                    $script:trustWorkerAliveOrUnknown = $true
                    $operation.TimedOut = $true
                }
                elseif ($null -eq $operation.ExitCode) { $operation.ExitCode = $process.ExitCode }
            }
            catch {
                $script:trustWorkerAliveOrUnknown = $true
                $operation.Stderr += "Worker state/termination error: $($_.Exception.Message)"
            }
        }
        else {
            $script:trustWorkerAliveOrUnknown = $true
        }
        $operation.Stderr += "Worker launch/collection exception: $($_.Exception.GetType().FullName): $($_.Exception.Message)"
        $operation.HResult = ('0x{0:X8}' -f ($_.Exception.HResult -band 0xffffffffL))
        if ($_.Exception -is [System.ComponentModel.Win32Exception]) { $operation.Win32ErrorCode = $_.Exception.NativeErrorCode }
        $result = [pscustomobject]$operation
        $storeOperations.Add($result)
        return $result
    }
    finally {
        if ($null -ne $process) { $process.Dispose() }
        if ($operation.WorkerExited) { Remove-Item -LiteralPath $stdoutPath, $stderrPath -Force -ErrorAction SilentlyContinue }
    }
}

function Assert-StoreWorkerSuccess {
    param([Parameter(Mandatory = $true)][object]$Result)
    if ($Result.TimedOut -or -not $Result.WorkerExited -or $Result.ExitCode -ne 0) {
        throw "Store diagnostic failed: store=$($Result.StoreName) action=$($Result.Action) timeout=$($Result.TimedOut) worker_exited=$($Result.WorkerExited) exit=$($Result.ExitCode) stage='$($Result.LastStage)' win32=$($Result.Win32ErrorCode) hresult=$($Result.HResult) stdout='$($Result.Stdout)' stderr='$($Result.Stderr)'"
    }
}

function New-SyntheticCodeSigningCertificate {
    param([Parameter(Mandatory = $true)][string]$Label)

    $certificate = New-SelfSignedCertificate -Type CodeSigningCert `
        -Subject "CN=BHG AllSigned Trust Diagnostic $testId $Label" `
        -CertStoreLocation 'Cert:\CurrentUser\My' -KeyAlgorithm RSA -KeyLength 2048 `
        -HashAlgorithm SHA256 -KeyExportPolicy NonExportable -NotAfter (Get-Date).AddDays(1)
    $certPath = Join-Path $tempRoot "$Label.cer"
    $entry = [pscustomobject]@{ Label = $Label; Certificate = $certificate; Path = $certPath }
    $certificates.Add($entry)
    Export-Certificate -Cert $certificate -FilePath $certPath | Out-Null
    return $entry
}

function Test-RootAbsence {
    param([Parameter(Mandatory = $true)][object]$Entry, [Parameter(Mandatory = $true)][string]$When)
    $rootState = Invoke-StoreWorker -StoreName 'Root' -Action 'Inspect' -CertificatePath $Entry.Path -Thumbprint $Entry.Certificate.Thumbprint
    Assert-StoreWorkerSuccess -Result $rootState
    if ($rootState.Present) { throw "Synthetic certificate unexpectedly exists in CurrentUser Root at $When; refusing to interpret the run." }
    return [pscustomobject]@{ When = $When; Present = $rootState.Present; LastStage = $rootState.LastStage; HResult = $rootState.HResult; Win32ErrorCode = $rootState.Win32ErrorCode }
}

function New-SignedMarkerScript {
    param([Parameter(Mandatory = $true)][object]$Entry)

    $scriptPath = Join-Path $tempRoot "$($Entry.Label)-marker.ps1"
    $markerPath = Join-Path $tempRoot "$($Entry.Label)-executed.txt"
    $body = "param([Parameter(Mandatory=`$true)][string]`$MarkerPath)`n[System.IO.File]::WriteAllText(`$MarkerPath, 'executed')`n"
    [System.IO.File]::WriteAllText($scriptPath, $body, [System.Text.UTF8Encoding]::new($false))
    $signed = Set-AuthenticodeSignature -LiteralPath $scriptPath -Certificate $Entry.Certificate -HashAlgorithm SHA256
    if ($signed.Status -notin @(
        [System.Management.Automation.SignatureStatus]::Valid,
        [System.Management.Automation.SignatureStatus]::NotTrusted
    ) -or
        $signed.SignerCertificate.Thumbprint -ne $Entry.Certificate.Thumbprint) {
        throw "Synthetic $($Entry.Label) script signature readback failed: status=$($signed.Status) status_message=$($signed.StatusMessage) signer=$($signed.SignerCertificate.Thumbprint)."
    }
    return [pscustomobject]@{
        Path = $scriptPath
        MarkerPath = $markerPath
        SignatureStatus = $signed.Status.ToString()
        SignatureStatusMessage = $signed.StatusMessage
        SignerThumbprint = $signed.SignerCertificate.Thumbprint
    }
}

function Invoke-AllSignedMarker {
    param([Parameter(Mandatory = $true)][object]$MarkerScript)

    $stdoutPath = Join-Path $tempRoot ([Guid]::NewGuid().ToString('N') + '.allsigned.stdout.txt')
    $stderrPath = Join-Path $tempRoot ([Guid]::NewGuid().ToString('N') + '.allsigned.stderr.txt')
    $arguments = @('-NoLogo', '-NoProfile', '-NonInteractive', '-ExecutionPolicy', 'AllSigned', '-File', $MarkerScript.Path, '-MarkerPath', $MarkerScript.MarkerPath) |
        ForEach-Object { ConvertTo-WindowsArgument -Value $_ }
    $result = [ordered]@{
        RequestedExecutionPolicy = 'AllSigned'
        TimedOut = $false
        ProcessId = $null
        ExitCode = $null
        WorkerExited = $false
        MarkerCreated = $false
        Stdout = ''
        Stderr = ''
        Win32ErrorCode = $null
        HResult = $null
    }
    $process = $null
    try {
        $powerShellPath = Join-Path $env:WINDIR 'System32\WindowsPowerShell\v1.0\powershell.exe'
        $process = Start-Process -FilePath $powerShellPath -ArgumentList ($arguments -join ' ') -PassThru -NoNewWindow `
            -RedirectStandardOutput $stdoutPath -RedirectStandardError $stderrPath
        $result.ProcessId = $process.Id
        $result.WorkerExited = $process.WaitForExit(30000)
        if (-not $result.WorkerExited) {
            $result.TimedOut = $true
            try {
                $process.Kill()
                $result.WorkerExited = $process.WaitForExit(5000)
            }
            catch {
                $result.Stderr = "Child PowerShell termination error: $($_.Exception.Message)"
            }
        }
        if (-not $result.WorkerExited) { $script:trustWorkerAliveOrUnknown = $true }
        if ($result.WorkerExited) {
            $process.Refresh()
            $result.ExitCode = $process.ExitCode
        }
        $result.Stdout += if (Test-Path -LiteralPath $stdoutPath) { Get-Content -LiteralPath $stdoutPath -Raw } else { '' }
        $result.Stderr += if (Test-Path -LiteralPath $stderrPath) { Get-Content -LiteralPath $stderrPath -Raw } else { '' }
        $result.MarkerCreated = Test-Path -LiteralPath $MarkerScript.MarkerPath -PathType Leaf
        $win32Match = [regex]::Match($result.Stderr, '(?i)win32\s*error\s*(?<code>\d+)')
        if ($win32Match.Success) { $result.Win32ErrorCode = [int]$win32Match.Groups['code'].Value }
        $hresultMatch = [regex]::Match($result.Stderr, '(?i)0x(?<code>[0-9A-F]{8})')
        if ($hresultMatch.Success) { $result.HResult = '0x' + $hresultMatch.Groups['code'].Value }
        if ($result.TimedOut) { $result.Outcome = 'TimedOut' }
        elseif ($result.ExitCode -eq 0 -and $result.MarkerCreated) { $result.Outcome = 'Accepted' }
        elseif ($result.ExitCode -ne 0 -and -not $result.MarkerCreated) { $result.Outcome = 'Denied' }
        else { $result.Outcome = 'Ambiguous' }
        if ($result.Outcome -eq 'Denied') {
            $policyDenialPattern = '(?i)(not digitally signed|certificate.{0,80}(not trusted|untrusted)|execution of scripts is disabled|untrusted publisher|read and prompt function is not available|cannot be loaded because.{0,80}execution)'
            $combinedOutput = $result.Stdout + "`n" + $result.Stderr
            $result.RejectionEvidence = if ($combinedOutput -match $policyDenialPattern) {
                'ExecutionPolicyTrustRejection'
            }
            else {
                'UnclassifiedProcessFailure'
            }
        }
        elseif ($result.Outcome -eq 'Accepted') {
            $result.RejectionEvidence = 'NotApplicable'
        }
        return [pscustomobject]$result
    }
    catch {
        if ($null -ne $process) {
            try {
                if (-not $process.HasExited) {
                    $process.Kill()
                    $null = $process.WaitForExit(5000)
                }
                $result.WorkerExited = $process.HasExited
                if (-not $result.WorkerExited) {
                    $script:trustWorkerAliveOrUnknown = $true
                    $result.TimedOut = $true
                }
                elseif ($null -eq $result.ExitCode) { $result.ExitCode = $process.ExitCode }
            }
            catch {
                $script:trustWorkerAliveOrUnknown = $true
                $result.Stderr += "Child PowerShell state/termination error: $($_.Exception.Message)"
            }
        }
        else {
            $script:trustWorkerAliveOrUnknown = $true
        }
        $result.Stderr += "Child launch/collection exception: $($_.Exception.GetType().FullName): $($_.Exception.Message)"
        $result.HResult = ('0x{0:X8}' -f ($_.Exception.HResult -band 0xffffffffL))
        if ($_.Exception -is [System.ComponentModel.Win32Exception]) { $result.Win32ErrorCode = $_.Exception.NativeErrorCode }
        $result.Outcome = 'LaunchError'
        return [pscustomobject]$result
    }
    finally {
        if ($null -ne $process) { $process.Dispose() }
        if ($result.WorkerExited) { Remove-Item -LiteralPath $stdoutPath, $stderrPath -Force -ErrorAction SilentlyContinue }
    }
}

$currentStage = 'initialize'
try {
    if (-not $ConfirmSyntheticOnly) { throw 'Explicit synthetic-only confirmation is required.' }
    if ([Environment]::OSVersion.Platform -ne [PlatformID]::Win32NT) { throw 'This diagnostic is Windows-only.' }
    if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_OS -ne 'Windows' -or -not $env:RUNNER_TEMP) {
        throw 'Run this diagnostic only through its disposable Windows GitHub Actions workflow; direct desktop execution is refused.'
    }
    if ($env:GITHUB_SHA -notmatch '^[0-9a-f]{40}$') { throw 'The GitHub Actions run did not provide a full candidate commit SHA.' }
    if ([IntPtr]::Size -ne 8) { throw 'Run this diagnostic in native 64-bit Windows PowerShell.' }
    if (-not $env:WINDIR -or -not (Test-Path -LiteralPath (Join-Path $env:WINDIR 'System32\WindowsPowerShell\v1.0\powershell.exe'))) {
        throw 'The native Windows PowerShell 5.1 executable is unavailable.'
    }

    $tempBase = $env:RUNNER_TEMP
    $tempRoot = Join-Path ([System.IO.Path]::GetFullPath($tempBase)) ('bhg-allsigned-trust-' + $testId)
    [System.IO.Directory]::CreateDirectory($tempRoot) | Out-Null
    $storeWorkerPath = Write-StoreWorker

    $reportFullPath = [System.IO.Path]::GetFullPath($ReportPath)
    $tempPrefix = [System.IO.Path]::GetFullPath($tempBase).TrimEnd('\') + '\'
    if (-not $reportFullPath.StartsWith($tempPrefix, [System.StringComparison]::OrdinalIgnoreCase) -or
        [System.IO.Path]::GetExtension($reportFullPath) -ne '.json') {
        throw 'ReportPath must be a new .json file under RUNNER_TEMP or TEMP.'
    }
    if (Test-Path -LiteralPath $reportFullPath) { throw 'Refusing to overwrite an existing report.' }

    $stage = 'execution-policy-inspection'
    $policies = @(Get-ExecutionPolicy -List | ForEach-Object {
        [pscustomobject]@{ Scope = $_.Scope.ToString(); Policy = $_.ExecutionPolicy.ToString() }
    })
    $groupPolicyOverrides = @($policies | Where-Object { $_.Scope -in @('MachinePolicy', 'UserPolicy') -and $_.Policy -ne 'Undefined' })
    $policyAttribution = if ($groupPolicyOverrides.Count -eq 0 -or @($groupPolicyOverrides | Where-Object { $_.Policy -ne 'AllSigned' }).Count -eq 0) {
        'Process AllSigned can be interpreted without a broader Group Policy override.'
    }
    else {
        'Inconclusive: MachinePolicy or UserPolicy overrides the requested Process AllSigned policy.'
    }

    $stage = 'create-no-publisher-signer'
    $noPublisher = New-SyntheticCodeSigningCertificate -Label 'no-publisher'
    $noPublisherRootBefore = Test-RootAbsence -Entry $noPublisher -When 'before-no-publisher-test'
    $noPublisherScript = New-SignedMarkerScript -Entry $noPublisher
    $stage = 'run-no-publisher-control'
    $noPublisherResult = Invoke-AllSignedMarker -MarkerScript $noPublisherScript
    $noPublisherRootAfter = Test-RootAbsence -Entry $noPublisher -When 'after-no-publisher-test'
    $results.no_publisher = [pscustomobject]@{
        SignerThumbprint = $noPublisher.Certificate.Thumbprint
        SignatureStatus = $noPublisherScript.SignatureStatus
        SignerReadbackThumbprint = $noPublisherScript.SignerThumbprint
        RootBefore = $noPublisherRootBefore
        Execution = $noPublisherResult
        RootAfter = $noPublisherRootAfter
    }
    if ($noPublisherResult.Outcome -ne 'Denied' -or
        $noPublisherResult.RejectionEvidence -ne 'ExecutionPolicyTrustRejection') {
        $results.trusted_publisher_only_skipped = 'The no-publisher control did not establish an AllSigned trust denial.'
    }
    else {
        $stage = 'create-trusted-publisher-only-signer'
        $publisherOnly = New-SyntheticCodeSigningCertificate -Label 'trusted-publisher-only'
        $publisherRootBefore = Test-RootAbsence -Entry $publisherOnly -When 'before-trusted-publisher-add'
        $publisherScript = New-SignedMarkerScript -Entry $publisherOnly
        $stage = 'add-exact-current-user-trustedpublisher-certificate'
        $publisherAddAttempted = $true
        $publisherAdd = Invoke-StoreWorker -StoreName 'TrustedPublisher' -Action 'Add' -CertificatePath $publisherOnly.Path -Thumbprint $publisherOnly.Certificate.Thumbprint
        $publisherWorkerExited = $publisherAdd.WorkerExited
        Assert-StoreWorkerSuccess -Result $publisherAdd
        if (-not $publisherAdd.Present) { throw 'TrustedPublisher exact-certificate readback did not prove the synthetic signer was added.' }
        $publisherImportedState = Invoke-StoreWorker -StoreName 'TrustedPublisher' -Action 'Inspect' -CertificatePath $publisherOnly.Path -Thumbprint $publisherOnly.Certificate.Thumbprint
        Assert-StoreWorkerSuccess -Result $publisherImportedState
        if (-not $publisherImportedState.Present) { throw 'TrustedPublisher read-only inspection did not find the exact synthetic signer.' }
        $publisherRootAfterAdd = Test-RootAbsence -Entry $publisherOnly -When 'after-trusted-publisher-add-before-test'

        $stage = 'run-trustedpublisher-only-case'
        $publisherOnlyResult = Invoke-AllSignedMarker -MarkerScript $publisherScript
        $publisherRootAfter = Test-RootAbsence -Entry $publisherOnly -When 'after-trusted-publisher-only-test'
        $results.trusted_publisher_only = [pscustomobject]@{
            SignerThumbprint = $publisherOnly.Certificate.Thumbprint
            SignatureStatus = $publisherScript.SignatureStatus
            SignerReadbackThumbprint = $publisherScript.SignerThumbprint
            TrustedPublisherAdd = $publisherAdd
            TrustedPublisherReadOnlyInspectionPresent = $publisherImportedState.Present
            RootBefore = $publisherRootBefore
            RootAfterPublisherAdd = $publisherRootAfterAdd
            Execution = $publisherOnlyResult
            RootAfter = $publisherRootAfter
        }
    }
}
catch {
    $hardFailure = [pscustomobject]@{
        Stage = $stage
        Type = $_.Exception.GetType().FullName
        Message = $_.Exception.Message
        HResult = ('0x{0:X8}' -f ($_.Exception.HResult -band 0xffffffffL))
        Win32ErrorCode = if ($_.Exception -is [System.ComponentModel.Win32Exception]) { $_.Exception.NativeErrorCode } else { $null }
    }
}
finally {
    if ($trustWorkerAliveOrUnknown) {
        $cleanupVerified = $false
        $preserveTempRoot = $true
        $results.certificate_store_cleanup_error = 'Skipped remaining trust-store cleanup to avoid overlapping a worker that did not exit.'
    }
    elseif ($publisherAddAttempted -and $publisherWorkerExited -and $null -ne $publisherOnly) {
        try {
            $publisherRemove = Invoke-StoreWorker -StoreName 'TrustedPublisher' -Action 'Remove' -CertificatePath $publisherOnly.Path -Thumbprint $publisherOnly.Certificate.Thumbprint
            Assert-StoreWorkerSuccess -Result $publisherRemove
            if ($publisherRemove.Present) { throw 'Exact TrustedPublisher certificate remained after cleanup.' }
            $results.trusted_publisher_only_cleanup = $publisherRemove
        }
        catch {
            $cleanupVerified = $false
            $results.trusted_publisher_only_cleanup_error = [pscustomobject]@{
                Message = $_.Exception.Message
                HResult = ('0x{0:X8}' -f ($_.Exception.HResult -band 0xffffffffL))
                Win32ErrorCode = if ($_.Exception -is [System.ComponentModel.Win32Exception]) { $_.Exception.NativeErrorCode } else { $null }
            }
        }
    }
    elseif ($publisherAddAttempted -and -not $publisherWorkerExited) {
        $cleanupVerified = $false
        $preserveTempRoot = $true
        $results.trusted_publisher_only_cleanup_error = 'Skipped to avoid overlapping a CurrentUser TrustedPublisher worker that did not exit.'
    }

    foreach ($entry in $certificates.ToArray()) {
        if (-not $trustWorkerAliveOrUnknown) {
            try {
                $removeMy = Invoke-StoreWorker -StoreName 'My' -Action 'Remove' -CertificatePath $entry.Path -Thumbprint $entry.Certificate.Thumbprint
                Assert-StoreWorkerSuccess -Result $removeMy
                if ($removeMy.Present) { throw "Exact CurrentUser My certificate remained for $($entry.Label)." }
                $results["$($entry.Label)_my_cleanup"] = $removeMy
            }
            catch {
                $cleanupVerified = $false
                $preserveTempRoot = $true
                $results["$($entry.Label)_my_cleanup_error"] = [pscustomobject]@{
                    Message = $_.Exception.Message
                    HResult = ('0x{0:X8}' -f ($_.Exception.HResult -band 0xffffffffL))
                    Win32ErrorCode = if ($_.Exception -is [System.ComponentModel.Win32Exception]) { $_.Exception.NativeErrorCode } else { $null }
                }
            }
        }
        else {
            $results["$($entry.Label)_my_cleanup_error"] = 'Skipped because a trust-related worker may still be active.'
        }
        if ($null -ne $entry.Certificate) { $entry.Certificate.Dispose() }
    }
}

$diagnosticStatus = 'Complete'
$contractAssessment = 'Inconclusive'
if ($null -ne $hardFailure -or -not $cleanupVerified) {
    $diagnosticStatus = 'Failed'
}
elseif ($policyAttribution.StartsWith('Inconclusive', [System.StringComparison]::Ordinal) -or
    $null -eq $results.no_publisher -or $null -eq $results.trusted_publisher_only -or
    $results.no_publisher.Execution.Outcome -ne 'Denied' -or
    $results.no_publisher.Execution.RejectionEvidence -ne 'ExecutionPolicyTrustRejection' -or
    $results.trusted_publisher_only.Execution.Outcome -in @('TimedOut', 'Ambiguous', 'LaunchError') -or
    ($results.trusted_publisher_only.Execution.Outcome -eq 'Denied' -and
        $results.trusted_publisher_only.Execution.RejectionEvidence -ne 'ExecutionPolicyTrustRejection')) {
    $diagnosticStatus = 'Inconclusive'
}
elseif ($results.trusted_publisher_only.Execution.Outcome -eq 'Accepted') {
    $contractAssessment = 'TrustedPublisherOnlyAcceptedOnThisRunner'
}
else {
    $contractAssessment = 'TrustedPublisherOnlyDeniedOnThisRunner'
}

$report = [ordered]@{
    schema_version = 1
    diagnostic_name = 'bhg-owner-allsigned-trust-contract'
    status = $diagnosticStatus
    contract_assessment = $contractAssessment
    completed_at_utc = [DateTime]::UtcNow.ToString('o')
    commit = $env:GITHUB_SHA
    runner_os = [Environment]::OSVersion.VersionString
    runner_architecture = $env:PROCESSOR_ARCHITECTURE
    powershell = [ordered]@{
        version = $PSVersionTable.PSVersion.ToString()
        edition = $PSVersionTable.PSEdition
        host = $Host.Name
        requested_child = 'Windows PowerShell 5.1 x64 -ExecutionPolicy AllSigned -NonInteractive'
        policy_attribution = $policyAttribution
        policy_scopes = $policies
        group_policy_overrides = $groupPolicyOverrides
    }
    root_policy = 'CurrentUser Root is inspected read-only before and after each child test. This script contains a worker guard that rejects every Root action except Inspect.'
    trusted_publisher_mutation = 'Only each unique synthetic public certificate is briefly added to and then removed from CurrentUser TrustedPublisher, with bounded workers and exact-thumbprint readback.'
    stages = $storeOperations
    results = $results
    failure = $hardFailure
    cleanup_verified = $cleanupVerified
    temporary_files_preserved = $preserveTempRoot
}

try {
    $reportFullPath = [System.IO.Path]::GetFullPath($ReportPath)
    $tempBase = $env:RUNNER_TEMP
    if ($tempBase) {
        $tempPrefix = [System.IO.Path]::GetFullPath($tempBase).TrimEnd('\') + '\'
        if ($reportFullPath.StartsWith($tempPrefix, [System.StringComparison]::OrdinalIgnoreCase) -and
            [System.IO.Path]::GetExtension($reportFullPath) -eq '.json' -and -not (Test-Path -LiteralPath $reportFullPath)) {
            [System.IO.File]::WriteAllText($reportFullPath, ($report | ConvertTo-Json -Depth 12), [System.Text.UTF8Encoding]::new($false))
            Write-Output "BHG_TRUST_DIAGNOSTIC_REPORT=$reportFullPath"
        }
        else {
            $diagnosticStatus = 'Failed'
            Write-Error 'The report path must be a new .json file under RUNNER_TEMP or TEMP.'
        }
    }
}
catch {
    $diagnosticStatus = 'Failed'
    Write-Error "Could not retain the trust diagnostic report: $($_.Exception.Message)"
}

if ($null -ne $tempRoot -and (Test-Path -LiteralPath $tempRoot)) {
    if ($preserveTempRoot -or -not $cleanupVerified) {
        Write-Warning "Preserving bounded synthetic diagnostic files for inspection at $tempRoot because cleanup was not fully verified."
    }
    else {
        $resolvedTempRoot = [System.IO.Path]::GetFullPath($tempRoot)
        $tempParent = $env:RUNNER_TEMP
        $resolvedTempParent = [System.IO.Path]::GetFullPath($tempParent).TrimEnd('\') + '\'
        if ($resolvedTempRoot.StartsWith($resolvedTempParent, [System.StringComparison]::OrdinalIgnoreCase) -and
            (Split-Path -Leaf $resolvedTempRoot).StartsWith('bhg-allsigned-trust-', [System.StringComparison]::OrdinalIgnoreCase)) {
            Remove-Item -LiteralPath $resolvedTempRoot -Recurse -Force
        }
    }
}

Write-Output "BHG_TRUST_DIAGNOSTIC_STATUS=$diagnosticStatus"
Write-Output "BHG_TRUST_CONTRACT_ASSESSMENT=$contractAssessment"
if ($diagnosticStatus -eq 'Failed') { exit 1 }
if ($diagnosticStatus -eq 'Inconclusive') { exit 2 }
exit 0
