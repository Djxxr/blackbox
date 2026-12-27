// Disks: the state of disks with history, and measuring speed.

import { asIs, ask, button, bytes, confirm, count, duration, group, make, segments, send, when } from "./words.js";

const POLL_MS = 500;
const SVG = "http://www.w3.org/2000/svg";
let polling = 0;
let volume = "";

export const hideDisks = () => clearTimeout(polling);

export async function disks(show, alive) {
  clearTimeout(polling);
  const state = await ask("disks");
  if (!alive()) return;
  const again = () => alive() && disks(show, alive);
  const bad = state.disks.filter(({ notes }) => notes.some(({ tone }) => tone === "bad"));
  const known = state.disks.filter(readable);
  const title = bad.length ? `${bad.length === 1 ? bad[0].name : `${bad.length} disks`}: back up your data`
    : !state.disks.length ? "No disk is visible" : !known.length ? "Disk health isn't known yet" : known.length < state.disks.length ? `${count(known.length)} of ${count(state.disks.length)} disks are fine, the rest are unknown` : "The disks are fine";
  const parts = state.disks.map(card);
  if (known.length < state.disks.length) parts.unshift(access(state, again));
  parts.push(speed(state, again));
  if (Date.parse(state.at) > 0) {
    const last = make("p", `Last reading: ${when(Date.parse(state.at))}. Blackbox checks a few times a day and warns you when something starts to fail. `, "dim");
    // A disk with an older date than the rest was read by the administrator, so only the administrator will refresh it.
    const old = state.disks.some(({ at }) => Date.parse(state.at) - Date.parse(at) > 60_000);
    if (known.length === state.disks.length) parts.push(last, button("Read now", async () => { await send(old ? "disks/all" : "disks/refresh", true); again(); }));
    else parts.push(last);
  }
  show(title, ...parts);
  if (state.speed.running || state.reading) polling = setTimeout(() => again()?.catch?.(() => {}), POLL_MS);
}

const readable = ({ wear, hours, errors, moved, failing }) => failing || [wear, hours, errors, moved].some((value) => value !== null);

function card(disk) {
  const box = make("article", "", disk.notes.some(({ tone }) => tone === "bad") ? "drive bad" : "drive");
  const heading = make("div", "", "row");
  heading.append(make("h2", asIs(disk.name)), make("span", [disk.kind, bytes(disk.size)].join(", "), "dim"));
  box.append(heading);
  for (const { tone, text } of disk.notes) box.append(make("p", text[0].toUpperCase() + text.slice(1) + ".", tone === "bad" ? "alarm" : ""));
  if (!readable(disk)) {
    box.append(make("p", disk.reason ? `Even an administrator got no reading: ${disk.reason}.` : disk.temperature === null ? "Waiting for an administrator reading." : `${disk.temperature}°C, no other health data.`, "dim"));
    return box;
  }
  if (disk.wear !== null) {
    const gauge = make("div", "", disk.wear >= 90 ? "gauge tight" : "gauge");
    const used = make("i");
    used.style.transform = `scaleX(${Math.min(1, disk.wear / 100)})`;
    gauge.append(used);
    box.append(make("p", `${disk.wear}% of the endurance rated by the manufacturer is used. ${disk.outlook}`), gauge);
  }
  const facts = [
    ["Total running time", disk.hours, (value) => `${count(value)} h`], ["Temperature", disk.temperature, (value) => `${value}°C`],
    ["Written", disk.written, (value) => `${count(value)} TB`], ["Spare blocks", disk.spare, (value) => `${value}%`],
    ["Data errors", disk.errors, count], ["Reallocated sectors", disk.moved, count], ["Unreadable sectors", disk.pending, count],
    ["Cable errors", disk.cable, count], ["Unexpected power-offs", disk.unsafe, count],
  ].filter(([, value]) => value !== null);
  if (Date.now() - Date.parse(disk.at) > 12 * 3_600_000) box.append(make("p", `Read: ${when(Date.parse(disk.at), true)}`, "dim"));
  const grid = make("dl", "", "vitals");
  for (const [name, value, say] of facts) {
    const pair = make("div");
    pair.append(make("dt", name), make("dd", say(value)));
    grid.append(pair);
  }
  box.append(grid);
  const track = history(disk);
  if (track) box.append(track);
  return box;
}

/** A line of wear or of the number of defects, depending on what the disk gives and what has been changing. */
function history({ history: records }) {
  const span = records.length > 1 ? Date.parse(records.at(-1).at) - Date.parse(records[0].at) : 0;
  if (span < 3 * 86_400_000) return null;
  const [name, pick] = [["Reallocated sectors", (one) => one.moved], ["Data errors", (one) => one.errors], ["Wear, %", (one) => one.wear], ["Written, TB", (one) => one.written]]
    .find(([, value]) => value(records[0]) !== null && value(records.at(-1)) > value(records[0])) ?? [];
  if (!name) return make("p", `Nothing has got worse since ${when(Date.parse(records[0].at), true).split(" at ")[0]}.`, "dim");
  const values = records.map(pick);
  const [low, high] = [Math.min(...values), Math.max(...values)];
  const svg = document.createElementNS(SVG, "svg");
  svg.setAttribute("viewBox", "0 0 1000 60");
  svg.setAttribute("preserveAspectRatio", "none");
  const line = document.createElementNS(SVG, "path");
  line.setAttribute("d", records.map(({ at }, i) => `${i ? "L" : "M"}${((Date.parse(at) - Date.parse(records[0].at)) / span) * 1000} ${57 - ((values[i] - low) / Math.max(1e-9, high - low)) * 54}`).join(""));
  svg.append(line);
  const box = make("div", "", "drive-line");
  const digits = (value) => (value < 10 ? value.toFixed(1).replace(/\.0$/, "").replace(".", ",") : count(value));
  box.append(make("span", `${name}: ${digits(low)} → ${digits(high)}`, "dim"), svg);
  return box;
}

function access({ driver, reading, refused }, again) {
  if (reading) return group("Reading the disks", "The system will ask for approval. The reading takes a few seconds.", make("p", "Waiting for the result", "working"));
  const buttons = make("div", "", "actions");
  buttons.append(button("Read all disks", async () => { await send("disks/all", true); again(); }, "main"));
  if (driver.supported && (driver.service === "missing" || driver.outdated)) {
    const link = make("a", driver.service === "missing" ? "Install Blackbox Sensors" : "Update Blackbox Sensors", "button");
    link.href = "#settings/sensors";
    buttons.append(link);
  }
  const box = group("Disks that stay silent", driver.supported ? "SATA disks show their health only to an administrator. One approval is enough, there is no need to run all of Blackbox that way. The Blackbox Sensors service then reads them by itself every few hours." : "On Linux, smartctl from the smartmontools package reads disk health, with administrator approval.", buttons);
  if (refused) box.append(make("p", refused[0].toUpperCase() + refused.slice(1), "alarm"));
  return box;
}

function speed({ speed: test, volumes }, again) {
  volume ||= volumes[0];
  const box = group("Speed", "Measured on a 1 GB file, bypassing the cache. It writes a few gigabytes to the disk and cleans up after itself.");
  if (test.running) {
    const gauge = make("div", "", "gauge");
    const fill = make("i");
    fill.style.transform = `scaleX(${test.percent / 100})`;
    gauge.append(fill);
    box.append(make("p", `${test.phase}, ${test.volume}`, "working"), gauge);
  }
  if (test.failure) box.append(make("p", test.failure, "alarm"));
  if (test.results.length) {
    const most = Math.max(...test.results.map(({ mb }) => mb));
    for (const { name, mb, per, latency } of test.results) {
      const row = make("div", "", "check");
      const line = make("div", "", "bar-line");
      const fill = make("i");
      fill.style.transform = `scaleX(${mb / most})`;
      line.append(fill);
      row.append(make("span", name), line, make("b", `${count(mb)} MB/s`), make("small", per ? `${count(per)} per second, ${count(latency)} µs` : ""));
      box.append(row);
    }
    if (!test.running) box.append(make("p", `${test.volume}, ${when(Date.parse(test.at))}. A full or hot disk and background programs lower the result.`, "dim"));
  }
  const actions = make("div", "", "actions");
  if (test.running) actions.append(button("Stop", async () => { await send("disks/speed", ""); again(); }));
  else {
    if (volumes.length > 1) actions.append(segments("speed-volume", volumes.map((one) => [one, one.replace(/\\$/, "")]), volume, (value) => (volume = value)));
    actions.append(button(test.results.length ? "Measure again" : "Measure", async () => {
      if (!(await confirm(`Measure ${volume}?`, `This takes about ${duration(30_000)}. Close games and downloads, because they lower the result.`, "Measure"))) return;
      await send("disks/speed", volume);
      again();
    }));
  }
  box.append(actions);
  return box;
}
