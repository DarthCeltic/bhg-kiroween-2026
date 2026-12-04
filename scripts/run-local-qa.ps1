param(
    [int]$Port = 8979
)

$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot 'BhgBuildEnvironment.ps1')
$buildScope = $null
$buildExitCode = 1

if ($Port -lt 1 -or $Port -gt 65535) {
    throw "Port must be an integer from 1 to 65535."
}

$environmentNames = @(
    "BHG_DEV_CORE_PORT",
    "BHG_QA_MODE",
    "BHG_PAYPAL_ENV_FILE",
    "BHG_PAYPAL_ENV",
    "BHG_PAYPAL_CLIENT_ID",
    "BHG_PAYPAL_CLIENT_SECRET",
    "BHG_PAYPAL_REDIRECT_URI",
    "BHG_PAYPAL_SANDBOX_OAUTH_PROBE",
    "BHG_CONGRESS_GOV_API_KEY",
    "BHG_SPORTSDATAIO_GLOBAL_API_KEY",
    "BHG_TICKETMASTER_DISCOVERY_API_KEY",
    "BHG_TMDB_API_READ_ACCESS_TOKEN"
)
$originalEnvironment = @{}
foreach ($name in $environmentNames) {
    $originalEnvironment[$name] = [Environment]::GetEnvironmentVariable($name, "Process")
}

try {
    $buildScope = Enter-BhgBuildScope -JobName 'run-local-qa' -ExpectedCUseGiB 4
    $qaConfigPath = Join-Path $env:TEMP "BHG-qa-no-paypal-config-$([guid]::NewGuid().ToString('N')).env"
    if (Test-Path -LiteralPath $qaConfigPath) {
        throw "The isolated QA configuration path unexpectedly exists."
    }

    $env:BHG_DEV_CORE_PORT = "$Port"
    $env:BHG_QA_MODE = "1"
    $env:BHG_PAYPAL_ENV_FILE = $qaConfigPath
    foreach ($name in @("BHG_PAYPAL_ENV", "BHG_PAYPAL_CLIENT_ID", "BHG_PAYPAL_CLIENT_SECRET", "BHG_PAYPAL_REDIRECT_URI", "BHG_PAYPAL_SANDBOX_OAUTH_PROBE", "BHG_CONGRESS_GOV_API_KEY", "BHG_SPORTSDATAIO_GLOBAL_API_KEY", "BHG_TICKETMASTER_DISCOVERY_API_KEY", "BHG_TMDB_API_READ_ACCESS_TOKEN")) {
        Remove-Item "Env:$name" -ErrorAction SilentlyContinue
    }

    $callback = "http://127.0.0.1:$Port/api/v1/execution/paypal/sandbox-account-identity/callback"
    Write-Host "Starting isolated current-checkout QA on loopback port $Port."
    Write-Host "The QA run uses temporary data, clears PayPal, Congress.gov, SportsDataIO, Ticketmaster, and TMDB credentials, and will not load .env or contact those providers."
    Write-Host "Stable Sandbox callback URL (registration remains an owner action): $callback"
    Write-Host "Run 'npm.cmd run qa:verify' in another terminal after the workbench starts."

    & (Join-Path $PSScriptRoot "run-local.ps1")
    if ($LASTEXITCODE -ne 0) {
        throw "The embedded QA core exited with code $LASTEXITCODE."
    }
    $buildExitCode = 0
}
finally {
    foreach ($name in $environmentNames) {
        $value = $originalEnvironment[$name]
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
