$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot 'BhgBuildEnvironment.ps1')
$buildScope = $null
$buildExitCode = 1

function Test-LoopbackPortAvailable {
    param([int]$Port)

    $listener = [System.Net.Sockets.TcpListener]::new([System.Net.IPAddress]::Loopback, $Port)
    try {
        $listener.Start()
        return $true
    }
    catch {
        return $false
    }
    finally {
        $listener.Stop()
    }
}

function Get-EphemeralLoopbackPort {
    $listener = [System.Net.Sockets.TcpListener]::new([System.Net.IPAddress]::Loopback, 0)
    try {
        $listener.Start()
        return ([System.Net.IPEndPoint]$listener.LocalEndpoint).Port
    }
    finally {
        $listener.Stop()
    }
}

$repoRoot = Split-Path -Parent $PSScriptRoot
$originalLocation = Get-Location
$originalAppData = $env:APPDATA
$originalListenAddr = $env:BHG_LISTEN_ADDR
$originalUIOrigins = $env:BHG_UI_ORIGINS
$originalUIOrigin = $env:BHG_UI_ORIGIN
$paypalEnvironmentNames = @(
    "BHG_PAYPAL_ENV_FILE",
    "BHG_PAYPAL_ENV",
    "BHG_PAYPAL_CLIENT_ID",
    "BHG_PAYPAL_CLIENT_SECRET",
    "BHG_PAYPAL_REDIRECT_URI",
    "BHG_PAYPAL_SANDBOX_OAUTH_PROBE"
)
$originalPaypalEnvironment = @{}
foreach ($name in $paypalEnvironmentNames) {
    $originalPaypalEnvironment[$name] = [Environment]::GetEnvironmentVariable($name, "Process")
}

try {
    $buildScope = Enter-BhgBuildScope -JobName 'run-local' -ExpectedCUseGiB 3
    foreach ($name in $paypalEnvironmentNames) {
        Remove-Item "Env:$name" -ErrorAction SilentlyContinue
    }
    Set-Location $repoRoot

    $requestedPortValue = $env:BHG_DEV_CORE_PORT

    if ($requestedPortValue) {
        $requestedPort = 0
        if (-not [int]::TryParse($requestedPortValue, [ref]$requestedPort) -or $requestedPort -lt 1 -or $requestedPort -gt 65535) {
            throw "BHG_DEV_CORE_PORT must be an integer from 1 to 65535."
        }
        if (-not (Test-LoopbackPortAvailable -Port $requestedPort)) {
            throw "The requested loopback port $requestedPort is not available for this process; it may be in use or reserved. Existing processes were left untouched. Choose another BHG_DEV_CORE_PORT."
        }
        $corePort = $requestedPort
    }
    elseif (Test-LoopbackPortAvailable -Port 8787) {
        $corePort = 8787
    }
    else {
        $corePort = Get-EphemeralLoopbackPort
    }

    $sessionID = [guid]::NewGuid().ToString("N")
    $dataParent = if ($env:BHG_BUILD_DATA_ROOT) { $env:BHG_BUILD_DATA_ROOT } else { $env:TEMP }
    $dataRoot = Join-Path $dataParent "BHG-dev-$sessionID"
    New-Item -Path $dataRoot -ItemType Directory -Force | Out-Null

    $env:APPDATA = $dataRoot
    $env:BHG_LISTEN_ADDR = "127.0.0.1:$corePort"
    $env:BHG_UI_ORIGINS = "http://127.0.0.1:5173,http://127.0.0.1:5174"
    Remove-Item Env:BHG_UI_ORIGIN -ErrorAction SilentlyContinue

    Write-Host "Building both embedded workbench apps from this checkout..."
    & npm.cmd run build
    if ($LASTEXITCODE -ne 0) {
        throw "Frontend build failed with exit code $LASTEXITCODE."
    }

    Write-Host "Starting BHG from this checkout at http://127.0.0.1:$corePort/"
    Write-Host "This run uses isolated development data at $dataRoot. Existing BHG processes and ledgers are untouched."
    if ($env:BHG_QA_MODE -eq "1") {
        Write-Host "The QA launcher clears PayPal environment credentials; this unpackaged build does not read PayPal .env values or contact PayPal."
    }
    else {
        Write-Host "This unpackaged build does not read PayPal credentials from .env or inherited environment; external PayPal requests remain disabled until isolation qualifies."
    }
    Write-Host "Press Ctrl+C in this terminal to stop the development core."

    & go run -buildvcs=true ./cmd/bhg
    if ($LASTEXITCODE -ne 0) {
        throw "The BHG core exited with code $LASTEXITCODE."
    }
    $buildExitCode = 0
}
catch {
    $buildExitCode = 1
    throw
}
finally {
    Set-Location $originalLocation
    if ($null -eq $originalAppData) { Remove-Item Env:APPDATA -ErrorAction SilentlyContinue } else { $env:APPDATA = $originalAppData }
    if ($null -eq $originalListenAddr) { Remove-Item Env:BHG_LISTEN_ADDR -ErrorAction SilentlyContinue } else { $env:BHG_LISTEN_ADDR = $originalListenAddr }
    if ($null -eq $originalUIOrigins) { Remove-Item Env:BHG_UI_ORIGINS -ErrorAction SilentlyContinue } else { $env:BHG_UI_ORIGINS = $originalUIOrigins }
    if ($null -eq $originalUIOrigin) { Remove-Item Env:BHG_UI_ORIGIN -ErrorAction SilentlyContinue } else { $env:BHG_UI_ORIGIN = $originalUIOrigin }
    foreach ($name in $paypalEnvironmentNames) {
        $value = $originalPaypalEnvironment[$name]
        if ($null -eq $value) {
            Remove-Item "Env:$name" -ErrorAction SilentlyContinue
        }
        else {
            [Environment]::SetEnvironmentVariable($name, $value, "Process")
        }
    }
    if ($null -ne $buildScope -and $buildScope.Mode -eq 'local' -and -not $buildScope.IsNested) {
        Exit-BhgBuildScope -Scope $buildScope -ExitCode $buildExitCode
    }
}
