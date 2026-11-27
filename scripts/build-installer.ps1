param(
    [string]$NSIS = '',
    [string]$OutputFile = '',
    [switch]$SmokeTest
)
$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
$version = (Get-Content -Raw -LiteralPath (Join-Path $projectRoot 'frontend/package.json') | ConvertFrom-Json).version
if ($version -notmatch '^\d+\.\d+\.\d+$') { throw 'Installer requires a numeric application version.' }
if (-not $NSIS) { $NSIS = Join-Path $projectRoot '.tools/installer/nsis-3.12/makensis.exe' }
if (-not (Test-Path -LiteralPath $NSIS)) { throw 'Provide -NSIS with the path to makensis.exe (NSIS 3.12).' }
if (-not $OutputFile) {
    if ($SmokeTest) { $OutputFile = Join-Path $projectRoot '.cache/installer-smoke/LUTManager-Test-Setup.exe' }
    else { $OutputFile = Join-Path $projectRoot "dist/LUTManager-$version-Setup.exe" }
}
$OutputFile = [IO.Path]::GetFullPath($OutputFile)
if (Test-Path -LiteralPath $OutputFile) { throw 'Installer already exists; choose a new output path.' }
if (-not (Test-Path -LiteralPath (Join-Path $projectRoot 'bin/LUTManager.exe'))) { throw 'Build LUTManager.exe first.' }
New-Item -ItemType Directory -Force -Path (Split-Path -Parent $OutputFile) | Out-Null
# Unicode output does not select the source encoding. Always decode our UTF-8
# scripts explicitly, regardless of the Windows ANSI code page.
$compilerArgs = @('/V3', '/INPUTCHARSET', 'UTF8', "/DAPP_VERSION=$version", "/DPROJECT_ROOT=$projectRoot", "/DOUTPUT_FILE=$OutputFile")
if ($SmokeTest) { $compilerArgs += '/DSMOKE_TEST' }
$compilerArgs += Join-Path $projectRoot 'installer/LUTManager.nsi'
& $NSIS @compilerArgs
if ($LASTEXITCODE -ne 0) { throw 'NSIS compilation failed.' }
$hash = (Get-FileHash -LiteralPath $OutputFile -Algorithm SHA256).Hash.ToLowerInvariant()
[IO.File]::WriteAllText($OutputFile + '.sha256', $hash + '  ' + [IO.Path]::GetFileName($OutputFile) + "`r`n", [Text.Encoding]::ASCII)
Get-Item -LiteralPath $OutputFile | Select-Object FullName, Length
Write-Output "SHA-256: $hash"
