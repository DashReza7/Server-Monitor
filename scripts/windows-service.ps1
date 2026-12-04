# Shared by the installer and its tests. Compatible with Windows PowerShell 5.1.
function ConvertTo-WindowsCommandLine {
    param([AllowEmptyCollection()][string[]]$ArgumentList)
    # Quote each argument using the Windows CRT rules, including embedded quotes
    # and trailing backslashes. ProcessStartInfo avoids PowerShell 5.1 stripping
    # the quotes inside NSSM's AppParameters value.
    ($ArgumentList | ForEach-Object {
        $value = [regex]::Replace($_, '(\\*)"', '$1$1\"')
        $value = [regex]::Replace($value, '(\\+)$', '$1$1')
        '"' + $value + '"'
    }) -join ' '
}

function Invoke-Nssm {
    param([string]$NssmPath, [string[]]$ArgumentList)
    $info = New-Object System.Diagnostics.ProcessStartInfo
    $info.FileName = $NssmPath
    $info.Arguments = ConvertTo-WindowsCommandLine $ArgumentList
    $info.UseShellExecute = $false
    $info.CreateNoWindow = $true
    $info.RedirectStandardOutput = $true
    $info.RedirectStandardError = $true
    $process = New-Object System.Diagnostics.Process
    $process.StartInfo = $info
    try {
        [void]$process.Start()
        $stdout = $process.StandardOutput.ReadToEndAsync()
        $stderr = $process.StandardError.ReadToEndAsync()
        $process.WaitForExit()
        $output = $stdout.GetAwaiter().GetResult() + $stderr.GetAwaiter().GetResult()
        if ($process.ExitCode -ne 0) {
            throw "NSSM $($ArgumentList[0]) failed (exit $($process.ExitCode)): $output"
        }
        if ($output.Trim()) { Write-Host $output.Trim() }
    } finally { $process.Dispose() }
}

function Install-InfMonitorNssmService {
    param([string]$NssmPath, [string]$ServiceName, [string]$Binary,
        [string]$WorkingDirectory, [string[]]$ApplicationArguments)
    Invoke-Nssm $NssmPath @('install', $ServiceName, $Binary)
    try {
        $settings = [ordered]@{
            AppDirectory = $WorkingDirectory
            AppParameters = (ConvertTo-WindowsCommandLine $ApplicationArguments)
            DisplayName = $ServiceName
            Description = 'InfMonitor monitoring service managed by NSSM'
            Start = 'SERVICE_AUTO_START'
            AppNoConsole = '0'
            AppStopMethodSkip = '0'
            AppStopMethodConsole = '15000'
            AppRestartDelay = '30000'
        }
        foreach ($setting in $settings.GetEnumerator()) {
            Invoke-Nssm $NssmPath @('set', $ServiceName, $setting.Key, $setting.Value)
        }
        Invoke-Nssm $NssmPath @('set', $ServiceName, 'ObjectName', 'NT AUTHORITY\LocalService', '')
        Invoke-Nssm $NssmPath @('set', $ServiceName, 'AppExit', 'Default', 'Restart')
    } catch {
        # Remove only the registration created above; keep binaries and data.
        $configurationError = $_
        try { Invoke-Nssm $NssmPath @('remove', $ServiceName, 'confirm') }
        catch { Write-Warning "Could not remove incomplete service $ServiceName. Remove it with NSSM before retrying. $_" }
        throw $configurationError
    }
    # Leave a fully configured service available for diagnosis if startup fails.
    Invoke-Nssm $NssmPath @('start', $ServiceName)
}
