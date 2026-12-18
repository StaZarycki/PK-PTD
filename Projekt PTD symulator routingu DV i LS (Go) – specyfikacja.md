# Projekt PTD: symulator routingu DV i LS (Go) – specyfikacja

Dec 17, 2026 · @Stanisław Zarycki

## Kontekst i wymagania

Jednoosobowy projekt zaliczeniowy z przedmiotu Podstawy Transmisji Danych (PTD), Politechnika Krakowska, informatyka w trybie niestacjonarnym, semestr zimowy 2026/27. Autor: Stanisław Zarycki. Ten dokument jest bazą wiedzy projektu w Claude: opisuje decyzje i specyfikację, na których mają opierać się kolejne rozmowy i kod.

**Wymagania z karty tematów PTD.** Dopuszczalne formy to symulator (dowolna technologia i język), aplikacja interaktywna albo referat lub prezentacja. Produktem końcowym jest opracowanie (dokumentacja) w formie dokumentu. Temat można później rozwinąć w pracę dyplomową.

**Wybrany temat.** Routing: temat 16 (wektor odległości), 17 (stan łącza), 18 (pętla routingu w wektorze odległości) i 19 (algorytm Dijkstry) w jednym projekcie. Język: Go.

| Etap | Termin | Co się dzieje |
| --- | --- | --- |
| 1 | 17.10.2026 | Prezentacja tematów |
| 2 | 05.12.2026 | Wydanie tematu |
| 3 | 12.12.2026 | Harmonogram wgrany na Deltę (zrobiony) |
| 4 | 19.12.2026 | Ok. 25% projektu |
| 5 | 09.01.2027 | Ok. 75% projektu |
| 6 | 30.01.2027 | Oddanie projektu i dokumentacji (prezentacja) |

**Czego nie wiadomo (do ustalenia z prowadzącym).**

- Kryteria oceny. Zakładam, że liczy się działające demo i dokumentacja, a nie sam wynik pomiarów.
- Czy połączenie tematów 16-19 jest akceptowane i pod jakim numerem się je zapisuje (być może jako temat 20, własna propozycja).
- Czy projekt jest pokazywany na żywo i czy dokumentacja ma wymagany wzór, język lub limit objętości.

## Cel i zakres

Celem jest symulator zdarzeń dyskretnych w Go, w którym routery uruchamiają protokoły wektora odległości (DV) i stanu łącza (LS), a użytkownik może zrywać i przywracać łącza i obserwować, jak sieć dochodzi do zbieżności.

**W zakresie:**

- silnik symulacji z wirtualnym zegarem i powtarzalnymi wynikami (ten sam seed daje ten sam przebieg),
- model sieci: węzły, łącza z kosztem, opóźnieniem, prawdopodobieństwem utraty i stanem up/down,
- router DV: Bellman-Ford rozproszony, aktualizacje okresowe i wyzwalane, split horizon, poisoned reverse, z włączanymi przełącznikami,
- router LS: LSA z numerami sekwencyjnymi, flooding, baza LSDB, Dijkstra,
- demonstracja count-to-infinity i pętli routingu na prostych topologiach (temat 18),
- porównanie tras wyliczonych przez routery z poprawnymi trasami liczonymi centralnie (ground truth),
- metryki: czas zbieżności, liczba wiadomości i bajtów, czas trwania pętli i czarnych dziur,
- tryb interaktywny (praca krokowa, podgląd tablic routingu, ręczne zdarzenia) i tryb wsadowy z zapisem do CSV,
- dokumentacja końcowa: opis, instrukcja obsługi, wejścia i wyjścia, wnioski.

**Poza zakresem** (nie rozszerzać, dopóki wszystko powyżej nie działa):

- OSPF z obszarami, BGP, routing wielościeżkowy (ECMP) jako funkcja, a nie tylko jako przypadek brzegowy w porównaniu tras,
- pełne odwzorowanie formatów pakietów RIP lub OSPF,
- sieć na prawdziwych gniazdach i goroutine’ach w czasie rzeczywistym,
- graficzny interfejs inny niż terminalowy.

## Decyzje projektowe

Symulator zdarzeń dyskretnych w jednym wątku jest rdzeniem projektu, bo tylko on daje powtarzalne pomiary i pozwala zatrzymać sieć w dowolnym momencie do pokazania.

| Decyzja | Wybór | Uzasadnienie |
| --- | --- | --- |
| Język | Go (1.22 lub nowszy) | Dopuszczalny przez prowadzącego, znany autorowi. Rust nie da zysku, bo symulator jest jednowątkowy i wydajność nie jest wąskim gardłem. |
| Model wykonania | Jedna goroutine, wirtualny zegar, kolejka zdarzeń (`container/heap`) | Scheduler Go i czas rzeczywisty dają wyniki niedeterministyczne. Tryb na goroutine’ach można dodać na końcu, tylko do pokazu. |
| Czas | `int64`, 1 jednostka = 1 ms | Brak błędów zaokrągleń floatów, dokładne porównywanie zdarzeń. |
| Kolejność zdarzeń o tym samym czasie | Klucz: (czas, numer kolejny nadany przy wstawieniu) | Deterministyczny remis, ten sam przebieg przy tym samym seedzie. |
| Losowość | `math/rand/v2` z generatorem PCG; osobny strumień na łącze, wyprowadzony z jednego seeda | Zmiana jednego łącza nie przesuwa losowań pozostałych. |
| Zależności | Tylko biblioteka standardowa w rdzeniu; Bubble Tea tylko dla opcjonalnego TUI | Mniej ryzyka, łatwiejszy build i opis w dokumentacji. |
| Formaty plików | JSON (topologia, scenariusz), CSV (wyniki) | `encoding/json` i `encoding/csv` ze standardowej biblioteki. |

**Pułapka, która psuje determinizm w Go:** kolejność iteracji po `map` jest losowa. Nigdy nie iterować po mapie w kodzie, który wpływa na zdarzenia, tablice routingu lub wyjście. Klucze należy posortować albo trzymać dane w slice’ach indeksowanych numerem węzła. Test regresyjny: dwa uruchomienia z tym samym seedem muszą dać identyczny plik wyjściowy (bajt w bajt).

## Architektura

Projekt to jeden moduł Go z pięcioma pakietami wewnętrznymi. Zależności idą w jedną stronę: `sim` nie zna sieci, `net` nie zna protokołów, `router` nie zna interfejsu użytkownika. Dzięki temu DV i LS działają na identycznym modelu sieci, a porównanie jest uczciwe.

| Pakiet | Odpowiada za |
| --- | --- |
| `internal/sim` | Wirtualny zegar, kolejka zdarzeń, strumienie RNG. |
| `internal/net` | Węzły, łącza (koszt, opóźnienie, utrata, up/down), dostarczanie wiadomości jako zdarzeń, generatory topologii (liniowa, pierścień, siatka, losowa), wczytywanie z JSON. |
| `internal/router` | Interfejs `Router` i dwie implementacje: `dv` oraz `ls`. |
| `internal/metrics` | Ground truth (Dijkstra liczony centralnie), wykrywanie zbieżności, liczniki wiadomości i bajtów, wykrywanie pętli i czarnych dziur. |
| `internal/runner` | Scenariusze z pliku, uruchamianie wielu przebiegów, zapis CSV. |
| `internal/ui` | Tryb interaktywny (najpierw prosty CLI, TUI opcjonalnie). |
| `cmd/ptdsim` | Punkt wejścia, flagi, wybór trybu. |

Router jest maszyną stanów reagującą na trzy rodzaje zdarzeń i nie ma dostępu do niczego poza środowiskiem, które dostaje od symulatora. To jest główny kontrakt projektu:

```go
// Package sim: virtual time and the event queue.
type Time int64 // 1 unit = 1 ms of virtual time

// Package router: the only things a router may do.
type NodeID int

type Message interface {
	SizeBytes() int // used for byte accounting in metrics
}

type Neighbor struct {
	ID   NodeID
	Cost int
}

type Env interface {
	Now() sim.Time
	Send(to NodeID, msg Message)             // delivered after link delay, may be lost
	SetTimer(delay sim.Time, tag int)        // fires OnTimer(tag)
	Neighbors() []Neighbor                   // only links that are currently up
}

type Route struct {
	NextHop NodeID
	Metric  int
}

type Router interface {
	Start(env Env)
	OnMessage(from NodeID, msg Message)
	OnTimer(tag int)
	OnLinkChange(neighbor NodeID, up bool, cost int)
	Table() map[NodeID]Route // read-only snapshot, used by metrics and UI
}
```

Zwracana mapa `Table()` służy tylko do odczytu punktowego. Metryki i UI muszą przechodzić po niej w posortowanej kolejności kluczy (zob. pułapka z iteracją po mapach w sekcji Decyzje projektowe).

## Model sieci i zdarzeń

Sieć to graf nieskierowany z łączami dwukierunkowymi. Każdy router zna tylko swoich sąsiadów i koszty łączy do nich; resztę sieci poznaje z wiadomości protokołu.

**Łącze** ma cztery parametry: koszt (liczba całkowita ≥ 1, domyślnie 1), opóźnienie w ms (stałe plus opcjonalny jitter), prawdopodobieństwo utraty wiadomości (0 do 1) i stan up/down.

| Zdarzenie | Skutek |
| --- | --- |
| `MessageDelivery` | Wiadomość dociera do routera, jeśli łącze nadal działa i nie było w międzyczasie awarii. Wywołuje `OnMessage`. |
| `TimerFire` | Wywołuje `OnTimer(tag)` na routerze, który ustawił timer. |
| `LinkChange` | Zmienia stan lub koszt łącza. Oba końce dostają `OnLinkChange` w tej samej chwili. |
| `NodeFail` i `NodeRecover` | Awaria: wszystkie łącza węzła przechodzą w stan down, a jego stan jest kasowany. Powrót: łącza wracają, a router startuje od zera (`Start`). |

**Zasady dostarczania wiadomości:**

1. W chwili `Send` wiadomość jest odrzucana, gdy łącze jest down albo wylosowana utrata się powiodła. W przeciwnym razie powstaje zdarzenie dostarczenia po czasie opóźnienia.
2. Wiadomość w locie jest tracona, jeśli łącze zostało zerwane przed dostarczeniem. Implementacja: licznik “epoki” łącza zwiększany przy każdej zmianie stanu, porównywany w chwili dostarczenia.
3. Kanał jest FIFO. Przy jitterze czas dostarczenia nie może być wcześniejszy niż czas poprzedniej wiadomości w tym samym kierunku.

**Przyjęte uproszczenie:** awaria łącza lub węzła jest wykrywana natychmiast przez sąsiadów (wykrycie na warstwie łącza danych). Protokóły hello i czasy martwego sąsiada są rozszerzeniem poza zakresem. Trzeba to napisać w dokumentacji, bo wpływa na bezwzględne czasy zbieżności.

**Rozmiary wiadomości to założenie modelu**, nie dane z RFC. Proponowane: DV 4 B nagłówka i 4 B na wpis (cel i metryka), LSA 8 B nagłówka (źródło i numer sekwencyjny) i 4 B na sąsiada (id i koszt). Liczy się stosunek między protokołami, więc ważne jest, by oba stosowały tę samą konwencję i by była opisana.

## Protokół wektora odległości (DV)

Router DV to rozproszony algorytm Bellmana-Forda. Każdy router przechowuje ostatni wektor odebrany od każdego sąsiada i z nich wylicza własną tablicę:

```latex
D_x(y) = \min_{v \in N(x)} \{\, c(x,v) + D_v(y) \,\}
```

Tablicę przelicza się przy odebraniu wektora i przy zmianie łącza. Jeśli tablica się zmieniła, router wysyła aktualizację (wyzwalaną). Dodatkowo co `T` wysyła pełną tablicę (okresowo).

**Stan routera:** `neighborVec[sasiad][cel]` (ostatni odebrany wektor), `table[cel]` (metryka i następny skok), `INF` (wartość “nieosiągalny”).

**Wiadomość:** `DVUpdate{Entries []{Dest, Metric}}`, wpisy posortowane po `Dest`.

**Parametry (wszystkie w konfiguracji):**

| Parametr | Wartość domyślna | Uwagi |
| --- | --- | --- |
| `INF` | 16 | Jak w RIP. Musi być większe od najdłuższej prawidłowej trasy w topologii (liczba skoków razy największy koszt), inaczej poprawne trasy będą uznane za nieosiągalne. Symulator powinien to sprawdzać przy wczytywaniu topologii. |
| `T` (interwał okresowy) | 30 000 ms | Początkowe przesunięcie każdego routera losowe w `[0, T)`, żeby routery nie synchronizowały się. |
| Opóźnienie wyzwalanej aktualizacji | 0 ms lub losowe 1000-5000 ms | RFC 2453 zaleca losowe opóźnienie, by ograniczyć burze aktualizacji. Warto zmierzyć oba warianty. |

**Remisy:** przy równych metrykach przez różnych sąsiadów wygrywa sąsiad o najmniejszym `NodeID`.

**Warianty (niezależne przełączniki w konfiguracji):**

1. Naiwny: tylko aktualizacje okresowe.
2. Wyzwalane aktualizacje.
3. Split horizon: router nie ogłasza trasy sąsiadowi, od którego się jej nauczył (następny skok równy sąsiadowi).
4. Poisoned reverse: router ogłasza taką trasę z metryką `INF` zamiast jej nie ogłaszać. Wzajemnie wyklucza się ze split horizon.

Hold-down i timery ważności tras (timeout, garbage collection z RIP) są poza zakresem, bo awarie wykrywane są natychmiast.

**Scenariusze demonstracyjne (temat 18):**

- **Count-to-infinity, wariant naiwny.** Topologia liniowa A–B–C, wszystkie koszty 1. Zerwanie łącza B–C. B uznaje, że C jest osiągalne przez A (A ogłasza C z metryką 2), A dostaje od B metrykę 3, i tak metryki rosną co aktualizację do `INF`. Split horizon eliminuje ten przypadek.
- **Pętla trzech węzłów, w której split horizon i poisoned reverse zawodzą.** Trójkąt A, B, C ze wszystkimi kosztami 1 oraz węzeł X dołączony tylko do A. Zerwanie łącza X–A, przy czym łącze A–C ma większe opóźnienie niż A–B, żeby B zdążył usłyszeć od C tracącą trasę do X, zanim dotrze do niego `INF` od A. Powstaje pętla A, B, C. Dokładny przebieg zależy od czasów, więc opóźnienia i ewentualne straty trzeba dobrać eksperymentalnie w symulatorze; nie zakładać, że zadziała od pierwszej konfiguracji.

## Protokół stanu łącza (LS)

Każdy router ogłasza całej sieci listę swoich łączy (LSA), zbiera ogłoszenia wszystkich węzłów w bazie LSDB i sam liczy trasy algorytmem Dijkstry. Ten model jest uproszczoną wersją OSPF (RFC 2328) bez obszarów, bez wyboru routera desygnowanego i bez starzenia LSA.

**Wiadomości:**

- `LSA{Origin, Seq, Links []{Neighbor, Cost}}`, wśród `LSUpdate` (jedna lub wiele LSA).
- `LSAck{Origin, Seq}`, potwierdzenie odbioru.

**Zachowanie routera:**

1. **Wygenerowanie własnej LSA** przy starcie i przy każdej zmianie łącza sąsiedniego (up, down, koszt), z `Seq` o 1 większym od poprzedniego.
2. **Flooding.** Odebrana LSA jest przyjmowana tylko wtedy, gdy jej `Seq` jest większy od zapisanego w LSDB dla tego źródła (albo LSDB jej nie ma). Przyjęta LSA jest zapisywana i przekazywana wszystkim działającym sąsiadom oprócz tego, od którego przyszła. Starsze i powtórzone są odrzucane. Za każdym razem odsyłane jest `LSAck`.
3. **Niezawodność.** Każda wysłana LSA jest ponawiana co `R` ms (domyślnie 5000), dopóki sąsiad nie potwierdzi tego samego `Seq` albo łącze nie przejdzie w down. Bez tego utrata jednej LSA zostawia LSDB w różnych stanach na zawsze. Potwierdzenia liczą się do metryki liczby wiadomości.
4. **Wymiana baz po powrocie łącza.** Gdy łącze lub węzeł wraca, oba końce wysyłają sobie całą LSDB. Bez tego dwie części sieci rozłączone awarią nigdy nie dowiedzą się o zmianach po drugiej stronie.
5. **Restart węzła.** Po `NodeRecover` router ma pustą LSDB i `Seq` od zera, więc jego nowe LSA zostałyby odrzucone jako starsze. Gdy router odbierze własną LSA ze starszym stanem i wyższym `Seq`, ustawia swoją `Seq` na `odebrany + 1` i rozsyła nową LSA (tak robi OSPF).
6. **Obliczanie tras.** Po każdej zmianie LSDB uruchamiany jest Dijkstra (parametr `spfDelay`, domyślnie 0 ms, może opóźnić obliczenie, by zebrać kilka zmian).

**Dijkstra na LSDB:**

- Krawęd A→B jest używana tylko wtedy, gdy LSA routera B również zawiera łącze do A (test dwukierunkowości). To konieczne, bo LSA zepsutego węzła zostaje w bazie na zawsze (brak starzenia), a bez testu routery nadal kierowałyby do niego ruch.
- Kolejka priorytetowa z `container/heap`, klucz (odległość, `NodeID`). Remis tras o równych kosztach: następny skok o najmniejszym `NodeID`.
- Wynik: dla każdego celu metryka i następny skok, w formacie `Table()`.

**Rozmiary wiadomości:** zgodnie z konwencją z sekcji o modelu sieci. Ta sama funkcja liczy bajty dla DV i LS.

## Metryki i ground truth

**Ground truth.** Po każdej zmianie topologii (awaria lub powrót łącza albo węzła, zmiana kosztu) moduł `metrics` liczy centralnie Dijkstrą prawdziwe odległości między wszystkimi parami żywych węzłów, na podstawie rzeczywistego stanu sieci, a nie tego, co wiedzą routery. Cel nieosiągalny ma w ground truth odległość `INF`.

**Poprawność tablicy** porównuje się po metryce (odległości), a nie po następnym skoku, bo przy trasach o równych kosztach kilka następnych skoków jest poprawnych. Tablica routera `s` jest poprawna dla celu `d`, gdy:

1. jej metryka równa się odległości z ground truth (a dla celu nieosiągalnego wynosi `INF`),
2. następne skoki od `s` prowadzą do `d` po łączach, które działają, a suma kosztów po drodze równa się tej odległości.

**Zbieżność.** Cisza w kolejce zdarzeń nie jest kryterium, bo DV wysyła aktualizacje okresowe bez końca. Definicja:

- `t_conv` = chwila **ostatniej zmiany jakiejkolwiek tablicy** po zdarzeniu topologicznym, pod warunkiem że na końcu przebiegu wszystkie tablice są poprawne.
- Jeśli na końcu przebiegu cokolwiek jest niepoprawne, przebieg jest oznaczony jako niezbieżny (horyzont czasu w konfiguracji, domyślnie 3600 s czasu wirtualnego).
- Dodatkowo zapisywana jest `t_first_correct`, czyli pierwsza chwila, gdy wszystkie tablice były poprawne. Jeśli różni się od `t_conv`, stan był chwilowo poprawny i znowu się zepsuł, co warto opisać w wynikach.

**Koszt zbieżności** to liczba wiadomości i bajtów wysłanych w oknie od zdarzenia do `t_conv`. Osobno mierzy się ruch tła w stanie ustalonym (DV: aktualizacje okresowe, LS: prawie zero), bo bez tego porównanie jest nieuczciwe wobec jednego z protokołów. Liczniki rozdziela się na typy: aktualizacja DV, LSA, potwierdzenie; wysłane, dostarczone, utracone.

**Pętle i czarne dziury.** Stan sieci zmienia się tylko w chwilach zmian tablic lub topologii, a między nimi jest stały, więc da się go wycałkować dokładnie. W każdej takiej chwili dla każdej pary `(s, d)` śledzi się łańcuch następnych skoków. Wynik to jedno z trzech: dostarczono, pętla (węzeł się powtarza) albo czarna dziura (brak trasy lub skok po zerwanym łączu). Metryki: czas w ms, w którym przynajmniej jedna para jest w pętli, oraz sumaryczny czas par w pętli i w czarnej dziurze (pary × ms).

## Tryb interaktywny i formaty plików

**Tryb interaktywny jest obowiązkowy**, bo to on jest pokazem projektu. Pierwsza wersja to prosta pętla poleceń w terminalu (REPL). TUI w Bubble Tea jest opcjonalną nakładką na te same polecenia i robi się go na końcu.

| Polecenie | Działanie |
| --- | --- |
| `load <plik>` | Wczytuje topologię lub scenariusz. |
| `step [n]` | Przetwarza n następnych zdarzeń (domyślnie 1) i wypisuje każde. |
| `run <ms>` | Przesuwa czas wirtualny o podaną liczbę ms. |
| `run-until-converged` | Działa do zbieżności albo do horyzontu. |
| `fail link A B`, `restore link A B` | Zrywa i przywraca łącze. |
| `fail node X`, `recover node X` | Awaria i powrót węzła. |
| `set cost A B c` | Zmienia koszt łącza. |
| `table X`, `tables` | Tablica routingu jednego lub wszystkich routerów. |
| `lsdb X` | Baza LSDB routera (tylko LS). |
| `trace A B` | Droga pakietu po następnych skokach: dostarczono, pętla albo czarna dziura. |
| `compare` | Różnice między tablicami a ground truth. |
| `queue` | Najbliższe zdarzenia w kolejce. |
| `stats` | Liczniki wiadomości i bajtów. |
| `export dot` | Zapis topologii w formacie DOT (Graphviz) do narysowania. |

**Topologia** (JSON, każdy klucz po angielsku, węzły numerowane od 0):

```json
{
  "nodes": 3,
  "links": [
    { "a": 0, "b": 1, "cost": 1, "delayMs": 10, "loss": 0.0 },
    { "a": 1, "b": 2, "cost": 1, "delayMs": 10, "loss": 0.0 }
  ]
}
```

**Scenariusz** (JSON):

```json
{
  "name": "count-to-infinity-linear",
  "topology": "configs/topologies/linear3.json",
  "protocol": {
    "type": "dv",
    "infinity": 16,
    "periodMs": 30000,
    "triggeredUpdates": false,
    "splitHorizon": false,
    "poisonedReverse": false
  },
  "seed": 1,
  "runs": 30,
  "horizonMs": 3600000,
  "events": [
    { "atMs": 300000, "type": "linkDown", "a": 1, "b": 2 }
  ]
}
```

Przebieg numer `i` używa seeda `seed + i`. Pierwsze zdarzenie musi wypadać po zbieżności początkowej; runner mierzy ją i ostrzega, gdy tak nie jest.

**Wyniki** to jeden plik CSV na kampanię, jeden wiersz na (przebieg, zdarzenie) z kolumnami:

```text
scenario,protocol,variant,topology,nodes,seed,loss,periodMs,event,tEventMs,converged,convTimeMs,firstCorrectMs,msgs,bytes,msgsDV,msgsLSA,msgsAck,loopMs,loopPairMs,blackholePairMs
```

Wykresy powstają poza kodem Go, małym skryptem (matplotlib lub gnuplot) czytającym ten CSV.

## Eksperymenty

Eksperymenty to etap 6 i najlepszy kandydat do cięcia, jeśli zabraknie czasu (zob. harmonogram). Każda konfiguracja jest uruchamiana co najmniej 30 razy z różnymi seedami (seed zmienia przesunięcia początkowe timerów, jitter, straty i losowe topologie).

| # | Pytanie badawcze | Zmienne niezależne | Mierzone |
| --- | --- | --- | --- |
| 1 | Jak czas zbieżności po awarii łącza zależy od liczby węzłów w DV i w LS? | Typ topologii (linia, pierścień, siatka, losowa), N = 5, 10, 20, 40 | `convTimeMs` |
| 2 | Ile wiadomości i bajtów kosztuje zbieżność w obu protokołach i jaki jest ruch tła? | Jak wyżej, interwał okresowy DV `T` = 5, 15, 30 s | `msgs`, `bytes`, ruch tła |
| 3 | Czy występuje count-to-infinity i jak zmieniają to wyzwalane aktualizacje, split horizon i poisoned reverse? Czy jest topologia, w której split horizon zawodzi? | Wariant DV (4 warianty z sekcji o DV), topologia z pętlą trzech węzłów | `convTimeMs`, `converged`, `loopMs` |
| 4 | Jak utrata pakietów wpływa na zbieżność? | Prawdopodobieństwo utraty 0, 1, 5, 10, 20%, opcjonalnie `R` w LS | `convTimeMs`, `converged`, `msgs` |
| 5 | Jak długo trwają przejściowe pętle i czarne dziury w trakcie zbieżności? | Protokół i wariant | `loopPairMs`, `blackholePairMs` |

**Scenariusze zdarzeń:** zerwanie łącza leżącego na wielu najkrótszych trasach, zerwanie łącza, którego brak dzieli sieć na dwie części (most), powrót łącza, awaria i powrót węzła, zmiana kosztu łącza.

**Statystyka:** dla każdej konfiguracji średnia, mediana i 95% przedział ufności średniej (dla 30 przebiegów współczynnik t-Studenta dla 29 stopni swobody wynosi ok. 2,045). Rozkłady czasu zbieżności bywają skośne, więc mediana idzie obok średniej. Przebiegi niezbieżne liczą się osobno i nie wchodzą do średniej czasu.

**Minimalna wersja kampanii** (na wypadek braku czasu): dwie topologie (pierścień i losowa), N = 10 i 20, jedno zerwanie łącza, utrata 0 i 10%, wszystkie warianty DV i LS, 30 przebiegów. Pytania 1 i 3 mają wtedy priorytet.

**Ostrożność z wnioskami.** Wyniki dotyczą modelu z założeniami z sekcji o modelu sieci (natychmiastowe wykrycie awarii, umowne rozmiary wiadomości), a nie prawdziwych routerów. Wniosku nie opiera się na jednym przebiegu ani jednej topologii. Hipotezy (np. że LS zbiega szybciej, a DV jest odporniejszy na utratę bez potwierdzeń) to rzeczy do sprawdzenia wynikiem, a nie tezy do potwierdzenia.

## Harmonogram i kryteria ukończenia

Zakres etapów 4-6 jest ten sam, który wpisano do harmonogramu na Deltę. Etap jest ukończony, gdy spełnia swoje kryterium, a nie gdy kod jest napisany.

| Etap | Termin | Zakres | Kryterium ukończenia |
| --- | --- | --- | --- |
| 4 (ok. 25%) | 19.12.2026 | Silnik symulacji, model sieci z wczytywaniem JSON, router DV w wersji naiwnej, demonstracja count-to-infinity | `go test ./...` przechodzi. Dwa uruchomienia z tym samym seedem dają identyczny ślad zdarzeń. DV zbiega na topologii A–B–C do tras zgodnych z ręcznym wyliczeniem, a po zerwaniu B–C w logu widać rosnące metryki do `INF`. |
| 5 (ok. 75%) | 09.01.2027 | Warianty DV (wyzwalane aktualizacje, split horizon, poisoned reverse), router LS z floodingiem, potwierdzeniami i Dijkstrą, tryb interaktywny (REPL), ground truth i zapis CSV | LS i DV zbiegają do ground truth na wszystkich generowanych topologiach (polecenie `compare` nie pokazuje różnic). W REPL działają `load`, `step`, `run`, `fail link`, `restore link`, `table`, `trace`, `compare`. Runner zapisuje CSV dla jednego scenariusza. |
| 6 (100%) | 30.01.2027 | Kampania eksperymentów, wykresy, dokumentacja, prezentacja | Kampania odtwarza się jednym poleceniem z plików scenariuszy. Dokumentacja ma opis rozwiązania, instrukcję obsługi, wejścia i wyjścia, wyniki z przedziałami ufności i listę ograniczeń modelu. |

**Orientacyjny podział czasu:**

- 17-19.12: etap 4.
- 20.12-02.01 (święta): warianty DV, początek LS.
- 03-09.01: LS do końca, REPL, metryki, CSV. To najciaśniejszy odcinek, bo etap 5 jest największy.
- 10-30.01: kampania, wykresy, dokumentacja, zapas. Od stycznia autor pracuje na pełny etat, więc na ten etap zostają głównie wieczory i weekendy.

**Priorytety cięcia, gdy brakuje czasu** (od pierwszej rzeczy do odcięcia):

1. TUI w Bubble Tea (nie robić, zostaje REPL).
2. Kampania ponad wersję minimalną z sekcji o eksperymentach.
3. Opóźnienie wyzwalanych aktualizacji 1000-5000 ms (zostaje wariant z 0 ms).
4. Jitter i scenariusze awarii węzła (zostają awarie łącza).

**Nie wolno ciąć:** test determinizmu, porównanie z ground truth, tryb interaktywny, dokumentacja. Bez nich projekt nie ma ani dowodu poprawności, ani czegoś do pokazania.

## Testy i dokumentacja końcowa

**Testy** (`go test ./...`, każdy pakiet ma własne):

| Pakiet | Co sprawdzać |
| --- | --- |
| `sim` | Kolejność zdarzeń o tym samym czasie (remis rozstrzyga numer kolejny). Ten sam seed daje identyczny ślad zdarzeń. |
| `net` | Częstość utraty zbliżona do zadanego prawdopodobieństwa (z tolerancją). Wiadomość w locie ginie po zerwaniu łącza. Kanał zachowuje kolejność (FIFO) przy jitterze. |
| `router/dv` | Tablice na znanych topologiach zgodne z ręcznym wyliczeniem. Wariant naiwny liczy metrykę aż do `INF` po zerwaniu łącza, a split horizon rozwiązuje przypadek liniowy bez liczenia. |
| `router/ls` | Flooding dociera do wszystkich węzłów, a po zbieżności LSDB są identyczne. Restart węzła przejmuje wyższy `Seq`. Powrót łącza synchronizuje bazy. Test dwukierunkowości pomija LSA martwego węzła. |
| `metrics` | Wykrywanie pętli i czarnych dziur na ręcznie zbudowanych tablicach. |

**Test najważniejszy (własność na losowych danych):** dla losowych topologii i losowych sekwencji zdarzeń po zbieżności odległości w tablicach DV i LS są równe odległościom z ground truth, a więc i sobie nawzajem. Ten test łapie większość błędów w protokołach. Przy utracie pakietów LS bez potwierdzeń powinien go oblewać, co jest dobrym testem negatywnym.

**Struktura dokumentacji końcowej** (dokument, który oddaje się w etapie 6; format i język do potwierdzenia z prowadzącym):

1. Cel i zakres projektu.
2. Podstawy teoretyczne: DV, LS, Dijkstra, count-to-infinity, split horizon i poisoned reverse (krótko, z źródłami).
3. Założenia i uproszczenia modelu (sekcja o modelu sieci).
4. Architektura i opis implementacji.
5. Instrukcja obsługi: budowanie, polecenia REPL, pliki wejściowe i wyjściowe, przykładowa sesja.
6. Wyniki eksperymentów z przedziałami ufności i wnioski.
7. Ograniczenia i kierunki rozwoju, w tym możliwa praca dyplomowa.
8. Bibliografia.
9. Harmonogram realizacji (wpisany na Deltę).

## Pułapki, rozwinięcie i materiały

**Lista kontrolna typowych błędów:**

1. Iteracja po `map` w kodzie wpływającym na zdarzenia lub wyjście psuje powtarzalność (sekcja Decyzje projektowe).
2. Zbieżność wykrywana z ciszy w kolejce zdarzeń nigdy nie następuje w DV (sekcja Metryki).
3. `INF` mniejsze niż najdłuższa prawidłowa trasa uznaje poprawne trasy za nieosiągalne (sekcja DV).
4. Porównywanie następnych skoków zamiast metryk daje fałszywe błędy przy remisach (sekcja Metryki).
5. LS bez wymiany baz po powrocie łącza i bez obsługi restartu węzła zostawia bazy rozjechane na stałe (sekcja LS).
6. Rozszerzanie zakresu (OSPF z obszarami, BGP, kolejne protokoły). Dwa protokoły zbadane rzetelnie dają więcej niż pięć powierzchownie.

**Rozwinięcie do pracy dyplomowej** (naturalne kierunki, bez zobowiązania):

- walidacja symulatora na prawdziwych routerach (np. FRRouting w Dockerze): model sprawdzany eksperymentem,
- porównanie z protokołami plotkowymi (gossip),
- skalowalność na topologiach o rozkładzie potęgowym,
- awarie bizantyjskie.

**Materiały:**

- Peterson i Davie, *Computer Networks: A Systems Approach*, sekcja o routingu w rozdziale o internetworkingu. Wersja darmowa: [book.systemsapproach.org](https://book.systemsapproach.org).
- [RFC 1058](https://www.rfc-editor.org/rfc/rfc1058) (RIP): count-to-infinity, split horizon, aktualizacje wyzwalane. Czytać wybiórczo.
- [RFC 2453](https://www.rfc-editor.org/rfc/rfc2453) (RIPv2): wartości domyślne timerów i opóźnienie aktualizacji wyzwalanych.
- [RFC 2328](https://www.rfc-editor.org/rfc/rfc2328) (OSPFv2): flooding, numery sekwencyjne LSA, baza LSDB, test dwukierunkowości. Czytać wybiórczo.
- Kurose i Ross, *Computer Networking: A Top-Down Approach*, sekcja o algorytmach routingu (LS i DV), w tym przykład count-to-infinity.
- Go: [`math/rand/v2`](https://pkg.go.dev/math/rand/v2), [`container/heap`](https://pkg.go.dev/container/heap). Opcjonalnie [Bubble Tea](https://github.com/charmbracelet/bubbletea) do TUI i [język DOT](https://graphviz.org/doc/info/lang.html) do rysowania topologii.
