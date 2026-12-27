// Stability: czy komputer wytrzymuje pełne obciążenie i czy się przy tym nie myli.

import { enter } from "./motion.js";
import { amount, label, warmest } from "./sensors.js";
import { ask, button, confirm, count, duration, group, make, plural, segments, send, toggle, when } from "./words.js";

const POLL_MS = 1000;
const NANO = 1e6;
const PARTS = [
  ["cpu", "CPU", "Liczy to samo na każdym rdzeniu i porównuje wyniki."],
  ["ram", "RAM", "Zapisuje cały wolny RAM i sprawdza, czy oddaje to samo."],
  ["gpu", "GPU", "Pracuje na karcie przez to okno, więc nie zamykaj go. Można je zminimalizować."],
];
const LENGTHS = { 10: "10 minut", 30: "30 minut", 120: "2 godziny" };
const OUTCOMES = { passed: "Bez błędów", failed: "Znalazł błędy", stopped: "Przerwany", hot: "Za gorąco", crashed: "Komputer padł", interrupted: "Urwany", empty: "Nic nie sprawdził" };
const STRENGTHS = { strong: "Mocna poszlaka", possible: "Możliwe", weak: "Słaba poszlaka" };

const chosen = new Set(["cpu", "ram", "gpu"]);
let minutes = 30;
let polling = 0;
let shown = null;
let card = null; // wątek obciążający GPU, żyje niezależnie od widoku

export function hideStability() {
  clearTimeout(polling);
  shown = null;
}

/** GPU obciąża okno, więc pilnuje tego także wtedy, gdy ktoś przegląda inną zakładkę. */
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

/** Wołane przy otwarciu okna i po starcie testu. Kończy się samo razem z testem. */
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
  say(last ? last.verdict.title : "Sprawdź, czy komputer jest stabilny");

  const start = button("Uruchom test", async () => {
    if (!await confirm("Uruchomić test stabilności?", "Zapisz najpierw swoją pracę. Jeśli komputer jest niestabilny, może się zawiesić albo zrestartować. Po to jest ten test, a Blackbox zapamięta, na którym etapie to się stało.", "Uruchom")) return;
    await send("stability", { parts: [...chosen], minutes });
    watchStability().catch(() => {});
    await load();
  }, "main");
  start.disabled = !chosen.size;
  const heat = warmest(readings ?? [], "cpu");
  const notes = make("ul", "", "promise");
  notes.append(
    make("li", heat ? `Blackbox pilnuje temperatur i sam przerywa od 98°C na CPU i 92°C na GPU. Teraz CPU ma ${Math.round(heat)}°C.` : "Temperatura CPU jest nieznana. CPU w razie czego sam zwalnia, ale lepiej najpierw włączyć czujniki w Settings, Sensors."),
    make("li", "Wentylatory będą głośne, a komputer wolniejszy. Test możesz przerwać w każdej chwili."),
    make("li", "Niczego nie podkręca i nie zmienia żadnych ustawień."));
  const length = make("div", "", "row");
  length.append(segments("stability-length", lengths.map((value) => [value, LENGTHS[value]]), minutes, (value) => (minutes = value)), start);
  parts.push(group(last ? "Nowy test" : "Co sprawdzić", "Sprawny komputer na to samo pytanie zawsze daje tę samą odpowiedź. Test pyta miliony razy pod pełnym obciążeniem. 10 minut wyłapie poważne problemy, a 2 godziny także te rzadsze.",
    ...PARTS.map(([id, title, note]) => toggle(title, note, chosen.has(id), async (on) => {
      on ? chosen.add(id) : chosen.delete(id);
      start.disabled = !chosen.size;
    })), length, notes));
  if (older.length) {
    const box = group("Wcześniejsze testy", "");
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
    nodes.push(make("h3", "Możliwe przyczyny"));
    for (const cause of causes) {
      const line = make("p", "", "guess");
      line.append(make("b", cause.text), make("small", STRENGTHS[cause.strength]), make("span", cause.why));
      nodes.push(line);
    }
  }
  if (steps.length) {
    const todo = make("ol", "", "todo");
    todo.append(...steps.map((step) => make("li", step)));
    nodes.push(make("h3", "Co zrobić"), todo);
  }
  if (unknown) nodes.push(make("p", unknown, "unknown"));
  return nodes;
}

function verdict(result) {
  const bad = ["failed", "crashed", "hot"].includes(result.outcome);
  const box = make("article", "", bad ? "result bad" : "result");
  box.append(make("h2", OUTCOMES[result.outcome]),
    make("p", `${when(Date.parse(result.started))}, ${names(result)}, trwał ${duration(Date.parse(result.pulse) - Date.parse(result.started))}`, "dim"), ...facts(result));
  return box;
}

function progress({ current, core, readings }, say, place, fresh, load) {
  const { phases, phase, phaseAt, started, faults, checks, checked, memory, card: cardName, frames, notes } = current;
  const now = Date.now();
  const total = phases.reduce((sum, { length }) => sum + length / NANO, 0);
  const inside = Math.min(phases[phase].length / NANO, now - Date.parse(phaseAt));
  const done = phases.slice(0, phase).reduce((sum, { length }) => sum + length / NANO, 0) + inside;
  say(faults.length ? "Test już znalazł błędy" : `Zostało około ${duration(Math.max(1000, total - done))}`);
  if (fresh) {
    const box = make("article");
    const stop = button("Przerwij test", async (node) => {
      node.textContent = "Przerywam";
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
    const each = i === phase && core >= 0 ? `Wątek CPU nr ${core}` : "";
    stage.querySelector("em").textContent = i === phase ? each || duration(Math.max(1000, length / NANO - inside)) : { done: "Bez błędów", bad: "Błędy", skipped: "Pominięty" }[outcome] ?? duration(length / NANO);
    stage.querySelector("i").style.transform = `scaleX(${i < phase ? 1 : i === phase ? inside / (length / NANO) : 0})`;
  });
  const lines = [["Trwa", duration(now - Date.parse(started))]];
  for (const part of ["cpu", "gpu"]) {
    const heat = warmest(readings ?? [], part);
    if (heat) lines.push([`${part.toUpperCase()} teraz`, `${Math.round(heat)}°C`]);
  }
  const rail = (readings ?? []).find(({ kind, part, name }) => kind === "voltage" && part === "board" && /12 ?v/i.test(name));
  if (rail) lines.push([label(rail), amount(rail)]);
  if (checks) lines.push(["Zgodne obliczenia", count(checks)]);
  if (checked) lines.push(["RAM", `${count(memory / 1024)} GB w kółko, razem ${count(checked / 1024)} GB`]);
  if (frames) lines.push(["GPU", `${plural(frames, "zgodna klatka", "zgodne klatki", "zgodnych klatek")}${cardName ? `, ${cardName}` : ""}`]);
  place.querySelector(".gauges").replaceChildren(...lines.flatMap(([term, value]) => [make("dt", term), make("dd", value)]));
  place.querySelector(".found").replaceChildren(
    ...faults.map(({ text, core: where, count: times }) => make("p", `${text}${where >= 0 ? `, wątek CPU nr ${where}` : ""}${times > 1 ? `, razy: ${times}` : ""}`, "alarm")),
    ...notes.map((note) => make("p", note, "dim")));
}
