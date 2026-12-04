$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
. (Join-Path $projectRoot 'scripts/windows-service.ps1')
function Assert-True($Condition, $Message) {
    if (!$Condition) { throw $Message }
}

foreach ($file in @('install-windows.ps1', 'windows-service.ps1', 'package.ps1')) {
    $parseErrors = $null
    [void][System.Management.Automation.Language.Parser]::ParseFile((Join-Path $projectRoot "scripts/$file"), [ref]$null, [ref]$parseErrors)
    Assert-True ($parseErrors.Count -eq 0) "Syntax errors in ${file}: $parseErrors"
}

# Real native process invocation: spaces, nested AppParameters quotes, empty
# arguments, Unicode, and trailing backslashes must survive PowerShell 5.1/7.
$testDirectory = Join-Path $projectRoot '.local-test/nssm tests'
New-Item -ItemType Directory -Path $testDirectory -Force | Out-Null
$recorder = Join-Path $testDirectory 'argument recorder.exe'
& go build -o $recorder (Join-Path $PSScriptRoot 'argv/main.go')
if ($LASTEXITCODE -ne 0) { throw 'Could not build native argument recorder' }
$outputFile = Join-Path $testDirectory 'arguments.json'
$expected = @('set', 'InfMonitor', 'AppParameters', (ConvertTo-WindowsCommandLine @('--data', 'C:\Data Files\infmonitor.db', '--log-file', 'C:\Data Files\server.log')), '', 'C:\path with spaces\', 'quote"inside', 'slash\"quote', ([char]0x03BB).ToString())
Invoke-Nssm $recorder (@($outputFile) + $expected)
$actual = Get-Content -LiteralPath $outputFile -Raw -Encoding UTF8 | ConvertFrom-Json
Assert-True ($actual.Count -eq $expected.Count) 'Native argument count changed'
for ($i = 0; $i -lt $expected.Count; $i++) {
    Assert-True ($actual[$i] -ceq $expected[$i]) "Native argument $i changed"
}
$failed = $false
try { Invoke-Nssm $recorder @('--fail') } catch { $failed = $_.Exception.Message -match 'exit 7' }
Assert-True $failed 'Nonzero NSSM exit was not reported'

# Mock only NSSM for service configuration tests; never register OS services.
function Invoke-Nssm {
    param([string]$NssmPath, [string[]]$ArgumentList)
    [void]$script:calls.Add($ArgumentList)
    if ($script:failAt -and $ArgumentList -ccontains $script:failAt) { throw 'Simulated NSSM failure' }
}
foreach ($serviceName in @('InfMonitor', 'InfMonitorAgent')) {
    $script:calls = New-Object 'System.Collections.Generic.List[object]'
    $script:failAt = ''
    $appArgs = if ($serviceName -eq 'InfMonitor') { @('--data', 'C:\Data Files\infmonitor.db') } else { @('run', '--config', 'C:\Data Files\agent.json') }
    Install-InfMonitorNssmService 'C:\Tools\nssm.exe' $serviceName 'C:\Program Files\InfMonitor\app.exe' 'C:\Data Files' $appArgs
    Assert-True ($script:calls[0][0] -eq 'install') 'Install must run first'
    Assert-True ($script:calls[$script:calls.Count - 1][0] -eq 'start') 'Start must run last'
    foreach ($setting in @(@('ObjectName', 'NT AUTHORITY\LocalService'), @('Start', 'SERVICE_AUTO_START'), @('AppNoConsole', '0'), @('AppStopMethodConsole', '15000'), @('AppRestartDelay', '30000'), @('AppParameters', (ConvertTo-WindowsCommandLine $appArgs)))) {
        $match = @($script:calls | Where-Object { $_[0] -eq 'set' -and $_[2] -eq $setting[0] -and $_[3] -ceq $setting[1] })
        Assert-True ($match.Count -eq 1) "Missing setting $($setting[0]) for $serviceName"
    }
}
foreach ($failure in @('install', 'ObjectName', 'start')) {
    $script:calls = New-Object 'System.Collections.Generic.List[object]'
    $script:failAt = $failure
    $failed = $false
    try { Install-InfMonitorNssmService 'nssm.exe' 'InfMonitor' 'app.exe' 'C:\Data' @('--data', 'test.db') }
    catch { $failed = $true }
    Assert-True $failed "Failure at $failure was ignored"
    $removals = @($script:calls | Where-Object { $_[0] -eq 'remove' })
    Assert-True ($removals.Count -eq [int]($failure -eq 'ObjectName')) "Wrong cleanup at $failure"
    if ($failure -eq 'ObjectName') {
        Assert-True (@($script:calls | Where-Object { $_[0] -eq 'start' }).Count -eq 0) 'Partially configured service was started'
    }
}
Write-Host 'PASS: PowerShell syntax, native argument round-trip, NSSM exit errors, both service configurations, failure cleanup.'
