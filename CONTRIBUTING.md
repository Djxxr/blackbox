# Jak pomóc

## Zanim zaczniesz

Potrzebne jest tylko Go w wersji z `go.mod`. Zanim wyślesz zmianę:

    gofmt -l .
    go vet ./... && GOOS=windows go vet ./...
    go test ./...

Testy z `_windows_test.go` uruchomi tylko Windows albo Wine.

## Zasady

- **Bez zewnętrznych bibliotek.** Dzięki temu każdy może sprawdzić cały kod, a budowanie nie wymaga sieci.
- **Fakt albo poszlaka.** Do `Facts` trafia wyłącznie to, co zapisał system albo zmierzył Blackbox.
  Każde „pewnie dlatego” idzie do `Causes` z siłą i powodem. Gdy nic na nic nie wskazuje, powiedz to.
- **Niczego nie zmieniamy sami.** Każda zmiana to jedno kliknięcie człowieka. Da się ją cofnąć albo wymaga potwierdzenia z rozmiarem.
- **Administrator robi tylko to, co jest na liście.** `internal/deep` wyłącznie czyta. `internal/tune` i `internal/maintain` przyjmują
  nazwy z zamkniętej listy, nigdy polecenia ani ścieżki, i uruchamiają narzędzia pełną ścieżką z katalogu systemu.
- **Żadnego placebo.** Nowe ustawienie w `internal/tune` musi mieć uczciwy efekt, koszt i sposób powrotu. Nic, co osłabia ochronę.
- **Nie jesteśmy antywirusem.** Żadnych słów o wykrywaniu malware'u ani o tym, że coś jest bezpieczne.
- **Mało danych.** Nowe pole w nagraniu musi pomagać w wyjaśnianiu issues i trafić do `PRIVACY.md`.
- **Nic nie wychodzi z komputera** bez wyraźnego kliknięcia i podglądu.
- **Język.** Zwykłe zdania po polsku. Terminy, których w informatyce używa się po angielsku (crash, freeze, stop code,
  CPU, Event Log, Timeline), zostają po angielsku i nie są tłumaczone na siłę. Nazwy w kodzie po angielsku, komentarze po polsku.
- **Angielski.** Kod pisze po polsku, a `internal/language/en.json` ma dla każdego zdania angielski odpowiednik, z `{}` w miejscu wstawek.
  `TestNothingMissing` wypisze zdania bez tłumaczenia.
- **Nawigacja.** Klik wchodzi dalej, „Wstecz” wraca w to samo miejsce, a `⋯` i prawy przycisk pokazują, co można z czymś zrobić. Każde miejsce, do którego da się wejść,
  ma własny adres i jest zwykłym linkiem.
- Pomarańczowy w oknie jest tylko dla issues.
- **Ruch coś znaczy.** Animacje idą przez `ui/motion.js`, które wyłącza je, gdy ktoś nie chce ich w systemie.

## Nowy rodzaj issue

1. W `internal/events` dodaj `Type` i rozpoznawanie wpisu dla danego systemu, z testem na prawdziwym przykładzie.
2. W `internal/diagnose/rules.go` dopisz regułę do mapy `rules` i funkcję, która wypełnia opis, fakty, przyczyny,
   kroki i `Unknown`, czyli to, czego z tych danych nie da się ustalić.
3. `TestEveryRuleExplainsItself` sprawdzi, czy opis jest kompletny. Dopisz też test, że bez dowodów reguła nie zgaduje.

## Nowy opis w Event Logu

Dopisz wiersz w `internal/eventlog/catalog.go`: źródło, ID, tytuł, znaczenie, krok i to, jak bardzo się przejmować.
Dodawaj tylko wpisy, których znaczenia jesteś pewien, najlepiej z dokumentacji. Nieznany wpis pokazuje oryginał i to jest w porządku.

## Nowe miejsce do zwolnienia w Storage

Dopisz `spare` w `internal/optimize/labels.go`. Trafia tam tylko to, co program na pewno odtworzy sam: żadnych ustawień, zapisów, logowań ani danych offline. Podaj też
programy, które trzeba najpierw zamknąć. `TestLabelsKnowWhoseItIs` pilnuje, żeby sąsiednie foldery nie wpadły na listę przypadkiem.

## Czujniki

Własnych sterowników w kernelu nie piszemy. `internal/probe` zna tylko interfejs `Hardware`, więc nowy układ da się dodać i sprawdzić
na udawanym sprzęcie. Testy pilnują, że nic poza wyborem rejestru i zdjęciem blokady nie jest zapisywane, i tak ma zostać.
Usługa `internal/helper` nie może dostać żadnego wejścia od programu ze zwykłego konta. Tabelę płyt robi `tools/boards.py`.
Zewnętrzne dane, np. pamięć współdzielona, zawsze sprawdzaj co do rozmiaru, bo pisze je inny program.

Znaczenia kodów są w `codes.go`. Nowe źródło do snapshotu systemu to jedna funkcja zwracająca listę `Item`,
dopisana do `collectors` w pliku danego systemu.

## Licencja zmian

Kod, który wysyłasz, trafia do projektu na tej samej licencji co reszta: `GPL-3.0-or-later`.

## Zgłaszanie błędu

Dołącz wersję z Settings, About, system i, jeśli chodzi o konkretny issue, tekst z „Przygotuj raport”.
Przeczytaj go najpierw. Nie dołączaj całego katalogu z danymi.
