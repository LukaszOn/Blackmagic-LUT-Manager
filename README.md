# Blackmagic LUT Manager

[Polska wersja](README.pl.md)

I wanted an easier way to switch between the SDR and HDR LUTs I use with my Blackmagic converter. I built this Windows app with help from AI so I could save those profiles and switch between them without opening Blackmagic Converters Setup every time.

The app imports 33×33×33 `.cube` files and uploads them over USB to a Blackmagic Design Micro Converter BiDirectional SDI/HDMI 12G. In **Converters**, select a profile, click **Upload**, and confirm the file and converter. You can also turn the LUT on or off separately for HDMI and SDI. Close Blackmagic Converters Setup before making changes.

## Download

- **Installer** `LUTManager-0.13.4-Setup.exe` installs for the current Windows user and adds a Start menu shortcut. You can also add a desktop shortcut.
- **Portable** Extract `LUTManager-0.13.4-windows-x64.zip` and run `LUTManager.exe`.

Both Windows x64 downloads and their SHA-256 checksums are on the [v0.13.4 release page](https://github.com/LukaszOn/Blackmagic-LUT-Manager/releases/tag/v0.13.4). The app opens in English by default. Choose **Settings → Language → Polski** to switch to Polish. Your settings, profiles and LUT library stay in `%LOCALAPPDATA%\LUTManager` when you update or uninstall.

## Compatibility

- Windows 10 or 11 x64 with [Microsoft Edge WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/).
- I tested one Micro Converter BiDirectional SDI/HDMI 12G with firmware **9.0.1** and the **Blackmagic MicroConverters 12.2.1.0** driver. The app also checks the driver's file checksum. Install the driver and WebView2 separately.
- Earlier hardware tests covered an upload, a visual comparison, and toggling both outputs. The app reads back the name after upload. Check the image on your monitor to verify the result.

Try the interface without hardware by running `.\LUTManager.exe gui --demo`. The [Stream Deck guide](docs/streamdeck.md) covers commands for the app window and diagnostics. Uploads require confirmation in the app.

This is my own project, independent of Blackmagic Design. It may behave differently on other setups. If you run into a problem, include your converter model, Windows version, firmware, driver version, and the steps to reproduce it. Remove serial numbers and private paths from logs before posting. [Report a problem](https://github.com/LukaszOn/Blackmagic-LUT-Manager/issues).

## Build from source

On Windows x64, install Go, Node.js and npm. The scripts use Go 1.26.10 and Wails v3.0.0-beta.34. Python and CGo are unnecessary.

```powershell
.\scripts\setup-wails.ps1
.\scripts\build.ps1
.\scripts\package.ps1
```

`build.ps1` builds the frontend, runs the tests and `go vet`, and writes the executable to `bin/LUTManager.exe`. Use NSIS to build the installer. [Installer instructions](docs/installer.md).

## Credits and licenses

Micolous's [blackmagic-firmware-re](https://github.com/micolous/blackmagic-firmware-re) project helped me research the converter. I also used [PyATEM](https://gitlab.com/MartijnBraam/pyatem) by Martijn Braam and the OpenAtem contributors to understand the USB protocol.

Dependency licenses are in [THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt). The application code currently has no separate license.
