// Mapa okna: co jest w której zakładce. Adres to #zakładka/miejsce.

import { make, send } from "./words.js";

/** Drugi element to widok, który rysuje miejsce: `system` ma filtr i narzędzia, `optimize` to zwykła kolumna. */
// Piąty element: miejsce dla tych, którzy chcą więcej. W trybie prostym nie ma go w menu, ale adres i wyszukiwarka dalej do niego prowadzą.
const DEEP = true;
let simple = false;
export const setSimple = (on) => (simple = on);
export const isSimple = () => simple;

export const TABS = {
  hardware: {
    title: "Hardware",
    pages: [
      ["sensors", "system", "Sensors", "Temperatury i napięcia"],
      ["cooling", "optimize", "Cooling", "Wentylatory i pompa"],
      ["disks", "optimize", "Disks", "Stan i prędkość"],
      ["stability", "system", "Stability", "Test CPU, RAM i GPU", DEEP],
    ],
  },
  apps: {
    title: "Apps",
    pages: [
      ["installed", "optimize", "Installed", "Co jest i co usunąć"],
      ["updates", "optimize", "Updates", "Nowsze wersje"],
      ["install", "optimize", "Install", "Nowe programy"],
      ["fresh", "optimize", "Fresh install", "Przed i po formacie"],
      "Działanie",
      ["startup", "optimize", "Startup", "Co startuje z systemem"],
      ["processes", "optimize", "Processes", "Co teraz działa", DEEP],
    ],
  },
  optimize: {
    title: "Optimize",
    pages: [
      "Diagnoza",
      ["check", "optimize", "Check", "Co warto poprawić"],
      ["slowdown", "optimize", "Slowdown", "Czemu teraz muli"],
      "Zmiany",
      ["tuning", "optimize", "Tuning", "Ustawienia i usługi", DEEP],
      ["boost", "optimize", "Games", "FPS i profile gier"],
      "Porządek",
      ["storage", "optimize", "Storage", "Zwolnij miejsce i duplikaty"],
      ["maintenance", "optimize", "Maintenance", "Sprawdzanie i naprawa", DEEP],
    ],
  },
};

// Adresy sprzed przeprowadzki. Mogą siedzieć w powiadomieniu, w ustawieniach albo w historii okna.
const MOVED = {
  "system/sensors": "hardware/sensors", "system/stability": "hardware/stability",
  "optimize/startup": "apps/startup", "optimize/processes": "apps/processes",
};
const PLAIN = ["overview", "issues", "timeline", "system", "settings"];

const inside = (tab, page) => TABS[tab].pages.find(([id]) => id === page);

/** Zamienia adres na zakładkę w nagłówku, widok, który go rysuje, i miejsce w tym widoku. */
export function resolve(hash) {
  let [tab, ...rest] = hash.replace(/^#/, "").split("/");
  const moved = MOVED[`${tab}/${rest[0]}`];
  if (moved) [tab, rest[0]] = moved.split("/");
  const target = decodeURIComponent(rest.join("/"));
  if (tab in TABS) {
    const page = inside(tab, rest[0]) ?? TABS[tab].pages.find(Array.isArray);
    return { tab, view: page[1], target: [page[0], ...rest.slice(1).map(decodeURIComponent)].join("/") };
  }
  if (!PLAIN.includes(tab)) return { tab: "overview", view: "overview", target: "" };
  return { tab: tab === "timeline" ? "issues" : tab, view: tab, target };
}

/** Do której zakładki należy miejsce. */
export const tabOf = (page) => Object.keys(TABS).find((tab) => inside(tab, page));

/** Menu po lewej. */
export function sideMenu(node, tab, chosen) {
  node.ariaLabel = TABS[tab].title;
  const entries = TABS[tab].pages.filter((entry) => !simple || !Array.isArray(entry) || !entry[4] || entry[0] === chosen)
    .filter((entry, i, all) => Array.isArray(entry) || Array.isArray(all[i + 1])); // nagłówek bez niczego pod spodem znika
  node.replaceChildren(...entries.map((entry) => {
    if (!Array.isArray(entry)) return make("p", entry);
    const [id, , title, note] = entry;
    const link = make("a", title);
    link.href = `#${tab}/${id}`;
    link.append(make("small", note));
    link.toggleAttribute("aria-current", id === chosen);
    return link;
  }), ...(simple && TABS[tab].pages.some((entry) => Array.isArray(entry) && entry[4]) ? [allPlaces()] : []));
}

/** Wyjście z trybu prostego jednym kliknięciem. */
export function allPlaces() {
  const more = make("button", "Pokaż wszystko", "all-places");
  more.type = "button";
  more.title = "Włącza tryb pełny. Wrócisz do prostego w Settings.";
  more.addEventListener("click", async () => {
    await send("settings", { mode: "full" });
    simple = false;
    dispatchEvent(new Event("hashchange"));
  });
  return more;
}
