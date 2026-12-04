[CmdletBinding()]
param()

$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or [string]::IsNullOrWhiteSpace($env:RUNNER_TEMP)) {
    throw 'The owner receipt ACL test must run on the disposable GitHub Actions Windows runner.'
}

$testRoot = Join-Path $env:RUNNER_TEMP ('bhg-owner-receipt-test-' + [Guid]::NewGuid().ToString('N'))
$testRootCreated = $false
$temporaryReceipt = ''
try {
    $installerPath = Join-Path $PSScriptRoot 'install-bhg-owner-ceremony.ps1'
    $tokens = $null
    $parseErrors = $null
    $installerAST = [System.Management.Automation.Language.Parser]::ParseFile($installerPath, [ref]$tokens, [ref]$parseErrors)
    if ($parseErrors.Count -gt 0) {
        throw "Owner installer PowerShell parse failed: $($parseErrors[0].Message)"
    }
    $receiptFunction = $installerAST.Find({
        param($node)
        $node -is [System.Management.Automation.Language.FunctionDefinitionAst] -and
        $node.Name -eq 'Write-BHGOwnerCeremonyReceipt'
    }, $true)
    if ($null -eq $receiptFunction) {
        throw 'Could not locate the protected owner-receipt writer in the installer.'
    }
    . ([ScriptBlock]::Create($receiptFunction.Extent.Text))

    [System.IO.Directory]::CreateDirectory($testRoot) | Out-Null
    $testRootCreated = $true
    $ownerSID = [Security.Principal.WindowsIdentity]::GetCurrent().User.Value
    $record = [ordered]@{
        schema_version = 1
        commit = 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'
        package_sha256 = ('b' * 64)
        test_only = $true
    }
    $temporaryReceipt = Write-BHGOwnerCeremonyReceipt -Kind 'owner-install-receipt' -Record $record -Commit $record.commit -OwnerSID $ownerSID -ProgramFilesRoot $testRoot

    $resolvedTestRoot = [System.IO.Path]::GetFullPath($testRoot).TrimEnd('\') + '\'
    $resolvedReceipt = [System.IO.Path]::GetFullPath($temporaryReceipt)
    if (-not $resolvedReceipt.StartsWith($resolvedTestRoot, [System.StringComparison]::OrdinalIgnoreCase)) {
        throw 'The receipt writer returned a path outside its isolated test root.'
    }
    $receiptItem = Get-Item -LiteralPath $resolvedReceipt -Force
    if (($receiptItem.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) {
        throw 'The receipt writer produced a reparse-point file.'
    }
    $contents = Get-Content -LiteralPath $resolvedReceipt -Raw -Encoding utf8 | ConvertFrom-Json
    if (-not $contents.test_only -or $contents.commit -ne $record.commit) {
        throw 'The readback receipt does not match its synthetic test record.'
    }
    $fileACL = Get-Acl -LiteralPath $resolvedReceipt
    $rules = @($fileACL.GetAccessRules($true, $true, [Security.Principal.SecurityIdentifier]))
    $admins = [Security.Principal.SecurityIdentifier]::new('S-1-5-32-544').Value
    $system = [Security.Principal.SecurityIdentifier]::new('S-1-5-18').Value
    $ownerReadOnlyRights = [int][System.Security.AccessControl.FileSystemRights]::Read -bor [int][System.Security.AccessControl.FileSystemRights]::Synchronize
    if (-not $fileACL.AreAccessRulesProtected -or $rules.Count -ne 3 -or
        @($rules | Where-Object { $_.IdentityReference.Value -eq $admins -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl -and -not $_.IsInherited }).Count -ne 1 -or
        @($rules | Where-Object { $_.IdentityReference.Value -eq $system -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl -and -not $_.IsInherited }).Count -ne 1 -or
        @($rules | Where-Object { $_.IdentityReference.Value -eq $ownerSID -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq $ownerReadOnlyRights -and -not $_.IsInherited }).Count -ne 1) {
        throw 'The receipt ACL readback did not match Administrators/SYSTEM full access and owner read-only access.'
    }
    Write-Output 'Protected receipt create-new, readback, and exact DACL passed.'
}
finally {
    if ($testRootCreated) {
        $runnerRoot = [System.IO.Path]::GetFullPath($env:RUNNER_TEMP).TrimEnd('\') + '\'
        $resolvedTestRoot = [System.IO.Path]::GetFullPath($testRoot)
        if ($resolvedTestRoot.StartsWith($runnerRoot, [System.StringComparison]::OrdinalIgnoreCase) -and
            (Split-Path -Leaf $resolvedTestRoot).StartsWith('bhg-owner-receipt-test-', [System.StringComparison]::OrdinalIgnoreCase) -and
            (Test-Path -LiteralPath $resolvedTestRoot)) {
            Remove-Item -LiteralPath $resolvedTestRoot -Recurse -Force
        }
    }
}
