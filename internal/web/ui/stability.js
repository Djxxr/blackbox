// Stability: whether the computer can take a full load without making mistakes.

import { enter } from "./motion.js";
import { amount, label, warmest } from "./sensors.js";
import { ask, button, confirm, count, duration, group, make, plural, segments, send, toggle, when } from "./words.js";

const POLL_MS = 1000;
const NANO = 1e6;
const PARTS = [
  ["cpu", "CPU", "Runs the same calculation on every core and compares the results."],
  ["ram", "RAM", "Fills all free RAM and checks whether it gives back the same."],
  ["gpu", "GPU", "Uses the graphics card through this window, so don't close it. You can minimize it."],
];
const LENGTHS = { 10: "10 minutes", 30: "30 minutes", 120: "2 hours" };
const OUTCOMES = { passed: "No errors", failed: "Found errors", stopped: "Interrupted", hot: "Too hot", crashed: "The computer went down", interrupted: "Broken off", empty: "Checked nothing" };
const STRENGTHS = { strong: "Strong lead", possible: "Possible", weak: "Weak lead" };

const chosen = new Set(["cpu", "ram", "gpu"]);
let minutes = 30;
let polling = 0;
let shown = null;
let card = null; // the thread that loads the GPU lives independently of the view

export function hideStability() {
  clearTimeout(polling);
  shown = null;
}

/** The window loads the GPU, so it looks after this also when someone is on another tab. */
function drive(current) {
  const wanted = Boolean(current?.phases[current.phase]?.window);
  if (wanted && !card) {
    card = new Worker("gpu-worker.js");
    card.onmessage = ({ data }) => send("stability/screen", data).catch(() => {});
    card.postMessage("start");
  } else if (!wanted && card) {
    const old = card;
    card = null;
    old.postMessage("stop");
    setTimeout(() => old.terminate(), 3000);
  }
}

/** Called when the window opens and after a test starts. It ends by itself together with the test. */
export async function watchStability() {
  const { current } = await ask("stability");
  drive(current);
  if (current) setTimeout(() => watchStability().catch(() => drive(null)), POLL_MS);
}

export async function showStability(say, place) {
  hideStability();
  const token = (shown = {});
  let was = null;
  const load = async () => {
    clearTimeout(polling);
    const state = await ask("stability");
    if (shown !== token) return;
    const running = Boolean(state.current);
    if (running) progress(state, say, place, was !== true, load);
    else if (was !== false) rest(state, say, place, load, was === true);
    was = running;
    if (running) polling = setTimeout(() => load().catch(() => {}), POLL_MS);
  };
  await load();
}

function rest({ results, lengths, readings }, say, place, load, justEnded) {
  const [last, ...older] = results;
  const parts = [];
  if (last) {
    const box = verdict(last);
    parts.push(box);
    if (justEnded) enter(box, { y: 14, duration: 320 });
  }
  say(last ? last.verdict.title : "Check whether the computer is stable");

  const start = button("Run test", async () => {
    if (!await confirm("Run the stability test?", "Save your work first. If the computer is unstable, it may freeze or restart. That is what the test is for, and Blackbox will remember at which stage it happened.", "Run")) return;
    await send("stability", { parts: [...chosen], minutes });
    watchStability().catch(() => {});
    await load();
  }, "main");
  start.disabled = !chosen.size;
  const heat = warmest(readings ?? [], "cpu");
  const notes = make("ul", "", "promise");
  notes.append(
    make("li", heat ? `Blackbox watches the temperatures and stops by itself at 98°C on the CPU and 92°C on the GPU. The CPU is at ${Math.round(heat)}°C now.` : "The CPU temperature is unknown. The CPU slows itself down if needed, but it's better to turn on sensors in Settings, Sensors first."),
    make("li", "The fans will be loud and the computer slower. You can stop the test at any time."),
    make("li", "It overclocks nothing and changes no settings."));
  const length = make("div", "", "row");
  length.append(segments("stability-length", lengths.map((value) => [value, LENGTHS[value]]), minutes, (value) => (minutes = value)), start);
  parts.push(group(last ? "New test" : "What to check", "A healthy computer always gives the same answer to the same question. The test asks millions of times under full load. 10 minutes catches serious problems, and 2 hours also the rarer ones.",
    ...PARTS.map(([id, title, note]) => toggle(title, note, chosen.has(id), async (on) => {
      on ? chosen.add(id) : chosen.delete(id);
      start.disabled = !chosen.size;
    })), length, notes));
  if (older.length) {
    const box = group("Earlier tests", "");
    for (const result of older) {
      const line = make("details", "", "outcome");
      const summary = make("summary", OUTCOMES[result.outcome]);
      summary.append(make("small", `${when(Date.parse(result.started))}, ${names(result)}, ${LENGTHS[result.minutes] ?? ""}`));
      line.append(summary, ...facts(result));
      box.append(line);
    }
    parts.push(box);
  }
  place.replaceChildren(...parts);
}

const names = ({ parts }) => parts.map((part) => part.toUpperCase()).join(", ");

function facts({ verdict: { text, facts: known, causes, steps, unknown }, notes }) {
  const list = make("ul", "", "known");
  list.append(...known.map((fact) => make("li", fact)), ...(notes ?? []).map((note) => make("li", note)));
  const nodes = [make("p", text, "lead"), list];
  if (causes.length) {
    nodes.push(make("h3", "Possible causes"));
    for (const cause of causes) {
      const line = make("p", "", "guess");
      line.append(make("b", cause.text), make("small", STRENGTHS[cause.strength]), make("span", cause.why));
      nodes.push(line);
    }
  }
  if (steps.length) {
    const todo = make("ol", "", "todo");
    todo.append(...steps.map((step) => make("li", step)));
    nodes.push(make("h3", "What to do"), todo);
  }
  if (unknown) nodes.push(make("p", unknown, "unknown"));
  return nodes;
}

function verdict(result) {
  const bad = ["failed", "crashed", "hot"].includes(result.outcome);
  const box = make("article", "", bad ? "result bad" : "result");
  box.append(make("h2", OUTCOMES[result.outcome]),
    make("p", `${when(Date.parse(result.started))}, ${names(result)}, took ${duration(Date.parse(result.pulse) - Date.parse(result.started))}`, "dim"), ...facts(result));
  return box;
}

function progress({ current, core, readings }, say, place, fresh, load) {
  const { phases, phase, phaseAt, started, faults, checks, checked, memory, card: cardName, frames, notes } = current;
  const now = Date.now();
  const total = phases.reduce((sum, { length }) => sum + length / NANO, 0);
  const inside = Math.min(phases[phase].length / NANO, now - Date.parse(phaseAt));
  const done = phases.slice(0, phase).reduce((sum, { length }) => sum + length / NANO, 0) + inside;
  say(faults.length ? "The test has already found errors" : `About ${duration(Math.max(1000, total - done))} left`);
  if (fresh) {
    const box = make("article");
    const stop = button("Stop test", async (node) => {
      node.textContent = "Stopping";
      await send("stability/stop", true);
      await load();
    });
    box.append(make("div", "", "stages"), make("dl", "", "gauges"), make("div", "", "found"), stop);
    place.replaceChildren(box);
  }
  const stages = place.querySelector(".stages");
  if (stages.children.length !== phases.length) {
    stages.replaceChildren(...phases.map(({ title, note }) => {
      const stage = make("div", "", "stage");
      const gauge = make("div", "", "gauge");
      gauge.append(make("i"));
      stage.append(make("b", title), make("small", note), make("em"), gauge);
      return stage;
    }));
  }
  phases.forEach(({ length, outcome }, i) => {
    const stage = stages.children[i];
    stage.classList.toggle("on", i === phase);
    stage.classList.toggle("bad", outcome === "bad" || (i === phase && faults.some((fault) => fault.phase === phases[i].id)));
    const each = i === phase && core >= 0 ? `CPU thread ${core}` : "";
    stage.querySelector("em").textContent = i === phase ? each || duration(Math.max(1000, length / NANO - inside)) : { done: "No errors", bad: "Errors", skipped: "Skipped" }[outcome] ?? duration(length / NANO);
    stage.querySelector("i").style.transform = `scaleX(${i < phase ? 1 : i === phase ? inside / (length / NANO) : 0})`;
  });
  const lines = [["Running", duration(now - Date.parse(started))]];
  for (const part of ["cpu", "gpu"]) {
    const heat = warmest(readings ?? [], part);
    if (heat) lines.push([`${part.toUpperCase()} now`, `${Math.round(heat)}°C`]);
  }
  const rail = (readings ?? []).find(({ kind, part, name }) => kind === "voltage" && part === "board" && /12 ?v/i.test(name));
  if (rail) lines.push([label(rail), amount(rail)]);
  if (checks) lines.push(["Matching calculations", count(checks)]);
  if (checked) lines.push(["RAM", `${count(memory / 1024)} GB over and over, ${count(checked / 1024)} GB in total`]);
  if (frames) lines.push(["GPU", `${plural(frames, "matching frame", "matching frames")}${cardName ? `, ${cardName}` : ""}`]);
  place.querySelector(".gauges").replaceChildren(...lines.flatMap(([term, value]) => [make("dt", term), make("dd", value)]));
  place.querySelector(".found").replaceChildren(
    ...faults.map(({ text, core: where, count: times }) => make("p", `${text}${where >= 0 ? `, CPU thread ${where}` : ""}${times > 1 ? `, times: ${times}` : ""}`, "alarm")),
    ...notes.map((note) => make("p", note, "dim")));
}
