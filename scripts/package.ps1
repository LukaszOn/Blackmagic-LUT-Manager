param([string]$Version = '')
$ErrorActionPreference = 'Stop'
$project = Split-Path -Parent $PSScriptRoot
if (-not $Version) { $Version = (Get-Content -Raw -LiteralPath (Join-Path $project 'frontend/package.json') | ConvertFrom-Json).version }
if ($Version -notmatch '^\d+\.\d+\.\d+(-[a-z0-9]+)?$') { throw 'Invalid version' }
$exe = Join-Path $project 'bin/LUTManager.exe'
if (-not (Test-Path -LiteralPath $exe)) { throw 'Build the application first.' }
$folder = Join-Path $project ('dist/LUTManager-' + $Version + '-windows-x64')
$archive = $folder + '.zip'
if ((Test-Path -LiteralPath $folder) -or (Test-Path -LiteralPath $archive)) { throw 'Release already exists; choose a new version/path rather than overwriting it.' }
New-Item -ItemType Directory -Path $folder -Force | Out-Null
Copy-Item -LiteralPath $exe -Destination $folder
foreach ($file in @('THIRD_PARTY_NOTICES.txt','CHANGELOG.md','CHANGELOG.pl.md')) { Copy-Item -LiteralPath (Join-Path $project $file) -Destination $folder }
Copy-Item -LiteralPath (Join-Path $project 'docs/release.md') -Destination (Join-Path $folder 'README.md')
foreach ($file in @('release.pl.md','streamdeck.md','streamdeck.pl.md')) { Copy-Item -LiteralPath (Join-Path $project "docs/$file") -Destination $folder }
$wrappers = @{
    'StreamDeck-Show.cmd' = 'show'
    'StreamDeck-Profiles.cmd' = 'profiles'
    'StreamDeck-Pokaz.cmd' = 'show'
    'StreamDeck-Profile.cmd' = 'profiles'
}
foreach ($item in $wrappers.GetEnumerator()) {
    $body = '@echo off' + "`r`n" + '"%~dp0LUTManager.exe" app ' + $item.Value + "`r`n" + 'exit /b %errorlevel%' + "`r`n"
    [IO.File]::WriteAllText((Join-Path $folder $item.Key),$body,[Text.Encoding]::ASCII)
}
$status = @'
@echo off
if not exist "%LOCALAPPDATA%\LUTManager" mkdir "%LOCALAPPDATA%\LUTManager"
"%~dp0LUTManager.exe" app status > "%LOCALAPPDATA%\LUTManager\streamdeck-status.json" 2> "%LOCALAPPDATA%\LUTManager\streamdeck-status.err"
exit /b %errorlevel%
'@
[IO.File]::WriteAllText((Join-Path $folder 'StreamDeck-Status.cmd'),($status -replace "\r?\n","`r`n"),[Text.Encoding]::ASCII)
$lines = Get-ChildItem -LiteralPath $folder -File | Sort-Object Name | ForEach-Object { (Get-FileHash -LiteralPath $_.FullName -Algorithm SHA256).Hash.ToLowerInvariant() + '  ' + $_.Name }
[IO.File]::WriteAllLines((Join-Path $folder 'SHA256SUMS.txt'),$lines,[Text.Encoding]::UTF8)
Compress-Archive -LiteralPath $folder -DestinationPath $archive -CompressionLevel Optimal
Get-Item -LiteralPath $archive | Select-Object FullName,Length
Get-FileHash -LiteralPath $archive -Algorithm SHA256
