// Cooling: wentylatory i pompa. Usługa steruje i pilnuje bezpieczeństwa, a okno pokazuje i zbiera decyzje.
// Zmiany w krzywych czekają na „Zastosuj”, żeby samo przeciąganie punktu niczego nie przestawiało.

import { Airflow } from "./airflow.js";
import { bar } from "./apps.js";
import { Curve, leastOf, readCurve, weekChart } from "./curve.js";
import { ask, button, choice, confirm, count, element, group, make, plural, segments, send, toggle } from "./words.js";

const POLL_MS = 1000;
const PREVIEW_MS = 450;
const TRAIL_KEPT = 100;
const TRAIL_EVERY = 3000;
const PROFILES = [["silent", "Silent"], ["normal", "Normal"], ["gaming", "Gaming"]];
const TITLES = Object.fromEntries(PROFILES);
const ROLES = [["intake", "Wlot"], ["exhaust", "Wylot"], ["cpu", "CPU"], ["gpu", "GPU"], ["pump", "Pompa"], ["other", "Nie wiem"]];
const SOURCES = { cpu: "CPU", gpu: "GPU" };
const PHASES = { finding: "Szukam", calibrating: "Mierzę" };

let polling = 0;
let waiting = 0;
let page = null; // wszystko, co należy do otwartego widoku
let memory = { fan: "", profile: "", simple: true, other: "" }; // wybory, które przeżywają zmianę zakładki

export function hideCooling() {
  clearTimeout(polling);
  clearTimeout(waiting);
  page?.map.close();
  page?.head.remove();
  page = null;
}

const copy = (value) => structuredClone(value);
const sameConfig = (a, b) => JSON.stringify(a) === JSON.stringify(b);

/** Krzywa na jeden suwak. Te same liczby liczy Usual w usłudze. */
export function usual(role, calm) {
  if (role === "pump") return [{ t: 30, p: 70 + Math.round(15 * calm) }, { t: 60, p: 80 + Math.round(15 * calm) }, { t: 75, p: 100 }];
  const least = role === "gpu" ? 30 + 15 * calm : 25 + 20 * calm;
  const from = 48 - 14 * calm;
  return [[from, least], [from + 16, least + 15 + 5 * calm], [from + 28, least + 32 + 8 * calm], [88 - 8 * calm, 100]].map(([t, p]) => ({ t: Math.round(t), p: Math.round(p) }));
}

/** Szuka suwaka, który dałby tę krzywą. Null, gdy ktoś ją zmienił ręcznie. */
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

/* Zanim jest usługa */

async function absent(show, alive, view) {
  const again = () => alive() && cooling(show, alive);
  if (view.step) {
    show("Przygotowuję sterowanie", make("p", view.step, "working"));
    polling = setTimeout(() => again()?.catch?.(() => {}), POLL_MS);
    return;
  }
  const { rivals, guards } = await ask("cooling/neighbours").catch(() => ({ rivals: [], guards: [] }));
  if (!alive()) return;
  const parts = [];
  if (view.failure || view.problem) parts.push(make("p", view.failure || view.problem, "alarm"));
  const intro = group("Jak to działa", "");
  const list = make("ul", "", "known");
  for (const text of [
    "Rysujesz krzywą: przy jakiej temperaturze jaka prędkość. Prędkość zmienia się łagodnie, a krótkie skoki temperatury jej nie ruszają.",
    "Gdy zrobi się gorąco albo zniknie czujnik, wentylatory idą na 100%. Pompa nigdy nie schodzi poniżej 70% i nie może się zatrzymać.",
    "Przy błędzie, uśpieniu i zamknięciu prędkością znów rządzi BIOS. Pilnuje tego osobny proces, który działa nawet wtedy, gdy samo sterowanie się zawiesi.",
    "Blackbox steruje tylko na płytach, które na pewno rozpoznaje. Na pozostałych tylko pokazuje obroty.",
  ]) list.append(make("li", text));
  intro.append(list);
  parts.push(intro);
  const warnings = [];
  if (rivals.length) warnings.push(`${rivals.join(", ")} też może zmieniać prędkość wentylatorów. Zostaw jeden taki program, bo dwa będą się przepychać.`);
  if (guards.length) warnings.push(`Działa tu ${guards.join(" i ")}. Ten anti-cheat może nie wpuścić do gry, gdy działa sterownik sprzętu PawnIO.`);
  if (warnings.length) {
    const box = group("Na tym komputerze", "");
    box.append(...warnings.map((text) => make("p", text, "unknown")));
    parts.push(box);
  }
  const start = button(view.service === "missing" ? "Rozpoznaj wentylatory" : "Uruchom jeszcze raz", async () => {
    await send("cooling/service", "install");
    again();
  }, "main");
  const last = group("Zacznij", "Zainstaluje się usługa Blackbox Cooling, a system zapyta o zgodę. Najpierw tylko czyta. Prędkość zmieni dopiero po kliknięciu Enable.", start);
  if (view.service !== "missing") last.append(" ", button("Usuń usługę", async () => { await send("cooling/service", "remove"); again(); }));
  parts.push(last);
  show("Wentylatorami rządzi BIOS", ...parts);
}

/* Cały ekran */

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
  // Wczytanie śladu może trwać, a ekran nie musi na nie czekać.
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

/** Nowy stan z usługi. Szkicu człowieka nie nadpisuje, chyba że nic w nim nie zmienił. */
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
      page.previews = null; // po pomiarze da się już podać obroty, a nie tylko procenty
      preview();
      return render();
    }
    for (const fan of page.draft.fans) fan.calibration = fanOf(page.saved, fan.id)?.calibration ?? null; // pomiar przychodzi z usługi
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

/* Rysowanie */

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
  const title = state.phase === "halted" ? "Wentylatorami rządzi BIOS, bo coś poszło nie tak"
    : state.phase === "asleep" ? "Komputer się budzi"
    : state.phase === "watching" ? "Wentylatorami rządzi BIOS"
    : state.job ? `${PHASES[state.phase]}: ${fanOf(draft, state.job.fan)?.name ?? ""}`
    : hottest >= 90 ? "Gorąco, więc wszystko na pełnej"
    : `${TITLES[state.profile]}${state.game ? ` dla ${state.game.replace(/\.exe$/i, "")}` : ""}, kręci się ${plural(turning, "wentylator", "wentylatory", "wentylatorów")}`;
  if (page.whole.isConnected) element("advice").textContent = title;
  else page.show(title, page.whole);
}

/** To, co zmienia się co sekundę. */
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
  // Gdy rządzi BIOS, jego prędkości nie widać. Kropka stoi wtedy na krzywej i mówi, co by było po włączeniu.
  curve.live(degrees === null ? null : [degrees, speed ?? Math.max(leastOf(fan), readCurve(fan.curves[memory.profile], degrees))],
    page.trail.map(({ temperatures, duty }) => [degreesOf(fan, temperatures), duty[fan.id]]).filter(([t, p]) => t !== null && p !== undefined));
  const line = page.fan.querySelector(".cooling-live");
  if (line) line.textContent = reading(fan, live, degrees, speed);
}

function reading(fan, live, degrees, speed) {
  const parts = [];
  if (live?.turns) parts.push(live.rpm ? `${count(live.rpm)} RPM` : "stoi albo puste złącze");
  if (speed !== null) parts.push(`${count(speed)}%`);
  if (degrees !== null) parts.push(`${fan.sources.length > 1 ? (fan.mix === "mean" ? "średnio " : "najcieplej ") : ""}${count(degrees)}°C`);
  return parts.join(", ") || "brak odczytu";
}

function header() {
  const { state, draft } = page;
  const profiles = segments("cooling-profile", PROFILES, memory.profile, (value) => {
    memory.profile = value;
    page.undo.length = page.redo.length = 0;
    page.previews = null;
    if (sameConfig(page.draft, page.saved) && draft.on) {
      page.draft.profile = value; // sam wybór profilu działa od razu, bo jego krzywe są już zatwierdzone
      act("cooling/config", page.draft).catch(problem);
    } else page.draft.profile = value;
    render();
    preview();
  });
  const words = make("span", state.config.on ? `Teraz działa ${TITLES[state.profile]}` : "Krzywe możesz narysować przed włączeniem", "dim");
  const on = state.config.on && state.phase !== "halted";
  const power = button(on ? "Oddaj BIOS-owi" : state.phase === "halted" ? "Spróbuj jeszcze raz" : "Enable", async () => {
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
  return confirm("Włączyć sterowanie?", [
    pumps.length ? `Jako pompa oznaczone: ${pumps.join(", ")}. Jeśli pompa jest gdzie indziej, najpierw to popraw.` : "Żadne złącze nie jest oznaczone jako pompa. Jeśli masz chłodzenie wodne, najpierw wskaż pompę.",
    rivals.length ? `Zamknij najpierw: ${rivals.join(", ")}.` : "",
    guards.length ? `${guards.join(" i ")} może się temu sprzeciwić.` : "",
    "Gdyby coś poszło nie tak, sterowanie wraca do BIOS-u, a po restarcie komputera wszystko jest jak dawniej.",
  ].filter(Boolean).join(" "), "Enable");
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
    const row = make("p", "Usługa jest z innej wersji Blackboxa. ");
    row.append(button("Zaktualizuj ją", () => send("cooling/service", "install")));
    list.push(row);
  }
  page.note.replaceChildren(...list);
}

/* Wybrany wentylator */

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
  if (!fan) return page.fan.replaceChildren(make("p", "Nie widać tu żadnego wentylatora, którym dałoby się sterować."));
  const live = liveOf(fan.id);
  const name = make("input");
  Object.assign(name, { type: "text", value: fan.name, maxLength: 40, ariaLabel: "Nazwa wentylatora", spellcheck: false });
  name.addEventListener("change", () => change((one) => (one.name = name.value.trim() || one.name)));
  const words = make("div");
  words.append(name, make("p", "", "cooling-live"));
  if (live?.problem) words.append(make("p", live.problem, "alarm"));
  const running = state.job?.fan === fan.id;
  const find = button(running && state.job.phase === "finding" ? "Zmieniam prędkość" : "Znajdź", () => act("cooling/act", { do: "find", fan: fan.id }));
  const measure = button(running && state.job.phase === "calibrating" ? `Mierzę, ${state.job.percent}%` : "Zmierz", async () => {
    const text = fan.role === "pump" ? "Pompa zejdzie tylko do 70%. Potrwa to około pół minuty."
      : "Wentylator zwolni krok po kroku, na chwilę może stanąć, a potem ruszy. Potrwa to około dwóch minut. Gdy zrobi się ciepło, pomiar sam się przerwie.";
    if (await confirm(`Zmierzyć: ${fan.name}?`, text, "Zmierz")) await act("cooling/act", { do: "calibrate", fan: fan.id });
  });
  find.disabled = measure.disabled = Boolean(state.job) || !state.config.on || state.phase === "halted" || !sameConfig(page.draft, page.saved);
  const off = state.config.on ? "" : " Najpierw włącz sterowanie.";
  find.title = `Na chwilę zmieni prędkość, żeby było widać i słychać, który to.${off}`;
  measure.title = `Sprawdzi prawdziwe obroty i to, przy ilu procentach wentylator staje.${off}`;
  const actions = make("div", "", "buttons");
  actions.append(...(state.job?.phase === "calibrating" ? [measure] : state.job ? [find] : [find, measure]));
  if (state.job) actions.append(button("Przerwij", () => act("cooling/act", { do: "cancel" })));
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
  const mode = segments("cooling-mode", [[true, "Suwak"], [false, "Krzywa"]], memory.simple, (value) => {
    memory.simple = value;
    if (value && calm === null) return change((one) => { remember(); one.curves[memory.profile] = usual(one.role, PROFILES.findIndex(([id]) => id === memory.profile) / 2); });
    render();
  });
  const parts = [mode];
  if (memory.simple) {
    const slider = make("input");
    Object.assign(slider, { type: "range", min: 0, max: 20, step: 1, value: calm ?? 10, ariaLabel: "Od cichego do chłodnego" });
    let started = false;
    slider.addEventListener("input", () => {
      if (!started) remember();
      started = true;
      fanOf(page.draft).curves[memory.profile] = usual(fan.role, slider.value / 20);
      paint();
    });
    slider.addEventListener("change", () => { started = false; });
    const row = make("div", "", "calmness");
    row.append(make("span", "Ciszej"), slider, make("span", "Chłodniej"));
    parts.push(row);
  } else {
    const back = button("Cofnij", () => step(page.undo, page.redo));
    const again = button("Ponów", () => step(page.redo, page.undo));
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
  compared.ariaLabel = "Porównaj z";
  for (const [value, title] of [["", "Porównaj z obecną"], ...others.map(([id, name]) => [id, `Porównaj z ${name}`])]) {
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

/** Druga krzywa do porównania: inny profil albo ta, która działa teraz. */
function rival() {
  const id = PROFILES.some(([one]) => one === memory.other && one !== memory.profile) ? memory.other : "";
  const fan = id ? fanOf(page.draft) : fanOf(page.saved);
  return { fan, profile: id || memory.profile, name: id ? TITLES[id] : "Obecna", same: !id && sameConfig(fan, fanOf(page.draft)) };
}

function curves() {
  const fan = fanOf(page.draft);
  const other = rival();
  page.curve.show({ points: fan.curves[memory.profile], fan, other: other.same ? null : other.fan.curves[other.profile], locked: memory.simple, now: page.curve.data?.now ?? null, trail: page.curve.data?.trail ?? [] });
  lively();
}

/** Szybkie odświeżenie w trakcie przeciągania. */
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

/** Dokładne liczby dla wybranego punktu. */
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
  const add = button("Dodaj", async () => {
    const next = points[i + 1];
    page.curve.insert(Math.round(next ? (points[i].t + next.t) / 2 : Math.min(100, points[i].t + 5)));
  });
  add.title = "Nowy punkt za wybranym. Możesz też kliknąć dwa razy na wykresie.";
  add.disabled = points.length >= 12;
  const remove = button("Usuń", async () => page.curve.remove(i));
  remove.disabled = points.length <= 2;
  const speed = fan.calibration ? make("span", `około ${count(estimate(fan.calibration, points[i].p))} RPM`, "dim") : "";
  page.side.replaceChildren(make("span", `Punkt ${i + 1} z ${points.length}`, "dim"), field("Temperatura", points[i].t, "°C", (t) => page.curve.move(i, t, points[i].p, true)),
    field("Prędkość", points[i].p, "%", (p) => page.curve.move(i, points[i].t, p, true)), speed, add, remove);
}

function estimate({ steps }, percent) {
  const i = steps.findIndex(({ p }) => percent <= p);
  if (i === 0) return steps[0].rpm;
  if (i < 0) return steps.at(-1).rpm;
  const [a, b] = [steps[i - 1], steps[i]];
  return a.rpm + ((b.rpm - a.rpm) * (percent - a.p)) / (b.p - a.p);
}

/* Podgląd na nagraniach */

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

const often = (changes) => (changes < 0.1 ? "prawie nigdy" : changes >= 1 ? `${count(changes)} razy na godzinę`.replace(/^1 razy/, "raz") : `raz na ${count(1 / changes)} godz.`);

function results() {
  const { previews } = page;
  if (!previews) return;
  const { mine, theirs, name } = previews;
  if (mine.hours < 0.2) {
    page.result.replaceChildren(make("p", "Za mało nagranych temperatur dla tych czujników, żeby policzyć podgląd. Po paru godzinach pracy pojawi się tu przewidywanie.", "dim"));
    return;
  }
  const fan = fanOf(page.draft);
  const speed = (one) => (fan.calibration ? `${count(one.rpm)} RPM` : `${count(one.average)}%`);
  const rows = [
    ["Średnia prędkość", speed], ["Słyszalna zmiana", ({ changes }) => often(changes)], ["Najszybciej", ({ most }) => `${count(most)}%`],
    ["Na pełnej prędkości", ({ full, hours }) => (full < 1 ? "wcale" : `${full < 100 ? `${count(full)} min` : `${count(full / 60)} godz.`} z ${count(hours)}${full < 100 ? " godz." : ""}`)],
  ];
  if (mine.stopped > 0 || theirs?.stopped > 0) rows.push(["Stoi", ({ stopped }) => `${count(stopped * 100)}% czasu`]);
  const table = make("table");
  const head = make("tr");
  head.append(make("th"), make("th", "Ta krzywa", "mine"));
  if (theirs) head.append(make("th", name, "theirs"));
  table.append(head);
  for (const [title, say] of rows) {
    const row = make("tr");
    row.append(make("td", title), make("td", say(mine)));
    if (theirs) row.append(make("td", say(theirs)));
    table.append(row);
  }
  const words = make("div");
  words.append(make("h3", "Gdyby działała w tym tygodniu"), make("p", `Policzone na ${count(mine.hours)} godz. nagranych temperatur. Sama krzywa zmieniłaby też temperatury, więc to przybliżenie.`, "dim"));
  const chart = make("div", "", "week-box");
  chart.append(weekChart([...(theirs ? [{ line: theirs.line, name: "theirs" }] : []), { line: mine.line, name: "mine" }]), make("span", "100%"), make("span", "0%"));
  page.result.replaceChildren(words, table, chart);
}

/* Zapis */

function saving() {
  const { draft, saved, save } = page;
  const dirty = !sameConfig(draft, saved);
  save.hidden = !dirty;
  if (!dirty) return save.replaceChildren();
  save.replaceChildren(make("span", saved.on ? "Zmiany jeszcze nie działają" : "Zmiany nie są zapisane"), button("Odrzuć", async () => {
    page.draft = copy(page.saved);
    page.undo.length = page.redo.length = 0;
    render();
    preview();
  }), button(saved.on ? "Zastosuj" : "Zapisz", async () => {
    await act("cooling/config", draft);
    page.draft = copy(page.saved);
    page.undo.length = page.redo.length = 0;
    render();
    preview();
  }, "main"));
}

/* Rzadziej potrzebne */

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
    if (!on && fan.sources.length === 1) throw new Error("Krzywa potrzebuje choć jednego czujnika.");
    change((one) => (one.sources = on ? [...one.sources, id] : one.sources.filter((source) => source !== id)));
  }));
  const parts = [box("sources", `Czujniki: ${fan.sources.map((id) => SOURCES[id] ?? id.replace("board/", "")).join(", ")}`, ...sensors,
    choice("Kilka czujników", "Od 80°C zawsze liczy się najcieplejszy.", "cooling-mix", [["max", "Najcieplejszy"], ["mean", "Średnia"]], fan.mix, (value) => change((one) => (one.mix = value))))];
  const rules = [toggle("Steruj tym wentylatorem", "Wyłączone zostawia go BIOS-owi.", fan.on, async (on) => change((one) => (one.on = on)))];
  if (fan.role !== "cpu" && fan.role !== "pump") rules.push(toggle("Może się zatrzymać", fan.calibration ? "Gdy krzywa każe zwolnić poniżej punktu, w którym wentylator rusza." : "Najpierw go zmierz, żeby było wiadomo, przy ilu procentach rusza.", fan.mayStop, async (on) => {
    if (on && !fan.calibration) throw new Error("Najpierw zmierz ten wentylator.");
    change((one) => (one.mayStop = on));
  }));
  parts.push(box("rules", `Zasady dla: ${fan.name}`, ...rules));
  if (fan.calibration) {
    const { start, stall, most, steps } = fan.calibration;
    const table = make("table");
    table.append(...[["Najszybciej", `${count(most)} RPM`], ["Najwolniej bez zatrzymania", `${count(steps[0].rpm)} RPM przy ${steps[0].p}%`], ["Staje przy", stall ? `${stall}%` : "nie staje"], ["Rusza od", stall ? `${start}%, z zapasem` : "nie było czego mierzyć"]].map(([title, value]) => {
      const row = make("tr");
      row.append(make("td", title), make("td", value));
      return row;
    }));
    parts.push(box("measured", "Wynik pomiaru", table));
  }
  parts.push(box("games", `Profil w grach${Object.keys(draft.games).length ? `: ${Object.keys(draft.games).length}` : ""}`, ...games(draft)));
  parts.push(box("service", "Usługa i zabezpieczenia", serviceFacts(state), button("Usuń usługę Blackbox Cooling", async () => {
    if (!(await confirm("Usunąć sterowanie?", "Wentylatory wrócą do BIOS-u, a krzywe zostaną usunięte.", "Usuń"))) return;
    await send("cooling/service", "remove");
  })));
  more.replaceChildren(...parts);
}

function games(draft) {
  const rows = Object.entries(draft.games).map(([name, profile]) => {
    const row = make("div", "", "toggle");
    const side = make("span", "", "buttons");
    side.append(segments(`game-${name}`, PROFILES, profile, (value) => { draft.games[name] = value; saving(); }), button("Usuń", async () => { delete draft.games[name]; render(); }));
    row.append(make("span", name), side);
    return row;
  });
  const field = make("input");
  Object.assign(field, { type: "text", placeholder: "Plik gry, np. cs2.exe", ariaLabel: "Plik gry", autocomplete: "off", spellcheck: false });
  field.setAttribute("list", "cooling-games");
  const known = make("datalist");
  known.id = "cooling-games";
  field.addEventListener("focus", async () => {
    if (known.childElementCount) return;
    const { games: played } = await ask("boost").catch(() => ({ games: [] }));
    known.append(...(played ?? []).map((name) => Object.assign(make("option"), { value: name })));
  });
  const add = make("div", "", "adder");
  add.append(field, known, button("Dodaj", async () => {
    const name = field.value.trim();
    if (!name) return;
    field.blur();
    draft.games[name] = "gaming";
    render();
  }));
  return [make("p", "Gdy taki program działa, profil zmienia się sam. Po wyjściu wraca poprzedni."), ...rows, add];
}

function serviceFacts(state) {
  const list = make("ul", "", "facts");
  for (const [title, value] of [["Płyta", state.board], ["Strażnik", state.guarded ? "działa jako osobny proces" : "czeka na włączenie sterowania"], ["Sterowane złącza", `${state.config.fans.filter(({ on }) => on).length} z ${state.config.fans.length}`]]) {
    const row = make("li");
    row.append(make("span", title), make("b", value));
    list.append(row);
  }
  return list;
}
