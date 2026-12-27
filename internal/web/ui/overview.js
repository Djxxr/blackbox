// Overview: a live diagram of the computer. Parts show how hard they work and where something happened.

import { Film, playable, rise } from "./film.js";
import { countIssues, fetchIssues } from "./issues.js";
import { Trace } from "./live.js";
import { animate, enter } from "./motion.js";
import { closePart, openPart, partOpen, renderPart } from "./part.js";
import { warm } from "./look.js";
import { amount, label, warmest } from "./sensors.js";
import { asIs, ask, bytes, count, day, duration, element, exactClock, make, memory, plural, program, share, speed, when } from "./words.js";

const DAY = 86_400_000;
const DAYS = 30;
const WEEK = 7;
const MOST_DOTS = 3;
const POLL_MS = 2000;
const ISSUES_MS = 60_000;
const LARGEST_TEXT = 1.3;
const STAGE = [760, 556];
const SCALES = [0.42, 1.7];
const TOP_PROGRAMS = 5;
const TIGHT = 0.1;
const MOST_SENSORS = 8;
const RAIL = /^\+?12 ?v$/i;
// From the first temperature a part begins to glow, at the second it is at its limit and as orange as an issue.
const HEAT = { cpu: [45, 95], gpu: [45, 87], disk: [42, 70] };
const MOST_FANS = 7;
const ROOMY = 4; // with more fans than this there is no place for numbers
const HINT = "Pick a day to see what happened.";
const PARTS = {
  cpu: { title: "CPU", key: "cpu", by: "cpu", unit: share },
  ram: { title: "RAM", key: "mem", by: "mem", unit: memory },
  gpu: { title: "GPU", key: "gpu" },
  disk: { title: "Disk", key: "disk", by: "disk", unit: speed },
  power: { title: "Power" },
  board: { title: "Motherboard" },
  system: { title: "System and programs" },
};

const machine = element("machine");
const trace = new Trace();
const flows = [...document.querySelectorAll("#wires .flow")];

let timers = [];
let data = null;     // issues from the last 30 days
let hardware = {};
let now = null;
let sensed = { readings: [], source: "" };
let selected = "";
let past = null;     // the chosen day: { start, end, issue }, and the film has its measurements
let rewinding = null; // the newest request to go back, because an earlier answer can come later
const turning = new Set(); // fans that have moved at least once, because an empty header on the board also says 0
let painted = "";    // what is in the panel, so that refreshing doesn't repeat the entrance
let played = "";
const film = new Film({ onStep: renderFilm, onEnd: renderFilm });

/** The address says what is on the field: nothing the diagram, "cpu" one part, and "replay/…" the minute before an issue. */
export async function showOverview(target) {
  const wanted = target in PARTS ? target : "";
  const replay = target.startsWith("replay/") ? target.slice(7) : "";
  if (timers.length) {
    if (past) present();
    show(wanted);
    if (replay) await playIssue(replay);
    return;
  }
  timers = [setInterval(measure, POLL_MS), setInterval(() => !document.hidden && load().catch(() => {}), ISSUES_MS)];
  past = null;
  film.close();
  if (wanted) selected = wanted;
  show(wanted);
  fit();
  const start = trace.start();
  await Promise.all([describeHardware(), load(), measure()]);
  if (!timers.length) return;
  if (!selected) selected = worstPart();
  show(partOpen());
  if (replay) await playIssue(replay);
  await start;
}

/** Without a load or sensors a part has nothing to fill the field with, so it is only described on the right. */
const measured = (part) => Boolean(PARTS[part].key) || part === "system" || sensed.readings.some((reading) => reading.part === part || (part === "power" && reading.kind === "power"));

/** A part on the whole field, or the diagram when there is none. */
function show(part) {
  const other = part !== partOpen();
  if (part) selected = part;
  if (!part) closePart();
  else if (other) openPart(part, PARTS, Object.keys(PARTS).filter(measured), trace);
  element("overview").classList.toggle("close-up", Boolean(part));
  if (other) painted = "";
  fit();
  renderMachine();
  renderPanel();
}

export function hideOverview() {
  film.pause();
  timers.forEach(clearInterval);
  timers = [];
  trace.stop();
}

/** The diagram has a fixed layout, so it fits the window as a whole, text included. */
function fit() {
  const stage = element("stage");
  if (!stage.clientWidth) return;
  const [least, most] = SCALES;
  const scale = Math.min(most, Math.max(least, Math.min(stage.clientWidth / STAGE[0], stage.clientHeight / STAGE[1])));
  machine.style.transform = `scale(${scale})`;
  machine.style.marginLeft = `${Math.max(0, (stage.clientWidth - STAGE[0] * scale) / 2)}px`;
  element("panel").style.zoom = Math.min(LARGEST_TEXT, Math.max(1, scale));
  stage.style.setProperty("--tall", `${STAGE[1] * scale}px`);
}
new ResizeObserver(fit).observe(element("stage"));

async function describeHardware() {
  const { snapshot: { items = [] }, cards } = await ask("state");
  const list = items ?? [];
  const of = (category, key) => list.find((item) => item.category === category && item.key === key)?.value ?? "";
  const card = list.find(({ category, name }) => category === "drivers" && /nvidia|geforce|radeon|intel.*(graphics|arc)/i.test(name));
  const os = list.find(({ category, key }) => category === "system" && (key === "windows" || key === "release"));
  hardware = {
    cpu: of("hardware", "cpu").replace(/\((R|TM)\)|\d+-Core Processor|CPU|@.*$/gi, "").replace(/\s+/g, " ").trim(),
    ram: of("hardware", "ram"),
    gpu: (cards?.[0] ?? card?.name ?? "").replace(/^NVIDIA\s+/i, ""),
    board: of("hardware", "board"),
    bios: of("hardware", "bios"),
    system: os ? `${os.name} ${os.value.split(",")[0]}` : "",
    disk: list.filter(({ category, key }) => category === "hardware" && key.startsWith("disk:")).map(({ value }) => value).join(", "),
  };
}

async function load() {
  data = await fetchIssues(DAYS);
  renderHeadline();
  renderDays();
  renderMachine();
  renderPanel();
}

async function measure() {
  if (document.hidden) return;
  try {
    [now, sensed] = await Promise.all([ask("now"), ask("parts")]);
  } catch {
    return; // the header already says that Blackbox is closed
  }
  if (!now.time) return;
  trace.add(now);
  element("nudge").hidden = now.autostart;
  if (past) return;
  renderMachine();
  renderLive();
}

const issuesOf = (part) => data?.diagnosis.issues.filter((issue) => issue.part === part) ?? [];
const important = ({ weight }) => weight !== "minor";

/** The part with the most important issue of this week, and when all is quiet, simply the CPU. */
function worstPart() {
  const weekAgo = Date.now() - WEEK * DAY;
  return data.diagnosis.issues.find((issue) => important(issue) && issue.times[0] >= weekAgo)?.part ?? "cpu";
}

function choose(part) {
  selected = part;
  renderMachine();
  renderPanel();
}

function renderHeadline() {
  const { ready, blind, off, issues } = data.diagnosis;
  countIssues(data.diagnosis);
  element("overview").classList.toggle("rewound", Boolean(past));
  const weekAgo = Date.now() - WEEK * DAY;
  const of = (weight) => issues.filter((issue) => issue.weight === weight && issue.times[0] >= weekAgo).length;
  element("health").textContent = past
    ? told()
    : off ? "The Event Log is turned off, so crashes aren't visible."
      : blind ? "The Event Log can't be read, so crashes aren't visible."
        : !ready && !issues.length ? "Reading the Event Log"
          : of("serious") ? `${plural(of("serious"), "issue needs", "issues need")} attention`
            : of("notable") ? `Nothing serious. ${plural(of("notable"), "issue", "issues")} worth checking.`
              : "Everything has worked for 7 days.";
  element("present").hidden = !past;
  element("why").hidden = Boolean(past);
}

/** Where in the film we are. The system doesn't know when exactly the power went out, so the end of the recording counts then. */
function told() {
  if (!film.steps.length) return `${when(past.issue.time)}, no measurements`;
  if (film.over) return `${exactClock(film.at)}, the recording breaks off here`;
  const away = Math.abs(film.at - film.data.at);
  if (away < 1000) return when(past.issue.time);
  if (!film.before) return `${exactClock(film.at)}, ${duration(away)} later`;
  return film.data.stopped && film.data.at === film.data.to ? `${exactClock(film.at)}, ${duration(away)} to the end of the recording` : `${exactClock(film.at)}, ${duration(away)} before`;
}

const source = () => (past ? film.step ?? null : now?.time ? now : null);
const senses = () => (past ? film.readings : sensed.readings);

function renderMachine() {
  const over = Boolean(past && film.steps.length && film.over);
  const shown = source();
  const space = data?.volumes[0];
  const readings = senses();
  const degrees = (part) => (warmest(readings, part) ? `${count(warmest(readings, part))}°C` : "");
  const battery = readings.find(({ name }) => name === "Charge");
  const rail = readings.find(({ part, name }) => part === "board" && RAIL.test(name));
  const value = (key, unit = share) => (shown && shown[key] >= 0 ? unit(shown[key]) : "–");
  const texts = {
    cpu: [value("cpu"), [hardware.cpu, degrees("cpu")].filter(Boolean).join(", ")],
    ram: [value("mem"), hardware.ram && `of ${hardware.ram}`],
    gpu: [shown?.gpu >= 0 ? share(shown.gpu) : "", [hardware.gpu, shown?.gpuTemp ? `${shown.gpuTemp}°C` : degrees("gpu"), shown && shown.gpu < 0 ? "no reading" : ""].filter(Boolean).join(", ")],
    // How full the disk was back then isn't recorded, but how busy it was is.
    disk: past ? [value("disk"), "busy"] : [space?.total ? (space.free < 1000 * 1024 ** 3 ? `${count(space.free / 1024 ** 3)} GB` : bytes(space.free)) : "–", space?.total ? "free" : ""],
    board: ["", hardware.board],
    system: ["", hardware.system],
    power: ["", battery ? `Battery ${amount(battery)}` : draw(readings) || (rail ? `+12V: ${amount(rail)}` : "")],
  };
  // In the past only the chosen day counts, and now the last week.
  const [from, to] = past ? [past.start, past.end] : [Date.now() - WEEK * DAY, Infinity];
  for (const node of machine.querySelectorAll(".part")) {
    const { part } = node.dataset;
    const [large, small] = texts[part];
    const fresh = issuesOf(part).filter((issue) => important(issue) && issue.times.some((time) => time >= from && time < to));
    const worst = past ? (past.issue.part === part && !(film.steps.length && film.before) ? past.issue : null) : fresh[0];
    node.href = node.dataset.grow = `#overview/${part}`;
    if (node.querySelector("b")) node.querySelector("b").textContent = large;
    // With parts that aren't measured, what happened matters more than their name.
    node.querySelector("em").textContent = !large && worst ? past ? worst.title : `${worst.title}, ${day(worst.times[0])}` : small ?? "";
    node.classList.toggle("serious", worst?.weight === "serious");
    node.classList.toggle("notable", worst?.weight === "notable");
    node.toggleAttribute("aria-current", part === selected);
    if (part in HEAT) {
      const [cool, hot] = HEAT[part];
      const value = (part === "gpu" && shown?.gpuTemp) || warmest(readings, part);
      node.style.setProperty("--heat", warm() && value ? Math.min(1, Math.max(0, (value - cool) / (hot - cool))).toFixed(2) : 0);
    }
  }
  if (partOpen()) renderPart(partOpen(), partOpen() === "disk" ? [value("disk"), "busy"] : texts[partOpen()], shown, PARTS[partOpen()].key);
  const fans = readings.filter(({ kind, part }) => kind === "fan" && part !== "gpu");
  for (const fan of fans) if (fan.value > 0) turning.add(label(fan));
  renderFans(fans.filter((fan) => turning.has(label(fan))).slice(0, MOST_FANS), over);
  machine.querySelector(".fill i").style.transform = `scaleY(${shown ? shown.mem / 1000 : 0})`;
  machine.classList.toggle("quiet", !shown);
  machine.classList.toggle("dead", over);
  // The higher the load, the faster the data flows. A change of pace doesn't jump, because the animation doesn't start anew.
  const pace = (load) => 0.25 + 3.5 * (Math.max(0, load) / 1000);
  for (const flow of flows) turn(flow, shown && !over ? pace(shown[flow.dataset.by]) : 0);
  // The card's own fan reading comes first: at rest many cards stop their fans, and then this one stands still too.
  const turns = readings.find(({ kind, part }) => kind === "fan" && part === "gpu");
  turn(machine.querySelector(".fan"), !shown || over ? 0 : turns ? spin(turns.value) : pace(shown.gpu));
}

/** Changes the pace without a jump. A fade that is just running on the same element is left alone, or it would freeze. */
const turn = (node, rate) => node.getAnimations().find(({ animationName }) => animationName)?.updatePlaybackRate(rate);

/** How fast a fan on the diagram turns: in proportion to the real one, but slow enough to be seen. */
const spin = (rpm) => rpm / 300;

/** The power the processor and the graphics card draw right now. The power supply itself doesn't say how much it gives. */
function draw(readings) {
  const parts = ["cpu", "gpu"].flatMap((part) => {
    const watts = Math.max(0, ...readings.filter((reading) => reading.kind === "power" && reading.part === part).map(({ value }) => value));
    return watts ? [`${part.toUpperCase()} ${count(watts)} W`] : [];
  });
  return parts.join(", ");
}

/** The fans of the case and the processor, each at its own pace. The elements stay between readings, so nothing jumps. */
function renderFans(fans, stopped) {
  const box = element("case-fans");
  box.classList.toggle("tight", fans.length > ROOMY);
  while (box.children.length > fans.length) box.lastChild.remove();
  while (box.children.length < fans.length) {
    const node = make("a");
    node.href = "#hardware/cooling";
    node.innerHTML = '<svg viewBox="0 0 104 104" aria-hidden="true"><circle cx="52" cy="52" r="48"/><circle cx="52" cy="52" r="11"/><g class="fan"><path d="M52 41C46 28 54 14 68 10"/><path d="M63 52C76 46 90 54 94 68"/><path d="M52 63C58 76 50 90 36 94"/><path d="M41 52C28 58 14 50 10 36"/></g></svg>';
    node.append(make("small"));
    box.append(node);
  }
  fans.forEach((fan, i) => {
    const node = box.children[i];
    node.title = `${label(fan)}: ${amount(fan)}`;
    node.ariaLabel = node.title;
    node.classList.toggle("off", !fan.value);
    node.lastChild.textContent = Math.round(fan.value);
    turn(node.querySelector(".fan"), stopped ? 0 : spin(fan.value));
  });
}

function renderPanel() {
  if (!data || !selected) return;
  const panel = element("panel");
  // While the film runs towards the event, the panel says what was working, and only then what happened.
  const running = Boolean(past && film.steps.length && film.before);
  const list = past?.issue.part === selected ? [past.issue, ...issuesOf(selected).filter(({ id }) => id !== past.issue.id)] : issuesOf(selected);
  const weekAgo = Date.now() - WEEK * DAY;
  const main = running ? undefined : (!past && list.find((issue) => important(issue) && issue.times[0] >= weekAgo)) || list.find(important);
  const key = [selected, main?.id, main?.count, list.length, Boolean(past), running, partOpen(), hardware[selected], senses().some(({ part }) => part === selected)].join();
  if (key === painted) return;
  const changed = painted.split(",")[0] !== selected;
  painted = key;

  const parts = partOpen() ? [] : [make("h2", PARTS[selected].title)];
  if (hardware[selected] && !partOpen()) parts.push(make("p", hardware[selected], "dim"));
  if (main) parts.push(card(main));
  const others = list.filter((issue) => issue !== main);
  if (others.length && !running) {
    const more = make("p", "", "others");
    more.append(...others.slice(0, 3).map((issue) => {
      const link = make("a", issue.title);
      link.href = `#issues/${encodeURIComponent(issue.id)}`;
      return link;
    }));
    parts.push(more);
  }
  parts.push(...(past ? (film.steps.length ? used() : []) : live(!list.length)));
  panel.replaceChildren(...parts);
  if (panel.querySelector("canvas")) trace.attach(PARTS[selected].key, panel.querySelector("canvas"));
  film.follow(PARTS[selected].key);
  renderLive();
  if (changed) {
    panel.scrollTop = 0;
    enter(panel, { x: 16 });
  }
}

function card(issue) {
  const box = make("div", "", `card ${issue.weight}`);
  box.dataset.grow = `#issues/${encodeURIComponent(issue.id)}`;
  const strongest = issue.causes[0];
  const time = issue.time ?? issue.times[0];
  box.append(
    make("p", issue.count > 1 ? `${when(time)}, ${plural(issue.count, "time", "times")} in total` : when(time), "dim"),
    make("h3", issue.title), make("p", issue.meaning),
  );
  const facts = make("dl");
  if (strongest) facts.append(make("dt", { strong: "Strong lead", possible: "Possible cause", weak: "Weak lead" }[strongest.strength]), make("dd", strongest.text));
  if (issue.steps[0]) facts.append(make("dt", "First"), make("dd", issue.steps[0]));
  const more = make("a", "Full explanation", "button main");
  more.href = `#issues/${encodeURIComponent(issue.id)}`;
  const actions = make("p", "", "actions");
  actions.append(more);
  if (!past) offerReplay(issue, actions);
  box.append(facts, actions);
  return box;
}

/** What was working at that moment. */
function used() {
  const front = make("p", "", "dim");
  front.id = "front";
  const parts = [front];
  const box = make("div", "", "now");
  const table = make("ul", "", "users");
  table.id = "users";
  box.append(make("h3", { mem: "RAM", disk: "Disk" }[PARTS[selected].by] ?? "CPU"), table);
  parts.push(box);
  if (senses().some(({ part }) => part === selected)) {
    const box = make("div", "", "now");
    const list = make("ul", "", "users plain");
    list.id = "sensors-now";
    box.append(make("h3", asIs("Sensors")), list);
    parts.push(box);
  }
  return parts;
}

/** The button appears only when there really is something to play. */
export async function offerReplay(issue, place) {
  if (!(await playable(issue))) return;
  const link = make("a", "Replay", "button");
  link.href = `#overview/replay/${encodeURIComponent(issue.id)}`;
  link.title = "Plays the minute before it happened on the diagram";
  place.append(link);
  enter(link);
}

/** The other half of the panel: what this part is doing at the moment. */
function live(alone) {
  const { key, by } = PARTS[selected];
  const parts = [];
  if (key && now?.[key] >= 0 && !partOpen()) {
    const box = make("div", "", "now");
    box.append(make("h3", "Now"), make("canvas"));
    parts.push(box);
  }
  if (by) {
    const table = make("ul", "", "users");
    table.id = "users";
    parts.push(table);
  }
  const readings = sensed.readings.filter(({ part }) => part === selected);
  if ((readings.length && !partOpen()) || (!readings.length && (["cpu", "board"].includes(selected) && now?.system === "windows" && !sensed.source))) {
    const box = make("div", "", "now");
    const list = make("ul", "", "users plain");
    list.id = "sensors-now";
    const more = make("a", readings.length ? "Sensor history" : "Add CPU temperature and voltages");
    more.href = readings.length ? "#hardware/sensors" : "#settings/sensors";
    box.append(make("h3", asIs("Sensors")), list, more);
    parts.push(box);
  }
  if (selected === "disk") parts.push(link("See what takes up the disk", "#optimize/storage"));
  if (selected === "system") parts.push(link("See recent system changes", "#system/changes"));
  if (selected === "board" && hardware.bios) parts.push(make("p", `BIOS ${hardware.bios}`, "dim"));
  if (selected === "power" && alone) parts.push(make("p", "The power supply doesn't report its data. Blackbox only knows about sudden power-offs, and there have been none for 30 days."));
  if (selected === "board" && alone) parts.push(make("p", "The hardware has reported no errors for 30 days."));
  if (selected === "gpu" && now?.gpu < 0) parts.push(make("p", "The system doesn't report load for this card. On Linux, the AMD driver and nvidia-smi from the NVIDIA driver do.", "dim"));
  return parts;
}

function link(text, href) {
  const paragraph = make("p");
  const node = make("a", text);
  node.href = href;
  paragraph.append(node);
  return paragraph;
}

function renderLive() {
  const shown = source();
  if (document.getElementById("front")) document.getElementById("front").replaceChildren(...(shown?.front ? ["On screen: ", make("span", asIs(program(shown.front)[0]))] : []));
  document.getElementById("sensors-now")?.replaceChildren(...senses().filter(({ part }) => part === selected).slice(0, MOST_SENSORS).map((reading) => {
    const row = make("li");
    row.append(make("span", label(reading)), make("b", amount(reading)));
    return row;
  }));
  const users = document.getElementById("users");
  const { by, unit } = PARTS[selected]?.by || !past ? PARTS[selected] ?? {} : PARTS.cpu;
  if (!users || !by || !shown?.procs) return;
  const top = [...shown.procs].sort((a, b) => b[by] - a[by]).slice(0, TOP_PROGRAMS).filter((proc) => proc[by] > 0);
  const most = Math.max(1, ...top.map((proc) => proc[by]));
  users.replaceChildren(...top.map((proc) => {
    const row = make("li");
    const bar = make("i");
    bar.style.transform = `scaleX(${proc[by] / most})`;
    row.append(make("span", program(proc.name)[0]), make("b", unit(proc[by])), bar);
    return row;
  }));
  if (selected === "disk" && !past) {
    users.prepend(...data.volumes.map(({ name, free, total }) => {
      const row = make("li");
      const bar = make("i");
      bar.style.transform = `scaleX(${1 - free / total})`;
      row.append(make("span", free < total * TIGHT ? `${name}, ${bytes(free)} free, which is low` : `${name}, ${bytes(free)} free`), make("b", `${count((1 - free / total) * 100)}%`), bar);
      return row;
    }));
  }
}

/** A bar of 30 days. Minor things happen almost every day and would hide the rest, so they aren't here. */
function renderDays() {
  const issues = data.diagnosis.issues.filter(important);
  const state = issues.map(({ id, count: size }) => id + size).join() + (past?.start ?? "");
  const fresh = !played;
  if (state === played) return;
  played = state;
  const today = new Date().setHours(0, 0, 0, 0);
  tell("");
  element("days").replaceChildren(...Array.from({ length: DAYS }, (_, i) => {
    const start = new Date(today);
    start.setDate(start.getDate() - (DAYS - 1 - i)); // because of clock changes a day doesn't always have 24 hours
    const end = new Date(start);
    end.setDate(end.getDate() + 1);
    const [from, to] = [start.getTime(), end.getTime()];
    const inside = (time) => time >= from && time < to;
    const here = issues.filter(({ times }) => times.some(inside));
    const column = make("button", "", here.length ? "" : "calm");
    column.type = "button";
    column.disabled = !here.length;
    column.setAttribute("aria-pressed", past?.start === from);
    column.setAttribute("aria-label", `${day(from)}: ${here.map(({ title }) => title).join(", ") || "quiet"}`);
    const dots = make("span", "", "dots");
    dots.append(...here.slice(0, MOST_DOTS).reverse().map(({ weight }) => make("i", "", `dot ${weight}`)));
    const label = i === DAYS - 1 ? "today" : start.getDate() === 1 || i === 0 ? day(from).replace(/^(\d+\S*?\s\S{3}).*/, "$1") : String(start.getDate());
    column.append(dots, make("small", label));
    for (const name of ["pointerenter", "focus"]) column.addEventListener(name, () => tell(column.ariaLabel));
    for (const name of ["pointerleave", "blur"]) column.addEventListener(name, () => tell(""));
    column.addEventListener("click", () => rewind([from, to], { ...here[0], time: here[0].times.find(inside) }));
    if (fresh) {
      for (const [n, dot] of [...dots.children].reverse().entries()) {
        animate(dot, [{ opacity: 0, transform: "translateY(-30px)" }, { opacity: 1, transform: "none" }], { delay: 150 + i * 14 + n * 70, duration: 420 });
      }
    }
    return column;
  }));
}

function tell(caption) {
  element("that-day").textContent = caption || HINT;
  element("that-day").classList.toggle("told", Boolean(caption));
}

/** Takes the diagram back to the day when something happened, with the minute recorded before that moment, if there is one. */
async function rewind([start, end], issue, play = false) {
  const until = issue.time === issue.times[0] ? issue.until : issue.time;
  const next = { start, end, issue };
  const opened = !past;
  rewinding = next;
  if (!(await film.load({ time: issue.time, until })) || rewinding !== next) return;
  past = next;
  selected = issue.part;
  if (partOpen()) {
    history.replaceState(history.state, "", "#overview");
    show("");
  }
  renderDays();
  renderFilm();
  if (opened && film.steps.length) rise();
  if (play) film.play();
}

/** Straight from an issue: its newest time, and it plays by itself. */
async function playIssue(id) {
  const issue = data?.diagnosis.issues.find((one) => one.id === id);
  if (!issue) return;
  const start = new Date(issue.times[0]).setHours(0, 0, 0, 0);
  const end = new Date(start);
  end.setDate(end.getDate() + 1);
  await rewind([start, end.getTime()], { ...issue, time: issue.times[0] }, true);
}

/** Called with every new sample of the film, and also when it starts, stops or is dragged. */
function renderFilm() {
  if (!past || !data) return;
  renderHeadline();
  renderMachine();
  renderPanel();
  renderLive();
}

function present() {
  rewinding = null;
  past = null;
  film.close();
  if (location.hash.startsWith("#overview/replay")) history.replaceState(history.state, "", "#overview");
  renderHeadline();
  renderDays();
  renderMachine();
  renderPanel();
}

element("present").addEventListener("click", present);
element("part-close").addEventListener("click", () => (location.hash = "#overview"));
element("switch").addEventListener("click", (event) => {
  const link = event.target.closest("a");
  if (!link) return;
  event.preventDefault(); // going between parts isn't a separate step in the history, so Back returns to the diagram
  history.replaceState(history.state, "", link.hash);
  dispatchEvent(new Event("hashchange"));
});
addEventListener("keydown", (event) => {
  if (event.key !== "Escape" || document.querySelector("dialog[open]") || element("overview").hidden) return;
  if (past) present();
  else if (partOpen()) element("part-close").click();
});
machine.addEventListener("click", (event) => {
  const node = event.target.closest(".part");
  if (!node || (!past && measured(node.dataset.part))) return; // in the past a part only says what it was doing
  event.preventDefault();
  choose(node.dataset.part);
});
