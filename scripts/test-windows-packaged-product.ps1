[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$EvidenceDirectory,

    [string]$ExpectedSourceCommit = '',

    [string]$ExpectedPrivateProductSourceCommit = '',

    [switch]$PassportRestartAcceptance,

    [string]$PrivateProductPackagePath = '',

    [string]$ExpectedPrivateProductPackageSha256 = '',

    [switch]$AuthorizedDisposableWindowsHost,

    [switch]$OwnerAvailableForRealCeremony
)

$ErrorActionPreference = 'Stop'
Import-Module (Join-Path $PSScriptRoot 'BhgPackagedProductAcceptance.psm1') -Force

$repoRoot = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).Path
$sourceCommit = ''
$sourceWorktreeClean = $false
$sourceStatusRead = $false
try {
    $resolvedSourceCommit = & git -C $repoRoot rev-parse --verify HEAD 2>$null
    if ($LASTEXITCODE -eq 0) { $sourceCommit = ([string]$resolvedSourceCommit).Trim().ToLowerInvariant() }
    $sourceStatus = @(& git -C $repoRoot status --porcelain=v1 --untracked-files=all 2>$null)
    $sourceStatusRead = ($LASTEXITCODE -eq 0)
    $sourceWorktreeClean = ($sourceStatusRead -and $sourceStatus.Count -eq 0)
}
catch {
    $sourceCommit = ''
}

$expectedCommit = $ExpectedSourceCommit.Trim().ToLowerInvariant()
if ([string]::IsNullOrWhiteSpace($expectedCommit)) {
    if ($env:GITHUB_SHA -match '^[0-9a-fA-F]{40}$') {
        $expectedCommit = $env:GITHUB_SHA.ToLowerInvariant()
    }
    else {
        $expectedCommit = $sourceCommit
    }
}
$expectedPrivateProductCommit = $ExpectedPrivateProductSourceCommit.Trim().ToLowerInvariant()
if ([string]::IsNullOrWhiteSpace($expectedPrivateProductCommit)) {
    $expectedPrivateProductCommit = $expectedCommit
}

$reviewedHarnessOnlyPaths = @(
    'scripts/BhgPackagedProductAcceptance.psm1',
    'scripts/enable-bhg-protected-service.ps1',
    'scripts/test-windows-packaged-passport-restart-preflight.ps1',
    'scripts/test-windows-packaged-product-contract.ps1',
    'scripts/test-windows-packaged-product.ps1',
    'scripts/test_owner_ceremony_packaging.py'
)

$evidenceRoot = [System.IO.Path]::GetFullPath($EvidenceDirectory)
if ($PassportRestartAcceptance) {
    foreach ($receiptName in @('passport-restart-acceptance.json', 'product-service-acceptance.json')) {
        $existingReceiptPath = Join-Path $evidenceRoot $receiptName
        if (Test-Path -LiteralPath $existingReceiptPath -PathType Leaf) {
            throw "Refusing to overwrite existing F14 evidence '$existingReceiptPath'. Choose a fresh EvidenceDirectory for each run."
        }
    }
}

$privateProductIdentity = $null
$privateProductSourceDelta = [ordered]@{ status = 'not_checked'; paths = @(); unapproved_paths = @(); reason = '' }
$packageName = 'DarthCeltic.BHG'
$serviceName = 'BHGProtectedState'
$publisher = 'CN=BHG CI Product Acceptance'
$packageVersion = '1.0.0.0'
if ($PassportRestartAcceptance) {
    $blockers = [System.Collections.Generic.List[string]]::new()
    if ($sourceCommit -notmatch '^[0-9a-f]{40}$' -or -not $sourceStatusRead) {
        $blockers.Add('source_revision_unavailable')
    }
    elseif (-not $sourceWorktreeClean) {
        $blockers.Add('source_worktree_not_clean')
    }
    if ($expectedCommit -notmatch '^[0-9a-f]{40}$') {
        $blockers.Add('expected_source_commit_invalid')
    }
    elseif ($sourceCommit -match '^[0-9a-f]{40}$' -and $sourceCommit -ne $expectedCommit) {
        $blockers.Add('source_commit_mismatch')
    }
    if ([string]::IsNullOrWhiteSpace($PrivateProductPackagePath)) {
        $blockers.Add('hash_pinned_private_product_package_path_required')
    }
    elseif (-not (Test-Path -LiteralPath $PrivateProductPackagePath -PathType Leaf)) {
        $blockers.Add('private_product_package_missing')
    }
    elseif ($expectedPrivateProductCommit -notmatch '^[0-9a-f]{40}$') {
        $blockers.Add('expected_private_product_source_commit_invalid')
    }
    else {
        try {
            $privateProductIdentity = Assert-BhgPrivateProductPackage -PackagePath $PrivateProductPackagePath -ExpectedSourceCommit $expectedPrivateProductCommit
            if ($ExpectedPrivateProductPackageSha256 -notmatch '^[0-9a-fA-F]{64}$') {
                $blockers.Add('expected_private_product_package_sha256_required_or_invalid')
            }
            elseif ($privateProductIdentity.package_sha256 -ne $ExpectedPrivateProductPackageSha256.ToLowerInvariant()) {
                $blockers.Add('private_product_package_sha256_mismatch')
            }
            else {
                $privateProductSourceDelta = Get-BhgPrivateProductSourceDelta -RepositoryPath $repoRoot -ProductCommit $privateProductIdentity.repository_commit -HarnessCommit $expectedCommit -AllowedPaths $reviewedHarnessOnlyPaths
                if ($privateProductSourceDelta.status -ne 'verified') {
                    $blockers.Add('private_product_source_delta_rejected: ' + $privateProductSourceDelta.reason)
                }
            }
        }
        catch {
            $blockers.Add('private_product_package_rejected: ' + $_.Exception.Message)
        }
    }
    if (-not $AuthorizedDisposableWindowsHost) {
        $blockers.Add('authorized_disposable_windows_host_not_confirmed')
    }
    if (-not $OwnerAvailableForRealCeremony) {
        $blockers.Add('real_owner_hello_or_fido_ceremony_unavailable')
    }
    if ($env:GITHUB_ACTIONS -eq 'true') {
        $blockers.Add('hosted_runner_cannot_supply_real_owner_ceremony')
    }
    if (-not [Environment]::UserInteractive) {
        $blockers.Add('interactive_windows_session_unavailable')
    }
    if ([string]::IsNullOrWhiteSpace($env:RUNNER_TEMP)) {
        $blockers.Add('isolated_runner_temp_directory_unavailable')
    }
    if ($blockers.Count -gt 0) {
        $blockedRoot = [System.IO.Path]::GetFullPath($EvidenceDirectory)
        [System.IO.Directory]::CreateDirectory($blockedRoot) | Out-Null
        $blockedReport = [ordered]@{
            schema_version = 1
            status = 'blocked'
            scenario = 'F14-packaged-passport-save-stop-restart-readback'
            source_commit = $sourceCommit
            expected_source_commit = $expectedCommit
            expected_private_product_source_commit = $expectedPrivateProductCommit
            source_worktree_clean = $sourceWorktreeClean
            package_source_commit = if ($null -ne $privateProductIdentity) { $privateProductIdentity.repository_commit } else { '' }
            private_product_source_delta_status = $privateProductSourceDelta.status
            private_product_source_delta_paths = @($privateProductSourceDelta.paths)
            private_product_source_delta_unapproved_paths = @($privateProductSourceDelta.unapproved_paths)
            package_source_file = if ($null -ne $privateProductIdentity) { $privateProductIdentity.package_file } else { '' }
            package_source_sha256 = if ($null -ne $privateProductIdentity) { $privateProductIdentity.package_sha256 } else { '' }
            expected_private_product_package_sha256 = $ExpectedPrivateProductPackageSha256.ToLowerInvariant()
            package_name = if ($null -ne $privateProductIdentity) { $privateProductIdentity.package_name } else { $packageName }
            package_version = if ($null -ne $privateProductIdentity) { $privateProductIdentity.package_version } else { $packageVersion }
            package_publisher = if ($null -ne $privateProductIdentity) { $privateProductIdentity.package_publisher } else { $publisher }
            package_build_kind = if ($null -ne $privateProductIdentity) { $privateProductIdentity.build_kind } else { '' }
            package_go_build_tags = if ($null -ne $privateProductIdentity) { @($privateProductIdentity.go_build_tags) } else { @() }
            package_manifest_sha256 = if ($null -ne $privateProductIdentity) { $privateProductIdentity.manifest_sha256 } else { '' }
            package_broker_sha256 = if ($null -ne $privateProductIdentity) { $privateProductIdentity.broker_sha256 } else { '' }
            package_openssl_runtime = if ($null -ne $privateProductIdentity) { $privateProductIdentity.openssl_runtime } else { '' }
            package_openssl_sha256 = if ($null -ne $privateProductIdentity) { $privateProductIdentity.openssl_runtime_sha256 } else { '' }
            expected_passport_source_commit = if ($null -ne $privateProductIdentity) { $privateProductIdentity.repository_commit } else { '' }
            expected_passport_sqlcipher_release = if ($null -ne $privateProductIdentity) { $privateProductIdentity.sqlcipher_release } else { '' }
            expected_passport_sqlcipher_source_commit = if ($null -ne $privateProductIdentity) { $privateProductIdentity.sqlcipher_source_commit } else { '' }
            expected_passport_sqlcipher_static_library_sha256 = if ($null -ne $privateProductIdentity) { $privateProductIdentity.sqlcipher_static_library_sha256 } else { '' }
            blockers = $blockers.ToArray()
            package_or_service_mutation_started = $false
            authorized_disposable_windows_host_asserted = [bool]$AuthorizedDisposableWindowsHost
            real_owner_ceremony_available_asserted = [bool]$OwnerAvailableForRealCeremony
            operator_assertions_verified_by_harness = $false
            harness_virtual_authenticator_added = $false
            harness_performed_writes = $false
            evidence_class = 'preflight_only'
        }
        $blockedPath = Join-Path $blockedRoot 'passport-restart-acceptance.json'
        [System.IO.File]::WriteAllText($blockedPath, ($blockedReport | ConvertTo-Json -Depth 8), [System.Text.UTF8Encoding]::new($false))
        Write-Output "F14 packaged Passport acceptance is blocked before package or service changes: $($blockers -join ', ')"
        Write-Output "Preflight report: $blockedPath"
        return
    }
}

$runRootID = [Guid]::NewGuid().ToString('N')
$runRoot = ''
$packageOutput = ''
$certificatePath = ''
$runRootClaim = $null
$certificate = $null
$trustedCertificate = $null
$installedPackage = $null
$packageInstalledByHarness = $false
$serviceInstallRoot = ''
$serviceInstallRootCreated = $false
$serviceExecutablePath = ''
$serviceDataRoot = ''
$serviceDataRootCreated = $false
$serviceRuntimeMarkerRoot = ''
$serviceStartedAt = $null
$activatedProcessIDs = [System.Collections.Generic.List[uint32]]::new()
$uiReports = [System.Collections.Generic.List[object]]::new()
$acceptanceTimeline = [System.Collections.Generic.List[object]]::new()
$script:acceptanceStage = 'harness_start'
$script:passportRestartRunID = $null
$result = [ordered]@{
    status = 'started'
    experiment_id = $(if ($PassportRestartAcceptance) { 'F14-packaged-passport-save-stop-restart-readback' } else { 'F01-F02-packaged-localservice-source-linked-passport-v14' })
    experiment_hypothesis = $(if ($PassportRestartAcceptance) {
        'The installed owner uses a real Windows Hello/FIDO ceremony to save one fixed synthetic source-linked Passport item, exits the packaged UI, then reads the exact item and citation after an explicit LocalService stop/start. The harness adds no virtual authenticator and performs no Passport write. Its observations do not independently attest physical owner presence or qualify the persistent store for real personal data. Provider writes, invoice sending, and payment recording remain disabled.'
    } else {
        'The installed broker/service journey exercises the fixed synthetic agreement passage through the rendered owner UI, fresh UV-required action, LocalService-owned append-only record, full service restart, exact citation recovery, and stale completion rejection. The WebView2 CDP authenticator is synthetic test evidence; physical owner presence is false. The item contains no user data and does not qualify the SQLCipher vault. Provider writes, invoice sending, and payment recording remain disabled.'
    })
    commit = $sourceCommit
    expected_source_commit = $expectedCommit
    source_worktree_clean = $sourceWorktreeClean
    package_family = ''
    package_name = if ($null -ne $privateProductIdentity) { $privateProductIdentity.package_name } else { $packageName }
    package_version = if ($null -ne $privateProductIdentity) { $privateProductIdentity.package_version } else { $packageVersion }
    package_publisher = if ($null -ne $privateProductIdentity) { $privateProductIdentity.package_publisher } else { $publisher }
    package_source_file = if ($null -ne $privateProductIdentity) { $privateProductIdentity.package_file } else { '' }
    package_source_commit = if ($null -ne $privateProductIdentity) { $privateProductIdentity.repository_commit } else { '' }
    private_product_source_delta_status = $privateProductSourceDelta.status
    private_product_source_delta_paths = @($privateProductSourceDelta.paths)
    private_product_source_delta_unapproved_paths = @($privateProductSourceDelta.unapproved_paths)
    package_source_sha256 = if ($null -ne $privateProductIdentity) { $privateProductIdentity.package_sha256 } else { '' }
    expected_private_product_source_commit = $expectedPrivateProductCommit
    expected_private_product_package_sha256 = $ExpectedPrivateProductPackageSha256.ToLowerInvariant()
    package_sha256 = ''
    package_build_kind = if ($null -ne $privateProductIdentity) { $privateProductIdentity.build_kind } else { '' }
    package_go_build_tags = if ($null -ne $privateProductIdentity) { @($privateProductIdentity.go_build_tags) } else { @() }
    package_manifest_sha256 = if ($null -ne $privateProductIdentity) { $privateProductIdentity.manifest_sha256 } else { '' }
    package_broker_sha256 = if ($null -ne $privateProductIdentity) { $privateProductIdentity.broker_sha256 } else { '' }
    package_openssl_runtime = if ($null -ne $privateProductIdentity) { $privateProductIdentity.openssl_runtime } else { '' }
    package_openssl_sha256 = if ($null -ne $privateProductIdentity) { $privateProductIdentity.openssl_runtime_sha256 } else { '' }
    expected_passport_source_commit = if ($null -ne $privateProductIdentity) { $privateProductIdentity.repository_commit } else { '' }
    expected_passport_sqlcipher_release = if ($null -ne $privateProductIdentity) { $privateProductIdentity.sqlcipher_release } else { '' }
    expected_passport_sqlcipher_source_commit = if ($null -ne $privateProductIdentity) { $privateProductIdentity.sqlcipher_source_commit } else { '' }
    expected_passport_sqlcipher_static_library_sha256 = if ($null -ne $privateProductIdentity) { $privateProductIdentity.sqlcipher_static_library_sha256 } else { '' }
    appcontainer_sid = ''
    service_executable_sha256 = ''
    service_openssl_runtime_sha256 = ''
    service_sid_type = 'unqualified'
    service_state_root_initialized = $false
    service_runtime_marker_root_initialized = $false
    same_user_runtime_marker_root_denied = $false
    same_user_owner_auth_database_denied = $false
    same_user_execution_database_denied = $false
    post_restart_same_user_owner_auth_database_denied = $false
    post_restart_same_user_execution_database_denied = $false
    service_restarted = $false
    broker_to_service_authenticated = $null
    broker_service_interaction_observation = 'not_observed'
    broker_service_interaction_observations = @()
    unpackaged_same_user_peer_denied = $false
    appcontainer_pipe_peer_denied = $null
    same_package_peer_test = [ordered]@{
        status = 'not_run'
        scope = 'acceptance_only_debug_apphost'
        denial_result = ''
        exit_code = $null
        output = ''
        reason = 'The same-package direct pipe probe is compiled into the acceptance-only Debug AppHost; it is not run by the normal private-product Release AppHost.'
    }
    service_pipe_rejections = @()
    service_pipe_diagnostics = @()
    service_storage_diagnostics = @()
    verified_broker_client = $null
    service_token_process_open_probe = $null
    ui_report_decode_error = ''
    ui_report_raw = ''
    ui_report_error = ''
    api_requests = @()
    broker_processes = @()
    acceptance_timeline = @()
    failure_stage = ''
    cleanup_status = 'not_started'
    cleanup_failure = ''
    activation_diagnostic = ''
    first_launch = $null
    after_service_restart = $null
    synthetic_owner_journey_completed = $false
    synthetic_owner_journey_recovered = $false
    synthetic_passport_journey_completed = $false
    synthetic_passport_journey_recovered = $false
    synthetic_passport_duplicate_rejected = $false
    synthetic_owner_action_replay_rejected = $false
    passport_restart_acceptance = $null
    authorized_disposable_windows_host_asserted = [bool]$AuthorizedDisposableWindowsHost
    real_owner_ceremony_available_asserted = [bool]$OwnerAvailableForRealCeremony
    owner_ceremony_automation = $(if ($PassportRestartAcceptance) { 'none; owner must use the rendered real Windows Hello/FIDO ceremony' } else { 'synthetic virtual authenticator in the existing package smoke' })
    owner_verification = 'unqualified'
    provider_writes_enabled = $false
    invoice_send_enabled = $false
    payment_recording_enabled = $false
    failure = ''
}
$script:ownerJourneyRunID = $null
$script:ownerJourneyReplayPath = $null

Add-Type -TypeDefinition @'
using System;
using System.Collections.Generic;
using System.IO;
using System.IO.Pipes;
using System.Runtime.InteropServices;
using System.Security.Principal;
using System.Text;
using Microsoft.Win32.SafeHandles;

[ComImport]
[Guid("2e941141-7f97-4756-ba1d-9decde894a3d")]
[InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
public interface IBHGApplicationActivationManager
{
    [PreserveSig]
    int ActivateApplication(
        [MarshalAs(UnmanagedType.LPWStr)] string appUserModelId,
        [MarshalAs(UnmanagedType.LPWStr)] string arguments,
        uint options,
        out uint processId);
}

public static class BHGWindowsProductAcceptance
{
    private const uint GenericRead = 0x80000000;
    private const uint GenericWrite = 0x40000000;
    private const uint FileShareRead = 0x00000001;
    private const uint OpenExisting = 3;
    private const uint QueryLimitedInformation = 0x00001000;
    private const uint Synchronize = 0x00100000;
    private const uint WaitObject0 = 0x00000000;
    private const uint WaitTimeout = 0x00000102;
    private static readonly object ProcessHandleGate = new object();
    private static readonly Dictionary<uint, SafeProcessHandle> ActivatedProcessHandles = new Dictionary<uint, SafeProcessHandle>();

    [DllImport("userenv.dll", CharSet = CharSet.Unicode)]
    private static extern int GetAppContainerFolderPath(string appContainerSid, out IntPtr path);

    [DllImport("ole32.dll")]
    private static extern void CoTaskMemFree(IntPtr memory);

    [DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    private static extern bool WaitNamedPipeW(string name, uint timeoutMilliseconds);

    [DllImport("kernel32.dll", SetLastError = true)]
    private static extern SafeProcessHandle OpenProcess(uint desiredAccess, bool inheritHandle, uint processId);

    [DllImport("kernel32.dll", SetLastError = true)]
    private static extern uint WaitForSingleObject(SafeProcessHandle handle, uint milliseconds);

    [DllImport("kernel32.dll", SetLastError = true)]
    private static extern bool GetExitCodeProcess(SafeProcessHandle handle, out uint exitCode);

    [DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    private static extern SafeFileHandle CreateFileW(
        string name, uint desiredAccess, uint shareMode, IntPtr securityAttributes,
        uint creationDisposition, uint flagsAndAttributes, IntPtr templateFile);

    [DllImport("kernel32.dll", EntryPoint = "CreateFileW", CharSet = CharSet.Unicode, SetLastError = true)]
    private static extern SafeFileHandle CreateReadOnlyFileW(
        string name, uint desiredAccess, uint shareMode, IntPtr securityAttributes,
        uint creationDisposition, uint flagsAndAttributes, IntPtr templateFile);

    public static int TryOpenProtectedFileRead(string path)
    {
        using (SafeFileHandle handle = CreateReadOnlyFileW(path, GenericRead, FileShareRead, IntPtr.Zero, OpenExisting, 0, IntPtr.Zero))
        {
            return handle == null || handle.IsInvalid ? Marshal.GetLastWin32Error() : 0;
        }
    }

    [DllImport("kernel32.dll", SetLastError = true)]
    private static extern bool WriteFile(SafeFileHandle handle, byte[] buffer, uint bytesToWrite,
        out uint bytesWritten, IntPtr overlapped);

    [DllImport("kernel32.dll", SetLastError = true)]
    private static extern bool ReadFile(SafeFileHandle handle, byte[] buffer, uint bytesToRead,
        out uint bytesRead, IntPtr overlapped);

    public static string AppContainerFolder(string appContainerSid)
    {
        SecurityIdentifier sid = new SecurityIdentifier(appContainerSid);
        if (!sid.Value.StartsWith("S-1-15-2-", StringComparison.Ordinal) || sid.Value == "S-1-15-2-1" || sid.Value == "S-1-15-2-2")
            throw new InvalidOperationException("The configured service SID is not a package-specific AppContainer SID.");
        IntPtr path = IntPtr.Zero;
        int result = GetAppContainerFolderPath(sid.Value, out path);
        if (result < 0) throw new COMException("GetAppContainerFolderPath failed for SID " + sid.Value + ".", result);
        if (path == IntPtr.Zero) throw new InvalidOperationException("Windows returned an empty AppContainer profile path.");
        try
        {
            string value = Marshal.PtrToStringUni(path) ?? "";
            if (value.Length == 0 || !Path.IsPathRooted(value)) throw new InvalidOperationException("Windows returned an invalid AppContainer profile path.");
            return Path.GetFullPath(value);
        }
        finally { CoTaskMemFree(path); }
    }

    public static uint Launch(string appUserModelId, string arguments)
    {
        Type managerType = Type.GetTypeFromCLSID(new Guid("45BA127D-10A8-46EA-8AB7-56EA9078943C"), true);
        object managerObject = Activator.CreateInstance(managerType);
        try
        {
            var manager = (IBHGApplicationActivationManager)managerObject;
            uint processId;
            int result = manager.ActivateApplication(appUserModelId, arguments, 0, out processId);
            if (result < 0) Marshal.ThrowExceptionForHR(result);
            if (processId == 0) throw new InvalidOperationException("Windows did not return the activated BHG process ID.");
            var processHandle = OpenProcess(QueryLimitedInformation | Synchronize, false, processId);
            if (processHandle == null || processHandle.IsInvalid)
            {
                int error = Marshal.GetLastWin32Error();
                if (processHandle != null) processHandle.Dispose();
                throw new System.ComponentModel.Win32Exception(error, "Could not retain the activated BHG process handle.");
            }
            lock (ProcessHandleGate)
            {
                SafeProcessHandle previous;
                if (ActivatedProcessHandles.TryGetValue(processId, out previous)) previous.Dispose();
                ActivatedProcessHandles[processId] = processHandle;
            }
            return processId;
        }
        finally
        {
            if (Marshal.IsComObject(managerObject)) Marshal.ReleaseComObject(managerObject);
        }
    }

    public static string ActivatedProcessStatus(uint processId)
    {
        lock (ProcessHandleGate)
        {
            SafeProcessHandle handle;
            if (!ActivatedProcessHandles.TryGetValue(processId, out handle)) return "no retained process handle";
            uint wait = WaitForSingleObject(handle, 0);
            if (wait == WaitTimeout) return "still running";
            if (wait != WaitObject0) return "process wait returned " + wait;
            uint exitCode;
            if (!GetExitCodeProcess(handle, out exitCode))
            {
                return "exit code query failed with Win32 error " + Marshal.GetLastWin32Error();
            }
            return "exited with code " + exitCode;
        }
    }

    public static string WaitForActivatedProcessExit(uint processId, uint timeoutMilliseconds)
    {
        if (timeoutMilliseconds > 30000) throw new ArgumentOutOfRangeException("timeoutMilliseconds");
        lock (ProcessHandleGate)
        {
            SafeProcessHandle handle;
            if (!ActivatedProcessHandles.TryGetValue(processId, out handle)) return "no retained process handle";
            uint wait = WaitForSingleObject(handle, timeoutMilliseconds);
            if (wait == WaitTimeout) return "still running";
            if (wait != WaitObject0) return "process wait returned " + wait + "; win32_error=" + Marshal.GetLastWin32Error();
            uint exitCode;
            if (!GetExitCodeProcess(handle, out exitCode))
            {
                return "exit code query failed with Win32 error " + Marshal.GetLastWin32Error();
            }
            return "exited with code " + exitCode;
        }
    }

    public static void ReleaseActivatedProcess(uint processId)
    {
        lock (ProcessHandleGate)
        {
            SafeProcessHandle handle;
            if (ActivatedProcessHandles.TryGetValue(processId, out handle))
            {
                ActivatedProcessHandles.Remove(processId);
                handle.Dispose();
            }
        }
    }

    public static int TryOpenProductServicePipeAsCurrentUser()
    {
        const string name = @"\\.\pipe\BHG.ProductService.v1";
        byte[] request = Encoding.ASCII.GetBytes("GET /healthz HTTP/1.1\r\nHost: 127.0.0.1:8787\r\nConnection: close\r\n\r\n");
        for (int attempt = 0; attempt < 3; attempt++)
        {
            if (!WaitNamedPipeW(name, 1000))
            {
                int waitError = Marshal.GetLastWin32Error();
                if (waitError == 231) continue;
                return waitError;
            }
            SafeFileHandle handle = CreateFileW(name, GenericRead | GenericWrite, 0, IntPtr.Zero, OpenExisting, 0, IntPtr.Zero);
            try
            {
                if (!handle.IsInvalid)
                {
                    uint written;
                    if (!WriteFile(handle, request, (uint)request.Length, out written, IntPtr.Zero))
                    {
                        int writeError = Marshal.GetLastWin32Error();
                        return writeError;
                    }
                    if (written != request.Length) return 0;
                    byte[] response = new byte[1];
                    uint bytesRead;
                    if (ReadFile(handle, response, 1, out bytesRead, IntPtr.Zero)) return bytesRead == 0 ? 109 : 0;
                    return Marshal.GetLastWin32Error();
                }
                int openError = Marshal.GetLastWin32Error();
                if (openError == 231) continue;
                return openError;
            }
            finally
            {
                handle.Dispose();
            }
        }
        return 231;
    }
}
'@

function Assert-PackagedSmoke {
    param(
        [Parameter(Mandatory = $true)][object]$Report,
        [Parameter(Mandatory = $true)][string]$Label,
        [Parameter(Mandatory = $true)][ValidateSet('initial', 'post_restart')][string]$Phase
    )

    if ($Report.error) { throw "$Label UI smoke reported an error: $($Report.error)" }
    if ($Report.origin -ne 'http://localhost:8787' -or $Report.path -ne '/commitments/' -or $Report.view -ne 'workbench' -or
        -not $Report.uiRoot -or -not $Report.logoLoaded) {
        throw "$Label did not render the packaged BHG Workbench and logo through its application origin."
    }
    if ($Report.securityStatus -ne 200 -or $Report.healthStatus -ne 200 -or $Report.runtimeMode -ne 'windows-packaged-broker') {
        throw "$Label did not receive the service security and health responses through the installed broker. security=$($Report.securityStatus); health=$($Report.healthStatus); runtime=$($Report.runtimeMode); requests=$($Report.apiRequests | ConvertTo-Json -Depth 4 -Compress)"
    }
    if ($Report.ownerVerificationStatus -ne 200 -or $Report.ownerVerificationAvailable -ne $true -or
        $Report.ownerCredentialEnrolled -ne $true -or
        $null -eq $Report.ownerSyntheticPassportItem -or
        $Report.ownerSyntheticPassportItem.item_id -ne 'passport.synthetic.payment-term.v1' -or
        $Report.ownerSyntheticPassportItem.source_ref -ne 'bhg://fixtures/synthetic-agreement/payment-terms-v1' -or
        $Report.ownerSyntheticPassportItem.citation.quote -ne 'Payment is due within 30 calendar days after the invoice date.') {
        throw "$Label did not report the enrolled owner and exact source-linked synthetic Passport item from service-owned state."
    }
    $expectedPassportState = if ($Phase -eq 'post_restart') { 'recovered after service restart' } else { 'saved; restart recovery not verified' }
    $expectedPassportHeading = if ($Phase -eq 'post_restart') { 'Recovered synthetic Passport item' } else { 'Saved synthetic Passport item' }
    $passportItem = $Report.ownerSyntheticPassportItem
    $expectedCitationLabel = '{0}, bytes {1}{2}{3}' -f $passportItem.citation.section_label, $passportItem.citation.start_byte, [char]0x2013, $passportItem.citation.end_byte
    foreach ($requiredPassportText in @(
        [string]$passportItem.title,
        [string]$passportItem.text,
        [string]$passportItem.source_ref,
        [string]$passportItem.source_sha256,
        [string]$passportItem.citation.section_label,
        $expectedCitationLabel,
        [string]$passportItem.citation.quote,
        [string]$passportItem.citation.quote_sha256
    )) {
        if (-not ([string]$Report.ownerPanelText).Contains($requiredPassportText)) {
            throw "$Label did not render the exact source-linked Passport field '$requiredPassportText' in the owner panel."
        }
    }
    if (-not $Report.ownerPanelRendered -or $Report.ownerPanelTitle -ne 'Owner verification and recovery' -or
        -not $Report.ownerPanelStatusMatchesService -or $Report.ownerPanelEnrollmentReady -or
        $Report.ownerPanelText -notmatch 'Owner credential: enrolled' -or
        $Report.ownerPanelText -notmatch ([regex]::Escape("synthetic Passport item: $expectedPassportState")) -or
        $Report.ownerPanelText -notmatch ([regex]::Escape($expectedPassportHeading)) -or
        $Report.ownerPanelText -notmatch 'bhg://fixtures/synthetic-agreement/payment-terms-v1' -or
        $Report.ownerPanelText -notmatch 'Payment is due within 30 calendar days after the invoice date.' -or
        $Report.ownerPanelText -match 'Set up Windows Hello or a security key') {
        throw "$Label did not render the recovered, enrolled owner state and nonempty synthetic result in the Workbench."
    }
    if ($Report.executionLedger -ne 'ready-synthetic-only' -or $Report.providerDispatch -ne 'disabled' -or $Report.sensitiveAvailable -ne $true -or $Report.workbenchStatus -ne 409) {
        throw "$Label service boundary did not match the enrolled synthetic-only workflow. ledger=$($Report.executionLedger); provider=$($Report.providerDispatch); sensitive=$($Report.sensitiveAvailable); workbench=$($Report.workbenchStatus)."
    }
    if ($Report.pipeConnectCount -lt 1 -or $Report.bridgeFailure -ne 'none') {
        throw "$Label did not complete at least one clean packaged UI pipe request."
    }
    if ($Report.webAuthnAvailable -ne $true) {
        throw "$Label WebView2 did not expose the WebAuthn credential API needed by the owner enrollment UI."
    }
}

function Set-AcceptanceStage {
    param([Parameter(Mandatory = $true)][string]$Stage)

    $script:acceptanceStage = $Stage
}

function Test-SameUserCannotEnumerateProtectedDirectory {
    param([Parameter(Mandatory = $true)][string]$Path)
    try {
        $null = @(Get-ChildItem -LiteralPath $Path -Force -ErrorAction Stop)
        return $false
    }
    catch {
        $exception = $_.Exception
        while ($null -ne $exception) {
            if ($exception -is [System.UnauthorizedAccessException] -or $exception.HResult -eq -2147024891) {
                return $true
            }
            $exception = $exception.InnerException
        }
        throw
    }
}

function Test-SameUserCannotReadProtectedFile {
    param([Parameter(Mandatory = $true)][string]$Path)
    $win32Error = [BHGWindowsProductAcceptance]::TryOpenProtectedFileRead($Path)
    $outcome = if ($win32Error -eq 0) { 'allowed' } elseif ($win32Error -eq 5) { 'denied' } else { 'failed' }
    return [ordered]@{
        result = $outcome
        win32_error = $win32Error
        access_operation = 'CreateFileW'
        access_rights = 'GENERIC_READ'
        access_mask = '0x80000000'
        share_mode = 'FILE_SHARE_READ'
        creation_disposition = 'OPEN_EXISTING'
    }
}

function Add-AcceptanceTimelineEvent {
    param(
        [Parameter(Mandatory = $true)][string]$Stage,
        [Parameter(Mandatory = $true)][string]$Outcome,
        [string]$Detail = ''
    )

    $event = [ordered]@{
        time_utc = [DateTime]::UtcNow.ToString('o')
        stage = $Stage
        outcome = $Outcome
    }
    if (-not [string]::IsNullOrWhiteSpace($Detail)) { $event.detail = $Detail }
    $acceptanceTimeline.Add($event)
}

function Write-AcceptanceEvidenceReceipts {
    if (-not (Test-Path -LiteralPath $evidenceRoot -PathType Container)) { return }
    $result.acceptance_timeline = $acceptanceTimeline.ToArray()
    if ($PassportRestartAcceptance) {
        $passportEvidencePath = Join-Path $evidenceRoot 'passport-restart-acceptance.json'
        $passportEvidence = New-BhgPassportAcceptanceReceipt -Result $result
        [System.IO.File]::WriteAllText($passportEvidencePath, ($passportEvidence | ConvertTo-Json -Depth 16), [System.Text.UTF8Encoding]::new($false))
    }
    $evidencePath = Join-Path $evidenceRoot 'product-service-acceptance.json'
    [System.IO.File]::WriteAllText($evidencePath, ($result | ConvertTo-Json -Depth 16), [System.Text.UTF8Encoding]::new($false))
}

function Record-AcceptanceCleanupFailure {
    param([Parameter(Mandatory = $true)][string]$Message)

    $result.cleanup_status = 'failed'
    if ([string]::IsNullOrWhiteSpace([string]$result.cleanup_failure)) { $result.cleanup_failure = $Message }
    else { $result.cleanup_failure = [string]$result.cleanup_failure + '; ' + $Message }
    Add-AcceptanceTimelineEvent -Stage 'cleanup' -Outcome 'failed' -Detail $Message
    if ($result.status -ne 'failed') {
        $result.status = 'failed'
        if ([string]::IsNullOrWhiteSpace([string]$result.failure_stage)) { $result.failure_stage = 'cleanup' }
        if ([string]::IsNullOrWhiteSpace([string]$result.failure)) { $result.failure = "Acceptance cleanup failed: $Message" }
    }
    Write-Warning "Acceptance cleanup failed; see retained receipt. $Message"
}

function Get-PackagedBrokerDiagnosticPaths {
    param([Parameter(Mandatory = $true)][uint32]$ProcessID)

    $fileName = "bhg-product-acceptance-broker-$ProcessID.log"
    $paths = [System.Collections.Generic.List[string]]::new()
    if (-not [string]::IsNullOrWhiteSpace([string]$result.appcontainer_sid)) {
        try {
            $profileTemp = Join-Path ([BHGWindowsProductAcceptance]::AppContainerFolder($result.appcontainer_sid)) 'Temp'
            $profilePath = Join-Path $profileTemp $fileName
            if (-not $paths.Contains($profilePath)) { $paths.Add($profilePath) }
        }
        catch {
            Add-AcceptanceTimelineEvent -Stage 'broker_diagnostic_path' -Outcome 'appcontainer_temp_unavailable' -Detail ("exception_type={0}; hresult=0x{1}" -f $_.Exception.GetType().Name, [BitConverter]::ToUInt32([BitConverter]::GetBytes([int]$_.Exception.HResult), 0).ToString('X8'))
        }
    }
    foreach ($directory in @($env:TMP, $env:TEMP, [System.IO.Path]::GetTempPath())) {
        if ([string]::IsNullOrWhiteSpace($directory)) { continue }
        $candidate = Join-Path ([System.IO.Path]::GetFullPath($directory)) $fileName
        if (-not $paths.Contains($candidate)) { $paths.Add($candidate) }
    }
    return $paths.ToArray()
}

function Update-ServicePipeRejections {
    if ($null -eq $serviceStartedAt) { return }
    $events = @(Get-WinEvent -FilterHashtable @{
        LogName = 'Application'
        ProviderName = $serviceName
        Id = 200, 201, 202, 203
        StartTime = $serviceStartedAt
    } -MaxEvents 50 -ErrorAction SilentlyContinue)
    $rejections = [System.Collections.Generic.List[object]]::new()
    $diagnostics = [System.Collections.Generic.List[object]]::new()
    $storageDiagnostics = [System.Collections.Generic.List[object]]::new()
    foreach ($event in ($events | Sort-Object TimeCreated)) {
        $message = [string]$event.Message
        $stageMatch = [regex]::Match($message, '(?:reason|stage)=([a-z_]+)')
        $phaseMatch = [regex]::Match($message, 'phase=([a-z_]+)')
        if (-not $stageMatch.Success) { continue }
        $codeMatch = [regex]::Match($message, 'win32_error=(\d+)')
        $operationMatch = [regex]::Match($message, 'access_operation=([A-Za-z_]+)')
        $maskMatch = [regex]::Match($message, 'access_mask=(0x[0-9A-Fa-f]{8})')
        $resultMatch = [regex]::Match($message, 'result=([a-z_]+)')
        $clientPIDMatch = [regex]::Match($message, 'client_pid=(\d+)')
        $checksMatch = [regex]::Match($message, 'checks=([a-z_,]+)')
        $revertedMatch = [regex]::Match($message, 'impersonation_reverted=(true|false)')
        $sqliteCodeMatch = [regex]::Match($message, 'sqlite_code=(-?\d+)')
        $fileOperationMatch = [regex]::Match($message, 'file_operation=([A-Za-z_]+)')
        $errorClassMatch = [regex]::Match($message, 'error_class=([a-z_]+)')
        $record = [ordered]@{
            time_utc = $event.TimeCreated.ToUniversalTime().ToString('o')
            event_id = [int]$event.Id
            phase = if ($phaseMatch.Success) { $phaseMatch.Groups[1].Value } else { '' }
            stage = $stageMatch.Groups[1].Value
            result = if ($resultMatch.Success) { $resultMatch.Groups[1].Value } else { '' }
            win32_error = if ($codeMatch.Success) { [uint32]$codeMatch.Groups[1].Value } else { 0 }
            access_operation = if ($operationMatch.Success) { $operationMatch.Groups[1].Value } else { 'none' }
            access_mask = if ($maskMatch.Success) { $maskMatch.Groups[1].Value } else { '0x00000000' }
            client_pid = if ($clientPIDMatch.Success) { [uint32]$clientPIDMatch.Groups[1].Value } else { 0 }
            checks = if ($checksMatch.Success) { $checksMatch.Groups[1].Value } else { '' }
            impersonation_reverted = if ($revertedMatch.Success) { [bool]::Parse($revertedMatch.Groups[1].Value) } else { $null }
        }
        $diagnostics.Add($record)
        if ($event.Id -eq 200) { $rejections.Add($record) }
        if ($event.Id -eq 201 -and $record.stage -eq 'process_open') { $result.service_token_process_open_probe = $record }
        if ($event.Id -eq 202 -and $record.stage -eq 'identity_verified') { $result.verified_broker_client = $record }
        if ($event.Id -eq 203) {
            $storageDiagnostics.Add([ordered]@{
                time_utc = $record.time_utc
                stage = $record.stage
                result = $record.result
                win32_error = $record.win32_error
                sqlite_code = if ($sqliteCodeMatch.Success) { [int]$sqliteCodeMatch.Groups[1].Value } else { 0 }
                file_operation = if ($fileOperationMatch.Success) { $fileOperationMatch.Groups[1].Value } else { 'none' }
                error_class = if ($errorClassMatch.Success) { $errorClassMatch.Groups[1].Value } else { 'unknown' }
            })
        }
    }
    $result.service_pipe_rejections = $rejections.ToArray()
    $result.service_pipe_diagnostics = $diagnostics.ToArray()
    $result.service_storage_diagnostics = $storageDiagnostics.ToArray()
    Add-AcceptanceTimelineEvent -Stage 'service_pipe_diagnostics_collected' -Outcome 'complete' -Detail ("events={0}; rejections={1}; broker_identity_verified={2}; service_token_probe={3}; storage_diagnostics={4}" -f $diagnostics.Count, $rejections.Count, ($null -ne $result.verified_broker_client), ($null -ne $result.service_token_process_open_probe), $storageDiagnostics.Count)
    if ($result.service_pipe_rejections.Count -gt 0) {
        $summary = ($result.service_pipe_rejections | ForEach-Object { $_.stage }) -join ', '
        if ($result.activation_diagnostic) { $result.activation_diagnostic += " | service pipe rejections: $summary" }
        else { $result.activation_diagnostic = "service pipe rejections: $summary" }
    }
}

function Capture-PackagedBrokerDiagnostics {
    param([Parameter(Mandatory = $true)][uint32]$ProcessID)

    $appContainerDiagnosticPath = ''
    if (-not [string]::IsNullOrWhiteSpace([string]$result.appcontainer_sid)) {
        try {
            $profileTemp = Join-Path ([BHGWindowsProductAcceptance]::AppContainerFolder($result.appcontainer_sid)) 'Temp'
            $appContainerDiagnosticPath = Join-Path $profileTemp "bhg-product-acceptance-broker-$ProcessID.log"
        }
        catch { }
    }
    foreach ($diagnosticPath in Get-PackagedBrokerDiagnosticPaths -ProcessID $ProcessID) {
        if (-not (Test-Path -LiteralPath $diagnosticPath -PathType Leaf)) { continue }
        $diagnosticScope = if (-not [string]::IsNullOrWhiteSpace($appContainerDiagnosticPath) -and [System.StringComparer]::OrdinalIgnoreCase.Equals($diagnosticPath, $appContainerDiagnosticPath)) { 'appcontainer_profile_temp' } else { 'runner_or_system_temp' }
        try {
            $result.activation_diagnostic = [System.IO.File]::ReadAllText($diagnosticPath, [System.Text.Encoding]::UTF8).Trim()
            Add-AcceptanceTimelineEvent -Stage 'broker_diagnostic_log' -Outcome 'captured' -Detail ("scope={0}; characters={1}" -f $diagnosticScope, $result.activation_diagnostic.Length)
        }
        catch {
            $readException = $_.Exception
            $exceptionType = $readException.GetType().Name
            $exceptionChain = [System.Collections.Generic.List[string]]::new()
            $nativeErrorCode = $null
            $rootException = $readException
            $cursor = $readException
            while ($null -ne $cursor -and $exceptionChain.Count -lt 8) {
                $exceptionChain.Add($cursor.GetType().FullName)
                if ($cursor -is [System.ComponentModel.Win32Exception]) { $nativeErrorCode = [int]$cursor.NativeErrorCode }
                $rootException = $cursor
                $cursor = $cursor.InnerException
            }
            $fileLength = $null
            $fileAttributes = ''
            try {
                $fileInfo = Get-Item -LiteralPath $diagnosticPath -Force -ErrorAction Stop
                $fileLength = [long]$fileInfo.Length
                $fileAttributes = [string]$fileInfo.Attributes
            }
            catch { }
            $errorCategory = 'other_io_error'
            if ($readException -is [System.UnauthorizedAccessException]) { $errorCategory = 'access_denied' }
            elseif ($readException -is [System.IO.FileNotFoundException] -or $readException -is [System.IO.DirectoryNotFoundException]) { $errorCategory = 'path_not_found' }
            elseif ($readException.Message -match '(?i)used by another process|sharing violation') { $errorCategory = 'sharing_violation' }
            $rootMessage = [string]$rootException.Message
            $rootMessage = [regex]::Replace($rootMessage, '(?i)[A-Z]:\\[^\s"'']+', '<path>')
            if ($rootMessage.Length -gt 240) { $rootMessage = $rootMessage.Substring(0, 240) }
            $result.broker_diagnostic_read_failure = [ordered]@{
                scope = $diagnosticScope
                api = 'System.IO.File.ReadAllText'
                requested_access = 'GENERIC_READ'
                share_mode = 'FILE_SHARE_READ'
                file_length = $fileLength
                file_attributes = $fileAttributes
                exception_chain = $exceptionChain.ToArray()
                native_error_code = $nativeErrorCode
                root_exception = $rootException.GetType().FullName
                root_hresult = ('0x{0}' -f [BitConverter]::ToUInt32([BitConverter]::GetBytes([int]$rootException.HResult), 0).ToString('X8'))
                root_message = $rootMessage
            }
            Add-AcceptanceTimelineEvent -Stage 'broker_diagnostic_log' -Outcome 'read_failed' -Detail ("scope={0}; exception_type={1}; hresult=0x{2}; native_error={3}; error_category={4}; length={5}" -f $diagnosticScope, $exceptionType, [BitConverter]::ToUInt32([BitConverter]::GetBytes([int]$readException.HResult), 0).ToString('X8'), $nativeErrorCode, $errorCategory, $fileLength)
        }
        return
    }
    Add-AcceptanceTimelineEvent -Stage 'broker_diagnostic_log' -Outcome 'not_found'
}

function Invoke-PackagedSmoke {
    param([Parameter(Mandatory = $true)][string]$Label)

    $phase = if ($Label -eq 'initial product launch') { 'initial' } else { 'post_restart' }
    Set-AcceptanceStage -Stage "$phase.broker_activation"
    Add-AcceptanceTimelineEvent -Stage "$phase.broker_activation" -Outcome 'starting'
    $profileRoot = [BHGWindowsProductAcceptance]::AppContainerFolder($result.appcontainer_sid)
    $profileTemp = Join-Path $profileRoot 'Temp'
    New-Item -ItemType Directory -Path $profileTemp -Force | Out-Null
    if ([string]::IsNullOrWhiteSpace($script:ownerJourneyRunID)) {
        throw 'The synthetic owner journey run ID was not initialized before launching the packaged UI.'
    }
    $reportPath = Join-Path $profileTemp ("bhg-owner-journey-{0}-{1}.json" -f $(if ($phase -eq 'initial') { 'initial' } else { 'recovery' }), $script:ownerJourneyRunID)
    $script:ownerJourneyReplayPath = Join-Path $profileTemp ("bhg-owner-journey-replay-{0}.json" -f $script:ownerJourneyRunID)
    if (Test-Path -LiteralPath $reportPath) { throw "$Label report path unexpectedly exists." }

    $quotedReportPath = '"' + $reportPath.Replace('"', '\"') + '"'
    $processID = [BHGWindowsProductAcceptance]::Launch($installedPackage.PackageFamilyName + '!BHG', "--acceptance-report $quotedReportPath")
    $activatedProcessIDs.Add($processID)
    $result.broker_processes = @($result.broker_processes) + @([ordered]@{ phase = $phase; process_id = $processID; activation = 'accepted'; exit_status = ''; exit_wait_method = ''; exit_wait_ms = $null })
    Add-AcceptanceTimelineEvent -Stage "$phase.broker_activation" -Outcome 'accepted' -Detail ("process_id={0}" -f $processID)
    Set-AcceptanceStage -Stage "$phase.ui_report"
    $deadline = [DateTime]::UtcNow.AddSeconds(75)
    while (-not (Test-Path -LiteralPath $reportPath -PathType Leaf) -and [DateTime]::UtcNow -lt $deadline) {
        $process = Get-Process -Id $processID -ErrorAction SilentlyContinue
        if ($null -eq $process) {
            $processStatus = [BHGWindowsProductAcceptance]::ActivatedProcessStatus($processID)
            Capture-PackagedBrokerDiagnostics -ProcessID $processID
            Update-ServicePipeRejections
            $result.broker_processes[-1].exit_status = $processStatus
            Add-AcceptanceTimelineEvent -Stage "$phase.broker_exit" -Outcome 'before_ui_report' -Detail $processStatus
            $detail = if ($result.activation_diagnostic) { " Diagnostic: $($result.activation_diagnostic)" } else { '' }
            throw "$Label packaged BHG process $processID exited before writing its UI report ($processStatus).$detail"
        }
        Start-Sleep -Milliseconds 150
    }
    if (-not (Test-Path -LiteralPath $reportPath -PathType Leaf)) {
        $processStatus = [BHGWindowsProductAcceptance]::ActivatedProcessStatus($processID)
        Capture-PackagedBrokerDiagnostics -ProcessID $processID
        Update-ServicePipeRejections
        $result.broker_processes[-1].exit_status = $processStatus
        Add-AcceptanceTimelineEvent -Stage "$phase.ui_report" -Outcome 'timeout' -Detail ("process={0}" -f $processStatus)
        throw "$Label packaged BHG UI did not write its report within 75 seconds; process status: $processStatus."
    }

    Add-AcceptanceTimelineEvent -Stage "$phase.ui_report" -Outcome 'received'
    $rawReport = Get-Content -LiteralPath $reportPath -Raw -Encoding utf8
    try {
        $report = $rawReport | ConvertFrom-Json
        if ($null -eq $report -or $report -isnot [System.Management.Automation.PSCustomObject]) {
            throw 'The packaged UI report must be a JSON object.'
        }
    }
    catch {
        $script:acceptanceStage = "$phase.ui_report_decode"
        $result.ui_report_decode_error = $_.Exception.Message
        $result.ui_report_raw = $rawReport.Substring(0, [Math]::Min($rawReport.Length, 4096))
        Add-AcceptanceTimelineEvent -Stage $script:acceptanceStage -Outcome 'failed' -Detail $result.ui_report_decode_error
        throw "The packaged UI report was not valid JSON: $($result.ui_report_decode_error)"
    }
    $uiEvidence = [ordered]@{
        phase = $phase
        time_utc = [DateTime]::UtcNow.ToString('o')
        error = $report.error
        failure_error = $report.failureError
        failure_message = $report.failureMessage
        api_requests = $report.apiRequests
        origin = $report.origin
        path = $report.path
        view = $report.view
        ui_root = $report.uiRoot
        logo_loaded = $report.logoLoaded
        logo_src = $report.logoSrc
        theme = $report.theme
        security_status = $report.securityStatus
        owner_verification_status = $report.ownerVerificationStatus
        owner_verification_available = $report.ownerVerificationAvailable
        owner_credential_enrolled = $report.ownerCredentialEnrolled
        owner_synthetic_action_completed = $report.ownerSyntheticActionCompleted
        owner_journey_failure_diagnostics = $report.ownerJourneyFailureDiagnostics
        owner_synthetic_passport_item = $report.ownerSyntheticPassportItem
        owner_enrollment_options_status = $report.ownerEnrollmentOptionsStatus
        owner_enrollment_user_verification = $report.ownerEnrollmentUserVerification
        owner_panel_rendered = $report.ownerPanelRendered
        owner_panel_title = $report.ownerPanelTitle
        owner_panel_text = $report.ownerPanelText
        owner_panel_enrollment_ready = $report.ownerPanelEnrollmentReady
        owner_panel_status_matches_service = $report.ownerPanelStatusMatchesService
        owner_synthetic_action = $report.ownerSyntheticAction
        owner_journey = $report.ownerJourney
        owner_replay = $report.ownerReplay
        owner_acceptance_authenticator = $report.ownerAcceptanceAuthenticator
        physical_owner_presence = $report.physicalOwnerPresence
        cookie_bridge = $report.cookieBridge
        runtime_mode = $report.runtimeMode
        execution_ledger = $report.executionLedger
        provider_dispatch = $report.providerDispatch
        sensitive_available = $report.sensitiveAvailable
        health_status = $report.healthStatus
        workbench_status = $report.workbenchStatus
        bridge_failure = $report.bridgeFailure
        bridge_request = $report.bridgeRequest
        bridge_request_diagnostics = $report.bridgeRequestDiagnostics
        pipe_connect_count = $report.pipeConnectCount
        webauthn_available = $report.webAuthnAvailable
        build_revision = $report.buildRevision
        failure_stage = $report.failureStage
    }
    if ($phase -eq 'initial') { $result.first_launch = $uiEvidence }
    else { $result.after_service_restart = $uiEvidence }
    if ($report.failureError) { $result.ui_report_error = [string]$report.failureError }
    if ($phase -eq 'initial') {
        $journey = $report.ownerJourney
        if ($null -eq $journey -or $journey.status -ne 'passed' -or
            $journey.physical_owner_presence -ne $false -or
            $journey.rendered_initial_enrollment_available -ne $true -or
            $journey.rendered_exact_passport_source_preview -ne $true -or
            $journey.rendered_passport_item_and_citation_visible -ne $true -or
            $journey.passport_completion_request_captured_from_ui_bridge -ne $true -or
            $journey.replay_fixture_retained -ne $true -or
            $report.ownerAcceptanceAuthenticator -ne 'synthetic WebView2 CDP virtual authenticator' -or
            $report.physicalOwnerPresence -ne $false) {
            $failureDetail = [ordered]@{
                stage = $report.failureStage
                error = $report.error
                failure = $report.failureError
                message = $report.failureMessage
                bridge = $report.bridgeFailure
                journey = $journey
            } | ConvertTo-Json -Depth 8 -Compress
            throw "The initial packaged UI did not complete the bounded synthetic source-linked Passport journey: $($failureDetail.Substring(0, [Math]::Min(4096, $failureDetail.Length)))"
        }
        $result.synthetic_owner_journey_completed = $true
        $result.synthetic_passport_journey_completed = $true
        Add-AcceptanceTimelineEvent -Stage 'initial.synthetic_passport_journey' -Outcome 'passed_synthetic_only' -Detail 'Rendered UI owner enrollment, exact built-in source/citation review, CDP virtual-authenticator confirmation, and visible Passport item passed; no physical owner presence was simulated.'
    }
    else {
        $replay = $report.ownerReplay
        if ($null -eq $replay -or $replay.status -ne 'passed' -or
            $replay.http_status -ne 409 -or $replay.replay_rejected -ne $true -or
            $replay.status_after_replay -ne 200 -or
            $replay.passport_item_id_after_restart -ne 'passport.synthetic.payment-term.v1' -or
            $replay.passport_source_ref_after_restart -ne 'bhg://fixtures/synthetic-agreement/payment-terms-v1' -or
            $replay.passport_quote_after_restart -ne 'Payment is due within 30 calendar days after the invoice date.' -or
            $replay.passport_citation_start_byte_after_restart -lt 0 -or
            $replay.passport_citation_end_byte_after_restart -le $replay.passport_citation_start_byte_after_restart -or
            $replay.passport_replay_http_status -ne 409 -or
            $replay.passport_replay_rejected -ne $true -or
            $replay.passport_status_after_replay -ne 200) {
            $replayDiagnostic = [ordered]@{
                ui_error = $uiEvidence.error
                ui_failure_stage = $uiEvidence.failure_stage
                ui_failure_error = $uiEvidence.failure_error
                ui_failure_message = $uiEvidence.failure_message
                owner_credential_enrolled = $uiEvidence.owner_credential_enrolled
                synthetic_passport_item = $uiEvidence.owner_synthetic_passport_item
                replay = $replay
            }
            Add-AcceptanceTimelineEvent -Stage 'post_restart.synthetic_passport_replay' -Outcome 'failed' -Detail ($replayDiagnostic | ConvertTo-Json -Depth 8 -Compress)
            throw "The post-restart packaged UI did not prove source-linked Passport recovery and duplicate rejection: $($replayDiagnostic | ConvertTo-Json -Depth 8 -Compress)"
        }
        $result.synthetic_owner_journey_recovered = $true
        $result.synthetic_owner_action_replay_rejected = $true
        $result.synthetic_passport_journey_recovered = $true
        $result.synthetic_passport_duplicate_rejected = $true
        Add-AcceptanceTimelineEvent -Stage 'post_restart.synthetic_passport_replay' -Outcome 'rejected_and_preserved' -Detail 'The exact Passport completion request captured from the rendered UI was replayed after service restart; the service returned 409 and retained the exact source-linked item and citation.'
    }
    $apiRequests = [System.Collections.Generic.List[object]]::new()
    foreach ($request in @($report.apiRequests)) {
        if ($null -eq $request) { continue }
        $apiRequests.Add([ordered]@{
            phase = $phase
            observed_utc = $uiEvidence.time_utc
            method = $request.method
            path = $request.path
            status = $request.status
            duration_ms = $request.durationMs
            error = $request.error
        })
    }
    if ($apiRequests.Count -eq 0 -and
        ($null -ne $report.securityStatus -or $null -ne $report.workbenchStatus -or $null -ne $report.healthStatus)) {
        foreach ($request in @(
            [ordered]@{ method = 'GET'; path = '/api/v1/security-boundary'; status = $report.securityStatus },
            [ordered]@{ method = 'GET'; path = '/api/v1/workbench'; status = $report.workbenchStatus },
            [ordered]@{ method = 'GET'; path = '/healthz'; status = $report.healthStatus }
        )) {
            $apiRequests.Add([ordered]@{
                phase = $phase
                observed_utc = $uiEvidence.time_utc
                method = $request.method
                path = $request.path
                status = $request.status
                duration_ms = $null
                error = ''
            })
        }
    }
    $result.api_requests = @($result.api_requests) + $apiRequests.ToArray()
    $phaseAuthenticated = (-not $report.error -and $report.securityStatus -eq 200 -and $report.healthStatus -eq 200 -and
        $report.bridgeFailure -eq 'none' -and $report.pipeConnectCount -ge 1)
    $phaseObservation = [ordered]@{
        phase = $phase
        observed_by = 'acceptance_only_debug_apphost_harness'
        broker_to_service_authenticated = [bool]$phaseAuthenticated
        security_status = $report.securityStatus
        health_status = $report.healthStatus
        bridge_failure = $report.bridgeFailure
        pipe_connect_count = $report.pipeConnectCount
    }
    $phaseObservations = @($result.broker_service_interaction_observations) + @($phaseObservation)
    $result.broker_service_interaction_observations = $phaseObservations
    $result.broker_service_interaction_observation = 'acceptance_only_smoke_phase_observations_incomplete'
    $initialBrokerObservation = @($phaseObservations | Where-Object { $_.phase -eq 'initial' } | Select-Object -Last 1)
    $restartBrokerObservation = @($phaseObservations | Where-Object { $_.phase -eq 'post_restart' } | Select-Object -Last 1)
    if ($initialBrokerObservation.Count -gt 0 -and $restartBrokerObservation.Count -gt 0) {
        $result.broker_to_service_authenticated = [bool]($initialBrokerObservation[0].broker_to_service_authenticated -and $restartBrokerObservation[0].broker_to_service_authenticated)
        $result.broker_service_interaction_observation = if ($result.broker_to_service_authenticated) { 'harness_observed_acceptance_only_smoke_both_phases' } else { 'acceptance_only_smoke_broker_exchange_failed_in_at_least_one_phase' }
    }
    foreach ($apiRequest in $apiRequests) {
        $expectedStatus = switch ($apiRequest.path) {
            '/api/v1/security-boundary' { 200 }
            '/api/v1/owner-verification/status' { 200 }
            '/api/v1/owner-verification/enrollment/options' { 200 }
            '/api/v1/owner-verification/synthetic-passport/options' { 200 }
            '/api/v1/owner-verification/synthetic-passport/complete' { 200 }
            '/api/v1/workbench' { 409 }
            '/healthz' { 200 }
            default { -1 }
        }
        $apiOutcome = if ($null -ne $apiRequest.status -and [int]$apiRequest.status -eq $expectedStatus) { 'expected' } else { 'unexpected' }
        Add-AcceptanceTimelineEvent -Stage "$phase.api_request" -Outcome $apiOutcome -Detail ("{0} {1} -> {2}; expected={3}; duration_ms={4}; error={5}" -f $apiRequest.method, $apiRequest.path, $apiRequest.status, $expectedStatus, $apiRequest.duration_ms, $apiRequest.error)
    }
    Add-AcceptanceTimelineEvent -Stage "$phase.first_api_request" -Outcome $(if ($report.error -or $report.bridgeFailure -ne 'none') { 'failed' } else { 'reported' }) -Detail ("security={0}; health={1}; workbench={2}; ledger={3}; sensitive={4}; bridge={5}; pipe_connects={6}" -f $report.securityStatus, $report.healthStatus, $report.workbenchStatus, $report.executionLedger, $report.sensitiveAvailable, $report.bridgeFailure, $report.pipeConnectCount)
    $uiReports.Add($uiEvidence)
    Remove-Item -LiteralPath $reportPath -Force

    Set-AcceptanceStage -Stage "$phase.broker_exit"
    $exitWait = [System.Diagnostics.Stopwatch]::StartNew()
    $processStatus = [BHGWindowsProductAcceptance]::WaitForActivatedProcessExit($processID, 10000)
    $exitWait.Stop()
    $exitWaitMilliseconds = [int]$exitWait.ElapsedMilliseconds
    $result.broker_processes[-1].exit_status = $processStatus
    $result.broker_processes[-1].exit_wait_method = 'retained_process_handle'
    $result.broker_processes[-1].exit_wait_ms = $exitWaitMilliseconds
    $exitWaitOutcome = if ($processStatus -eq 'exited with code 0') { 'completed' } elseif ($processStatus -eq 'still running') { 'timeout' } else { 'failed' }
    Add-AcceptanceTimelineEvent -Stage "$phase.broker_exit" -Outcome $exitWaitOutcome -Detail ("status={0}; wait_method=retained_process_handle; waited_ms={1}; timeout_ms=10000" -f $processStatus, $exitWaitMilliseconds)
    if ($processStatus -ne 'exited with code 0') {
        Capture-PackagedBrokerDiagnostics -ProcessID $processID
        Update-ServicePipeRejections
        throw "$Label broker did not exit cleanly after its acceptance-only WebView2 host completed; status=$processStatus; waited_ms=$exitWaitMilliseconds; wait_method=retained_process_handle."
    }
    $result.broker_processes[-1].exit_status = $processStatus
    Capture-PackagedBrokerDiagnostics -ProcessID $processID
    Update-ServicePipeRejections
    Set-AcceptanceStage -Stage "$phase.ui_acceptance"
    try {
        Assert-PackagedSmoke -Report $report -Label $Label -Phase $phase
    }
    catch {
        Add-AcceptanceTimelineEvent -Stage "$phase.ui_acceptance" -Outcome 'failed' -Detail $_.Exception.Message
        throw
    }
    return $report
}

function Invoke-PackagedPassportAcceptance {
    param([Parameter(Mandatory = $true)][ValidateSet('initial', 'recovery')][string]$Phase)

    $label = if ($Phase -eq 'initial') { 'initial synthetic Passport save' } else { 'post-restart synthetic Passport readback' }
    Set-AcceptanceStage -Stage "$Phase.passport_ui_launch"
    if ($Phase -eq 'initial') {
        Write-Host 'The exact normal private-product MSIX is installed. The harness will open the ordinary BHG app without acceptance-only arguments.'
        Write-Host 'In the visible owner panel, complete the real Windows Hello/FIDO steps and choose "Continue to synthetic Passport save".'
        Write-Host 'Review and save only the fixed synthetic item: "BHG synthetic Passport restart acceptance".'
        Write-Host 'Before continuing, verify its body and citation on screen: source synth-passport-source-001 / synth-passport-agreement-001; message synth-passport-message-001; UTF-8 bytes 26-54; source SHA-256 17dca9c31c7ad3798e8d1792088007214e64867dbdf0f924e189b08d2e752315; message SHA-256 b9e8b80d22edd88eb00c296c757b6281845c5d16cae956fb9209c8a0174e6da3; quote SHA-256 18b89ce9eb147be668e3f0316271ec1a138b8ac26e8cea2c44ca048ec4f40262.'
    }
    else {
        Write-Host 'The protected service completed its explicit stop and restart. Reopen the ordinary BHG app, choose "Continue to synthetic Passport save", and complete fresh owner verification.'
        Write-Host 'Review the service readback on screen. Confirm the exact same item ID, title, body, source, message, byte range, and all three SHA-256 values.'
    }

    Set-AcceptanceStage -Stage "$Phase.passport_ui_launch"
    $processID = [BHGWindowsProductAcceptance]::Launch($installedPackage.PackageFamilyName + '!BHG', '')
    $activatedProcessIDs.Add($processID)
    $result.broker_processes = @($result.broker_processes) + @([ordered]@{
        phase = "passport_$Phase"; process_id = $processID; activation = 'accepted';
        exit_status = ''; exit_wait_method = ''; exit_wait_ms = $null
    })
    Add-AcceptanceTimelineEvent -Stage "$Phase.passport_ui_launch" -Outcome 'ordinary_release_ui_opened' -Detail ("process_id={0}; arguments=none; virtual_authenticator=not_configured" -f $processID)

    Set-AcceptanceStage -Stage "$Phase.passport_operator_item_id"
    $itemID = Read-Host 'After reviewing the exact service readback on screen, enter the displayed synthetic Passport item ID exactly'
    if ([string]::IsNullOrWhiteSpace($itemID) -or $itemID.Length -gt 256 -or $itemID -match '[\x00-\x1F\x7F]') {
        throw "$label did not provide a valid visible Passport item ID. No operator assertion is recorded."
    }
    $itemID = $itemID.Trim()
    Set-AcceptanceStage -Stage "$Phase.passport_operator_citation_attestation"
    $attestation = Read-Host 'Type exactly: I VERIFIED THE EXACT SYNTHETIC ITEM AND CITATION'
    if ($attestation -cne 'I VERIFIED THE EXACT SYNTHETIC ITEM AND CITATION') {
        throw "$label exact-item and citation review was not confirmed by the operator."
    }
    Set-AcceptanceStage -Stage "$Phase.passport_operator_ui_close"
    $closePrompt = Read-Host 'Close the visible BHG app window after reviewing the item, then type CLOSED'
    if ($closePrompt -cne 'CLOSED') {
        throw "$label visible app was not confirmed closed after review."
    }
    $exitWait = [System.Diagnostics.Stopwatch]::StartNew()
    $processStatus = [BHGWindowsProductAcceptance]::WaitForActivatedProcessExit($processID, 30000)
    $exitWait.Stop()
    $result.broker_processes[-1].exit_status = $processStatus
    $result.broker_processes[-1].exit_wait_method = 'operator_closed_ordinary_release_ui'
    $result.broker_processes[-1].exit_wait_ms = [int]$exitWait.ElapsedMilliseconds
    if ($processStatus -ne 'exited with code 0') {
        Capture-PackagedBrokerDiagnostics -ProcessID $processID
        throw "$label ordinary release UI did not close cleanly after operator review: $processStatus"
    }
    Capture-PackagedBrokerDiagnostics -ProcessID $processID
    Update-ServicePipeRejections
    Set-AcceptanceStage -Stage "$Phase.passport_readback"
    if ($Phase -eq 'recovery') {
        $initial = $result.passport_restart_acceptance.initial_readback
        if ($null -eq $initial -or $itemID -cne [string]$initial.item_id) {
            throw 'The operator-reported Passport item ID differs from the item saved before the explicit service restart.'
        }
    }
    $readback = [ordered]@{
        phase = $Phase
        status = 'operator_attested'
        item_id = $itemID
        title = 'BHG synthetic Passport restart acceptance'
        body = 'Owner-reviewed synthetic wording retained across the packaged service restart.'
        source_id = 'synth-passport-source-001'
        source_kind = 'synthetic'
        source_ref = 'synth-passport-agreement-001'
        message_ref = 'synth-passport-message-001'
        start_byte = 26
        end_byte = 54
        source_sha256 = '17dca9c31c7ad3798e8d1792088007214e64867dbdf0f924e189b08d2e752315'
        message_sha256 = 'b9e8b80d22edd88eb00c296c757b6281845c5d16cae956fb9209c8a0174e6da3'
        quote_sha256 = '18b89ce9eb147be668e3f0316271ec1a138b8ac26e8cea2c44ca048ec4f40262'
        exact_item_and_citation_asserted_by_operator = $true
        fresh_owner_verification_asserted = ($Phase -eq 'recovery')
        verified_by_harness = $false
    }
    Add-AcceptanceTimelineEvent -Stage "$Phase.passport_readback" -Outcome 'operator_attested_synthetic_unqualified' -Detail ("item_id={0}; source={1}; message={2}; bytes={3}-{4}; automated_readback=false" -f $itemID, $readback.source_ref, $readback.message_ref, $readback.start_byte, $readback.end_byte)
    return $readback
}

try {
    Set-AcceptanceStage -Stage 'prepare_evidence_directory'
    New-Item -ItemType Directory -Path $evidenceRoot -ErrorAction Stop | Out-Null
    Set-AcceptanceStage -Stage 'harness_preflight'
    if (-not (Test-Path -LiteralPath $env:RUNNER_TEMP -PathType Container)) {
        throw 'The product acceptance harness must run on a disposable Windows runner with RUNNER_TEMP set.'
    }
    $runRoot = Join-Path ([System.IO.Path]::GetFullPath($env:RUNNER_TEMP)) ('bhg-product-acceptance-' + $runRootID)
    $packageOutput = Join-Path $runRoot 'package'
    $certificatePath = Join-Path $runRoot 'publisher.cer'
    Add-AcceptanceTimelineEvent -Stage 'harness_preflight' -Outcome 'passed'
    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    $principal = [Security.Principal.WindowsPrincipal]::new($identity)
    if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
        throw 'The disposable product acceptance runner must be elevated to register the restricted service.'
    }
    if (Get-AppxPackage -Name $packageName) {
        throw 'A BHG package already exists on the disposable runner; refusing to replace it.'
    }
    if (Get-Service -Name $serviceName -ErrorAction SilentlyContinue) {
        throw 'A BHG protected service already exists on the disposable runner; refusing to change it.'
    }

    $localServiceProfile = Get-CimInstance -ClassName Win32_UserProfile -Filter "SID='S-1-5-19'" | Select-Object -First 1
    if ($null -eq $localServiceProfile -or [string]::IsNullOrWhiteSpace($localServiceProfile.LocalPath)) {
        throw 'The disposable runner has no LocalService profile for the restricted service.'
    }
    $serviceDataRoot = Join-Path $localServiceProfile.LocalPath 'AppData\Roaming\BrainHousingGroup\BHGProtectedService'
    $serviceRuntimeMarkerRoot = Join-Path ([System.IO.Path]::GetDirectoryName($serviceDataRoot)) 'BHGProtectedServiceRuntime'
    if (Test-Path -LiteralPath $serviceDataRoot) {
        throw 'The expected synthetic service state root already exists; refusing to reuse or delete it.'
    }
    if (Test-Path -LiteralPath $serviceRuntimeMarkerRoot) {
        throw 'The expected synthetic service runtime marker root already exists; refusing to reuse or delete it.'
    }

    Set-AcceptanceStage -Stage 'claim_product_acceptance_run_root'
    $runRootClaim = New-BhgProductAcceptanceRunRoot -RunnerTemp $env:RUNNER_TEMP -RunID $runRootID
    if (-not [string]::Equals([System.IO.Path]::GetFullPath($runRoot), $runRootClaim.Path, [System.StringComparison]::OrdinalIgnoreCase)) {
        throw 'The claimed packaged-product acceptance scratch root does not match this run.'
    }
    Set-AcceptanceStage -Stage 'build_test_signed_package'
    Add-AcceptanceTimelineEvent -Stage 'build_test_signed_package' -Outcome 'started'
    if ($PassportRestartAcceptance) {
        New-Item -ItemType Directory -Path $packageOutput | Out-Null
        Set-AcceptanceStage -Stage 'verify_hash_pinned_private_product_package'
        $privateProductIdentity = Assert-BhgPrivateProductPackage -PackagePath $PrivateProductPackagePath -ExpectedSourceCommit $expectedPrivateProductCommit
        if ($privateProductIdentity.package_sha256 -ne $ExpectedPrivateProductPackageSha256.ToLowerInvariant()) {
            throw 'The private-product MSIX bytes do not match the explicit F14 expected package SHA-256.'
        }
        $privateProductSourceDelta = Get-BhgPrivateProductSourceDelta -RepositoryPath $repoRoot -ProductCommit $privateProductIdentity.repository_commit -HarnessCommit $expectedCommit -AllowedPaths $reviewedHarnessOnlyPaths
        if ($privateProductSourceDelta.status -ne 'verified') {
            throw "The normal private-product MSIX cannot be reused with this harness source delta: $($privateProductSourceDelta.reason)"
        }
        $result.private_product_source_delta_status = $privateProductSourceDelta.status
        $result.private_product_source_delta_paths = @($privateProductSourceDelta.paths)
        $publisher = $privateProductIdentity.package_publisher
        $packageVersion = $privateProductIdentity.package_version
        $packageName = $privateProductIdentity.package_name
        $sourceMsixPath = $privateProductIdentity.package_path
        $msixPath = Join-Path $packageOutput "BHG-$packageVersion-owner-acceptance.msix"
        Set-AcceptanceStage -Stage 'stage_hash_pinned_private_product_package'
        Copy-Item -LiteralPath $sourceMsixPath -Destination $msixPath
        if ((Get-FileHash -LiteralPath $msixPath -Algorithm SHA256).Hash.ToLowerInvariant() -ne $privateProductIdentity.package_sha256) {
            throw 'The copied private-product MSIX differs from the hash-pinned F14 source artifact.'
        }
        $result.package_source_file = $privateProductIdentity.package_file
        $result.package_source_sha256 = $privateProductIdentity.package_sha256
        $result.package_build_kind = $privateProductIdentity.build_kind
        $result.package_go_build_tags = @($privateProductIdentity.go_build_tags)
        $result.package_manifest_sha256 = $privateProductIdentity.manifest_sha256
        $result.package_broker_sha256 = $privateProductIdentity.broker_sha256
        $result.package_openssl_runtime = $privateProductIdentity.openssl_runtime
        $result.package_openssl_sha256 = $privateProductIdentity.openssl_runtime_sha256
        $result.package_version = $packageVersion
        $result.package_publisher = $publisher
        $result.package_name = $packageName
        $result.expected_passport_source_commit = $privateProductIdentity.repository_commit
        $result.expected_passport_sqlcipher_release = $privateProductIdentity.sqlcipher_release
        $result.expected_passport_sqlcipher_source_commit = $privateProductIdentity.sqlcipher_source_commit
        $result.expected_passport_sqlcipher_static_library_sha256 = $privateProductIdentity.sqlcipher_static_library_sha256
        Add-AcceptanceTimelineEvent -Stage 'verify_hash_pinned_private_product_package' -Outcome 'passed' -Detail ("source_commit={0}; package_sha256={1}; build_kind={2}; go_build_tags={3}; broker_sha256={4}; openssl_sha256={5}" -f $privateProductIdentity.repository_commit, $privateProductIdentity.package_sha256, $privateProductIdentity.build_kind, ($privateProductIdentity.go_build_tags -join ','), $privateProductIdentity.broker_sha256, $privateProductIdentity.openssl_runtime_sha256)
    }
    else {
        # The unattended synthetic smoke uses an acceptance-only package with
        # a debug reporter and virtual authenticator. F14 never uses this path.
        & (Join-Path $PSScriptRoot 'build-windows-msix.ps1') -Publisher $publisher -PackageVersion $packageVersion -ProductAcceptance -SyftPath '' -SyftArchivePath '' -OutputDirectory $packageOutput
        $msixPath = Join-Path $packageOutput "BHG-$packageVersion-unsigned.msix"
        if (-not (Test-Path -LiteralPath $msixPath -PathType Leaf)) { throw 'The acceptance-only package build did not produce its MSIX.' }
        $buildManifestPath = $msixPath + '.bhg-build-manifest.json'
        $buildManifest = Get-Content -LiteralPath $buildManifestPath -Raw -Encoding utf8 | ConvertFrom-Json
        $result.package_source_file = Split-Path -Leaf $msixPath
        $result.package_source_sha256 = (Get-FileHash -LiteralPath $msixPath -Algorithm SHA256).Hash.ToLowerInvariant()
        $result.package_build_kind = [string]$buildManifest.build_kind
        $result.package_go_build_tags = @($buildManifest.go_build_tags)
        $result.package_manifest_sha256 = (Get-FileHash -LiteralPath $buildManifestPath -Algorithm SHA256).Hash.ToLowerInvariant()
        $result.package_broker_sha256 = [string]$buildManifest.broker_sha256
        $result.package_openssl_runtime = [string]$buildManifest.openssl_runtime
        $result.package_openssl_sha256 = [string]$buildManifest.openssl_runtime_sha256
    }

    Set-AcceptanceStage -Stage 'create_ephemeral_test_signing_certificate'
    $certificate = New-SelfSignedCertificate -Type CodeSigningCert -Subject $publisher -CertStoreLocation 'Cert:\CurrentUser\My' -KeyAlgorithm RSA -KeyLength 3072 -HashAlgorithm SHA256 -NotAfter (Get-Date).AddDays(2)
    Export-Certificate -Cert $certificate -FilePath $certificatePath | Out-Null
    $trustedCertificate = Import-Certificate -FilePath $certificatePath -CertStoreLocation 'Cert:\LocalMachine\TrustedPeople'
    $signTool = Join-Path ${env:ProgramFiles(x86)} 'Windows Kits\10\bin\10.0.26100.0\x64\signtool.exe'
    if (-not (Test-Path -LiteralPath $signTool -PathType Leaf)) { throw 'The pinned Windows SDK SignTool is unavailable on the runner.' }
    Set-AcceptanceStage -Stage 'sign_disposable_acceptance_package'
    & $signTool sign /fd SHA256 /s My /sha1 $certificate.Thumbprint /v $msixPath
    if ($LASTEXITCODE -ne 0) { throw "SignTool failed to sign the disposable acceptance package (exit $LASTEXITCODE)." }
    Set-AcceptanceStage -Stage 'verify_disposable_acceptance_package_signature'
    & $signTool verify /pa /v $msixPath
    if ($LASTEXITCODE -ne 0) { throw "SignTool did not verify the disposable acceptance package (exit $LASTEXITCODE)." }
    $result.package_sha256 = (Get-FileHash -LiteralPath $msixPath -Algorithm SHA256).Hash.ToLowerInvariant()
    $result.package_version = $packageVersion
    $result.package_publisher = $publisher
    $result.package_name = $packageName

    Set-AcceptanceStage -Stage 'install_packaged_app'
    Add-AppxPackage -Path $msixPath
    $packageInstalledByHarness = $true
    $installedPackage = Get-AppxPackage -Name $packageName | Sort-Object Version -Descending | Select-Object -First 1
    if ($null -eq $installedPackage -or $installedPackage.Publisher -ne $publisher) {
        throw 'Windows did not install the exact ephemeral test-publisher BHG package.'
    }
    $result.package_family = $installedPackage.PackageFamilyName
    Add-AcceptanceTimelineEvent -Stage 'install_packaged_app' -Outcome 'installed' -Detail ("package_sha256={0}" -f $result.package_sha256)
    $ownerSID = $identity.User.Value
    if ([string]::IsNullOrWhiteSpace($ownerSID)) { throw 'The acceptance runner has no interactive owner SID.' }

    Set-AcceptanceStage -Stage 'stage_service_payload'
    $serviceInstallRoot = Join-Path ${env:ProgramFiles} ('BHG-ProductAcceptance-' + [Guid]::NewGuid().ToString('N'))
    if (Test-Path -LiteralPath $serviceInstallRoot) { throw 'The unique acceptance service install directory already exists.' }
    New-Item -ItemType Directory -Path $serviceInstallRoot | Out-Null
    $serviceInstallRootCreated = $true
    $serviceExecutablePath = Join-Path $serviceInstallRoot 'bhg.exe'
    $packageBrokerPath = Join-Path $installedPackage.InstallLocation 'bhg.exe'
    $serviceOpenSSLPath = Join-Path $serviceInstallRoot 'libcrypto-3-x64.dll'
    $packageOpenSSLPath = Join-Path $installedPackage.InstallLocation 'libcrypto-3-x64.dll'
    if (-not (Test-Path -LiteralPath $packageBrokerPath -PathType Leaf) -or
        -not (Test-Path -LiteralPath $packageOpenSSLPath -PathType Leaf)) {
        throw 'The installed MSIX is missing its exact broker or pinned OpenSSL runtime.'
    }
    Copy-Item -LiteralPath $packageBrokerPath -Destination $serviceExecutablePath
    Copy-Item -LiteralPath $packageOpenSSLPath -Destination $serviceOpenSSLPath
    $result.service_executable_sha256 = (Get-FileHash -LiteralPath $serviceExecutablePath -Algorithm SHA256).Hash.ToLowerInvariant()
    $result.service_openssl_runtime_sha256 = (Get-FileHash -LiteralPath $serviceOpenSSLPath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($result.service_executable_sha256 -ne $result.package_broker_sha256 -or
        $result.service_openssl_runtime_sha256 -ne $result.package_openssl_sha256 -or
        (Get-FileHash -LiteralPath $packageBrokerPath -Algorithm SHA256).Hash.ToLowerInvariant() -ne $result.service_executable_sha256 -or
        (Get-FileHash -LiteralPath $packageOpenSSLPath -Algorithm SHA256).Hash.ToLowerInvariant() -ne $result.service_openssl_runtime_sha256) {
        throw 'The isolated service staging copy differs from the exact broker or OpenSSL runtime in the installed MSIX.'
    }
    Add-AcceptanceTimelineEvent -Stage 'stage_service_payload' -Outcome 'passed' -Detail ("broker_sha256={0}; openssl_runtime_sha256={1}; service_copy_was_not_resigned=true" -f $result.service_executable_sha256, $result.service_openssl_runtime_sha256)

    $serviceStartedAt = Get-Date
    Set-AcceptanceStage -Stage 'install_restricted_localservice'
    if ($PassportRestartAcceptance) {
        & (Join-Path $PSScriptRoot 'enable-bhg-protected-service.ps1') -PackageFamilyName $installedPackage.PackageFamilyName -ServiceExecutablePath $serviceExecutablePath -OwnerSID $ownerSID
    }
    else {
        & (Join-Path $PSScriptRoot 'enable-bhg-protected-service.ps1') -PackageFamilyName $installedPackage.PackageFamilyName -ServiceExecutablePath $serviceExecutablePath -OwnerSID $ownerSID -ProductAcceptanceOnly
    }
    $registeredService = Get-CimInstance -ClassName Win32_Service -Filter "Name='$serviceName'"
    if ($null -eq $registeredService -or
        -not $registeredService.PathName.StartsWith('"' + $serviceExecutablePath + '" service ', [System.StringComparison]::OrdinalIgnoreCase)) {
        throw 'The service setup returned without registering the exact isolated acceptance binary.'
    }
    $appContainerSIDMatch = [regex]::Match($registeredService.PathName, '--appcontainer-sid\s+"([^"]+)"', [System.Text.RegularExpressions.RegexOptions]::IgnoreCase)
    if (-not $appContainerSIDMatch.Success) { throw 'The registered service command line has no configured BHG AppContainer SID.' }
    $configuredAppContainerSID = [Security.Principal.SecurityIdentifier]::new($appContainerSIDMatch.Groups[1].Value).Value
    if (-not $configuredAppContainerSID.StartsWith('S-1-15-2-', [System.StringComparison]::Ordinal) -or
        $configuredAppContainerSID -in @('S-1-15-2-1', 'S-1-15-2-2')) {
        throw 'The registered service command line contains a non-package-specific AppContainer SID.'
    }
    $result.appcontainer_sid = $configuredAppContainerSID
    $result.service_sid_type = 'restricted'
    if ((Get-Service -Name $serviceName).Status -ne [System.ServiceProcess.ServiceControllerStatus]::Running) {
        throw 'The isolated BHG protected service did not reach Running.'
    }
    Add-AcceptanceTimelineEvent -Stage 'service_running' -Outcome 'running' -Detail ("service_account={0}; service_sid_type={1}" -f $registeredService.StartName, $result.service_sid_type)
    Set-AcceptanceStage -Stage 'verify_service_state_roots'
    $serviceDataRootCreated = Test-Path -LiteralPath $serviceDataRoot -PathType Container
    if (-not $serviceDataRootCreated) { throw 'The service setup did not create its synthetic-only service state root.' }
    $result.service_state_root_initialized = $true
    $ownerAuthDatabasePath = Join-Path $serviceDataRoot 'owner-auth.db'
    $executionDatabasePath = Join-Path $serviceDataRoot 'execution.db'
    $serviceRuntimeMarkerRootCreated = Test-Path -LiteralPath $serviceRuntimeMarkerRoot -PathType Container
    if (-not $serviceRuntimeMarkerRootCreated) { throw 'The service setup did not create its synthetic-only runtime marker root.' }
    $result.service_runtime_marker_root_initialized = $true
    Add-AcceptanceTimelineEvent -Stage 'service_runtime_marker_root' -Outcome 'initialized' -Detail 'separate ACL-protected sibling root'
    if (-not (Test-SameUserCannotEnumerateProtectedDirectory -Path $serviceRuntimeMarkerRoot)) {
        throw 'A same-user process could enumerate the protected service runtime marker root.'
    }
    $result.same_user_runtime_marker_root_denied = $true
    Add-AcceptanceTimelineEvent -Stage 'deny_same_user_runtime_marker_root' -Outcome 'denied' -Detail 'directory enumeration returned ERROR_ACCESS_DENIED'

    Set-AcceptanceStage -Stage 'deny_unpacked_same_user_peer'
    $pipeResult = [BHGWindowsProductAcceptance]::TryOpenProductServicePipeAsCurrentUser()
    if ($pipeResult -notin @(109, 232)) {
        throw "An unpackaged same-user process reached the protected service HTTP handler or was not rejected (pipe result $pipeResult)."
    }
    $result.unpackaged_same_user_peer_denied = $true
    Add-AcceptanceTimelineEvent -Stage 'deny_unpacked_same_user_peer' -Outcome 'denied' -Detail ("pipe_error={0}" -f $pipeResult)

    $previousAcceptanceFlag = $env:BHG_RUN_PRODUCT_SERVICE_ACCEPTANCE
    $previousPackageFamily = $env:BHG_PRODUCT_ACCEPTANCE_PFN
    $previousAppContainerSID = $env:BHG_PRODUCT_ACCEPTANCE_APP_CONTAINER_SID
    $env:BHG_RUN_PRODUCT_SERVICE_ACCEPTANCE = '1'
    $env:BHG_PRODUCT_ACCEPTANCE_PFN = $installedPackage.PackageFamilyName
    $env:BHG_PRODUCT_ACCEPTANCE_APP_CONTAINER_SID = $configuredAppContainerSID
    Push-Location $repoRoot
    try {
        if ($PassportRestartAcceptance) {
            Set-AcceptanceStage -Stage 'same_package_peer_test_not_run_release_host'
            Add-AcceptanceTimelineEvent -Stage 'same_package_peer_test_not_run_release_host' -Outcome 'not_run' -Detail 'The direct pipe probe is acceptance-only Debug AppHost instrumentation. The normal private-product Release AppHost receives no probe arguments; the separate acceptance-only smoke owns this check.'
        }
        else {
            Set-AcceptanceStage -Stage 'deny_same_package_appcontainer_peer'
            $peerTestOutput = & go test -v -tags=bhgproductacceptance -count=1 -timeout 60s -run '^TestInstalledProductServiceRejectsSamePackageUIPeer$' ./cmd/bhg 2>&1
            $peerTestExitCode = $LASTEXITCODE
            $peerTestText = ($peerTestOutput | ForEach-Object { [string]$_ }) -join "`n"
            if ($peerTestText.Length -gt 8192) { $peerTestText = $peerTestText.Substring(0, 8192) }
            $result.same_package_peer_test.status = 'failed'
            $result.same_package_peer_test.exit_code = $peerTestExitCode
            $result.same_package_peer_test.output = $peerTestText
            Add-AcceptanceTimelineEvent -Stage 'deny_same_package_appcontainer_peer' -Outcome 'started' -Detail $peerTestText
            $peerOutcome = Get-BhgSamePackagePeerTestResult -ExitCode $peerTestExitCode -OutputText $peerTestText
            $result.same_package_peer_test.status = $peerOutcome.status
            $result.same_package_peer_test.denial_result = $peerOutcome.denial_result
            $result.same_package_peer_test.reason = ''
            Add-AcceptanceTimelineEvent -Stage 'deny_same_package_appcontainer_peer' -Outcome 'denied' -Detail $peerTestText
            $result.appcontainer_pipe_peer_denied = $true
        }
    }
    finally {
        Pop-Location
        if ($null -eq $previousAcceptanceFlag) { Remove-Item Env:BHG_RUN_PRODUCT_SERVICE_ACCEPTANCE -ErrorAction SilentlyContinue }
        else { $env:BHG_RUN_PRODUCT_SERVICE_ACCEPTANCE = $previousAcceptanceFlag }
        if ($null -eq $previousPackageFamily) { Remove-Item Env:BHG_PRODUCT_ACCEPTANCE_PFN -ErrorAction SilentlyContinue }
        else { $env:BHG_PRODUCT_ACCEPTANCE_PFN = $previousPackageFamily }
        if ($null -eq $previousAppContainerSID) { Remove-Item Env:BHG_PRODUCT_ACCEPTANCE_APP_CONTAINER_SID -ErrorAction SilentlyContinue }
        else { $env:BHG_PRODUCT_ACCEPTANCE_APP_CONTAINER_SID = $previousAppContainerSID }
    }

    if ($PassportRestartAcceptance) {
        $script:passportRestartRunID = [Guid]::NewGuid().ToString('N')
        $result.passport_restart_acceptance = [ordered]@{
            status = 'in_progress'
            run_id = $script:passportRestartRunID
            initial_readback = $null
            recovery_readback = $null
            initial_readback_asserted = $false
            recovery_readback_asserted = $false
            service_stopped_before_restart = $false
            service_restarted = $false
            owner_ceremony_automation = 'none; normal release UI and real owner action are manual'
            operator_assertions_verified_by_harness = $false
            physical_owner_presence_claimed = $false
        }
        $firstPassport = Invoke-PackagedPassportAcceptance -Phase 'initial'
        $result.passport_restart_acceptance.initial_readback = $firstPassport
        $result.passport_restart_acceptance.initial_readback_asserted = $true
        $result.broker_service_interaction_observation = 'operator_attested_normal_release_ui_item_readback; not independently observed by harness'
        $result.broker_service_interaction_observations = @($result.broker_service_interaction_observations) + @([ordered]@{
            phase = 'initial'; observed_by = 'operator_attestation'; broker_to_service_authenticated = $null;
            evidence = 'normal release UI item and citation were operator-attested; harness did not observe broker authentication'
        })
        $result.owner_verification = 'normal private-product UI; operator attested synthetic save; physical presence and citation visibility are not independently attested by harness'
    }
    else {
        $script:ownerJourneyRunID = [Guid]::NewGuid().ToString('N')
        $first = Invoke-PackagedSmoke -Label 'initial product launch'
    }
    foreach ($databaseProbe in @(
        [ordered]@{ path = $ownerAuthDatabasePath; name = 'owner-auth.db'; resultField = 'same_user_owner_auth_database_denied' },
        [ordered]@{ path = $executionDatabasePath; name = 'execution.db'; resultField = 'same_user_execution_database_denied' }
    )) {
        Set-AcceptanceStage -Stage ("deny_same_user_{0}" -f $databaseProbe.name.Replace('.db', '').Replace('-', '_'))
        $readResult = Test-SameUserCannotReadProtectedFile -Path $databaseProbe.path
        if ($readResult.result -ne 'denied' -or $readResult.win32_error -ne 5) {
            throw "Same-user database probe for $($databaseProbe.name) returned result=$($readResult.result), win32_error=$($readResult.win32_error), access_operation=$($readResult.access_operation), access_rights=$($readResult.access_rights), access_mask=$($readResult.access_mask), share_mode=$($readResult.share_mode), creation_disposition=$($readResult.creation_disposition); expected ERROR_ACCESS_DENIED (5)."
        }
        $result[$databaseProbe.resultField] = $true
        $detail = "file=$($databaseProbe.name); result=$($readResult.result); win32_error=$($readResult.win32_error); access_operation=$($readResult.access_operation); access_rights=$($readResult.access_rights); access_mask=$($readResult.access_mask); share_mode=$($readResult.share_mode); creation_disposition=$($readResult.creation_disposition); file_opened_by_service_api=true"
        Add-AcceptanceTimelineEvent -Stage $script:acceptanceStage -Outcome 'denied' -Detail $detail
    }

    if ($PassportRestartAcceptance) {
        Set-AcceptanceStage -Stage 'stop_restricted_localservice_after_passport_save'
        Add-AcceptanceTimelineEvent -Stage 'stop_restricted_localservice_after_passport_save' -Outcome 'requested'
        Stop-Service -Name $serviceName -Force
        $service = Get-Service -Name $serviceName
        $service.WaitForStatus([System.ServiceProcess.ServiceControllerStatus]::Stopped, [TimeSpan]::FromSeconds(30))
        if ($service.Status -ne [System.ServiceProcess.ServiceControllerStatus]::Stopped) {
            throw 'The packaged LocalService did not reach Stopped after the UI/broker exit.'
        }
        $result.passport_restart_acceptance.service_stopped_before_restart = $true
        Add-AcceptanceTimelineEvent -Stage 'stop_restricted_localservice_after_passport_save' -Outcome 'stopped' -Detail 'The initial packaged UI/broker exited before LocalService was stopped.'
        Set-AcceptanceStage -Stage 'restart_restricted_localservice'
        Start-Service -Name $serviceName
        $service = Get-Service -Name $serviceName
        $service.WaitForStatus([System.ServiceProcess.ServiceControllerStatus]::Running, [TimeSpan]::FromSeconds(30))
        if ($service.Status -ne [System.ServiceProcess.ServiceControllerStatus]::Running) {
            throw 'The packaged LocalService did not return to Running after its explicit stop.'
        }
        $result.service_restarted = $true
        $result.passport_restart_acceptance.service_restarted = $true
        Add-AcceptanceTimelineEvent -Stage 'restart_restricted_localservice' -Outcome 'running' -Detail 'The protected LocalService was explicitly stopped after Passport save, then started for fresh UI readback.'
        $recoveredPassport = Invoke-PackagedPassportAcceptance -Phase 'recovery'
        $result.passport_restart_acceptance.recovery_readback = $recoveredPassport
        $result.passport_restart_acceptance.recovery_readback_asserted = $true
        $result.broker_service_interaction_observations = @($result.broker_service_interaction_observations) + @([ordered]@{
            phase = 'post_restart'; observed_by = 'operator_attestation'; broker_to_service_authenticated = $null;
            evidence = 'fresh owner check and identical item/citation were operator-attested; harness did not observe broker authentication'
        })
    }
    else {
        Set-AcceptanceStage -Stage 'restart_restricted_localservice'
        Add-AcceptanceTimelineEvent -Stage 'restart_restricted_localservice' -Outcome 'requested'
        $serviceBeforeRestart = (Get-Service -Name $serviceName).Status.ToString()
        Restart-Service -Name $serviceName -Force
        $service = Get-Service -Name $serviceName
        $service.WaitForStatus([System.ServiceProcess.ServiceControllerStatus]::Running, [TimeSpan]::FromSeconds(30))
        $result.service_restarted = $true
        Add-AcceptanceTimelineEvent -Stage 'restart_restricted_localservice' -Outcome 'running' -Detail ("before={0}; after={1}" -f $serviceBeforeRestart, $service.Status)
        $recovered = Invoke-PackagedSmoke -Label 'post-service-restart product launch'
        Set-AcceptanceStage -Stage 'verify_phase_specific_broker_service_observations'
        if ($result.broker_to_service_authenticated -ne $true -or
            @($result.broker_service_interaction_observations | Where-Object { $_.phase -eq 'initial' }).Count -ne 1 -or
            @($result.broker_service_interaction_observations | Where-Object { $_.phase -eq 'post_restart' }).Count -ne 1) {
            throw 'The acceptance-only broker/service assertion requires observed successful requests in both initial and post-restart phases.'
        }
        $firstPassport = $first.ownerSyntheticPassportItem
        $recoveredPassport = $recovered.ownerSyntheticPassportItem
        if ($first.executionLedger -ne $recovered.executionLedger -or $first.buildRevision -ne $recovered.buildRevision -or
            $first.ownerCredentialEnrolled -ne $recovered.ownerCredentialEnrolled -or
            (($firstPassport | ConvertTo-Json -Depth 10 -Compress) -ne ($recoveredPassport | ConvertTo-Json -Depth 10 -Compress))) {
            throw 'The packaged UI, owner-verification status, or exact source-linked Passport item did not recover consistently after the service restart.'
        }
        if (-not $result.synthetic_owner_journey_completed -or -not $result.synthetic_owner_journey_recovered -or
            -not $result.synthetic_owner_action_replay_rejected -or -not $result.synthetic_passport_journey_completed -or
            -not $result.synthetic_passport_journey_recovered -or -not $result.synthetic_passport_duplicate_rejected) {
            throw 'The source-linked Passport save, exact post-restart recovery, or replay-denial acceptance summary is incomplete.'
        }
    }
    foreach ($databaseProbe in @(
        [ordered]@{ path = $ownerAuthDatabasePath; name = 'owner-auth.db'; resultField = 'post_restart_same_user_owner_auth_database_denied' },
        [ordered]@{ path = $executionDatabasePath; name = 'execution.db'; resultField = 'post_restart_same_user_execution_database_denied' }
    )) {
        Set-AcceptanceStage -Stage ("post_restart_deny_same_user_{0}" -f $databaseProbe.name.Replace('.db', '').Replace('-', '_'))
        $readResult = Test-SameUserCannotReadProtectedFile -Path $databaseProbe.path
        if ($readResult.result -ne 'denied' -or $readResult.win32_error -ne 5) {
            throw "Post-restart same-user database probe for $($databaseProbe.name) returned result=$($readResult.result), win32_error=$($readResult.win32_error), access_operation=$($readResult.access_operation), access_rights=$($readResult.access_rights), access_mask=$($readResult.access_mask), share_mode=$($readResult.share_mode), creation_disposition=$($readResult.creation_disposition); expected ERROR_ACCESS_DENIED (5)."
        }
        $result[$databaseProbe.resultField] = $true
        $detail = "file=$($databaseProbe.name); result=$($readResult.result); win32_error=$($readResult.win32_error); access_operation=$($readResult.access_operation); access_rights=$($readResult.access_rights); access_mask=$($readResult.access_mask); share_mode=$($readResult.share_mode); creation_disposition=$($readResult.creation_disposition); file_opened_by_service_api=true"
        Add-AcceptanceTimelineEvent -Stage $script:acceptanceStage -Outcome 'denied' -Detail $detail
    }

    if (-not $result.post_restart_same_user_owner_auth_database_denied -or -not $result.post_restart_same_user_execution_database_denied) {
        throw 'The post-restart same-user database denial summary is incomplete.'
    }

    if ($PassportRestartAcceptance -and
        (-not $result.passport_restart_acceptance.initial_readback_asserted -or
         -not $result.passport_restart_acceptance.recovery_readback_asserted -or
         -not $result.passport_restart_acceptance.service_stopped_before_restart -or
         -not $result.passport_restart_acceptance.service_restarted)) {
        throw 'F14 cannot pass without both operator-attested normal-UI readbacks and the explicit service stop/restart.'
    }

    $result.status = 'passed'
    Write-Output "Installed BHG package family: $($result.package_family)"
    Write-Output "Test package SHA-256: $($result.package_sha256)"
    if ($PassportRestartAcceptance) {
        Write-Output 'The operator attested that the same fixed synthetic Passport item and citation appeared in the ordinary release UI after a fresh owner check and explicit LocalService stop/start.'
        Write-Output 'The harness did not automate or independently verify the owner action, UI text, or physical presence; the evidence remains synthetic and unqualified.'
        Write-Output 'The harness did not independently observe the normal release UI broker/service exchange; the visible item and citation were operator-attested.'
    }
    else {
        Write-Output 'Packaged UI -> broker -> restricted LocalService security/health requests passed before and after service restart.'
        Write-Output 'Synthetic UI owner workflow completed and recovered after restart; virtual-authenticator evidence does not establish physical Windows Hello or owner presence.'
    }
    Write-Output 'An unpackaged same-user process received ERROR_ACCESS_DENIED at the product service pipe.'
    if ($PassportRestartAcceptance) {
        Write-Output 'The same-package AppContainer direct-pipe probe was not run against the normal Release AppHost; it remains a separate acceptance-only Debug smoke check.'
    }
    Write-Output 'Protected workbench stayed locked; provider dispatch, invoice sending, and payment recording stayed disabled.'
}
catch {
    $result.status = 'failed'
    $result.failure_stage = $script:acceptanceStage
    $result.failure = $_.Exception.Message
    Add-AcceptanceTimelineEvent -Stage $script:acceptanceStage -Outcome 'failed' -Detail $result.failure
    throw
}
finally {
    $result.cleanup_status = 'in_progress'
    try { Write-AcceptanceEvidenceReceipts }
    catch { Write-Warning "Could not write the primary acceptance receipt before cleanup: $($_.Exception.Message)" }
    try {
    Update-ServicePipeRejections
    foreach ($processID in $activatedProcessIDs) {
        $process = Get-Process -Id $processID -ErrorAction SilentlyContinue
        if ($null -ne $process -and $null -ne $installedPackage -and
            $process.ProcessName -eq 'bhg' -and
            -not [string]::IsNullOrWhiteSpace($process.Path) -and
            $process.Path.StartsWith([System.IO.Path]::GetFullPath($installedPackage.InstallLocation).TrimEnd('\') + '\', [System.StringComparison]::OrdinalIgnoreCase)) {
            Stop-Process -Id $processID -Force -ErrorAction SilentlyContinue
            Wait-Process -Id $processID -Timeout 10 -ErrorAction SilentlyContinue
        }
        $finalProcessStatus = [BHGWindowsProductAcceptance]::ActivatedProcessStatus($processID)
        foreach ($broker in $result.broker_processes) {
            if ([uint32]$broker.process_id -eq $processID) { $broker.exit_status = $finalProcessStatus }
        }
        Add-AcceptanceTimelineEvent -Stage 'broker_cleanup_exit' -Outcome $finalProcessStatus -Detail ("process_id={0}" -f $processID)
        [BHGWindowsProductAcceptance]::ReleaseActivatedProcess($processID)
        foreach ($diagnosticPath in Get-PackagedBrokerDiagnosticPaths -ProcessID $processID) {
            if (Test-Path -LiteralPath $diagnosticPath -PathType Leaf) {
                Remove-Item -LiteralPath $diagnosticPath -Force -ErrorAction SilentlyContinue
            }
        }
    }
    $serviceRootSafeToRemove = $true
    $registeredService = Get-CimInstance -ClassName Win32_Service -Filter "Name='$serviceName'"
    $serviceUsesHarnessBinary = $false
    if ($null -ne $registeredService -and -not [string]::IsNullOrWhiteSpace($serviceExecutablePath)) {
        $expectedServicePrefix = '"' + [System.IO.Path]::GetFullPath($serviceExecutablePath) + '" service '
        $serviceUsesHarnessBinary = $registeredService.PathName.StartsWith($expectedServicePrefix, [System.StringComparison]::OrdinalIgnoreCase)
    }
    if ($serviceUsesHarnessBinary) {
        try {
            $registered = Get-Service -Name $serviceName -ErrorAction Stop
            if ($registered.Status -ne [System.ServiceProcess.ServiceControllerStatus]::Stopped) {
                Stop-Service -Name $serviceName -Force -ErrorAction Stop
                $registered = Get-Service -Name $serviceName -ErrorAction Stop
                $registered.WaitForStatus([System.ServiceProcess.ServiceControllerStatus]::Stopped, [TimeSpan]::FromSeconds(30))
            }
            & sc.exe delete $serviceName | Out-Null
            if ($LASTEXITCODE -ne 0) { throw "sc.exe delete exited $LASTEXITCODE" }
            $deleteDeadline = [DateTime]::UtcNow.AddSeconds(30)
            while ((Get-Service -Name $serviceName -ErrorAction SilentlyContinue) -and [DateTime]::UtcNow -lt $deleteDeadline) {
                Start-Sleep -Milliseconds 250
            }
            if (Get-Service -Name $serviceName -ErrorAction SilentlyContinue) {
                throw 'The service registration remains after the delete request.'
            }
        }
        catch {
            $serviceRootSafeToRemove = $false
            Record-AcceptanceCleanupFailure -Message "Could not safely remove the acceptance service; preserving its executable directory. $($_.Exception.Message)"
        }
    }
    elseif ($null -ne $registeredService -and
        -not [string]::IsNullOrWhiteSpace($serviceInstallRoot) -and
        $registeredService.PathName.IndexOf([System.IO.Path]::GetFullPath($serviceInstallRoot).TrimEnd('\') + '\', [System.StringComparison]::OrdinalIgnoreCase) -ge 0) {
        $serviceRootSafeToRemove = $false
        Write-Warning 'A service registration references the acceptance directory but did not match the expected executable command; preserving that directory.'
    }
    if (-not [string]::IsNullOrWhiteSpace($script:ownerJourneyReplayPath) -and
        -not [string]::IsNullOrWhiteSpace($script:ownerJourneyRunID) -and
        -not [string]::IsNullOrWhiteSpace($result.appcontainer_sid)) {
        try {
            $resolvedReplayPath = [System.IO.Path]::GetFullPath($script:ownerJourneyReplayPath)
            $expectedProfileTemp = [System.IO.Path]::GetFullPath((Join-Path ([BHGWindowsProductAcceptance]::AppContainerFolder($result.appcontainer_sid)) 'Temp'))
            $expectedReplayName = "bhg-owner-journey-replay-$($script:ownerJourneyRunID).json"
            if ([System.StringComparer]::OrdinalIgnoreCase.Equals([System.IO.Path]::GetDirectoryName($resolvedReplayPath), $expectedProfileTemp) -and
                [System.StringComparer]::OrdinalIgnoreCase.Equals([System.IO.Path]::GetFileName($resolvedReplayPath), $expectedReplayName) -and
                (Test-Path -LiteralPath $resolvedReplayPath -PathType Leaf)) {
                Remove-Item -LiteralPath $resolvedReplayPath -Force
                Add-AcceptanceTimelineEvent -Stage 'owner_replay_fixture_cleanup' -Outcome 'removed'
            }
        }
        catch {
            $cleanupException = $_.Exception
            $cleanupHResult = [BitConverter]::ToUInt32([BitConverter]::GetBytes([int]$cleanupException.HResult), 0).ToString('X8')
            Add-AcceptanceTimelineEvent -Stage 'owner_replay_fixture_cleanup' -Outcome 'skipped_profile_unavailable' -Detail ("exception_type={0}; hresult=0x{1}" -f $cleanupException.GetType().Name, $cleanupHResult)
            Write-Warning "Could not resolve the installed package's AppContainer profile for replay-fixture cleanup; preserving the synthetic fixture for disposable-runner teardown. exception_type=$($cleanupException.GetType().Name) hresult=0x$cleanupHResult"
        }
    }
    if ($packageInstalledByHarness) {
        $currentPackage = Get-AppxPackage -Name $packageName | Where-Object {
            $_.Publisher -eq $publisher -and $_.Version.ToString() -eq $packageVersion
        } | Select-Object -First 1
        if ($null -ne $currentPackage) {
            Remove-AppxPackage -Package $currentPackage.PackageFullName -ErrorAction SilentlyContinue
        }
    }
    # The workflow runner is disposable. Leave the service-SID-protected,
    # synthetic-only profile tree for runner teardown rather than weakening its ACL.
    if ($null -ne $trustedCertificate) {
        Remove-Item -LiteralPath ("Cert:\LocalMachine\TrustedPeople\" + $certificate.Thumbprint) -Force -ErrorAction SilentlyContinue
    }
    if ($null -ne $certificate) {
        Remove-Item -LiteralPath ("Cert:\CurrentUser\My\" + $certificate.Thumbprint) -Force -ErrorAction SilentlyContinue
    }
    if (-not [string]::IsNullOrWhiteSpace($certificatePath) -and (Test-Path -LiteralPath $certificatePath)) {
        Remove-Item -LiteralPath $certificatePath -Force
    }

    if ($serviceRootSafeToRemove -and $null -ne $runRootClaim) {
        try {
            $null = Remove-BhgProductAcceptanceRunRoot -Claim $runRootClaim
        }
        catch {
            Record-AcceptanceCleanupFailure -Message "Could not safely remove the owned product-acceptance run root; preserving it. $($_.Exception.Message)"
        }
    }

    if ($serviceRootSafeToRemove -and $serviceInstallRootCreated -and -not [string]::IsNullOrWhiteSpace($serviceInstallRoot)) {
        $programFilesRoot = [System.IO.Path]::GetFullPath(${env:ProgramFiles}).TrimEnd('\') + '\'
        $resolvedServiceInstallRoot = [System.IO.Path]::GetFullPath($serviceInstallRoot)
        if ($resolvedServiceInstallRoot.StartsWith($programFilesRoot, [System.StringComparison]::OrdinalIgnoreCase) -and
            (Split-Path -Leaf $resolvedServiceInstallRoot).StartsWith('BHG-ProductAcceptance-', [System.StringComparison]::OrdinalIgnoreCase) -and
            (Test-Path -LiteralPath $resolvedServiceInstallRoot)) {
            Remove-Item -LiteralPath $resolvedServiceInstallRoot -Recurse -Force
        }
    }

    if ($result.cleanup_status -ne 'failed') { $result.cleanup_status = 'complete' }
    }
    catch {
        $cleanupError = $_.Exception.Message
        Record-AcceptanceCleanupFailure -Message $cleanupError
    }
    finally {
        try { Write-AcceptanceEvidenceReceipts }
        catch { Write-Warning "Could not refresh the primary acceptance receipt after cleanup: $($_.Exception.Message)" }
        if ($result.cleanup_status -eq 'failed' -and $result.failure_stage -eq 'cleanup') {
            throw "Acceptance cleanup failed: $($result.cleanup_failure)"
        }
    }
}
