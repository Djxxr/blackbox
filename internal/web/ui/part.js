// One part of the computer on the whole field of the diagram: how hard it works, now and over time, and what its sensors say.

import { chart } from "./chart.js";
import { enter } from "./motion.js";
import { amount, label, scaleOf, spark, warmest } from "./sensors.js";
import { ask, count, element, icon, make, memory, program, segments, share, speed } from "./words.js";

const HOUR = 3_600_000;
const LIVE = 10 / 60; // the sensors under the live line show ten minutes
const DETAIL = 240;
const REFRESH_MS = 15_000;
const MOST = 4;       // under a large chart
const MOST_ALONE = 9; // for a part whose load isn't measured
const BUSY = 9;
const PERIODS = [["0", "Live"], ["1", "Hour"], ["24", "Day"], ["168", "Week"]];
const FIRST = ["temperature", "power", "clock", "fan", "voltage", "level", "speed"];

const page = element("part-page");
let part = "";
let hours = 0;
let trace = null;
let tracks = null;
let loaded = 0;
let requested = 0;

export const partOpen = () => part;

/** `parts` describes every part, `known` are the ones with anything to show, and `pen` draws the live line. */
export function openPart(name, parts, known, pen) {
  const before = part;
  part = name;
  trace = pen;
  tracks = null;
  page.hidden = false;
  element("machine").hidden = true;
  const { title, key } = parts[name];
  page.querySelector("h2").textContent = title;
  const names = Object.keys(parts).filter((id) => id === name || known.includes(id));
  element("switch").replaceChildren(...names.map((id) => {
    const link = make("a", parts[id].title);
    link.href = `#overview/${id}`;
    link.toggleAttribute("aria-current", id === name);
    return link;
  }));
  element("part-period").hidden = name === "system";
  element("part-period").replaceChildren(segments("part-period-choice", key ? PERIODS : PERIODS.slice(1), String(key ? hours : hours || 24), (value) => {
    hours = Number(value);
    draw(key);
  }));
  element("part-main").replaceChildren();
  element("part-tracks").replaceChildren();
  draw(key);
  if (before && before !== name) enter(page.querySelector(".inside"), { x: Math.sign(names.indexOf(name) - names.indexOf(before)) * 22 });
}

export function closePart() {
  if (!part) return;
  part = "";
  requested++;
  page.hidden = true;
  element("machine").hidden = false;
}

/** Numbers that change every two seconds. */
export function renderPart(name, [large, small], now, key) {
  if (name !== part) return;
  page.querySelector(".large").hidden = !large;
  page.querySelector(".large b").textContent = large;
  page.querySelector(".large em").textContent = small ?? "";
  page.querySelector("header .dim").textContent = large ? "" : small ?? "";
  if (name === "system" && now?.procs) busiest(now.procs);
  if (Date.now() - loaded > REFRESH_MS && !page.querySelector(".field:hover") && name !== "system") draw(key, true);
}

async function draw(key, still = false) {
  loaded = Date.now();
  if (part === "system") return;
  const main = element("part-main");
  main.hidden = !key;
  const period = key ? hours : hours || 24;
  if (key && !hours && !main.querySelector("canvas")) {
    main.replaceChildren(make("canvas"));
    trace.attach(key, main.firstChild);
  }
  const to = Date.now();
  const request = ++requested;
  const [tape, sensed] = await Promise.all([
    key && hours ? ask("tape", { from: to - hours * HOUR, to, count: DETAIL }) : null,
    ask("sensors", { from: Math.round(to - (period || LIVE) * HOUR), to }),
  ]);
  if (request !== requested) return;
  if (tape) {
    trace.attach(key, null);
    const line = tape.buckets.map((bucket) => (bucket && bucket[key] >= 0 ? bucket[key] : null));
    const top = Math.min(1000, Math.max(250, Math.ceil((Math.max(0, ...line) * 1.1) / 250) * 250));
    main.replaceChildren(line.some((value) => value !== null)
      ? chart({ line, from: tape.from, to: tape.to, top, say: share, still }) : make("p", "There is no recording from this time", "dim"));
  }
  renderTracks(sensed, Boolean(key), still);
}

function renderTracks({ tracks: all, live }, below, still) {
  // Power is what the processor and the graphics card draw, because the power supply doesn't say anything about itself.
  const own = all.filter((track) => (part === "power" ? track.part === "power" || track.kind === "power" : track.part === part) && track.kind !== "flag");
  const first = FIRST.flatMap((kind) => own.filter((track) => track.kind === kind).slice(0, 1));
  const rest = FIRST.flatMap((kind) => own.filter((track) => track.kind === kind).slice(1));
  const chosen = [...first, ...rest].slice(0, below ? MOST : MOST_ALONE);
  const place = element("part-tracks");
  const fresh = !tracks && !still;
  tracks = chosen;
  place.classList.toggle("alone", !below);
  place.classList.toggle("few", !below && chosen.length < 4);
  place.replaceChildren(...chosen.map((track) => {
    const tile = make("a", "", "track");
    tile.href = `#hardware/sensors/${encodeURIComponent(track.id)}`;
    tile.dataset.grow = tile.hash;
    const name = make("small", part === "power" && track.part !== "power" ? track.part.toUpperCase() : label(track));
    name.dataset.piece = "title";
    const value = make("b", amount({ ...track, value: live[track.id] ?? track.value }));
    value.dataset.piece = "number";
    tile.append(name, value, spark(track));
    return tile;
  }));
  if (!chosen.length && !below) {
    const note = make("p", "This computer doesn't report any sensors for this part.", "dim");
    place.append(note);
  }
  if (fresh) enter(place, { y: 10 });
}

/** The system isn't one number, so its place is taken by the programs that use it the most. */
function busiest(procs) {
  const main = element("part-main");
  main.hidden = false;
  const table = make("table", "", "busiest");
  const head = make("tr");
  head.append(...["Program", "CPU", "RAM", "Disk"].map((text) => make("th", text)));
  const weight = (proc) => proc.cpu + proc.mem / 20 + proc.disk / 200;
  const rows = [...procs].sort((a, b) => weight(b) - weight(a)).slice(0, BUSY).map((proc) => {
    const row = make("tr");
    row.append(make("td", program(proc.name)[0]), make("td", share(proc.cpu)), make("td", memory(proc.mem)), make("td", proc.disk ? speed(proc.disk) : "–"));
    return row;
  });
  table.append(head, ...rows);
  main.replaceChildren(table);
}
