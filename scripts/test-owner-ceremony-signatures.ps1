$ErrorActionPreference = 'Stop'

$testId = [Guid]::NewGuid().ToString('N')
$tempRoot = [System.IO.Path]::GetFullPath((Join-Path $env:TEMP ('bhg-owner-signature-' + $testId)))
$certificate = $null
$certificatePath = $null
$addressBookImported = $false
$addressBookLastOperation = $null
$rootImported = $false
$publisherImported = $false
$addressBookWorkerExitedBeforeCleanup = $true
$physicalRootWorkerExitedBeforeCleanup = $true
$physicalRootMutationAttempted = $false
$physicalRootCleanupVerified = $false
$physicalRootLastOperation = $null
$preserveTempRootForDiagnostic = $false
$rootWorkerExitedBeforeCleanup = $true
$publisherWorkerExitedBeforeCleanup = $true
$rootLastOperation = $null
$publisherLastOperation = $null
$tempCreated = $false
$cleanupFailures = [System.Collections.Generic.List[string]]::new()
$allSignedBodyPassed = $false
$trustStoreOperationsAllowed = $true

function Write-CertificateStoreWorker {
    $workerPath = Join-Path $tempRoot 'certificate-store-worker.ps1'
    $worker = @'
param(
    [Parameter(Mandatory = $true)][ValidateSet('AddressBook', 'My', 'Root', 'TrustedPublisher')][string]$StoreName,
    [Parameter(Mandatory = $true)][ValidateSet('Add', 'Remove')][string]$Action,
    [Parameter(Mandatory = $true)][string]$CertificatePath,
    [Parameter(Mandatory = $true)][string]$Thumbprint
)

$ErrorActionPreference = 'Stop'
$store = $null
$publicCertificate = $null
function Write-CertificateStoreStage {
    param([Parameter(Mandatory = $true)][string]$Name)
    [Console]::Out.WriteLine("BHG_CERT_STORE_STAGE=$Name")
    [Console]::Out.Flush()
}

Write-CertificateStoreStage "$StoreName.worker_started;pid=$PID"
try {
    Write-CertificateStoreStage "$StoreName.open.begin"
    $store = [System.Security.Cryptography.X509Certificates.X509Store]::new(
        $StoreName,
        [System.Security.Cryptography.X509Certificates.StoreLocation]::CurrentUser)
    $store.Open([System.Security.Cryptography.X509Certificates.OpenFlags]::ReadWrite)
    Write-CertificateStoreStage "$StoreName.open.complete"
    $publicCertificate = [System.Security.Cryptography.X509Certificates.X509Certificate2]::new($CertificatePath)
    if ($publicCertificate.HasPrivateKey -or $publicCertificate.Thumbprint -ne $Thumbprint) {
        throw 'The exported test certificate is not the exact public-only certificate expected by this store operation.'
    }
    Write-CertificateStoreStage "$StoreName.public_certificate_verified"

    if ($Action -eq 'Add') {
        Write-CertificateStoreStage "$StoreName.add.begin"
        $store.Add($publicCertificate)
        Write-CertificateStoreStage "$StoreName.add.complete"
        Write-CertificateStoreStage "$StoreName.readback.begin"
        $matches = $store.Certificates.Find(
            [System.Security.Cryptography.X509Certificates.X509FindType]::FindByThumbprint,
            $Thumbprint,
            $false)
        Write-CertificateStoreStage "$StoreName.readback.match_count=$($matches.Count)"
        if ($matches.Count -ne 1 -or $matches[0].Thumbprint -ne $Thumbprint) {
            throw "Expected exactly one matching test certificate in CurrentUser\$StoreName; found $($matches.Count)."
        }
        Write-CertificateStoreStage "$StoreName.readback.exact_thumbprint_confirmed"
    }
    else {
        Write-CertificateStoreStage "$StoreName.remove.readback.begin"
        $matches = $store.Certificates.Find(
            [System.Security.Cryptography.X509Certificates.X509FindType]::FindByThumbprint,
            $Thumbprint,
            $false)
        Write-CertificateStoreStage "$StoreName.remove.match_count=$($matches.Count)"
        foreach ($match in $matches) {
            Write-CertificateStoreStage "$StoreName.remove.exact_thumbprint.begin"
            $store.Remove($match)
            Write-CertificateStoreStage "$StoreName.remove.exact_thumbprint.complete"
        }
        Write-CertificateStoreStage "$StoreName.remove.verify.begin"
        $remaining = $store.Certificates.Find(
            [System.Security.Cryptography.X509Certificates.X509FindType]::FindByThumbprint,
            $Thumbprint,
            $false)
        Write-CertificateStoreStage "$StoreName.remove.verify.remaining=$($remaining.Count)"
        if ($remaining.Count -ne 0) {
            throw "Test-certificate cleanup left $($remaining.Count) matching entries in CurrentUser\$StoreName."
        }
        Write-CertificateStoreStage "$StoreName.remove.verify.complete"
    }
}
finally {
    if ($null -ne $publicCertificate) { $publicCertificate.Dispose() }
    if ($null -ne $store) {
        Write-CertificateStoreStage "$StoreName.close.begin"
        $store.Close()
        $store.Dispose()
        Write-CertificateStoreStage "$StoreName.close.complete"
    }
}
'@
    [System.IO.File]::WriteAllText($workerPath, $worker, [System.Text.UTF8Encoding]::new($false))
    return $workerPath
}

function Get-CertificateStoreDiagnostics {
    param(
        [Parameter(Mandatory = $true)]
        [datetime]$StartTime,
        [Parameter(Mandatory = $true)]
        [datetime]$EndTime,
        [Parameter(Mandatory = $true)]
        [string]$Thumbprint
    )

    $lines = [System.Collections.Generic.List[string]]::new()
    $lines.Add("Window UTC: $($StartTime.ToUniversalTime().ToString('o')) through $($EndTime.ToUniversalTime().ToString('o')); test thumbprint: $Thumbprint")
    $logs = @(
        [pscustomobject]@{ Name = 'Microsoft-Windows-CAPI2/Operational'; ProviderPattern = '' },
        [pscustomobject]@{ Name = 'System'; ProviderPattern = '(?i)(CAPI2|CryptSvc|Cryptographic|CryptoAPI)' }
    )

    foreach ($log in $logs) {
        try {
            $logInfo = Get-WinEvent -ListLog $log.Name -ErrorAction Stop
            if (-not $logInfo.IsEnabled) {
                $lines.Add("$($log.Name): disabled; not enabled or changed by this test.")
                continue
            }

            try {
                $events = @(Get-WinEvent -FilterHashtable @{
                    LogName = $log.Name
                    StartTime = $StartTime
                    EndTime = $EndTime
                } -MaxEvents 100 -ErrorAction Stop)
            }
            catch {
                if ($_.FullyQualifiedErrorId -match 'NoMatchingEventsFound') {
                    $events = @()
                }
                else {
                    throw
                }
            }
            if ($log.ProviderPattern) {
                $events = @($events | Where-Object { $_.ProviderName -match $log.ProviderPattern })
            }
            $lines.Add("$($log.Name): $($events.Count) relevant event(s).")
            foreach ($event in ($events | Select-Object -First 20)) {
                $message = [string]$event.Message
                $message = $message -replace '[\r\n]+', ' '
                if ($message.Length -gt 1600) { $message = $message.Substring(0, 1600) + '…' }
                $thumbprintMatch = $message -match [regex]::Escape($Thumbprint)
                $lines.Add("time=$($event.TimeCreated.ToUniversalTime().ToString('o')) id=$($event.Id) provider=$($event.ProviderName) level=$($event.LevelDisplayName) thumbprint_match=$thumbprintMatch message=$message")
            }
        }
        catch {
            $lines.Add("$($log.Name): diagnostics unavailable: $($_.Exception.Message)")
        }
    }

    return $lines -join "`n"
}

function Invoke-BoundedCertificateStore {
    param(
        [Parameter(Mandatory = $true)]
        [ValidateSet('AddressBook', 'My', 'Root', 'TrustedPublisher')]
        [string]$StoreName,
        [Parameter(Mandatory = $true)]
        [ValidateSet('Add', 'Remove')]
        [string]$Action,
        [Parameter(Mandatory = $true)]
        [string]$CertificatePath,
        [Parameter(Mandatory = $true)]
        [string]$Thumbprint,
        [int]$TimeoutMilliseconds = 0
    )

    if ($TimeoutMilliseconds -le 0) {
        $TimeoutMilliseconds = if ($Action -eq 'Add') { 60000 } else { 20000 }
    }
    $operationStartedAt = Get-Date
    $workerPath = Write-CertificateStoreWorker
    $stdoutPath = Join-Path $tempRoot ([Guid]::NewGuid().ToString('N') + '.store.stdout.txt')
    $stderrPath = Join-Path $tempRoot ([Guid]::NewGuid().ToString('N') + '.store.stderr.txt')
    $powerShellPath = Join-Path $PSHOME 'powershell.exe'
    $arguments = @(
        '-NoLogo', '-NoProfile', '-NonInteractive', '-ExecutionPolicy', 'Bypass', '-File', $workerPath,
        '-StoreName', $StoreName, '-Action', $Action, '-CertificatePath', $CertificatePath, '-Thumbprint', $Thumbprint
    )
    $argumentList = ($arguments | ForEach-Object { '"' + $_.Replace('"', '\"') + '"' }) -join ' '
    $process = Start-Process -FilePath $powerShellPath -ArgumentList $argumentList -PassThru -WindowStyle Hidden `
        -RedirectStandardOutput $stdoutPath -RedirectStandardError $stderrPath
    $workerProcessId = $process.Id
    Write-Output "Certificate-store worker started: store=$StoreName action=$Action pid=$workerProcessId timeout_ms=$TimeoutMilliseconds thumbprint=$Thumbprint"
    $timedOut = -not $process.WaitForExit($TimeoutMilliseconds)
    $terminationRequested = $false
    $workerExitedBeforeCleanup = -not $timedOut
    if ($timedOut) {
        try {
            if (-not $process.HasExited) {
                $process.Kill()
                $terminationRequested = $true
            }
        }
        catch {
            $killError = $_.Exception.Message
        }
        try {
            $workerExitedBeforeCleanup = $process.WaitForExit(5000)
        }
        catch {
            if ($killError) { $killError += ' ' }
            $killError += $_.Exception.Message
        }
        if (-not $workerExitedBeforeCleanup) {
            if ($killError) { $killError += ' ' }
            $killError += 'Worker did not exit within 5 seconds after termination was requested; store cleanup must not overlap it.'
        }
    }
    $process.Refresh()
    $stdout = ''
    $stderr = ''
    if ($workerExitedBeforeCleanup) {
        $stdout = if (Test-Path -LiteralPath $stdoutPath) { Get-Content -LiteralPath $stdoutPath -Raw } else { '' }
        $stderr = if (Test-Path -LiteralPath $stderrPath) { Get-Content -LiteralPath $stderrPath -Raw } else { '' }
        if ($null -eq $stdout) { $stdout = '' }
        if ($null -eq $stderr) { $stderr = '' }
    }
    else {
        $stdout = "Certificate-store worker output is retained at $stdoutPath because the process is still alive."
        $stderr = "Certificate-store worker error output is retained at $stderrPath because the process is still alive."
        $script:preserveTempRootForDiagnostic = $true
        $script:trustStoreOperationsAllowed = $false
    }
    $stageMatches = [regex]::Matches($stdout, '(?m)^BHG_CERT_STORE_STAGE=(?<stage>[^\r\n]+)')
    $lastStage = if ($stageMatches.Count -gt 0) { $stageMatches[$stageMatches.Count - 1].Groups['stage'].Value } else { 'unreported' }
    $reachedAfterAdd = $stdout.Contains("BHG_CERT_STORE_STAGE=$StoreName.add.complete")
    $reachedExactThumbprintReadback = $stdout.Contains("BHG_CERT_STORE_STAGE=$StoreName.readback.exact_thumbprint_confirmed")
    $reachedExactThumbprintAbsenceVerification = $stdout.Contains("BHG_CERT_STORE_STAGE=$StoreName.remove.verify.complete")
    $diagnostics = ''
    if ($timedOut) {
        $diagnostics = Get-CertificateStoreDiagnostics -StartTime $operationStartedAt -EndTime (Get-Date) -Thumbprint $Thumbprint
        Write-Output "Certificate-store timeout diagnostics for worker PID $workerProcessId (last stage: $lastStage; exited before cleanup: $workerExitedBeforeCleanup):"
        if ($diagnostics) { Write-Output $diagnostics } else { Write-Output 'No CAPI2 or Cryptographic Services diagnostics were available.' }
    }
    $workerExitCode = $null
    if ($workerExitedBeforeCleanup) { $workerExitCode = $process.ExitCode }
    Remove-Item -LiteralPath $stdoutPath, $stderrPath -Force -ErrorAction SilentlyContinue
    return [pscustomobject]@{
        ExitCode = if ($timedOut) { 124 } else { $workerExitCode }
        Stdout = $stdout
        Stderr = $stderr
        TimedOut = $timedOut
        KillError = $killError
        TimeoutMilliseconds = $TimeoutMilliseconds
        WorkerProcessId = $workerProcessId
        WorkerExitCode = $workerExitCode
        TerminationRequested = $terminationRequested
        WorkerExitedBeforeCleanup = $workerExitedBeforeCleanup
        LastStage = $lastStage
        ReachedAfterAdd = $reachedAfterAdd
        ReachedExactThumbprintReadback = $reachedExactThumbprintReadback
        ReachedExactThumbprintAbsenceVerification = $reachedExactThumbprintAbsenceVerification
        Diagnostics = $diagnostics
    }
}

function Get-ExactCertificateStoreState {
    param(
        [Parameter(Mandatory = $true)][ValidateSet('Root', 'TrustedPublisher', 'My')][string]$StoreName,
        [AllowNull()][string]$CertificatePath,
        [Parameter(Mandatory = $true)][string]$Thumbprint
    )

    $store = $null
    $expected = $null
    $disposeExpected = $false
    try {
        if (-not [string]::IsNullOrWhiteSpace($CertificatePath) -and (Test-Path -LiteralPath $CertificatePath -PathType Leaf)) {
            $expected = [System.Security.Cryptography.X509Certificates.X509Certificate2]::new($CertificatePath)
            $disposeExpected = $true
            if ($expected.HasPrivateKey -or $expected.Thumbprint -ne $Thumbprint) {
                throw 'The expected certificate is not the exact public-only test certificate.'
            }
        }
        elseif ($StoreName -eq 'My' -and $null -ne $script:certificate -and $script:certificate.Thumbprint -eq $Thumbprint) {
            $expected = $script:certificate
        }
        else {
            throw 'The public certificate file or exact in-memory My-store certificate is unavailable for readback.'
        }
        $store = [System.Security.Cryptography.X509Certificates.X509Store]::new(
            $StoreName,
            [System.Security.Cryptography.X509Certificates.StoreLocation]::CurrentUser)
        $store.Open([System.Security.Cryptography.X509Certificates.OpenFlags]::ReadOnly)
        $matches = $store.Certificates.Find(
            [System.Security.Cryptography.X509Certificates.X509FindType]::FindByThumbprint,
            $Thumbprint,
            $false)
        if ($matches.Count -gt 1) {
            throw "Expected at most one exact test certificate in CurrentUser\$StoreName; found $($matches.Count)."
        }
        if ($matches.Count -eq 1 -and
            [Convert]::ToBase64String($matches[0].RawData) -ne [Convert]::ToBase64String($expected.RawData)) {
            throw "CurrentUser\$StoreName contains the expected thumbprint with different certificate bytes."
        }
        return [pscustomobject]@{
            StoreName = $StoreName
            Thumbprint = $Thumbprint
            Present = ($matches.Count -eq 1)
            ExactBytes = ($matches.Count -eq 1)
            MatchCount = $matches.Count
        }
    }
    finally {
        if ($null -ne $store) { $store.Close(); $store.Dispose() }
        if ($disposeExpected -and $null -ne $expected) { $expected.Dispose() }
    }
}

function Assert-ExactCertificateStoreState {
    param(
        [Parameter(Mandatory = $true)][string]$StoreName,
        [Parameter(Mandatory = $true)][string]$CertificatePath,
        [Parameter(Mandatory = $true)][string]$Thumbprint,
        [Parameter(Mandatory = $true)][bool]$ExpectedPresent
    )

    $state = Get-ExactCertificateStoreState -StoreName $StoreName -CertificatePath $CertificatePath -Thumbprint $Thumbprint
    if ($state.Present -ne $ExpectedPresent) {
        throw "CurrentUser\$StoreName exact test-certificate state mismatch: expected_present=$ExpectedPresent match_count=$($state.MatchCount) thumbprint=$Thumbprint."
    }
    Write-Output "Current-user trust-store read-only verification: store=$StoreName expected_present=$ExpectedPresent exact_bytes=$($state.ExactBytes) match_count=$($state.MatchCount) thumbprint=$Thumbprint"
    return $state
}

function Assert-CertificateStoreSuccess {
    param([Parameter(Mandatory = $true)][string]$Stage, [Parameter(Mandatory = $true)][object]$Result)
    $expectedReadback = if ($Result.Action -eq 'Add') { $Result.ReachedExactThumbprintReadback } else { $Result.ReachedExactThumbprintAbsenceVerification }
    if ($Result.TimedOut -or -not $Result.WorkerExitedBeforeCleanup -or $Result.ExitCode -ne 0 -or -not $expectedReadback) {
        throw "AllSigned CurrentUser\$($Result.StoreName) stage '$Stage' failed (action=$($Result.Action), exit=$($Result.ExitCode), timeout_ms=$($Result.TimeoutMilliseconds), pid=$($Result.WorkerProcessId), last_stage='$($Result.LastStage)', worker_exited=$($Result.WorkerExitedBeforeCleanup), exact_readback=$expectedReadback, kill_error='$($Result.KillError)'); stdout: $($Result.Stdout); stderr: $($Result.Stderr)"
    }
    if ($Result.Stdout) { Write-Output $Result.Stdout.TrimEnd() }
    if ($Result.Stderr) { Write-Output "Certificate-store worker stderr: $($Result.Stderr.TrimEnd())" }
}

function Remove-ExactTestCertificate {
    param(
        [Parameter(Mandatory = $true)][string]$StoreName,
        [Parameter(Mandatory = $true)][string]$Thumbprint,
        [Parameter(Mandatory = $true)][bool]$PriorWorkerExited
    )

    if (-not $PriorWorkerExited -or -not $script:trustStoreOperationsAllowed) {
        $cleanupFailures.Add("$StoreName cleanup skipped because its prior worker did not exit; thumbprint=$Thumbprint")
        Write-Warning "Skipping $StoreName exact-thumbprint cleanup because the prior worker did not exit; no overlapping store operation is permitted."
        $script:preserveTempRootForDiagnostic = $true
        return
    }
    try {
        if ($StoreName -eq 'Root') {
            $removal = Invoke-BoundedRootStoreWorker -Mode 'Cleanup' -CertificatePath $certificatePath -Thumbprint $Thumbprint
            $script:rootLastOperation = $removal
            Write-RootStoreResult -Result $removal -Label 'exact CurrentUser Root cleanup'
            if ($removal.TimedOut -or -not $removal.WorkerExitedBeforeCleanup -or $removal.ExitCode -ne 0 -or
                -not $removal.CleanupVerified -or -not $removal.PhysicalAbsenceVerified -or
                -not $removal.LegacyPhysicalAbsenceVerified -or -not $removal.LogicalAbsenceVerified) {
                throw "The bounded CurrentUser Root cleanup did not verify exact absence in the Root .Default member, legacy registry view, and logical collection (exit=$($removal.ExitCode), timed_out=$($removal.TimedOut), worker_exited=$($removal.WorkerExitedBeforeCleanup), cleanup=$($removal.CleanupVerified), member_absent=$($removal.PhysicalAbsenceVerified), legacy_absent=$($removal.LegacyPhysicalAbsenceVerified), logical_absent=$($removal.LogicalAbsenceVerified), last_stage='$($removal.LastStage)')."
            }
            $null = Assert-ExactCertificateStoreState -StoreName 'Root' -CertificatePath $certificatePath -Thumbprint $Thumbprint -ExpectedPresent $false
            Write-Output "Exact test-certificate cleanup passed: store=$StoreName thumbprint=$Thumbprint"
            return
        }
        $state = Get-ExactCertificateStoreState -StoreName $StoreName -CertificatePath $certificatePath -Thumbprint $Thumbprint
        if (-not $state.Present) {
            Write-Output "Exact test certificate was already absent during cleanup: store=$StoreName thumbprint=$Thumbprint"
            return
        }
        $removal = Invoke-BoundedCertificateStore -StoreName $StoreName -Action 'Remove' -CertificatePath $certificatePath -Thumbprint $Thumbprint -TimeoutMilliseconds 20000
        Assert-CertificateStoreSuccess -Stage "remove exact test certificate from CurrentUser\$StoreName" -Result $removal
        if (-not $removal.WorkerExitedBeforeCleanup) {
            throw 'The certificate-store removal worker did not exit; no readback or overlapping store operation is permitted.'
        }
        $null = Assert-ExactCertificateStoreState -StoreName $StoreName -CertificatePath $certificatePath -Thumbprint $Thumbprint -ExpectedPresent $false
        Write-Output "Exact test-certificate cleanup passed: store=$StoreName thumbprint=$Thumbprint"
    }
    catch {
        $cleanupFailures.Add("$StoreName cleanup failed for $($Thumbprint): $($_.Exception.Message)")
        Write-Warning "Exact $StoreName test-certificate cleanup failed: $($_.Exception.Message)"
    }
}

function Write-RootStoreWorker {
    $workerPath = Join-Path $tempRoot 'physical-root-registry-worker.ps1'
    $worker = @'
param(
    [Parameter(Mandatory = $true)][ValidateSet('Probe', 'Add', 'Cleanup')][string]$Mode,
    [Parameter(Mandatory = $true)][string]$CertificatePath,
    [Parameter(Mandatory = $true)][string]$Thumbprint
)

$ErrorActionPreference = 'Stop'
Add-Type -TypeDefinition @"
using System;
using System.Runtime.InteropServices;

public static class BHGRootRegistryNative
{
    public const int CERT_STORE_PROV_SYSTEM_W = 10;
    public const int CERT_STORE_PROV_SYSTEM_REGISTRY_W = 13;
    public const int CERT_STORE_PROV_PHYSICAL_W = 14;
    public const uint CERT_SYSTEM_STORE_CURRENT_USER = 0x00010000;
    public const uint CERT_SYSTEM_STORE_UNPROTECTED_FLAG = 0x40000000;
    public const uint CERT_STORE_OPEN_EXISTING_FLAG = 0x00004000;
    public const uint CERT_STORE_ADD_NEW = 1;
    public const uint X509_ASN_ENCODING = 1;
    public const uint CERT_FIND_SHA1_HASH = 0x00010000;
    public const int CRYPT_E_NOT_FOUND = unchecked((int)0x80092004);

    [StructLayout(LayoutKind.Sequential)]
    private struct CRYPT_HASH_BLOB
    {
        public uint cbData;
        public IntPtr pbData;
    }

    [StructLayout(LayoutKind.Sequential)]
    private struct CERT_CONTEXT
    {
        public uint dwCertEncodingType;
        public IntPtr pbCertEncoded;
        public uint cbCertEncoded;
        public IntPtr pCertInfo;
        public IntPtr hCertStore;
    }

    [DllImport("crypt32.dll", SetLastError = true, CharSet = CharSet.Unicode, ExactSpelling = true)]
    public static extern IntPtr CertOpenStore(
        IntPtr lpszStoreProvider,
        uint dwEncodingType,
        IntPtr hCryptProv,
        uint dwFlags,
        [MarshalAs(UnmanagedType.LPWStr)] string pvPara);

    [DllImport("crypt32.dll", SetLastError = true, ExactSpelling = true)]
    public static extern IntPtr CertCreateCertificateContext(
        uint dwCertEncodingType,
        byte[] pbCertEncoded,
        uint cbCertEncoded);

    [DllImport("crypt32.dll", SetLastError = true, ExactSpelling = true)]
    [return: MarshalAs(UnmanagedType.Bool)]
    public static extern bool CertAddCertificateContextToStore(
        IntPtr hCertStore,
        IntPtr pCertContext,
        uint dwAddDisposition,
        IntPtr ppStoreContext);

    [DllImport("crypt32.dll", SetLastError = true, CharSet = CharSet.Unicode, ExactSpelling = true)]
    public static extern IntPtr CertFindCertificateInStore(
        IntPtr hCertStore,
        uint dwCertEncodingType,
        uint dwFindFlags,
        uint dwFindType,
        IntPtr pvFindPara,
        IntPtr pPrevCertContext);

    [DllImport("crypt32.dll", SetLastError = true, ExactSpelling = true)]
    [return: MarshalAs(UnmanagedType.Bool)]
    public static extern bool CertDeleteCertificateFromStore(IntPtr pCertContext);

    [DllImport("crypt32.dll", SetLastError = true, ExactSpelling = true)]
    [return: MarshalAs(UnmanagedType.Bool)]
    public static extern bool CertFreeCertificateContext(IntPtr pCertContext);

    [DllImport("crypt32.dll", SetLastError = true, ExactSpelling = true)]
    [return: MarshalAs(UnmanagedType.Bool)]
    public static extern bool CertCloseStore(IntPtr hCertStore, uint dwFlags);

    public static IntPtr FindByThumbprint(IntPtr store, byte[] thumbprint, out int errorCode)
    {
        IntPtr hashPointer = Marshal.AllocHGlobal(thumbprint.Length);
        IntPtr blobPointer = Marshal.AllocHGlobal(Marshal.SizeOf(typeof(CRYPT_HASH_BLOB)));
        try
        {
            Marshal.Copy(thumbprint, 0, hashPointer, thumbprint.Length);
            CRYPT_HASH_BLOB blob = new CRYPT_HASH_BLOB();
            blob.cbData = (uint)thumbprint.Length;
            blob.pbData = hashPointer;
            Marshal.StructureToPtr(blob, blobPointer, false);
            IntPtr found = CertFindCertificateInStore(
                store, X509_ASN_ENCODING, 0, CERT_FIND_SHA1_HASH, blobPointer, IntPtr.Zero);
            errorCode = found == IntPtr.Zero ? Marshal.GetLastWin32Error() : 0;
            return found;
        }
        finally
        {
            Marshal.FreeHGlobal(blobPointer);
            Marshal.FreeHGlobal(hashPointer);
        }
    }

    public static bool EncodedCertificateMatches(IntPtr context, byte[] expected)
    {
        CERT_CONTEXT certificate = (CERT_CONTEXT)Marshal.PtrToStructure(context, typeof(CERT_CONTEXT));
        if (certificate.cbCertEncoded != expected.Length)
            return false;
        byte[] actual = new byte[certificate.cbCertEncoded];
        Marshal.Copy(certificate.pbCertEncoded, actual, 0, actual.Length);
        for (int i = 0; i < actual.Length; i++)
            if (actual[i] != expected[i])
                return false;
        return true;
    }

    public static string ErrorHex(int errorCode)
    {
        return "0x" + unchecked((uint)errorCode).ToString("X8");
    }
}
"@ -ErrorAction Stop | Out-Null

function Write-RootRegistryStage {
    param([Parameter(Mandatory = $true)][string]$Name)
    [Console]::Out.WriteLine("BHG_ROOT_REGISTRY_STAGE=$Name")
    [Console]::Out.Flush()
}

function Close-RootRegistryStore {
    param(
        [Parameter(Mandatory = $true)][IntPtr]$Store,
        [Parameter(Mandatory = $true)][string]$View
    )
    Write-RootRegistryStage "$View.close.begin"
    if (-not [BHGRootRegistryNative]::CertCloseStore($Store, 0)) {
        $errorCode = [Runtime.InteropServices.Marshal]::GetLastWin32Error()
        Write-RootRegistryStage "$View.close.failed;win32_error=$([BHGRootRegistryNative]::ErrorHex($errorCode))"
        throw "$View CertCloseStore failed with $([BHGRootRegistryNative]::ErrorHex($errorCode))."
    }
    Write-RootRegistryStage "$View.close.complete"
}

function Open-RootRegistryStore {
    param(
        [Parameter(Mandatory = $true)][int]$Provider,
        [Parameter(Mandatory = $true)][string]$View,
        [string]$StoreName = 'Root'
    )
    # CertOpenStore separates the logical and physical names with a backslash: "Root\.Default".
    # The SystemRegistry provider remains a diagnostic for the old single-store view, not the acceptance path.
    $flags = [BHGRootRegistryNative]::CERT_SYSTEM_STORE_CURRENT_USER -bor [BHGRootRegistryNative]::CERT_SYSTEM_STORE_UNPROTECTED_FLAG -bor [BHGRootRegistryNative]::CERT_STORE_OPEN_EXISTING_FLAG
    Write-RootRegistryStage "$View.open.begin;provider=$Provider;flags=$([BHGRootRegistryNative]::ErrorHex([int]$flags));store=$StoreName"
    $store = [BHGRootRegistryNative]::CertOpenStore(
        [IntPtr]$Provider, 0, [IntPtr]::Zero, $flags, $StoreName)
    if ($store -eq [IntPtr]::Zero) {
        $errorCode = [Runtime.InteropServices.Marshal]::GetLastWin32Error()
        Write-RootRegistryStage "$View.open.failed;win32_error=$([BHGRootRegistryNative]::ErrorHex($errorCode))"
        throw "$View CertOpenStore failed with $([BHGRootRegistryNative]::ErrorHex($errorCode))."
    }
    Write-RootRegistryStage "$View.open.complete"
    return $store
}

function Get-ExactRootCertificate {
    param(
        [Parameter(Mandatory = $true)][IntPtr]$Store,
        [Parameter(Mandatory = $true)][string]$View,
        [Parameter(Mandatory = $true)][byte[]]$ThumbprintBytes,
        [Parameter(Mandatory = $true)][byte[]]$CertificateBytes
    )
    $errorCode = 0
    $context = [BHGRootRegistryNative]::FindByThumbprint($Store, $ThumbprintBytes, [ref]$errorCode)
    if ($context -eq [IntPtr]::Zero) {
        if ($errorCode -ne [BHGRootRegistryNative]::CRYPT_E_NOT_FOUND) {
            Write-RootRegistryStage "$View.find.failed;win32_error=$([BHGRootRegistryNative]::ErrorHex($errorCode))"
            throw "$View thumbprint search failed with $([BHGRootRegistryNative]::ErrorHex($errorCode))."
        }
        Write-RootRegistryStage "$View.exact_thumbprint_absent;win32_error=$([BHGRootRegistryNative]::ErrorHex($errorCode))"
        return [pscustomobject]@{ Found = $false; Context = [IntPtr]::Zero }
    }

    if (-not [BHGRootRegistryNative]::EncodedCertificateMatches($context, $CertificateBytes)) {
        [void][BHGRootRegistryNative]::CertFreeCertificateContext($context)
        Write-RootRegistryStage "$View.thumbprint_matched_but_encoded_certificate_differed"
        throw "$View returned the requested thumbprint but its encoded certificate did not match the synthetic public certificate."
    }
    Write-RootRegistryStage "$View.exact_thumbprint_confirmed"
    return [pscustomobject]@{ Found = $true; Context = $context }
}

function Assert-RootCertificatePresence {
    param(
        [Parameter(Mandatory = $true)][IntPtr]$Store,
        [Parameter(Mandatory = $true)][string]$View,
        [Parameter(Mandatory = $true)][bool]$ExpectedPresent,
        [Parameter(Mandatory = $true)][byte[]]$ThumbprintBytes,
        [Parameter(Mandatory = $true)][byte[]]$CertificateBytes
    )
    $found = Get-ExactRootCertificate -Store $Store -View $View -ThumbprintBytes $ThumbprintBytes -CertificateBytes $CertificateBytes
    if ($found.Found -ne $ExpectedPresent) {
        if ($found.Found) { [void][BHGRootRegistryNative]::CertFreeCertificateContext($found.Context) }
        throw "$View exact-thumbprint presence was $($found.Found); expected $ExpectedPresent."
    }
    if ($found.Found) { [void][BHGRootRegistryNative]::CertFreeCertificateContext($found.Context) }
}

function Remove-ExactRootCertificate {
    param(
        [Parameter(Mandatory = $true)][IntPtr]$Store,
        [Parameter(Mandatory = $true)][string]$View,
        [Parameter(Mandatory = $true)][byte[]]$ThumbprintBytes,
        [Parameter(Mandatory = $true)][byte[]]$CertificateBytes
    )
    $found = Get-ExactRootCertificate -Store $Store -View "$View.remove.lookup" -ThumbprintBytes $ThumbprintBytes -CertificateBytes $CertificateBytes
    if ($found.Found) {
        Write-RootRegistryStage "$View.remove.begin;exact_thumbprint=$Thumbprint"
        $removed = [BHGRootRegistryNative]::CertDeleteCertificateFromStore($found.Context)
        if (-not $removed) {
            $errorCode = [Runtime.InteropServices.Marshal]::GetLastWin32Error()
            Write-RootRegistryStage "$View.remove.failed;win32_error=$([BHGRootRegistryNative]::ErrorHex($errorCode))"
            throw "$View exact-thumbprint deletion failed with $([BHGRootRegistryNative]::ErrorHex($errorCode))."
        }
        Write-RootRegistryStage "$View.remove.complete;exact_thumbprint=$Thumbprint"
    }
    else {
        Write-RootRegistryStage "$View.remove.noop_already_absent;exact_thumbprint=$Thumbprint"
    }
    Assert-RootCertificatePresence -Store $Store -View "$View.remove.verify" -ExpectedPresent $false -ThumbprintBytes $ThumbprintBytes -CertificateBytes $CertificateBytes
}

$physicalStore = [IntPtr]::Zero
$logicalStore = [IntPtr]::Zero
$legacyStore = [IntPtr]::Zero
$sourceContext = [IntPtr]::Zero
$addAttempted = $false
$cleanupVerified = $false
$failure = $null
$currentStage = 'worker.started'
try {
    Write-RootRegistryStage "worker.started;mode=$Mode;thumbprint=$Thumbprint"
    $publicCertificate = [System.Security.Cryptography.X509Certificates.X509Certificate2]::new($CertificatePath)
    if ($publicCertificate.HasPrivateKey -or $publicCertificate.Thumbprint -ne $Thumbprint) {
        throw 'The bounded CurrentUser Root store operation requires the exact public-only synthetic certificate.'
    }
    $certificateBytes = [System.IO.File]::ReadAllBytes($CertificatePath)
    $thumbprintBytes = New-Object byte[] ($Thumbprint.Length / 2)
    for ($index = 0; $index -lt $thumbprintBytes.Length; $index++) {
        $thumbprintBytes[$index] = [Convert]::ToByte($Thumbprint.Substring($index * 2, 2), 16)
    }

    if ($Mode -eq 'Probe') {
        $currentStage = 'physical.open'
        $physicalStore = Open-RootRegistryStore -Provider ([BHGRootRegistryNative]::CERT_STORE_PROV_SYSTEM_REGISTRY_W) -View 'physical'
        $currentStage = 'physical.preflight'
        Assert-RootCertificatePresence -Store $physicalStore -View 'physical.preflight' -ExpectedPresent $false -ThumbprintBytes $thumbprintBytes -CertificateBytes $certificateBytes
        $currentStage = 'logical.preflight.open'
        $logicalStore = Open-RootRegistryStore -Provider ([BHGRootRegistryNative]::CERT_STORE_PROV_SYSTEM_W) -View 'logical.preflight'
        Assert-RootCertificatePresence -Store $logicalStore -View 'logical.preflight' -ExpectedPresent $false -ThumbprintBytes $thumbprintBytes -CertificateBytes $certificateBytes
        Close-RootRegistryStore -Store $logicalStore -View 'logical.preflight'
        $logicalStore = [IntPtr]::Zero
    }
    elseif ($Mode -eq 'Add') {
        $currentStage = 'logical.preflight.open'
        $logicalStore = Open-RootRegistryStore -Provider ([BHGRootRegistryNative]::CERT_STORE_PROV_SYSTEM_W) -View 'logical.preflight'
        Assert-RootCertificatePresence -Store $logicalStore -View 'logical.preflight' -ExpectedPresent $false -ThumbprintBytes $thumbprintBytes -CertificateBytes $certificateBytes
        $currentStage = 'member.preflight.open'
        $physicalStore = Open-RootRegistryStore -Provider ([BHGRootRegistryNative]::CERT_STORE_PROV_PHYSICAL_W) -View 'member.preflight' -StoreName 'Root\.Default'
        Assert-RootCertificatePresence -Store $physicalStore -View 'member.preflight' -ExpectedPresent $false -ThumbprintBytes $thumbprintBytes -CertificateBytes $certificateBytes
    }
    elseif ($Mode -eq 'Cleanup') {
        $currentStage = 'member.cleanup.open'
        $physicalStore = Open-RootRegistryStore -Provider ([BHGRootRegistryNative]::CERT_STORE_PROV_PHYSICAL_W) -View 'member.cleanup' -StoreName 'Root\.Default'
        $currentStage = 'legacy.cleanup.open'
        $legacyStore = Open-RootRegistryStore -Provider ([BHGRootRegistryNative]::CERT_STORE_PROV_SYSTEM_REGISTRY_W) -View 'legacy.cleanup'
    }

    if ($Mode -in @('Probe', 'Add')) {
        $addView = if ($Mode -eq 'Add') { 'logical' } else { 'physical' }
        $currentStage = "$addView.add.prepare"
        $sourceContext = [BHGRootRegistryNative]::CertCreateCertificateContext(
            [BHGRootRegistryNative]::X509_ASN_ENCODING, $certificateBytes, [uint32]$certificateBytes.Length)
        if ($sourceContext -eq [IntPtr]::Zero) {
            $errorCode = [Runtime.InteropServices.Marshal]::GetLastWin32Error()
            Write-RootRegistryStage "$addView.certificate_context.failed;win32_error=$([BHGRootRegistryNative]::ErrorHex($errorCode))"
            throw "CertCreateCertificateContext failed with $([BHGRootRegistryNative]::ErrorHex($errorCode))."
        }
        $addAttempted = $true
        $addStore = if ($Mode -eq 'Add') { $logicalStore } else { $physicalStore }
        $currentStage = "$addView.add"
        Write-RootRegistryStage "$addView.add.begin;api=CertAddCertificateContextToStore;disposition=CERT_STORE_ADD_NEW;thumbprint=$Thumbprint"
        $added = [BHGRootRegistryNative]::CertAddCertificateContextToStore(
            $addStore, $sourceContext, [BHGRootRegistryNative]::CERT_STORE_ADD_NEW, [IntPtr]::Zero)
        if (-not $added) {
            $errorCode = [Runtime.InteropServices.Marshal]::GetLastWin32Error()
            Write-RootRegistryStage "$addView.add.failed;win32_error=$([BHGRootRegistryNative]::ErrorHex($errorCode))"
            throw "CertAddCertificateContextToStore failed with $([BHGRootRegistryNative]::ErrorHex($errorCode))."
        }
        Write-RootRegistryStage "$addView.add.complete"

        if ($Mode -eq 'Probe') {
            $currentStage = 'physical.readback'
            Assert-RootCertificatePresence -Store $physicalStore -View 'physical.readback' -ExpectedPresent $true -ThumbprintBytes $thumbprintBytes -CertificateBytes $certificateBytes
            $currentStage = 'logical.readback.open'
            $logicalStore = Open-RootRegistryStore -Provider ([BHGRootRegistryNative]::CERT_STORE_PROV_SYSTEM_W) -View 'logical.readback'
        }
        else {
            Close-RootRegistryStore -Store $logicalStore -View 'logical.preflight'
            $logicalStore = [IntPtr]::Zero
            $currentStage = 'logical.readback.open'
            $logicalStore = Open-RootRegistryStore -Provider ([BHGRootRegistryNative]::CERT_STORE_PROV_SYSTEM_W) -View 'logical.readback'
            $currentStage = 'member.readback'
            Assert-RootCertificatePresence -Store $physicalStore -View 'member.readback' -ExpectedPresent $true -ThumbprintBytes $thumbprintBytes -CertificateBytes $certificateBytes
            $currentStage = 'logical.readback'
        }
        if ($Mode -eq 'Probe') {
            $currentStage = 'logical.readback'
        }
        Assert-RootCertificatePresence -Store $logicalStore -View 'logical.readback' -ExpectedPresent $true -ThumbprintBytes $thumbprintBytes -CertificateBytes $certificateBytes
        Close-RootRegistryStore -Store $logicalStore -View 'logical.readback'
        $logicalStore = [IntPtr]::Zero
    }

    if ($Mode -in @('Probe', 'Cleanup')) {
        if ($Mode -eq 'Probe') {
            $currentStage = 'physical.remove'
            Remove-ExactRootCertificate -Store $physicalStore -View 'physical' -ThumbprintBytes $thumbprintBytes -CertificateBytes $certificateBytes
            Close-RootRegistryStore -Store $physicalStore -View 'physical'
            $physicalStore = [IntPtr]::Zero
            $currentStage = 'logical.remove.verify.open'
            $logicalStore = Open-RootRegistryStore -Provider ([BHGRootRegistryNative]::CERT_STORE_PROV_SYSTEM_W) -View 'logical.remove.verify'
            Remove-ExactRootCertificate -Store $logicalStore -View 'logical' -ThumbprintBytes $thumbprintBytes -CertificateBytes $certificateBytes
            Close-RootRegistryStore -Store $logicalStore -View 'logical.remove.verify'
            $logicalStore = [IntPtr]::Zero
        }
        else {
            $currentStage = 'member.remove'
            Remove-ExactRootCertificate -Store $physicalStore -View 'member' -ThumbprintBytes $thumbprintBytes -CertificateBytes $certificateBytes
            Close-RootRegistryStore -Store $physicalStore -View 'member.remove'
            $physicalStore = [IntPtr]::Zero
            $currentStage = 'legacy.remove'
            Remove-ExactRootCertificate -Store $legacyStore -View 'legacy.cleanup' -ThumbprintBytes $thumbprintBytes -CertificateBytes $certificateBytes
            Close-RootRegistryStore -Store $legacyStore -View 'legacy.cleanup'
            $legacyStore = [IntPtr]::Zero
            $currentStage = 'logical.remove.verify.open'
            $logicalStore = Open-RootRegistryStore -Provider ([BHGRootRegistryNative]::CERT_STORE_PROV_SYSTEM_W) -View 'logical.remove.verify'
            Remove-ExactRootCertificate -Store $logicalStore -View 'logical' -ThumbprintBytes $thumbprintBytes -CertificateBytes $certificateBytes
            Close-RootRegistryStore -Store $logicalStore -View 'logical.remove.verify'
            $logicalStore = [IntPtr]::Zero
        }
        $cleanupVerified = $true
        Write-RootRegistryStage "cleanup.complete;member_absence_verified=$($Mode -eq 'Cleanup');legacy_physical_absence_verified=$($Mode -eq 'Cleanup');logical_absence_verified=true;physical_diagnostic=$($Mode -eq 'Probe')"
    }
}
catch {
    $failure = $_.Exception.Message -replace '[\r\n]+', ' '
    Write-RootRegistryStage "worker.error;stage=$currentStage;message=$failure"
    [Console]::Error.WriteLine("BHG_ROOT_REGISTRY_ERROR stage=$currentStage message=$failure")
}
finally {
    if ($Mode -eq 'Probe' -and $addAttempted -and -not $cleanupVerified -and $physicalStore -ne [IntPtr]::Zero) {
        try {
            Write-RootRegistryStage 'physical.cleanup.after_probe_failure.begin'
            Remove-ExactRootCertificate -Store $physicalStore -View 'physical.cleanup' -ThumbprintBytes $thumbprintBytes -CertificateBytes $certificateBytes
            Close-RootRegistryStore -Store $physicalStore -View 'physical.cleanup'
            $physicalStore = [IntPtr]::Zero
            $logicalStore = Open-RootRegistryStore -Provider ([BHGRootRegistryNative]::CERT_STORE_PROV_SYSTEM_W) -View 'logical.cleanup'
            Assert-RootCertificatePresence -Store $logicalStore -View 'logical.cleanup.remove.verify' -ExpectedPresent $false -ThumbprintBytes $thumbprintBytes -CertificateBytes $certificateBytes
            Close-RootRegistryStore -Store $logicalStore -View 'logical.cleanup'
            $logicalStore = [IntPtr]::Zero
            $cleanupVerified = $true
            Write-RootRegistryStage 'diagnostic.cleanup.complete;physical_absence_verified=true;logical_absence_verified=true'
        }
        catch {
            $cleanupFailure = $_.Exception.Message -replace '[\r\n]+', ' '
            Write-RootRegistryStage "diagnostic.cleanup.failed;stage=$currentStage;message=$cleanupFailure"
            [Console]::Error.WriteLine("BHG_ROOT_REGISTRY_CLEANUP_ERROR stage=$currentStage message=$cleanupFailure")
        }
    }
    if ($Mode -eq 'Add' -and $null -ne $failure -and $addAttempted -and -not $cleanupVerified) {
        try {
            if ($physicalStore -eq [IntPtr]::Zero) {
                $physicalStore = Open-RootRegistryStore -Provider ([BHGRootRegistryNative]::CERT_STORE_PROV_PHYSICAL_W) -View 'member.failure.cleanup' -StoreName 'Root\.Default'
            }
            Write-RootRegistryStage 'member.failure.cleanup.begin'
            Remove-ExactRootCertificate -Store $physicalStore -View 'member.failure.cleanup' -ThumbprintBytes $thumbprintBytes -CertificateBytes $certificateBytes
            Close-RootRegistryStore -Store $physicalStore -View 'member.failure.cleanup'
            $physicalStore = [IntPtr]::Zero
            $legacyStore = Open-RootRegistryStore -Provider ([BHGRootRegistryNative]::CERT_STORE_PROV_SYSTEM_REGISTRY_W) -View 'legacy.failure.cleanup'
            Remove-ExactRootCertificate -Store $legacyStore -View 'legacy.failure.cleanup' -ThumbprintBytes $thumbprintBytes -CertificateBytes $certificateBytes
            Close-RootRegistryStore -Store $legacyStore -View 'legacy.failure.cleanup'
            $legacyStore = [IntPtr]::Zero
            $logicalStore = Open-RootRegistryStore -Provider ([BHGRootRegistryNative]::CERT_STORE_PROV_SYSTEM_W) -View 'logical.failure.cleanup'
            Remove-ExactRootCertificate -Store $logicalStore -View 'logical.failure.cleanup' -ThumbprintBytes $thumbprintBytes -CertificateBytes $certificateBytes
            $cleanupVerified = $true
            Write-RootRegistryStage 'member.failure.cleanup.complete;member_absence_verified=true;legacy_physical_absence_verified=true;logical_absence_verified=true'
        }
        catch {
            $cleanupFailure = $_.Exception.Message -replace '[\r\n]+', ' '
            Write-RootRegistryStage "logical.failure.cleanup.failed;message=$cleanupFailure"
            [Console]::Error.WriteLine("BHG_ROOT_REGISTRY_CLEANUP_ERROR stage=$currentStage message=$cleanupFailure")
        }
    }
    if ($sourceContext -ne [IntPtr]::Zero) { [void][BHGRootRegistryNative]::CertFreeCertificateContext($sourceContext) }
    if ($logicalStore -ne [IntPtr]::Zero) {
        try { Close-RootRegistryStore -Store $logicalStore -View 'logical.final' }
        catch { Write-RootRegistryStage "logical.final_close.failed;message=$($_.Exception.Message -replace '[\r\n]+', ' ')" }
    }
    if ($legacyStore -ne [IntPtr]::Zero) {
        try { Close-RootRegistryStore -Store $legacyStore -View 'legacy.final' }
        catch { Write-RootRegistryStage "legacy.final_close.failed;message=$($_.Exception.Message -replace '[\r\n]+', ' ')" }
    }
    if ($physicalStore -ne [IntPtr]::Zero) {
        try { Close-RootRegistryStore -Store $physicalStore -View 'physical.final' }
        catch { Write-RootRegistryStage "physical.final_close.failed;message=$($_.Exception.Message -replace '[\r\n]+', ' ')" }
    }
    if ($null -ne $publicCertificate) { $publicCertificate.Dispose() }
}

if ($null -ne $failure) { exit 1 }
if ($Mode -ne 'Add' -and -not $cleanupVerified) { exit 2 }
exit 0
'@
    [System.IO.File]::WriteAllText($workerPath, $worker, [System.Text.UTF8Encoding]::new($false))
    return $workerPath
}

function Invoke-BoundedRootStoreWorker {
    param(
        [Parameter(Mandatory = $true)][ValidateSet('Probe', 'Add', 'Cleanup')][string]$Mode,
        [Parameter(Mandatory = $true)][string]$CertificatePath,
        [Parameter(Mandatory = $true)][string]$Thumbprint
    )

    $timeoutMilliseconds = 20000
    $operationStartedAt = Get-Date
    $workerPath = Write-RootStoreWorker
    $stdoutPath = Join-Path $tempRoot ([Guid]::NewGuid().ToString('N') + '.root-registry.stdout.txt')
    $stderrPath = Join-Path $tempRoot ([Guid]::NewGuid().ToString('N') + '.root-registry.stderr.txt')
    $powerShellPath = Join-Path $PSHOME 'powershell.exe'
    $arguments = @(
        '-NoLogo', '-NoProfile', '-NonInteractive', '-ExecutionPolicy', 'Bypass', '-File', $workerPath,
        '-Mode', $Mode, '-CertificatePath', $CertificatePath, '-Thumbprint', $Thumbprint
    )
    $argumentList = ($arguments | ForEach-Object { '"' + $_.Replace('"', '\"') + '"' }) -join ' '
    $process = Start-Process -FilePath $powerShellPath -ArgumentList $argumentList -PassThru -WindowStyle Hidden `
        -RedirectStandardOutput $stdoutPath -RedirectStandardError $stderrPath
    $workerProcessId = $process.Id
    $providerName = switch ($Mode) {
        'Probe' { 'CERT_STORE_PROV_SYSTEM_REGISTRY_W' }
        'Add' { 'CERT_STORE_PROV_SYSTEM_W;pvPara=Root' }
        'Cleanup' { 'CERT_STORE_PROV_PHYSICAL_W+CERT_STORE_PROV_SYSTEM_REGISTRY_W+CERT_STORE_PROV_SYSTEM_W' }
    }
    Write-Output "Root store worker started: mode=$Mode provider=$providerName location=CERT_SYSTEM_STORE_CURRENT_USER flags=CERT_SYSTEM_STORE_UNPROTECTED_FLAG|CERT_STORE_OPEN_EXISTING_FLAG timeout_ms=$timeoutMilliseconds pid=$workerProcessId thumbprint=$Thumbprint"
    $timedOut = -not $process.WaitForExit($timeoutMilliseconds)
    $terminationRequested = $false
    $workerExitedBeforeCleanup = -not $timedOut
    $killError = ''
    if ($timedOut) {
        try {
            if (-not $process.HasExited) {
                $process.Kill()
                $terminationRequested = $true
            }
        }
        catch { $killError = $_.Exception.Message }
        try { $workerExitedBeforeCleanup = $process.WaitForExit(5000) }
        catch {
            if ($killError) { $killError += ' ' }
            $killError += $_.Exception.Message
        }
        if (-not $workerExitedBeforeCleanup) {
            if ($killError) { $killError += ' ' }
            $killError += 'Worker did not exit after termination was requested; exact cleanup must not overlap it.'
            $script:trustStoreOperationsAllowed = $false
        }
    }
    $process.Refresh()
    $stdout = if (Test-Path -LiteralPath $stdoutPath) { Get-Content -LiteralPath $stdoutPath -Raw } else { '' }
    $stderr = if (Test-Path -LiteralPath $stderrPath) { Get-Content -LiteralPath $stderrPath -Raw } else { '' }
    $stageMatches = [regex]::Matches($stdout, '(?m)^BHG_ROOT_REGISTRY_STAGE=(?<stage>[^\r\n]+)')
    $lastStage = if ($stageMatches.Count -gt 0) { $stageMatches[$stageMatches.Count - 1].Groups['stage'].Value } else { 'unreported' }
    $diagnostics = ''
    if ($timedOut) {
        $diagnostics = Get-CertificateStoreDiagnostics -StartTime $operationStartedAt -EndTime (Get-Date) -Thumbprint $Thumbprint
        Write-Output "Root store worker timeout: mode=$Mode pid=$workerProcessId last_stage='$lastStage' worker_exited_before_cleanup=$workerExitedBeforeCleanup"
        if ($diagnostics) { Write-Output $diagnostics } else { Write-Output 'No CAPI2 or Cryptographic Services diagnostics were available.' }
    }
    $workerExitCode = $null
    if ($workerExitedBeforeCleanup) { $workerExitCode = $process.ExitCode }
    $physicalAbsenceVerified = $stdout.Contains('BHG_ROOT_REGISTRY_STAGE=physical.remove.verify.exact_thumbprint_absent') -or
        $stdout.Contains('BHG_ROOT_REGISTRY_STAGE=physical.cleanup.remove.verify.exact_thumbprint_absent') -or
        $stdout.Contains('BHG_ROOT_REGISTRY_STAGE=member.remove.verify.exact_thumbprint_absent') -or
        $stdout.Contains('BHG_ROOT_REGISTRY_STAGE=member.cleanup.remove.verify.exact_thumbprint_absent') -or
        $stdout.Contains('BHG_ROOT_REGISTRY_STAGE=member.failure.cleanup.remove.verify.exact_thumbprint_absent')
    $logicalAbsenceVerified = $stdout.Contains('BHG_ROOT_REGISTRY_STAGE=logical.remove.verify.exact_thumbprint_absent') -or
        $stdout.Contains('BHG_ROOT_REGISTRY_STAGE=logical.failure.cleanup.remove.verify.exact_thumbprint_absent') -or
        $stdout.Contains('BHG_ROOT_REGISTRY_STAGE=logical.cleanup.remove.verify.exact_thumbprint_absent')
    $legacyPhysicalAbsenceVerified = $stdout.Contains('BHG_ROOT_REGISTRY_STAGE=legacy.cleanup.remove.verify.exact_thumbprint_absent') -or
        $stdout.Contains('BHG_ROOT_REGISTRY_STAGE=legacy.failure.cleanup.remove.verify.exact_thumbprint_absent') -or
        ($Mode -eq 'Probe' -and $physicalAbsenceVerified)
    $cleanupVerified = $physicalAbsenceVerified -and $logicalAbsenceVerified -and $legacyPhysicalAbsenceVerified
    if ($workerExitedBeforeCleanup) {
        Remove-Item -LiteralPath $stdoutPath, $stderrPath -Force -ErrorAction SilentlyContinue
    }
    return [pscustomobject]@{
        Mode = $Mode
        ExitCode = if ($timedOut) { 124 } else { $workerExitCode }
        TimedOut = $timedOut
        TimeoutMilliseconds = $timeoutMilliseconds
        WorkerProcessId = $workerProcessId
        WorkerExitCode = $workerExitCode
        WorkerExitedBeforeCleanup = $workerExitedBeforeCleanup
        TerminationRequested = $terminationRequested
        KillError = $killError
        LastStage = $lastStage
        MutationAttempted = ($stdout.Contains('BHG_ROOT_REGISTRY_STAGE=physical.add.begin') -or $stdout.Contains('BHG_ROOT_REGISTRY_STAGE=member.add.begin') -or $stdout.Contains('BHG_ROOT_REGISTRY_STAGE=logical.add.begin'))
        AddCompleted = ($stdout.Contains('BHG_ROOT_REGISTRY_STAGE=physical.add.complete') -or $stdout.Contains('BHG_ROOT_REGISTRY_STAGE=member.add.complete') -or $stdout.Contains('BHG_ROOT_REGISTRY_STAGE=logical.add.complete'))
        PhysicalReadbackVerified = ($stdout.Contains('BHG_ROOT_REGISTRY_STAGE=physical.readback.exact_thumbprint_confirmed') -or $stdout.Contains('BHG_ROOT_REGISTRY_STAGE=member.readback.exact_thumbprint_confirmed'))
        LogicalReadbackVerified = $stdout.Contains('BHG_ROOT_REGISTRY_STAGE=logical.readback.exact_thumbprint_confirmed')
        PhysicalAbsenceVerified = $physicalAbsenceVerified
        LegacyPhysicalAbsenceVerified = $legacyPhysicalAbsenceVerified
        LogicalAbsenceVerified = $logicalAbsenceVerified
        CleanupVerified = $cleanupVerified
        Stdout = $stdout
        Stderr = $stderr
        Diagnostics = $diagnostics
    }
}

function Write-RootStoreResult {
    param(
        [Parameter(Mandatory = $true)][object]$Result,
        [Parameter(Mandatory = $true)][string]$Label
    )
    Write-Output "Root worker $Label result: mode=$($Result.Mode) timed_out=$($Result.TimedOut) timeout_ms=$($Result.TimeoutMilliseconds) exit_code=$($Result.ExitCode) worker_pid=$($Result.WorkerProcessId) worker_exit_code=$($Result.WorkerExitCode) worker_exited_before_cleanup=$($Result.WorkerExitedBeforeCleanup) termination_requested=$($Result.TerminationRequested) mutation_attempted=$($Result.MutationAttempted) add_completed=$($Result.AddCompleted) physical_exact_readback=$($Result.PhysicalReadbackVerified) logical_exact_readback=$($Result.LogicalReadbackVerified) physical_absence_verified=$($Result.PhysicalAbsenceVerified) legacy_physical_absence_verified=$($Result.LegacyPhysicalAbsenceVerified) logical_absence_verified=$($Result.LogicalAbsenceVerified) last_stage='$($Result.LastStage)' kill_error='$($Result.KillError)'"
    if ($Result.Stdout) { Write-Output $Result.Stdout.TrimEnd() }
    if ($Result.Stderr) { Write-Output "Physical Root worker stderr: $($Result.Stderr.TrimEnd())" }
}

function Assert-CertificateStoreSuccess {
    param(
        [Parameter(Mandatory = $true)]
        [string]$Stage,
        [Parameter(Mandatory = $true)]
        [object]$Result
    )

    if ($Result.TimedOut -or $Result.ExitCode -ne 0) {
        throw "AllSigned stage '$Stage' failed (exit $($Result.ExitCode), timed out $($Result.TimedOut), timeout ms $($Result.TimeoutMilliseconds), worker PID $($Result.WorkerProcessId), last stage '$($Result.LastStage)', reached after Add $($Result.ReachedAfterAdd), exact-thumbprint readback $($Result.ReachedExactThumbprintReadback), exact-thumbprint absence verified $($Result.ReachedExactThumbprintAbsenceVerification), termination requested $($Result.TerminationRequested), worker exit code $($Result.WorkerExitCode), worker exited before cleanup $($Result.WorkerExitedBeforeCleanup), kill error '$($Result.KillError)'); stdout: $($Result.Stdout); stderr: $($Result.Stderr)`nCertificate-store diagnostics:`n$($Result.Diagnostics)"
    }
    if ($Result.Stdout) { Write-Output $Result.Stdout.TrimEnd() }
    if ($Result.Stderr) { Write-Output "Certificate-store stderr: $($Result.Stderr.TrimEnd())" }
}

function Write-CertificateStoreCleanupSummary {
    param(
        [Parameter(Mandatory = $true)]
        [string]$StoreName,
        [Parameter(Mandatory = $true)]
        [object]$Result
    )

    $summary = "store=$StoreName timed_out=$($Result.TimedOut) timeout_ms=$($Result.TimeoutMilliseconds) exit_code=$($Result.ExitCode) worker_pid=$($Result.WorkerProcessId) worker_exit_code=$($Result.WorkerExitCode) termination_requested=$($Result.TerminationRequested) worker_exited_before_cleanup=$($Result.WorkerExitedBeforeCleanup) exact_thumbprint_absence_verified=$($Result.ReachedExactThumbprintAbsenceVerification) last_stage='$($Result.LastStage)' kill_error='$($Result.KillError)'"
    if ($Result.ReachedExactThumbprintAbsenceVerification -and $Result.WorkerExitedBeforeCleanup) {
        Write-Output "Certificate-store cleanup evidence: exact-thumbprint absence verified and worker exited; $summary; stdout='$($Result.Stdout)' stderr='$($Result.Stderr)'"
    }
    else {
        Write-Warning "Certificate-store cleanup is inconclusive; $summary; stdout='$($Result.Stdout)' stderr='$($Result.Stderr)'"
    }
}

function Invoke-AllSignedScript {
    param(
        [Parameter(Mandatory = $true)]
        [string]$Path,
        [Parameter(Mandatory = $true)]
        [string]$MarkerPath
    )

    $powerShellPath = Join-Path $PSHOME 'powershell.exe'
    $resultRoot = Split-Path -Parent $Path
    $stdoutPath = Join-Path $resultRoot ([Guid]::NewGuid().ToString('N') + '.stdout.txt')
    $stderrPath = Join-Path $resultRoot ([Guid]::NewGuid().ToString('N') + '.stderr.txt')
    $arguments = '-NoLogo -NoProfile -NonInteractive -ExecutionPolicy AllSigned -File "' +
        $Path.Replace('"', '\"') + '" -MarkerPath "' + $MarkerPath.Replace('"', '\"') + '"'
    $killError = ''
    try {
        $process = Start-Process -FilePath $powerShellPath -ArgumentList $arguments -PassThru -NoNewWindow `
            -RedirectStandardOutput $stdoutPath -RedirectStandardError $stderrPath
        if (-not $process.WaitForExit(60000)) {
            try {
                $process.Kill()
                if (-not $process.WaitForExit(5000)) {
                    $killError = 'The child process remained alive after termination was requested.'
                }
            }
            catch {
                if ($killError) { $killError += ' ' }
                $killError += $_.Exception.Message
            }
            $stdout = if (Test-Path -LiteralPath $stdoutPath) { Get-Content -LiteralPath $stdoutPath -Raw } else { '' }
            $stderr = if (Test-Path -LiteralPath $stderrPath) { Get-Content -LiteralPath $stderrPath -Raw } else { '' }
            $timeoutDetail = "Child PowerShell timed out after 60 seconds."
            if ($killError) { $timeoutDetail += " Process termination failed: $killError" }
            return [pscustomobject]@{ ExitCode = 124; Stdout = $stdout; Stderr = ($timeoutDetail + "`n" + $stderr); TimedOut = $true }
        }
        $process.Refresh()
        $stdout = if (Test-Path -LiteralPath $stdoutPath) { Get-Content -LiteralPath $stdoutPath -Raw } else { '' }
        $stderr = if (Test-Path -LiteralPath $stderrPath) { Get-Content -LiteralPath $stderrPath -Raw } else { '' }
        return [pscustomobject]@{ ExitCode = $process.ExitCode; Stdout = $stdout; Stderr = $stderr; TimedOut = $false }
    }
    finally {
        Remove-Item -LiteralPath $stdoutPath, $stderrPath -Force -ErrorAction SilentlyContinue
    }
}

try {
    Write-Output 'AllSigned stage: create isolated synthetic signing certificate.'
    New-Item -ItemType Directory -Path $tempRoot | Out-Null
    $tempCreated = $true
    $certificate = New-SelfSignedCertificate -Type CodeSigningCert `
        -Subject "CN=BHG Owner Signature Test $testId" `
        -CertStoreLocation 'Cert:\CurrentUser\My' -KeyAlgorithm RSA -KeyLength 2048 `
        -HashAlgorithm SHA256 -KeyExportPolicy NonExportable -NotAfter (Get-Date).AddDays(1)
    Write-Output 'AllSigned stage: synthetic code-signing certificate created.'

    $addressBookPath = "Cert:\CurrentUser\AddressBook\$($certificate.Thumbprint)"
    $rootPath = "Cert:\CurrentUser\Root\$($certificate.Thumbprint)"
    $publisherPath = "Cert:\CurrentUser\TrustedPublisher\$($certificate.Thumbprint)"
    if ((Test-Path -LiteralPath $addressBookPath) -or (Test-Path -LiteralPath $rootPath) -or (Test-Path -LiteralPath $publisherPath)) {
        throw 'The unique synthetic signing certificate unexpectedly existed before this test.'
    }

    $certificatePath = Join-Path $tempRoot 'test-signer.cer'
    Write-Output 'AllSigned stage: export synthetic public certificate.'
    Export-Certificate -Cert $certificate -FilePath $certificatePath | Out-Null

    Write-Output 'AllSigned diagnostic stage: probe non-trust CurrentUser\AddressBook store with a 20-second bound.'
    $addressBookImported = $true
    $addressBookImport = Invoke-BoundedCertificateStore -StoreName 'AddressBook' -Action 'Add' -CertificatePath $certificatePath -Thumbprint $certificate.Thumbprint -TimeoutMilliseconds 20000
    $addressBookLastOperation = $addressBookImport
    Write-Output "AddressBook diagnostic Add result: timed_out=$($addressBookImport.TimedOut) timeout_ms=$($addressBookImport.TimeoutMilliseconds) exit_code=$($addressBookImport.ExitCode) worker_pid=$($addressBookImport.WorkerProcessId) worker_exit_code=$($addressBookImport.WorkerExitCode) worker_exited_before_cleanup=$($addressBookImport.WorkerExitedBeforeCleanup) reached_after_add=$($addressBookImport.ReachedAfterAdd) exact_thumbprint_readback=$($addressBookImport.ReachedExactThumbprintReadback) last_stage='$($addressBookImport.LastStage)' stdout='$($addressBookImport.Stdout)' stderr='$($addressBookImport.Stderr)'"
    if (-not $addressBookImport.WorkerExitedBeforeCleanup) {
        $addressBookWorkerExitedBeforeCleanup = $false
        $trustStoreOperationsAllowed = $false
        throw 'The AddressBook diagnostic worker did not exit; no store cleanup or Root AllSigned operation may overlap it.'
    }

    $addressBookRemoval = Invoke-BoundedCertificateStore -StoreName 'AddressBook' -Action 'Remove' -CertificatePath $certificatePath -Thumbprint $certificate.Thumbprint -TimeoutMilliseconds 20000
    $addressBookLastOperation = $addressBookRemoval
    $addressBookWorkerExitedBeforeCleanup = $addressBookRemoval.WorkerExitedBeforeCleanup
    Write-CertificateStoreCleanupSummary -StoreName 'AddressBook' -Result $addressBookRemoval
    if (-not $addressBookRemoval.WorkerExitedBeforeCleanup) {
        $trustStoreOperationsAllowed = $false
    }
    if (-not $addressBookRemoval.WorkerExitedBeforeCleanup -or -not $addressBookRemoval.ReachedExactThumbprintAbsenceVerification) {
        throw 'The AddressBook diagnostic did not prove exact-thumbprint absence after bounded cleanup; Root AllSigned testing is withheld.'
    }
    $addressBookImported = $false
    Write-Output 'AllSigned diagnostic stage: AddressBook exact-thumbprint absence verified.'

    if ($env:BHG_RUN_PHYSICAL_ROOT_DIAGNOSTIC -eq 'true') {
        Write-Output 'AllSigned diagnostic stage: bounded CurrentUser Root physical-registry provider control; this is diagnostic evidence and does not qualify AllSigned.'
        $physicalRootProbe = Invoke-BoundedRootStoreWorker -Mode 'Probe' -CertificatePath $certificatePath -Thumbprint $certificate.Thumbprint
        $physicalRootLastOperation = $physicalRootProbe
        $physicalRootWorkerExitedBeforeCleanup = $physicalRootProbe.WorkerExitedBeforeCleanup
        $physicalRootMutationAttempted = $physicalRootProbe.MutationAttempted
        $physicalRootCleanupVerified = $physicalRootProbe.CleanupVerified
        Write-RootStoreResult -Result $physicalRootProbe -Label 'probe'
        if (-not $physicalRootProbe.WorkerExitedBeforeCleanup) {
            $trustStoreOperationsAllowed = $false
            $preserveTempRootForDiagnostic = $true
            throw 'The physical Root diagnostic worker did not exit; exact cleanup and the Root collection test are withheld to avoid overlapping a live store operation.'
        }
        if ($physicalRootProbe.MutationAttempted -and -not $physicalRootProbe.CleanupVerified) {
            Write-Output 'Physical Root diagnostic cleanup stage: probe did not verify both store views; starting one bounded exact-thumbprint cleanup worker.'
            $physicalRootCleanup = Invoke-BoundedRootStoreWorker -Mode 'Cleanup' -CertificatePath $certificatePath -Thumbprint $certificate.Thumbprint
            $physicalRootLastOperation = $physicalRootCleanup
            $physicalRootWorkerExitedBeforeCleanup = $physicalRootCleanup.WorkerExitedBeforeCleanup
            $physicalRootCleanupVerified = $physicalRootCleanup.CleanupVerified
            Write-RootStoreResult -Result $physicalRootCleanup -Label 'cleanup'
            if (-not $physicalRootCleanup.WorkerExitedBeforeCleanup) {
                $trustStoreOperationsAllowed = $false
                $preserveTempRootForDiagnostic = $true
                throw 'The physical Root cleanup worker did not exit; the Root collection test is withheld and cleanup must not overlap it.'
            }
            if (-not $physicalRootCleanup.CleanupVerified) {
                $preserveTempRootForDiagnostic = $true
                throw 'The physical Root diagnostic could not prove exact-thumbprint absence in both physical and logical CurrentUser Root views; the Root collection test is withheld.'
            }
        }
        Write-Output "AllSigned diagnostic stage: physical Root control ended; mutation_attempted=$physicalRootMutationAttempted cleanup_verified=$physicalRootCleanupVerified. Proceeding to the unchanged Root collection AllSigned test, which remains the only qualification gate."
    }
    else {
        Write-Output 'AllSigned diagnostic stage: skipped the previously timed-out physical Root provider probe; set BHG_RUN_PHYSICAL_ROOT_DIAGNOSTIC=true only for an explicit bounded diagnostic run.'
    }

    Write-Output 'AllSigned experiment: use the same bounded X509Store worker that succeeded for AddressBook and TrustedPublisher to add the exact public test certificate to CurrentUser Root, then verify exact bytes.'
    $null = Assert-ExactCertificateStoreState -StoreName 'Root' -CertificatePath $certificatePath -Thumbprint $certificate.Thumbprint -ExpectedPresent $false
    $rootImported = $true
    $rootImport = Invoke-BoundedCertificateStore -StoreName 'Root' -Action 'Add' -CertificatePath $certificatePath -Thumbprint $certificate.Thumbprint -TimeoutMilliseconds 20000
    $rootLastOperation = $rootImport
    $rootWorkerExitedBeforeCleanup = $rootImport.WorkerExitedBeforeCleanup
    Assert-CertificateStoreSuccess -Stage 'add synthetic signer in CurrentUser Root' -Result $rootImport
    $null = Assert-ExactCertificateStoreState -StoreName 'Root' -CertificatePath $certificatePath -Thumbprint $certificate.Thumbprint -ExpectedPresent $true

    Write-Output 'AllSigned stage: add the exact public test certificate to CurrentUser TrustedPublisher through the bounded X509Store worker.'
    $null = Assert-ExactCertificateStoreState -StoreName 'TrustedPublisher' -CertificatePath $certificatePath -Thumbprint $certificate.Thumbprint -ExpectedPresent $false
    $publisherImported = $true
    $publisherImport = Invoke-BoundedCertificateStore -StoreName 'TrustedPublisher' -Action 'Add' -CertificatePath $certificatePath -Thumbprint $certificate.Thumbprint -TimeoutMilliseconds 30000
    $publisherLastOperation = $publisherImport
    $publisherWorkerExitedBeforeCleanup = $publisherImport.WorkerExitedBeforeCleanup
    Assert-CertificateStoreSuccess -Stage 'add synthetic signer in current-user TrustedPublisher store' -Result $publisherImport
    $null = Assert-ExactCertificateStoreState -StoreName 'TrustedPublisher' -CertificatePath $certificatePath -Thumbprint $certificate.Thumbprint -ExpectedPresent $true
    Write-Output 'AllSigned stage: current-user test trust stores configured.'

    $scriptPath = Join-Path $tempRoot 'signed-marker.ps1'
    $unsignedPath = Join-Path $tempRoot 'unsigned-marker.ps1'
    $markerPath = Join-Path $tempRoot 'marker.txt'
    $scriptBody = "param([Parameter(Mandatory=`$true)][string]`$MarkerPath)`n[System.IO.File]::WriteAllText(`$MarkerPath, 'executed')`n"
    [System.IO.File]::WriteAllText($scriptPath, $scriptBody, [System.Text.UTF8Encoding]::new($false))
    [System.IO.File]::WriteAllText($unsignedPath, $scriptBody, [System.Text.UTF8Encoding]::new($false))

    Write-Output 'AllSigned stage: sign and read back trusted synthetic script.'
    $signed = Set-AuthenticodeSignature -LiteralPath $scriptPath -Certificate $certificate -HashAlgorithm SHA256
    if ($signed.Status -ne [System.Management.Automation.SignatureStatus]::Valid -or
        $signed.SignerCertificate.Thumbprint -ne $certificate.Thumbprint) {
        throw 'The synthetic script did not receive a valid signature from the exact test certificate.'
    }
    $readback = Get-AuthenticodeSignature -LiteralPath $scriptPath
    if ($readback.Status -ne [System.Management.Automation.SignatureStatus]::Valid -or
        $readback.SignerCertificate.Thumbprint -ne $certificate.Thumbprint) {
        throw 'The signed synthetic script did not pass signature readback.'
    }
    Write-Output 'AllSigned stage: signature readback passed.'

    Write-Output 'AllSigned case: trusted synthetic signature must execute.'
    $validResult = Invoke-AllSignedScript -Path $scriptPath -MarkerPath $markerPath
    if ($validResult.TimedOut -or $validResult.ExitCode -ne 0 -or -not (Test-Path -LiteralPath $markerPath)) {
        throw "AllSigned did not execute the valid test script (exit $($validResult.ExitCode)); stdout: $($validResult.Stdout); stderr: $($validResult.Stderr)"
    }
    Write-Output 'AllSigned case: trusted synthetic signature executed.'

    Remove-Item -LiteralPath $markerPath -Force
    [System.IO.File]::AppendAllText($scriptPath, "`n[System.IO.File]::WriteAllText(`$MarkerPath, 'tampered')`n", [System.Text.UTF8Encoding]::new($false))
    Write-Output 'AllSigned case: modified signed script must be denied.'
    $tamperedResult = Invoke-AllSignedScript -Path $scriptPath -MarkerPath $markerPath
    if ($tamperedResult.TimedOut -or $tamperedResult.ExitCode -eq 0 -or (Test-Path -LiteralPath $markerPath)) {
        throw "AllSigned did not decisively deny the modified signed script (exit $($tamperedResult.ExitCode)); stdout: $($tamperedResult.Stdout); stderr: $($tamperedResult.Stderr)"
    }
    Write-Output 'AllSigned case: modified signature was denied.'

    Write-Output 'AllSigned case: unsigned script must be denied.'
    $unsignedResult = Invoke-AllSignedScript -Path $unsignedPath -MarkerPath $markerPath
    if ($unsignedResult.TimedOut -or $unsignedResult.ExitCode -eq 0 -or (Test-Path -LiteralPath $markerPath)) {
        throw "AllSigned did not decisively deny the unsigned script (exit $($unsignedResult.ExitCode)); stdout: $($unsignedResult.Stdout); stderr: $($unsignedResult.Stderr)"
    }
    Write-Output 'AllSigned case: unsigned script was denied.'

    Write-Output 'AllSigned synthetic signer, tampered-script denial, and unsigned-script denial passed.'
    Write-Output "Test certificate thumbprint: $($certificate.Thumbprint)"
    $allSignedBodyPassed = $true
}
finally {
    if ($addressBookImported -and $null -ne $certificate) {
        if (-not $addressBookWorkerExitedBeforeCleanup) {
            Write-Warning "Skipping AddressBook exact-thumbprint cleanup because the prior worker did not exit; timed_out=$($addressBookLastOperation.TimedOut) exit_code=$($addressBookLastOperation.ExitCode) worker_exit_code=$($addressBookLastOperation.WorkerExitCode) worker_exited_before_cleanup=$($addressBookLastOperation.WorkerExitedBeforeCleanup) exact_thumbprint_absence_verified=$($addressBookLastOperation.ReachedExactThumbprintAbsenceVerification) last_stage='$($addressBookLastOperation.LastStage)' thumbprint=$($certificate.Thumbprint)."
        }
        else {
            try {
                $addressBookRemoval = Invoke-BoundedCertificateStore -StoreName 'AddressBook' -Action 'Remove' -CertificatePath $certificatePath -Thumbprint $certificate.Thumbprint -TimeoutMilliseconds 20000
                Write-CertificateStoreCleanupSummary -StoreName 'AddressBook' -Result $addressBookRemoval
            }
            catch {
                Write-Warning "Could not clean up the AddressBook test certificate: $($_.Exception.Message)"
            }
        }
    }
    if ($publisherImported -and $null -ne $certificate) {
        Remove-ExactTestCertificate -StoreName 'TrustedPublisher' -Thumbprint $certificate.Thumbprint -PriorWorkerExited $publisherWorkerExitedBeforeCleanup
    }
    if ($rootImported -and $null -ne $certificate) {
        Remove-ExactTestCertificate -StoreName 'Root' -Thumbprint $certificate.Thumbprint -PriorWorkerExited $rootWorkerExitedBeforeCleanup
    }
    if ($null -ne $certificate) {
        Remove-ExactTestCertificate -StoreName 'My' -Thumbprint $certificate.Thumbprint -PriorWorkerExited $trustStoreOperationsAllowed
    }
    if ($tempCreated -and (Test-Path -LiteralPath $tempRoot)) {
        if ($cleanupFailures.Count -gt 0) { $preserveTempRootForDiagnostic = $true }
        if ($preserveTempRootForDiagnostic) {
            $rootSummary = if ($null -ne $rootLastOperation) { "pid=$($rootLastOperation.WorkerProcessId) exit=$($rootLastOperation.ExitCode) worker_exited=$($rootLastOperation.WorkerExitedBeforeCleanup) last_stage='$($rootLastOperation.LastStage)'" } else { 'not_started' }
            $publisherSummary = if ($null -ne $publisherLastOperation) { "pid=$($publisherLastOperation.WorkerProcessId) exit=$($publisherLastOperation.ExitCode) worker_exited=$($publisherLastOperation.WorkerExitedBeforeCleanup) last_stage='$($publisherLastOperation.LastStage)'" } else { 'not_started' }
            $physicalRootSummary = if ($null -ne $physicalRootLastOperation) { "pid=$($physicalRootLastOperation.WorkerProcessId) worker_exited=$($physicalRootLastOperation.WorkerExitedBeforeCleanup) cleanup_verified=$($physicalRootLastOperation.CleanupVerified) last_stage='$($physicalRootLastOperation.LastStage)'" } else { 'not_started' }
            Write-Warning "Preserving synthetic diagnostic files because worker exit or exact cleanup was not fully verified; root=[$rootSummary] trusted_publisher=[$publisherSummary] physical_root=[$physicalRootSummary] path=$tempRoot"
        }
        else {
            $resolvedTempRoot = [System.IO.Path]::GetFullPath($tempRoot)
            $resolvedTempParent = [System.IO.Path]::GetFullPath($env:TEMP).TrimEnd('\') + '\'
            if ($resolvedTempRoot.StartsWith($resolvedTempParent, [System.StringComparison]::OrdinalIgnoreCase) -and
                (Split-Path -Leaf $resolvedTempRoot).StartsWith('bhg-owner-signature-', [System.StringComparison]::OrdinalIgnoreCase)) {
                Remove-Item -LiteralPath $resolvedTempRoot -Recurse -Force
            }
        }
    }
    if ($allSignedBodyPassed -and $cleanupFailures.Count -gt 0) {
        throw "AllSigned tests ran, but the test certificate cleanup gate failed: $($cleanupFailures -join '; ')"
    }
}
