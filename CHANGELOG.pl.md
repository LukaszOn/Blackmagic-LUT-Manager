# Zmiany

## 0.13.4

- Dodano informację o autorze w **Ustawienia → O aplikacji**.

## 0.13.3

- Ustawiono angielski jako domyślny język aplikacji, instalatora i dokumentacji.
- Dodano zapis wyboru języka w ustawieniach i polską wersję instalatora.
- Dodano angielskie nazwy skryptów Stream Deck i zachowano dotychczasowe nazwy.

## Instalator 0.13.2 r2 — 2026-11-27

- Naprawiono polskie znaki w opcji „Skrót na pulpicie” i pozostałych tekstach instalatora.

## Instalator 0.13.2 — 2026-11-27

- Dodano instalator `.exe` dla Windows x64, skrót w menu Start i opcjonalny skrót na pulpicie.
- Dodano odinstalowanie z zachowaniem profili, LUT-ów i ustawień.
- Instalator zatrzymuje aktualizację i odinstalowanie, gdy program jest uruchomiony.

## 0.13.2 — 2026-10-26

- Przeniesienie LUT-a do kosza zamyka potwierdzenie i pozostawia użytkownika w zakładce Pliki LUT.
- Ilustracja konwertera bliższa rzeczywistemu BiDirectional SDI/HDMI 12G: cienka metalowa obudowa, właściwe rozmieszczenie HDMI/SDI i oznaczenia modelu.

## 0.13.1 — 2026-10-26

- Naprawa konfliktu z Converters Setup: jego otwarty panel przy Cancel przywraca stary stan, cofając zewnętrzną zmianę HDMI/SDI.
- Blokada zmiany wyjść, gdy program producenta działa; sprawdzenie przed otwarciem USB i ponownie przed zapisem wartości. Czytelny komunikat w GUI.
- Okresowy odczyt metadanych i flag co około 10–15 s przy włączonym monitorze; zmiany zewnętrzne nie pozostają ukryte w cache.
- Test HDMI off/on i SDI on/off w GUI, każdorazowo potwierdzony w świeżo otwartym panelu Blackmagic. Test samoczynnego wykrycia zmiany z Setup.
- Wcześniejsze potwierdzenie sprzętowe 0.13.0 wycofane po zgłoszeniu użytkownika; szczegóły i zachowane dowody w raporcie poprawki.

## 0.13.0 — 2026-10-26

Historyczne wydanie z błędem współpracy z otwartym Converters Setup; zastąpione 0.13.1.

- Niezależne zaznaczenia LUT na HDMI i SDI przy każdym konwerterze.
- Rzeczywisty odczyt, pojedynczy zapis wybranego przełącznika i odczyt obu wyjść po zmianie.
- Potwierdzony na firmware 9.0.1 format 00/01; odrzucono niezgodne mapowania PyATEM 00/FF.
- Kontrola serialu, modelu, sterownika, firmware i oczekiwanego stanu; kolejka wspólna z uploadem, osobny proces i brak automatycznego retry.
- Stan nieznany/offline nie udaje odznaczonego wyjścia; sterowanie zablokowane do odczytu.
- Test sprzętowy HDMI wyłącz/włącz z potwierdzeniem obrazu przez użytkownika; SDI włącz/wyłącz z odczytem. Przywrócono HDMI włączone, SDI wyłączone, LUT bez ponownego uploadu.
- Instrukcja przeniesienia na drugi komputer z wymaganiami sterownika i oddzielnym katalogiem danych.

## 0.12.0 — 2026-10-25

- Wydanie użytkowe bez oznaczeń preview i eksperymentalne w interfejsie.
- Poprawne zakończenie pełnej sekwencji i odczytu nazwy jest raportowane jako name_confirmed, bez pozornego błędu licznika USB.
- Nieznana liczba bajtów USB nadal widoczna w diagnostyce; brak deklaracji zweryfikowanej zawartości/obrazu.
- Rzeczywiste błędy i przerwane zapisy nadal zatrzymują operację jako unverified, bez automatycznego retry.
- Ostrzejsza kontrola raportu końcowego: wszystkie żądania/bloki, nazwa, autoryzacja i zamknięcie.
- Automatyczny odczyt metadanych na starcie i po odzyskaniu połączenia, z odstępem po błędzie; bez automatycznego uploadu.
- Potwierdzenie użytkownika: prawidłowa zmiana TEST → HDR i poprawny obraz HDR względem Blackmagic Setup.
- Zachowane znane ograniczenie losowej enumeracji USB; dodatkowe próby odłożone na polecenie użytkownika.

## 0.11.0-preview — 2026-10-25

- Rzeczywisty przycisk Wgraj przy profilu konwertera i potwierdzenie konkretnego pliku/celu.
- Jednorazowe przygotowanie, ponowna walidacja profilu/pliku, serialu, firmware i nazwy LUT-a; postęp i przerwanie.
- Brak automatycznego zapisu przy wyborze, odświeżaniu, starcie i podłączeniu USB.
- Dodatkowa blokada zapisu dla każdej sesji natywnej, zwalniana po potwierdzonej operacji.
- Odczyt rzeczywistego stanu po zapisie; główne Odśwież odczytuje również metadane.
- Rozróżnienie wybranego i odczytanego profilu, bez deklaracji zweryfikowanego obrazu.
- Fizyczne ręczne przełączenia TEST → HDR PQ 1000 NIT przez użytkownika w GUI; nazwy potwierdzone.
- Trwała dostępność ręcznego zapisu włączona po osobnej jawnej zgodzie użytkownika.

## 0.10.0-preview — 2026-10-25

- Kontrolowana ścieżka pierwszego testu: jawne potwierdzenie nadpisania, profil, alias, serial i dokładny plik.
- Ponowne sprawdzenie firmware i obecnej nazwy LUT-a przed zapisem; odmowa przy zmianie stanu.
- Postęp i końcowy raport JSONL z osobnego procesu, ograniczenia rozmiaru i timeout.
- Brak kompletnego wyniku oznacza stan niezweryfikowany; bez automatycznych ponowień.
- Testy wykonania korzystają z atrap, bez USB; aktualna kompilacja nadal blokuje zapis.
- Ponownie potwierdzono odczytowe przygotowanie rzeczywistego konwertera.
- Po osobnej zgodzie wykonano jedną próbę fizycznego uploadu w specjalnym EXE: pełna sekwencja i zgodna nazwa, wynik unverified; obraz nieoceniony. Specjalny EXE usunięto, zwykłe wydanie nadal blokuje zapis.

## 0.9.0-preview — 2026-10-25

- Natywny adapter pakietów LUT przez istniejący sterownik, z dwiema blokadami fizycznego zapisu.
- Sprawdzenie przygotowania profilu `devices prepare-upload` w osobnym procesie EXE.
- Zachowanie uchwytu od wyboru po serialu do odczytu metadanych i ponownego potwierdzenia tożsamości.
- Pakiety powiązane z dokładnymi danymi planu; odmowa podmiany payloadu, ticketów i innych komend.
- Rozróżnienie bajtów potwierdzonych przez transport od potwierdzonego tylko rozmiaru bufora sterownika.
- Limity danych procesu, kontrola PID/raportu, timeout i przerwanie wejścia; brak automatycznych ponowień.
- Fizycznie potwierdzono przygotowanie odczytowe jednego konwertera; upload/obraz nadal nieprzetestowane.

## 0.8.0-preview — 2026-10-25

- Niezależny rdzeń protokołu uploadu 33³: 36 bloków danych, zapis nazwy i odczyt kontrolny.
- Kolejka per serial, postęp, timeouty, anulowanie, obsługa niepełnych transferów i rozłączenia.
- Brak automatycznych ponowień; stan niezweryfikowany po próbie zapisu zakończonej błędem.
- Blokada dalszych operacji, jeśli nie udało się zamknąć sesji.
- Symulator w pamięci, przycisk z postępem/anulowaniem w demo, komendy IPC wyłącznie do symulacji.
- Świeża walidacja i odczyt CUBE pod blokadą biblioteki przed pakowaniem.
- Natywny adapter zapisu nadal niedostępny; fizyczne USB pozostaje tylko odczytowe.

## 0.7.0-preview — 2026-10-25

- Jeden złoty przycisk „Dodaj profil”, wybór/import LUT-a w formularzu.
- Ustawienia konwertera z bezpośrednią edycją nazwy i wyraźnymi grupami.
- Diagnostyka z boczną nawigacją, sekcjami danych i przyciskiem powrotu.
- Biblioteka: Profile, Pliki LUT i Kosz; przenoszenie pliku do kosza i przywracanie przez 30 dni.
- Trwały termin usunięcia, blokada przywrócenia po terminie, automatyczne czyszczenie wygasłych plików.
- Zachowanie profili przy usunięciu pliku, wyłączenie niedostępnego profilu z wyboru.
- Blokada biblioteki między procesami GUI/CLI podczas operacji plikowych na Windows.

## 0.6.0-preview — 2026-10-25

- Edycja nazwy, etykiety, konwertera i pliku LUT w istniejącym profilu.
- Usuwanie profilu z potwierdzeniem, bez kasowania lokalnego pliku LUT.
- Ochrona przed kolizją nazw i nadpisaniem równoległej edycji.
- Automatyczne zapamiętywanie wykrytych konwerterów po potwierdzonym serialu USB.
- Zachowanie aliasów i profili po ponownym wykryciu urządzenia.
- Równe, jednakowe strzałki list wyboru. Operacje profili pozostają lokalne.

## 0.5.3-preview — 2026-10-25

- Ciche anulowanie systemowego importu; rzeczywiste błędy nadal zgłaszane.
- Kompaktowe wiersze wszystkich konwerterów z niezależnymi listami profili.
- Jedna pozycja na LUT w Bibliotece; nadanie nazwy bezpośrednio po imporcie.
- Czytelna nazwa profilu po jednoznacznym dopasowaniu odczytanej nazwy LUT-a, dokładna nazwa w podpowiedzi.
- Wybór lokalny oddzielony od odczytu urządzenia; upload pozostaje niedostępny.

## 0.5.2-preview — 2026-10-25

- Przywrócona ilustracja konwertera; ustawienia urządzenia pod kołem zębatym.
- Usunięte rozwijane informacje pliku i profilu oraz widoczne sumy SHA-256.
- Ścieżka pliku jako podpowiedź nazwy, dostępna myszą i klawiaturą.
- Serial, czasy odczytów, sprawdzanie lokalnych plików i historia w osobnej Diagnostyce.
- Zakres operacji USB bez zmian.

## 0.5.1-preview — 2026-10-25

- Prostszy interfejs: dwie główne zakładki, profile przy konwerterze, ustawienia pod ikoną.
- Szczegóły urządzeń, profili, plików i historia rozwijane na żądanie.
- Usunięto ilustrację sprzętu, boczny panel, stopkę i powtarzające się objaśnienia.
- Krótkie potwierdzenia znikają automatycznie; błędy pozostają dostępne.
- Bez zmian protokołu USB i dostępnych operacji sprzętowych.

## 0.5.0-preview — 2026-10-25

- Trwałe ustawienia odświeżania i zamykania okna do zasobnika.
- Opcjonalny autostart w zasobniku po zalogowaniu; domyślnie wyłączony.
- Lokalne komendy `app` dla działającego GUI, Windows Named Pipe z ACL użytkownika,
  kontrolą tożsamości obu procesów, limitami danych i timeoutami.
- Menu zasobnika: profile, ustawienia, odświeżenie i ostatnie profile (walidacja pliku).
- Paczka portable z instrukcjami, sumami SHA-256 i wrapperami Stream Deck.
- Upload LUT-a pozostaje niedostępny. Nie zmieniono protokołu USB ani sterowników.

## 0.4.0-preview — 2026-10-25

- Pierwsze GUI Wails/React: konwertery, biblioteka CUBE 33³, profile, ustawienia.
- Fizyczny odczyt firmware/nazwy/LUT przez dotychczasowy sterownik Blackmagic.
- Osobny tryb demo, zasobnik, pojedyncza instancja i CLI w jednym EXE.
