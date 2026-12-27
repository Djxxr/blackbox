// Cooling: fans and the pump. The service controls and looks after safety, the window shows and gathers decisions.
// Changes in curves wait for "Apply", so that just dragging a point doesn't change anything.

import { Airflow } from "./airflow.js";
import { bar } from "./apps.js";
import { Curve, leastOf, readCurve, weekChart } from "./curve.js";
import { asIs, ask, button, choice, confirm, count, element, group, make, plural, segments, send, toggle } from "./words.js";

const POLL_MS = 1000;
const PREVIEW_MS = 450;
const TRAIL_KEPT = 100;
const TRAIL_EVERY = 3000;
const PROFILES = [["silent", "Silent"], ["normal", asIs("Normal")], ["gaming", "Gaming"]];
const TITLES = Object.fromEntries(PROFILES);
const ROLES = [["intake", "Intake"], ["exhaust", "Exhaust"], ["cpu", "CPU"], ["gpu", "GPU"], ["pump", "Pump"], ["other", "I don't know"]];
const SOURCES = { cpu: "CPU", gpu: "GPU" };
const PHASES = { finding: "Searching", calibrating: "Measuring" };

let polling = 0;
let waiting = 0;
let page = null; // everything that belongs to the open view
let memory = { fan: "", profile: "", simple: true, other: "" }; // choices that survive changing the tab

export function hideCooling() {
  clearTimeout(polling);
  clearTimeout(waiting);
  page?.map.close();
  page?.head.remove();
  page = null;
}

const copy = (value) => structuredClone(value);
const sameConfig = (a, b) => JSON.stringify(a) === JSON.stringify(b);

/** A curve from one slider. Usual in the service computes the same numbers. */
export function usual(role, calm) {
  if (role === "pump") return [{ t: 30, p: 70 + Math.round(15 * calm) }, { t: 60, p: 80 + Math.round(15 * calm) }, { t: 75, p: 100 }];
  const least = role === "gpu" ? 30 + 15 * calm : 25 + 20 * calm;
  const from = 48 - 14 * calm;
  return [[from, least], [from + 16, least + 15 + 5 * calm], [from + 28, least + 32 + 8 * calm], [88 - 8 * calm, 100]].map(([t, p]) => ({ t: Math.round(t), p: Math.round(p) }));
}

/** Looks for a slider position that would give this curve. Null when someone changed it by hand. */
function calmOf(role, curve) {
  for (let i = 0; i <= 20; i++) if (sameConfig(usual(role, i / 20), curve)) return i;
  return null;
}

export async function cooling(show, alive) {
  hideCooling();
  const view = await ask("cooling");
  if (!alive()) return;
  if (!view.state) return absent(show, alive, view);
  build(show, alive, view);
}

/* Before the service exists */

async function absent(show, alive, view) {
  const again = () => alive() && cooling(show, alive);
  if (view.step) {
    show("Preparing fan control", make("p", view.step, "working"));
    polling = setTimeout(() => again()?.catch?.(() => {}), POLL_MS);
    return;
  }
  const { rivals, guards } = await ask("cooling/neighbours").catch(() => ({ rivals: [], guards: [] }));
  if (!alive()) return;
  const parts = [];
  if (view.failure || view.problem) parts.push(make("p", view.failure || view.problem, "alarm"));
  const intro = group("How it works", "");
  const list = make("ul", "", "known");
  for (const text of [
    "You draw a curve: which speed at which temperature. Speed changes smoothly, and short temperature spikes don't move it.",
    "If it gets hot or a sensor disappears, the fans go to 100%. The pump never drops below 70% and can't stop.",
    "On an error, sleep or exit, the BIOS takes over the speed again. A separate process makes sure of that, even if the control itself hangs.",
    "Blackbox only controls boards it positively recognizes. On all others it just shows the speeds.",
  ]) list.append(make("li", text));
  intro.append(list);
  parts.push(intro);
  const warnings = [];
  if (rivals.length) warnings.push(`${rivals.join(", ")} can also change fan speed. Keep only one such program, because two will fight each other.`);
  if (guards.length) warnings.push(`${guards.join(" and ")} is running. This anti-cheat may keep you out of the game while the PawnIO hardware driver is active.`);
  if (warnings.length) {
    const box = group("On this computer", "");
    box.append(...warnings.map((text) => make("p", text, "unknown")));
    parts.push(box);
  }
  const start = button(view.service === "missing" ? "Identify fans" : "Start again", async () => {
    await send("cooling/service", "install");
    again();
  }, "main");
  const last = group("Start", "The Blackbox Cooling service will be installed, and the system will ask for approval. At first it only reads. It changes speeds only after you click Enable.", start);
  if (view.service !== "missing") last.append(" ", button("Remove service", async () => { await send("cooling/service", "remove"); again(); }));
  parts.push(last);
  show("The BIOS controls the fans", ...parts);
}

/* The whole screen */

function build(show, alive, view) {
  const { state } = view;
  page = {
    show, alive, view, state,
    draft: copy(state.config),
    saved: copy(state.config),
    undo: [], redo: [],
    trail: [], traced: 0,
    previews: null,
  };
  if (!state.config.fans.some(({ id }) => id === memory.fan)) memory.fan = state.config.fans.find(({ id }) => liveOf(id)?.rpm > 0)?.id ?? state.config.fans[0]?.id ?? "";
  if (!memory.profile) memory.profile = state.config.profile;
  page.map = new Airflow(choose);
  page.curve = new Curve(draw);
  page.curve.picked = numbers;
  Object.assign(page, { head: make("div", "", "cooling-head"), note: make("div", "", "cooling-note"), fan: make("div", "", "cooling-fan"), tools: make("div", "", "cooling-tools"), side: make("div", "", "cooling-numbers"), result: make("div", "", "cooling-result"), save: bar(), more: make("div", "", "cooling-more") });
  const editor = make("div", "", "cooling-editor");
  editor.append(page.tools, page.curve.node, page.side);
  const whole = make("div", "", "cooling");
  whole.append(page.note, page.map.node, page.fan, editor, page.result, page.save, page.more);
  page.whole = whole;
  // Loading the trail may take a while, and the screen doesn't have to wait for it.
  ask("cooling/trail").then((trail) => {
    if (!page) return;
    page.trail = trail;
    lively();
  }).catch(() => {});
  element("advice").after(page.head);
  render();
  preview();
  polling = setTimeout(poll, POLL_MS);
}

const liveOf = (id) => page.state.live.find((one) => one.id === id);
const fanOf = (config, id = memory.fan) => config.fans.find((fan) => fan.id === id);
const degreesOf = (fan, temperatures) => {
  const values = fan.sources.map((id) => temperatures[id]);
  if (!values.length || values.some((value) => value === undefined)) return null;
  const hottest = Math.max(...values);
  return fan.mix === "mean" && hottest < 80 ? values.reduce((sum, value) => sum + value, 0) / values.length : hottest;
};

async function poll() {
  if (!page?.alive()) return;
  if (!document.hidden) {
    const view = await ask("cooling").catch(() => null);
    if (!page?.alive()) return;
    if (view && !view.state) return cooling(page.show, page.alive);
    if (view) accept(view);
  }
  polling = setTimeout(poll, POLL_MS);
}

/** A new state from the service. It doesn't overwrite a person's draft unless nothing was changed in it. */
function accept(view) {
  const before = page.state;
  page.view = view;
  page.state = view.state;
  const now = Date.now();
  if (now - page.traced >= TRAIL_EVERY) {
    page.traced = now;
    page.trail.push({ temperatures: view.state.temperatures, duty: Object.fromEntries(view.state.live.filter(({ duty }) => duty >= 0).map(({ id, duty }) => [id, duty])) });
    if (page.trail.length > TRAIL_KEPT) page.trail.shift();
  }
  const clean = sameConfig(page.draft, page.saved);
  if (!sameConfig(view.state.config, page.saved)) {
    page.saved = copy(view.state.config);
    if (clean) {
      page.draft = copy(view.state.config);
      page.previews = null; // after measuring, RPM can be given too, not only percent
      preview();
      return render();
    }
    for (const fan of page.draft.fans) fan.calibration = fanOf(page.saved, fan.id)?.calibration ?? null; // the measurement comes from the service
    page.draft.on = page.saved.on;
  }
  const changed = before.phase !== view.state.phase || before.problem !== view.state.problem || before.profile !== view.state.profile || !sameConfig(before.job, view.state.job) || view.step !== page.step;
  page.step = view.step;
  if (changed) render(); else lively();
}

async function act(path, body) {
  const state = await send(path, body);
  if (page) accept({ ...page.view, state });
}

function choose(id) {
  memory.fan = id;
  page.undo.length = page.redo.length = 0;
  page.previews = null;
  render();
  preview();
}

/* Drawing */

function render() {
  const { state, draft } = page;
  header();
  notes();
  lively();
  fanPanel();
  tools();
  numbers();
  results();
  saving();
  extras();
  const hottest = Math.max(...["cpu", "gpu"].map((id) => state.temperatures[id] ?? -1));
  const turning = state.live.filter(({ rpm }) => rpm > 0).length;
  const title = state.phase === "halted" ? "The BIOS controls the fans because something went wrong"
    : state.phase === "asleep" ? "The computer is waking up"
    : state.phase === "watching" ? "The BIOS controls the fans"
    : state.job ? `${PHASES[state.phase]}: ${asIs(fanOf(draft, state.job.fan)?.name ?? "")}`
    : hottest >= 90 ? "It's hot, so everything is at full speed"
    : `${TITLES[state.profile]}${state.game ? ` for ${state.game.replace(/\.exe$/i, "")}` : ""}, ${plural(turning, "fan", "fans")} spinning`;
  if (page.whole.isConnected) element("advice").textContent = title;
  else page.show(title, page.whole);
}

/** What changes every second. */
function lively() {
  const { state, draft, map, curve } = page;
  map.update(draft.fans.map((fan) => {
    const live = liveOf(fan.id) ?? {};
    return { ...fan, rpm: live.rpm ?? 0, turns: live.turns, duty: live.duty ?? -1, chosen: fan.id === memory.fan, problem: live.problem, found: state.job?.fan === fan.id };
  }).filter((fan) => fan.rpm > 0 || !fan.turns || fan.on || fan.chosen || fan.role !== "other"), state.temperatures);
  const fan = fanOf(draft);
  if (!fan) return;
  const live = liveOf(fan.id);
  const degrees = degreesOf(fan, state.temperatures);
  const speed = live?.duty >= 0 ? live.duty : null;
  // When the BIOS is in control, its speed can't be seen. The dot then stands on the curve and says what would happen after enabling.
  curve.live(degrees === null ? null : [degrees, speed ?? Math.max(leastOf(fan), readCurve(fan.curves[memory.profile], degrees))],
    page.trail.map(({ temperatures, duty }) => [degreesOf(fan, temperatures), duty[fan.id]]).filter(([t, p]) => t !== null && p !== undefined));
  const line = page.fan.querySelector(".cooling-live");
  if (line) line.textContent = reading(fan, live, degrees, speed);
}

function reading(fan, live, degrees, speed) {
  const parts = [];
  if (live?.turns) parts.push(live.rpm ? `${count(live.rpm)} RPM` : "stopped or empty header");
  if (speed !== null) parts.push(`${count(speed)}%`);
  if (degrees !== null) parts.push(`${fan.sources.length > 1 ? (fan.mix === "mean" ? "average " : "hottest ") : ""}${count(degrees)}°C`);
  return parts.join(", ") || "no reading";
}

function header() {
  const { state, draft } = page;
  const profiles = segments("cooling-profile", PROFILES, memory.profile, (value) => {
    memory.profile = value;
    page.undo.length = page.redo.length = 0;
    page.previews = null;
    if (sameConfig(page.draft, page.saved) && draft.on) {
      page.draft.profile = value; // choosing a profile works right away, because its curves have already been approved
      act("cooling/config", page.draft).catch(problem);
    } else page.draft.profile = value;
    render();
    preview();
  });
  const words = make("span", state.config.on ? `${TITLES[state.profile]} is active` : "You can draw curves before turning it on", "dim");
  const on = state.config.on && state.phase !== "halted";
  const power = button(on ? "Hand back to the BIOS" : state.phase === "halted" ? "Try again" : "Enable", async () => {
    if (on) return act("cooling/config", { ...page.saved, on: false });
    if (!(await consent())) return;
    const config = copy(page.draft);
    config.on = true;
    if (!config.fans.some((fan) => fan.on)) for (const fan of config.fans) fan.on = fan.sources.every((id) => state.temperatures[id] !== undefined) && (liveOf(fan.id)?.rpm > 0 || !liveOf(fan.id)?.turns);
    await act("cooling/config", config);
    page.draft = copy(page.saved);
    render();
  }, on ? "" : "main");
  page.head.replaceChildren(profiles, words, power);
}

async function consent() {
  const { rivals, guards } = await ask("cooling/neighbours").catch(() => ({ rivals: [], guards: [] }));
  const pumps = page.draft.fans.filter(({ role }) => role === "pump").map(({ name }) => name);
  const { untested } = page.state;
  const sure = await confirm(untested ? "Try fan control on this board?" : "Turn on fan control?", [
    untested ? "Blackbox knows this sensor chip, but nobody has confirmed control on a board like yours yet. The protection works as usual: a separate process watches, and heat means full speed. Stay at the computer for the first few minutes." : "",
    pumps.length ? `Marked as a pump: ${pumps.join(", ")}. If the pump is somewhere else, fix that first.` : "No header is marked as a pump. If you have liquid cooling, point out the pump first.",
    rivals.length ? `Close first: ${rivals.join(", ")}.` : "",
    guards.length ? `${guards.join(" and ")} may object to this.` : "",
    "If anything goes wrong, control goes back to the BIOS, and after a restart everything is as it was.",
  ].filter(Boolean).join(" "), untested ? "Try it" : "Enable");
  if (sure && untested) page.draft.trial = true;
  return sure;
}

function problem(error) {
  page?.note.replaceChildren(make("p", error.message, "alarm"));
}

function notes() {
  const { state, view } = page;
  const list = [];
  if (view.step) list.push(make("p", view.step, "working"));
  if (view.failure) list.push(make("p", view.failure, "alarm"));
  if (state.problem) list.push(make("p", state.problem, state.phase === "halted" ? "alarm" : "dim"));
  if (view.outdated && !view.step) {
    const row = make("p", "The service comes from a different Blackbox version. ");
    row.append(button("Update it", () => send("cooling/service", "install")));
    list.push(row);
  }
  page.note.replaceChildren(...list);
}

/* The chosen fan */

const change = (what) => {
  const fan = fanOf(page.draft);
  what(fan);
  page.previews = null;
  render();
  preview();
};

function fanPanel() {
  const { draft, state } = page;
  const fan = fanOf(draft);
  if (!fan) return page.fan.replaceChildren(make("p", "There is no fan here that could be controlled."));
  const live = liveOf(fan.id);
  const name = make("input");
  Object.assign(name, { type: "text", value: fan.name, maxLength: 40, ariaLabel: "Fan name", spellcheck: false });
  name.addEventListener("change", () => change((one) => (one.name = name.value.trim() || one.name)));
  const words = make("div");
  words.append(name, make("p", "", "cooling-live"));
  if (live?.problem) words.append(make("p", live.problem, "alarm"));
  const running = state.job?.fan === fan.id;
  const find = button(running && state.job.phase === "finding" ? "Changing speed" : "Find", () => act("cooling/act", { do: "find", fan: fan.id }));
  const measure = button(running && state.job.phase === "calibrating" ? `Measuring, ${state.job.percent}%` : "Measure", async () => {
    const text = fan.role === "pump" ? "The pump will only go down to 70%. This takes about half a minute."
      : "The fan will slow down step by step, may stop for a moment, then start again. This takes about two minutes. If it gets warm, the measurement stops by itself.";
    if (await confirm(`Measure ${asIs(fan.name)}?`, text, "Measure")) await act("cooling/act", { do: "calibrate", fan: fan.id });
  });
  find.disabled = measure.disabled = Boolean(state.job) || !state.config.on || state.phase === "halted" || !sameConfig(page.draft, page.saved);
  const off = state.config.on ? "" : " Turn on fan control first.";
  find.title = `Changes the speed for a moment so you can see and hear which one it is.${off}`;
  measure.title = `Checks the real speeds and at what percentage the fan stalls.${off}`;
  const actions = make("div", "", "buttons");
  actions.append(...(state.job?.phase === "calibrating" ? [measure] : state.job ? [find] : [find, measure]));
  if (state.job) actions.append(button("Stop", () => act("cooling/act", { do: "cancel" })));
  const role = segments("cooling-role", ROLES, fan.role, (value) => change((one) => {
    const plain = PROFILES.every(([id], i) => sameConfig(one.curves[id], usual(one.role, i / 2)));
    if (value === "pump" || value === "cpu") one.mayStop = false;
    one.role = value;
    if (plain) PROFILES.forEach(([id], i) => (one.curves[id] = usual(value, i / 2)));
    if (value === "gpu" && page.state.temperatures.gpu !== undefined) one.sources = ["gpu"];
  }));
  page.fan.replaceChildren(words, role, actions);
  lively();
}

function tools() {
  const fan = fanOf(page.draft);
  if (!fan) return page.tools.replaceChildren();
  const calm = calmOf(fan.role, fan.curves[memory.profile]);
  if (calm === null) memory.simple = false;
  const mode = segments("cooling-mode", [[true, "Slider"], [false, "Curve"]], memory.simple, (value) => {
    memory.simple = value;
    if (value && calm === null) return change((one) => { remember(); one.curves[memory.profile] = usual(one.role, PROFILES.findIndex(([id]) => id === memory.profile) / 2); });
    render();
  });
  const parts = [mode];
  if (memory.simple) {
    const slider = make("input");
    Object.assign(slider, { type: "range", min: 0, max: 20, step: 1, value: calm ?? 10, ariaLabel: "From quiet to cool" });
    let started = false;
    slider.addEventListener("input", () => {
      if (!started) remember();
      started = true;
      fanOf(page.draft).curves[memory.profile] = usual(fan.role, slider.value / 20);
      paint();
    });
    slider.addEventListener("change", () => { started = false; });
    const row = make("div", "", "calmness");
    row.append(make("span", "Quieter"), slider, make("span", "Cooler"));
    parts.push(row);
  } else {
    const back = button("Undo", () => step(page.undo, page.redo));
    const again = button("Redo", () => step(page.redo, page.undo));
    back.disabled = !page.undo.length;
    again.disabled = !page.redo.length;
    back.title = "Ctrl+Z";
    again.title = "Ctrl+Y";
    const pair = make("div", "", "buttons");
    pair.append(back, again);
    parts.push(pair);
  }
  const others = PROFILES.filter(([id]) => id !== memory.profile);
  const compared = make("select");
  compared.ariaLabel = "Compare with";
  for (const [value, title] of [["", "Compare with the current one"], ...others.map(([id, name]) => [id, `Compare with ${name}`])]) {
    const option = make("option", title);
    option.value = value;
    compared.append(option);
  }
  compared.value = others.some(([id]) => id === memory.other) ? memory.other : "";
  compared.addEventListener("change", () => {
    memory.other = compared.value;
    page.previews = null;
    paint();
  });
  parts.push(compared);
  page.tools.replaceChildren(...parts);
  curves();
}

/** A second curve for comparison: another profile, or the one in use now. */
function rival() {
  const id = PROFILES.some(([one]) => one === memory.other && one !== memory.profile) ? memory.other : "";
  const fan = id ? fanOf(page.draft) : fanOf(page.saved);
  return { fan, profile: id || memory.profile, name: id ? TITLES[id] : "Current", same: !id && sameConfig(fan, fanOf(page.draft)) };
}

function curves() {
  const fan = fanOf(page.draft);
  const other = rival();
  page.curve.show({ points: fan.curves[memory.profile], fan, other: other.same ? null : other.fan.curves[other.profile], locked: memory.simple, now: page.curve.data?.now ?? null, trail: page.curve.data?.trail ?? [] });
  lively();
}

/** A quick refresh while dragging. */
function paint() {
  curves();
  numbers();
  saving();
  preview();
}

const remember = () => {
  page.undo.push(copy(fanOf(page.draft).curves[memory.profile]));
  if (page.undo.length > 60) page.undo.shift();
  page.redo.length = 0;
};

let dragging = false;
function draw(points, done) {
  const fan = fanOf(page.draft);
  if (!dragging && !sameConfig(points, fan.curves[memory.profile])) remember();
  dragging = !done;
  fan.curves[memory.profile] = points;
  paint();
  if (done) tools();
}

function step(from, to) {
  const before = from.pop();
  if (!before) return;
  const fan = fanOf(page.draft);
  to.push(copy(fan.curves[memory.profile]));
  fan.curves[memory.profile] = before;
  tools();
  paint();
}

addEventListener("keydown", (event) => {
  if (!page || !(event.ctrlKey || event.metaKey) || event.target.matches?.("input:not([type=range])")) return;
  const key = event.key.toLowerCase();
  if (key === "z" && !event.shiftKey) step(page.undo, page.redo);
  else if (key === "y" || key === "z") step(page.redo, page.undo);
  else return;
  event.preventDefault();
});

/** Exact numbers for the chosen point. */
function numbers() {
  const fan = fanOf(page.draft);
  if (!fan || memory.simple) return page.side.replaceChildren();
  const points = fan.curves[memory.profile];
  const i = Math.min(page.curve.chosen, points.length - 1);
  if (page.side.contains(document.activeElement) && document.activeElement.type === "number") return;
  const field = (label, value, unit, set) => {
    const row = make("label");
    const input = make("input");
    Object.assign(input, { type: "number", value, min: 0, max: unit === "%" ? 100 : 110 });
    input.addEventListener("change", () => {
      if (input.value !== "") set(Number(input.value));
      input.blur();
      numbers();
    });
    row.append(label, input, unit);
    return row;
  };
  const add = button("Add", async () => {
    const next = points[i + 1];
    page.curve.insert(Math.round(next ? (points[i].t + next.t) / 2 : Math.min(100, points[i].t + 5)));
  });
  add.title = "A new point after the selected one. You can also double-click the chart.";
  add.disabled = points.length >= 12;
  const remove = button("Delete", async () => page.curve.remove(i));
  remove.disabled = points.length <= 2;
  const speed = fan.calibration ? make("span", `about ${count(estimate(fan.calibration, points[i].p))} RPM`, "dim") : "";
  page.side.replaceChildren(make("span", `Point ${i + 1} of ${points.length}`, "dim"), field("Temperature", points[i].t, "°C", (t) => page.curve.move(i, t, points[i].p, true)),
    field("Speed", points[i].p, "%", (p) => page.curve.move(i, points[i].t, p, true)), speed, add, remove);
}

function estimate({ steps }, percent) {
  const i = steps.findIndex(({ p }) => percent <= p);
  if (i === 0) return steps[0].rpm;
  if (i < 0) return steps.at(-1).rpm;
  const [a, b] = [steps[i - 1], steps[i]];
  return a.rpm + ((b.rpm - a.rpm) * (percent - a.p)) / (b.p - a.p);
}

/* Preview on recordings */

function preview() {
  clearTimeout(waiting);
  waiting = setTimeout(async () => {
    if (!page) return;
    const fan = copy(fanOf(page.draft));
    if (!fan) return;
    const other = rival();
    const asked = `${JSON.stringify(fan)}${other.profile}${other.same}`;
    page.asked = asked;
    const [mine, theirs] = await Promise.all([
      send("cooling/preview", { fan, profiles: [memory.profile] }),
      other.same ? null : send("cooling/preview", { fan: other.fan, profiles: [other.profile] }),
    ]).catch(() => []);
    if (!page || page.asked !== asked || !mine) return;
    page.previews = { mine: mine[0], theirs: theirs?.[0], name: other.name };
    results();
  }, PREVIEW_MS);
}

const often = (changes) => (changes < 0.1 ? "almost never" : changes < 1 ? `once every ${count(1 / changes)} h` : count(changes) === "1" ? "once an hour" : `${count(changes)} times an hour`);

function results() {
  const { previews } = page;
  if (!previews) return;
  const { mine, theirs, name } = previews;
  if (mine.hours < 0.2) {
    page.result.replaceChildren(make("p", "Not enough recorded temperatures for these sensors to work out a preview. The forecast appears here after a few hours of use.", "dim"));
    return;
  }
  const fan = fanOf(page.draft);
  const speed = (one) => (fan.calibration ? `${count(one.rpm)} RPM` : `${count(one.average)}%`);
  const rows = [
    ["Average speed", speed], ["Audible change", ({ changes }) => often(changes)], ["Fastest", ({ most }) => `${count(most)}%`],
    ["At full speed", ({ full, hours }) => (full < 1 ? "not at all" : `${full < 100 ? `${count(full)} min` : `${count(full / 60)} h`} of ${count(hours)}${full < 100 ? " h" : ""}`)],
  ];
  if (mine.stopped > 0 || theirs?.stopped > 0) rows.push(["Stopped", ({ stopped }) => `${count(stopped * 100)}% of the time`]);
  const table = make("table");
  const head = make("tr");
  head.append(make("th"), make("th", "This curve", "mine"));
  if (theirs) head.append(make("th", name, "theirs"));
  table.append(head);
  for (const [title, say] of rows) {
    const row = make("tr");
    row.append(make("td", title), make("td", say(mine)));
    if (theirs) row.append(make("td", say(theirs)));
    table.append(row);
  }
  const words = make("div");
  words.append(make("h3", "If it had been active this week"), make("p", `Based on ${count(mine.hours)} h of recorded temperatures. The curve itself would also change the temperatures, so this is an approximation.`, "dim"));
  const chart = make("div", "", "week-box");
  chart.append(weekChart([...(theirs ? [{ line: theirs.line, name: "theirs" }] : []), { line: mine.line, name: "mine" }]), make("span", "100%"), make("span", "0%"));
  page.result.replaceChildren(words, table, chart);
}

/* Saving */

function saving() {
  const { draft, saved, save } = page;
  const dirty = !sameConfig(draft, saved);
  save.hidden = !dirty;
  if (!dirty) return save.replaceChildren();
  save.replaceChildren(make("span", saved.on ? "The changes aren't active yet" : "The changes aren't saved"), button("Discard", async () => {
    page.draft = copy(page.saved);
    page.undo.length = page.redo.length = 0;
    render();
    preview();
  }), button(saved.on ? "Apply" : "Save", async () => {
    await act("cooling/config", draft);
    page.draft = copy(page.saved);
    page.undo.length = page.redo.length = 0;
    render();
    preview();
  }, "main"));
}

/* Needed less often */

function extras() {
  const { draft, state, more } = page;
  const fan = fanOf(draft);
  if (!fan) return more.replaceChildren();
  if (more.contains(document.activeElement) && document.activeElement.matches("input[type=text], select")) return;
  const open = new Set([...more.querySelectorAll("details[open]")].map(({ dataset }) => dataset.name));
  const box = (name, title, ...rows) => {
    const node = make("details");
    node.dataset.name = name;
    node.open = open.has(name);
    node.append(make("summary", title), ...rows);
    return node;
  };
  const sensors = Object.entries(state.temperatures).map(([id, value]) => toggle(SOURCES[id] ?? id.replace("board/", ""), `${count(value)}°C`, fan.sources.includes(id), async (on) => {
    if (!on && fan.sources.length === 1) throw new Error("A curve needs at least one sensor.");
    change((one) => (one.sources = on ? [...one.sources, id] : one.sources.filter((source) => source !== id)));
  }));
  const parts = [box("sources", `Sensors: ${fan.sources.map((id) => SOURCES[id] ?? id.replace("board/", "")).join(", ")}`, ...sensors,
    choice("Several sensors", "Above 80°C the hottest one always counts.", "cooling-mix", [["max", "Hottest"], ["mean", "Average"]], fan.mix, (value) => change((one) => (one.mix = value))))];
  const rules = [toggle("Control this fan", "Turning it off leaves the fan to the BIOS.", fan.on, async (on) => change((one) => (one.on = on)))];
  if (fan.role !== "cpu" && fan.role !== "pump") rules.push(toggle("It may stop", fan.calibration ? "When the curve asks for less than the fan needs to start." : "Measure it first, so we know at what percentage it starts.", fan.mayStop, async (on) => {
    if (on && !fan.calibration) throw new Error("Measure this fan first.");
    change((one) => (one.mayStop = on));
  }));
  parts.push(box("rules", `Rules for: ${asIs(fan.name)}`, ...rules));
  if (fan.calibration) {
    const { start, stall, most, steps } = fan.calibration;
    const table = make("table");
    table.append(...[["Fastest", `${count(most)} RPM`], ["Slowest without stopping", `${count(steps[0].rpm)} RPM at ${steps[0].p}%`], ["Stalls at", stall ? `${stall}%` : "never stops"], ["Starts at", stall ? `${start}%, with a margin` : "nothing to measure"]].map(([title, value]) => {
      const row = make("tr");
      row.append(make("td", title), make("td", value));
      return row;
    }));
    parts.push(box("measured", "Measurement result", table));
  }
  parts.push(box("games", `Profile in games${Object.keys(draft.games).length ? `: ${Object.keys(draft.games).length}` : ""}`, ...games(draft)));
  parts.push(box("service", "Service and safeguards", serviceFacts(state), button("Remove the Blackbox Cooling service", async () => {
    if (!(await confirm("Remove fan control?", "The fans go back to the BIOS and the curves will be deleted.", "Delete"))) return;
    await send("cooling/service", "remove");
  })));
  more.replaceChildren(...parts);
}

function games(draft) {
  const rows = Object.entries(draft.games).map(([name, profile]) => {
    const row = make("div", "", "toggle");
    const side = make("span", "", "buttons");
    side.append(segments(`game-${name}`, PROFILES, profile, (value) => { draft.games[name] = value; saving(); }), button("Delete", async () => { delete draft.games[name]; render(); }));
    row.append(make("span", name), side);
    return row;
  });
  const field = make("input");
  Object.assign(field, { type: "text", placeholder: "Game file, e.g. cs2.exe", ariaLabel: "Game file", autocomplete: "off", spellcheck: false });
  field.setAttribute("list", "cooling-games");
  const known = make("datalist");
  known.id = "cooling-games";
  field.addEventListener("focus", async () => {
    if (known.childElementCount) return;
    const { games: played } = await ask("boost").catch(() => ({ games: [] }));
    known.append(...(played ?? []).map((name) => Object.assign(make("option"), { value: name })));
  });
  const add = make("div", "", "adder");
  add.append(field, known, button("Add", async () => {
    const name = field.value.trim();
    if (!name) return;
    field.blur();
    draft.games[name] = "gaming";
    render();
  }));
  return [make("p", "The profile switches by itself while this program runs. The previous one returns afterwards."), ...rows, add];
}

function serviceFacts(state) {
  const list = make("ul", "", "facts");
  for (const [title, value] of [["Board", state.board], ["Watchdog", state.guarded ? "runs as a separate process" : "waits until fan control is on"], ["Controlled headers", `${state.config.fans.filter(({ on }) => on).length} of ${state.config.fans.length}`]]) {
    const row = make("li");
    row.append(make("span", title), make("b", value));
    list.append(row);
  }
  return list;
}
