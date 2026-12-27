// Ctrl+K: jedno pole, z którego da się dojść wszędzie.

import { t } from "./language.js";
import { ask, element, make } from "./words.js";

const MOST = 9;
const PLACES = [
  ["Overview", "", "#overview"], ["Issues", "", "#issues"], ["Timeline", "", "#timeline"],
  ["Changes", "zmiany w systemie", "#system/changes"],
  ["Sensors", "czujniki temperatura napięcie wentylatory bateria", "#hardware/sensors"], ["Event Log", "dziennik zdarzeń błędy ostrzeżenia", "#system/log"],
  ["Cooling", "wentylatory pompa krzywa fancontrol obroty cicho głośno", "#hardware/cooling"],
  ["Disks", "dyski smart zdrowie zużycie ssd prędkość crystaldiskinfo", "#hardware/disks"],
  ["Network", "sieć internet lag ping router dns wifi operator połączenia", "#system/network"],
  ["Stability", "test stabilności stress test ram cpu gpu xmp blue screen", "#hardware/stability"],
  ["Check", "co poprawić przyspieszyć optymalizacja odświeżanie ram", "#optimize/check"],
  ["Slowdown", "czemu muli wolno zacina lag", "#optimize/slowdown"],
  ["Installed", "odinstaluj usuń program aplikacje", "#apps/installed"], ["Updates", "aktualizacje programów winget pacman", "#apps/updates"],
  ["Install", "zainstaluj program winget flatpak zestaw", "#apps/install"], ["Fresh install", "format profil przenieś kopia ustawień nowy komputer", "#apps/fresh"],
  ["Startup", "autostart programów", "#apps/startup"], ["Storage", "miejsce na dysku czyszczenie mapa duplikaty wiztree największe pliki", "#optimize/storage"],
  ["Tuning", "ustawienia windowsa usługi game mode plan zasilania telemetria cofnij zmiany", "#optimize/tuning"],
  ["Games", "gry fps 1% low przycięcia game boost profil efficiency mode", "#optimize/boost"], ["Processes", "menedżer zadań zamknij program obciążenie w tle cpu ram", "#apps/processes"],
  ["Maintenance", "sfc dism chkdsk trim dns naprawa windowsa", "#optimize/maintenance"],
  ["General", "ustawienia autostart animacje język powiadomienia tekst konfigurator", "#settings/general"], ["Recording", "ustawienia historia usuń dane", "#settings/recording"],
  ["Settings: Sensors", "sterownik pawnio temperatura cpu napięcia wentylatory", "#settings/sensors"],
  ["Access", "uprawnienia deep scan administrator smart minidump", "#settings/access"], ["About", "wersja licencja", "#settings/about"],
];

const recent = [];

/** Pusta wyszukiwarka zaczyna od miejsc, w których było się ostatnio. */
export function visited(hash) {
  const at = PLACES.findLast(([, , href]) => hash === href || hash.startsWith(`${href}/`));
  if (!at) return;
  if (recent.includes(at)) recent.splice(recent.indexOf(at), 1);
  recent.unshift(at);
}

let entries = [];
let found = [];
let chosen = 0;

export async function openPalette() {
  const dialog = element("palette");
  if (dialog.open) return;
  const others = recent.slice(1); // pierwsze to miejsce, w którym się właśnie jest
  entries = [...others, ...PLACES.filter((one) => !others.includes(one))].map(([title, words, href]) => ({ title, words, href, kind: href.startsWith("#settings") ? "Settings" : "Widok" }));
  element("query").value = "";
  dialog.showModal();
  render();
  const to = Date.now();
  const [{ diagnosis }, { categories, snapshot }] = await Promise.all([ask("issues", { from: to - 30 * 86_400_000, to }), ask("state")]);
  const titles = Object.fromEntries(categories.map(({ id, title }) => [id, title]));
  entries.push(
    ...diagnosis.issues.map(({ id, title }) => ({ title, words: "", href: `#issues/${encodeURIComponent(id)}`, kind: "Issue" })),
    ...(snapshot.items ?? []).map(({ name, value, category }) => ({
      title: name, words: value, href: `#system/${category}/${encodeURIComponent(name)}`, kind: titles[category],
    })),
  );
  render();
}

function render() {
  const words = element("query").value.toLowerCase().split(/\s+/).filter(Boolean);
  const rank = ({ title, words: extra }) => {
    const [name, all] = [t(title).toLowerCase(), `${t(title)} ${t(extra)}`.toLowerCase()];
    if (!words.every((word) => all.includes(word))) return 0;
    return name.startsWith(words[0]) ? 3 : name.includes(words[0]) ? 2 : 1;
  };
  found = words.length
    ? entries.map((entry) => [rank(entry), entry]).filter(([score]) => score).sort((a, b) => b[0] - a[0]).slice(0, MOST).map(([, entry]) => entry)
    : entries.slice(0, MOST);
  chosen = Math.min(chosen, Math.max(0, found.length - 1));
  element("hits").replaceChildren(...found.map(({ title, kind, href }, i) => {
    const row = make("a", "", "hit");
    row.href = href;
    row.role = "option";
    row.ariaSelected = String(i === chosen);
    row.append(make("b", title), make("span", kind));
    row.addEventListener("click", () => element("palette").close());
    return row;
  }));
  if (!found.length) element("hits").replaceChildren(make("p", "Nic takiego tu nie ma.", "dim"));
}

element("query").addEventListener("input", () => {
  chosen = 0;
  render();
});
element("query").addEventListener("keydown", (event) => {
  const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
  if (step) {
    event.preventDefault();
    chosen = (chosen + step + found.length) % Math.max(1, found.length);
    render();
  } else if (event.key === "Enter" && found[chosen]) {
    event.preventDefault();
    location.hash = found[chosen].href;
    element("palette").close();
  }
});
element("palette").addEventListener("click", ({ target }) => {
  if (target === element("palette")) target.close(); // kliknięcie obok
});
