# Blackmagic LUT Manager

[English README](README.md)

Szukałem wygodniejszego sposobu na zmianę LUT-ów w moim konwerterze Blackmagic. Chciałem zapisać osobne profile SDR i HDR i móc szybko wrócić do tego, którego akurat potrzebuję. Z pomocą AI zbudowałem aplikację na Windows do wgrywania LUT-ów przez USB do Blackmagic Design Micro Converter BiDirectional SDI/HDMI 12G.

Aplikacja importuje pliki `.cube` w rozmiarze 33×33×33 i przypisuje je do profili konwertera. W zakładce **Konwertery** wybierz profil, kliknij **Wgraj** i potwierdź plik oraz urządzenie. Możesz też osobno włączać LUT na wyjściach HDMI i SDI. Przed zmianą zamknij Blackmagic Converters Setup.

## Pobieranie

- **Instalator** `LUTManager-0.13.4-Setup.exe` dodaje skrót w menu Start i opcjonalny skrót na pulpicie. Instalacja dotyczy bieżącego użytkownika.
- **Portable** `LUTManager-0.13.4-windows-x64.zip` wystarczy rozpakować i uruchomić `LUTManager.exe`.

Oba pliki i ich sumy SHA-256 znajdziesz w [wydaniu 0.13.4](https://github.com/LukaszOn/Blackmagic-LUT-Manager/releases/tag/v0.13.4). Ustawienia, profile i kopie plików LUT są w `%LOCALAPPDATA%\LUTManager`. Aktualizacja i odinstalowanie zachowują te dane.

Domyślnie aplikacja uruchamia się po angielsku. Aby zmienić język, wybierz **Settings → Language → Polski**.

## Zgodność

- Windows 10 lub 11 x64 z [Microsoft Edge WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/).
- Jeden sprawdzony konwerter **Micro Converter BiDirectional SDI/HDMI 12G** z firmware **9.0.1** i sterownikiem **Blackmagic MicroConverters 12.2.1.0**. Program sprawdza też sumę pliku sterownika. Sterownik i WebView2 instalujesz osobno.
- Wcześniejsze próby na sprzęcie objęły wgranie LUT-a z porównaniem obrazu i zmianę obu przełączników wyjść. Potwierdzenie nazwy LUT-a po wgraniu oznacza, że konwerter zwrócił oczekiwaną nazwę. Obraz sprawdź na monitorze.
- Tryb demo (`.\LUTManager.exe gui --demo`) działa bez konwertera. [Komendy Stream Deck](docs/streamdeck.md) obsługują okno i diagnostykę. Zapis LUT-a potwierdzasz w aplikacji.

To mój niezależny projekt, bez powiązania z Blackmagic Design. Nie gwarantuję poprawnego działania na każdej konfiguracji. Jeśli coś nie działa, [zgłoś problem w GitHub Issues](https://github.com/LukaszOn/Blackmagic-LUT-Manager/issues). Podaj model konwertera, wersje Windows, firmware i sterownika oraz kroki do odtworzenia. Przed załączeniem logu usuń numery seryjne i prywatne ścieżki.

## Budowanie

Na Windows x64 potrzebujesz Go, Node.js i npm. Skrypty wybierają Go 1.26.10 i Wails 3 v3.0.0-beta.34. Python i CGo są zbędne.

```powershell
.\scripts\setup-wails.ps1
.\scripts\build.ps1
.\scripts\package.ps1
```

`build.ps1` buduje frontend, uruchamia testy i `go vet`, a potem zapisuje program w `bin/LUTManager.exe`. Instalator można zbudować osobno przy użyciu NSIS. [Instrukcja instalatora](docs/installer.md).

## Podziękowania i licencje

Przy pracy nad obsługą konwertera pomogły mi materiały z projektu [blackmagic-firmware-re](https://github.com/micolous/blackmagic-firmware-re) autorstwa micolous. Do zrozumienia protokołu USB korzystałem też z [PyATEM](https://gitlab.com/MartijnBraam/pyatem) Martijna Braama i współtwórców OpenAtem.

Licencje zależności są w [THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt). Kod aplikacji nie ma obecnie osobnej licencji.