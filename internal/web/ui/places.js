// Mapa okna: co jest w której zakładce. Adres to #zakładka/miejsce.

import { asIs, make, send } from "./words.js";

/** Drugi element to widok, który rysuje miejsce: `system` ma filtr i narzędzia, `optimize` to zwykła kolumna. */
// Piąty element: miejsce dla tych, którzy chcą więcej. W trybie prostym nie ma go w menu, ale adres i wyszukiwarka dalej do niego prowadzą.
const DEEP = true;
let simple = false;
export const setSimple = (on) => (simple = on);
export const isSimple = () => simple;

export const TABS = {
  hardware: {
    title: asIs("Hardware"),
    pages: [
      ["sensors", "system", asIs("Sensors"), "Temperatures and voltages"],
      ["cooling", "optimize", "Cooling", "Fans and pump"],
      ["disks", "optimize", asIs("Disks"), "Health and speed"],
      ["stability", "system", asIs("Stability"), "CPU, RAM and GPU test", DEEP],
    ],
  },
  apps: {
    title: "Apps",
    pages: [
      ["installed", "optimize", asIs("Installed"), "What you have, what to remove"],
      ["updates", "optimize", asIs("Updates"), "Newer versions"],
      ["install", "optimize", asIs("Install"), "New programs"],
      ["fresh", "optimize", "Fresh install", "Before and after a format"],
      "At work",
      ["startup", "optimize", "Startup", "What starts with the system"],
      ["processes", "optimize", asIs("Processes"), "What is running now", DEEP],
    ],
  },
  optimize: {
    title: "Optimize",
    pages: [
      "Diagnosis",
      ["check", "optimize", asIs("Check"), "What to improve"],
      ["slowdown", "optimize", "Slowdown", "Why it's slow right now"],
      "Changes",
      ["tuning", "optimize", "Tuning", "Settings and services", DEEP],
      ["boost", "optimize", asIs("Games"), "FPS and game profiles"],
      "Tidy up",
      ["storage", "optimize", "Storage", "Free space and duplicates"],
      ["maintenance", "optimize", "Maintenance", "Check and repair", DEEP],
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
  const more = make("button", "Show everything", "all-places");
  more.type = "button";
  more.title = "Turns on full mode. You can go back to simple in Settings.";
  more.addEventListener("click", async () => {
    await send("settings", { mode: "full" });
    simple = false;
    dispatchEvent(new Event("hashchange"));
  });
  return more;
}
