param([string]$Go = 'go', [switch]$HardwareChecks)
$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
$savedEnvironment = @{}
foreach ($name in @('GOPATH', 'GOTOOLCHAIN', 'PATH', 'GOCACHE', 'GOTMPDIR', 'TMP', 'TEMP', 'CGO_ENABLED')) {
    $savedEnvironment[$name] = [Environment]::GetEnvironmentVariable($name, 'Process')
}
Push-Location -LiteralPath $projectRoot
try {
	$env:GOPATH = Join-Path $projectRoot '.tools\go'
	$env:GOTOOLCHAIN = 'go1.26.10'
	$goCommand = (Get-Command $Go -ErrorAction Stop).Source
	$env:PATH = (Split-Path -Parent $goCommand) + ';' + $env:PATH
    $env:GOCACHE = Join-Path $projectRoot '.cache\go-build'
    $env:GOTMPDIR = Join-Path $projectRoot '.cache\tmp'
    $env:TMP = $env:GOTMPDIR
    $env:TEMP = $env:GOTMPDIR
    $env:CGO_ENABLED = '0'
    New-Item -ItemType Directory -Force -Path $env:GOTMPDIR | Out-Null
	$wails = Join-Path $projectRoot '.tools\bin\wails3.exe'
	if (-not (Test-Path -LiteralPath $wails)) { throw 'Run scripts/setup-wails.ps1 first.' }
	# Binding generation compiles the embed directive before Vite builds assets.
	New-Item -ItemType Directory -Force -Path frontend/dist | Out-Null
	if (-not (Test-Path -LiteralPath frontend/dist/index.html)) {
		Set-Content -LiteralPath frontend/dist/index.html -Value '<!doctype html><title>Build pending</title>'
	}
	& npm.cmd ci --prefix frontend --cache .cache/npm
	if ($LASTEXITCODE -ne 0) { throw 'npm ci failed' }
	& $wails generate bindings -ts -i
	if ($LASTEXITCODE -ne 0) { throw 'Wails binding generation failed' }
	& npm.cmd run build --prefix frontend
	if ($LASTEXITCODE -ne 0) { throw 'Frontend build failed' }
	& npm.cmd test --prefix frontend
	if ($LASTEXITCODE -ne 0) { throw 'Frontend logic tests failed' }
    & $Go test -count=1 ./...
    if ($LASTEXITCODE -ne 0) { throw 'go test failed' }
    & $Go vet ./...
    if ($LASTEXITCODE -ne 0) { throw 'go vet failed' }
    & $Go build -tags production -trimpath -ldflags '-s -w -H windowsgui' -o bin/LUTManager.exe .
    if ($LASTEXITCODE -ne 0) { throw 'go build failed' }
    if ($HardwareChecks) {
        & $Go test -c -tags hardwaretest -o bin/USBReadChecks.test.exe ./internal/metadata
        if ($LASTEXITCODE -ne 0) { throw 'hardware check binary build failed' }
        Write-Output 'Built development-only USBReadChecks.test.exe; no hardware tests were started.'
    }
    Write-Output 'Built bin/LUTManager.exe (Wails GUI + CLI, guarded USB, local library/profiles; CGO_ENABLED=0).'
} finally {
    Pop-Location
    foreach ($name in $savedEnvironment.Keys) {
        [Environment]::SetEnvironmentVariable($name, $savedEnvironment[$name], 'Process')
    }
}
