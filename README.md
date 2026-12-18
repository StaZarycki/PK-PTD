# ptdsim: symulator routingu DV i LS (Go)

Projekt z Podstaw Transmisji Danych. Pełna specyfikacja jest w pliku
`Projekt PTD symulator routingu DV i LS (Go) – specyfikacja.md`.

Stan: **etap 4** (silnik symulacji, model sieci, naiwny router DV, demo count-to-infinity).

## Wymagania

Go 1.22 lub nowszy. Tylko biblioteka standardowa.

## Szybki start

```powershell
go test ./...
```

```powershell
go run ./cmd/ptdsim run -scenario configs/scenarios/cti-linear3.json
```

Drugie polecenie uruchamia demonstrację count-to-infinity na topologii A–B–C:
po zbieżności wypisuje tablice, zrywa łącze B–C w 300 s i pokazuje, jak metryki
A i B do C rosną co aktualizację (3, 4, 5, …) aż do `INF` = 16.

## Polecenia

| Polecenie | Działanie |
| --- | --- |
| `ptdsim run -scenario PLIK [-run I] [-events] [-horizon MS] [-o PLIK]` | Jeden przebieg scenariusza. Seed przebiegu to `seed + I`. `-events` dopisuje do śladu każde zdarzenie i każdą utraconą wiadomość. `-o` zapisuje wynik do pliku. |
| `ptdsim check -topology PLIK [-infinity N]` | Sprawdza topologię i wartość `INF` (zob. niżej). |

## Test determinizmu ręcznie

```powershell
go build -o ptdsim.exe ./cmd/ptdsim
```

```powershell
.\ptdsim.exe run -scenario configs/scenarios/ring5-lossy.json -events -o trace1.txt; .\ptdsim.exe run -scenario configs/scenarios/ring5-lossy.json -events -o trace2.txt; (Get-FileHash trace1.txt).Hash -eq (Get-FileHash trace2.txt).Hash
```

Ten sam test robi automatycznie `TestSameSeedGivesIdenticalTrace` w `internal/runner`.

## Struktura

| Pakiet | Zawartość |
| --- | --- |
| `internal/sim` | Wirtualny zegar (`Time` = 1 ms), kolejka zdarzeń z remisem po numerze kolejnym, strumienie PCG na łącze i węzeł. |
| `internal/net` | Topologia z JSON i jej walidacja, łącza (koszt, opóźnienie, jitter, utrata, up/down), epoka łącza (utrata w locie), FIFO. |
| `internal/router` | Kontrakt `Router` / `Env`. |
| `internal/router/dv` | Naiwny DV: Bellman-Ford, tylko aktualizacje okresowe co `T` z losowym przesunięciem startu. |
| `internal/runner` | Złożenie symulacji, ślad, scenariusze JSON. |
| `cmd/ptdsim` | Wiersz poleceń. |

## Formaty plików

Topologia (`configs/topologies/`): `nodes`, opcjonalnie `names`, `links` z polami
`a`, `b`, `cost` (domyślnie 1), `delayMs`, `jitterMs`, `loss`. Nieznane klucze są błędem.

Scenariusz (`configs/scenarios/`): jak w specyfikacji. Ścieżka `topology` jest
liczona względem katalogu pliku scenariusza. Zdarzenia: `linkDown`, `linkUp`, `setCost`.

## Wartość INF

`INF` jest w scenariuszu (`protocol.infinity`, domyślnie 16) i jest sprawdzana przy starcie:

- błąd, gdy `INF` nie jest większe od średnicy sieci (najdłuższej z najkrótszych tras), bo poprawne trasy byłyby uznane za nieosiągalne, np. linia z 20 węzłów przy `INF` = 16;
- ostrzeżenie, gdy `INF` nie jest większe od `(węzły − 1) × największy koszt`, bo po awarii objazd może dojść do `INF`.

## Uproszczenia przyjęte w etapie 4

- Awaria łącza jest wykrywana natychmiast przez oba końce; router od razu zapomina wektor od tego sąsiada.
- Wpis nieosiągalny zostaje w tablicy z metryką `INF` i bez następnego skoku (brak garbage collection z RIP).
- Do `Env` ze specyfikacji dodano `Rand()`: każdy router ma własny strumień losowy (potrzebny do przesunięcia timera).
- Awaria i powrót węzła, warianty DV i LS są w etapie 5.
