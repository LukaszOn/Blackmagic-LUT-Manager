param([string]$Go = 'go')
$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
$savedEnvironment = @{}
foreach ($name in @('GOPATH', 'GOBIN', 'GOCACHE', 'GOTMPDIR', 'GOTOOLCHAIN')) {
    $savedEnvironment[$name] = [Environment]::GetEnvironmentVariable($name, 'Process')
}
Push-Location -LiteralPath $projectRoot
try {
    $env:GOPATH = Join-Path $projectRoot '.tools\go'
    $env:GOBIN = Join-Path $projectRoot '.tools\bin'
    $env:GOCACHE = Join-Path $projectRoot '.cache\go-build'
    $env:GOTMPDIR = Join-Path $projectRoot '.cache\tmp'
    $env:GOTOOLCHAIN = 'go1.26.10'
    New-Item -ItemType Directory -Force -Path $env:GOTMPDIR | Out-Null
    $moduleFile = Join-Path $projectRoot 'tools\wails\go.mod'
    $pin = Select-String -LiteralPath $moduleFile -Pattern '^require github.com/wailsapp/wails/v3 (\S+)$'
    if (-not $pin) { throw 'Missing Wails version pin in tools/wails/go.mod' }
    $version = $pin.Matches[0].Groups[1].Value
    & $Go install "github.com/wailsapp/wails/v3/cmd/wails3@$version"
    if ($LASTEXITCODE -ne 0) { throw 'Wails CLI installation failed' }
    & (Join-Path $env:GOBIN 'wails3.exe') doctor
    if ($LASTEXITCODE -ne 0) { throw 'Wails doctor failed' }
} finally {
    Pop-Location
    foreach ($name in $savedEnvironment.Keys) {
        [Environment]::SetEnvironmentVariable($name, $savedEnvironment[$name], 'Process')
    }
}
