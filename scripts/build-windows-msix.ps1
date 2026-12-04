[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [ValidatePattern('^CN=[^<>"\r\n]+$')]
    [string]$Publisher,

    [ValidatePattern('^\d+\.\d+\.\d+\.\d+$')]
    [string]$PackageVersion = '1.0.0.0',

    [ValidatePattern('^10\.0\.\d+\.\d+$')]
    [string]$WindowsSdkVersion = '10.0.26100.0',

    [string]$SqlCipherPrefix = $env:BHG_SQLCIPHER_PREFIX,

    [string]$SqlCipherUcrt64Root = $env:BHG_SQLCIPHER_UCRT64_ROOT,

    [string]$SqlCipherSourceDirectory = $env:BHG_SQLCIPHER_SOURCE,

    [AllowEmptyString()]
    [string]$SyftPath = $env:BHG_SYFT_PATH,

    [AllowEmptyString()]
    [string]$SyftArchivePath = $env:BHG_SYFT_ARCHIVE,

    [switch]$ProductAcceptance,

    [switch]$RequireCombinedSuiteAuthorization,

    [string]$CombinedSuiteSummaryPath,

    [string]$ExpectedCombinedSuiteRevision,

    [string]$OutputDirectory
)

$ErrorActionPreference = 'Stop'
$repoRoot = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).Path
$buildEnvironmentPath = Join-Path $PSScriptRoot 'BhgBuildEnvironment.ps1'
. $buildEnvironmentPath

if ($Publisher -eq 'CN=BHG Private Local Candidate' -and -not $RequireCombinedSuiteAuthorization) {
    throw 'Private Local Candidate packages require an exact passing combined-suite summary for the same revision.'
}

if ($RequireCombinedSuiteAuthorization) {
    if ([string]::IsNullOrWhiteSpace($CombinedSuiteSummaryPath) -or
        [string]::IsNullOrWhiteSpace($ExpectedCombinedSuiteRevision) -or
        $ExpectedCombinedSuiteRevision -notmatch '^[0-9a-f]{40}$') {
        throw 'Combined-suite authorization requires a summary path and full 40-character expected revision.'
    }
    $previousErrorActionPreference = $ErrorActionPreference
    try {
        $ErrorActionPreference = 'Continue'
        $currentRevision = (& git -C $repoRoot rev-parse HEAD).Trim()
        $revisionExitCode = $LASTEXITCODE
        if ($revisionExitCode -ne 0 -or $currentRevision -ne $ExpectedCombinedSuiteRevision) {
            throw "Combined-suite revision $ExpectedCombinedSuiteRevision does not match package source HEAD $currentRevision."
        }
        $sourceStatus = @(git -C $repoRoot status --porcelain=v1 --untracked-files=all)
        if ($LASTEXITCODE -ne 0 -or $sourceStatus.Count -ne 0) {
            throw 'Combined-suite-authorized package source must be clean.'
        }
        if (-not (Test-Path -LiteralPath $CombinedSuiteSummaryPath -PathType Leaf)) {
            throw "Combined suite summary is missing: $CombinedSuiteSummaryPath"
        }
        $pythonCommand = Get-Command -Name 'python.exe' -ErrorAction SilentlyContinue
        if ($null -eq $pythonCommand) {
            throw 'Python is required to verify combined-suite package authorization.'
        }
        $summaryVerifier = Join-Path $PSScriptRoot 'verify_combined_suite_authorization.py'
        $summaryVerifierExitCode = 127
        & python.exe $summaryVerifier --summary $CombinedSuiteSummaryPath --expected-revision $ExpectedCombinedSuiteRevision
        $summaryVerifierExitCode = $LASTEXITCODE
    }
    finally {
        $ErrorActionPreference = $previousErrorActionPreference
    }
    if ($summaryVerifierExitCode -ne 0) {
        throw "Combined suite did not authorize packaging (verifier exit $summaryVerifierExitCode)."
    }
}
elseif (-not [string]::IsNullOrWhiteSpace($CombinedSuiteSummaryPath) -or
    -not [string]::IsNullOrWhiteSpace($ExpectedCombinedSuiteRevision)) {
    throw 'Pass the combined-suite summary and expected revision only with -RequireCombinedSuiteAuthorization.'
}

$buildScope = $null
$buildExitCode = 0
$worktreeAdded = $false
$workRoot = $null
$sourceRoot = $null

$versionParts = $PackageVersion.Split('.') | ForEach-Object { [int]$_ }
if ($versionParts.Count -ne 4 -or ($versionParts | Where-Object { $_ -gt 65535 }).Count -gt 0) {
    throw 'PackageVersion must contain four numeric parts from 0 through 65535.'
}

$makeAppxPath = Join-Path ${env:ProgramFiles(x86)} "Windows Kits\10\bin\$WindowsSdkVersion\x64\MakeAppx.exe"
if (-not (Test-Path -LiteralPath $makeAppxPath -PathType Leaf)) {
    throw "Windows SDK $WindowsSdkVersion MakeAppx.exe for x64 is required to build the MSIX package."
}
$makeAppx = Get-Item -LiteralPath $makeAppxPath

if ([string]::IsNullOrWhiteSpace($SqlCipherPrefix)) {
    throw 'The product MSIX requires the pinned SQLCipher 4.20.0 prefix. Pass -SqlCipherPrefix or set BHG_SQLCIPHER_PREFIX.'
}
if ([string]::IsNullOrWhiteSpace($SqlCipherUcrt64Root)) {
    throw 'The product MSIX requires the matching MSYS2 UCRT64 toolchain root. Pass -SqlCipherUcrt64Root or set BHG_SQLCIPHER_UCRT64_ROOT.'
}
if ([string]::IsNullOrWhiteSpace($SqlCipherSourceDirectory)) {
    throw 'The product MSIX requires the checked out SQLCipher v4.20.0 source used for its static library. Pass -SqlCipherSourceDirectory or set BHG_SQLCIPHER_SOURCE.'
}
if ([string]::IsNullOrWhiteSpace($SyftPath) -ne [string]::IsNullOrWhiteSpace($SyftArchivePath)) {
    throw 'Private MSIX inventory requires both the pinned Syft executable and its verified release archive.'
}
$sqlCipherPrefixRoot = [System.IO.Path]::GetFullPath($SqlCipherPrefix)
$sqlCipherUcrt64Root = [System.IO.Path]::GetFullPath($SqlCipherUcrt64Root)
$sqlCipherSourceRoot = [System.IO.Path]::GetFullPath($SqlCipherSourceDirectory)
$sqlCipherGcc = Join-Path $sqlCipherUcrt64Root 'bin\gcc.exe'
$sqlCipherObjdump = Join-Path $sqlCipherUcrt64Root 'bin\objdump.exe'
$sqlCipherHeader = Join-Path $sqlCipherPrefixRoot 'include\sqlite3.h'
$sqlCipherStaticLibrary = Join-Path $sqlCipherPrefixRoot 'lib\libsqlite3.a'
$openSslImportLibrary = Join-Path $sqlCipherUcrt64Root 'lib\libcrypto.dll.a'
$openSslRuntime = Join-Path $sqlCipherUcrt64Root 'bin\libcrypto-3-x64.dll'
foreach ($dependency in @($sqlCipherGcc, $sqlCipherObjdump, $sqlCipherHeader, $sqlCipherStaticLibrary, $openSslImportLibrary, $openSslRuntime)) {
    if (-not (Test-Path -LiteralPath $dependency -PathType Leaf)) {
        throw "Pinned SQLCipher product packaging dependency is missing: $dependency. Refusing to build an unencrypted fallback package."
    }
}
$sqlCipherPinPath = Join-Path $repoRoot 'storage-spikes\sqlcipher-4.20.0\source-pin.json'
$sqlCipherPin = Get-Content -LiteralPath $sqlCipherPinPath -Raw -Encoding utf8 | ConvertFrom-Json
if ($sqlCipherPin.release_tag -ne 'v4.20.0' -or $sqlCipherPin.peeled_source_commit -ne '355d4db92d3404e71faa8088d071a71d767807f4') {
    throw 'The committed SQLCipher source pin is not the reviewed v4.20.0 pin.'
}
if ($sqlCipherPrefixRoot -match '\s' -or $sqlCipherUcrt64Root -match '\s' -or $sqlCipherSourceRoot -match '\s') {
    throw 'The MSYS2 CGo toolchain paths cannot contain whitespace; use a short path without spaces.'
}
$sqlCipherTagObject = (& git -C $sqlCipherSourceRoot rev-parse 'refs/tags/v4.20.0').Trim()
if ($LASTEXITCODE -ne 0) {
    throw 'The SQLCipher source directory is missing the fetched v4.20.0 annotated tag.'
}
$sqlCipherSourceCommit = (& git -C $sqlCipherSourceRoot rev-parse 'refs/tags/v4.20.0^{}').Trim()
if ($LASTEXITCODE -ne 0 -or $sqlCipherTagObject -ne $sqlCipherPin.annotated_tag_object -or $sqlCipherSourceCommit -ne $sqlCipherPin.peeled_source_commit) {
    throw 'The SQLCipher source directory tag object or peeled commit differs from source-pin.json.'
}
$sqlCipherCheckedOutCommit = (& git -C $sqlCipherSourceRoot rev-parse HEAD).Trim()
if ($LASTEXITCODE -ne 0 -or $sqlCipherCheckedOutCommit -ne $sqlCipherSourceCommit) {
    throw 'The checked out SQLCipher source is not at the pinned v4.20.0 commit.'
}
$sqlCipherTrackedChanges = & git -C $sqlCipherSourceRoot status --porcelain --untracked-files=no
if ($LASTEXITCODE -ne 0 -or $sqlCipherTrackedChanges) {
    throw 'The pinned SQLCipher source has tracked modifications; refusing to package an unverified library.'
}
$sourceBuiltLibrary = Join-Path $sqlCipherSourceRoot 'libsqlite3.a'
$sourceBuiltHeader = Join-Path $sqlCipherSourceRoot 'sqlite3.h'
$sourceBuildConfig = Join-Path $sqlCipherSourceRoot 'config.log'
if (-not (Test-Path -LiteralPath $sourceBuiltLibrary -PathType Leaf) -or
    -not (Test-Path -LiteralPath $sourceBuiltHeader -PathType Leaf) -or
    -not (Test-Path -LiteralPath $sourceBuildConfig -PathType Leaf)) {
    throw 'The pinned SQLCipher source is missing the build log, static library, or generated header used by the package.'
}
$sourceBuildConfigText = Get-Content -LiteralPath $sourceBuildConfig -Raw -Encoding utf8
foreach ($requiredConfiguration in @('--with-tempstore=always', '--enable-static', '--disable-shared', '-DSQLITE_HAS_CODEC', '-DSQLITE_EXTRA_INIT=sqlcipher_extra_init', '-DSQLITE_EXTRA_SHUTDOWN=sqlcipher_extra_shutdown')) {
    if ($sourceBuildConfigText -notlike "*$requiredConfiguration*") {
        throw "Pinned SQLCipher build log is missing required configuration '$requiredConfiguration'."
    }
}
$sqlCipherHeaderDigest = (Get-FileHash -LiteralPath $sqlCipherHeader -Algorithm SHA256).Hash.ToLowerInvariant()
$sqlCipherLibraryDigest = (Get-FileHash -LiteralPath $sqlCipherStaticLibrary -Algorithm SHA256).Hash.ToLowerInvariant()
if ((Get-FileHash -LiteralPath $sourceBuiltHeader -Algorithm SHA256).Hash.ToLowerInvariant() -ne $sqlCipherHeaderDigest -or
    (Get-FileHash -LiteralPath $sourceBuiltLibrary -Algorithm SHA256).Hash.ToLowerInvariant() -ne $sqlCipherLibraryDigest) {
    throw 'The SQLCipher prefix header/library do not match the artifacts built from the verified pinned source tree.'
}

try {
    $buildScope = Enter-BhgBuildScope -JobName 'build-windows-msix' -ExpectedCUseGiB 4 -OutputDirectory $OutputDirectory
    if ($buildScope.Mode -eq 'local') {
        $outputRoot = $buildScope.OutputDirectory
        $unpacked = $buildScope.UnpackedDirectory
    }
    else {
        if (-not $OutputDirectory) {
            $OutputDirectory = Join-Path $env:TEMP ('BHG-MSIX-' + [Guid]::NewGuid().ToString('N'))
        }
        $outputRoot = [System.IO.Path]::GetFullPath($OutputDirectory)
    }
    if (Test-Path -LiteralPath $outputRoot) {
        throw "Output directory already exists; refusing to overwrite it: $outputRoot"
    }
    if ($buildScope.Mode -eq 'local' -and -not $outputRoot.StartsWith($buildScope.Settings.BuildRoot + '\', [System.StringComparison]::OrdinalIgnoreCase)) {
        throw 'Local package output must remain inside the private BHG build root.'
    }

    $workRoot = Join-Path $env:TEMP ('bhg-msix-work-' + [Guid]::NewGuid().ToString('N'))
    $sourceRoot = Join-Path $workRoot 'source'
    if ($buildScope.Mode -eq 'ci') {
        $unpacked = Join-Path $workRoot 'unpacked'
    }
    if ($outputRoot.StartsWith([System.IO.Path]::GetFullPath($workRoot).TrimEnd('\') + '\', [System.StringComparison]::OrdinalIgnoreCase)) {
        throw 'OutputDirectory must remain outside the temporary build workspace.'
    }

    $versionParts = $PackageVersion.Split('.') | ForEach-Object { [int]$_ }
    if ($versionParts.Count -ne 4 -or ($versionParts | Where-Object { $_ -gt 65535 }).Count -gt 0) {
        throw 'PackageVersion must contain four numeric parts from 0 through 65535.'
    }

    $makeAppxPath = Join-Path ${env:ProgramFiles(x86)} "Windows Kits\10\bin\$WindowsSdkVersion\x64\MakeAppx.exe"
    if (-not (Test-Path -LiteralPath $makeAppxPath -PathType Leaf)) {
        throw "Windows SDK $WindowsSdkVersion MakeAppx.exe for x64 is required to build the MSIX package."
    }
    $makeAppx = Get-Item -LiteralPath $makeAppxPath

    New-Item -ItemType Directory -Path $workRoot | Out-Null
    $previousErrorActionPreference = $ErrorActionPreference
    try {
        # Windows PowerShell 5.1 treats native stderr as an error record even
        # when it is captured. Git writes normal worktree progress to stderr.
        $ErrorActionPreference = 'Continue'
        $worktreeAddOutput = & git -C $repoRoot worktree add --detach $sourceRoot HEAD 2>&1
        $worktreeAddExitCode = $LASTEXITCODE
    }
    finally {
        $ErrorActionPreference = $previousErrorActionPreference
    }
    if ($worktreeAddExitCode -ne 0) {
        $details = ($worktreeAddOutput | Select-Object -Last 20 | Out-String).Trim()
        throw "Could not create an isolated source worktree for HEAD (exit code $worktreeAddExitCode).`n$details"
    }
    $worktreeAdded = $true
    $hostProject = Join-Path $sourceRoot 'packaging\windows\BHG.AppHost\BHG.AppHost.csproj'
    $manifestTemplate = Join-Path $sourceRoot 'packaging\windows\Package.appxmanifest.template'
    $logoSource = Join-Path $sourceRoot 'assets\brand\seasons\bhg-classic.png'
    $staging = Join-Path $workRoot 'package'
    New-Item -ItemType Directory -Path $staging | Out-Null
	New-Item -ItemType Directory -Path (Join-Path $staging 'Assets') | Out-Null

    Push-Location $sourceRoot
    $previousNpmErrorActionPreference = $ErrorActionPreference
    try {
        # Windows PowerShell 5.1 can promote native stderr to a terminating
        # error even when npm exits successfully (Vite's reporter uses stderr).
        # Capture the native exit codes explicitly and restore the caller's
        # preference before continuing with package verification.
        $ErrorActionPreference = 'Continue'
        & npm.cmd ci
        $npmInstallExitCode = $LASTEXITCODE
        if ($npmInstallExitCode -ne 0) {
            throw "Frontend dependency install failed with exit code $npmInstallExitCode."
        }
        & npm.cmd run build
        $npmBuildExitCode = $LASTEXITCODE
        if ($npmBuildExitCode -ne 0) {
            throw "Embedded frontend build failed with exit code $npmBuildExitCode."
        }
        $embeddedAssetStatus = & git -C $sourceRoot status --porcelain=v1 --untracked-files=all -- internal/experience/ui/static
        if ($LASTEXITCODE -ne 0) {
            throw 'Could not verify the committed embedded frontend assets after the frontend build.'
        }
        if ($embeddedAssetStatus) {
            throw 'The embedded frontend build changed tracked or untracked static assets. Rebuild and commit the assets before packaging so the broker records a clean source revision.'
        }
    }
    finally {
        $ErrorActionPreference = $previousNpmErrorActionPreference
        Pop-Location
    }

    $hostConfiguration = if ($ProductAcceptance) { 'Debug' } else { 'Release' }
    & dotnet restore $hostProject --runtime win-x64 --locked-mode
    if ($LASTEXITCODE -ne 0) {
        throw "WebView2 host restore failed with exit code $LASTEXITCODE."
    }
    & dotnet publish $hostProject --configuration $hostConfiguration --runtime win-x64 --self-contained true --no-restore --output $staging -p:DebugType=None -p:DebugSymbols=false -p:UseSharedCompilation=false
    if ($LASTEXITCODE -ne 0) {
        throw "Self-contained WebView2 host publish failed with exit code $LASTEXITCODE."
    }

    $brokerPath = Join-Path $staging 'bhg.exe'
    $previousCgoEnvironment = @{
        CGO_ENABLED = $env:CGO_ENABLED
        GOOS = $env:GOOS
        GOARCH = $env:GOARCH
        CC = $env:CC
        CGO_CFLAGS = $env:CGO_CFLAGS
        CGO_LDFLAGS = $env:CGO_LDFLAGS
        PATH = $env:PATH
    }
    Push-Location $sourceRoot
    try {
        $env:CGO_ENABLED = '1'
        $env:GOOS = 'windows'
        $env:GOARCH = 'amd64'
        $env:CC = $sqlCipherGcc
        $env:CGO_CFLAGS = "-DSQLITE_HAS_CODEC -I$($sqlCipherPrefixRoot.Replace('\', '/'))/include"
        $env:CGO_LDFLAGS = "-L$($sqlCipherPrefixRoot.Replace('\', '/'))/lib -L$($sqlCipherUcrt64Root.Replace('\', '/'))/lib -lsqlite3 -l:libcrypto.dll.a -lws2_32 -lbcrypt -lcrypt32"
        $env:PATH = (Join-Path $sqlCipherUcrt64Root 'bin') + ';' + $previousCgoEnvironment.PATH

        & go test -tags=bhg_sqlcipher -count=1 ./storage/sqlcipher ./internal/platform/windowsprotectedstore ./internal/storage/privatepersonal ./internal/experience/api ./cmd/bhg
        if ($LASTEXITCODE -ne 0) {
            throw "Pinned SQLCipher 4.20.0 product engine tests failed with exit code $LASTEXITCODE."
        }

        $goBuildArguments = @('build', '-trimpath', '-buildvcs=true', '-tags=bhg_sqlcipher')
        if ($ProductAcceptance) {
            $goBuildArguments[-1] = '-tags=bhg_sqlcipher,bhgproductacceptance'
        }
        $goBuildArguments += @('-o', $brokerPath, './cmd/bhg')
        & go @goBuildArguments
        if ($LASTEXITCODE -ne 0) {
            throw "BHG broker build failed with exit code $LASTEXITCODE."
        }
    }
    finally {
        Pop-Location
        $env:CGO_ENABLED = $previousCgoEnvironment.CGO_ENABLED
        $env:GOOS = $previousCgoEnvironment.GOOS
        $env:GOARCH = $previousCgoEnvironment.GOARCH
        $env:CC = $previousCgoEnvironment.CC
        $env:CGO_CFLAGS = $previousCgoEnvironment.CGO_CFLAGS
        $env:CGO_LDFLAGS = $previousCgoEnvironment.CGO_LDFLAGS
        $env:PATH = $previousCgoEnvironment.PATH
    }

    Copy-Item -LiteralPath $openSslRuntime -Destination (Join-Path $staging 'libcrypto-3-x64.dll')
    $importTable = & $sqlCipherObjdump -p $brokerPath 2>&1 | Out-String
    if ($LASTEXITCODE -ne 0) {
        throw "Could not inspect the SQLCipher-enabled broker native imports (exit code $LASTEXITCODE)."
    }
    if ($importTable -notmatch '(?im)DLL Name:\s*libcrypto-3-x64\.dll') {
        throw 'The broker does not import the pinned OpenSSL runtime required by SQLCipher; refusing to package it.'
    }
    if ($importTable -match '(?im)DLL Name:\s*[^\r\n]*sqlite3[^\r\n]*\.dll') {
        throw 'The broker unexpectedly depends on a dynamic SQLite/SQLCipher DLL instead of the pinned static library.'
    }
    $brokerDigest = (Get-FileHash -LiteralPath $brokerPath -Algorithm SHA256).Hash.ToLowerInvariant()
    $openSslDigest = (Get-FileHash -LiteralPath $openSslRuntime -Algorithm SHA256).Hash.ToLowerInvariant()
    $goVersion = (& go version).Trim()
    $compilerVersion = (& $sqlCipherGcc --version | Select-Object -First 1).Trim()
    $buildManifest = [ordered]@{
        schema_version = 1
        repository_commit = (& git -C $sourceRoot rev-parse HEAD).Trim()
        product = 'BHG'
        package_version = $PackageVersion
        build_kind = if ($ProductAcceptance) { 'product-acceptance-only' } else { 'private-product' }
        go_build_tags = if ($ProductAcceptance) { @('bhg_sqlcipher', 'bhgproductacceptance') } else { @('bhg_sqlcipher') }
        go_toolchain = $goVersion
        c_compiler = $compilerVersion
        protected_store_opener = 'internal/platform/windowsprotectedstore.OpenProtectedStore'
        sqlcipher_release = $sqlCipherPin.release_tag
        sqlcipher_annotated_tag_object = $sqlCipherTagObject
        sqlcipher_source_commit = $sqlCipherSourceCommit
        sqlcipher_build_options = @('--with-tempstore=always', '--enable-static', '--disable-shared', 'SQLITE_HAS_CODEC', 'SQLITE_EXTRA_INIT=sqlcipher_extra_init', 'SQLITE_EXTRA_SHUTDOWN=sqlcipher_extra_shutdown')
        sqlcipher_runtime_test = 'passed'
        sqlcipher_header_sha256 = $sqlCipherHeaderDigest
        sqlcipher_static_library_sha256 = $sqlCipherLibraryDigest
        openssl_runtime = 'libcrypto-3-x64.dll'
        openssl_runtime_sha256 = $openSslDigest
        broker = 'bhg.exe'
        broker_sha256 = $brokerDigest
    }
    $buildManifestPath = Join-Path $staging 'bhg-build-manifest.json'
    $buildManifest | ConvertTo-Json -Depth 5 | Set-Content -LiteralPath $buildManifestPath -Encoding utf8

    Add-Type -AssemblyName System.Drawing
    $sourceImage = [System.Drawing.Bitmap]::new($logoSource)
    try {
        foreach ($size in @(50, 150, 44)) {
            $fileName = switch ($size) {
                50 { 'StoreLogo.png' }
                150 { 'Square150x150Logo.png' }
                44 { 'Square44x44Logo.png' }
            }
            $bitmap = [System.Drawing.Bitmap]::new($size, $size, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
            try {
                $graphics = [System.Drawing.Graphics]::FromImage($bitmap)
                try {
                    $graphics.InterpolationMode = [System.Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic
                    $graphics.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::HighQuality
                    $graphics.PixelOffsetMode = [System.Drawing.Drawing2D.PixelOffsetMode]::HighQuality
                    $graphics.DrawImage($sourceImage, 0, 0, $size, $size)
                    $bitmap.Save((Join-Path (Join-Path $staging 'Assets') $fileName), [System.Drawing.Imaging.ImageFormat]::Png)
                }
                finally {
                    $graphics.Dispose()
                }
            }
            finally {
                $bitmap.Dispose()
            }
        }
    }
    finally {
        $sourceImage.Dispose()
    }

    $publisherXml = [System.Security.SecurityElement]::Escape($Publisher)
    $manifest = Get-Content -LiteralPath $manifestTemplate -Raw -Encoding utf8
    $manifest = $manifest.Replace('@@PACKAGE_NAME@@', 'DarthCeltic.BHG').Replace('@@PACKAGE_PUBLISHER@@', $publisherXml).Replace('@@PACKAGE_VERSION@@', $PackageVersion)
    $manifestPath = Join-Path $staging 'AppxManifest.xml'
    [System.IO.File]::WriteAllText($manifestPath, $manifest, [System.Text.UTF8Encoding]::new($false))
    $manifestXml = [xml](Get-Content -LiteralPath $manifestPath -Raw -Encoding utf8)
    $manifestNamespaces = [System.Xml.XmlNamespaceManager]::new($manifestXml.NameTable)
    $manifestNamespaces.AddNamespace('rescap', 'http://schemas.microsoft.com/appx/manifest/foundation/windows10/restrictedcapabilities')
    $serviceExtensions = $manifestXml.SelectNodes('//*[local-name()="Extension" and @Category="windows.service"]')
    $serviceDeclarations = $manifestXml.SelectNodes('//*[local-name()="Service" and namespace-uri()="http://schemas.microsoft.com/appx/manifest/desktop/windows10/6"]')
    if ($serviceExtensions.Count -ne 0 -or $serviceDeclarations.Count -ne 0) {
        throw 'The BHG MSIX must not register a packaged service; the restricted LocalService boundary requires separate service installation.'
    }
    if ($manifestXml.SelectNodes('//rescap:Capability[@Name="packagedServices" or @Name="localSystemServices"]', $manifestNamespaces).Count -ne 0) {
        throw 'The BHG MSIX must not request packaged-service capabilities.'
    }

    New-Item -ItemType Directory -Path $outputRoot | Out-Null
    $msixPath = Join-Path $outputRoot "BHG-$PackageVersion-unsigned.msix"
    $packOutput = & $makeAppx.FullName pack /d $staging /p $msixPath /o /h SHA256 2>&1
    if ($LASTEXITCODE -ne 0) {
		$details = ($packOutput | Select-Object -Last 20 | Out-String).Trim()
		throw "MakeAppx package build failed with exit code $LASTEXITCODE.`n$details"
    }

    $unpackOutput = & $makeAppx.FullName unpack /p $msixPath /d $unpacked 2>&1
    if ($LASTEXITCODE -ne 0) {
		$details = ($unpackOutput | Select-Object -Last 20 | Out-String).Trim()
		throw "MakeAppx package readback failed with exit code $LASTEXITCODE.`n$details"
    }
    foreach ($requiredFile in @('AppxManifest.xml', 'bhg.exe', 'BHG.AppHost.exe', 'libcrypto-3-x64.dll', 'bhg-build-manifest.json', 'Assets\StoreLogo.png')) {
        if (-not (Test-Path -LiteralPath (Join-Path $unpacked $requiredFile) -PathType Leaf)) {
            throw "Built MSIX is missing required package entry '$requiredFile'."
        }
    }
    $unpackedBrokerDigest = (Get-FileHash -LiteralPath (Join-Path $unpacked 'bhg.exe') -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($unpackedBrokerDigest -ne $brokerDigest) {
        throw 'Unpacked MSIX broker hash differs from the SQLCipher-enabled executable that was built.'
    }
    $unpackedOpenSslDigest = (Get-FileHash -LiteralPath (Join-Path $unpacked 'libcrypto-3-x64.dll') -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($unpackedOpenSslDigest -ne $openSslDigest) {
        throw 'Unpacked MSIX OpenSSL runtime hash differs from the DLL selected for the SQLCipher-enabled broker.'
    }
    $unpackedManifest = Get-Content -LiteralPath (Join-Path $unpacked 'bhg-build-manifest.json') -Raw -Encoding utf8 | ConvertFrom-Json
    if ($unpackedManifest.broker_sha256 -ne $brokerDigest -or
        $unpackedManifest.openssl_runtime_sha256 -ne $openSslDigest -or
        $unpackedManifest.sqlcipher_release -ne 'v4.20.0' -or
        'bhg_sqlcipher' -notin $unpackedManifest.go_build_tags) {
        throw 'Unpacked package build manifest does not identify the exact SQLCipher-enabled broker.'
    }
    $debugSymbol = Get-ChildItem -LiteralPath $unpacked -Filter '*.pdb' -Recurse -File | Select-Object -First 1
    if ($null -ne $debugSymbol) {
        throw "Built MSIX unexpectedly includes debug symbols: $($debugSymbol.Name)."
    }

    $digest = (Get-FileHash -LiteralPath $msixPath -Algorithm SHA256).Hash.ToLowerInvariant()
    [System.IO.File]::WriteAllText($msixPath + '.sha256', "$digest  $(Split-Path -Leaf $msixPath)`n", [System.Text.UTF8Encoding]::new($false))
    Copy-Item -LiteralPath (Join-Path $unpacked 'bhg-build-manifest.json') -Destination ($msixPath + '.bhg-build-manifest.json')
    if (-not [string]::IsNullOrWhiteSpace($SyftPath)) {
        $inventoryDirectory = Join-Path $outputRoot 'release-evidence'
        $inventoryScript = Join-Path $PSScriptRoot 'verify_private_msix_sbom.py'
        $privatePython = (Get-Command python -ErrorAction Stop).Source
        & $privatePython $inventoryScript `
            --package $msixPath `
            --unpacked $unpacked `
            --manifest (Join-Path $unpacked 'bhg-build-manifest.json') `
            --manifest-sidecar ($msixPath + '.bhg-build-manifest.json') `
            --syft $SyftPath `
            --syft-archive $SyftArchivePath `
            --sqlcipher-library $sqlCipherStaticLibrary `
            --sqlcipher-source $sqlCipherSourceRoot `
            --output-dir $inventoryDirectory
        if ($LASTEXITCODE -ne 0) {
            throw "Private MSIX SBOM qualification failed with exit code $LASTEXITCODE."
        }
        Write-Output "Private MSIX SBOM and hash-bound inventory receipt: $inventoryDirectory"
    }
    Write-Output "Unsigned MSIX: $msixPath"
    Write-Output "SHA-256: $digest"
    Write-Output "Broker SHA-256: $brokerDigest"
    Write-Output 'Protected store: SQLCipher 4.20.0 tagged opener selected; runtime engine tests passed.'
    Write-Output "Product build manifest: $($msixPath).bhg-build-manifest.json"
    Write-Output "Windows SDK: $WindowsSdkVersion"
    Write-Output 'Publisher identity is supplied by the caller. Signing, installation, owner verification, and protected-workflow qualification are separate steps.'
    if ($ProductAcceptance) {
        Write-Output 'Acceptance-only package: contains the test-tagged smoke launch and debug WebView2 reporter; never distribute this package.'
    }
}
catch {
    $buildExitCode = 1
    throw
}
finally {
    try {
        $worktreeRemovalFailed = $false
        if ($worktreeAdded -and $workRoot -and $sourceRoot) {
            $resolvedTempWorkRoot = [System.IO.Path]::GetFullPath($workRoot).TrimEnd('\') + '\'
            $resolvedSourceRoot = [System.IO.Path]::GetFullPath($sourceRoot)
            if ($resolvedSourceRoot.StartsWith($resolvedTempWorkRoot, [System.StringComparison]::OrdinalIgnoreCase) -and
                (Split-Path -Leaf $resolvedSourceRoot) -eq 'source') {
                $previousErrorActionPreference = $ErrorActionPreference
                try {
                    $ErrorActionPreference = 'Continue'
                    $worktreeRemoveOutput = & git -C $repoRoot worktree remove --force $resolvedSourceRoot 2>&1
                    $worktreeRemoveExitCode = $LASTEXITCODE
                }
                finally {
                    $ErrorActionPreference = $previousErrorActionPreference
                }
                if ($worktreeRemoveExitCode -ne 0) {
                    $details = ($worktreeRemoveOutput | Select-Object -Last 20 | Out-String).Trim()
                    Write-Warning "Could not remove the temporary build worktree: $resolvedSourceRoot`n$details"
                    $worktreeRemovalFailed = $true
                    if ($null -ne $buildScope -and $buildScope.Mode -eq 'local') {
                        $buildScope.RetainScratch = $true
                    }
                }
            }
        }
        $tempRoot = if ($env:TEMP) { [System.IO.Path]::GetFullPath($env:TEMP).TrimEnd('\') + '\' } else { $null }
        $resolvedWorkRoot = if ($workRoot) { [System.IO.Path]::GetFullPath($workRoot) } else { $null }
        if (-not $worktreeRemovalFailed -and $resolvedWorkRoot -and $tempRoot -and $resolvedWorkRoot.StartsWith($tempRoot, [System.StringComparison]::OrdinalIgnoreCase) -and
            (Split-Path -Leaf $resolvedWorkRoot).StartsWith('bhg-msix-work-', [System.StringComparison]::OrdinalIgnoreCase) -and
            (Test-Path -LiteralPath $resolvedWorkRoot)) {
            Remove-Item -LiteralPath $resolvedWorkRoot -Recurse -Force
        }
    }
    finally {
        if ($null -ne $buildScope -and $buildScope.Mode -eq 'local' -and -not $buildScope.IsNested) {
            Exit-BhgBuildScope -Scope $buildScope -ExitCode $buildExitCode
        }
    }
}
