# Blackmagic LUT Manager 0.13.3

Blackmagic LUT Manager to nieoficjalna aplikacja Windows do wgrywania LUT-ów przez USB do Micro Converter BiDirectional SDI/HDMI 12G. Aplikacja działa lokalnie. Do jej uruchomienia potrzebujesz Windows 10 lub 11 x64, WebView2 i zgodnego sterownika Blackmagic. Python jest zbędny. [Microsoft Edge WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/).

- **Portable** Rozpakuj ZIP i uruchom `LUTManager.exe`.
- **Instalator** Uruchom `LUTManager-0.13.3-Setup.exe`. Program pojawi się w menu Start. Instalacja dotyczy bieżącego użytkownika.

Profile, ustawienia i kopie LUT-ów są w `%LOCALAPPDATA%\LUTManager`. Przed aktualizacją zamknij aplikację, również w zasobniku. Jeśli przenosisz EXE do innego katalogu, wyłącz autostart przed przeniesieniem i włącz go z nowej lokalizacji.

Domyślnie aplikacja uruchamia się po angielsku. Aby zmienić język, wybierz **Settings → Language → Polski**.

## Wgrywanie LUT-a

1. W zakładce **Biblioteka** wybierz **Dodaj profil** i wskaż plik 3D `.cube` 33×33×33.
2. Zamknij Blackmagic Converters Setup. W zakładce **Konwertery** wybierz profil, kliknij **Wgraj** i potwierdź plik oraz konwerter. Wgranie zastępuje obecny LUT.
3. Sprawdź obraz na monitorze. Aplikacja porównuje nazwę odczytaną z urządzenia z oczekiwaną nazwą. Wiersz **LUT na wyjściach** pozwala osobno włączać LUT na HDMI i SDI.

## Zgodność i zgłoszenia

Dotychczasowe próby wgrywania i przełączania wyjść wykonano na jednym egzemplarzu z firmware 9.0.1 oraz sterownikiem Blackmagic MicroConverters 12.2.1.0 (konkretna suma SHA-256). Instalator nie zmienia sterownika. Po przepięciu USB Windows może chwilowo nie udostępnić konwertera. Aplikacja ponawia wykrywanie. Wgrywanie zawsze wymaga potwierdzenia.

Do sprawdzenia samego interfejsu możesz użyć `.\LUTManager.exe gui --demo`. Tryb demo symuluje operacje na konwerterze. W paczce portable instrukcja `streamdeck.md` opisuje lokalne komendy obsługi okna i statusu.

Jeśli coś nie działa, podaj model, wersje Windows, firmware i sterownika oraz kroki do odtworzenia. Z logu usuń numery seryjne i prywatne ścieżki. [GitHub Issues](https://github.com/LukaszOn/Blackmagic-LUT-Manager/issues).

Przy tworzeniu narzędzia pomogły materiały z projektu [blackmagic-firmware-re](https://github.com/micolous/blackmagic-firmware-re) i [PyATEM](https://gitlab.com/MartijnBraam/pyatem). Licencje zależności są w `THIRD_PARTY_NOTICES.txt`.