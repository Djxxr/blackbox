# Postęp 0.8 → 1.0

Zapis roboczy. Jeśli praca się przerwie, zaczyna się od „Dalej”.

## Zmiany po 1.0

- **1.2.0.** Nawigacja: jeden klik wchodzi do folderu, foldery mają adresy, zakładki pamiętają miejsce, a „Wstecz” także przewinięcie. Storage podzielone na trzy części, z widokiem
  „Największe”, który pomija wspólne foldery, i szukaniem folderu.
- **1.1.0.** Storage od nowa: lista „możesz spokojnie zwolnić”, znaczki przy folderach, zwykła lista obok mapy. Systemu i programów nie da się stąd usunąć. Cache jest przekładany
  do osobnego folderu i dopiero on idzie do kosza, więc otwarte pliki zostają. Sprawdzone na sztucznym układzie katalogów Windowsa, nie na prawdziwym dysku. `rbx-storage` Robloxa
  celowo pominięte, bo brakuje pewnego źródła, że da się je usunąć bez skutków.
- **1.0.1.** Dyski SATA: główny program nie używał praw administratora, nawet gdy je miał, a zwykły odczyt zasłaniał wynik Deep scan. Jest przycisk „Odczytaj wszystkie dyski”,
  druga droga przez ATA PASS THROUGH, trzecia przez Windowsa i powód przy dysku, który odmówił. Same odpowiedzi dysków SATA nie są jeszcze sprawdzone na prawdziwym sprzęcie.

## Zrobione

- **Etap 0, fundament.** `blackbox test` (tylko odczyt) na prawdziwym Windowsie 11: 0 problemów, 23 czujniki. Procesy administratora ładują DLL tylko z System32 i mają czyste
  środowisko. SECURITY.md. Moduły = przełączniki w Settings; wyłączony nie ma wątku ani odczytu.
- **Etap 1, Apps.** winget, pacman, apt, dnf, Flatpak. Kolejka, jedna zgoda na całość, resztki do kosza.
- **Etap 2, Fresh install.** Profil do pliku, plan z odznaczaniem, wznowienie po restarcie, cztery zestawy startowe.
- **Etap 3, Cooling.** Silnik i zabezpieczenia testowane na udawanym komputerze (awaria płyty, czujnika, strażnika, usługi, obcy program, uśpienie, zacięty wentylator). Zapis do ITE
  sprawdzony na udawanym układzie rejestr po rejestrze. Potok, usługa i strażnik sprawdzone pod Wine i na Linuksie.
- **Etap 4, dyski.** SMART z historią (NVMe i SATA), pomiar prędkości, mapa dysku, wzrost folderów, duplikaty, usuwanie do kosza.
- **Etap 5, czemu się psuje.** Nagranie freeze'a (ETW na Windowsie, PSI na Linuksie), porównanie minidumpów ze stosem, początek kłopotu z argumentami w obie strony.
- **Etap 6, gry.** FPS, 1% low i przycięcia bez dotykania gry, powody z porównaniem do reszty gry, profil każdej gry razem z wentylatorami.
- **Etap 7, dla każdego.** Instalacja, czyste odinstalowanie i podpisane aktualizacje. Tryb prosty i pełny. Angielski w oknie, powiadomieniach i terminalu. Check mówi też o
  brakujących sterownikach, aktualizacjach i XMP. Manifest winget, PKGBUILD i testy na GitHubie są gotowe, ale nieopublikowane.
- **Okno.** Sześć zakładek: Overview, History, Hardware, System, Apps, Optimize. Stare adresy prowadzą w nowe miejsca.

## Dalej

- Sprawdzić na prawdziwym sprzęcie to, co jest na liście niżej, najpierw wentylatory.
- Nowe wydanie: numer w `main.go` i `assets/resources.rc`, opis w `packaging/news.json`, `packaging/release.sh` z kluczem, pliki do Releases. Potem winget i AUR.

## Decyzje

- O nowe wersje Blackbox pyta GitHuba dopiero po zgodzie. Pytanie pada raz, w konfiguratorze albo w oknie. Aktualizacja pliku uruchomionego z folderu instaluje go w systemie,
  a stary plik uruchomiony później otwiera zainstalowaną, nowszą wersję.
- W trybie prostym znikają z menu Tuning, Maintenance, Stability, Processes, Event Log i spisy systemu. Kto używał wcześniejszej wersji, ma dalej tryb pełny.
- Na Linuksie komenda i pakiet nazywają się `blackbox-pc`, bo `blackbox` to w Archu menedżer okien.
- Angielski powstaje z gotowych zdań, a nie z kluczy, żeby kod dało się czytać. Test pilnuje, że nic nie zostało bez tłumaczenia.
- Resztki po programie: tylko dokładna nazwa programu albo producenta, bez rejestru. Mniej znalezionych, zero cudzych skasowanych.
- pacman aktualizuje tylko cały system.
- Odmowa zgody kończy całą kolejkę, zamiast pytać o każdy program z osobna.
- Profil nie włącza sprawdzania sieci, bo to jedyny moduł, który wychodzi do internetu.
- Sterowników i BIOS-u (XMP) Blackbox nie zmienia, tylko mówi w Check, czego brakuje.

- Mapa dysku chodzi po katalogach wieloma wątkami, bez czytania MFT. Jest wolniejsza od WizTree, ale nie potrzebuje administratora.
- SMART dysków SATA czyta usługa Sensors, bo Windows nie daje go zwykłemu kontu (sprawdzone na prawdziwym komputerze: 3 dyski SATA i NVMe za starym sterownikiem).
- Cooling to osobna usługa, bo Sensors ma nie przyjmować żadnych poleceń.
- Nuvoton na Windowsie zostaje do odczytu: bez płyty do sprawdzenia zapis byłby zgadywaniem.
- Główna karta to zawsze osobna przed wbudowaną; pamięć rozstrzyga dopiero potem, bo wbudowana potrafi zarezerwować więcej niż ma osobna. Wybór można zmienić w Settings.
- Gdy głównej karty nie da się odczytać, okno mówi „brak odczytu”, a nie pokazuje wbudowanej.
- Karta NVIDIA idzie przez jej własny sterownik (NVML), a nie przez rejestry, więc jej ochrona termiczna działa dalej.
- Podgląd krzywej liczy ten sam silnik, który steruje. Nie udaje, że zna wpływ krzywej na temperatury.

## Na prawdziwym sprzęcie niesprawdzone

- **instalacja, aktualizacja i odinstalowanie Blackboxa** na prawdziwym Windowsie (pełna droga sprawdzona w Wine i na Linuksie),
- wybór głównej karty na komputerze z RTX i kartą wbudowaną (sprawdzony na danych testowych), odczyt przez prawdziwe nvidia-smi na Linuksie,
- lista urządzeń bez sterownika na prawdziwym Windowsie,
- **każdy zapis do prawdziwych wentylatorów i pompy**, w tym oddanie sterowania po uśpieniu i po zabiciu usługi,
- liczenie klatek w prawdziwej grze (odczyt zdarzeń sprawdzony na danych testowych), dopisanie konta do grupy,
- nagranie freeze'a przez ETW (układ struktur i odczyt zdarzeń sprawdzone na danych testowych, sama sesja jądra nie),
- stos w prawdziwych minidumpach (sprawdzony na zrobionych do testów),
- odczyt SMART dysków SATA przez usługę i Deep scan (parsery sprawdzone na danych testowych), pomiar prędkości na Windowsie,
- sterowanie wentylatorem GTX 1050 Ti (karta może odmówić, wtedy zostaje przy swojej krzywej),

- instalacja, aktualizacja i usunięcie programu przez okno (sprawdzony jest odczyt listy z winget),
- „jedna zgoda na wszystko” z prawdziwym UAC,
- odtworzenie profilu na świeżym systemie; pacman, dnf i Flatpak; nazwy pakietów Linuksa w zestawach (nazwy winget porównane z repozytorium winget-pkgs),
- Tuning wymagający administratora, Maintenance, test stabilności, Game boost, czyszczenie, odinstalowanie usługi,
- inne płyty główne niż Gigabyte B550 AORUS ELITE V2.
