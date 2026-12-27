// Konfigurator przy pierwszym uruchomieniu. Nic nie zapisuje, dopóki nie dojdzie się do końca albo go nie pominie.

import { driverCard } from "./driver.js";
import { Trace } from "./live.js";
import { applyLook } from "./look.js";
import { enter } from "./motion.js";
import { ask, confirm, element, make, send, toggle } from "./words.js";

const ALL = [hello, voice, reading, hardware, running, deeper];
const UPDATES = "Raz na dobę Blackbox zapyta GitHuba o numer najnowszej wersji. Nie wyśle niczego o Tobie ani o komputerze, ale GitHub zobaczy adres IP. Instaluje dopiero po kliknięciu.";
let steps = ALL;

let step = 0;
let draft = {};
let autostart = false;
let windows = true;
let releases = false; // czy ta kompilacja wie, gdzie szukać nowych wersji
let trace = null; // żywy zapis CPU na pierwszej stronie
let polling = 0;

/** Kto ma konfigurator za sobą, a nie widział pytania o sterownik, dostaje raz tylko tę jedną stronę. */
export async function offerDriver() {
  const { supported, service } = await ask("driver");
  if (supported && service === "missing") await openSetup([hardware]);
  else await send("settings", { offered: true });
}

/** Kto ma konfigurator za sobą, dostaje to pytanie raz. Bez zgody Blackbox o nic nie pyta internetu. */
export async function askAboutUpdates() {
  const { available, setup } = await ask("setup");
  if (!available || setup.managed) return;
  const updates = await confirm("Sprawdzać nowe wersje?", UPDATES, "Sprawdzaj");
  await send("settings", { updates, asked: true });
  if (updates) await send("setup", "check");
}

export async function openSetup(only = null) {
  const dialog = element("setup");
  if (dialog.open) return;
  const [state, now, { available, setup }] = await Promise.all([ask("settings"), ask("now"), ask("setup")]);
  releases = available && !setup.managed;
  draft = { ...state.settings };
  autostart = state.autostart;
  windows = now.system === "windows";
  steps = only ?? ALL.filter((page) => windows || page !== hardware); // Linux ma czujniki bez sterownika
  step = 0;
  dialog.showModal();
  render(0);
}

/** Zapisuje tylko to, co człowiek zobaczył. Pominięcie zostawia ustawienia takie, jakie są. */
async function finish(whole) {
  const dialog = element("setup");
  quiet();
  try {
    const everything = whole && steps.length > 1;
    if (everything) await send("autostart", autostart);
    applyLook(await send("settings", { ...(everything ? draft : {}), setup: true, offered: true, ...(everything ? { asked: true } : {}) }));
    dialog.close();
    if (everything && releases && draft.updates) await send("setup", "check");
    if (whole) dispatchEvent(new Event("hashchange"));
  } catch (error) {
    element("setup-problem").textContent = error.message;
  }
}

function quiet() {
  clearInterval(polling);
  trace?.stop();
  trace = null;
}

function render(direction) {
  quiet();
  const page = element("setup-page");
  const [title, ...content] = steps[step]();
  const heading = make("h1", title);
  heading.tabIndex = -1;
  page.replaceChildren(heading, ...content);
  page.scrollTop = 0;
  const canvas = page.querySelector("canvas");
  if (canvas) {
    trace = new Trace();
    trace.attach("cpu", canvas);
    trace.start().catch(() => {});
    const measure = async () => trace?.add(await ask("now"));
    measure().catch(() => {});
    polling = setInterval(() => measure().catch(() => {}), 2000);
  }
  heading.focus({ preventScroll: true });
  if (direction) enter(page, { x: direction * 44, duration: 320 });
  element("setup-problem").textContent = "";
  element("setup-back").hidden = !step;
  element("setup-next").textContent = steps.length === 1 ? "Zamknij" : step === steps.length - 1 ? "Gotowe" : "Dalej";
  element("setup-skip").hidden = steps.length === 1;
  element("setup-count").textContent = steps.length > 1 ? `${step + 1} z ${steps.length}` : "";
  element("setup-line").style.transform = `scaleX(${(step + 1) / steps.length})`;
}

const change = (name) => async (value) => { draft[name] = value; };

function hello() {
  const facts = make("ul", "", "plain-list");
  facts.append(
    row("Nagrywa", "Co 2 sekundy zapisuje, co robi CPU, RAM, dysk i GPU. Dzięki temu po crashu da się cofnąć i zobaczyć, co było chwilę wcześniej."),
    row("Tłumaczy", "Blue Screen, freeze i wpisy z Event Logu zamienia na zrozumiałe zdania. Fakty zawsze stoją osobno od przypuszczeń."),
    row("Zostaje u Ciebie", "Nie ma konta ani chmury. Nic nie wychodzi z tego komputera, chyba że sam skopiujesz raport."),
  );
  return ["Blackbox pamięta, co działo się z komputerem", facts,
    make("p", "To nie jest antywirus i żadnego nie zastępuje. Niczego też nie naprawia bez pytania.", "dim"),
    make("p", "Twój CPU w tej chwili:", "live-title"), make("canvas")];
}

function row(name, text) {
  const item = make("li");
  item.append(make("b", name), make("span", text));
  return item;
}

function voice() {
  const options = make("div", "", "voices");
  const add = (value, name, note, sample) => {
    const label = make("label");
    const input = make("input");
    Object.assign(input, { type: "radio", name: "voice", checked: draft.style === value });
    input.addEventListener("change", () => (draft.style = value));
    const body = make("span");
    body.append(make("b", name), make("small", note), sample);
    label.append(input, body);
    options.append(label);
  };
  const plain = make("span", "", "sample");
  plain.append(make("strong", "Dysk odpowiadał za wolno"), "Windows musiał powtórzyć zapis albo odczyt. Komputer mógł w tym czasie stanąć.");
  const raw = make("span", "", "sample");
  raw.append(make("strong", "disk, ID 153"), "The IO operation at logical block address 0x2a4c10 for Disk 0 was retried.");
  add("plain", "Prostym językiem", "Każdy znany wpis ma wyjaśnienie i podpowiedź, co dalej.", plain);
  add("technical", "Technicznie", "Źródło, ID i oryginalna treść. Bez wyjaśnień na wierzchu.", raw);
  const large = toggle("Większy tekst", "Powiększa całe okno.", draft.text === "large", async (on) => {
    draft.text = on ? "large" : "normal";
    applyLook({ ...draft, style: "plain" });
  });
  const whole = toggle("Pokaż od razu wszystko", "Bez tego menu ma tylko najważniejsze miejsca. Resztę odsłania przycisk „Pokaż wszystko”.", draft.mode === "full", async (on) => { draft.mode = on ? "full" : "simple"; });
  return ["Jak ma do Ciebie mówić?", options, large, whole];
}

function reading() {
  const own = (name, title, note) => toggle(title, note, draft[name], change(name));
  return ["Co może czytać?", make("p", "Wszystko działa na zwykłym koncie, bez administratora. Wyłącz to, czego nie chcesz.", "dim"),
    own("eventLog", windows ? "Event Log" : "Journal", "Crashe, Blue Screeny i błędy dysku. Bez tego Blackbox zobaczy tylko obciążenie i freeze."),
    own("sensors", "Czujniki", "Temperatury, napięcia, wentylatory i bateria. Pomagają odróżnić przegrzanie od awarii."),
    own("inventory", "Lista programów, sterowników i ustawień", "Pozwala powiedzieć, co zmieniło się przed awarią."),
    own("window", "Nazwa programu na pierwszym planie", "Sama nazwa, nigdy tytuł okna."),
    own("network", "Sprawdzanie sieci", "Powie, czy laguje net, czy komputer. Pinguje router, 1.1.1.1 i 8.8.8.8 oraz pyta DNS o example.com. To wychodzi do internetu, więc jest wyłączone, dopóki nie zdecydujesz inaczej."),
    ...(releases ? [own("updates", "Sprawdzaj nowe wersje", UPDATES)] : [])];
}

function hardware() {
  return ["Dodać temperaturę CPU i napięcia?",
    make("p", "Przydają się, gdy komputer sam się wyłącza: widać wtedy, czy się przegrzał albo czy siadał zasilacz.", "dim"),
    driverCard(),
    make("p", "Nic nie zainstaluje się bez kliknięcia. Wrócisz do tego w Settings, Sensors.")];
}

function segments(title, note, name, options) {
  const box = make("fieldset", "", "toggle");
  const text = make("span");
  text.append(make("b", title), make("small", note));
  const list = make("span", "", "segments");
  for (const [value, label] of options) {
    const option = make("label");
    const input = make("input");
    Object.assign(input, { type: "radio", name: `setup-${name}`, checked: draft[name] === value });
    input.addEventListener("change", () => (draft[name] = value));
    option.append(input, make("span", label));
    list.append(option);
  }
  box.append(make("legend", title), text, list);
  return box;
}

function running() {
  return ["Kiedy ma działać?",
    toggle("Autostart", "Polecane. Blackbox widzi tylko to, co dzieje się, gdy działa, więc bez autostartu po crashu może nie być pomiarów.", autostart, async (on) => { autostart = on; }),
    segments("Częstotliwość", "Eco jest lżejszy dla laptopa na baterii, ale krótki freeze może mu umknąć.", "interval", [[2, "Standard"], [5, "Eco"]]),
    segments("Ile pamiętać", "Miesiąc zajmuje zwykle mniej niż 200 MB.", "keep", [[7, "7 dni"], [30, "30 dni"], [90, "90 dni"]]),
    segments("Powiadomienia", "„Ważne” to Blue Screen, nagłe wyłączenie, błąd dysku i przegrzanie.", "alert", [["off", "Żadne"], ["serious", "Ważne"], ["all", "Wszystkie"]])];
}

function deeper() {
  const own = (name, title, note) => toggle(title, note, draft[name], change(name));
  return ["Głębszy odczyt, tylko gdy poprosisz",
    make("p", `Te źródła wymagają administratora. Włączenie ich tutaj niczego nie uruchamia: odczyt zaczyna się dopiero po kliknięciu Deep scan w Settings, a ${windows ? "Windows" : "system"} za każdym razem pyta o zgodę.`, "dim"),
    own("smart", "SMART", "Stan dysków: zużycie, temperatura, błędy. Ostrzega, zanim dysk padnie."),
    ...(windows ? [own("dumps", "Minidumpy", "Pliki po Blue Screen. Potrafią wskazać sterownik, w którym wystąpił błąd.")] : []),
    own("boot", "Boot log", "Ile trwał start systemu i co go spowolniło."),
    make("p", "Wszystko zmienisz później w Settings.")];
}

element("setup-next").addEventListener("click", () => {
  if (step === steps.length - 1) return finish(true);
  step++;
  render(1);
});
element("setup-back").addEventListener("click", () => {
  step--;
  render(-1);
});
element("setup-skip").addEventListener("click", () => finish(false));
element("setup").addEventListener("cancel", (event) => {
  event.preventDefault(); // Esc działa jak pominięcie, żeby konfigurator nie wracał przy każdym otwarciu
  finish(false);
});
