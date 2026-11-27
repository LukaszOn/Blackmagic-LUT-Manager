param([string]$Setup = '')
$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
if (-not $Setup) { $Setup = Join-Path $projectRoot '.cache/installer-smoke/LUTManager-Test-Setup.exe' }
$Setup = [IO.Path]::GetFullPath($Setup)
if (-not $Setup.StartsWith((Join-Path $projectRoot '.cache/installer-smoke') + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase)) {
    throw 'Use only the isolated SmokeTest build inside this workspace.'
}
$testRoot = Join-Path $projectRoot ('.cache/installer-smoke/run-' + [Guid]::NewGuid().ToString('N'))
$installDir = Join-Path $testRoot 'program files'
$demoRoot = Join-Path $testRoot 'demo data'
New-Item -ItemType Directory -Force -Path $testRoot | Out-Null
$registryRoot = [Microsoft.Win32.RegistryKey]::OpenBaseKey([Microsoft.Win32.RegistryHive]::CurrentUser, [Microsoft.Win32.RegistryView]::Registry64)
$appKey = 'Software\LUTManagerInstallerTest'
$uninstallKey = 'Software\Microsoft\Windows\CurrentVersion\Uninstall\LUTManagerInstallerTest'
$runKey = 'Software\LUTManagerInstallerTestRun'
foreach ($key in @($appKey, $uninstallKey, $runKey)) {
    $existing = $registryRoot.OpenSubKey($key)
    if ($existing) { $existing.Dispose(); throw "Existing installer test state: $key" }
}
$userConfig = Join-Path ([Environment]::GetFolderPath('LocalApplicationData')) 'LUTManager/config.json'
$appVersion = (Get-Content -Raw -LiteralPath (Join-Path $projectRoot 'frontend/package.json') | ConvertFrom-Json).version
$configBefore = if (Test-Path -LiteralPath $userConfig) { (Get-FileHash -LiteralPath $userConfig).Hash } else { '' }
$checks = [ordered]@{}
$demo = $null
function Run-Setup([string]$Arguments, [int]$Expected = 0) {
    $p = Start-Process -FilePath $Setup -ArgumentList $Arguments -WindowStyle Hidden -Wait -PassThru
    if ($p.ExitCode -ne $Expected) { throw "Setup exit $($p.ExitCode), expected $Expected" }
}
function Run-DemoCLI([string]$Command, [string]$Output) {
    $args = 'app ' + $Command + ' --demo --config-dir "' + $demoRoot + '"'
    $p = Start-Process -FilePath (Join-Path $installDir 'LUTManager.exe') -ArgumentList $args -WindowStyle Hidden -Wait -PassThru -RedirectStandardOutput $Output -RedirectStandardError ($Output + '.err')
    return $p.ExitCode
}
try {
    Run-Setup ('/S /D=' + $installDir)
    $installedExe = Join-Path $installDir 'LUTManager.exe'
    $uninstaller = Join-Path $installDir 'Uninstall.exe'
    if ((Get-FileHash -LiteralPath $installedExe).Hash -ne (Get-FileHash -LiteralPath (Join-Path $projectRoot 'bin/LUTManager.exe')).Hash) { throw 'Installed EXE differs from payload.' }
    $checks['install_payload'] = 'PASS'
    $reg = $registryRoot.OpenSubKey($uninstallKey)
    try { if (-not $reg -or $reg.GetValue('InstallLocation') -ne $installDir) { throw 'Uninstall registration missing.' } } finally { if ($reg) { $reg.Dispose() } }
    $shortcutFolder = Join-Path ([Environment]::GetFolderPath('Programs')) 'LUT Manager - installer test'
    if (-not (Test-Path -LiteralPath (Join-Path $shortcutFolder 'LUT Manager.lnk'))) { throw 'Start menu shortcut missing.' }
    if (Test-Path -LiteralPath (Join-Path ([Environment]::GetFolderPath('Desktop')) 'LUT Manager - installer test.lnk')) { throw 'Optional desktop shortcut enabled by default.' }
    $checks['registration_and_shortcuts'] = 'PASS'
    $keepFile = Join-Path $installDir 'user-file.keep'
    [IO.File]::WriteAllText($keepFile, 'Uninstaller must preserve unowned files.')

    $demo = Start-Process -FilePath $installedExe -ArgumentList ('gui --demo --background --config-dir "' + $demoRoot + '"') -WindowStyle Hidden -PassThru
    $ready = $false
    for ($attempt = 0; $attempt -lt 12; $attempt++) {
        Start-Sleep -Milliseconds 500
        if ($demo.HasExited) { throw 'Installed demo exited during startup.' }
        if ((Run-DemoCLI 'status' (Join-Path $testRoot 'demo-status.json')) -eq 0) { $ready = $true; break }
    }
    if (-not $ready) { throw 'Installed demo did not become ready.' }
    $snapshot = (Get-Content -Raw -LiteralPath (Join-Path $testRoot 'demo-status.json') | ConvertFrom-Json).data
    if (-not $snapshot.demo -or $snapshot.version -ne $appVersion -or $snapshot.language -ne "en") { throw 'Wrong installed runtime or mode.' }
    $checks['installed_demo_launch'] = 'PASS'
    Run-Setup ('/S /D=' + $installDir) 10
    $blocked = Start-Process -FilePath $uninstaller -ArgumentList ('/S _?=' + $installDir) -WindowStyle Hidden -Wait -PassThru
    if ($blocked.ExitCode -ne 10 -or -not (Test-Path -LiteralPath $installedExe)) { throw 'Uninstall did not refuse a running app.' }
    $checks['running_app_blocks_update_and_uninstall'] = 'PASS'
    if ((Run-DemoCLI 'quit' (Join-Path $testRoot 'demo-quit.json')) -ne 0) { throw 'Could not close demo.' }
    if (-not $demo.WaitForExit(10000)) { throw 'Demo did not exit.' }
    $demo = $null

    Run-Setup ('/S /D=' + $installDir)
    if (-not (Test-Path -LiteralPath $keepFile)) { throw 'Update removed unowned file.' }
    $checks['reinstall_preserves_files'] = 'PASS'
    $reg = $registryRoot.CreateSubKey($runKey)
    try {
        $reg.SetValue('LUTManager', '"' + $installedExe + '" gui --background')
        $reg.SetValue('OtherApp', 'preserve-this-value')
    } finally { $reg.Dispose() }
    $uninstall = Start-Process -FilePath $uninstaller -ArgumentList '/S' -WindowStyle Hidden -Wait -PassThru
    if ($uninstall.ExitCode -ne 0) { throw 'Uninstaller failed.' }
    for ($attempt = 0; $attempt -lt 40 -and (Test-Path -LiteralPath $installedExe); $attempt++) { Start-Sleep -Milliseconds 250 }
    if (Test-Path -LiteralPath $installedExe) { throw 'Program was not removed.' }
    if (-not (Test-Path -LiteralPath $keepFile) -or -not (Test-Path -LiteralPath (Join-Path $demoRoot 'demo/config.json'))) { throw 'Uninstall removed data or an unowned file.' }
    foreach ($key in @($appKey, $uninstallKey)) {
        $reg = $registryRoot.OpenSubKey($key)
        if ($reg) { $reg.Dispose(); throw "Uninstall left registry state: $key" }
    }
    $reg = $registryRoot.OpenSubKey($runKey)
    try { if ($reg.GetValue('LUTManager') -or $reg.GetValue('OtherApp') -ne 'preserve-this-value') { throw 'Autostart cleanup changed unrelated data.' } } finally { $reg.Dispose() }
    $registryRoot.DeleteSubKeyTree($runKey)
    if (Test-Path -LiteralPath $shortcutFolder) { throw 'Start menu test shortcuts remain.' }
    $checks['uninstall_preserves_data_and_cleans_owned_entries'] = 'PASS'
    $configAfter = if (Test-Path -LiteralPath $userConfig) { (Get-FileHash -LiteralPath $userConfig).Hash } else { '' }
    if ($configBefore -ne $configAfter) { throw 'Real user configuration changed.' }
    $checks['real_config_unchanged'] = 'PASS'
    [pscustomobject]@{checks=$checks;test_root=$testRoot;config_sha256=$configAfter} | ConvertTo-Json -Depth 4 | Tee-Object -FilePath (Join-Path $testRoot 'result.json')
} finally {
    if ($demo -and -not $demo.HasExited) {
        $null = Run-DemoCLI 'quit' (Join-Path $testRoot 'cleanup-quit.json')
        $null = $demo.WaitForExit(10000)
    }
    $registryRoot.Dispose()
}
