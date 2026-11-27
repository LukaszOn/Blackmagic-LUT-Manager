# Lokalne dane testowe

`go run scripts/generate-fixtures.go` generuje w `testdata/generated/`:

- `identity-33.cube`: 35 937 punktów, R zmienia się najszybciej, następnie G i B.
- `invalid-size-17.cube`: nieobsługiwany rozmiar.
- `incomplete-33.cube`: brak wymaganej liczby wierszy.

Generator nie nadpisuje zmienionego pliku. Dane nie pochodzą z repozytorium PyATEM
ani z urządzenia. Służą testom programowym, nie są potwierdzeniem poprawności obrazu
na konwerterze. Generator nie jest komendą produktu i nie trafia do EXE.
