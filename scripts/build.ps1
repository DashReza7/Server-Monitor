param([switch]$AllPlatforms)
$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
Push-Location (Join-Path $projectRoot 'web')
try {
    npm ci
    if ($LASTEXITCODE -ne 0) { throw 'Frontend dependency installation failed' }
    npm run build
    if ($LASTEXITCODE -ne 0) { throw 'Frontend build failed' }
} finally { Pop-Location }
Push-Location $projectRoot
$previousOS = $env:GOOS
$previousArch = $env:GOARCH
$previousCGO = $env:CGO_ENABLED
try {
    $env:CGO_ENABLED = '0'
    $targets = if ($AllPlatforms) { @('windows/amd64', 'linux/amd64', 'linux/arm64') } else { @('windows/amd64') }
    foreach ($target in $targets) {
        $env:GOOS, $env:GOARCH = $target.Split('/')
        $suffix = if ($env:GOOS -eq 'windows') { '.exe' } else { '' }
        $output = Join-Path 'bin' ($target.Replace('/', '-'))
        New-Item -ItemType Directory -Force -Path $output | Out-Null
        go build -trimpath -ldflags '-s -w' -o "$output/infmonitor$suffix" ./cmd/server
        if ($LASTEXITCODE -ne 0) { throw "Server build failed for $target" }
        go build -trimpath -ldflags '-s -w' -o "$output/infmonitor-agent$suffix" ./cmd/agent
        if ($LASTEXITCODE -ne 0) { throw "Agent build failed for $target" }
    }
} finally {
    $env:GOOS = $previousOS; $env:GOARCH = $previousArch; $env:CGO_ENABLED = $previousCGO
    Pop-Location
}
