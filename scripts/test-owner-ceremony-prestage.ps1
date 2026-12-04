[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$SummaryPath
)

$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or [string]::IsNullOrWhiteSpace($env:RUNNER_TEMP) -or [string]::IsNullOrWhiteSpace($SummaryPath)) {
    throw 'The owner pre-stage acceptance test must run after bundle generation on the disposable GitHub Actions Windows runner.'
}

$resolvedRunnerTemp = [System.IO.Path]::GetFullPath($env:RUNNER_TEMP).TrimEnd('\') + '\'
$resolvedSummaryPath = [System.IO.Path]::GetFullPath($SummaryPath)
if (-not $resolvedSummaryPath.StartsWith($resolvedRunnerTemp, [System.StringComparison]::OrdinalIgnoreCase) -or
    -not (Test-Path -LiteralPath $resolvedSummaryPath -PathType Leaf)) {
    throw 'The owner bundle step did not provide its summary file from the disposable runner temporary directory.'
}
$summary = Get-Content -LiteralPath $resolvedSummaryPath -Raw -Encoding utf8
$blockPattern = '(?s)<!-- BHG_OWNER_PRESTAGE_BEGIN -->\s*```powershell\r?\n(.*?)\r?\n```\s*<!-- BHG_OWNER_PRESTAGE_END -->'
$blockMatch = [System.Text.RegularExpressions.Regex]::Match($summary, $blockPattern)
if (-not $blockMatch.Success) {
    throw 'The external Actions summary does not contain the generated pre-stage command block.'
}
$prestageCommands = $blockMatch.Groups[1].Value

$manifestLine = ($summary -split "`r?`n") | Where-Object { $_ -match '^- External manifest verification SHA-256:' } | Select-Object -First 1
$installerLine = ($summary -split "`r?`n") | Where-Object { $_ -match '^- Installer SHA-256:' } | Select-Object -First 1
$certificateLine = ($summary -split "`r?`n") | Where-Object { $_ -match '^- Public certificate thumbprint:' } | Select-Object -First 1
$digestPattern = '([0-9a-f]{64})'
$manifestMatch = [System.Text.RegularExpressions.Regex]::Match($manifestLine, $digestPattern)
$installerMatch = [System.Text.RegularExpressions.Regex]::Match($installerLine, $digestPattern)
$certificateMatch = [System.Text.RegularExpressions.Regex]::Match($certificateLine, '([A-F0-9]{40})')
if (-not $manifestMatch.Success -or -not $installerMatch.Success -or -not $certificateMatch.Success) {
    throw 'The external Actions summary is missing an independent manifest hash, installer hash, or certificate thumbprint.'
}
$expectedManifestSHA256 = $manifestMatch.Groups[1].Value
$expectedInstallerSHA256 = $installerMatch.Groups[1].Value
$expectedCertificateThumbprint = $certificateMatch.Groups[1].Value

$programFilesGuardPosition = $prestageCommands.IndexOf("Program Files grants a standard-user principal write access; refusing protected pre-staging.", [System.StringComparison]::Ordinal)
$stageCreatePosition = $prestageCommands.IndexOf('Directory]::CreateDirectory($bhgStageRoot, $stageACL)', [System.StringComparison]::Ordinal)
$copyPosition = $prestageCommands.IndexOf('FileStream]::new($stagedPath', [System.StringComparison]::Ordinal)
$manifestCheckPosition = $prestageCommands.IndexOf('$actualManifestSHA256 -ne', [System.StringComparison]::Ordinal)
$installerCheckPosition = $prestageCommands.IndexOf('$actualInstallerSHA256 -ne', [System.StringComparison]::Ordinal)
if ($prestageCommands -notmatch '\$writableBroadPrincipals\.Count -gt 0' -or
    $programFilesGuardPosition -lt 0 -or $stageCreatePosition -le $programFilesGuardPosition -or
    $prestageCommands -notmatch '\$stageItem\.Attributes -band \[System\.IO\.FileAttributes\]::ReparsePoint' -or
    $prestageCommands -notmatch '\$stagedParentItem\.Attributes -band \[System\.IO\.FileAttributes\]::ReparsePoint' -or
    $prestageCommands -notmatch '0x10000000 -bor 0x40000000' -or
    $copyPosition -lt 0 -or $manifestCheckPosition -le $copyPosition -or $installerCheckPosition -le $copyPosition) {
    throw 'The pre-stage command must reject a writable Program Files parent, reject reparse staging paths, copy first, and compare external hashes afterward.'
}
if ($prestageCommands -match '(?im)(?:^\s*&\s|^\s*\.\s+|Invoke-Expression|Start-Process|-File\s)') {
    throw 'The pre-stage command attempts to execute a helper or launch a process before hash verification.'
}
if ($prestageCommands -notmatch 'Directory]::CreateDirectory\(\$bhgStageRoot, \$stageACL\)' -or
    $prestageCommands -notmatch 'FileMode]::CreateNew' -or
    $prestageCommands -notmatch 'FileSecurity]::new\(\)' -or
    $prestageCommands -notmatch 'FileSystemRights]::FullControl' -or
    $prestageCommands -notmatch 'Staged installer SHA-256 does not match the independent Actions summary' -or
    $prestageCommands -notmatch '__BHG_EXPECTED_CERT_THUMBPRINT__') {
    throw 'The pre-stage command is missing the protected ACL or external installer hash check.'
}

$bundleRoot = Join-Path $env:RUNNER_TEMP 'BHG-Owner-Ceremony'
if (-not (Test-Path -LiteralPath (Join-Path $bundleRoot 'bundle-manifest.json') -PathType Leaf)) {
    throw 'The generated owner-ceremony bundle is missing from RUNNER_TEMP.'
}
$programFilesRoot = [System.Environment]::GetFolderPath([System.Environment+SpecialFolder]::ProgramFiles)
$prestageRoot = ''
$tamperRoot = Join-Path $env:RUNNER_TEMP ('bhg-owner-prestage-tamper-' + [Guid]::NewGuid().ToString('N'))
$markerPath = Join-Path $env:RUNNER_TEMP ('bhg-owner-prestage-must-not-execute-' + [Guid]::NewGuid().ToString('N') + '.marker')
$relativeFiles = @(
    'bundle-manifest.json',
    'BHG-GitHub-CI-Test.cer',
    'BHG-1.0.0.0-test-signed.msix',
    'service/bhg.exe',
    'install-bhg-owner-ceremony.ps1',
    'enable-bhg-protected-service.ps1',
    'SHA256SUMS.txt',
    'OWNER-WALKTHROUGH.md'
)
try {
    Push-Location -LiteralPath $bundleRoot
    try {
        $stageOutput = @(& ([ScriptBlock]::Create($prestageCommands)))
    }
    finally {
        Pop-Location
    }

    $stageLine = @($stageOutput | Where-Object { [string]$_ -like 'BHG_PRESTAGE_ROOT=*' })
    $certificateOutput = @($stageOutput | Where-Object { [string]$_ -like 'BHG_PRESTAGE_CERT_THUMBPRINT=*' })
    if ($stageLine.Count -ne 1 -or $certificateOutput.Count -ne 1 -or
        ([string]$certificateOutput[0]).Substring('BHG_PRESTAGE_CERT_THUMBPRINT='.Length) -ne $expectedCertificateThumbprint) {
        throw 'The summary pre-stage command did not return the protected path and exact certificate thumbprint.'
    }
    $prestageRoot = ([string]$stageLine[0]).Substring('BHG_PRESTAGE_ROOT='.Length)
    $expectedProgramFiles = [System.IO.Path]::GetFullPath($programFilesRoot).TrimEnd('\') + '\'
    $resolvedPrestageRoot = [System.IO.Path]::GetFullPath($prestageRoot)
    if (-not $resolvedPrestageRoot.StartsWith($expectedProgramFiles, [System.StringComparison]::OrdinalIgnoreCase) -or
        -not (Split-Path -Leaf $resolvedPrestageRoot).StartsWith('BHG-Owner-Ceremony-PreStage-', [System.StringComparison]::OrdinalIgnoreCase)) {
        throw 'The pre-stage command returned a path outside its unique Program Files staging namespace.'
    }
    $actualManifestSHA256 = (Get-FileHash -LiteralPath (Join-Path $prestageRoot 'bundle-manifest.json') -Algorithm SHA256).Hash.ToLowerInvariant()
    $actualInstallerSHA256 = (Get-FileHash -LiteralPath (Join-Path $prestageRoot 'install-bhg-owner-ceremony.ps1') -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($actualManifestSHA256 -ne $expectedManifestSHA256 -or $actualInstallerSHA256 -ne $expectedInstallerSHA256) {
        throw 'The protected staging result differs from the independent Actions summary hashes.'
    }
    $stageItem = Get-Item -LiteralPath $prestageRoot -Force
    if (($stageItem.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) {
        throw 'The protected staging root is a reparse point.'
    }
    $stageACL = Get-Acl -LiteralPath $prestageRoot
    $administratorsSID = [System.Security.Principal.SecurityIdentifier]::new('S-1-5-32-544')
    $systemSID = [System.Security.Principal.SecurityIdentifier]::new('S-1-5-18')
    $stageRules = @($stageACL.GetAccessRules($true, $true, [System.Security.Principal.SecurityIdentifier]))
    if (-not $stageACL.AreAccessRulesProtected -or
        $stageACL.GetOwner([System.Security.Principal.SecurityIdentifier]).Value -ne $administratorsSID.Value -or
        $stageRules.Count -ne 2 -or
        @($stageRules | Where-Object { $_.IdentityReference.Value -eq $administratorsSID.Value -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl }).Count -ne 1 -or
        @($stageRules | Where-Object { $_.IdentityReference.Value -eq $systemSID.Value -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl }).Count -ne 1) {
        throw 'The pre-stage ACL does not grant access only to Administrators and SYSTEM.'
    }
    foreach ($relativeFile in $relativeFiles) {
        $stagedPath = Join-Path $prestageRoot $relativeFile
        $stagedItem = Get-Item -LiteralPath $stagedPath -Force
        if (($stagedItem.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0) {
            throw "A staged bundle file is a reparse point: $relativeFile"
        }
        $fileACL = Get-Acl -LiteralPath $stagedPath
        $fileRules = @($fileACL.GetAccessRules($true, $true, [System.Security.Principal.SecurityIdentifier]))
        if (-not $fileACL.AreAccessRulesProtected -or
            $fileACL.GetOwner([System.Security.Principal.SecurityIdentifier]).Value -ne $administratorsSID.Value -or
            $fileRules.Count -ne 2 -or
            @($fileRules | Where-Object { $_.IdentityReference.Value -eq $administratorsSID.Value -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl }).Count -ne 1 -or
            @($fileRules | Where-Object { $_.IdentityReference.Value -eq $systemSID.Value -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl }).Count -ne 1) {
            throw "A staged bundle file is not protected by the expected ACL: $relativeFile"
        }
    }
    $serviceDirectory = Get-Item -LiteralPath (Join-Path $prestageRoot 'service') -Force
    $serviceACL = Get-Acl -LiteralPath $serviceDirectory.FullName
    $serviceRules = @($serviceACL.GetAccessRules($true, $true, [System.Security.Principal.SecurityIdentifier]))
    if (($serviceDirectory.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -ne 0 -or
        -not $serviceACL.AreAccessRulesProtected -or
        $serviceACL.GetOwner([System.Security.Principal.SecurityIdentifier]).Value -ne $administratorsSID.Value -or
        $serviceRules.Count -ne 2 -or
        @($serviceRules | Where-Object { $_.IdentityReference.Value -eq $administratorsSID.Value -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl }).Count -ne 1 -or
        @($serviceRules | Where-Object { $_.IdentityReference.Value -eq $systemSID.Value -and $_.AccessControlType -eq [System.Security.AccessControl.AccessControlType]::Allow -and [int]$_.FileSystemRights -eq [int][System.Security.AccessControl.FileSystemRights]::FullControl }).Count -ne 1) {
        throw 'The staged service directory is not protected by the expected ACL.'
    }
    Write-Output "Protected pre-stage hash and ACL checks passed: $prestageRoot"

    New-Item -ItemType Directory -Path $tamperRoot | Out-Null
    foreach ($relativeFile in $relativeFiles) {
        $sourcePath = Join-Path $bundleRoot $relativeFile
        $destinationPath = Join-Path $tamperRoot $relativeFile
        $destinationParent = [System.IO.Path]::GetDirectoryName($destinationPath)
        if (-not (Test-Path -LiteralPath $destinationParent -PathType Container)) {
            New-Item -ItemType Directory -Path $destinationParent | Out-Null
        }
        Copy-Item -LiteralPath $sourcePath -Destination $destinationPath
    }
    $markerLiteral = $markerPath.Replace("'", "''")
    [System.IO.File]::WriteAllText((Join-Path $tamperRoot 'install-bhg-owner-ceremony.ps1'), "[System.IO.File]::WriteAllText('$markerLiteral','executed')`n", [System.Text.UTF8Encoding]::new($false))

    $rejected = $false
    Push-Location -LiteralPath $tamperRoot
    try {
        try {
            & ([ScriptBlock]::Create($prestageCommands)) | Out-Null
        }
        catch {
            if ($_.Exception.Message -match 'Staged installer SHA-256 does not match the independent Actions summary') {
                $rejected = $true
            }
            else {
                throw
            }
        }
    }
    finally {
        Pop-Location
    }
    if (-not $rejected) { throw 'The pre-stage block did not reject the tampered installer against the independent summary hash.' }
    if (Test-Path -LiteralPath $markerPath) { throw 'The tampered helper ran before its staged hash was rejected.' }
    Write-Output 'Tampered pre-stage entrypoint was rejected before its marker code ran.'
}
finally {
    if (-not [string]::IsNullOrWhiteSpace($prestageRoot) -and (Test-Path -LiteralPath $prestageRoot)) {
        $resolvedProgramFiles = [System.IO.Path]::GetFullPath($programFilesRoot).TrimEnd('\') + '\'
        $resolvedRoot = [System.IO.Path]::GetFullPath($prestageRoot)
        if ($resolvedRoot.StartsWith($resolvedProgramFiles, [System.StringComparison]::OrdinalIgnoreCase) -and
            (Split-Path -Leaf $resolvedRoot).StartsWith('BHG-Owner-Ceremony-PreStage-', [System.StringComparison]::OrdinalIgnoreCase)) {
            Remove-Item -LiteralPath $resolvedRoot -Recurse -Force
        }
    }
    $resolvedRunnerTemp = [System.IO.Path]::GetFullPath($env:RUNNER_TEMP).TrimEnd('\') + '\'
    $resolvedTamperRoot = [System.IO.Path]::GetFullPath($tamperRoot)
    if ((Test-Path -LiteralPath $resolvedTamperRoot) -and
        $resolvedTamperRoot.StartsWith($resolvedRunnerTemp, [System.StringComparison]::OrdinalIgnoreCase) -and
        (Split-Path -Leaf $resolvedTamperRoot).StartsWith('bhg-owner-prestage-tamper-', [System.StringComparison]::OrdinalIgnoreCase)) {
        Remove-Item -LiteralPath $resolvedTamperRoot -Recurse -Force
    }
    $resolvedMarkerPath = [System.IO.Path]::GetFullPath($markerPath)
    if ((Test-Path -LiteralPath $resolvedMarkerPath) -and
        [System.IO.Path]::GetDirectoryName($resolvedMarkerPath).Equals([System.IO.Path]::GetFullPath($env:RUNNER_TEMP), [System.StringComparison]::OrdinalIgnoreCase) -and
        (Split-Path -Leaf $resolvedMarkerPath).StartsWith('bhg-owner-prestage-must-not-execute-', [System.StringComparison]::OrdinalIgnoreCase)) {
        Remove-Item -LiteralPath $resolvedMarkerPath -Force
    }
}
