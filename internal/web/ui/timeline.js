// Timeline: the tape, the most important issue and the reading of the chosen moment.

import { gather, isTrouble, logEntry } from "./marks.js";
import { Tape } from "./tape.js";
import { ask, duration, element, exactClock, make, memory, program, share, speed, when } from "./words.js";

const HOUR = 3_600_000;
const YOUNG = 3 * HOUR;
const CALM_REFRESH = 30_000;   // on a long axis a few seconds make no difference anyway
const AROUND = 10_000;          // a single moment is the average of a few samples
const NEARBY_BEFORE = 3 * HOUR; // the cause is usually earlier than the effect
const NEARBY_AFTER = 10 * 60_000;
const MOST_NEARBY = 12;
const MOST_PROGRAMS = 12;
const WHAT = {
  cpu: "CPU at 100% for",
  memory: "RAM almost full for",
  disk: "disk at 100% for",
  lag: "freeze for",
};

const tape = new Tape(element("tape"), { onPick: pick, onView: view });
let hours = 24;
let span = null;      // own range after zooming in, null is the last `hours` hours
let troubles = [];
let chosen = -1;      // number of the issue described in the header
let requested = 0;
let zooming = 0;
let loaded = 0;

/** From an issue one comes here straight to the right moment, written as "from-to". */
export async function showTimeline(target) {
  const [from, to] = (target ?? "").split("-").map(Number);
  if (from && to) {
    span = [Math.round(from - NEARBY_BEFORE / 2), Math.min(Date.now(), Math.round(to + NEARBY_BEFORE / 6))];
    chosen = -1;
    for (const input of document.querySelectorAll("#range input")) input.checked = false;
    await load();
    tape.play();
    tape.pick(from, to);
    await read(from, to);
    return;
  }
  const first = !loaded;
  await load();
  // A Blackbox that has only just started would leave just a dash at the edge of a day-long axis.
  if (first && Date.now() - tape.data.since < YOUNG) {
    hours = 1;
    document.querySelector('#range [value="1"]').checked = true;
    await load();
  }
  tape.play();
  if (!tape.picked) readNow();
}

/** Refreshes only when the present is being watched. */
export async function refreshTimeline() {
  if (span || tape.picked || (hours > 1 && Date.now() - loaded < CALM_REFRESH)) return;
  await load();
  readNow();
}

async function load() {
  const request = ++requested;
  const to = span?.[1] ?? Date.now();
  const from = span?.[0] ?? to - hours * HOUR;
  const data = await ask("tape", { from, to, count: tape.detail });
  if (request !== requested) return;
  loaded = Date.now();
  data.marks = gather(data.marks);
  tape.show(data);
  troubles = [
    ...data.episodes.map((episode) => ({ time: episode.from, episode })),
    ...data.marks.filter(isTrouble).map((mark) => ({ time: mark.time, mark })),
  ].sort((a, b) => a.time - b.time);
  describe(data);
}

function view(from, to) {
  span = [from, to];
  for (const input of document.querySelectorAll("#range input")) input.checked = false;
  tape.data = { ...tape.data, from, to, buckets: stretch(tape.data, from, to) };
  tape.draw();
  clearTimeout(zooming);
  zooming = setTimeout(load, 120); // exact data comes a moment after the wheel moves
}

/** Until new data comes, it shows the data it already has, in the new scale. */
function stretch({ from, to, buckets }, newFrom, newTo) {
  return buckets.map((_, i) => {
    const time = newFrom + ((i + 0.5) / buckets.length) * (newTo - newFrom);
    return buckets[Math.floor(((time - from) / (to - from)) * buckets.length)] ?? null;
  });
}

function describe(data) {
  if (chosen >= troubles.length) chosen = -1;
  const steps = element("steps");
  steps.hidden = !troubles.length;
  element("older").disabled = chosen === 0;
  element("newer").disabled = chosen === -1 || chosen === troubles.length - 1;
  element("position").textContent = chosen < 0 ? `${troubles.length} in total` : `${chosen + 1} of ${troubles.length}`;
  const finding = element("finding");
  const trouble = chosen >= 0 ? troubles[chosen] : worst();
  if (trouble) finding.textContent = sentence(trouble);
  else if (!data.buckets.some(Boolean)) finding.textContent = "There is no recording from this time";
  else finding.textContent = "Everything worked during this time";
}

/** The worst issue: first sudden power-offs and hardware, then the longest slow period, and program crashes last. */
function worst() {
  const weight = ({ episode, mark }) =>
    episode ? 1e6 + episode.to - episode.from : { power: 1e12, hardware: 1e11, crash: 1 }[mark.kind];
  return troubles.reduce((best, trouble) => (!best || weight(trouble) >= weight(best) ? trouble : best), null);
}

function sentence({ time, episode, mark }) {
  if (mark) return `${when(time)}: ${mark.title}`;
  const [name] = program(episode.culprit);
  const length = duration(episode.to - episode.from);
  const who = episode.culprit ? `. ${name} used it the most` : "";
  return `${when(time)} ${WHAT[episode.reason]} ${length}${who}`;
}

function step(direction) {
  chosen = chosen < 0 ? troubles.length - 1 : chosen + direction;
  chosen = Math.min(troubles.length - 1, Math.max(0, chosen));
  const { time, episode } = troubles[chosen];
  tape.pick(time, episode?.to ?? time);
  read(time, episode?.to ?? time);
  describe(tape.data);
}

function pick(from, to) {
  chosen = -1;
  read(from, to);
  describe(tape.data);
}

function readNow() {
  const now = Date.now();
  read(now - AROUND, now, "Now");
}

async function read(from, to, title) {
  const single = to - from < 1000;
  const moment = await ask("moment", single
    ? { from: Math.round(from - AROUND), to: Math.round(to + AROUND) }
    : { from: Math.round(from), to: Math.round(to) });
  const picked = title ?? (single ? when(from).replace(/\d+:\d+$/, exactClock(from)) : `${when(from)}, for ${duration(to - from)}`);
  const front = moment.front ? `, ${program(moment.front)[0]} on screen` : "";
  const heat = moment.gpuTemp ? `, GPU ${moment.gpuTemp}°C` : "";
  element("moment").textContent = picked + front + heat;
  renderPrograms(moment);
  renderNearby(from, to);
}

function renderPrograms({ procs, samples }) {
  const body = document.querySelector("#programs tbody");
  if (!samples) {
    const row = make("tr");
    const cell = make("td", "Blackbox wasn't recording then.", "dim");
    cell.colSpan = 4;
    row.append(cell);
    body.replaceChildren(row);
    return;
  }
  const most = (key) => Math.max(1, ...procs.map((proc) => proc[key]));
  const tops = { cpu: most("cpu"), mem: most("mem"), disk: most("disk") };
  body.replaceChildren(...procs.slice(0, MOST_PROGRAMS).map((proc) => {
    const row = make("tr");
    const [name, file] = program(proc.name);
    const label = make("td", name);
    if (file) label.append(make("small", file));
    const value = (key, text) => make("td", proc[key] ? text(proc[key]) : "", proc[key] === tops[key] ? "most" : "");
    row.append(label, value("cpu", share), value("mem", memory), value("disk", speed));
    return row;
  }));
}

function renderNearby(from, to) {
  const near = tape.data.marks
    .filter(({ time }) => time >= from - NEARBY_BEFORE && time <= to + NEARBY_AFTER)
    .slice(-MOST_NEARBY)
    .reverse();
  element("nearby").replaceChildren(
    ...(near.length ? near.map((mark) => logEntry(mark)) : [make("li", "Nothing in the three hours before this moment.", "dim")]),
  );
}

element("older").addEventListener("click", () => step(-1));
element("newer").addEventListener("click", () => step(1));
element("range").addEventListener("change", ({ target }) => {
  hours = Number(target.value);
  span = null;
  chosen = -1;
  tape.clear();
  showTimeline();
});
