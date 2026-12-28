import { asIs, icon, make, send } from "./words.js";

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

const MOVED = {
  "system/sensors": "hardware/sensors", "system/stability": "hardware/stability",
  "optimize/startup": "apps/startup", "optimize/processes": "apps/processes",
};
const PLAIN = ["overview", "issues", "timeline", "system", "settings"];

const inside = (tab, page) => TABS[tab].pages.find(([id]) => id === page);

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

export const tabOf = (page) => Object.keys(TABS).find((tab) => inside(tab, page));

export function sideMenu(node, tab, chosen) {
  node.ariaLabel = TABS[tab].title;
  const entries = TABS[tab].pages.filter((entry) => !simple || !Array.isArray(entry) || !entry[4] || entry[0] === chosen)
    .filter((entry, i, all) => Array.isArray(entry) || Array.isArray(all[i + 1]));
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
