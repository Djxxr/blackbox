// Sensors: temperatures, voltages, fans and power draw, live and from the last hours.

import { driverCard } from "./driver.js";
import { chart, path } from "./chart.js";
import { technical } from "./look.js";
import { LOCALE, asIs, ask, make, when } from "./words.js";

const HOUR = 3_600_000;
const POLL_MS = 5000;
const PERIODS = [[1, "Hour"], [24, "Day"], [168, "Week"]];
const [WIDE, HIGH] = [220, 34];
const NAMES = { Charge: "Charge", Health: "Health", "Thermal throttling": "Slowing down because of temperature" };
const PARTS = { cpu: "CPU", gpu: "GPU", ram: "RAM", disk: "Disk", board: "Motherboard", power: "Battery" };
const format = (digits) => new Intl.NumberFormat(LOCALE, { minimumFractionDigits: digits, maximumFractionDigits: digits });
const [none, one, two] = [format(0), format(1), format(2)];
const UNITS = {
  temperature: (value) => `${none.format(value)}°C`,
  voltage: (value) => `${two.format(value)} V`,
  fan: (value) => `${none.format(value)} RPM`,
  speed: (value) => `${none.format(value)}%`,
  power: (value) => `${one.format(value)} W`,
  clock: (value) => `${two.format(value / 1000)} GHz`,
  level: (value) => `${none.format(value)}%`,
  flag: () => "yes",
};

let hours = 24;
let polling = 0;
let shown = null;
let card = null;
let opened = ""; // the sensor whose chart is large
let drawn = "";  // the same, once it is on the screen

export const amount = ({ kind, value }) => UNITS[kind](value);
export const label = ({ name }) => NAMES[name] ?? name;

/** The hottest reading of a part, without hot spots, which are higher by nature. */
export function warmest(readings, part) {
  const found = readings.filter((reading) => reading.part === part && reading.kind === "temperature" && !/hot ?spot|memory/i.test(reading.name));
  return found.length ? Math.max(...found.map(({ value }) => value)) : 0;
}

export function hideSensors() {
  clearTimeout(polling);
  shown = null;
  card = null;
  drawn = "";
}

export async function showSensors(say, place, tools, name) {
  hideSensors();
  opened = name;
  const list = make("div", "", "choices");
  list.setAttribute("role", "radiogroup");
  list.setAttribute("aria-label", "Period");
  for (const [value, title] of PERIODS) {
    const option = make("label");
    const input = make("input");
    Object.assign(input, { type: "radio", name: "sensor-period", checked: value === hours });
    input.addEventListener("change", () => {
      hours = value;
      load();
    });
    option.append(input, make("span", title));
    list.append(option);
  }
  tools.replaceChildren(list);
  const token = (shown = {});

  async function load() {
    clearTimeout(polling);
    const to = Date.now();
    const answer = await ask("sensors", { from: to - hours * HOUR, to });
    if (shown !== token) return;
    // Someone is reading a value from the chart, so it isn't replaced under the pointer.
    if (!place.querySelector(".field:hover") || drawn !== `${opened} ${hours}`) render({ ...answer, from: to - hours * HOUR, to }, say, place, load);
    polling = setTimeout(() => (document.hidden ? (polling = setTimeout(load, POLL_MS)) : load().catch(() => {})), POLL_MS);
  }
  await load();
}

function render({ tracks, live, source, native, on, from, to }, say, place, again) {
  const now = tracks.filter(({ id }) => id in live).map((track) => ({ ...track, value: live[track.id] }));
  const temperatures = ["cpu", "gpu"].map((part) => [PARTS[part], warmest(now, part)]).filter(([, value]) => value);
  say(!on ? "Sensors are turned off" : temperatures.length ? temperatures.map(([name, value]) => `${name} ${none.format(value)}°C`).join(", ") : now.length ? "The sensors are working" : tracks.length ? "The sensors report nothing right now" : "This computer doesn't report any sensors yet");

  const parts = [];
  if (!on) parts.push(offNote());
  else if (!native && source === "") {
    card ??= guide(again); // the card has its own state, so refreshing the sensors doesn't draw it anew
    parts.push(card);
  }
  const devices = Object.groupBy(tracks, ({ part, device }) => `${part}\u0000${device}`);
  for (const own of Object.values(devices)) {
    const article = make("article");
    const heading = make("h2", own[0].device);
    if (PARTS[own[0].part] !== own[0].device) heading.append(make("i", PARTS[own[0].part]));
    article.append(heading, ...own.map((track) => row(track, live[track.id], from, to)));
    parts.push(article);
  }
  if (source && !native) {
    const note = make("p", source === "PawnIO" ? "CPU and board sensors come from the Blackbox Sensors service. " : `CPU and board sensors come from ${source}. They disappear when that program closes. `, "dim");
    const link = make("a", "Sensor settings");
    link.href = "#settings/sensors";
    note.append(link);
    parts.push(note);
  }
  const top = place.scrollTop;
  place.replaceChildren(...parts);
  place.scrollTop = top;
  if (drawn !== `${opened} ${hours}`) place.querySelector("[data-hero]")?.scrollIntoView({ block: "nearest" });
  drawn = `${opened} ${hours}`;
}

function row(track, value, from, to) {
  const { min, max, limit, rail, last, kind } = track;
  const line = make("a", "", "sensor");
  const name = make("div");
  const title = make("b", label(track));
  title.dataset.piece = "title";
  name.append(title);
  const current = value ?? track.value;
  const hot = limit && current >= limit;
  const off = rail && (current < rail[0] || current > rail[1]);
  if (hot) name.append(make("small", "At the temperature limit", "alarm"));
  if (off) name.append(make("small", `Outside the ${two.format(rail[0])}–${two.format(rail[1])} V range. Board sensors can be inaccurate, check in the BIOS.`, "alarm"));
  if (value === undefined) name.append(make("small", `Last ${when(last, true)}`));
  if (technical()) name.append(make("small", track.id.replaceAll("|", " / ")));
  const reading = make("b", UNITS[kind](current), "value");
  const range = make("span", kind === "flag" || min === max ? "" : `${UNITS[kind](min)} – ${UNITS[kind](max)}`, "range");
  range.title = "Lowest and highest in this period";
  reading.dataset.piece = "number";
  const box = make("div", "", "sensor-box");
  const address = `#hardware/sensors/${encodeURIComponent(track.id)}`;
  const large = track.id === opened;
  box.dataset.grow = address;
  line.href = large ? "#hardware/sensors" : address;
  line.title = large ? "Fold the chart" : "Large chart";
  line.append(name, large ? make("span") : spark(track), range, reading);
  box.append(line);
  if (large) {
    box.dataset.hero = "";
    const [bottom, top] = scaleOf(track);
    box.append(chart({ line: track.line, from, to, bottom, top, say: UNITS[kind], still: drawn === `${opened} ${hours}` }));
  }
  return box;
}

/** The scale covers the whole range, but tiny tremors don't pretend to be mountains. */
export function scaleOf({ min, max, kind }) {
  const least = { temperature: 20, voltage: 0.4, fan: 400, speed: 20, power: 20, clock: 800, level: 10 }[kind] ?? 1;
  const span = Math.max(max - min, least) * 1.08;
  const middle = (min + max) / 2 - span / 2;
  const bottom = min < 0 ? middle : Math.max(0, middle); // only voltages go below zero
  return [bottom, bottom + span];
}

/** A small trace. */
export function spark(track) {
  const space = "http://www.w3.org/2000/svg";
  const picture = document.createElementNS(space, "svg");
  picture.setAttribute("viewBox", `0 0 ${WIDE} ${HIGH}`);
  picture.setAttribute("preserveAspectRatio", "none");
  picture.setAttribute("aria-hidden", "true");
  const trace = document.createElementNS(space, "path");
  trace.setAttribute("d", path(track.line, ...scaleOf(track), WIDE, HIGH));
  picture.append(trace);
  return picture;
}

function offNote() {
  const note = make("p", "You can turn it on in ");
  const link = make("a", asIs("Settings, Access"));
  link.href = "#settings/access";
  note.append(link, ".");
  return note;
}

/** Windows doesn't give these numbers to ordinary programs, so it has to be said honestly why, and what to do about it. */
function guide(again) {
  const box = make("article", "", "guide");
  box.append(make("h2", "CPU, voltages and fans are missing"), driverCard(() => setTimeout(() => again().catch(() => {}), 1500)));
  return box;
}
