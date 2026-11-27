# Windows installer

Run `LUTManager-0.13.4-Setup.exe`. Choose **English** or **Polish** when the installer starts. Setup installs the app for the current user in `%LOCALAPPDATA%\Programs\LUTManager` by default. It adds a Start menu shortcut. The desktop shortcut is optional.

The app requires Windows 10 or 11 x64, WebView2 and a compatible Blackmagic MicroConverters driver. I tested driver version 12.2.1.0. Install WebView2 and the driver separately. [Microsoft Edge WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/).

Close the app from the system tray before installing an update or uninstalling. Settings, profiles and the LUT library stay in `%LOCALAPPDATA%\LUTManager`. If you move from the portable version, turn off **Start with Windows** before moving the EXE and enable it again in the installed app.

## Build and test

Build the app first. The installer uses NSIS 3.12. The build script accepts the path to `makensis.exe`.

```powershell
.\scripts\build-installer.ps1 -NSIS 'C:\Program Files (x86)\NSIS\makensis.exe'
.\scripts\build-installer.ps1 -NSIS 'C:\Program Files (x86)\NSIS\makensis.exe' -SmokeTest
.\scripts\test-installer.ps1
```

The smoke test uses its own directory, registry entries and Start menu shortcuts. It checks the installed executable, demo launch, update and uninstall behavior, and data retention. Neither build requires Python.
