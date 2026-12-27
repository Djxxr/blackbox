// Sterownik czujników: jedna karta z jednym przyciskiem, ta sama w konfiguratorze, Settings i Sensors.

import { enter } from "./motion.js";
import { ask, confirm, make, plural, send } from "./words.js";

const POLL_MS = 600;
const CALM_MS = 5000;

/** Rysuje kartę i odświeża ją, dopóki jest w oknie. `changed` woła się, gdy zmieni się to, co działa. */
export function driverCard(changed = () => {}) {
  const box = make("div", "", "driver");
  let polling = 0;
  let last = "";
  let kind = "";

  const act = (label, action, look = "", before = async () => true) => {
    const button = make("button", label, look);
    button.type = "button";
    button.addEventListener("click", async () => {
      if (!await before()) return;
      button.disabled = true;
      try {
        paint(await send("driver", action));
      } catch (error) {
        button.disabled = false;
        button.after(make("small", error.message, "alarm"));
      }
    });
    return button;
  };
  const install = (label) => act(label, "install", "main");
  const remove = () => act("Usuń", "remove", "", () => confirm("Usunąć odczyt temperatury CPU i napięć?",
    "Zniknie usługa Blackbox Sensors. Nagrane czujniki zostaną. Sterownik PawnIO zostanie w Windowsie, bo mogą go używać inne programy.", "Usuń usługę"));

  function content(state) {
    const { driver, service, outdated, chip, readings, problem, step, failure } = state;
    if (step) {
      const line = make("p", step, "working");
      line.setAttribute("role", "status");
      return ["step", [line]];
    }
    const buttons = make("p", "", "actions");
    const parts = [];
    const say = (title, text) => parts.push(make("h3", title), make("p", text, "dim"));
    let name = "missing";
    if (service === "running" && outdated) {
      name = "old";
      say("Usługa jest z innej wersji Blackboxa", "Działa, ale warto ją podmienić, żeby pasowała do reszty programu.");
      buttons.append(install("Zaktualizuj"), remove());
    } else if (service === "running" && readings) {
      name = "works";
      say(`Działa: ${plural(readings, "czujnik", "czujniki", "czujników")}`, [chip && `Układ na płycie: ${chip}.`, driver && `Sterownik PawnIO ${driver}.`].filter(Boolean).join(" "));
      buttons.append(remove());
    } else if (service !== "missing") {
      name = "stuck";
      say("Zainstalowane, ale nie czyta", problem ? `${problem[0].toUpperCase()}${problem.slice(1)}.` : "Usługa Blackbox Sensors jest zatrzymana.");
      buttons.append(driver ? act("Spróbuj ponownie", "retry", "main") : install("Zainstaluj sterownik"), remove());
    } else {
      parts.push(make("p", "Windows nie pokazuje tych liczb zwykłym programom. Potrzebny jest darmowy, podpisany sterownik PawnIO z otwartym kodem i mała usługa, która tylko czyta."));
      const facts = make("ul", "", "promise");
      facts.append(
        make("li", driver ? `PawnIO ${driver} już tu jest. Dojdzie tylko usługa, a Windows zapyta o zgodę.` : "Winget, instalator Windowsa, pobierze PawnIO z oficjalnego źródła. Klikając, zgadzasz się na jego licencję. Windows zapyta o zgodę dwa razy."),
        make("li", "Usługa działa jako administrator, ale nie przyjmuje poleceń i nie zmienia ustawień wentylatorów ani napięć."),
        make("li", "Niektóre anti-cheaty, np. FACEIT, potrafią blokować ten sterownik. Usługę usuniesz stąd jednym kliknięciem."));
      parts.push(facts);
      buttons.append(install(driver ? "Dodaj odczyt" : "Zainstaluj sterownik"));
    }
    if (failure) {
      parts.push(make("p", `Nie wyszło: ${failure}.`.replace(/\.\.$/, "."), "alarm"));
      if (!driver) buttons.append(act("Otwórz pawnio.eu", "site"));
    }
    parts.push(buttons);
    if (service === "missing" && driver) {
      const apps = act("Odinstaluj PawnIO w Ustawieniach Windowsa", "apps", "quiet");
      buttons.append(apps);
    }
    return [name, parts];
  }

  function paint(state) {
    clearTimeout(polling);
    const key = JSON.stringify({ ...state, readings: Boolean(state.readings), step: state.step });
    if (key !== last) {
      const [next, parts] = content(state);
      box.replaceChildren(...parts);
      if (last && next !== kind) {
        enter(box, { y: 8 });
        changed(state);
      }
      [last, kind] = [key, next];
    }
    box.hidden = !state.supported;
    if (state.supported) polling = setTimeout(refresh, state.step ? POLL_MS : CALM_MS);
  }

  async function refresh() {
    if (last && !box.isConnected) return;
    try {
      paint(await ask("driver"));
    } catch { /* o zamkniętym Blackboxie mówi już nagłówek */ }
  }
  refresh();
  return box;
}
