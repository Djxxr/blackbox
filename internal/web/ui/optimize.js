// Zwykła kolumna z menu po lewej: cały Optimize, Apps i część Hardware.
// Nic nie dzieje się samo: ustawienia da się cofnąć, a usuwanie zawsze pyta.

import { hideApps, install, installed, updates } from "./apps.js";
import { boost, hideBoost } from "./boost.js";
import { check } from "./check.js";
import { cooling, hideCooling } from "./cooling.js";
import { disks, hideDisks } from "./disks.js";
import { fresh, hideFresh } from "./fresh.js";
import { hideMaintenance, maintenance } from "./maintenance.js";
import { enter } from "./motion.js";
import { sideMenu, tabOf } from "./places.js";
import { hidePrograms, programs } from "./programs.js";
import { hideSlowdown, showSlowdown } from "./slowdown.js";
import { hideStorage, storage } from "./storage.js";
import { tuning } from "./tuning.js";
import { ask, duration, element, group, make, memory, plural, send, share, toggle } from "./words.js";

const PAGES = {
  installed: () => installed(show, alive("installed")), updates: () => updates(show, alive("updates")), install: () => install(show, alive("install")),
  cooling: () => cooling(show, alive("cooling")),
  fresh: () => fresh(show, alive("fresh")),
  check: () => check(show, alive("check")), slowdown: () => showSlowdown(show, alive("slowdown")),
  tuning: () => tuning(show, alive("tuning")), boost: () => boost(show, alive("boost")), startup,
  processes: () => programs(show, alive("processes")), storage: (rest, moved) => storage(show, alive("storage"), rest, moved), disks: () => disks(show, alive("disks")), maintenance: () => maintenance(show, alive("maintenance")),
};
const ENOUGH = 20; // procent pomiarów, od których program naprawdę działa w tle, a nie mignął

let tab = "";
let open = false;

export function hideOptimize() {
  open = false;
  hideStorage();
  hideBoost();
  hideDisks();
  hideSlowdown();
  hidePrograms();
  hideMaintenance();
  hideApps();
  hideFresh();
  hideCooling();
}

/** Zakładka mogła się zmienić, zanim przyszła odpowiedź. */
const alive = (name) => () => open && tab === name;

export async function showOptimize(target) {
  const [name, ...rest] = target.split("/"); // za nazwą strony może stać miejsce w jej środku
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
    const cost = `W tym tygodniu średnio ${memory(row.mem)} RAM-u i ${share(row.cpu)} CPU.`;
    return row.used ? cost : `${cost} Ani razu nie był na pierwszym planie.`;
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
    parts.push(group(`Ostatni start trwał ${duration(boot.total)}`, boot.slow.length ? "Najwięcej czasu zabrały:" : "System nie wskazał niczego, co by go spowalniało.", list));
  }
  parts.push(group("Twoje konto", "Wyłączenie niczego nie odinstalowuje i w każdej chwili można je cofnąć. Zadziała od następnego startu.",
    ...(own.length ? own.map((item) => toggle(item.name, describe(item), item.enabled, (enabled) => send("startup", { id: item.id, on: enabled }))) : [make("p", "Nic tu nie startuje samo.")])));
  if (shared.length) {
    const open = make("button", "Otwórz ustawienia Windowsa");
    open.type = "button";
    open.addEventListener("click", () => send("startup/settings", true).catch((error) => (open.textContent = error.message)));
    parts.push(group("Wszystkie konta", "Te wpisy może zmienić tylko administrator, więc Blackbox ich nie rusza.",
      ...shared.map((item) => {
        const row = make("div", "", "toggle");
        const text = make("span");
        text.append(make("b", item.name), make("small", describe(item)));
        row.append(text, make("span", item.enabled ? "włączony" : "wyłączony", "dim"));
        return row;
      }), open));
  }
  show(on ? `${plural(on, "program startuje", "programy startują", "programów startuje")} razem z systemem` : "Z systemem nic nie startuje", ...parts);
}
