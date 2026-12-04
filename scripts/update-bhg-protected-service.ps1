<#
.SYNOPSIS
Repairs only a stale BHGProtectedState binding to one exact installed, signed BHG package.

.DESCRIPTION
Read-only preflight is the default. The explicit -Apply switch stages the exact package broker
and SQLCipher runtime in a versioned Program Files directory, then updates only the existing
BHGProtectedState service binding. It preserves the existing LocalService data/runtime roots,
service identity, restricted SID, and service-control ACL. It does not change certificate stores,
execution policy, RealDataImportAllowed, or provider configuration.

Run -Apply only from a visible owner-approved elevated Windows session after the exact signed
package is installed for the selected owner and its receipt values have been verified.
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$PackageFamilyName,

    [Parameter()]
    [string]$OwnerSID,

    [Parameter(Mandatory = $true)]
    [ValidatePattern('^[0-9a-fA-F]{40}$')]
    [string]$ExpectedRepositoryCommit,

    [Parameter(Mandatory = $true)]
    [ValidatePattern('^\d+\.\d+\.\d+\.\d+$')]
    [string]$ExpectedPackageVersion,

    [Parameter(Mandatory = $true)]
    [string]$SignedPackagePath,

    [Parameter(Mandatory = $true)]
    [ValidatePattern('^[0-9a-fA-F]{64}$')]
    [string]$ExpectedPackageSHA256,

    [Parameter(Mandatory = $true)]
    [ValidatePattern('^[0-9a-fA-F]{40}$')]
    [string]$ExpectedSignerThumbprint,

    [switch]$Apply
)

$ErrorActionPreference = 'Stop'
$serviceName = 'BHGProtectedState'
$packageName = 'DarthCeltic.BHG'
$publisher = 'CN=BHG Private Local Candidate'
$serviceRoot = [System.IO.Path]::GetFullPath((Join-Path $env:ProgramFiles 'BHG\ProtectedService'))
$targetVersion = [Version]::Parse($ExpectedPackageVersion)
$expectedCommit = $ExpectedRepositoryCommit.ToLowerInvariant()

if (-not ('BHGAppContainerSidReader' -as [type])) {
    Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
using System.Security.Principal;

public static class BHGAppContainerSidReader
{
    [DllImport("userenv.dll", CharSet = CharSet.Unicode)]
    private static extern int DeriveAppContainerSidFromAppContainerName(string name, out IntPtr sid);

    [DllImport("advapi32.dll")]
    private static extern IntPtr FreeSid(IntPtr sid);

    public static string Derive(string name)
    {
        IntPtr sid = IntPtr.Zero;
        int result = DeriveAppContainerSidFromAppContainerName(name, out sid);
        if (result < 0) Marshal.ThrowExceptionForHR(result);
        if (sid == IntPtr.Zero) throw new InvalidOperationException("Windows returned an empty package AppContainer SID.");
        try { return new SecurityIdentifier(sid).Value; }
        finally { FreeSid(sid); }
    }
}
'@
}

if (-not ('BHGServiceImagePathUpdater' -as [type])) {
    Add-Type -TypeDefinition @'
using System;
using System.ComponentModel;
using System.Runtime.InteropServices;

public static class BHGServiceImagePathUpdater
{
    private const uint SC_MANAGER_CONNECT = 0x0001;
    private const uint SERVICE_CHANGE_CONFIG = 0x0002;
    private const uint SERVICE_NO_CHANGE = 0xFFFFFFFF;

    [DllImport("advapi32.dll", CharSet = CharSet.Unicode, ExactSpelling = true, SetLastError = true, EntryPoint = "OpenSCManagerW")]
    private static extern IntPtr OpenSCManager(string machineName, string databaseName, uint desiredAccess);

    [DllImport("advapi32.dll", CharSet = CharSet.Unicode, ExactSpelling = true, SetLastError = true, EntryPoint = "OpenServiceW")]
    private static extern IntPtr OpenService(IntPtr manager, string serviceName, uint desiredAccess);

    [DllImport("advapi32.dll", CharSet = CharSet.Unicode, ExactSpelling = true, SetLastError = true, EntryPoint = "ChangeServiceConfigW")]
    [return: MarshalAs(UnmanagedType.Bool)]
    private static extern bool ChangeServiceConfig(
        IntPtr service,
        uint serviceType,
        uint startType,
        uint errorControl,
        string binaryPathName,
        string loadOrderGroup,
        IntPtr tagId,
        string dependencies,
        string serviceStartName,
        string password,
        string displayName);

    [DllImport("advapi32.dll", SetLastError = true)]
    [return: MarshalAs(UnmanagedType.Bool)]
    private static extern bool CloseServiceHandle(IntPtr handle);

    public static void SetBinaryPath(string serviceName, string binaryPathName)
    {
        if (String.IsNullOrWhiteSpace(serviceName) || String.IsNullOrWhiteSpace(binaryPathName))
            throw new ArgumentException("A service name and exact binary path are required.");

        IntPtr manager = OpenSCManager(null, null, SC_MANAGER_CONNECT);
        if (manager == IntPtr.Zero)
            throw new Win32Exception(Marshal.GetLastWin32Error(), "OpenSCManagerW failed while updating the BHG service image path.");

        try
        {
            IntPtr service = OpenService(manager, serviceName, SERVICE_CHANGE_CONFIG);
            if (service == IntPtr.Zero)
                throw new Win32Exception(Marshal.GetLastWin32Error(), "OpenServiceW failed while updating the BHG service image path.");

            try
            {
                if (!ChangeServiceConfig(service, SERVICE_NO_CHANGE, SERVICE_NO_CHANGE, SERVICE_NO_CHANGE,
                    binaryPathName, null, IntPtr.Zero, null, null, null, null))
                    throw new Win32Exception(Marshal.GetLastWin32Error(), "ChangeServiceConfigW failed while updating the BHG service image path.");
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
}
'@
}

function Assert-NormalFile {
    param([Parameter(Mandatory = $true)][string]$Path)
    $item = Get-Item -LiteralPath $Path -Force -ErrorAction Stop
    if ($item.PSIsContainer -or ($item.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) {
        throw "Expected a regular file with no reparse point: $Path"
    }
    return $item
}

function Assert-NormalDirectory {
    param([Parameter(Mandatory = $true)][string]$Path)
    $item = Get-Item -LiteralPath $Path -Force -ErrorAction Stop
    if (-not $item.PSIsContainer -or ($item.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) {
        throw "Expected a normal directory with no reparse point: $Path"
    }
    return $item
}

function Set-BHGServiceInstallAcl {
    param(
        [Parameter(Mandatory = $true)][string]$Path,
        [Parameter(Mandatory = $true)][System.Security.Principal.SecurityIdentifier]$ServiceSID,
        [Parameter(Mandatory = $true)][System.Security.Principal.SecurityIdentifier]$SystemSID,
        [Parameter(Mandatory = $true)][System.Security.Principal.SecurityIdentifier]$AdministratorsSID
    )
    $acl = [System.Security.AccessControl.DirectorySecurity]::new()
    $acl.SetAccessRuleProtection($true, $false)
    $acl.SetOwner($AdministratorsSID)
    $inheritance = [System.Security.AccessControl.InheritanceFlags]::ContainerInherit -bor [System.Security.AccessControl.InheritanceFlags]::ObjectInherit
    $acl.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($SystemSID, [System.Security.AccessControl.FileSystemRights]::FullControl, $inheritance, [System.Security.AccessControl.PropagationFlags]::None, [System.Security.AccessControl.AccessControlType]::Allow))
    $acl.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($AdministratorsSID, [System.Security.AccessControl.FileSystemRights]::FullControl, $inheritance, [System.Security.AccessControl.PropagationFlags]::None, [System.Security.AccessControl.AccessControlType]::Allow))
    $acl.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($ServiceSID, [System.Security.AccessControl.FileSystemRights]::ReadAndExecute, $inheritance, [System.Security.AccessControl.PropagationFlags]::None, [System.Security.AccessControl.AccessControlType]::Allow))
    Set-Acl -LiteralPath $Path -AclObject $acl

    $readback = Get-Acl -LiteralPath $Path
    $rules = @($readback.GetAccessRules($true, $true, [System.Security.Principal.SecurityIdentifier]))
    $expected = @($SystemSID.Value, $AdministratorsSID.Value, $ServiceSID.Value)
    if (-not $readback.AreAccessRulesProtected -or
        $readback.GetOwner([System.Security.Principal.SecurityIdentifier]).Value -ne $AdministratorsSID.Value -or
        $rules.Count -ne $expected.Count) {
        throw "Protected service install ACL did not read back exactly at '$Path'."
    }
    foreach ($sid in $expected) {
        $matches = @($rules | Where-Object {
            $_.IdentityReference.Value -eq $sid -and
            $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and
            -not $_.IsInherited
        })
        if ($matches.Count -ne 1) {
            throw "Protected service install ACL is missing its exact principal at '$Path'."
        }
    }
}

function Test-BHGFileSystemRightsEqualIgnoringSynchronize {
    param(
        [Parameter(Mandatory = $true)][int]$Actual,
        [Parameter(Mandatory = $true)][int]$Expected
    )
    # Windows may add SYNCHRONIZE to ReadAndExecute ACEs on files and directories.
    # Ignore only that canonical bit; every requested and other unexpected bit remains significant.
    $synchronize = [int][System.Security.AccessControl.FileSystemRights]::Synchronize
    $actualWithoutSynchronize = $Actual -band (-bnot $synchronize)
    $expectedWithoutSynchronize = $Expected -band (-bnot $synchronize)
    return $actualWithoutSynchronize -eq $expectedWithoutSynchronize
}

function Assert-ServiceInstallDirectoryAcl {
    param(
        [Parameter(Mandatory = $true)][string]$Path,
        [Parameter(Mandatory = $true)][System.Security.Principal.SecurityIdentifier]$ServiceSID,
        [Parameter(Mandatory = $true)][System.Security.Principal.SecurityIdentifier]$SystemSID,
        [Parameter(Mandatory = $true)][System.Security.Principal.SecurityIdentifier]$AdministratorsSID
    )
    $acl = Get-Acl -LiteralPath $Path
    $rules = @($acl.GetAccessRules($true, $true, [System.Security.Principal.SecurityIdentifier]))
    $expected = @(
        @{ Sid = $SystemSID.Value; Rights = [int][System.Security.AccessControl.FileSystemRights]::FullControl },
        @{ Sid = $AdministratorsSID.Value; Rights = [int][System.Security.AccessControl.FileSystemRights]::FullControl },
        @{ Sid = $ServiceSID.Value; Rights = [int][System.Security.AccessControl.FileSystemRights]::ReadAndExecute }
    )
    if (-not $acl.AreAccessRulesProtected -or
        $acl.GetOwner([System.Security.Principal.SecurityIdentifier]).Value -ne $AdministratorsSID.Value -or
        $rules.Count -ne $expected.Count) {
        throw "Protected service install ACL is not exact at '$Path'."
    }
    foreach ($entry in $expected) {
        $matches = @($rules | Where-Object {
            $_.IdentityReference.Value -eq $entry.Sid -and
            $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and
            (Test-BHGFileSystemRightsEqualIgnoringSynchronize -Actual ([int]$_.FileSystemRights) -Expected $entry.Rights) -and
            -not $_.IsInherited -and
            ($_.InheritanceFlags -band [System.Security.AccessControl.InheritanceFlags]::ContainerInherit) -ne 0 -and
            ($_.InheritanceFlags -band [System.Security.AccessControl.InheritanceFlags]::ObjectInherit) -ne 0
        })
        if ($matches.Count -ne 1) {
            throw "Protected service install ACL is missing an exact access rule at '$Path'."
        }
    }
}

function Set-BHGServiceInstallFileAcl {
    param(
        [Parameter(Mandatory = $true)][string]$Path,
        [Parameter(Mandatory = $true)][System.Security.Principal.SecurityIdentifier]$ServiceSID,
        [Parameter(Mandatory = $true)][System.Security.Principal.SecurityIdentifier]$SystemSID,
        [Parameter(Mandatory = $true)][System.Security.Principal.SecurityIdentifier]$AdministratorsSID
    )
    Assert-NormalFile -Path $Path | Out-Null
    $acl = [System.Security.AccessControl.FileSecurity]::new()
    $acl.SetAccessRuleProtection($true, $false)
    $acl.SetOwner($AdministratorsSID)
    $acl.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($SystemSID, [System.Security.AccessControl.FileSystemRights]::FullControl, [System.Security.AccessControl.AccessControlType]::Allow))
    $acl.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($AdministratorsSID, [System.Security.AccessControl.FileSystemRights]::FullControl, [System.Security.AccessControl.AccessControlType]::Allow))
    $acl.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($ServiceSID, [System.Security.AccessControl.FileSystemRights]::ReadAndExecute, [System.Security.AccessControl.AccessControlType]::Allow))
    Set-Acl -LiteralPath $Path -AclObject $acl
    $readback = Get-Acl -LiteralPath $Path
    $rules = @($readback.GetAccessRules($true, $true, [System.Security.Principal.SecurityIdentifier]))
    if (-not $readback.AreAccessRulesProtected -or
        $readback.GetOwner([System.Security.Principal.SecurityIdentifier]).Value -ne $AdministratorsSID.Value -or
        $rules.Count -ne 3) {
        throw "Protected service file ACL did not read back exactly at '$Path'."
    }
}

function Assert-ServiceInstallFileAcl {
    param(
        [Parameter(Mandatory = $true)][string]$Path,
        [Parameter(Mandatory = $true)][System.Security.Principal.SecurityIdentifier]$ServiceSID,
        [Parameter(Mandatory = $true)][System.Security.Principal.SecurityIdentifier]$SystemSID,
        [Parameter(Mandatory = $true)][System.Security.Principal.SecurityIdentifier]$AdministratorsSID
    )
    Assert-NormalFile -Path $Path | Out-Null
    $acl = Get-Acl -LiteralPath $Path
    $rules = @($acl.GetAccessRules($true, $true, [System.Security.Principal.SecurityIdentifier]))
    $expected = @(
        @{ Sid = $SystemSID.Value; Rights = [int][System.Security.AccessControl.FileSystemRights]::FullControl },
        @{ Sid = $AdministratorsSID.Value; Rights = [int][System.Security.AccessControl.FileSystemRights]::FullControl },
        @{ Sid = $ServiceSID.Value; Rights = [int][System.Security.AccessControl.FileSystemRights]::ReadAndExecute }
    )
    if (-not $acl.AreAccessRulesProtected -or
        $acl.GetOwner([System.Security.Principal.SecurityIdentifier]).Value -ne $AdministratorsSID.Value -or
        $rules.Count -ne $expected.Count) {
        throw "Protected service file ACL is not exact at '$Path'."
    }
    foreach ($entry in $expected) {
        $matches = @($rules | Where-Object {
            $_.IdentityReference.Value -eq $entry.Sid -and
            $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and
            (Test-BHGFileSystemRightsEqualIgnoringSynchronize -Actual ([int]$_.FileSystemRights) -Expected $entry.Rights) -and
            -not $_.IsInherited
        })
        if ($matches.Count -ne 1) {
            throw "Protected service file ACL is missing an exact access rule at '$Path'."
        }
    }
}

function Assert-ProtectedStateDirectory {
    param(
        [Parameter(Mandatory = $true)][string]$Path,
        [Parameter(Mandatory = $true)][System.Security.Principal.SecurityIdentifier]$ServiceSID,
        [Parameter(Mandatory = $true)][System.Security.Principal.SecurityIdentifier]$LocalServiceSID,
        [Parameter(Mandatory = $true)][System.Security.Principal.SecurityIdentifier]$SystemSID
    )
    Assert-NormalDirectory -Path $Path | Out-Null
    $acl = Get-Acl -LiteralPath $Path
    $rules = @($acl.GetAccessRules($true, $true, [System.Security.Principal.SecurityIdentifier]))
    $expected = @($ServiceSID.Value, $SystemSID.Value)
    if (-not $acl.AreAccessRulesProtected -or
        $acl.GetOwner([System.Security.Principal.SecurityIdentifier]).Value -ne $LocalServiceSID.Value -or
        $rules.Count -ne $expected.Count) {
        throw "Protected state ACL does not match the expected LocalService boundary at '$Path'; preserving data and refusing repair."
    }
    foreach ($sid in $expected) {
        $matches = @($rules | Where-Object {
            $_.IdentityReference.Value -eq $sid -and
            $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and
            (Test-BHGFileSystemRightsEqualIgnoringSynchronize -Actual ([int]$_.FileSystemRights) -Expected ([int][System.Security.AccessControl.FileSystemRights]::FullControl)) -and
            -not $_.IsInherited -and
            ($_.InheritanceFlags -band [System.Security.AccessControl.InheritanceFlags]::ContainerInherit) -ne 0 -and
            ($_.InheritanceFlags -band [System.Security.AccessControl.InheritanceFlags]::ObjectInherit) -ne 0
        })
        if ($matches.Count -ne 1) {
            throw "Protected state ACL grant is not exact at '$Path'; preserving data and refusing repair."
        }
    }
}

$identity = [System.Security.Principal.WindowsIdentity]::GetCurrent()
if ([string]::IsNullOrWhiteSpace($OwnerSID)) {
    if ($null -eq $identity.User) {
        throw 'The elevated process does not have an interactive owner SID; supply the exact package owner SID.'
    }
    $OwnerSID = $identity.User.Value
}
$principal = [System.Security.Principal.WindowsPrincipal]::new($identity)
if (-not $principal.IsInRole([System.Security.Principal.WindowsBuiltInRole]::Administrator)) {
    throw 'A Windows administrator must run this explicit BHG service repair.'
}
$owner = [System.Security.Principal.SecurityIdentifier]::new($OwnerSID)
$OwnerSID = $owner.Value
if ($OwnerSID -in @('S-1-5-18', 'S-1-5-19', 'S-1-5-20')) {
    throw 'The service owner must be an interactive Windows account.'
}
$owner.Translate([System.Security.Principal.NTAccount]) | Out-Null

$packageArtifact = Assert-NormalFile -Path $SignedPackagePath
$actualPackageSHA256 = (Get-FileHash -LiteralPath $packageArtifact.FullName -Algorithm SHA256).Hash
if ($actualPackageSHA256 -ne $ExpectedPackageSHA256) {
    throw 'The signed package artifact hash does not match the approved exact package receipt.'
}
$packageSignature = Get-AuthenticodeSignature -FilePath $packageArtifact.FullName
if ($packageSignature.Status -ne 'Valid' -or
    $null -eq $packageSignature.SignerCertificate -or
    $packageSignature.SignerCertificate.Thumbprint -ne $ExpectedSignerThumbprint -or
    $packageSignature.SignerCertificate.Subject -ne $publisher -or
    $packageSignature.SignerCertificate.NotAfter -le (Get-Date)) {
    throw 'The package signature does not match the approved signer or is not currently valid.'
}
$windowsAppsRoot = [System.IO.Path]::GetFullPath((Join-Path $env:ProgramFiles 'WindowsApps')).TrimEnd('\') + '\'
$package = @(Get-AppxPackage -Name $packageName -User $OwnerSID -ErrorAction Stop |
    Where-Object {
        $_.PackageFamilyName -eq $PackageFamilyName -and
        $_.Version.ToString() -eq $ExpectedPackageVersion
    })
if ($package.Count -ne 1) {
    throw 'The exact BHG package family must be installed for the selected owner before service repair.'
}
$package = $package[0]
if ($package.Version.ToString() -ne $ExpectedPackageVersion -or $package.Publisher -ne $publisher) {
    throw 'Installed package version or publisher does not match the explicit repair target.'
}
$packageInstallLocation = [System.IO.Path]::GetFullPath($package.InstallLocation)
if (-not $packageInstallLocation.StartsWith($windowsAppsRoot, [System.StringComparison]::OrdinalIgnoreCase)) {
    throw 'Exact installed package is not under the protected WindowsApps root.'
}
Assert-NormalDirectory -Path $packageInstallLocation | Out-Null
$manifestPath = Join-Path $packageInstallLocation 'bhg-build-manifest.json'
Assert-NormalFile -Path $manifestPath | Out-Null
$manifest = Get-Content -LiteralPath $manifestPath -Raw -Encoding utf8 | ConvertFrom-Json
$tags = @($manifest.go_build_tags | ForEach-Object { [string]$_ })
if ($manifest.product -ne 'BHG' -or
    $manifest.package_version -ne $ExpectedPackageVersion -or
    $manifest.repository_commit -ne $expectedCommit -or
    $manifest.build_kind -ne 'private-product' -or
    $tags.Count -ne 1 -or $tags[0] -ne 'bhg_sqlcipher' -or
    $manifest.sqlcipher_release -ne 'v4.20.0' -or
    $manifest.broker -ne 'bhg.exe' -or
    $manifest.broker_sha256 -notmatch '^[0-9a-fA-F]{64}$' -or
    $manifest.openssl_runtime -ne 'libcrypto-3-x64.dll' -or
    $manifest.openssl_runtime_sha256 -notmatch '^[0-9a-fA-F]{64}$') {
    throw 'The installed package manifest does not match the exact SQLCipher candidate requested for repair.'
}
$brokerSource = Join-Path $packageInstallLocation 'bhg.exe'
$opensslSource = Join-Path $packageInstallLocation $manifest.openssl_runtime
Assert-NormalFile -Path $brokerSource | Out-Null
Assert-NormalFile -Path $opensslSource | Out-Null
if ((Get-FileHash -LiteralPath $brokerSource -Algorithm SHA256).Hash -ne $manifest.broker_sha256 -or
    (Get-FileHash -LiteralPath $opensslSource -Algorithm SHA256).Hash -ne $manifest.openssl_runtime_sha256) {
    throw 'Installed package broker or OpenSSL digest does not match its signed build manifest.'
}

$programFilesRoot = [System.IO.Path]::GetFullPath($env:ProgramFiles).TrimEnd('\') + '\'
if (-not $serviceRoot.StartsWith($programFilesRoot, [System.StringComparison]::OrdinalIgnoreCase)) {
    throw 'Service install root must remain under Program Files.'
}
Assert-NormalDirectory -Path $serviceRoot | Out-Null
$service = Get-CimInstance -ClassName Win32_Service -Filter "Name='$serviceName'"
if ($null -eq $service -or $service.StartName -notin @('NT AUTHORITY\LocalService', 'NT AUTHORITY\LOCAL SERVICE')) {
    throw 'The existing BHG service is absent or does not run as LocalService; preserving it and refusing repair.'
}
$escapedFamily = [regex]::Escape($PackageFamilyName)
$escapedOwner = [regex]::Escape($OwnerSID)
$serviceImageRoot = $serviceRoot.TrimEnd('\') + '\'
$servicePattern = '^"' + [regex]::Escape($serviceImageRoot) + '(?:(?<serviceVersion>\d+\.\d+\.\d+\.\d+)\\)?bhg\.exe" service --package-family "' + $escapedFamily + '" --broker-image-path "(?<broker>[^"]+)" --owner-sid "' + $escapedOwner + '" --appcontainer-sid "(?<appcontainer>S-1-15-2-(?:\d+-)*\d+)"$'
$registration = [regex]::Match($service.PathName, $servicePattern, [System.Text.RegularExpressions.RegexOptions]::IgnoreCase)
if (-not $registration.Success) {
    throw 'Existing service registration does not match the exact versioned BHG service image, package family, owner, and AppContainer shape; preserving it.'
}
$oldServiceVersionText = $registration.Groups['serviceVersion'].Value
$oldServiceExecutable = if ([string]::IsNullOrWhiteSpace($oldServiceVersionText)) {
    Join-Path $serviceRoot 'bhg.exe'
}
else {
    Join-Path (Join-Path $serviceRoot $oldServiceVersionText) 'bhg.exe'
}
$oldServiceDirectory = Split-Path -Parent $oldServiceExecutable
$oldOpenSSL = Join-Path $oldServiceDirectory 'libcrypto-3-x64.dll'
$oldBrokerPath = [System.IO.Path]::GetFullPath($registration.Groups['broker'].Value)
$appContainerSID = $registration.Groups['appcontainer'].Value
$serviceSID = ([System.Security.Principal.NTAccount]::new("NT SERVICE\$serviceName")).Translate([System.Security.Principal.SecurityIdentifier])
$localServiceSID = [System.Security.Principal.SecurityIdentifier]::new('S-1-5-19')
$systemSID = [System.Security.Principal.SecurityIdentifier]::new('S-1-5-18')
$administratorsSID = [System.Security.Principal.SecurityIdentifier]::new('S-1-5-32-544')
Assert-NormalFile -Path $oldServiceExecutable | Out-Null
Assert-NormalFile -Path $oldOpenSSL | Out-Null
$oldEntries = @(Get-ChildItem -LiteralPath $serviceRoot -Force)
$allowedRootEntries = @('bhg.exe', 'libcrypto-3-x64.dll', $ExpectedPackageVersion)
if (-not [string]::IsNullOrWhiteSpace($oldServiceVersionText)) {
    $allowedRootEntries += $oldServiceVersionText
}
$preservedOlderVersionDirectories = @()
$unexpectedRootEntries = @()
foreach ($entry in $oldEntries) {
    if ($entry.Name -in $allowedRootEntries) {
        continue
    }
    if (-not $entry.PSIsContainer -or
        ($entry.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0 -or
        $entry.Name -notmatch '^\d+\.\d+\.\d+\.\d+$' -or
        [Version]::Parse($entry.Name) -ge $targetVersion) {
        $unexpectedRootEntries += $entry
        continue
    }
    # Preserve prior versioned service images without activating or changing
    # them. Accept only the exact BHG two-file layout under the existing
    # protected ACL; any extra entry, reparse point, or ACL deviation still
    # fails closed before staging or stopping the current service.
    $preservedOlderVersionDirectories += $entry
}
$oldRootFiles = @($oldEntries | Where-Object { $_.Name -in @('bhg.exe', 'libcrypto-3-x64.dll') })
if ($unexpectedRootEntries.Count -ne 0 -or
    @($oldRootFiles | Where-Object { $_.PSIsContainer -or ($_.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0 }).Count -ne 0 -or
    (@($oldRootFiles | Select-Object -ExpandProperty Name | Sort-Object) -join ',') -ne 'bhg.exe,libcrypto-3-x64.dll') {
    throw 'The current service image directory has unexpected content; preserving it and refusing repair.'
}
foreach ($preservedDirectory in $preservedOlderVersionDirectories) {
    $preservedPath = Join-Path $serviceRoot $preservedDirectory.Name
    Assert-NormalDirectory -Path $preservedPath | Out-Null
    Assert-ServiceInstallDirectoryAcl -Path $preservedPath -ServiceSID $serviceSID -SystemSID $systemSID -AdministratorsSID $administratorsSID
    $preservedFiles = @(Get-ChildItem -LiteralPath $preservedPath -Force)
    if (@($preservedFiles | Where-Object { $_.PSIsContainer -or ($_.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0 }).Count -ne 0 -or
        (@($preservedFiles | Select-Object -ExpandProperty Name | Sort-Object) -join ',') -ne 'bhg.exe,libcrypto-3-x64.dll') {
        throw "Prior service image '$($preservedDirectory.Name)' is not the exact two-file BHG layout; preserving it and refusing repair."
    }
    Assert-ServiceInstallFileAcl -Path (Join-Path $preservedPath 'bhg.exe') -ServiceSID $serviceSID -SystemSID $systemSID -AdministratorsSID $administratorsSID
    Assert-ServiceInstallFileAcl -Path (Join-Path $preservedPath 'libcrypto-3-x64.dll') -ServiceSID $serviceSID -SystemSID $systemSID -AdministratorsSID $administratorsSID
}
$oldVersionedDirectory = @($oldEntries | Where-Object { $_.Name -eq $oldServiceVersionText })
if (-not [string]::IsNullOrWhiteSpace($oldServiceVersionText)) {
    Assert-NormalDirectory -Path $oldServiceDirectory | Out-Null
    $oldServiceEntries = @(Get-ChildItem -LiteralPath $oldServiceDirectory -Force)
    if ($oldVersionedDirectory.Count -ne 1 -or
        (($oldVersionedDirectory[0].Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) -or
        @($oldServiceEntries | Where-Object { $_.PSIsContainer -or ($_.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0 }).Count -ne 0 -or
        (@($oldServiceEntries | Select-Object -ExpandProperty Name | Sort-Object) -join ',') -ne 'bhg.exe,libcrypto-3-x64.dll') {
        throw 'The currently registered service image directory is not the exact two-file BHG version directory; preserving it and refusing repair.'
    }
}
$expectedAppContainerSID = [BHGAppContainerSidReader]::Derive($PackageFamilyName)
if ($appContainerSID -ne $expectedAppContainerSID) {
    throw 'Existing service AppContainer binding does not match the exact BHG package family; preserving it.'
}
$oldBrokerPattern = '^' + [regex]::Escape($windowsAppsRoot) +
    [regex]::Escape($package.Name) + '_(?<version>\d+\.\d+\.\d+\.\d+)_x64__' +
    [regex]::Escape($package.PublisherId) + '\\bhg\.exe$'
$oldBrokerRegistration = [regex]::Match($oldBrokerPath, $oldBrokerPattern, [System.Text.RegularExpressions.RegexOptions]::IgnoreCase)
if (-not $oldBrokerRegistration.Success) {
    throw 'Existing broker binding is not an older version of the same BHG package family; preserving it and refusing repair.'
}
$oldBrokerVersion = [Version]::Parse($oldBrokerRegistration.Groups['version'].Value)
if ($oldBrokerVersion -ge $targetVersion) {
    throw 'Existing broker is not older than the explicitly selected target; this repair is only for a stale package binding.'
}
if (-not [string]::IsNullOrWhiteSpace($oldServiceVersionText) -and
    [Version]::Parse($oldServiceVersionText) -ne $oldBrokerVersion) {
    throw 'The registered service image and broker versions do not match; preserving the current binding and refusing repair.'
}
$runningServiceProcess = Get-CimInstance -ClassName Win32_Process -Filter "ProcessId=$($service.ProcessId)"
if ($service.State -ne 'Running' -or
    $null -eq $runningServiceProcess -or
    -not [string]::Equals($runningServiceProcess.ExecutablePath, $oldServiceExecutable, [System.StringComparison]::OrdinalIgnoreCase)) {
    throw 'The running service process image does not match the exact registered service executable; preserving it and refusing repair.'
}

$bhgRoot = Join-Path $env:ProgramFiles 'BHG'
Assert-NormalDirectory -Path $bhgRoot | Out-Null
Assert-ServiceInstallDirectoryAcl -Path $serviceRoot -ServiceSID $serviceSID -SystemSID $systemSID -AdministratorsSID $administratorsSID
if (-not [string]::Equals($oldServiceDirectory, $serviceRoot, [System.StringComparison]::OrdinalIgnoreCase)) {
    Assert-ServiceInstallDirectoryAcl -Path $oldServiceDirectory -ServiceSID $serviceSID -SystemSID $systemSID -AdministratorsSID $administratorsSID
    Assert-ServiceInstallFileAcl -Path $oldServiceExecutable -ServiceSID $serviceSID -SystemSID $systemSID -AdministratorsSID $administratorsSID
    Assert-ServiceInstallFileAcl -Path $oldOpenSSL -ServiceSID $serviceSID -SystemSID $systemSID -AdministratorsSID $administratorsSID
}
$localServiceProfile = Get-CimInstance -ClassName Win32_UserProfile -Filter "SID='S-1-5-19'" | Select-Object -First 1
if ($null -eq $localServiceProfile -or [string]::IsNullOrWhiteSpace($localServiceProfile.LocalPath)) {
    throw 'Windows did not provide the existing LocalService profile; preserving service and state.'
}
$localServiceRoot = [System.IO.Path]::GetFullPath($localServiceProfile.LocalPath)
Assert-NormalDirectory -Path $localServiceRoot | Out-Null
$protectedStateRoot = $localServiceRoot
foreach ($component in @('AppData', 'Roaming', 'BrainHousingGroup', 'BHGProtectedService')) {
    $protectedStateRoot = Join-Path $protectedStateRoot $component
    Assert-NormalDirectory -Path $protectedStateRoot | Out-Null
}
$runtimeRoot = Join-Path (Split-Path -Parent $protectedStateRoot) 'BHGProtectedServiceRuntime'
Assert-NormalDirectory -Path $runtimeRoot | Out-Null
Assert-ProtectedStateDirectory -Path $protectedStateRoot -ServiceSID $serviceSID -LocalServiceSID $localServiceSID -SystemSID $systemSID
Assert-ProtectedStateDirectory -Path $runtimeRoot -ServiceSID $serviceSID -LocalServiceSID $localServiceSID -SystemSID $systemSID

$serviceSIDType = & sc.exe qsidtype $serviceName 2>&1 | Out-String
if ($LASTEXITCODE -ne 0 -or $serviceSIDType -notmatch '(?i)RESTRICTED') {
    throw 'The existing service SID is not confirmed RESTRICTED; preserving the registration and refusing repair.'
}
$newVersionDirectory = Join-Path $serviceRoot $ExpectedPackageVersion
$newServiceExecutable = Join-Path $newVersionDirectory 'bhg.exe'
$newServiceOpenSSL = Join-Path $newVersionDirectory $manifest.openssl_runtime
$newBinaryPath = '"' + $newServiceExecutable + '" service --package-family "' + $PackageFamilyName + '" --broker-image-path "' + $brokerSource + '" --owner-sid "' + $OwnerSID + '" --appcontainer-sid "' + $appContainerSID + '"'
$oldBinaryPath = $service.PathName
# Block only package UI/broker images and other protected-service images. Local
# QA servers also run as bhg.exe from guarded T: scratch paths; they do not use
# this installed service and must remain available during the repair.
$packageImageRoot = [System.IO.Path]::GetFullPath($windowsAppsRoot + $package.Name + '_')
$serviceImageRoot = [System.IO.Path]::GetFullPath($serviceRoot).TrimEnd('\') + '\'
$otherBHGProcesses = @(Get-CimInstance -ClassName Win32_Process -Filter "Name='bhg.exe'" |
    Where-Object { [uint32]$_.ProcessId -ne [uint32]$service.ProcessId } |
    Where-Object {
        if ([string]::IsNullOrWhiteSpace([string]$_.ExecutablePath)) {
            return $true
        }
        $imagePath = [System.IO.Path]::GetFullPath([string]$_.ExecutablePath)
        $imagePath.StartsWith($packageImageRoot, [System.StringComparison]::OrdinalIgnoreCase) -or
            $imagePath.StartsWith($serviceImageRoot, [System.StringComparison]::OrdinalIgnoreCase)
    })
if ($otherBHGProcesses.Count -gt 0) {
    throw 'Close the packaged BHG UI/broker or another protected-service process before service repair; no process or registration was changed.'
}

Write-Output 'BHG protected-service repair preflight passed.'
Write-Output "Target package: $ExpectedPackageVersion; repository commit: $expectedCommit"
Write-Output "Verified signed package SHA-256: $actualPackageSHA256"
Write-Output "Current broker version: $oldBrokerVersion; current broker file exists: $(Test-Path -LiteralPath $oldBrokerPath)"
Write-Output "Target service image directory: $newVersionDirectory"
Write-Output 'Existing LocalService data and runtime directories passed exact protected-ACL checks and will not be modified.'
if (-not $Apply) {
    Write-Output 'Read-only mode: no files, service configuration, service state, certificate stores, or trust settings were changed. Re-run only with -Apply after a visible owner-approved elevated session.'
    return
}

if (Test-Path -LiteralPath $newVersionDirectory) {
    Assert-NormalDirectory -Path $newVersionDirectory | Out-Null
    Assert-ServiceInstallDirectoryAcl -Path $newVersionDirectory -ServiceSID $serviceSID -SystemSID $systemSID -AdministratorsSID $administratorsSID
    $entries = @(Get-ChildItem -LiteralPath $newVersionDirectory -Force)
    if (@($entries | Where-Object { $_.PSIsContainer -or ($_.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0 }).Count -ne 0 -or
        (@($entries | Select-Object -ExpandProperty Name | Sort-Object) -join ',') -ne 'bhg.exe,libcrypto-3-x64.dll' -or
        (Get-FileHash -LiteralPath $newServiceExecutable -Algorithm SHA256).Hash -ne $manifest.broker_sha256 -or
        (Get-FileHash -LiteralPath $newServiceOpenSSL -Algorithm SHA256).Hash -ne $manifest.openssl_runtime_sha256) {
        throw 'Target version directory already exists but is not an exact package match; preserving it and refusing repair.'
    }
    Assert-ServiceInstallFileAcl -Path $newServiceExecutable -ServiceSID $serviceSID -SystemSID $systemSID -AdministratorsSID $administratorsSID
    Assert-ServiceInstallFileAcl -Path $newServiceOpenSSL -ServiceSID $serviceSID -SystemSID $systemSID -AdministratorsSID $administratorsSID
}
else {
    New-Item -ItemType Directory -Path $newVersionDirectory | Out-Null
    Copy-Item -LiteralPath $brokerSource -Destination $newServiceExecutable
    Copy-Item -LiteralPath $opensslSource -Destination $newServiceOpenSSL
    if ((Get-FileHash -LiteralPath $newServiceExecutable -Algorithm SHA256).Hash -ne $manifest.broker_sha256 -or
        (Get-FileHash -LiteralPath $newServiceOpenSSL -Algorithm SHA256).Hash -ne $manifest.openssl_runtime_sha256) {
        throw 'Staged service files did not match the exact installed package; service registration remains unchanged.'
    }
    Set-BHGServiceInstallAcl -Path $newVersionDirectory -ServiceSID $serviceSID -SystemSID $systemSID -AdministratorsSID $administratorsSID
    Set-BHGServiceInstallFileAcl -Path $newServiceExecutable -ServiceSID $serviceSID -SystemSID $systemSID -AdministratorsSID $administratorsSID
    Set-BHGServiceInstallFileAcl -Path $newServiceOpenSSL -ServiceSID $serviceSID -SystemSID $systemSID -AdministratorsSID $administratorsSID
    Assert-ServiceInstallDirectoryAcl -Path $newVersionDirectory -ServiceSID $serviceSID -SystemSID $systemSID -AdministratorsSID $administratorsSID
    Assert-ServiceInstallFileAcl -Path $newServiceExecutable -ServiceSID $serviceSID -SystemSID $systemSID -AdministratorsSID $administratorsSID
    Assert-ServiceInstallFileAcl -Path $newServiceOpenSSL -ServiceSID $serviceSID -SystemSID $systemSID -AdministratorsSID $administratorsSID
}

$service = Get-CimInstance -ClassName Win32_Service -Filter "Name='$serviceName'"
if ($null -eq $service -or -not [string]::Equals($service.PathName, $oldBinaryPath, [System.StringComparison]::OrdinalIgnoreCase)) {
    throw 'The service registration changed after preflight; compare-and-swap check failed before stop.'
}
if ($service.State -ne 'Stopped') {
    Stop-Service -Name $serviceName -ErrorAction Stop
    $controller = Get-Service -Name $serviceName -ErrorAction Stop
    $controller.WaitForStatus([System.ServiceProcess.ServiceControllerStatus]::Stopped, [TimeSpan]::FromSeconds(30))
}
try {
    [BHGServiceImagePathUpdater]::SetBinaryPath($serviceName, $newBinaryPath)
}
catch {
    $configFailure = $_
    try {
        Start-Service -Name $serviceName -ErrorAction Stop
        (Get-Service -Name $serviceName -ErrorAction Stop).WaitForStatus([System.ServiceProcess.ServiceControllerStatus]::Running, [TimeSpan]::FromSeconds(30))
    }
    catch {
        throw [System.AggregateException]::new('Windows could not update the service image path, and the prior service could not be restarted; data and the prior registration remain unchanged.', @($configFailure.Exception, $_.Exception))
    }
    throw [System.InvalidOperationException]::new('Windows could not update the exact service image path; the prior registration was retained and the prior service restarted.', $configFailure.Exception)
}
try {
    $configured = Get-CimInstance -ClassName Win32_Service -Filter "Name='$serviceName'"
    if ($null -eq $configured -or -not [string]::Equals($configured.PathName, $newBinaryPath, [System.StringComparison]::OrdinalIgnoreCase)) {
        throw 'The new service image path did not read back exactly.'
    }
    Start-Service -Name $serviceName -ErrorAction Stop
    $controller = Get-Service -Name $serviceName -ErrorAction Stop
    $controller.WaitForStatus([System.ServiceProcess.ServiceControllerStatus]::Running, [TimeSpan]::FromSeconds(30))
    $running = Get-CimInstance -ClassName Win32_Service -Filter "Name='$serviceName'"
    if ($null -eq $running -or
        $running.State -ne 'Running' -or
        -not [string]::Equals($running.PathName, $newBinaryPath, [System.StringComparison]::OrdinalIgnoreCase)) {
        throw 'The updated service did not remain running under the exact package binding.'
    }
    $runningProcess = Get-CimInstance -ClassName Win32_Process -Filter "ProcessId=$($running.ProcessId)"
    if ($null -eq $runningProcess -or
        -not [string]::Equals($runningProcess.ExecutablePath, $newServiceExecutable, [System.StringComparison]::OrdinalIgnoreCase)) {
        throw 'The running service process image did not match the exact staged service executable.'
    }
    $sidReadback = & sc.exe qsidtype $serviceName 2>&1 | Out-String
    if ($LASTEXITCODE -ne 0 -or $sidReadback -notmatch '(?i)RESTRICTED') {
        throw 'Service restart did not preserve the restricted service SID.'
    }
    Write-Output 'BHGProtectedState is running with the exact target package/broker binding. LocalService state was not migrated or changed.'
}
catch {
    $repairFailure = $_
    try {
        $current = Get-CimInstance -ClassName Win32_Service -Filter "Name='$serviceName'"
        if ($null -ne $current -and $current.State -ne 'Stopped') {
            Stop-Service -Name $serviceName -ErrorAction Stop
            (Get-Service -Name $serviceName -ErrorAction Stop).WaitForStatus([System.ServiceProcess.ServiceControllerStatus]::Stopped, [TimeSpan]::FromSeconds(30))
        }
        [BHGServiceImagePathUpdater]::SetBinaryPath($serviceName, $oldBinaryPath)
        $restored = Get-CimInstance -ClassName Win32_Service -Filter "Name='$serviceName'"
        if ($null -eq $restored -or -not [string]::Equals($restored.PathName, $oldBinaryPath, [System.StringComparison]::OrdinalIgnoreCase)) {
            throw 'Prior service image path did not read back after rollback.'
        }
        try {
            Start-Service -Name $serviceName -ErrorAction Stop
            (Get-Service -Name $serviceName -ErrorAction Stop).WaitForStatus([System.ServiceProcess.ServiceControllerStatus]::Running, [TimeSpan]::FromSeconds(30))
            Write-Warning 'The new binding failed verification. The prior service registration was restored and restarted; exact staged files and protected state were preserved.'
        }
        catch {
            Write-Warning 'The new binding failed verification. The prior service registration was restored, but its restart failed; exact staged files and protected state were preserved. Inspect the service before retrying.'
        }
    }
    catch {
        throw [System.AggregateException]::new('BHG service update failed and restoring the prior registration also failed; service state/data were preserved for manual review.', @($repairFailure.Exception, $_.Exception))
    }
    throw $repairFailure
}
