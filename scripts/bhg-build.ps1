[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [ValidatePattern('^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$')]
    [string]$JobName,

    [Parameter(Mandatory = $true)]
    [ValidateRange(0.1, 4096)]
    [double]$ExpectedCUseGiB,

    [string]$CommandPath,

    [string[]]$CommandArguments = @(),

    [string]$OutputDirectory,

    [switch]$DryRun,

    [switch]$NoWait,

    [Nullable[double]]$SimulatedCFreeGiB,

    [int]$QueueTimeoutSeconds = -1
)

$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'BhgBuildEnvironment.ps1')

$scope = $null
$exitCode = 0
$failure = $null
try {
    $scope = Enter-BhgBuildScope -JobName $JobName -ExpectedCUseGiB $ExpectedCUseGiB -OutputDirectory $OutputDirectory -DryRun:$DryRun -NoWait:$NoWait -SimulatedCFreeGiB $SimulatedCFreeGiB -QueueTimeoutSeconds $QueueTimeoutSeconds
    if ($DryRun) {
        $scope | ConvertTo-Json -Depth 5
        if (-not $scope.Capacity.CanStart) {
            $exitCode = 75
        }
    }
    else {
        if ([string]::IsNullOrWhiteSpace($CommandPath)) {
            throw 'CommandPath is required unless DryRun is selected.'
        }
        $command = Get-Command -Name $CommandPath -ErrorAction Stop | Select-Object -First 1
        if ($command.CommandType -notin @('Application', 'ExternalScript')) {
            throw "BHG build entrypoint accepts executable files or external scripts, not '$($command.CommandType)'."
        }
        $resolvedCommand = if ($command.Source) { $command.Source } else { $command.Definition }
        Write-Output "BHG build job: $JobName"
        if ($scope.Mode -eq 'local') {
            Write-Output "GOCACHE=$env:GOCACHE"
            Write-Output "GOTMPDIR=$env:GOTMPDIR"
            Write-Output "TEMP=$env:TEMP"
            Write-Output "TMP=$env:TMP"
            Write-Output "OutputDirectory=$env:BHG_BUILD_OUTPUT_DIR"
            Write-Output "Projected C: free=$($scope.Capacity.ProjectedFreeGiB) GiB; reserve=$($scope.Capacity.MinimumGiB) GiB"
        }
        & $resolvedCommand @CommandArguments
        if ($null -ne $LASTEXITCODE) {
            $exitCode = [int]$LASTEXITCODE
        }
        elseif (-not $?) {
            $exitCode = 1
        }
    }
}
catch {
    $exitCode = 1
    $failure = $_
}
finally {
    if ($null -ne $scope -and $scope.Mode -eq 'local' -and -not $scope.IsNested) {
        Exit-BhgBuildScope -Scope $scope -ExitCode $exitCode
    }
}

if ($null -ne $failure) {
    Write-Error $failure
}
exit $exitCode
