#Requires -RunAsAdministrator
param(
    [Parameter(Mandatory)][ValidateSet('server','agent')][string]$Component,
    [string]$PublicUrl,
    [string]$AdminEmail,
    [string]$NssmPath = 'nssm.exe',
    [string]$InstallDirectory = "$env:ProgramFiles\InfMonitor",
    [string]$DataDirectory = "$env:ProgramData\InfMonitor"
)
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'windows-service.ps1')
$serviceName = if ($Component -eq 'server') { 'InfMonitor' } else { 'InfMonitorAgent' }
if (Get-Service -Name $serviceName -ErrorAction SilentlyContinue) { throw 'Service already exists. See README: migrating an existing Windows service, or upgrading an NSSM installation.' }
$nssmCommand = Get-Command -Name $NssmPath -CommandType Application -ErrorAction SilentlyContinue
if (!$nssmCommand) { throw 'NSSM was not found. Install NSSM in a permanent directory and provide -NssmPath C:\Tools\nssm\win64\nssm.exe (or add it to PATH).' }
$NssmPath = $nssmCommand.Source
$InstallDirectory = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($InstallDirectory)
$DataDirectory = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($DataDirectory)
$binaryName = if ($Component -eq 'server') { 'infmonitor.exe' } else { 'infmonitor-agent.exe' }
$sourceBinary = Join-Path (Split-Path -Parent $PSScriptRoot) $binaryName
if (!(Test-Path -LiteralPath $sourceBinary -PathType Leaf)) { throw "Missing release executable: $sourceBinary" }
if ($Component -eq 'server' -and $PublicUrl -notmatch '^https://[a-zA-Z0-9.-]+(:[0-9]+)?$') { throw 'Provide -PublicUrl https://monitor.example.com (without a trailing slash)' }
$configuration = Join-Path $DataDirectory 'agent.json'
if ($Component -eq 'agent' -and !(Test-Path -LiteralPath $configuration -PathType Leaf) -and !(Test-Path -LiteralPath '.\agent.json' -PathType Leaf)) { throw 'Enroll the agent first to create agent.json in the current directory' }
New-Item -ItemType Directory -Force -Path $InstallDirectory, $DataDirectory | Out-Null
# Restrict credentials and database access to administrators, SYSTEM and LocalService.
& icacls.exe $DataDirectory '/inheritance:r' '/grant:r' '*S-1-5-32-544:(OI)(CI)F' '*S-1-5-18:(OI)(CI)F' '*S-1-5-19:(OI)(CI)M' | Out-Null
if ($LASTEXITCODE -ne 0) { throw 'Could not secure the data directory' }
$binary = Join-Path $InstallDirectory $binaryName
if ($sourceBinary -ne $binary) { Copy-Item -LiteralPath $sourceBinary -Destination $binary -Force }
if ($Component -eq 'server') {
    $database = Join-Path $DataDirectory 'infmonitor.db'
    if (Test-Path -LiteralPath $database -PathType Leaf) {
        & $binary --data $database --public-url $PublicUrl --init-only
        if ($LASTEXITCODE -ne 0) { throw 'Existing database validation failed. No service was installed.' }
    } else {
        if (!$AdminEmail) { $AdminEmail = Read-Host 'Administrator email' }
        $secret = Read-Host 'Administrator password (12-72 bytes)' -AsSecureString
        try {
            $env:INFMONITOR_ADMIN_PASSWORD = [System.Net.NetworkCredential]::new('', $secret).Password
            & $binary --data $database --public-url $PublicUrl --admin-email $AdminEmail --init-only
            if ($LASTEXITCODE -ne 0) { throw 'Database initialization failed' }
        } finally { Remove-Item Env:INFMONITOR_ADMIN_PASSWORD -ErrorAction SilentlyContinue }
    }
    $logFile = Join-Path $DataDirectory 'server.log'
    $applicationArguments = @('--data', $database, '--listen', '127.0.0.1:8080', '--public-url', $PublicUrl, '--log-file', $logFile)
} else {
    if (!(Test-Path -LiteralPath $configuration -PathType Leaf)) {
        Copy-Item -LiteralPath '.\agent.json' -Destination $configuration
    }
    $logFile = Join-Path $DataDirectory 'agent.log'
    $applicationArguments = @('run', '--config', $configuration, '--log-file', $logFile)
}
Install-InfMonitorNssmService -NssmPath $NssmPath -ServiceName $serviceName -Binary $binary -WorkingDirectory $DataDirectory -ApplicationArguments $applicationArguments
Get-Service -Name $serviceName
Write-Host "Edit settings: & '$NssmPath' edit $serviceName"
