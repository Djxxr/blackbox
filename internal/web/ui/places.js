// A map of the window: what is in which tab. The address is #tab/place.

import { asIs, icon, make, send } from "./words.js";

/** The second element is the view that draws the place: `system` has a filter and tools, `optimize` is an ordinary column. */
// The fifth element: a place for those who want more. In simple mode it isn't in the menu, but the address and search still lead to it.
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
      ["phone", "optimize", asIs("Phone"), "Android over a cable", DEEP],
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

// Addresses from before the move. They may sit in a notification, in settings or in the history of the window.
const MOVED = {
  "system/sensors": "hardware/sensors", "system/stability": "hardware/stability",
  "optimize/startup": "apps/startup", "optimize/processes": "apps/processes",
};
const PLAIN = ["overview", "issues", "timeline", "system", "settings"];

const inside = (tab, page) => TABS[tab].pages.find(([id]) => id === page);

/** Turns an address into a tab in the header, the view that draws it and a place in that view. */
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

/** Which tab a place belongs to. */
export const tabOf = (page) => Object.keys(TABS).find((tab) => inside(tab, page));

/** The menu on the left. */
export function sideMenu(node, tab, chosen) {
  node.ariaLabel = TABS[tab].title;
  const entries = TABS[tab].pages.filter((entry) => !simple || !Array.isArray(entry) || !entry[4] || entry[0] === chosen)
    .filter((entry, i, all) => Array.isArray(entry) || Array.isArray(all[i + 1])); // a heading with nothing under it disappears
  node.replaceChildren(...entries.map((entry) => {
    if (!Array.isArray(entry)) return make("p", entry);
    const [id, , title, note] = entry;
    const link = make("a");
    link.href = `#${tab}/${id}`;
    link.append(icon(id), make("span", title), make("small", note));
    link.toggleAttribute("aria-current", id === chosen);
    return link;
  }), ...(simple && TABS[tab].pages.some((entry) => Array.isArray(entry) && entry[4]) ? [allPlaces()] : []));
}

/** Leaving simple mode with one click. */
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
