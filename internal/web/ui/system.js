// System: what changed between two days and what is in the system now.

import { t } from "./language.js";
import { hideLog, renderLog, showLog } from "./eventlog.js";
import { gather, logEntry } from "./marks.js";
import { enter } from "./motion.js";
import { hideNetwork, showNetwork } from "./network.js";
import { allPlaces, isSimple, sideMenu, tabOf } from "./places.js";
import { hideSensors, showSensors } from "./sensors.js";
import { hideStability, showStability } from "./stability.js";
import { LOCALE, asIs, ask, count, day, element, icon, make, plural } from "./words.js";

const DAY = 86_400_000;
const MOST = 400; // nobody would scroll through a longer list anyway, that is what the filter is for
const CHANGES = "changes";
const SENSORS = "sensors";
const LOG = "log";
const NETWORK = "network";
const STABILITY = "stability";
const VIEWS = [CHANGES, SENSORS, NETWORK, STABILITY, LOG];
const PAGES = [SENSORS, NETWORK, STABILITY]; // these have their own layout, without a filter
const OURS = ["system", "hardware", "settings"]; // here Blackbox gives the names, elsewhere they come from the system
const named = (category, name) => (OURS.includes(category) ? name : asIs(name));
const SIGN = { added: "+", removed: "−", changed: "~" };
const SPOKEN = { added: "new", removed: "deleted", changed: "changed" };
const PERIODS = { 1: "Since yesterday", 7: "Since last week", 30: "Since last month" };

let categories = [];
let items = [];
let failed = [];
let comparison = null;
let chosen = "";
let period = 1;

const say = (text) => (element("difference").textContent = text);

export function hideSystem() {
  hideSensors();
  hideNetwork();
  hideStability();
  hideLog();
}

export async function showSystem(target) {
  hideSystem();
  const [place, name] = (target || CHANGES).split("/");
  const state = await ask("state");
  categories = state.categories;
  items = state.snapshot.items ?? [];
  failed = state.snapshot.failed ?? [];
  const next = VIEWS.includes(place) || categories.some(({ id }) => id === place) ? place : CHANGES;
  const moved = next !== chosen;
  chosen = next;
  if (moved || name) element("filter").value = name ?? "";
  element("when").hidden = chosen !== CHANGES;
  element("tools").replaceChildren();
  element("filter").hidden = PAGES.includes(chosen);
  renderCategories();
  if (moved) element("rows").replaceChildren();
  if (chosen === CHANGES) await compare();
  else if (chosen === SENSORS) await showSensors(say, element("rows"), element("tools"), (target ?? "").split("/").slice(1).join("/"));
  else if (chosen === NETWORK) await showNetwork(say, element("rows"), element("tools"));
  else if (chosen === STABILITY) await showStability(say, element("rows"));
  else if (chosen === LOG) await showLog(say, element("rows"), element("tools"));
  else renderItems();
  if (moved) {
    element("rows").scrollTop = 0;
    enter(element("rows"), { y: 10 });
  }
}

function renderCategories() {
  const tab = tabOf(chosen);
  if (tab) return sideMenu(element("categories"), tab, chosen);
  element("categories").ariaLabel = "System";
  const link = (id, title, size) => {
    const node = make("a");
    if (size === undefined) node.append(icon(id)); // only the places of Blackbox, not the lists of the system below them
    node.append(make("span", title));
    node.href = `#system/${id}`;
    node.toggleAttribute("aria-current", id === chosen);
    if (size !== undefined) node.append(make("i", size));
    return node;
  };
  // Simple mode keeps what answers questions. Lists of the whole system are for the curious.
  const list = isSimple() ? [] : [make("p", "In the system now", "dim"), ...categories.map(({ id, title }) => link(id, title, failed.includes(id) ? "?" : count(items.filter(({ category }) => category === id).length)))];
  element("categories").replaceChildren(
    link(CHANGES, asIs("Changes")),
    link(NETWORK, asIs("Network")),
    ...(isSimple() && chosen !== LOG ? [] : [link(LOG, "Event Log")]), ...list, ...(isSimple() ? [allPlaces()] : []),
  );
}

async function compare() {
  const to = period ? Date.now() : new Date(`${element("to").value}T23:59:59`).getTime();
  const from = period ? Date.now() - period * DAY : new Date(`${element("from").value}T00:00:00`).getTime();
  if (!(from < to)) {
    element("difference").textContent = "The start date must be earlier than the end date.";
    element("rows").replaceChildren();
    return;
  }
  comparison = { ...(await ask("changes", { from, to })), from };
  renderChanges();
}

const matches = (words, ...texts) => words.every((word) => texts.map(t).join(" ").toLowerCase().includes(word));
const typed = () => element("filter").value.toLowerCase().split(/\s+/).filter(Boolean);

function renderChanges() {
  const { changes, marks, first, from } = comparison;
  const words = typed();
  const start = PERIODS[period] ?? `Since ${day(from)}`;
  element("difference").textContent = changes.length
    ? `${start}, ${plural(changes.length, "thing", "things")} changed`
    : marks.length ? `${start}, no files or settings changed, but the Event Log has entries` : `${start}, nothing changed`;
  const parts = [];
  const beginning = Date.parse(first);
  if (beginning > from) parts.push(make("p", `The first system snapshot is from ${day(beginning)}. Earlier changes come only from the Event Log.`, "dim"));
  const groups = Object.groupBy(changes.filter((change) => matches(words, change.name, change.before, change.after)), ({ category }) => category);
  for (const { id, title } of categories) if (groups[id]) parts.push(article(title, groups[id].map(changeRow)));
  const events = gather(marks.filter((mark) => matches(words, mark.title, mark.detail)));
  if (events.length) {
    const list = make("ol", "", "log");
    list.append(...events.reverse().map((mark) => logEntry(mark, true)));
    parts.push(article("Event Log", [list], events.length));
  }
  if (!parts.length && words.length) parts.push(make("p", "Nothing like that here.", "dim"));
  element("rows").replaceChildren(...parts);
}

function article(title, rows, size = rows.length) {
  const result = make("article");
  const heading = make("h2", title);
  heading.append(make("i", String(size)));
  result.append(heading, ...rows);
  return result;
}

function changeRow({ category, kind, name, before, after, note }) {
  const row = make("div", "", `entry ${kind}`);
  const sign = make("span", SIGN[kind], "sign");
  sign.title = SPOKEN[kind];
  const title = make("div");
  title.append(make("b", named(category, name)));
  if (note) title.append(make("small", note));
  const value = make("p");
  if (kind === "changed") value.append(make("s", before || "empty"), " → ", after || "empty");
  else value.textContent = after || before || "";
  row.append(sign, title, value);
  return row;
}

function renderItems() {
  const { title } = categories.find(({ id }) => id === chosen);
  const words = typed();
  const inside = items.filter(({ category }) => category === chosen);
  const found = inside.filter((item) => matches(words, item.name, item.value, item.note)).sort((a, b) => a.name.localeCompare(b.name, LOCALE));
  element("difference").textContent = `${title}: ${count(inside.length)}`;
  const rows = found.slice(0, MOST).map(({ name, value, note }) => {
    const row = make("div", "", "entry");
    const heading = make("div");
    heading.append(make("b", named(chosen, name)));
    if (note) heading.append(make("small", note));
    row.append(heading, make("p", value));
    return row;
  });
  if (!found.length) rows.push(make("p", words.length ? "Nothing like that here." : failed.includes(chosen) ? "The system didn't allow this to be read." : items.length ? "Empty." : "The first snapshot is being made.", "dim"));
  if (found.length > MOST) rows.push(make("p", `And ${count(found.length - MOST)} more. Narrow it down with the filter.`, "dim"));
  element("rows").replaceChildren(...rows);
}

element("filter").addEventListener("input", () => {
  if (chosen === CHANGES) return comparison && renderChanges();
  if (chosen === LOG) return renderLog(say, element("rows"));
  renderItems();
});
element("period").addEventListener("change", async ({ target }) => {
  period = Number(target.value);
  await compare();
  enter(element("rows"), { y: 10 });
});
for (const id of ["from", "to"]) {
  const input = element(id);
  const today = new Date();
  today.setMinutes(today.getMinutes() - today.getTimezoneOffset());
  input.max = today.toISOString().slice(0, 10);
  input.addEventListener("change", () => {
    if (!element("from").value) return;
    element("to").value ||= input.max;
    period = 0;
    for (const radio of document.querySelectorAll("#period input")) radio.checked = false;
    compare();
  });
}
