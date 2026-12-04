$ErrorActionPreference = 'Stop'

$repoRoot = Split-Path -Parent $PSScriptRoot
$packageName = 'BHG.WindowsIsolationProbe.' + [Guid]::NewGuid().ToString('N').Substring(0, 8)
$publisher = 'CN=BHG Windows Isolation Probe'
$packageRoot = Join-Path $env:TEMP ('bhg-isolation-package-' + [Guid]::NewGuid().ToString('N'))
$assetRoot = Join-Path $packageRoot 'Assets'
$manifestPath = Join-Path $packageRoot 'AppxManifest.xml'
$registeredPackage = $null
$oldProbePFN = $env:BHG_ISOLATION_PROBE_PFN
$oldProbeAUMID = $env:BHG_ISOLATION_PROBE_AUMID
$oldPackagedUIAUMID = $env:BHG_PACKAGED_UI_AUMID

Add-Type -AssemblyName System.Drawing

function New-ProbeLogo {
    param(
        [Parameter(Mandatory = $true)][string]$Path,
        [Parameter(Mandatory = $true)][int]$Size
    )

    $bitmap = [System.Drawing.Bitmap]::new($Size, $Size)
    try {
        $graphics = [System.Drawing.Graphics]::FromImage($bitmap)
        try {
            $graphics.Clear([System.Drawing.Color]::FromArgb(13, 28, 25))
            $bitmap.Save($Path, [System.Drawing.Imaging.ImageFormat]::Png)
        }
        finally {
            $graphics.Dispose()
        }
    }
    finally {
        $bitmap.Dispose()
    }
}

try {
    New-Item -ItemType Directory -Path $assetRoot -Force | Out-Null
    New-ProbeLogo -Path (Join-Path $assetRoot 'StoreLogo.png') -Size 50
    New-ProbeLogo -Path (Join-Path $assetRoot 'Square150x150Logo.png') -Size 150
    New-ProbeLogo -Path (Join-Path $assetRoot 'Square44x44Logo.png') -Size 44

    $manifest = @"
<?xml version="1.0" encoding="utf-8"?>
<Package xmlns="http://schemas.microsoft.com/appx/manifest/foundation/windows10" xmlns:uap="http://schemas.microsoft.com/appx/manifest/uap/windows10" xmlns:uap10="http://schemas.microsoft.com/appx/manifest/uap/windows10/10" IgnorableNamespaces="uap uap10">
  <Identity Name="$packageName" Publisher="$publisher" Version="1.0.0.0" ProcessorArchitecture="x64" />
  <Properties>
    <DisplayName>BHG Windows Isolation Probe</DisplayName>
    <PublisherDisplayName>BHG Test Harness</PublisherDisplayName>
    <Logo>Assets\StoreLogo.png</Logo>
  </Properties>
  <Dependencies>
    <TargetDeviceFamily Name="Windows.Desktop" MinVersion="10.0.19041.0" MaxVersionTested="10.0.26200.0" />
  </Dependencies>
  <Resources>
    <Resource Language="en-us" />
  </Resources>
  <Applications>
    <Application Id="App" Executable="BHG.WindowsIsolationProbe.exe" EntryPoint="windows.partialTrustApplication" uap10:SupportsMultipleInstances="true">
      <uap:VisualElements DisplayName="BHG Windows Isolation Probe" Description="Synthetic package identity and IPC qualification probe" BackgroundColor="#0D1C19" Square150x150Logo="Assets\Square150x150Logo.png" Square44x44Logo="Assets\Square44x44Logo.png" />
    </Application>
    <Application Id="Host" Executable="BHG.AppHost.exe" EntryPoint="windows.partialTrustApplication" uap10:SupportsMultipleInstances="true">
      <uap:VisualElements DisplayName="BHG Packaged UI Acceptance" Description="Synthetic AppContainer UI bridge acceptance harness" BackgroundColor="#0D1C19" Square150x150Logo="Assets\Square150x150Logo.png" Square44x44Logo="Assets\Square44x44Logo.png" />
    </Application>
  </Applications>
  <Capabilities />
</Package>
"@
    [System.IO.File]::WriteAllText($manifestPath, $manifest, [System.Text.UTF8Encoding]::new($false))

    $probePath = Join-Path $packageRoot 'BHG.WindowsIsolationProbe.exe'
    Push-Location $repoRoot
    try {
        & go build -trimpath -o $probePath ./internal/platform/windowsisolation/testdata/packagedprobe
        if ($LASTEXITCODE -ne 0) {
            throw "Go failed to build the synthetic package probe (exit $LASTEXITCODE)."
        }
    }
    finally {
        Pop-Location
    }

    $appHostProject = Join-Path $repoRoot 'packaging\windows\BHG.AppHost\BHG.AppHost.csproj'
    & dotnet restore $appHostProject --runtime win-x64 --locked-mode
    if ($LASTEXITCODE -ne 0) {
        throw "The packaged UI host dependency restore failed (exit $LASTEXITCODE)."
    }
    & dotnet build $appHostProject --configuration Debug --runtime win-x64 --no-restore --output $packageRoot
    if ($LASTEXITCODE -ne 0) {
        throw "The packaged UI host build failed (exit $LASTEXITCODE)."
    }

    $null = Add-AppxPackage -Register -Path $manifestPath
    $registeredPackage = Get-AppxPackage -Name $packageName | Select-Object -First 1
    if ($null -eq $registeredPackage) {
        throw 'Windows did not return the registered synthetic package identity.'
    }

    $env:BHG_ISOLATION_PROBE_PFN = $registeredPackage.PackageFamilyName
    $env:BHG_ISOLATION_PROBE_AUMID = $registeredPackage.PackageFamilyName + '!App'
    $env:BHG_PACKAGED_UI_AUMID = $registeredPackage.PackageFamilyName + '!Host'
    Push-Location $repoRoot
    try {
        & go test -tags=windowsisolationintegration ./internal/platform/windowsisolation -run '^TestInstalledPackage' -count=1 -v
        if ($LASTEXITCODE -ne 0) {
            throw "Packaged AppContainer IPC integration test failed (exit $LASTEXITCODE)."
        }

    & go test -tags=windowsisolationintegration ./cmd/bhg -run '^TestPackagedProductRuntimeServesAPIAfterExactProcessVerification$' -count=1 -v
    if ($LASTEXITCODE -ne 0) {
        throw "Packaged BHG application-runtime integration test failed (exit $LASTEXITCODE)."
    }

    & go test -tags=windowsisolationintegration ./cmd/bhg -run '^TestInstalledPackagedUIUsesVerifiedBrokerPipe$' -count=1 -v
    if ($LASTEXITCODE -ne 0) {
        throw "Packaged BHG WebView2 UI bridge integration test failed (exit $LASTEXITCODE)."
    }
    }
    finally {
        Pop-Location
    }
}
finally {
    if ($null -ne $registeredPackage) {
        $installed = Get-AppxPackage -Name $packageName | Where-Object { $_.PackageFamilyName -eq $registeredPackage.PackageFamilyName } | Select-Object -First 1
        if ($null -ne $installed) {
            Remove-AppxPackage -Package $installed.PackageFullName
        }

        $packageDataRoot = Join-Path $env:LOCALAPPDATA 'Packages'
        $packageDataPath = Join-Path $packageDataRoot $registeredPackage.PackageFamilyName
        $resolvedDataRoot = (Resolve-Path -LiteralPath $packageDataRoot).Path.TrimEnd('\') + '\'
        if ($packageDataPath.StartsWith($resolvedDataRoot, [System.StringComparison]::OrdinalIgnoreCase) -and (Test-Path -LiteralPath $packageDataPath)) {
            Remove-Item -LiteralPath $packageDataPath -Recurse -Force
        }
    }

    if ($null -eq $oldProbePFN) {
        Remove-Item Env:BHG_ISOLATION_PROBE_PFN -ErrorAction SilentlyContinue
    }
    else {
        $env:BHG_ISOLATION_PROBE_PFN = $oldProbePFN
    }
    if ($null -eq $oldProbeAUMID) {
        Remove-Item Env:BHG_ISOLATION_PROBE_AUMID -ErrorAction SilentlyContinue
    }
    else {
        $env:BHG_ISOLATION_PROBE_AUMID = $oldProbeAUMID
    }
    if ($null -eq $oldPackagedUIAUMID) {
        Remove-Item Env:BHG_PACKAGED_UI_AUMID -ErrorAction SilentlyContinue
    }
    else {
        $env:BHG_PACKAGED_UI_AUMID = $oldPackagedUIAUMID
    }

    if (Test-Path -LiteralPath $packageRoot) {
        Remove-Item -LiteralPath $packageRoot -Recurse -Force
    }
}
