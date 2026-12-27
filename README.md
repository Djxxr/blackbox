# Blackbox

Open source PC toolkit for Windows and Linux. The app speaks English and Polish: *Settings, General, Language*.

Pomaga dojść, czemu komputer złapał freeze, Blue Screen albo sam się wyłączył i czemu program zaliczył crash.
Czyta Event Log, mierzy obciążenie i opisuje to zwykłym językiem. Do tego instaluje i usuwa programy, stawia komputer po formacie, pilnuje dysków,
steruje wentylatorami i liczy FPS. Jeden plik, bez konta i bez reklam.

**To nie jest antywirus.** Blackbox nie szuka malware'u, nie ocenia, czy coś jest bezpieczne,
i nie zastępuje ochrony komputera. Zostaw włączonego Defendera albo program, którego używasz.

## Pobieranie

Najnowsza wersja jest w [Releases](../../releases/latest): `blackbox.exe` dla Windowsa, `blackbox` dla Linuksa.
Blackbox pyta przy pierwszym uruchomieniu, czy ma raz na dobę sprawdzać nowe wersje. Gdy jakaś jest, u góry okna pojawia się „Zaktualizuj”. Instaluje się dopiero po kliknięciu.

## Uruchomienie

Program działa bez instalowania, prosto z pliku. Instaluje się go w **Settings, About** albo komendą `blackbox install`. Warto to zrobić na stałym
komputerze: plik trafia tam, gdzie zapisuje tylko administrator, więc nikt go nie podmieni, a Blackbox pojawia się w menu i na liście programów.
Odinstalowanie jest w Ustawieniach Windowsa albo pod `blackbox uninstall`. Usuwa też usługi i oddaje wentylatory BIOS-owi, a o nagrania pyta.

**Windows:** otwórz `blackbox.exe`. Program siedzi przy zegarze: lewy przycisk otwiera okno, prawy menu.
System może ostrzec, że nie zna wydawcy, bo plik nie jest podpisany.

**Linux:** `chmod +x blackbox && ./blackbox`. Komenda `./blackbox menu` dodaje go do menu programów.
Ikony przy zegarze na Linuksie na razie nie ma. Po instalacji komenda nazywa się `blackbox-pc`, bo `blackbox` to też menedżer okien.

Crashe z ostatnich 30 dni widać od razu, bo pochodzą z Event Logu. Pomiary są tylko z czasu,
gdy Blackbox działał, dlatego warto włączyć autostart w Settings.

Historię Czarnej skrzynki, czyli wersji do 0.3, Blackbox przejmuje sam przy pierwszym uruchomieniu.

Na początku działa **tryb prosty**: menu ma tylko najważniejsze miejsca, a resztę odsłania „Pokaż wszystko”. Niczego nie wyłącza i `Ctrl+K` znajduje wszystko.

## Co jest w środku

- **Overview:** schemat komputera na żywo. Pomarańczowe są części, przy których coś się stało. Pasek na dole cofa
  schemat do wybranego dnia.
- **History:** **Issues** (crashe, Blue Screeny, nagłe wyłączenia, błędy dysku i sprzętu, powtórki razem) i **Timeline**
  (CPU, RAM, dysk, GPU i sieć na jednej osi razem z eventami).
- **Hardware:** **Sensors** (temperatury, napięcia, wentylatory, bateria), **Cooling** (sterowanie wentylatorami i pompą)
  **Disks** (stan z historią i prędkość) i **Stability** (test pod obciążeniem).
- **System:** co się zmieniło między dwoma dniami, **Network** (net czy komp?) i cały **Event Log** z opisami znanych wpisów.
- **Apps:** instalowanie, aktualizacje i usuwanie programów, **Fresh install** (przed i po formacie), startup i działające programy.
- **Optimize:** co warto poprawić, czemu komputer muli teraz, ustawienia i usługi z cofaniem, Game boost, miejsce na dysku
  i narzędzia naprawcze systemu.
- **Settings:** język, tryb prosty albo pełny, powiadomienia, częstotliwość pomiaru, historia i to, co Blackbox może czytać.

Przy pierwszym uruchomieniu o najważniejsze ustawienia pyta konfigurator. Można go pominąć i wrócić do niego w Settings.

`Ctrl+K` znajduje issue, program albo ustawienie. `Backspace`, `Alt+←` albo boczny przycisk myszy wraca dokładnie tam, skąd się przyszło, razem z przewinięciem.
`Alt+1` do `Alt+7` przełącza zakładki. Zakładka otwiera się tam, gdzie się ostatnio było, a kliknięta drugi raz prowadzi na swój początek.

## Fakty i poszlaki

Przy każdym issue osobno stoi to, co zapisał system albo zmierzył Blackbox, i osobno możliwe przyczyny.
Każda przyczyna ma powód i siłę: słaba poszlaka, możliwe albo mocna poszlaka. „Na pewno” nie ma na tej skali celowo.
Czasem uczciwa odpowiedź brzmi: z tych danych nie wiadomo.

## Czujniki

| | Linux | Windows |
|---|---|---|
| CPU: temperatura i pobór mocy | tak, jeśli podaje je kernel | ze sterownikiem PawnIO |
| Napięcia i wentylatory płyty | tak, jeśli płyta ma sterownik | ze sterownikiem PawnIO |
| GPU | AMD, NVIDIA (przez nvidia-smi), częściowo Intel | NVIDIA, AMD i Intel |
| Bateria | tak | tak |

Windows udostępnia czujniki CPU i płyty tylko programom ze sterownikiem w kernelu. Własnego sterownika Blackbox nie ma,
bo Windows wymaga podpisu Microsoftu. Zamiast tego konfigurator i Settings, Sensors proponują **PawnIO**: darmowy, podpisany
sterownik z otwartym kodem, którego używa też LibreHardwareMonitor. Instaluje go winget po kliknięciu i zgodzie w oknie Windowsa.

Razem z nim powstaje usługa **Blackbox Sensors**. Działa jako administrator, więc robi jak najmniej: leży w Program Files,
nie ma portu ani poleceń, z uprawnień systemu zostawia sobie dwa, a wynik wystawia w pamięci, którą inni mogą tylko czytać.
Układom na płycie zapisuje wyłącznie numer rejestru i banku oraz zdejmuje blokadę odczytu. Jeśli komputer wyłączy się w pierwszej
minucie jej pracy, przy następnym starcie sama się wstrzyma i poczeka na decyzję. Usuwa ją jeden przycisk.

Obsługiwane są procesory AMD Ryzen i Intel Core oraz popularne układy ITE i Nuvoton. Nazwy i przeliczniki napięć są dla
około 200 płyt. Na innych widać tylko te napięcia, które każdy producent podłącza tak samo. Anti-cheat FACEIT potrafi blokować PawnIO.

Bez sterownika Blackbox może czytać z uruchomionego LibreHardwareMonitor (Remote Web Server, port 8085) albo HWiNFO
(Shared Memory Support). Pyta tylko ten komputer, adres `127.0.0.1`.

## Cooling

Krzywe dla wentylatorów i pompy, z czujnika CPU, GPU, płyty albo kilku naraz. Domyślnie wyłączone: usługa po instalacji tylko czyta, a pierwszy zapis
w sprzęcie następuje po kliknięciu Enable.

- **Trzy profile**: Silent, Normal, Gaming. Mogą się przełączać same na czas wybranej gry.
- **Podgląd** przepuszcza krzywą przez temperatury nagrane w ostatnim tygodniu i mówi, jak szybko kręciłby się wentylator i jak często byłoby słychać zmianę.
- **Pomiar** schodzi z prędkością krok po kroku i zapisuje prawdziwe RPM oraz to, kiedy wentylator staje i od ilu procent rusza.
- **Znajdź** na chwilę zmienia prędkość jednego wentylatora, żeby było widać i słychać, który to.

Bezpieczeństwo jest przed ciszą i pilnuje go usługa, a nie okno:

- CPU albo GPU od 90°C, brak czujnika albo stojący wentylator oznaczają 100%. Od 70°C krzywa ma narzucone rosnące minimum.
- Pompa ma co najmniej 70% i nie może stanąć, także w trakcie pomiaru. Złącza z „Pump” i „Optional” w nazwie są pompą, dopóki nie wskażesz inaczej.
- Błąd, uśpienie, zamknięcie i wyłączenie oddają sterowanie BIOS-owi. Gdy usługa zamilknie na 5 sekund, osobny proces kończy ją i przywraca
  pierwotne ustawienia płyty.
- Gdy prędkość zmienia też inny program, Blackbox się wycofuje, zamiast się z nim przepychać.

Zapisuje tylko do sprzętu, który na pewno rozpoznaje: układy ITE IT8686E, IT8688E i IT8689E na płytach Gigabyte ze znanym opisem złączy, karty NVIDIA przez ich
sterownik (Windows) i to, co na Linuksie wystawia jądro. Reszta jest tylko do odczytu, w tym układy Nuvoton na Windowsie. Więcej płyt obsługuje dziś
[FanControl](https://getfancontrol.com). Jeśli wtedy zawiesi się cały komputer, wentylatory zostają na ostatniej prędkości aż do restartu, tak samo jak
w każdym innym programie tego typu.

## Czemu się psuje

- **Złap freeze** (Optimize, Slowdown) przez 1, 5 albo 15 minut mierzy sterowniki i dyski i podaje nazwę tego, co trwało podczas zacięcia. Na Windowsie
  słucha zdarzeń jądra (ETW), z których korzysta też LatencyMon, więc potrzebuje administratora. Na Linuksie wystarcza PSI i zwykłe konto.
- **Od kiedy** przy każdym issue pokazuje pierwszy raz po spokojnym okresie i zmiany z tygodnia przed nim, z argumentami za i przeciw. Milczy, gdy kłopot jest od
  zawsze albo gdy danych jest za mało.
- **Minidumpy** porównuje ze sobą po Deep scan: kod, plik, w którym wystąpił błąd, i sterowniki na stosie. To mniej niż WinDbg z symbolami, ale mniej więcej tyle,
  co BlueScreenView, a powtarzający się sterownik widać od razu.

## Disks

Zużycie, godziny pracy, błędy i odłożone sektory każdego dysku, z historią. Ostrzeżenie pojawia się, gdy coś przybywa, a nie tylko wtedy, gdy dysk sam
uzna, że umiera. Dyski NVMe część danych podają zwykłemu kontu, a SATA tylko administratorowi, więc na Windowsie historię prowadzi usługa Blackbox Sensors.
Na Linuksie stan czyta Deep scan przez `smartctl`.

Pomiar prędkości pisze na własnym pliku 1 GB z pominięciem pamięci podręcznej. Wyniki są zbliżone do CrystalDiskMark, ale nie identyczne, bo inne są
rozmiary bloków i liczba zapytań naraz.

## Net czy komp?

Po włączeniu Blackbox co 5 sekund pinguje router oraz 1.1.1.1 i 8.8.8.8, a co 30 sekund pyta DNS o `example.com`. Dzięki temu wie,
na którym odcinku coś się psuje: w domu, za routerem, w DNS czy w samym komputerze. Przerwy zostają na liście, którą można wysłać operatorowi.
Osobno widać, ile połączeń ma każdy program, bo Windowsowi potrafią się skończyć porty. Adresów Blackbox nie zapisuje.
To jedyna funkcja, która sama wysyła coś do internetu, więc domyślnie jest wyłączona.

## Test stabilności

Obciąża CPU, RAM i GPU, każde osobno i na końcu razem, i sprawdza, czy ta sama praca zawsze daje ten sam wynik. Trwa 10 minut, 30 minut
albo 2 godziny. CPU i RAM obciąża osobny proces na zwykłym koncie, a GPU samo okno przez WebGL, więc musi być otwarte.

- Przerywa się sam od 98°C na CPU i 92°C na GPU, o ile Blackbox zna te temperatury.
- Co 5 sekund zapisuje, na którym jest etapie. Jeśli komputer padnie, po starcie widać, co wtedy pracowało.
- Niczego nie podkręca i nie zmienia ustawień.
- Nie zastępuje MemTest86, bo RAM-u zajętego przez system nie da się tak sprawdzić, ani wielogodzinnych testów dla overclockerów.
  Brak błędów nie jest dowodem, że komputer jest w pełni stabilny.

## Deep scan

Na co dzień Blackbox działa na zwykłym koncie. Trzy rzeczy wymagają administratora i domyślnie są wyłączone:

| Źródło | Co daje |
|---|---|
| SMART | zużycie, temperatura i błędy dysków |
| Minidumpy (Windows) | sterownik, w którym wystąpił błąd przy Blue Screen |
| Boot log | ile trwał start systemu i co go spowolniło |

System pyta o zgodę za każdym razem. Osobny proces czyta tylko wybrane źródła, oddaje wynik i się kończy.
Na Linuksie potrzebne są `pkexec` i, do SMART, `smartctl`.

## Optimize

- **Check** sprawdza ten komputer, a nie ogólną listę porad: brakujące sterowniki, dawno niewidziane aktualizacje, odświeżanie ekranu, prędkość RAM-u, wolne miejsce, plan zasilania, temperatury
  i zbędne programy w startupie. Gdy sprzęt zgłasza błędy, najpierw odsyła do nich, a dopiero potem mówi o szybkości.
- **Tuning** to zamknięta lista ustawień. Przy każdym stoi, co daje i co się traci. Zmiany zbierają się i zapisują jednym
  przyciskiem, a każdą można cofnąć do wartości sprzed zmiany. „Przed i po” porównuje nagrania z obu stron.
- **Games** mierzy średni FPS, 1% low i przycięcia, a przy każdym sprawdza, co wtedy działo się w systemie. Powód podaje tylko wtedy, gdy był przy
  przycięciach wyraźnie częściej niż przez resztę gry. Klatki liczy ze zdarzeń Windowsa, tak samo jak PresentMon, więc nic nie trafia do procesu gry. Windows pozwala
  na to administratorom i grupie „Użytkownicy dzienników wydajności”. Na Linuksie czyta logi MangoHud.
- **Profil gry** na jej czas włącza szybki plan zasilania, zmienia profil wentylatorów i każe wybranym programom ustępować. Po grze, a także po awarii w jej
  trakcie, przywraca poprzedni stan.
- **Storage** mówi, co można spokojnie zwolnić: cache programów i gier, czyli pliki, które zrobią albo pobiorą się od nowa. Lista miejsc jest w programie, a nie zgadywana
  z rozmiaru. Pod spodem jest lista folderów i mapa. Każdy folder ma znaczek: system, program, dane programu, Twoje pliki albo „nie wiem, co to”. Systemu, zainstalowanych
  programów i wspólnych folderów, takich jak AppData, nie da się stąd usunąć. Reszta trafia do kosza. Jest też to, co urosło od poprzedniego skanu, i duplikaty, z których
  zawsze zostaje co najmniej jedna kopia.
- **Maintenance** uruchamia `chkdsk`, `sfc`, `DISM`, `defrag` i `ipconfig`, a na Linuksie `fstrim`, `journalctl` i `resolvectl`.

Nie ma tu czyszczenia RAM-u i rejestru, wyłączania ochrony ani cudownych wpisów na FPS, bo nic nie dają albo szkodzą.
Na Linuksie lista ustawień jest krótka: profil zasilania, TRIM i indeksowanie plików w KDE.

## Apps

Blackbox nie ma własnych pakietów. Zleca pracę temu, co system już zna: `winget` na Windowsie, a `pacman`, `apt`, `dnf` i Flatpak na Linuksie.
Instalatory działają bez pytań i bez dodatkowych ofert, po kolei, bo naraz sobie przeszkadzają.

- **Usuwanie** uruchamia deinstalator programu. Potem pokazuje foldery nazwane dokładnie jak program albo jego producent. Nic nie jest zaznaczone,
  a wybrane trafiają do kosza. Podobnych nazw nie zgaduje i nie rusza rejestru, więc znajdzie mniej niż Revo Uninstaller w trybie agresywnym, ale nie
  skasuje cudzych plików.
- **Arch i CachyOS** aktualizują się tylko w całości, bo częściowa aktualizacja psuje system.
- **Jedna zgoda na wszystko** robi całą listę w jednym procesie administratora. Bez niej o zgodę pyta każdy instalator z osobna.

**Fresh install** zapisuje listę programów, Tuning, startup, ustawienia Blackboxa i wskazane foldery do jednego pliku `.blackbox`. To zwykły ZIP,
więc da się go otworzyć bez Blackboxa. Po formacie pokazuje plan, w którym każdą pozycję można odznaczyć, i pamięta, gdzie skończył, jeśli komputer
się zrestartuje. Pliki, które wyglądają na hasła, klucze albo tokeny, oraz całe profile przeglądarek są pomijane i wymienione po zapisie. Rozpoznaje je
nazwa i treść, więc tego filtra nie warto traktować jako gwarancji: jeśli jakiś program trzyma hasła w nietypowym miejscu, nie dodawaj jego folderu.

**Processes** pokazuje, co działa teraz i średnio z tygodnia. Program można zamknąć albo przełączyć w Efficiency mode (Windows).

## Co Blackbox może zmienić

Tylko to, co klikniesz:

- ustawienia i usługi z listy w Tuning oraz startup na Twoim koncie (da się cofnąć),
- plan zasilania i pierwszeństwo wybranych programów w trakcie gry (wraca samo),
- zamknięcie programu, czyszczenie kosza, starych plików tymczasowych i crash dumpów (po potwierdzeniu),
- pliki, foldery i duplikaty wybrane w Storage (trafiają do kosza),
- programy z Apps i foldery odtwarzane w Fresh install (obecne trafiają do kosza),
- prędkość wentylatorów i pompy po kliknięciu Enable w Cooling (wraca do BIOS-u),
- zadania z Maintenance i sterownik czujników (za zgodą w oknie systemu).

Innych sterowników, ochrony Windowsa ani BIOS-u nie rusza. Przy issues podpowiada kroki, ale sam niczego nie naprawia.

## Zużycie

W tle około 0,1-0,2% jednego rdzenia i kilkanaście MB RAM-u. Tryb Eco mierzy co 5 sekund zamiast co 2.
Okno rysuje przeglądarka, więc otwarte zużywa tyle, co jedna karta. Po zamknięciu nic z niego nie zostaje w pamięci.

## Ograniczenia

- Po nagłym wyłączeniu system nie zapisuje powodu. Blackbox pokaże ostatnie pomiary, ale przyczyny nie ustali.
- Minidump wskazuje miejsce błędu, a nie zawsze winnego. Gdy plik ma nieznaną budowę, Blackbox nikogo nie wskazuje.
- Na Linuksie potrzebuje systemd (`journalctl`), a crashe programów widzi, gdy działa `systemd-coredump`.
  Nagłych wyłączeń i okien, które przestały odpowiadać, na Linuksie jeszcze nie rozpoznaje.
- Na Linuksie zwykłe konto może nie widzieć całego journala. Pomaga dodanie go do grupy `systemd-journal`.
- Obciążenie GPU na Linuksie mierzy tylko dla AMD. W laptopie nie pyta uśpionej karty, żeby jej nie budzić.
- Czujniki płyty bywają źle wyskalowane. Napięcie poza normą to powód, żeby sprawdzić je w BIOS-ie, a nie dowód.
- Opisy kodów obejmują te najczęstsze. Przy pozostałych Blackbox mówi, że kodu nie zna.

## Terminal

    blackbox issues 7d
    blackbox changes 7d
    blackbox slow 2026-12-20
    blackbox why
    blackbox sensors
    blackbox log 7d
    blackbox install
    blackbox uninstall
    blackbox help

Na Windowsie działa to tak samo, choć wynik może pojawić się już za znakiem zachęty.

## Prywatność

Nagrania zostają na komputerze i nigdzie nie są wysyłane. Szczegóły są w [PRIVACY.md](PRIVACY.md).

## Dla programisty

Czyste Go, bez żadnych zewnętrznych bibliotek. `./build.sh` robi oba pliki w `dist`, `go test ./...` sprawdza. `packaging/release.sh` przygotowuje wydanie razem z manifestem winget i PKGBUILD-em.
Zasady i przepis na nową regułę są w [CONTRIBUTING.md](CONTRIBUTING.md).

| Katalog | Zadanie |
|---|---|
| `internal/meter` | pomiar zużycia |
| `internal/record` | plik nagrania, odporny na zanik prądu |
| `internal/sensors` | temperatury, napięcia, wentylatory, bateria i mostki do innych programów |
| `internal/probe` | odczyt procesora i układu na płycie, tabela płyt |
| `internal/pawn` | rozmowa ze sterownikiem PawnIO |
| `internal/helper` | usługa Blackbox Sensors i jej instalacja |
| `internal/graphics`, `internal/pdh` | karty graficzne i liczniki Windowsa |
| `internal/network` | router, internet, DNS i liczba połączeń programów |
| `internal/stress` | test stabilności |
| `internal/slow` | wykrywanie przeciążenia i freeze |
| `internal/inventory` | snapshot systemu i porównywanie snapshotów |
| `internal/events` | wpisy z Event Logu i journala, z których powstają issues |
| `internal/eventlog` | cały Event Log na żądanie i katalog opisów |
| `internal/deep` | Deep scan: SMART, minidumpy, boot log |
| `internal/diagnose` | fakty, możliwe przyczyny i kroki dla każdego issue |
| `internal/optimize` | startup, skan dysku, cleanup |
| `internal/tune` | lista ustawień, historia z cofaniem, Check |
| `internal/boost` | Game boost |
| `internal/process` | zamykanie programów i Efficiency mode |
| `internal/maintain` | narzędzia naprawcze systemu |
| `internal/settings` | ustawienia |
| `internal/box` | nagrywanie w tle i odpowiedzi na pytania o przeszłość |
| `internal/apps`, `internal/fresh` | programy przez menedżery pakietów, profil i odtwarzanie po formacie |
| `internal/cooling` | sterowanie wentylatorami i pompą, zabezpieczenia, strażnik |
| `internal/disks` | SMART z historią, pomiar prędkości |
| `internal/trace`, `internal/frames`, `internal/etw` | nagranie freeze'a i liczenie klatek |
| `internal/setup`, `internal/update` | instalacja, usuwanie i podpisane aktualizacje |
| `internal/language` | słownik angielski |
| `internal/web` | lokalny serwer i okno (`ui`) |
| `internal/shell` | pulpit: okno, ikona przy zegarze, autostart, uprawnienia |

## Licencja

Copyright (C) 2026 djxxr

Blackbox jest wolnym oprogramowaniem na licencji GNU GPL w wersji 3 lub, do wyboru, dowolnej późniejszej
(`GPL-3.0-or-later`). Możesz go używać, zmieniać i rozdawać. Jeśli rozdajesz go dalej, także przerobionego,
udostępnij kod na tej samej licencji. Program jest bez żadnej gwarancji. Pełny tekst jest w pliku [LICENSE](LICENSE).

Moduły PawnIO (`internal/pawn/modules`) są na licencji GNU LGPL 2.1 lub późniejszej, a tabela płyt (`internal/probe/boards.txt`)
powstała z LibreHardwareMonitor i jest na Mozilla Public License 2.0. Sam sterownik PawnIO nie jest częścią Blackboxa.

Krój pisma Archivo ma własną licencję, SIL Open Font License:
[internal/web/ui/fonts/LICENSE.txt](internal/web/ui/fonts/LICENSE.txt).
