// An ordinary column with a menu on the left: all of Optimize, Apps and part of Hardware.
// Nothing happens by itself: settings can be undone, and deleting always asks.

import { hideApps, install, installed, updates } from "./apps.js";
import { boost, hideBoost } from "./boost.js";
import { check } from "./check.js";
import { cooling, hideCooling } from "./cooling.js";
import { disks, hideDisks } from "./disks.js";
import { fresh, hideFresh } from "./fresh.js";
import { hideMaintenance, maintenance } from "./maintenance.js";
import { enter } from "./motion.js";
import { sideMenu, tabOf } from "./places.js";
import { hidePhone, phone } from "./phone.js";
import { hidePrograms, programs } from "./programs.js";
import { hideSlowdown, showSlowdown } from "./slowdown.js";
import { hideStorage, storage } from "./storage.js";
import { tuning } from "./tuning.js";
import { asIs, ask, duration, element, group, make, memory, plural, send, share, toggle } from "./words.js";

const PAGES = {
  installed: () => installed(show, alive("installed")), updates: () => updates(show, alive("updates")), install: () => install(show, alive("install")),
  cooling: () => cooling(show, alive("cooling")),
  fresh: () => fresh(show, alive("fresh")),
  check: () => check(show, alive("check")), slowdown: () => showSlowdown(show, alive("slowdown")),
  tuning: () => tuning(show, alive("tuning")), boost: () => boost(show, alive("boost")), startup,
  processes: () => programs(show, alive("processes")), storage: (rest, moved) => storage(show, alive("storage"), rest, moved), disks: () => disks(show, alive("disks")), phone: () => phone(show, alive("phone")), maintenance: () => maintenance(show, alive("maintenance")),
};
const ENOUGH = 20; // percent of samples from which a program really works in the background instead of just flashing by

let tab = "";
let open = false;

export function hideOptimize() {
  open = false;
  hideStorage();
  hideBoost();
  hideDisks();
  hidePhone();
  hideSlowdown();
  hidePrograms();
  hideMaintenance();
  hideApps();
  hideFresh();
  hideCooling();
}

/** The tab may have changed before the answer came. */
const alive = (name) => () => open && tab === name;

export async function showOptimize(target) {
  const [name, ...rest] = target.split("/"); // the name of a page may be followed by a place inside it
  const next = name in PAGES ? name : "check";
  const moved = next !== tab;
  tab = next;
  sideMenu(element("places"), tabOf(tab), tab);
  hideOptimize();
  open = true;
  if (moved) element("bench").replaceChildren();
  await PAGES[tab](rest.join("/"), moved);
  if (moved) enter(element("bench"), { y: 10 });
}

function show(advice, ...parts) {
  element("advice").textContent = advice;
  element("bench").replaceChildren(...parts);
}

/* Startup */

async function startup() {
  const [{ items, usage }, { report }] = await Promise.all([ask("startup"), ask("deep")]);
  if (tab !== "startup") return;
  const used = Object.fromEntries(usage.map((row) => [row.name.toLowerCase(), row]));
  const own = items.filter(({ locked }) => !locked);
  const shared = items.filter(({ locked }) => locked);
  const on = items.filter(({ enabled }) => enabled).length;

  const describe = ({ program: file, command }) => {
    const row = used[file.toLowerCase()];
    if (!row || row.time < ENOUGH) return command;
    const cost = `This week ${memory(row.mem)} of RAM and ${share(row.cpu)} CPU on average.`;
    return row.used ? cost : `${cost} Never in the foreground.`;
  };
  const parts = [];
  const boot = report?.boots?.[0];
  if (boot) {
    const list = make("ul", "", "facts");
    list.append(...boot.slow.slice(0, 5).map(({ kind, name, took }) => {
      const row = make("li");
      row.append(make("span", `${name}, ${kind}`), make("b", duration(took)));
      return row;
    }));
    parts.push(group(`The last boot took ${duration(boot.total)}`, boot.slow.length ? "What took the most time:" : "The system didn't name anything that slowed it down.", list));
  }
  parts.push(group("Your account", "Turning an item off uninstalls nothing and can be undone at any time. It takes effect at the next start.",
    ...(own.length ? own.map((item) => toggle(item.name, describe(item), item.enabled, (enabled) => send("startup", { id: item.id, on: enabled }))) : [make("p", "Nothing starts by itself here.")])));
  if (shared.length) {
    const open = make("button", "Open Windows Settings");
    open.type = "button";
    open.addEventListener("click", () => send("startup/settings", true).catch((error) => (open.textContent = error.message)));
    parts.push(group("All accounts", "Only an administrator can change these entries, so Blackbox leaves them alone.",
      ...shared.map((item) => {
        const row = make("div", "", "toggle");
        const text = make("span");
        text.append(make("b", asIs(item.name)), make("small", describe(item)));
        row.append(text, make("span", item.enabled ? "on" : "off", "dim"));
        return row;
      }), open));
  }
  show(on ? `${plural(on, "program starts", "programs start")} with the system` : "Nothing starts with the system", ...parts);
}
