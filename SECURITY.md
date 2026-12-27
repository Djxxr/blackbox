# Bezpieczeństwo

Blackbox bywa administratorem, więc tu jest spisane, kiedy, po co i co go wtedy ogranicza.

## Czym Blackbox nie jest

To nie jest antywirus. Nie szuka złośliwego oprogramowania i nie zastępuje ochrony systemu. Nie wyłącza Defendera, Memory Integrity, SmartScreen,
Secure Boot ani UAC i nie ma do tego przycisku.

## Procesy

| Proces | Prawa | Co może | Kiedy działa |
| --- | --- | --- | --- |
| Blackbox w tle | zwykłe konto | mierzy, zapisuje, podaje okno na `127.0.0.1` | cały czas |
| `deep` | administrator | czyta SMART, minidumpy, dziennik startu | po kliknięciu, do 3 minut |
| `tune` | administrator | zapisuje ustawienia z zamkniętej listy | po kliknięciu, chwilę |
| `maintain` | administrator | uruchamia zadanie z zamkniętej listy | po kliknięciu |
| `trace` | administrator | słucha zdarzeń jądra o sterownikach i dyskach | po kliknięciu, do 15 minut |
| `frames` | administrator | liczy klatki albo dopisuje konto do grupy „Użytkownicy dzienników wydajności” | po kliknięciu, do końca grania |
| `apps` | administrator | instaluje, aktualizuje, usuwa pakiety po nazwie | po kliknięciu, tylko przy „jednej zgodzie na wszystko” i na Linuksie |
| `setup` | administrator | kopiuje własny plik do Program Files (Linux: `/usr/local`), dodaje wpis do menu i listy programów albo je usuwa | po kliknięciu, chwilę |
| Blackbox Cooling | usługa | czyta czujniki, zmienia prędkość wentylatorów na znanych płytach | jeśli ją zainstalujesz |
| `cooling-guard` | jak usługa | przywraca ustawienia BIOS-u i kończy usługę Cooling, gdy ta zamilknie | razem ze sterowaniem |
| Blackbox Sensors | usługa | czyta rejestry CPU i układu czujników | jeśli ją zainstalujesz |

## Kto może czego spróbować

**Strona w przeglądarce.** Okno słucha tylko na `127.0.0.1`, sprawdza `Host` i `Origin`, wpuszcza po jednorazowej wejściówce ważnej minutę, a potem po
ciasteczku `HttpOnly`, `SameSite=Strict`. CSP pozwala tylko na własne pliki.

**Inny użytkownik tego komputera.** Sekret leży w katalogu konta z prawami tylko dla niego.

**Program działający na tym samym koncie.** Przed nim Blackbox nie chroni i nie może: taki program ma te same prawa, co Ty. Pilnuje za to, żeby nie dało się przez
Blackboxa dostać więcej. Procesy administratora:

- przyjmują tylko nazwy z zamkniętej listy, a nie polecenia ani ścieżki; nazwa pakietu nie może zaczynać się od `-` ani zawierać spacji,
- ładują DLL tylko z `System32` i zaczynają z czystym środowiskiem (oprócz `apps`, bo instalatory potrzebują zwykłego; tam `winget` jest brany z pakietu
  systemowego, a nie ze ścieżki, którą da się podmienić),
- nie zapisują plików w katalogu użytkownika, tylko oddają wynik przez lokalne połączenie z tokenem na jedną pracę.

**Usługa Cooling** przyjmuje polecenia, więc jest osobna od Sensors, która nie przyjmuje żadnych. Słucha na lokalnym potoku dostępnym tylko dla systemu, administratora
i konta, które ją włączyło. Każde ustawienie sprawdza sama: minimum pompy, próg temperatury i zakres są w usłudze, więc program z tego konta może co najwyżej zrobić hałas
albo włączyć ciszę w dozwolonych granicach. Pliki usługi i jej ustawienia leżą w Program Files, gdzie zapisuje tylko administrator.

**Podstawiony plik `.blackbox`.** Nie może wyjść poza katalog konta, trafić do `.ssh`, autostartu ani podobnych miejsc, a ustawienia przyjmuje tylko z listy w programie.
Wczytanie niczego nie zmienia, pokazuje plan. Nadal może zawierać konfigurację, której nie chcesz, więc otwieraj tylko własne pliki.

**Podmieniona aktualizacja.** Opis wydania ma podpis ed25519, a klucz publiczny jest w programie. Podpis, sumę SHA-256 i to, że wersja jest nowsza, proces administratora
sprawdza sam na treści, którą zaraz zapisze. Podmiana pliku między pobraniem a zgodą nic więc nie da. Klucz prywatny ma tylko wydawca i nie ma go w repozytorium.

## Znane ograniczenia

- `blackbox.exe` nie jest podpisany certyfikatem, więc Windows pokazuje „nieznany wydawca” i nie odróżni oryginału od podróbki.
- Plik w Dokumentach może podmienić każdy program z tego konta. Następna zgoda administratora trafiłaby wtedy do podmienionego pliku. Naprawia to instalacja
  w Program Files.
- „Jedna zgoda na wszystko” oznacza, że każdy instalator z listy działa jako administrator, także taki, który sam by o to nie poprosił.

- Członek grupy „Użytkownicy dzienników wydajności” może też z innych programów słuchać zdarzeń wydajności całego systemu. Dlatego Blackbox dopisuje do niej tylko
  na osobne kliknięcie, a bez tego wystarczy jednorazowy pomiar.

## Zgłoszenie dziury

Prywatnie do autora, a nie w publicznym issue. Opisz kroki i wersję (`blackbox version`).
