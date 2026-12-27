// Settings: jak nagrywać, co wolno czytać i co się z tym dzieje.

import { driverCard } from "./driver.js";
import { applyLook } from "./look.js";
import { enter } from "./motion.js";
import { openSetup } from "./setup.js";
import { ask, button, bytes, choice, confirm, count, element, group, make, memory, plural, send, share, toggle, when } from "./words.js";

const TABS = { general, recording, sensors, access, about };
const POLL_MS = 700;
const SOURCES = {
  smart: ["SMART", "Stan dysków: zużycie, temperatura, błędy. Ostrzega, zanim dysk padnie."],
  dumps: ["Minidumpy", "Pliki po Blue Screen. Potrafią wskazać sterownik, w którym wystąpił błąd."],
  boot: ["Boot log", "Ile trwał start systemu i co go spowolniło."],
};

let tab = "";
let state = null;
let system = "";
let polling = 0;

export async function showSettings(target) {
  const next = target in TABS ? target : "general";
  const moved = next !== tab;
  tab = next;
  clearTimeout(polling);
  for (const link of document.querySelectorAll("#settings .side a")) link.toggleAttribute("aria-current", link.hash === `#settings/${tab}`);
  const [settings, now] = await Promise.all([ask("settings"), ask("now")]);
  [state, system] = [settings, now.system];
  await TABS[tab](now);
  if (moved) enter(element("form"), { y: 10 });
}

const show = (...parts) => element("form").replaceChildren(...parts);

async function save(change) {
  state.settings = await send("settings", change);
  applyLook(state.settings);
}

function general() {
  const { settings } = state;
  const pick = (title, note, name, options) => choice(title, note, name, options, settings[name], async (value) => {
    await save({ [name]: value });
    if (name === "language") location.reload();
  });
  const again = make("button", "Otwórz konfigurator");
  again.type = "button";
  again.addEventListener("click", () => openSetup().catch((error) => (again.textContent = error.message)));
  const wizard = make("div", "", "toggle");
  const text = make("span");
  text.append(make("b", "Konfigurator"), make("small", "Te same pytania co przy pierwszym uruchomieniu."));
  wizard.append(text, again);

  show(
    group("Wygląd i język", "",
      pick("Zakres", "Prosty pokazuje najważniejsze miejsca. Niczego nie wyłącza, a wyszukiwarka i tak znajdzie resztę.", "mode", [["simple", "Prosty"], ["full", "Pełny"]]),
      pick("Language / Język", "Okno, powiadomienia i terminal.", "language", [["auto", "Jak w systemie"], ["pl", "Polski"], ["en", "English"]]),
      pick("Opisy", "Technicznie znaczy: źródło, ID i oryginalna treść wpisu, bez wyjaśnień na wierzchu.", "style", [["plain", "Prostym językiem"], ["technical", "Technicznie"]]),
      pick("Tekst", "Większy powiększa całe okno.", "text", [["normal", "Zwykły"], ["large", "Większy"]]),
      pick("Widok po otwarciu", "Od czego zaczyna się okno.", "start", [["overview", "Overview"], ["issues", "Issues"], ["timeline", "Timeline"], ["hardware/sensors", "Sensors"]]),
      toggle("Animacje", "Po wyłączeniu wszystko pojawia się od razu. Zmniejsza to też zużycie, gdy okno jest otwarte.", settings.motion === "full", (on) => save({ motion: on ? "full" : "reduced" }))),
    group("Działanie", "",
      toggle("Autostart", "Blackbox widzi tylko to, co dzieje się, gdy działa. Bez autostartu po crashu może nie być pomiarów.", state.autostart, (on) => send("autostart", on)),
      pick("Powiadomienia", "„Ważne” to Blue Screen, nagłe wyłączenie, błąd dysku i przegrzanie CPU. „Wszystkie” to także crashe programów.", "alert", [["off", "Żadne"], ["serious", "Ważne"], ["all", "Wszystkie"]]),
      wizard));
}

function recording(now) {
  const { settings, directory, size } = state;
  const open = make("button", "Otwórz folder");
  open.type = "button";
  open.addEventListener("click", () => send("open", directory).catch((error) => (open.textContent = error.message)));
  const erase = make("button", "Usuń historię");
  erase.type = "button";
  erase.addEventListener("click", async () => {
    if (!await confirm("Usunąć całą historię?", "Znikną pomiary, snapshoty systemu i wynik Deep scan. Ustawienia zostaną. Tego nie da się cofnąć.", "Usuń historię")) return;
    erase.disabled = true;
    try {
      await send("erase", true);
      erase.textContent = "Usunięta";
    } catch (error) {
      erase.textContent = error.message;
    }
  });
  const data = make("div", "", "toggle");
  const text = make("span");
  text.append(make("b", `Historia zajmuje ${bytes(size)}`), make("small", directory));
  const buttons = make("span", "", "buttons");
  buttons.append(open, erase);
  data.append(text, buttons);

  show(group("Recording", `Od startu Blackbox zużywa średnio ${share(now.selfCpu)} CPU, a teraz zajmuje ${memory(now.selfMem)} RAM-u. Otwarte okno liczy się osobno, bo rysuje je przeglądarka.`,
    choice("Częstotliwość", "Eco mierzy rzadziej, więc jest lżejszy dla laptopa na baterii, ale krótkie freeze mogą mu umknąć.", "interval",
      state.intervals.map((seconds) => [seconds, seconds === 2 ? "Standard, co 2 s" : `Eco, co ${seconds} s`]), settings.interval, (interval) => save({ interval })),
    choice("Czułość na freeze", "Wysoka pokaże też drobne przycięcia. Niska zostawi tylko te, które naprawdę czuć.", "slow",
      [["low", "Niska"], ["normal", "Zwykła"], ["high", "Wysoka"]], settings.slow, (slow) => save({ slow })),
    choice("Ile pamiętać", "Starsze pomiary są usuwane same. Zmiany w systemie i eventy zostają 120 dni.", "keep",
      state.keeps.map((days) => [days, `${days} dni`]), settings.keep, async (keep) => {
        if (keep < state.settings.keep && !await confirm(`Zostawić tylko ${keep} dni?`, "Starsze pomiary zostaną od razu usunięte.", "Usuń starsze")) return showSettings("recording");
        await save({ keep });
      }),
    data));
}

function sensors() {
  const { settings } = state;
  const windows = system === "windows";
  const own = (name, title, note) => toggle(title, note, settings[name], (on) => save({ [name]: on }));
  const view = make("a", "Zobacz czujniki");
  view.href = "#hardware/sensors";
  const link = make("p");
  link.append(view);
  const cards = [...new Set(state.cards ?? [])];
  const main = cards.length > 1 ? [group("GPU", "",
    choice("Główna karta", "Z tej karty pochodzą obciążenie i temperatura. Automatycznie wybierana jest osobna, a nie wbudowana w procesor.", "card",
      [["", "Automatycznie"], ...cards.toSorted().map((name) => [name, name])], cards.includes(settings.card) ? settings.card : "", (card) => save({ card })))] : [];
  show(
    ...main,
    group("Sensors", "", own("sensors", "Nagrywaj czujniki", "Po crashu widać dzięki temu ostatnie temperatury i napięcia."), link),
    ...(windows ? [
      group("Temperatura CPU, napięcia i wentylatory", "", driverCard()),
      group("Inne programy", "", own("outside", "Czytaj z LibreHardwareMonitor i HWiNFO", "Działa zamiast sterownika, gdy jeden z tych programów jest włączony na tym komputerze. LibreHardwareMonitor musi mieć uruchomiony Remote Web Server, a HWiNFO opcję Shared Memory Support.")),
    ] : [make("p", "Na Linuksie czujniki podaje sam system, więc nie trzeba nic instalować.", "dim")]));
}

async function access() {
  const { settings } = state;
  const windows = system === "windows";
  const own = (name, title, note) => toggle(title, note, settings[name], (on) => save({ [name]: on }));
  const basic = group("Zwykłe konto", "Działa cały czas w tle. Bez hasła i bez praw administratora.",
    own("eventLog", windows ? "Event Log" : "Journal", "Crashe, Blue Screeny, błędy dysku. Bez tego Blackbox zobaczy tylko obciążenie i freeze."),
    own("sensors", "Czujniki", "Temperatury, napięcia, wentylatory, pobór mocy i bateria, co kilkanaście sekund."),
    own("inventory", "Lista programów, sterowników i ustawień", "Pozwala powiedzieć, co zmieniło się przed awarią."),
    own("window", "Program na pierwszym planie", "Zapisuje samą nazwę programu, nigdy tytuł okna. Dzięki temu wiadomo, w czym był freeze."),
    own("network", "Sprawdzanie sieci", "Co kilka sekund pinguje router, 1.1.1.1 i 8.8.8.8 oraz pyta DNS o example.com. Dzięki temu wiadomo, czy laguje net, czy komputer. To wychodzi do internetu."));

  const deep = await ask("deep");
  if (tab !== "access") return;
  const run = make("button", "", "main");
  run.type = "button";
  const answer = make("div", "", "answer");
  const paint = ({ running, failure, report }) => {
    const any = Object.keys(SOURCES).some((name) => state.settings[name]);
    run.disabled = running || !any;
    run.textContent = running ? "Czekam na zgodę systemu" : "Uruchom Deep scan";
    answer.replaceChildren(...(failure ? [make("p", `Nie wyszło: ${failure}.`.replace(/\.\.$/, "."))] : []), ...(report ? result(report) : []));
    clearTimeout(polling);
    if (running) polling = setTimeout(async () => tab === "access" && paint(await ask("deep")), POLL_MS);
  };
  const sources = Object.entries(SOURCES).filter(([name]) => windows || name !== "dumps").map(([name, [title, note]]) =>
    toggle(title, note, settings[name], async (on) => {
      await save({ [name]: on });
      paint(await ask("deep"));
    }));
  run.addEventListener("click", async () => {
    try {
      await send("deep", true);
      paint(await ask("deep"));
    } catch (error) {
      paint({ running: false, failure: error.message, report: deep.report });
    }
  });
  const promise = make("ul", "", "promise");
  promise.append(
    make("li", `${windows ? "Windows" : "System"} zapyta o zgodę za każdym razem. Blackbox nie widzi hasła i nie zapamiętuje zgody.`),
    make("li", "Osobny proces odczyta tylko to, co włączysz, i zaraz się zamknie. Niczego nie zmienia ani nie instaluje."),
    make("li", "Wynik zostaje na tym komputerze razem z resztą historii."));
  const scan = group("Administrator: Deep scan", "Głębszy odczyt na żądanie. Domyślnie wszystko jest wyłączone.", ...sources, promise, run, answer);
  const never = group("Czego Blackbox nie czyta", "Treści plików, haseł, klawiszy, historii przeglądarki, tytułów okien i ekranu. Nie ma na to przełącznika, bo program tego nie potrafi.");
  show(basic, scan, never);
  paint(deep);
}

function result({ time, disks, dumps, boots, problems, read }) {
  const rows = [make("h3", `Ostatni Deep scan: ${when(Date.parse(time)).toLowerCase()}`)];
  const line = (name, text, alarm) => {
    const row = make("p", "", alarm ? "file alarm" : "file");
    row.append(make("span", name), make("b", text));
    rows.push(row);
  };
  for (const { name, status, wear, temperature, hours, errors } of disks) {
    const facts = [status === "Healthy" || status === "OK" ? "SMART OK" : status];
    if (wear !== null) facts.push(`zużycie ${wear}%`);
    if (temperature !== null) facts.push(`${temperature}°C`);
    if (hours !== null) facts.push(`${count(hours)} godz. pracy`);
    if (errors) facts.push(plural(errors, "błąd", "błędy", "błędów"));
    line(name, facts.join(", "), !["Healthy", "OK"].includes(status) || errors > 0 || wear >= 90);
  }
  for (const { file, code, module, kernel } of dumps) {
    line(file, `${code}, ${module ? `${module}${kernel ? " (część Windowsa)" : ""}` : "bez wskazania sterownika"}`);
  }
  if (read.includes("dumps") && !dumps.length && system === "windows") line("Minidumpy", "Windows nie zapisał żadnego");
  if (boots[0]) line("Start systemu", `${count(boots[0].total / 1000)} s`);
  else if (read.includes("boot")) line("Start systemu", "brak wpisów");
  for (const [source, problem] of Object.entries(problems)) line(SOURCES[source][0], problem, true);
  return rows;
}

function about(now) {
  const facts = make("dl");
  for (const [term, text] of [
    ["Wersja", now.version],
    ["Do czego służy", "Pomaga dojść, czemu coś zaliczyło crash, zawiesiło się albo zwolniło. Podaje fakty z Event Logu i pomiarów, a przyczyny opisuje jako poszlaki."],
    ["Czym nie jest", "Nie jest antywirusem i go nie zastępuje. Nie szuka malware'u i nie mówi, czy coś jest bezpieczne."],
    ["Sieć", state.settings.network ? "Sprawdzanie sieci jest włączone, więc Blackbox pinguje router, 1.1.1.1 i 8.8.8.8 oraz pyta DNS o example.com. Niczego więcej nie wysyła." : "Sam z siebie nigdzie się nie łączy. Okno rozmawia tylko z tym komputerem, a z internetem łączy się dopiero to, co włączysz albo klikniesz."],
    ["Licencja", "GNU GPL 3 lub późniejsza, bez żadnej gwarancji. Copyright (C) 2026 djxxr."],
  ]) facts.append(make("dt", term), make("dd", text));
  const place = make("article");
  show(place, group("Blackbox", "Open source system diagnostics", facts));
  installation(place).catch((error) => place.replaceChildren(make("p", error.message, "alarm")));
}

let following = 0;

/** Instalacja i nowe wersje. Każdy krok zaczyna kliknięcie. */
async function installation(box) {
  clearTimeout(following);
  const { setup, version, available, fresh, notes, at, step, percent, failure } = await ask("setup");
  if (!box.isConnected) return;
  dispatchEvent(new Event("news"));
  const again = () => box.isConnected && installation(box);
  const act = (action) => async () => { await send("setup", action); again(); };
  const parts = [make("h2", "Instalacja i aktualizacje")];
  if (step) {
    parts.push(make("p", percent >= 0 ? `${step}, ${percent}%` : step, "working"));
    following = setTimeout(() => again()?.catch?.(() => {}), 1000);
  }
  if (failure) parts.push(make("p", failure, "alarm"));
  if (setup.managed) parts.push(make("p", "Program zainstalował menedżer pakietów i on go aktualizuje, razem z resztą systemu albo w Apps.", "dim"));
  else if (setup.here) parts.push(make("p", `Wersja ${version} jest zainstalowana w systemie. Odinstalujesz ją jak każdy inny program.`, "dim"));
  else {
    const row = make("div", "", "toggle");
    const text = make("span");
    text.append(make("b", setup.version ? `Zainstalowana jest wersja ${setup.version}, a działa ${version}` : "Ten plik działa stamtąd, gdzie leży"),
      make("small", "Instalacja przenosi go tam, gdzie zapisuje tylko administrator, więc nikt go nie podmieni. Dodaje też program do menu i do listy programów. Nagrania i ustawienia zostają."));
    row.append(text, button(setup.version ? "Zastąp tą wersją" : "Zainstaluj", act("install"), setup.version || fresh ? "" : "main"));
    parts.push(row);
  }
  if (available && !setup.managed) {
    parts.push(toggle("Sprawdzaj nowe wersje", "Raz na dobę pyta serwer z wydaniami. Nie wysyła numeru wersji ani niczego o komputerze. Instaluje dopiero po kliknięciu.", state.settings.updates, async (on) => {
      await save({ updates: on, asked: true });
      if (on) await act("check")();
    }));
    const row = make("div", "", "toggle");
    const text = make("span");
    text.append(make("b", fresh ? `Jest wersja ${fresh}` : "Nowa wersja"), make("small", fresh ? notes.join(" ") : Date.parse(at) > 0 ? `Sprawdzone ${when(Date.parse(at)).toLowerCase()}. Masz najnowszą.` : "Jeszcze nie sprawdzone."));
    row.append(text, fresh ? button("Pobierz i zainstaluj", act("update"), "main") : button("Sprawdź teraz", act("check")));
    parts.push(row);
  } else if (!setup.managed) parts.push(make("p", "Ta kompilacja nie ma adresu z wydaniami, więc sama niczego nie sprawdza. Nowszy plik po prostu uruchom i kliknij tutaj „Zastąp tą wersją”.", "dim"));
  box.replaceChildren(...parts);
}
