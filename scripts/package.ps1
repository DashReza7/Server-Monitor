param([ValidateSet('windows-amd64','linux-amd64','linux-arm64')][string[]]$Targets = @('windows-amd64','linux-amd64','linux-arm64'))
$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
$releaseDirectory = Join-Path $projectRoot 'releases'
New-Item -ItemType Directory -Force -Path $releaseDirectory | Out-Null
foreach ($target in $Targets) {
    $stage = Join-Path $projectRoot "bin/packages/$target"
    New-Item -ItemType Directory -Force -Path $stage, (Join-Path $stage 'scripts'), (Join-Path $stage 'deploy'), (Join-Path $stage 'docs') | Out-Null
    $suffix = if ($target.StartsWith('windows')) { '.exe' } else { '' }
    Copy-Item -LiteralPath (Join-Path $projectRoot "bin/$target/infmonitor$suffix"), (Join-Path $projectRoot "bin/$target/infmonitor-agent$suffix") -Destination $stage -Force
    Copy-Item -LiteralPath (Join-Path $projectRoot 'README.md') -Destination $stage -Force
    Copy-Item -LiteralPath (Join-Path $projectRoot 'docs/VALIDATION.md') -Destination (Join-Path $stage 'docs') -Force
    Copy-Item -LiteralPath (Join-Path $projectRoot 'deploy/Caddyfile.example'), (Join-Path $projectRoot 'deploy/agent.example.json') -Destination (Join-Path $stage 'deploy') -Force
    $installer = if ($target.StartsWith('windows')) { 'install-windows.ps1' } else { 'install-linux.sh' }
    Copy-Item -LiteralPath (Join-Path $PSScriptRoot $installer) -Destination (Join-Path $stage 'scripts') -Force
    if ($target.StartsWith('windows')) {
        Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'windows-service.ps1') -Destination (Join-Path $stage 'scripts') -Force
    }
    $archive = Join-Path $releaseDirectory "infmonitor-0.1.0-$target.zip"
    Compress-Archive -Path (Join-Path $stage '*') -DestinationPath $archive -Force
}
$checksums = Get-ChildItem -LiteralPath $releaseDirectory -Filter '*.zip' | Sort-Object Name | ForEach-Object { '{0}  {1}' -f (Get-FileHash -LiteralPath $_.FullName -Algorithm SHA256).Hash.ToLowerInvariant(), $_.Name }
# LF line endings, so that sha256sum -c works on Linux.
[IO.File]::WriteAllText((Join-Path $releaseDirectory 'SHA256SUMS.txt'), (($checksums -join "`n") + "`n"))
Get-ChildItem -LiteralPath $releaseDirectory | Select-Object Name, Length
