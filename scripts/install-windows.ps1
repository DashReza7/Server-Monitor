#Requires -RunAsAdministrator
param(
    [Parameter(Mandatory)][ValidateSet('server','agent')][string]$Component,
    [string]$PublicUrl,
    [string]$AdminEmail,
    [string]$InstallDirectory = "$env:ProgramFiles\InfMonitor",
    [string]$DataDirectory = "$env:ProgramData\InfMonitor"
)
$ErrorActionPreference = 'Stop'
$serviceName = if ($Component -eq 'server') { 'InfMonitor' } else { 'InfMonitorAgent' }
if (Get-Service -Name $serviceName -ErrorAction SilentlyContinue) { throw 'Service already exists. Follow the upgrade instructions.' }
New-Item -ItemType Directory -Force -Path $InstallDirectory, $DataDirectory | Out-Null
# Restrict credentials and database access to administrators, SYSTEM and LocalService.
& icacls.exe $DataDirectory '/inheritance:r' '/grant:r' '*S-1-5-32-544:(OI)(CI)F' '*S-1-5-18:(OI)(CI)F' '*S-1-5-19:(OI)(CI)M' | Out-Null
if ($LASTEXITCODE -ne 0) { throw 'Could not secure the data directory' }
if ($Component -eq 'server') {
    if ($PublicUrl -notmatch '^https://[a-zA-Z0-9.-]+(:[0-9]+)?$') { throw 'Provide -PublicUrl https://monitor.example.com (without a trailing slash)' }
    if (!$AdminEmail) { $AdminEmail = Read-Host 'Administrator email' }
    $binary = Join-Path $InstallDirectory 'infmonitor.exe'
    Copy-Item -LiteralPath '.\infmonitor.exe' -Destination $binary
    $database = Join-Path $DataDirectory 'infmonitor.db'
    $secret = Read-Host 'Administrator password (12–72 bytes)' -AsSecureString
    try {
        $env:INFMONITOR_ADMIN_PASSWORD = [System.Net.NetworkCredential]::new('', $secret).Password
        & $binary --data $database --public-url $PublicUrl --admin-email $AdminEmail --init-only
        if ($LASTEXITCODE -ne 0) { throw 'Database initialization failed' }
    } finally { Remove-Item Env:INFMONITOR_ADMIN_PASSWORD -ErrorAction SilentlyContinue }
    $logFile = Join-Path $DataDirectory 'server.log'
    $arguments = '"{0}" --data "{1}" --listen 127.0.0.1:8080 --public-url "{2}" --log-file "{3}"' -f $binary, $database, $PublicUrl, $logFile
} else {
    if (!(Test-Path -LiteralPath '.\agent.json')) { throw 'Enroll the agent first to create agent.json' }
    $binary = Join-Path $InstallDirectory 'infmonitor-agent.exe'
    Copy-Item -LiteralPath '.\infmonitor-agent.exe' -Destination $binary
    $configuration = Join-Path $DataDirectory 'agent.json'
    Copy-Item -LiteralPath '.\agent.json' -Destination $configuration
    $logFile = Join-Path $DataDirectory 'agent.log'
    $arguments = '"{0}" run --config "{1}" --log-file "{2}"' -f $binary, $configuration, $logFile
}
$serviceAccount = [System.Management.Automation.PSCredential]::new('NT AUTHORITY\LocalService', [System.Security.SecureString]::new())
New-Service -Name $serviceName -BinaryPathName $arguments -DisplayName $serviceName -StartupType Automatic -Credential $serviceAccount | Out-Null
& sc.exe failure $serviceName reset= 86400 actions= restart/30000/restart/60000/restart/120000 | Out-Null
Start-Service -Name $serviceName
Get-Service -Name $serviceName
