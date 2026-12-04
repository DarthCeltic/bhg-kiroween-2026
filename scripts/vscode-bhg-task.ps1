[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [ValidateSet('go-run', 'frontend-install', 'frontend-build', 'go-build')]
    [string]$Task,

    [switch]$EchoArguments
)

$ErrorActionPreference = 'Stop'

# VS Code can launch Windows PowerShell 5.1 from a PowerShell 7 host. Put this
# executable's inbox modules first for this process while retaining every other
# inherited module path for normal Windows PowerShell behavior.
$windowsPowerShellModules = [System.IO.Path]::GetFullPath((Join-Path $PSHOME 'Modules')).TrimEnd([char[]]@('\', '/'))
$modulePathSeparator = [string][System.IO.Path]::PathSeparator
$inheritedModulePaths = @()
if (-not [string]::IsNullOrEmpty($env:PSModulePath)) {
    $inheritedModulePaths = @($env:PSModulePath -split [regex]::Escape($modulePathSeparator))
}
$retainedModulePaths = @(
    foreach ($modulePath in $inheritedModulePaths) {
        if ([string]::IsNullOrEmpty($modulePath)) {
            $modulePath
            continue
        }
        $resolvedModulePath = $null
        try {
            $resolvedModulePath = [System.IO.Path]::GetFullPath($modulePath).TrimEnd([char[]]@('\', '/'))
        }
        catch {
            $resolvedModulePath = $modulePath
        }
        if (-not [string]::Equals($resolvedModulePath, $windowsPowerShellModules, [System.StringComparison]::OrdinalIgnoreCase)) {
            $modulePath
        }
    }
)
$env:PSModulePath = (@($windowsPowerShellModules) + $retainedModulePaths) -join $modulePathSeparator

$definitions = @{
    'go-run' = [pscustomobject]@{
        JobName = 'vscode-go-run'
        ExpectedCUseGiB = 3.0
        CommandPath = 'go.exe'
        CommandArguments = [string[]]@('run', './cmd/bhg')
    }
    'frontend-install' = [pscustomobject]@{
        JobName = 'vscode-frontend-install'
        ExpectedCUseGiB = 2.0
        CommandPath = 'npm.cmd'
        CommandArguments = [string[]]@('install')
    }
    'frontend-build' = [pscustomobject]@{
        JobName = 'vscode-frontend-build'
        ExpectedCUseGiB = 4.0
        CommandPath = 'npm.cmd'
        CommandArguments = [string[]]@('run', 'build')
    }
    'go-build' = [pscustomobject]@{
        JobName = 'vscode-go-build'
        ExpectedCUseGiB = 4.0
        CommandPath = 'go.exe'
        CommandArguments = [string[]]@('build', '-buildvcs=false', './...')
    }
}

$definition = $definitions[$Task]
$commandPath = $definition.CommandPath
$commandArguments = [string[]]$definition.CommandArguments

if ($EchoArguments) {
    $commandPath = 'cmd.exe'
    $commandArguments = [string[]](@('/d', '/c', 'echo') + $commandArguments)
    Write-Output "Echo-only verification for VS Code task '$Task'; Go and npm commands will not run."
}

$buildParameters = @{
    JobName = $definition.JobName
    ExpectedCUseGiB = [double]$definition.ExpectedCUseGiB
    CommandPath = $commandPath
    CommandArguments = $commandArguments
}
if ($EchoArguments) {
    $buildParameters.NoWait = $true
}

& (Join-Path $PSScriptRoot 'bhg-build.ps1') @buildParameters
