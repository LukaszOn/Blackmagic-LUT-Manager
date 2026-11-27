# Blackmagic LUT Manager 0.13.4

[Polska instrukcja](release.pl.md)

Blackmagic LUT Manager uploads LUTs over USB to the Blackmagic Design Micro Converter BiDirectional SDI/HDMI 12G. It runs locally on Windows 10 or 11 x64 with WebView2 and a compatible Blackmagic driver. [Download WebView2 from Microsoft](https://developer.microsoft.com/microsoft-edge/webview2/).

- **Portable** Extract the ZIP and run `LUTManager.exe`.
- **Installer** Run `LUTManager-0.13.4-Setup.exe`. It installs for the current user and adds a Start menu shortcut.

The app opens in English by default. Choose **Settings → Language → Polski** to switch to Polish. Settings, profiles and LUT copies live in `%LOCALAPPDATA%\LUTManager`. Close the app from the system tray before updating. If you use **Start with Windows**, turn it off before moving the EXE, then enable it from the new location.

## Upload a LUT

1. In **Library**, choose **Add profile** and select a 33×33×33 3D `.cube` file.
2. Close Blackmagic Converters Setup. In **Converters**, select the profile, click **Upload**, and confirm the file and target. This replaces the current LUT.
3. Check the image on your monitor. The app reads the name back from the converter. Use **LUT on outputs** to toggle the LUT separately for HDMI and SDI.

## Compatibility and support

Earlier upload and output tests used one converter with firmware 9.0.1 and Blackmagic MicroConverters driver 12.2.1.0. The app checks the driver's file checksum. Install WebView2 and the driver separately. Windows can take time to rediscover the converter after you reconnect USB. The app keeps checking for it in the background.

To try the interface without a converter, run `.\LUTManager.exe gui --demo`. The portable ZIP includes `streamdeck.md` for local app and status commands.

This project is independent of Blackmagic Design. If something fails, include your converter model, Windows version, firmware, driver version and steps to reproduce it. Remove serial numbers and private paths from logs before posting. [GitHub Issues](https://github.com/LukaszOn/Blackmagic-LUT-Manager/issues).

Thanks to [blackmagic-firmware-re](https://github.com/micolous/blackmagic-firmware-re) and [PyATEM](https://gitlab.com/MartijnBraam/pyatem) for the reference material. See `THIRD_PARTY_NOTICES.txt` for dependency licenses.
