# Stream Deck and local commands

[Polska instrukcja](streamdeck.pl.md)

Start `LUTManager.exe` first. The `app` commands send requests to the running app over a local Windows named pipe scoped to the current user.

```powershell
.\LUTManager.exe app show
.\LUTManager.exe app profiles
.\LUTManager.exe app settings
.\LUTManager.exe app status
.\LUTManager.exe app refresh
.\LUTManager.exe app read --alias 'BiDirectional SDI/HDMI 12G'
.\LUTManager.exe app check-profile --name 'Monitor SDR'
.\LUTManager.exe app quit
```

Use `status` to read the latest snapshot (see `checked_at`), `refresh` for a new availability check, and `read` to read metadata for a converter by its saved alias. `check-profile` validates the local LUT file and profile binding. Upload the LUT from the app and confirm the target there.

For Stream Deck, assign `StreamDeck-Show.cmd`, `StreamDeck-Profiles.cmd`, or `StreamDeck-Status.cmd` to an Open action. Keep the script next to `LUTManager.exe`. The status script writes `streamdeck-status.json` and `streamdeck-status.err` in `%LOCALAPPDATA%\LUTManager`. Older shortcuts using `StreamDeck-Pokaz.cmd` or `StreamDeck-Profile.cmd` still work with this ZIP. Testing covered the CLI commands. Physical Stream Deck buttons still need a check.

| Exit code | Meaning |
| --- | --- |
| 0 | Command completed. A status snapshot may still show the device offline. |
| 1 | Operation failed, for example because the alias was unknown. |
| 2 | Invalid command or arguments. |
| 3 | The app timed out or cancelled the operation. |
| 4 | The GUI is not running, IPC is unavailable, or the client timed out. |
| 5 | LUT upload via `apply` is unavailable. |

For an isolated demo, use `.\LUTManager.exe gui --demo --config-dir 'C:\LUTManager-Demo'` and pass the same `--demo --config-dir` options to `app` commands.
