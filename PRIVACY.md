# Co Blackbox wie i gdzie to trzyma

Wszystko leży w jednym katalogu na Twoim komputerze:

- Windows: `%LOCALAPPDATA%\Blackbox`
- Linux: `~/.local/share/blackbox`

| Plik | Zawartość | Jak długo |
|---|---|---|
| `samples/` | co 2 lub 5 sekund: użycie CPU, RAM-u, dysku, GPU i sieci, nazwa programu na pierwszym planie i nazwy programów, które zużywają najwięcej. Co 10 lub 30 sekund: czujniki, czyli temperatury, napięcia, wentylatory, pobór mocy i bateria | 7, 30 albo 90 dni, domyślnie 30 (zwykle poniżej 200 MB) |
| `snapshots/` | programy, sterowniki, autostart, usługi, zadania, porty, ustawienia i hardware, co 15 minut, tylko gdy coś się zmieniło | 120 dni |
| `events.json` | wpisy z Event Logu o crashach, błędach, startach i aktualizacjach | 120 dni |
| `deep.json` | wynik ostatniego Deep scan | do następnego |
| `stability.json` | wyniki 12 ostatnich testów stabilności | do kolejnych testów |
| `settings.json` | Twoje ustawienia | do zmiany |
| `tuning.json` | ustawienia zmienione w Tuning i ich poprzednie wartości, potrzebne do cofania | 300 ostatnich zmian |
| `boost.json` | wybrane gry i programy oraz stan do przywrócenia po grze | do zmiany |
| `maintenance.json` | ostatni wynik każdego zadania z Maintenance | do następnego |
| `log.txt` | błędy samego Blackboxa | do 1 MB i jedna starsza kopia |
| `instance.json` | numer portu i hasło, którym okno łączy się z Blackboxem | dopóki działa |
| `window/` | profil przeglądarki używany tylko przez okno Blackboxa | do usunięcia |

Polecenia z autostartu, usług i zadań oraz wpisy o crashach mogą zawierać ścieżki, a w nich nazwę użytkownika.
Czytanie Event Logu, czujników, listy programów i programu na pierwszym planie można wyłączyć w Settings, Access.

Widok System, Event Log czyta ostrzeżenia i błędy z całego dziennika, ale trzyma je tylko w pamięci.

## Czego nie zapisuje

Tytułów okien, odwiedzanych stron, klawiszy, ekranu, haseł, treści plików.
Wyniki gier (`games.json`) mają nazwę pliku gry, godziny grania, FPS i chwile przycięć z ostatnich 60 dni.
Nagranie freeze'a (`freeze.json`) ma nazwy sterowników, dysków i programów, które na nie czekały, oraz czasy. Nie ma w nim nazw plików.
Skan dysku i duplikaty trzymają nazwy plików tylko w pamięci. Na dysku zostają ścieżki i rozmiary folderów od 100 MB (`scans.json`), żeby następny
skan mógł pokazać, co urosło. Historia dysków (`disks.json`) to model, rozmiar i liczby z SMART, bez numeru seryjnego.

Profil z Fresh install powstaje tylko na polecenie i tylko tam, gdzie wskażesz. Są w nim nazwy programów, ustawienia, nazwa komputera i pliki z wybranych
folderów. Nie jest zaszyfrowany, więc traktuj go jak inne swoje pliki.

## Uprawnienia

Na co dzień zwykłe konto, bez administratora. Deep scan prosi system o prawa administratora za każdym razem.
Uruchamia wtedy osobny proces, który czyta wybrane źródła i oddaje wynik przez lokalne połączenie z jednorazowym
tokenem. Nie zapisuje plików, niczego nie zmienia i zaraz się kończy. Blackbox nie widzi Twojego hasła.

Ustawienia dla całego komputera (Tuning) i zadania z Maintenance też robi osobny proces, za każdym razem za zgodą w oknie systemu.
Zna tylko zamkniętą listę ustawień i zadań, więc nie da się mu podać własnego polecenia.

Usługa Blackbox Cooling, jeśli ją zainstalujesz, trzyma krzywe, nazwy wentylatorów i listę gier z profilem w `Program Files\Blackbox\cooling.json`
(Linux: `/var/lib/blackbox-cooling`) oraz identyfikator konta, które ją włączyło. Usunięcie usługi usuwa też te dane.

Usługa Blackbox Sensors, jeśli ją zainstalujesz, działa jako administrator i czyta tylko rejestry procesora, układu czujników
na płycie i SMART dysków. Oprócz własnego pliku w Program Files i klucza `HKLM\SOFTWARE\Blackbox` niczego nie zapisuje. Widać od niej nazwę procesora,
płyty i same liczby. Usuwa się ją w Settings, Sensors.

## Sieć

Nagrań nigdzie nie wysyła. Do internetu wychodzą tylko cztery rzeczy, wszystkie dopiero wtedy, gdy je włączysz albo klikniesz:

- **Sprawdzanie sieci**, domyślnie wyłączone. Co 5 sekund (w trybie Eco co 15) puste pingi do routera, 1.1.1.1 (Cloudflare) i 8.8.8.8 (Google),
  a gdy nie wracają, próba połączenia z tymi adresami na porcie 443. Co 30 sekund pytanie do Twojego DNS o `example.com`.
  Nie ma w nich niczego o Tobie, ale jak przy każdym połączeniu widać adres IP. Zapisywane są same czasy odpowiedzi i rodzaj połączenia,
  razem z pomiarami w `samples/`. Lista połączeń programów to tylko liczby i nie jest zapisywana.
- **Apps**: po otwarciu listy, wyszukaniu albo instalacji pracuje menedżer pakietów systemu (`winget`, `pacman`, `apt`, `dnf`, Flatpak) i łączy się
  ze swoimi serwerami. Dostaje nazwy pakietów i to, co wpiszesz w wyszukiwarkę. Blackbox sam niczego nie pobiera.
- **Nowe wersje Blackboxa**, domyślnie wyłączone. Raz na dobę albo po kliknięciu pobiera z GitHuba jeden plik z numerem najnowszej wersji. Nie wysyła
  własnego numeru ani niczego o komputerze, ale GitHub widzi adres IP. Sam program pobiera dopiero po kliknięciu. Kompilacja bez adresu wydań nie łączy się nigdzie.
- **„Zainstaluj sterownik”**: winget, część Windowsa, pobiera PawnIO.

Okno łączy się przez adres `127.0.0.1`, niedostępny z innych
komputerów, i wpuszczane jest tylko z jednorazową wejściówką. Samo okno rysuje Chrome, Edge albo Brave.
Przeglądarka może łączyć się ze swoim producentem niezależnie od Blackboxa.

Na Windowsie Blackbox pyta też adres `127.0.0.1:8085`, czyli program LibreHardwareMonitor na tym samym komputerze.
Wyłącza to przełącznik w Settings, Access.

## Raport dla kogoś

„Przygotuj raport” składa tekst o jednym issue i pokazuje go w całości. Blackbox zasłania w nim nazwę użytkownika
i komputera, ale nie rozpozna innych prywatnych rzeczy, więc przeczytaj go przed wysłaniem.
Tekst trafia do schowka dopiero po kliknięciu „Kopiuj”. Tak samo działa lista przerw dla operatora.

## Usuwanie

Historię usuwa przycisk w Settings, Recording. Żeby usunąć wszystko: cofnij zmiany w Optimize, Tuning, usuń usługę w Settings, Sensors, wyłącz autostart, zakończ Blackboxa z menu
przy zegarze albo komendą `blackbox stop`, skasuj katalog z danymi i sam program. Nic więcej nie zostaje.
