[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$PackageFamilyName,

    [Parameter(Mandatory = $true)]
    [string]$ServiceExecutablePath,

    [Parameter(Mandatory = $true)]
    [string]$OwnerSID,

    [switch]$ProductAcceptanceOnly
)

$ErrorActionPreference = 'Stop'
$serviceName = 'BHGProtectedState'
$packageName = 'DarthCeltic.BHG'

$owner = [Security.Principal.SecurityIdentifier]::new($OwnerSID)
$ownerSID = $owner.Value
if ($ownerSID -in @('S-1-5-18', 'S-1-5-19', 'S-1-5-20')) {
    throw 'The BHG service owner SID must identify an interactive user account.'
}
$ownerAccount = $owner.Translate([Security.Principal.NTAccount])
if ($null -eq $ownerAccount -or [string]::IsNullOrWhiteSpace($ownerAccount.Value)) {
    throw 'The BHG service owner SID must resolve to an installed interactive Windows account.'
}
$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$principal = [Security.Principal.WindowsPrincipal]::new($identity)
if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    throw 'A Windows administrator must run the BHG protected service installer.'
}

$package = Get-AppxPackage -Name $packageName -User $ownerSID -ErrorAction Stop |
    Where-Object { $_.PackageFamilyName -eq $PackageFamilyName } |
    Sort-Object Version -Descending |
    Select-Object -First 1
if ($null -eq $package -or [string]::IsNullOrWhiteSpace($package.InstallLocation)) {
    throw 'Install the exact signed BHG package in the configured owner account before an administrator configures its protected service.'
}
$packageBuildManifestPath = Join-Path $package.InstallLocation 'bhg-build-manifest.json'
if (-not (Test-Path -LiteralPath $packageBuildManifestPath -PathType Leaf)) {
    throw 'The exact installed package is missing its signed BHG build manifest.'
}
$packageBuildManifest = Get-Content -LiteralPath $packageBuildManifestPath -Raw -Encoding utf8 | ConvertFrom-Json
$packageBuildTags = @($packageBuildManifest.go_build_tags | ForEach-Object { [string]$_ })
$expectedBuildKind = if ($ProductAcceptanceOnly) { 'product-acceptance-only' } else { 'private-product' }
$expectedBuildTags = if ($ProductAcceptanceOnly) { 'bhg_sqlcipher,bhgproductacceptance' } else { 'bhg_sqlcipher' }
if ($packageBuildManifest.product -ne 'BHG' -or
    $packageBuildManifest.package_version -ne $package.Version.ToString() -or
    $packageBuildManifest.build_kind -ne $expectedBuildKind -or
    ($packageBuildTags -join ',') -cne $expectedBuildTags -or
    $packageBuildManifest.sqlcipher_release -ne 'v4.20.0' -or
    $packageBuildManifest.broker_sha256 -notmatch '^[0-9a-f]{64}$' -or
    $packageBuildManifest.openssl_runtime -ne 'libcrypto-3-x64.dll' -or
    $packageBuildManifest.openssl_runtime_sha256 -notmatch '^[0-9a-f]{64}$') {
    throw "The installed package manifest does not identify the expected $expectedBuildKind SQLCipher build and OpenSSL runtime."
}

$serviceExecutable = [System.IO.Path]::GetFullPath($ServiceExecutablePath)
$programFilesRoot = [System.IO.Path]::GetFullPath(${env:ProgramFiles}).TrimEnd('\') + '\'
if (-not $serviceExecutable.StartsWith($programFilesRoot, [System.StringComparison]::OrdinalIgnoreCase) -or
    [System.IO.Path]::GetFileName($serviceExecutable) -ne 'bhg.exe' -or
    -not (Test-Path -LiteralPath $serviceExecutable -PathType Leaf)) {
    throw 'The restricted BHG service executable must be an existing bhg.exe under Program Files.'
}

$brokerExecutable = [System.IO.Path]::GetFullPath((Join-Path $package.InstallLocation 'bhg.exe'))
if (-not (Test-Path -LiteralPath $brokerExecutable -PathType Leaf) -or
    ((Get-Item -LiteralPath $brokerExecutable -Force).Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) {
    throw 'The installed BHG package does not contain its broker executable.'
}
$brokerHash = (Get-FileHash -LiteralPath $brokerExecutable -Algorithm SHA256).Hash
$serviceHash = (Get-FileHash -LiteralPath $serviceExecutable -Algorithm SHA256).Hash
$expectedOpenSSLHash = $packageBuildManifest.openssl_runtime_sha256.ToUpperInvariant()
$packageOpenSSL = Join-Path $package.InstallLocation $packageBuildManifest.openssl_runtime
$serviceOpenSSL = Join-Path ([System.IO.Path]::GetDirectoryName($serviceExecutable)) $packageBuildManifest.openssl_runtime
if (-not (Test-Path -LiteralPath $packageOpenSSL -PathType Leaf) -or
    -not (Test-Path -LiteralPath $serviceOpenSSL -PathType Leaf) -or
    ((Get-Item -LiteralPath $packageOpenSSL -Force).Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0 -or
    ((Get-Item -LiteralPath $serviceOpenSSL -Force).Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0 -or
    $brokerHash -ne $packageBuildManifest.broker_sha256.ToUpperInvariant() -or
    $serviceHash -ne $brokerHash -or
    (Get-FileHash -LiteralPath $packageOpenSSL -Algorithm SHA256).Hash -ne $expectedOpenSSLHash -or
    (Get-FileHash -LiteralPath $serviceOpenSSL -Algorithm SHA256).Hash -ne $expectedOpenSSLHash) {
    throw 'The protected service folder must contain the exact broker and OpenSSL runtime bytes from the exact package registered for the BHG owner.'
}

$localServiceSID = [Security.Principal.SecurityIdentifier]::new('S-1-5-19')
$systemSID = [Security.Principal.SecurityIdentifier]::new('S-1-5-18')
$administratorsSID = [Security.Principal.SecurityIdentifier]::new('S-1-5-32-544')
$serviceInstallRoot = [System.IO.Path]::GetDirectoryName($serviceExecutable)
$serviceInstallDirectory = Get-Item -LiteralPath $serviceInstallRoot -Force
$serviceInstallEntries = @(Get-ChildItem -LiteralPath $serviceInstallRoot -Force)
if (-not $serviceInstallDirectory.PSIsContainer -or
    ($serviceInstallDirectory.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0 -or
    $serviceInstallEntries.Count -ne 2 -or
    @($serviceInstallEntries | Where-Object { $_.PSIsContainer -or ($_.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0 }).Count -ne 0 -or
    ((@($serviceInstallEntries | Select-Object -ExpandProperty Name | Sort-Object) -join ',') -ne 'bhg.exe,libcrypto-3-x64.dll')) {
    throw 'The isolated BHG service install directory must contain only the exact broker and package-pinned OpenSSL DLL, with no reparse points.'
}
$serviceCreatedByThisRun = $false
$eventLogSourcePath = 'HKLM:\SYSTEM\CurrentControlSet\Services\EventLog\Application\BHGProtectedState'
$eventLogSourceCreatedByThisRun = $false
$installerType = 'BHGServiceInstallerV2'
if (-not ($installerType -as [type])) {
    Add-Type -TypeDefinition @'
using System;
using System.ComponentModel;
using System.Runtime.InteropServices;
using System.Security.Principal;

public static class BHGServiceInstallerV2
{
    private const uint SC_MANAGER_CREATE_SERVICE = 0x0002;
    private const uint SERVICE_ALL_ACCESS = 0xF01FF;
    private const uint SERVICE_WIN32_OWN_PROCESS = 0x00000010;
    private const uint SERVICE_DEMAND_START = 0x00000003;
    private const uint SERVICE_ERROR_NORMAL = 0x00000001;
    private const uint SC_MANAGER_CONNECT = 0x0001;
    private const uint WRITE_DAC = 0x00040000;
    private const uint DACL_SECURITY_INFORMATION = 0x00000004;
    private const uint PROTECTED_DACL_SECURITY_INFORMATION = 0x80000000;
    private const int HResultAlreadyExists = unchecked((int)0x800700B7);

    [DllImport("userenv.dll", CharSet = CharSet.Unicode)]
    private static extern int CreateAppContainerProfile(string name, string displayName, string description,
        IntPtr capabilities, uint capabilityCount, out IntPtr appContainerSid);

    [DllImport("userenv.dll", CharSet = CharSet.Unicode)]
    private static extern int DeriveAppContainerSidFromAppContainerName(string name, out IntPtr appContainerSid);

    [DllImport("advapi32.dll")]
    private static extern IntPtr FreeSid(IntPtr sid);

    public static string CreateOrGetAppContainerSid(string profileName)
    {
        if (String.IsNullOrWhiteSpace(profileName)) throw new ArgumentException("AppContainer profile name is required.");
        IntPtr sid = IntPtr.Zero;
        int result = CreateAppContainerProfile(profileName, "BHG packaged UI", "BHG packaged UI process profile",
            IntPtr.Zero, 0, out sid);
        if (result == 0 && sid != IntPtr.Zero) return SidTextAndFree(sid);
        if (sid != IntPtr.Zero) { FreeSid(sid); sid = IntPtr.Zero; }
        if (result != 0 && result != HResultAlreadyExists)
        {
            if (result < 0) Marshal.ThrowExceptionForHR(result);
            throw new COMException("CreateAppContainerProfile returned an unexpected success code without a SID.", result);
        }

        result = DeriveAppContainerSidFromAppContainerName(profileName, out sid);
        if (result < 0) Marshal.ThrowExceptionForHR(result);
        if (sid == IntPtr.Zero) throw new InvalidOperationException("Windows returned an empty AppContainer SID.");
        return SidTextAndFree(sid);
    }

    private static string SidTextAndFree(IntPtr sid)
    {
        try
        {
            string value = new SecurityIdentifier(sid).Value;
            if (String.IsNullOrWhiteSpace(value)) throw new InvalidOperationException("Windows returned an invalid AppContainer SID.");
            return value;
        }
        finally { FreeSid(sid); }
    }

    [DllImport("advapi32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    private static extern IntPtr OpenSCManagerW(string machineName, string databaseName, uint desiredAccess);

    [DllImport("advapi32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    private static extern IntPtr CreateServiceW(IntPtr manager, string serviceName, string displayName,
        uint desiredAccess, uint serviceType, uint startType, uint errorControl, string binaryPath,
        string loadOrderGroup, IntPtr tagId, string dependencies, string startName, string password);

    [DllImport("advapi32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    private static extern IntPtr OpenServiceW(IntPtr manager, string serviceName, uint desiredAccess);

    [DllImport("advapi32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    private static extern bool ConvertStringSecurityDescriptorToSecurityDescriptorW(string sddl, uint revision, out IntPtr descriptor, IntPtr size);

    [DllImport("advapi32.dll", SetLastError = true)]
    private static extern bool SetServiceObjectSecurity(IntPtr service, uint securityInformation, IntPtr descriptor);

    [DllImport("advapi32.dll", SetLastError = true)]
    private static extern bool DeleteService(IntPtr service);

    [DllImport("advapi32.dll", SetLastError = true)]
    private static extern bool CloseServiceHandle(IntPtr handle);

    [DllImport("kernel32.dll")]
    private static extern IntPtr LocalFree(IntPtr memory);

    private static void SetRestrictedServiceDacl(IntPtr service, string ownerSID)
    {
        string normalizedOwnerSID = new SecurityIdentifier(ownerSID).Value;
        string sddl = "D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;0x0004;;;" + normalizedOwnerSID + ")";
        IntPtr descriptor = IntPtr.Zero;
        if (!ConvertStringSecurityDescriptorToSecurityDescriptorW(sddl, 1, out descriptor, IntPtr.Zero))
            throw new Win32Exception(Marshal.GetLastWin32Error(), "Could not build the restricted service-control DACL.");
        try
        {
            if (!SetServiceObjectSecurity(service, DACL_SECURITY_INFORMATION | PROTECTED_DACL_SECURITY_INFORMATION, descriptor))
                throw new Win32Exception(Marshal.GetLastWin32Error(), "Could not protect the service-control DACL.");
        }
        finally
        {
            if (descriptor != IntPtr.Zero) LocalFree(descriptor);
        }
    }

    public static void CreateLocalService(string serviceName, string displayName, string binaryPath, string ownerSID)
    {
        if (String.IsNullOrWhiteSpace(serviceName) || String.IsNullOrWhiteSpace(displayName) || String.IsNullOrWhiteSpace(binaryPath) || String.IsNullOrWhiteSpace(ownerSID))
            throw new ArgumentException("Service name, display name, binary path, and owner SID are required.");

        IntPtr manager = OpenSCManagerW(null, null, SC_MANAGER_CREATE_SERVICE);
        if (manager == IntPtr.Zero) throw new Win32Exception(Marshal.GetLastWin32Error(), "OpenSCManagerW failed.");
        try
        {
            IntPtr service = CreateServiceW(manager, serviceName, displayName, SERVICE_ALL_ACCESS,
                SERVICE_WIN32_OWN_PROCESS, SERVICE_DEMAND_START, SERVICE_ERROR_NORMAL, binaryPath,
                null, IntPtr.Zero, null, "NT AUTHORITY\\LocalService", "");
            if (service == IntPtr.Zero)
            {
                int error = Marshal.GetLastWin32Error();
                throw new Win32Exception(error, "CreateServiceW failed with Win32 error " + error.ToString() + ": " + new Win32Exception(error).Message);
            }
            try
            {
                SetRestrictedServiceDacl(service, ownerSID);
            }
            catch (Exception configurationError)
            {
                if (!DeleteService(service))
                    throw new AggregateException("Service DACL setup failed and the new registration could not be removed.", configurationError, new Win32Exception(Marshal.GetLastWin32Error()));
                throw;
            }
            finally
            {
                CloseServiceHandle(service);
            }
        }
        finally
        {
            CloseServiceHandle(manager);
        }
    }

    public static void GrantOwnerServiceStatusRead(string serviceName, string ownerSID)
    {
        if (String.IsNullOrWhiteSpace(serviceName) || String.IsNullOrWhiteSpace(ownerSID))
            throw new ArgumentException("Service name and owner SID are required.");

        IntPtr manager = OpenSCManagerW(null, null, SC_MANAGER_CONNECT);
        if (manager == IntPtr.Zero) throw new Win32Exception(Marshal.GetLastWin32Error(), "OpenSCManagerW failed.");
        try
        {
            IntPtr service = OpenServiceW(manager, serviceName, WRITE_DAC);
            if (service == IntPtr.Zero) throw new Win32Exception(Marshal.GetLastWin32Error(), "OpenServiceW failed while configuring the BHG service-control DACL.");
            try { SetRestrictedServiceDacl(service, ownerSID); }
            finally { CloseServiceHandle(service); }
        }
        finally { CloseServiceHandle(manager); }
    }
}
'@
}
$appContainerSID = [BHGServiceInstallerV2]::CreateOrGetAppContainerSid($package.PackageFamilyName)
$appContainerIdentity = [Security.Principal.SecurityIdentifier]::new($appContainerSID)
$appContainerSID = $appContainerIdentity.Value
if (-not $appContainerSID.StartsWith('S-1-15-2-', [System.StringComparison]::Ordinal) -or
    $appContainerSID -in @('S-1-15-2-1', 'S-1-15-2-2')) {
    throw 'Windows did not provide the package-specific BHG AppContainer SID.'
}
$binaryPath = '"' + $serviceExecutable + '" service --package-family "' + $package.PackageFamilyName + '" --broker-image-path "' + $brokerExecutable + '" --owner-sid "' + $ownerSID + '" --appcontainer-sid "' + $appContainerSID + '"'
$existingServiceRegistration = Get-CimInstance -ClassName Win32_Service -Filter "Name='$serviceName'"
if ($null -eq $existingServiceRegistration) {
    [BHGServiceInstallerV2]::CreateLocalService($serviceName, 'BHG Protected State', $binaryPath, $ownerSID)
    $serviceCreatedByThisRun = $true
} else {
    if ($existingServiceRegistration.StartName -notin @('NT AUTHORITY\LocalService', 'NT AUTHORITY\LOCAL SERVICE') -or
        -not [string]::Equals($existingServiceRegistration.PathName, $binaryPath, [System.StringComparison]::OrdinalIgnoreCase)) {
        throw "Existing service '$serviceName' does not match this package, broker, owner, and AppContainer binding; preserving it."
    }
    [BHGServiceInstallerV2]::GrantOwnerServiceStatusRead($serviceName, $ownerSID)
    Write-Output "Granted owner $ownerSID SERVICE_QUERY_STATUS only on the BHG service-control object."
}

try {
    $serviceSID = ([Security.Principal.NTAccount]::new("NT SERVICE\$serviceName")).Translate([Security.Principal.SecurityIdentifier])

    function Set-BHGServiceStateDirectoryAcl {
        param(
            [Parameter(Mandatory = $true)]
            [string]$Path,
            [Parameter(Mandatory = $true)]
            [Security.Principal.SecurityIdentifier]$RestrictedServiceSID,
            [Parameter(Mandatory = $true)]
            [Security.Principal.SecurityIdentifier]$LocalServiceSID,
            [Parameter(Mandatory = $true)]
            [Security.Principal.SecurityIdentifier]$SystemSID
        )

        $directory = Get-Item -LiteralPath $Path -Force
        if (-not $directory.PSIsContainer -or
            ($directory.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) {
            throw "The BHG service state path '$Path' must be a normal directory, not a reparse point."
        }
        $directoryACL = Get-Acl -LiteralPath $Path
        $requiredSIDs = @($RestrictedServiceSID.Value, $SystemSID.Value)
        $rules = @($directoryACL.GetAccessRules($true, $true, [Security.Principal.SecurityIdentifier]))
        $hasRequiredACL = $directoryACL.AreAccessRulesProtected -and
            $directoryACL.GetOwner([Security.Principal.SecurityIdentifier]).Value -eq $LocalServiceSID.Value -and
            $rules.Count -eq $requiredSIDs.Count
        foreach ($requiredSID in $requiredSIDs) {
            $hasGrant = $false
            foreach ($rule in $rules) {
                if ($rule.IdentityReference.Value -eq $requiredSID -and
                    $rule.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and
                    [int]$rule.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl -and
                    -not $rule.IsInherited -and
                    ($rule.InheritanceFlags -band [System.Security.AccessControl.InheritanceFlags]::ContainerInherit) -ne 0 -and
                    ($rule.InheritanceFlags -band [System.Security.AccessControl.InheritanceFlags]::ObjectInherit) -ne 0) {
                    $hasGrant = $true
                    break
                }
            }
            if (-not $hasGrant) {
                $hasRequiredACL = $false
                break
            }
        }
        if ($hasRequiredACL) { return }

        $existingState = @(Get-ChildItem -LiteralPath $Path -Force)
        if ($existingState.Count -gt 0) {
            throw "Protected service state at '$Path' already exists with a different ACL. Preserve it and complete a reviewed migration first."
        }
        $directoryACL = [System.Security.AccessControl.DirectorySecurity]::new()
        $directoryACL.SetAccessRuleProtection($true, $false)
        $directoryACL.SetOwner($LocalServiceSID)
        $inheritance = [System.Security.AccessControl.InheritanceFlags]::ContainerInherit -bor [System.Security.AccessControl.InheritanceFlags]::ObjectInherit
        $directoryACL.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($RestrictedServiceSID, [System.Security.AccessControl.FileSystemRights]::FullControl, $inheritance, [System.Security.AccessControl.PropagationFlags]::None, [System.Security.AccessControl.AccessControlType]::Allow))
        $directoryACL.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($SystemSID, [System.Security.AccessControl.FileSystemRights]::FullControl, $inheritance, [System.Security.AccessControl.PropagationFlags]::None, [System.Security.AccessControl.AccessControlType]::Allow))
        Set-Acl -LiteralPath $Path -AclObject $directoryACL
        $directoryACL = Get-Acl -LiteralPath $Path
        $rules = @($directoryACL.GetAccessRules($true, $true, [Security.Principal.SecurityIdentifier]))
        $hasRequiredACL = $directoryACL.AreAccessRulesProtected -and
            $directoryACL.GetOwner([Security.Principal.SecurityIdentifier]).Value -eq $LocalServiceSID.Value -and
            $rules.Count -eq $requiredSIDs.Count
        foreach ($requiredSID in $requiredSIDs) {
            $hasGrant = $false
            foreach ($rule in $rules) {
                if ($rule.IdentityReference.Value -eq $requiredSID -and
                    $rule.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and
                    [int]$rule.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl -and
                    -not $rule.IsInherited -and
                    ($rule.InheritanceFlags -band [System.Security.AccessControl.InheritanceFlags]::ContainerInherit) -ne 0 -and
                    ($rule.InheritanceFlags -band [System.Security.AccessControl.InheritanceFlags]::ObjectInherit) -ne 0) {
                    $hasGrant = $true
                    break
                }
            }
            if (-not $hasGrant) {
                $hasRequiredACL = $false
                break
            }
        }
        if (-not $hasRequiredACL) {
            throw "Protected service state ACL readback failed at '$Path'."
        }
    }

    $serviceInstallACL = [System.Security.AccessControl.DirectorySecurity]::new()
    $serviceInstallACL.SetAccessRuleProtection($true, $false)
    $serviceInstallACL.SetOwner($administratorsSID)
    $installInheritance = [System.Security.AccessControl.InheritanceFlags]::ContainerInherit -bor [System.Security.AccessControl.InheritanceFlags]::ObjectInherit
    $serviceInstallACL.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($systemSID, [System.Security.AccessControl.FileSystemRights]::FullControl, $installInheritance, [System.Security.AccessControl.PropagationFlags]::None, [System.Security.AccessControl.AccessControlType]::Allow))
    $serviceInstallACL.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($administratorsSID, [System.Security.AccessControl.FileSystemRights]::FullControl, $installInheritance, [System.Security.AccessControl.PropagationFlags]::None, [System.Security.AccessControl.AccessControlType]::Allow))
    $serviceInstallACL.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($serviceSID, [System.Security.AccessControl.FileSystemRights]::ReadAndExecute, $installInheritance, [System.Security.AccessControl.PropagationFlags]::None, [System.Security.AccessControl.AccessControlType]::Allow))
    Set-Acl -LiteralPath $serviceInstallRoot -AclObject $serviceInstallACL
    $service = Get-CimInstance -ClassName Win32_Service -Filter "Name='$serviceName'"
    if ($null -eq $service -or
        $service.StartName -notin @('NT AUTHORITY\LocalService', 'NT AUTHORITY\LOCAL SERVICE') -or
        -not $service.PathName.StartsWith('"' + $serviceExecutable + '" service ', [System.StringComparison]::OrdinalIgnoreCase)) {
        throw "Service '$serviceName' was not registered with the expected LocalService image and broker binding."
    }
    $localServiceProfile = Get-CimInstance -ClassName Win32_UserProfile -Filter "SID='S-1-5-19'" | Select-Object -First 1
    if ($null -eq $localServiceProfile -or [string]::IsNullOrWhiteSpace($localServiceProfile.LocalPath)) {
        throw 'Windows did not provide the LocalService profile path needed for protected state.'
    }
    $serviceDataRoot = [System.IO.Path]::GetFullPath($localServiceProfile.LocalPath)
    $profileDirectory = Get-Item -LiteralPath $serviceDataRoot -Force
    if (-not $profileDirectory.PSIsContainer -or
        ($profileDirectory.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) {
        throw 'The LocalService profile root must be a normal directory, not a reparse point.'
    }
    foreach ($component in @('AppData', 'Roaming', 'BrainHousingGroup', 'BHGProtectedService')) {
        $serviceDataRoot = Join-Path $serviceDataRoot $component
        if (-not (Test-Path -LiteralPath $serviceDataRoot)) {
            New-Item -ItemType Directory -Path $serviceDataRoot | Out-Null
        }
        $serviceDataDirectory = Get-Item -LiteralPath $serviceDataRoot -Force
        if (-not $serviceDataDirectory.PSIsContainer -or
            ($serviceDataDirectory.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) {
            throw "The BHG protected service path '$serviceDataRoot' must contain only normal directories, not reparse points."
        }
    }

    Set-BHGServiceStateDirectoryAcl -Path $serviceDataRoot -RestrictedServiceSID $serviceSID -LocalServiceSID $localServiceSID -SystemSID $systemSID

    $serviceRuntimeMarkerRoot = Join-Path ([System.IO.Path]::GetDirectoryName($serviceDataRoot)) 'BHGProtectedServiceRuntime'
    if (-not (Test-Path -LiteralPath $serviceRuntimeMarkerRoot)) {
        New-Item -ItemType Directory -Path $serviceRuntimeMarkerRoot | Out-Null
    }
    Set-BHGServiceStateDirectoryAcl -Path $serviceRuntimeMarkerRoot -RestrictedServiceSID $serviceSID -LocalServiceSID $localServiceSID -SystemSID $systemSID

    & sc.exe sidtype $serviceName restricted | Out-Null
    if ($LASTEXITCODE -ne 0) {
        throw "Could not set the restricted service SID type for '$serviceName' (sc.exe exit $LASTEXITCODE)."
    }
    $serviceSIDType = & sc.exe qsidtype $serviceName 2>&1 | Out-String
    if ($LASTEXITCODE -ne 0 -or $serviceSIDType -notmatch '(?i)\bRESTRICTED\b') {
        throw "The service SID did not read back as RESTRICTED: $($serviceSIDType.Trim())"
    }

    $expectedEventMessageFile = '%SystemRoot%\System32\EventCreate.exe'
    if (Test-Path -LiteralPath $eventLogSourcePath) {
        $eventLogSource = [Microsoft.Win32.Registry]::LocalMachine.OpenSubKey('SYSTEM\CurrentControlSet\Services\EventLog\Application\BHGProtectedState')
        if ($null -eq $eventLogSource) { throw 'The existing BHG protected-service event source could not be opened.' }
        try {
            $eventMessageFile = $eventLogSource.GetValue('EventMessageFile', $null, [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
            $eventTypesSupported = $eventLogSource.GetValue('TypesSupported', 0, [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
        }
        finally {
            $eventLogSource.Close()
        }
        if ($eventMessageFile -ne $expectedEventMessageFile -or [uint32]$eventTypesSupported -ne 7) {
            throw 'The BHG protected-service event source already exists with an unexpected configuration; preserving it.'
        }
    }
    else {
        New-Item -Path $eventLogSourcePath | Out-Null
        $eventLogSourceCreatedByThisRun = $true
        New-ItemProperty -LiteralPath $eventLogSourcePath -Name EventMessageFile -Value $expectedEventMessageFile -PropertyType ExpandString | Out-Null
        New-ItemProperty -LiteralPath $eventLogSourcePath -Name TypesSupported -Value 7 -PropertyType DWord | Out-Null
    }

    Set-Service -Name $serviceName -StartupType Automatic
    Start-Service -Name $serviceName
    $service = Get-Service -Name $serviceName
    if ($service.Status -ne [System.ServiceProcess.ServiceControllerStatus]::Running) {
        throw "BHG protected service status is '$($service.Status)' after startup."
    }

    Write-Output "BHG protected service is running as LocalService with a restricted service SID."
    Write-Output "Service executable: $serviceExecutable"
    Write-Output "Protected state root: $serviceDataRoot"
    Write-Output "Protected runtime marker root: $serviceRuntimeMarkerRoot"
    Write-Output "Package AppContainer SID: $appContainerSID"
    Write-Output 'The owner must review the installed package signature and this service identity before running this elevated setup.'
}
catch {
    $setupFailure = $_
    if ($serviceCreatedByThisRun) {
        $canDeleteRegistration = $false
        try {
            $registeredService = Get-Service -Name $serviceName -ErrorAction SilentlyContinue
            if ($null -eq $registeredService) {
                $canDeleteRegistration = $true
            }
            else {
                if ($registeredService.Status -ne [System.ServiceProcess.ServiceControllerStatus]::Stopped) {
                    Stop-Service -Name $serviceName -Force -ErrorAction Stop
                    $registeredService = Get-Service -Name $serviceName -ErrorAction Stop
                    $registeredService.WaitForStatus([System.ServiceProcess.ServiceControllerStatus]::Stopped, [TimeSpan]::FromSeconds(20))
                }
                $registeredService = Get-Service -Name $serviceName -ErrorAction SilentlyContinue
                $canDeleteRegistration = $null -eq $registeredService -or $registeredService.Status -eq [System.ServiceProcess.ServiceControllerStatus]::Stopped
            }
        }
        catch {
            $canDeleteRegistration = $false
        }
        if ($canDeleteRegistration) {
            if (Get-Service -Name $serviceName -ErrorAction SilentlyContinue) {
                & sc.exe delete $serviceName | Out-Null
                if ($LASTEXITCODE -ne 0 -or (Get-Service -Name $serviceName -ErrorAction SilentlyContinue)) {
                    Write-Warning "Setup failed and cleanup could not confirm deletion of the service registration (sc.exe exit $LASTEXITCODE). Inspect '$serviceName' before retrying."
                }
            }
        }
        elseif (-not $canDeleteRegistration) {
            Write-Warning "Setup failed and the service could not be confirmed stopped. Preserving its registration and executable path '$serviceExecutable' for safe recovery."
        }
    }
    if ($eventLogSourceCreatedByThisRun -and -not (Get-Service -Name $serviceName -ErrorAction SilentlyContinue)) {
        Remove-Item -LiteralPath $eventLogSourcePath -Force -ErrorAction SilentlyContinue
    }
    throw $setupFailure
}
