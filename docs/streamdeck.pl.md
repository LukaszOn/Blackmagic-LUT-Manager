# Stream Deck i lokalne komendy

Najpierw uruchom LUTManager.exe. Komendy `app` przekazują zadanie do tego samego
procesu GUI przez Named Pipe bieżącego użytkownika Windows; nie uruchamiają
kolejnego monitora. Nie ma portu HTTP, usługi systemowej ani konta w chmurze.

```powershell
.\LUTManager.exe app show
.\LUTManager.exe app settings
.\LUTManager.exe app profiles
.\LUTManager.exe app status
.\LUTManager.exe app refresh
.\LUTManager.exe app read --alias 'BiDirectional SDI/HDMI 12G'
.\LUTManager.exe app check-profile --name 'LG OLED SDR'
.\LUTManager.exe app quit
```

`status` pobiera ostatnią migawkę (sprawdź `checked_at`), `refresh` wykonuje nowy
odczyt dostępności. `read` odczytuje dane wybranego serialu przez zapisany alias.
`check-profile` sprawdza wyłącznie lokalny plik i powiązanie. Nic nie wgrywa LUT-a.
Odpowiedź JSON zawiera `pid` procesu wykonującego zadanie, `code`, `data` lub `error`.

Paczka portable zawiera także angielskie skrypty `StreamDeck-Show.cmd` i `StreamDeck-Profiles.cmd`.
Dotychczasowe nazwy nadal działają. Są to pliki `StreamDeck-Pokaz.cmd`, `StreamDeck-Status.cmd`
i `StreamDeck-Profile.cmd`. Przypisz wybrany plik do akcji otwierającej plik/program
w Stream Decku. Pozostaw wrapper obok EXE. Komenda Status zapisuje ostatnią
odpowiedź w `%LOCALAPPDATA%\LUTManager\streamdeck-status.json`; błędy trafiają do
`streamdeck-status.err`. Skrypty pokazania i profili nie modyfikują konfiguracji.
Możesz też wywołać powyższe komendy z narzędzia obsługującego argumenty procesu.
Fizycznych przycisków Stream Deck nie testowano — testowano komendy EXE.

| Kod wyjścia | Znaczenie |
|---|---|
| 0 | Komenda zakończona (status snapshot nie gwarantuje online) |
| 1 | Błąd operacji, np. nieznany profil/alias lub odczyt USB |
| 2 | Błędna lub niedozwolona komenda/argument |
| 3 | Anulowanie/timeout po stronie usługi |
| 4 | Brak działającego GUI, niedostępny kanał lub timeout klienta |
| 5 | Zapis LUT (`apply`) jest niedostępny; zero operacji USB |

Komenda nie ponawia automatycznie operacji. Limit klienta wynosi 50 s,
obsługi IPC 45 s; odczyty nadal mają własne krótsze timeouty i kolejkę.
Do odizolowanego demo użyj `gui --demo --config-dir C:\Test` i np.
`app status --demo --config-dir C:\Test`. Rzeczywista aplikacja i demo mają
osobne kanały i osobne dane. Starsze komendy `devices ...`, `luts ...`,
`profiles ...` pozostają samodzielnymi narzędziami diagnostycznymi — dla
przycisków sterujących uruchomioną aplikacją używaj `app ...`.

Nie ma jeszcze przełączania LUT-a przyciskiem Stream Deck ani skrótów globalnych.
`apply` jawnie odmawia, także gdy GUI nie jest uruchomione. Wersja 0.11.0 umożliwia
ręczne wgrywanie w oknie aplikacji przez Wgraj i potwierdzenie pliku/celu.

## Test symulacji — 0.8.0-preview

Tylko dla uruchomionego demo z istniejącym lokalnym profilem:

```powershell
.\LUTManager.exe gui --demo
.\LUTManager.exe app simulate-profile --demo --name 'Test SDR' --alias 'Reference monitor'
.\LUTManager.exe app status --demo
.\LUTManager.exe app cancel-simulation --demo --alias 'Monitor referencyjny'
```

`simulate-profile` zwraca kod 0 po przyjęciu zadania, przed jego zakończeniem.
Postęp i końcowy wynik są w `data.uploads[serial]` odpowiedzi `app status`.
`running: false` oznacza koniec; sprawdź `result.state`, `error` i `result.mode`.
`name_confirmed` w symulacji potwierdza wyłącznie nazwę w modelu pamięciowym.
`hardware_verified` pozostaje false. Anulowanie po próbie zapisu może dać
`unverified` — zadanie nie jest automatycznie ponawiane.
Obie komendy są odrzucane w zwykłej instancji; nie uruchamiają zapisu USB.
