// Storage: what can be freed, what takes up the disk, and duplicates. What disappears from here goes to the bin, and the system and installed programs can't be touched.
//
// Every place has an address, folders too, so "Back" returns exactly where one came from. A click goes deeper, and ⋯ and the right button
// show what can be done with something.

import { bar, pickRow } from "./apps.js";
import { enter } from "./motion.js";
import { asIs, ask, button, bytes, confirm, count, day, duration, make, plural, segments, send } from "./words.js";

const DAY = 86_400_000;
const POLL_MS = 400;
const TIGHT = 0.1;
const GAP = 3;
const NEST = 74; // a smaller field has no room for its content
const FEW = 40;
const PARTS = [["free", "Free up space"], ["disk", "What takes up the disk"], ["twins", "Duplicates"]];

let polling = 0;
let twinPolling = 0;
let volume = "";
let page = null; // stays in memory, so that walking through folders waits for nothing

export function hideStorage() {
  clearTimeout(polling);
  clearTimeout(twinPolling);
}

const address = (part, where = "") => `#optimize/storage/${part}${where ? `/${encodeURIComponent(where)}` : ""}`;

export async function storage(show, alive, place = "", moved = true) {
  const [part, ...rest] = place.split("/");
  const next = { part: PARTS.some(([id]) => id === part) ? part : "free", where: rest.join("/") };
  if (!moved && page?.box.isConnected) {
    const before = page.where;
    Object.assign(page, next, { open: "", from: before, alive });
    draw();
    page.box.closest(".scroll").scrollTop = 0; // on "Back" app.js restores the former place
    enter(page.box.lastElementChild, before && page.where.length < before.length ? { x: -14, duration: 160 } : { x: 14, duration: 160 });
    return;
  }
  const to = Date.now();
  const [{ volumes }, cleanups, state, twins] = await Promise.all([ask("issues", { from: to - DAY, to }), ask("cleanup"), ask("storage"), ask("twins")]);
  if (!alive()) return;
  volume ||= state.scan.volume || state.volumes[0];
  page = { ...next, alive, volumes, cleanups, state, twins, open: "", from: "", box: make("article", "", "storage") };
  const [{ free, total } = { free: 0, total: 0 }] = volumes;
  show(!total ? "Storage" : free < total * TIGHT ? `${bytes(free)} of ${bytes(total)} free, which is low` : `${bytes(free)} of ${bytes(total)} free`, page.box);
  draw();
}

function draw() {
  if (!page.alive()) return;
  hideStorage();
  const { scan } = page.state;
  const content = make("div", "", page.part === "free" ? "freeing" : page.part === "twins" ? "doubles" : "scanner");
  page.box.replaceChildren(heading(), content);
  if (page.part === "twins") return drawTwins(content, page.twins, page.alive);
  if (scan.running) {
    progress(content);
    return;
  }
  if (page.part === "free") drawFreeing(content); else drawDisk(content);
}

/** The three parts of Storage and the scan, always in the same place. */
function heading() {
  const { scan, volumes } = page.state;
  const row = make("div", "", "row parts");
  const parts = make("nav", "", "twins");
  parts.ariaLabel = "Storage";
  parts.append(...PARTS.map(([id, title]) => {
    const link = make("a", title);
    link.href = address(id);
    link.toggleAttribute("aria-current", id === page.part);
    return link;
  }));
  row.append(parts);
  if (page.part === "twins") return row;
  const side = make("div", "", "buttons");
  if (volumes.length > 1 && !scan.running) side.append(segments("volume", volumes.map((one) => [one, one.replace(/\\$/, "")]), volume, (value) => { volume = value; scanNow(true); }));
  side.append(button(scan.running ? "Stop" : scan.root ? "Scan again" : "Scan", () => scanNow(!scan.running), scan.running || scan.root ? "" : "main"));
  row.append(side);
  return row;
}

async function scanNow(start) {
  outcome = "";
  page.state = await send("storage", { start, volume });
  page.open = page.from = "";
  if (page.where) { // the old folder may have been on another disk
    page.where = "";
    history.replaceState(history.state, "", address(page.part));
  }
  draw();
}

function progress(content) {
  const line = make("p", "", "progress");
  const where = make("p", "", "dim path");
  const say = ({ files, size, current }) => {
    line.textContent = files ? `${plural(files, "file", "files")}, ${bytes(size)}` : "Starting the scan";
    where.textContent = current;
  };
  say(page.state.scan);
  content.append(line, where);
  polling = setTimeout(async function next() {
    const state = await ask("storage");
    if (!page.alive()) return;
    page.state = state;
    if (!state.scan.running) return draw();
    say(state.scan);
    polling = setTimeout(next, POLL_MS);
  }, POLL_MS);
}

/* What can be freed */

const ticked = new Set();
let outcome = "";

/** Only things a program will make again by itself. Everything else has to be pointed to by hand below. */
function drawFreeing(box) {
  const { cleanups, state: { scan, busy } } = page;
  const spares = scan.spares ?? [];
  for (const id of ticked) if (!spares.some((one) => one.id === id) || busy.includes(id)) ticked.delete(id);
  const sum = (list) => list.reduce((all, { size }) => all + size, 0);
  const parts = [make("h2", spares.length ? `You can safely free ${bytes(sum(spares))}` : "What can be freed")];
  if (!scan.root) parts.push(make("p", "A scan finds the caches of programs and games: files that get made or downloaded again.", "dim"));
  else if (!spares.length) parts.push(make("p", "There are no larger cache files on this disk.", "dim"));
  else {
    parts.push(make("p", "These are copies and caches. Programs will make or download them again. None of your files or settings are here, and nothing from the system.", "dim"));
    const action = button("", async (node) => {
      const list = spares.filter(({ id }) => ticked.has(id));
      if (!(await confirm(`Move ${bytes(sum(list))} to the bin?`, `${list.map(({ title }) => title).join(", ")}. The space is freed when you empty the bin.`, "Move to bin"))) return;
      node.textContent = "Moving";
      await free(list.map(({ id }) => id));
    }, "main");
    const every = button("Tick all", async () => {
      const open = spares.filter(({ id }) => !busy.includes(id));
      const all = open.every(({ id }) => ticked.has(id));
      for (const { id } of open) ticked[all ? "delete" : "add"](id);
      drawFreeing(box);
    });
    const label = () => {
      const size = sum(spares.filter(({ id }) => ticked.has(id)));
      action.textContent = ticked.size ? `Move ${bytes(size)} to bin` : "Nothing ticked";
      action.disabled = !ticked.size;
      every.textContent = ticked.size && ticked.size === spares.length - busy.length ? "Untick all" : "Tick all";
    };
    parts.push(...spares.map(({ id, title, note, size, paths }) => {
      const row = pickRow(title, note, bytes(size), ticked.has(id), (on) => { ticked[on ? "add" : "delete"](id); label(); }, busy.includes(id) ? "This program is running. Close it to free this space." : "");
      row.title = paths.join("\n");
      return row;
    }));
    label();
    const actions = make("div", "", "actions");
    actions.append(action, every);
    parts.push(actions);
  }
  if (outcome) parts.push(make("p", outcome, "outcome-note"));
  const places = make("div", "", "places");
  places.append(...cleanups.map((one) => cleanupRow(one, box)));
  box.replaceChildren(gauges(), ...parts, places);
}

function gauges() {
  const disks = make("div", "", "disks");
  disks.append(...page.volumes.map((one) => {
    const row = make("div");
    const gauge = make("div", "", one.free < one.total * TIGHT ? "gauge tight" : "gauge");
    const used = make("i");
    used.style.transform = `scaleX(${1 - one.free / one.total})`;
    gauge.append(used);
    row.append(make("b", asIs(one.name)), gauge, make("span", `${bytes(one.free)} of ${bytes(one.total)} free`));
    return row;
  }));
  return disks;
}

async function free(ids) {
  const { freed, kept, failures } = await send("storage/free", ids);
  ticked.clear();
  outcome = [freed ? `The bin holds ${bytes(freed)} more. Empty it to get the space back.` : "", kept ? `${plural(kept, "item was", "items were")} in use, so it stayed in place.` : "", ...failures.map((text) => `${text}.`)].filter(Boolean).join(" ");
  await refresh();
}

async function refresh() {
  const [cleanups, state] = await Promise.all([ask("cleanup"), ask("storage")]);
  page.cleanups = cleanups;
  page.state = state;
  page.open = "";
  draw();
}

function cleanupRow({ id, title, note, size, count: files }, box) {
  const row = make("div", "", "toggle");
  const text = make("span");
  text.append(make("b", title), make("small", id === "trash" ? note : `${note} They go right away, without the bin.`));
  const clean = button(files ? `${id === "trash" ? "Empty bin" : "Clean up"} ${bytes(size)}` : "Empty", async (node) => {
    const sure = await confirm(`${title}: delete ${plural(files, "file", "files")}?`, `This frees about ${bytes(size)}. These files can't be restored.`, "Delete permanently");
    if (!sure) return;
    node.textContent = "Removing";
    const { freed, kept } = await send("cleanup", id);
    outcome = `Freed ${bytes(freed)}${kept ? `, ${plural(kept, "file was in use", "files were in use")}` : ""}`;
    page.cleanups = await ask("cleanup");
    drawFreeing(box);
  }, id === "trash" && files && outcome.startsWith("The bin holds") ? "main" : "");
  clean.disabled = !files;
  row.append(text, clean);
  return row;
}

/* What takes up the disk */

const SVG = "http://www.w3.org/2000/svg";
// The mark and the word always stand together, so that nobody has to guess from the color alone.
const KINDS = {
  system: ["System", "M5 9V6.5a3 3 0 0 1 6 0V9M3.5 9h9v5.500h-9z", "Part of the system. Without it the computer may not start, so it can't be deleted from here."],
  program: ["Program", "M2 3h12v10H2zM2 6h12", ""],
  data: ["Program data", "M2 3h12v10H2zM2 6h12M5 9.500h6", ""],
  cache: ["Can be freed", "M13 8a5 5 0 1 1-1.500-3.500M13 2v3h-3", "The program will make or download this again."],
  yours: ["Your files", "M4 2h5l3 3v9H4zM9 2v3h3", ""],
  hub: ["Shared folder", "M2 4h4l1.500 1.500H14V13H2z", "Many programs keep things here. Open it and pick something inside."],
  "": ["Unknown", "M5.300 5.800a2.700 2.700 0 1 1 3.600 2.500c-.6.2-.9.6-.9 1.400M8 12.700v.01", "Blackbox doesn't know this place. Look inside before you delete anything."],
};
const SHARES = [["system", ["system"], "System"], ["program", ["program", "data"], "Programs and games"], ["yours", ["yours"], "Your files"], ["cache", ["cache"], "Can be freed"], ["", ["", "hub"], "Other"]];

function mark(kind) {
  const icon = document.createElementNS(SVG, "svg");
  icon.setAttribute("viewBox", "0 0 16 16");
  icon.setAttribute("class", "mark");
  icon.setAttribute("aria-hidden", "true");
  const line = document.createElementNS(SVG, "path");
  line.setAttribute("d", KINDS[kind][1]);
  icon.append(line);
  return icon;
}

const tone = (kind) => `is-${kind || "other"}`;

/** The whole disk on one bar. */
function shares({ kinds, size }) {
  const strip = make("div", "", "shares");
  const legend = make("div", "", "shares-key");
  for (const [kind, all, name] of SHARES) {
    const part = all.reduce((sum, one) => sum + (kinds[one] ?? 0), 0);
    if (part < size * 0.002) continue;
    const piece = make("i", "", tone(kind));
    piece.style.flexGrow = part;
    piece.title = `${name}, ${bytes(part)}`;
    strip.append(piece);
    const label = make("span");
    label.append(make("i", "", tone(kind)), make("b", name), make("em", bytes(part)));
    legend.append(label);
  }
  return [strip, legend];
}

const VIEWS = [["most", "Largest"], ["list", "Folders"], ["map", "Map"]];
let view = "most";

const cut = (where) => where.replace(/[\\/][^\\/]+$/, "") || "/";
const under = (where, folder) => where === folder || where.startsWith(`${folder.replace(/[\\/]$/, "")}${folder.includes("\\") ? "\\" : "/"}`);

function drawDisk(box) {
  const { scan } = page.state;
  if (!scan.root) {
    box.append(make("p", "The scan only reads file sizes. It usually takes a few seconds up to a minute.", "dim"));
    return;
  }
  const trail = steps(scan.root, page.where);
  const open = trail.at(-1);
  const line = make("div", "", trail.length > 1 ? "row where deep" : "row where");
  line.append(crumbs(trail), finder(scan, box), segments("view", VIEWS, view, (value) => { view = value; page.open = ""; draw(); }));
  const top = open === scan.root;
  const parts = [...(top ? shares(scan) : []), line, ...(top ? [] : [about(scan, open, true)])];
  parts.push(view === "map" ? treemap(scan, open) : rows(scan, view === "most" ? flat(open) : open.children, view === "most", open));
  if (top) parts.push(...growth(scan), biggest(scan), make("p", `Counted in ${duration(scan.took)}.${scan.skipped ? ` ${plural(scan.skipped, "folder was not accessible", "folders were not accessible")} to a standard account, so the total may be smaller than the space in use. The WinSxS folder in Windows, on the other hand, shows more than it really takes.` : ""}`, "dim"));
  box.replaceChildren(...parts);
}

/** The way from the disk to the open folder. When someone has just deleted it, it ends at the nearest one that is still there. */
function steps(root, where) {
  const trail = [root];
  for (let at = root; at.path !== where;) {
    at = at.children.find(({ path }) => under(where, path));
    if (!at) break;
    trail.push(at);
  }
  return trail;
}

function crumbs(trail) {
  const line = make("nav", "", "crumbs");
  line.ariaLabel = "Folder";
  line.append(...trail.map((folder, i) => {
    const link = make("a", asIs(i ? folder.name : folder.path));
    link.href = address("disk", i ? folder.path : "");
    link.toggleAttribute("aria-current", i === trail.length - 1);
    return link;
  }));
  return line;
}

/** Shared folders such as AppData say nothing by themselves, so what lies in them shows right away instead. */
function flat(folder) {
  const list = [];
  const visit = (one) => { for (const child of one.children) if (child.kind === "hub") visit(child); else list.push(child); };
  visit(folder);
  // A single folder inside that holds almost everything is just an extra click.
  while (list.length === 1 && list[0].kind !== "cache" && list[0].children.length && list[0].size > folder.size * 0.85) visit(list.pop());
  return list.sort((a, b) => b.size - a.size);
}

/** Packages from the Store have the publisher and a random ending in their name. */
const nice = (name) => /^(?:[^._]+\.)?([^_]+)_[a-z0-9]{13}$/.exec(name)?.[1] ?? name;
const home = (where) => where.replace(/^([A-Z]:\\Users\\[^\\]+|\/home\/[^/]+|\/root)[\\/]/, "");

function rows(scan, items, wide, open) {
  const list = make("div", "", "hoards");
  const most = items[0]?.size ?? 1;
  const all = items.map((item) => row(scan, item, most, wide));
  list.append(...all.slice(0, FEW));
  if (all.length > FEW) {
    const more = button(`Show ${count(all.length - FEW)} more`, async () => more.replaceWith(...all.slice(FEW)));
    list.append(more);
  }
  if (!all.length) list.append(make("p", "Nothing here is larger than 100 MB.", "dim"));
  const rest = open ? open.size - open.children.reduce((sum, { size }) => sum + size, 0) : 0;
  if (rest > 1e6 && !wide) list.append(make("p", `Small files and folders under 100 MB: ${bytes(rest)} in total`, "dim"));
  list.addEventListener("keydown", (event) => {
    const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
    if (!step || event.altKey) return;
    const heads = [...list.querySelectorAll(".hoard-head")];
    const next = heads[heads.indexOf(document.activeElement) + step];
    if (next) { event.preventDefault(); next.focus(); }
  });
  // After going back, the folder just left is selected, so the arrow keys continue from that place.
  const back = page.from ? items.findIndex(({ path }) => under(page.from, path)) : -1;
  if (back > -1 && back < FEW && page.from !== page.where) requestAnimationFrame(() => all[back].firstElementChild.focus({ preventScroll: true }));
  return list;
}

function row(scan, item, most, wide) {
  const on = page.open === item.path;
  const inside = item.children.length > 0;
  const box = make("div", "", `hoard ${tone(item.kind)}${on ? " open" : ""}`);
  const head = make(inside ? "a" : "button", "", "hoard-head");
  const name = make("span", "", "name");
  const facts = make("small");
  facts.append(make("span", KINDS[item.kind][0]));
  if (wide) facts.append(make("span", `in ${home(cut(item.path).replace(/:$/, ":\\"))}`, "at"));
  if (item.free && item.kind !== "cache") facts.append(make("span", `${bytes(item.free)} can be freed`, "spare"));
  name.append(make("b", asIs(wide ? nice(item.name) : item.name)), facts);
  const gauge = make("span", "", "takes");
  const used = make("i");
  used.style.transform = `scaleX(${item.size / most})`;
  gauge.append(used);
  if (item.free && item.kind !== "cache") { // the light piece is the part that can be given up
    const spare = make("i", "", "spare");
    spare.style.transform = `scaleX(${item.free / most})`;
    gauge.append(spare);
  }
  head.append(mark(item.kind), name, gauge, make("em", bytes(item.size)), make("i", "", inside ? "go" : ""));
  head.title = item.path;
  const toggle = () => {
    const now = box.classList.toggle("open");
    page.open = now ? item.path : "";
    more.ariaExpanded = String(now);
    for (const other of box.parentElement.querySelectorAll(".hoard.open")) if (other !== box) { other.classList.remove("open"); other.querySelector(".about")?.remove(); }
    if (now) box.append(about(scan, item)); else box.querySelector(".about")?.remove();
  };
  if (inside) {
    head.href = address("disk", item.path);
    head.addEventListener("click", (event) => { if (event.detail > 1) event.preventDefault(); }); // the second click of a double click would already hit something else
  } else {
    head.type = "button";
    head.addEventListener("click", toggle);
  }
  const more = make("button", "⋯", "more");
  Object.assign(more, { type: "button", title: "What this is and what you can do with it", ariaLabel: `What to do with ${asIs(item.name)}`, ariaExpanded: String(on) });
  more.addEventListener("click", toggle);
  box.addEventListener("contextmenu", (event) => { if (!event.target.closest(".about")) { event.preventDefault(); toggle(); } });
  box.append(head, more);
  if (on) box.append(about(scan, item));
  return box;
}

/** Searches for a folder in the whole scan, so that nobody has to remember where it is. */
function finder(scan, box) {
  const field = make("input");
  Object.assign(field, { type: "search", placeholder: "Find a folder", ariaLabel: "Find a folder", autocomplete: "off", spellcheck: false });
  field.addEventListener("input", () => {
    const words = field.value.toLowerCase().split(/\s+/).filter(Boolean);
    const found = [];
    const visit = (one) => { for (const child of one.children) { if (words.every((word) => child.name.toLowerCase().includes(word))) found.push(child); visit(child); } };
    if (words.length) visit(scan.root);
    box.querySelector(".found")?.remove();
    const rest = [...box.children].slice([...box.children].indexOf(field.closest(".row")) + 1);
    for (const node of rest) node.hidden = words.length > 0;
    if (!words.length) return;
    const list = found.length ? rows(scan, found.sort((a, b) => b.size - a.size), true) : make("p", "The scan has no such folder of 100 MB or more.", "dim");
    list.classList.add("found");
    box.append(list);
  });
  return field;
}

function growth(scan) {
  if (!(Date.parse(scan.since) > 0)) return [make("p", "The next scan, made at least half a day later, will show which folders are growing.", "dim")];
  if (!scan.grown.length) return [make("p", `No folder has grown by 100 MB or more since ${day(Date.parse(scan.since))}.`, "dim")];
  const list = make("div", "", "grown");
  list.append(make("h3", `Grown since ${day(Date.parse(scan.since))}`), ...scan.grown.map(({ path, more, size }) => fileRow(path, path, `+${bytes(more)}`, `Now ${bytes(size)}`)));
  return [list];
}

/** A row with a path that leads to its folder. */
function fileRow(path, folder, side, title) {
  const link = make("a", "", "file");
  link.href = address("disk", folder);
  link.title = title;
  link.append(make("span", asIs(path)), make("b", side));
  return link;
}

function biggest({ biggest: files }) {
  const box = make("details");
  box.append(make("summary", `Largest files (${count(files.length)})`));
  for (const { path, size, kind } of files) {
    const link = fileRow(path, cut(path), bytes(size), KINDS[kind][0]);
    link.firstChild.prepend(mark(kind));
    box.append(link);
  }
  return box;
}

/** What this is and what can be done with it. In an open folder it stands at the top, and on the list it unfolds under the row. */
function about(scan, one, whole = false) {
  const box = make("div", "", whole ? "about whole" : "about");
  const change = one.before === undefined ? 0 : one.size - one.before;
  const stay = one.locked && one.kind === "yours" ? "This is one of your main folders. Pick something inside." : "";
  const facts = [stay || one.note || KINDS[one.kind][2], Math.abs(change) > 1e8 ? `${change > 0 ? "Grew" : "Shrank"} by ${bytes(Math.abs(change))} since ${day(Date.parse(scan.since))}.` : ""].filter(Boolean).join(" ");
  const text = make("div");
  if (whole) {
    const title = make("p", "", "what");
    title.append(mark(one.kind), make("b", asIs(one.name)), make("span", KINDS[one.kind][0]), make("span", bytes(one.size)));
    text.append(title);
  }
  if (facts) text.append(make("p", facts));
  if (!whole) text.append(make("p", asIs(one.path), "dim path"));
  const actions = make("div", "", "buttons");
  // In a cache its whole program is given up, and in an ordinary folder only those that lie in it completely.
  const spares = scan.spares.filter(({ paths }) => (one.kind === "cache" ? paths.some((where) => under(one.path, where)) : paths.every((where) => under(where, one.path))));
  const spare = spares.reduce((sum, { size }) => sum + size, 0);
  if (spares.length && (one.kind === "cache" || one.kind === "data")) actions.append(button(one.kind === "cache" ? `Free ${bytes(spare)}` : `Free only the cache, ${bytes(spare)}`, async () => {
    if (await confirm(`Move ${bytes(spare)} to the bin?`, `${spares.map(({ title, note }) => `${title}. ${note}`).join(" ")} The space is freed when you empty the bin.`, "Move to bin")) {
      await free(spares.map(({ id }) => id));
      location.hash = address("free");
    }
  }, "main"));
  if (one.link) actions.append(button(one.action, async () => { if (one.link.startsWith("#")) location.hash = one.link; else await send("screen", one.link); }));
  if (!one.locked && !(one.kind === "cache" && spares.length)) actions.append(button("Move to bin", async () => {
    const risk = one.kind === "data" ? "This is program data, so you may lose its settings, saves or account. If you want to get rid of the program, uninstall it in Apps instead."
      : one.kind === "" ? "Blackbox doesn't know what this is. Delete it only if you do." : "";
    if (!(await confirm(`Move ${asIs(one.name)} to the bin?`, `That's ${bytes(one.size)}${one.file ? "" : " with everything inside"}. ${risk} The space is freed only when you empty the bin.`.replace("  ", " "), "Move to bin"))) return;
    await send("storage/remove", one.path);
    outcome = `The bin holds ${bytes(one.size)} more. Empty it to get the space back.`;
    await refresh();
  }));
  actions.append(button("Show on disk", () => send("open", one.file ? cut(one.path) : one.path)));
  box.append(text, actions);
  return box;
}

/** Arranges rectangles so that they are as close to squares as possible. */
function squares(items, box) {
  const total = items.reduce((sum, { size }) => sum + size, 0);
  const placed = [];
  let { x, y, w, h } = box;
  const scale = (w * h) / Math.max(1, total);
  let row = [];
  const worst = (list, side) => {
    const sum = list.reduce((all, one) => all + one.size * scale, 0);
    return Math.max(...list.map(({ size }) => Math.max((side * side * size * scale) / (sum * sum), (sum * sum) / (side * side * size * scale))));
  };
  const lay = () => {
    const sum = row.reduce((all, { size }) => all + size * scale, 0);
    const wide = w >= h;
    const thick = sum / (wide ? h : w);
    let at = wide ? y : x;
    for (const item of row) {
      const long = (item.size * scale) / thick;
      placed.push([item, wide ? { x, y: at, w: thick, h: long } : { x: at, y, w: long, h: thick }]);
      at += long;
    }
    if (wide) [x, w] = [x + thick, w - thick]; else [y, h] = [y + thick, h - thick];
    row = [];
  };
  for (const item of items) {
    const side = Math.min(w, h);
    if (row.length && worst([...row, item], side) > worst(row, side)) lay();
    row.push(item);
  }
  if (row.length) lay();
  return placed;
}

function treemap(scan, open) {
  const box = make("div");
  const map = make("div", "", "treemap");
  const told = make("div");
  const tell = (item) => told.replaceChildren(about(scan, item, true));
  const draw = () => {
    const size = { x: 0, y: 0, w: map.clientWidth, h: map.clientHeight };
    if (!size.w) return;
    map.replaceChildren();
    fillMap(map, open, size, 0, tell);
  };
  new ResizeObserver(draw).observe(map);
  box.append(map, told);
  return box;
}

function fillMap(map, folder, box, depth, tell) {
  const listed = folder.children.reduce((sum, { size }) => sum + size, 0);
  const rest = folder.size - listed;
  const items = [...folder.children, ...(rest > folder.size * 0.01 ? [{ name: "The rest", size: rest, rest: true, children: [] }] : [])].filter(({ size }) => size > 0).sort((a, b) => b.size - a.size);
  for (const [item, at] of squares(items, box)) {
    if (at.w < 4 || at.h < 4) continue;
    const inner = depth < 1 && item.children.length && at.w > NEST && at.h > NEST;
    const inside = item.children.length > 0;
    const tile = make(item.rest ? "div" : inside ? "a" : "button", "", `tile ${item.rest ? "" : tone(item.kind)}${inner ? " holder" : ""}${item.file ? " single" : ""}${item.rest ? " rest" : ""}${depth ? " deep" : ""}`);
    Object.assign(tile.style, { left: `${at.x}px`, top: `${at.y}px`, width: `${at.w - GAP}px`, height: `${at.h - GAP}px` });
    tile.title = item.rest ? `The rest, ${bytes(item.size)}` : `${asIs(item.path)}, ${bytes(item.size)}, ${KINDS[item.kind][0]}`;
    if (at.w > 58 && at.h > 24) {
      if (!item.rest) tile.append(mark(item.kind));
      tile.append(make("b", asIs(item.name)));
    }
    if (at.w > 58 && (at.h > 50 || inner)) tile.append(make("span", bytes(item.size)));
    if (inside) {
      tile.href = address("disk", item.path);
      tile.addEventListener("click", (event) => { if (event.detail > 1) event.preventDefault(); });
    } else if (!item.rest) {
      tile.type = "button";
      tile.addEventListener("click", () => tell(item));
    }
    if (!item.rest) tile.addEventListener("contextmenu", (event) => { event.preventDefault(); tell(item); });
    map.append(tile);
    if (inner) fillMap(map, item, { x: at.x + 6, y: at.y + 32, w: at.w - 12 - GAP + 3, h: at.h - 38 - GAP + 3 }, depth + 1, tell);
  }
}

/* Duplikaty */

const chosen = new Set();

function drawTwins(box, state, alive) {
  clearTimeout(twinPolling);
  page.twins = state;
  const again = (next) => alive() && drawTwins(box, next, alive);
  const heading = make("div", "", "row");
  heading.append(make("h2", state.done ? (state.groups.length ? `Duplicates take up ${bytes(state.wasted)}` : "There are no duplicates") : "Duplicates"));
  const parts = [heading];
  if (state.running) {
    heading.append(button("Stop", async () => again(await send("twins", { start: false }))));
    parts.push(make("p", state.left ? `Comparing, ${bytes(state.left)} left` : `Looking through files: ${count(state.files)}`, "working"));
    twinPolling = setTimeout(async () => again(await ask("twins")), POLL_MS);
    box.replaceChildren(...parts);
    return;
  }
  const field = make("input");
  Object.assign(field, { type: "text", placeholder: "Your user folder", value: state.folder ?? "", ariaLabel: "Where to look", autocomplete: "off", spellcheck: false });
  const adder = make("div", "", "adder");
  adder.append(field, button(state.done ? "Search again" : "Search", async () => {
    chosen.clear();
    again(await send("twins", { start: true, folder: field.value.trim().replace(/^"|"$/g, "") }));
  }));
  parts.push(make("p", "Files of 1 MB or more with exactly the same content, whatever their names. Folders of programs, games and repositories are skipped, because they need their copies.", "dim"), adder);
  if (state.groups.length) {
    const summary = make("span");
    const remove = button("Move to bin", async () => {
      const paths = [...chosen];
      if (!(await confirm(`Move ${plural(paths.length, "file", "files")} to the bin?`, "At least one copy from each group will stay.", "Move to bin"))) return;
      const { freed, failure } = await send("twins/remove", paths);
      chosen.clear();
      again(await ask("twins"));
      if (failure) box.append(make("p", failure, "alarm"));
      else if (freed) box.append(make("p", `The bin holds ${bytes(freed)} more.`, "dim"));
    });
    const actions = bar(summary, button("Keep the oldest", async () => {
      chosen.clear();
      for (const { files } of state.groups) for (const { path: file } of files.slice(1)) chosen.add(file);
      again(state);
    }), remove);
    const label = () => {
      const size = state.groups.reduce((sum, { size: one, files }) => sum + one * files.filter(({ path: file }) => chosen.has(file)).length, 0);
      summary.textContent = chosen.size ? `${plural(chosen.size, "ticked", "ticked")}, ${bytes(size)}` : "Nothing ticked";
      remove.disabled = !chosen.size;
    };
    for (const { size, files } of state.groups.slice(0, 60)) {
      const set = make("div", "", "twin");
      set.append(make("p", `${bytes(size)}, ${plural(files.length, "copy", "copies")}`, "dim"));
      const boxes = files.map(({ path: file, time }) => pickRow(file, "", day(Date.parse(time)), chosen.has(file), (on) => {
        if (on && files.filter((one) => chosen.has(one.path)).length === files.length - 1) { // the last copy stays
          boxes.find((row) => row.querySelector("b").textContent === file).querySelector("input").checked = false;
          return;
        }
        chosen[on ? "add" : "delete"](file);
        label();
      }));
      set.append(...boxes);
      parts.push(set);
    }
    if (state.groups.length > 60) parts.push(make("p", `And ${plural(state.groups.length - 60, "smaller group", "smaller groups")} more.`, "dim"));
    label();
    parts.push(actions);
  }
  box.replaceChildren(...parts);
}
