# Instalator Windows

Uruchom `dist/LUTManager-0.13.2-Setup-r2.exe`. Instalator po polsku pozwala wybrać
folder programu i dodać skrót na pulpicie. Skrót w menu Start jest domyślny.
Instalacja dotyczy bieżącego użytkownika, bez uprawnień administratora.
Domyślny folder to `%LOCALAPPDATA%\Programs\LUTManager`.

Przed aktualizacją zamknij aplikację również w zasobniku. Instalator odmówi
podmiany plików uruchomionego programu. Wgrywanie LUT-a trzeba wcześniej zakończyć.

Program wymaga Windows 10 lub 11 x64, WebView2 oraz zgodnego sterownika Blackmagic.
Sprawdzony transport używa MicroConverters 12.2.1.0. Instalator nie pobiera
WebView2 ani sterownika. [WebView2 jest dostępny u Microsoft](https://developer.microsoft.com/microsoft-edge/webview2/).

Profile i biblioteka zostają w `%LOCALAPPDATA%\LUTManager`. Aktualizacja oraz
odinstalowanie zachowują te dane. Odinstalowanie usuwa tylko pliki programu,
jego skróty i własny wpis autostartu, jeśli wskazuje tę instalację.
Jeśli wcześniej korzystano z autostartu wersji portable, wyłącz go przed
przeniesieniem i włącz ponownie w zainstalowanej aplikacji.

## Budowanie

Używany kompilator to NSIS 3.12 w katalogu `.tools/installer/nsis-3.12`.
Można też podać ścieżkę do `makensis.exe` przez parametr `-NSIS`.
Kompilator jest narzędziem deweloperskim i nie trafia do instalowanego programu.
Instalator używa kompresji zlib i zawiera licencje NSIS w `LICENSE-INSTALLER.txt`.

Archiwum kompilatora ma SHA-256
`56581f90db321581c5381193d796fffcf2d24b2f8fed2160a6c6a3baa67f2c4f`,
zgodny z [sumą opublikowaną przez NSIS](https://sourceforge.net/projects/nsis/files/NSIS%203/3.12/nsis-3.12.zip/download).

Po zbudowaniu aplikacji:

```powershell
.\scripts\build-installer.ps1 -OutputFile dist/LUTManager-0.13.2-Setup-r2.exe
```

Skrypt zapisuje instalator w `dist` oraz osobny plik `.sha256`. Nie nadpisuje
istniejącego instalatora. Inną ścieżkę można podać przez `-OutputFile`.
Budowanie i uruchomienie nie wymagają Pythona.

## Test instalatora

```powershell
.\scripts\build-installer.ps1 -SmokeTest
.\scripts\test-installer.ps1
```

Test używa osobnego katalogu w `.cache/installer-smoke`, testowych kluczy HKCU
i skrótów z dopiskiem `installer test`. Sprawdza instalację, identyczność EXE,
uruchomienie demo, odmowę aktualizacji i odinstalowania podczas pracy, ponowną
instalację oraz zachowanie danych po odinstalowaniu. Nie komunikuje się z USB.

Źródła instalatora są w `installer/LUTManager.nsi`. Ikona odpowiada znakowi
aplikacji; odtwarza ją `scripts/generate-installer-icon.go`.
