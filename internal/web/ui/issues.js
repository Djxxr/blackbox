// Issues: lista po lewej, po prawej wyjaśnienie. Fakty i przypuszczenia zawsze stoją osobno.

import { technical as raw } from "./look.js";
import { animate, enter, glide } from "./motion.js";
import { ask, count, day, element, exactClock, make, plural, when } from "./words.js";

const DAY = 86_400_000;
export const WEIGHTS = { serious: "Poważne", notable: "Warto sprawdzić", minor: "Drobne" };
export const STRENGTHS = { strong: ["Mocna poszlaka", 3], possible: ["Możliwe", 2], weak: ["Słaba poszlaka", 1] };
const COPIED_MS = 2000;

let answer = null;  // ostatnia odpowiedź Blackboxa
let days = 30;
let area = "";      // pusty to wszystkie rodzaje
let selected = "";
let requested = 0;
let opened = "";    // kłopot, który jest teraz po prawej
let place = null;   // gdzie na liście stało zaznaczenie
const marker = make("span", "", "marker");

export async function fetchIssues(period) {
  const to = Date.now();
  return ask("issues", { from: to - period * DAY, to });
}

/** Licznik przy zakładce. Drobne rzeczy się nie liczą, bo są prawie zawsze. */
export async function countIssues(diagnosis) {
  const { issues } = diagnosis ?? (await fetchIssues(30)).diagnosis;
  element("open-issues").textContent = issues.filter(({ weight }) => weight !== "minor").length || "";
}

export async function showIssues(target) {
  if (target) {
    // Issue otwarty z innego widoku musi być na liście, nawet jeśli filtr by go ukrył.
    if (target !== selected && !answer?.diagnosis.issues.some(({ id, area: kind }) => id === target && (!area || kind === area))) [area, days] = ["", 30];
    selected = target;
  }
  const request = ++requested;
  const fresh = await fetchIssues(days);
  if (request !== requested) return;
  answer = fresh;
  for (const input of document.querySelectorAll("#reachback input")) input.checked = Number(input.value) === days;
  render();
}

function render() {
  const within = answer.diagnosis.issues;
  renderAreas(within);
  const shown = within.filter((issue) => !area || issue.area === area);
  const issue = shown.find(({ id }) => id === selected) ?? shown[0];
  selected = issue?.id ?? "";
  renderList(shown);
  renderIssue(issue);
}

function renderAreas(within) {
  const options = [{ id: "", title: "Wszystkie" }, ...answer.areas];
  element("areas").replaceChildren(...options.map(({ id, title }) => {
    const label = make("label");
    const input = make("input");
    const size = within.filter((issue) => !id || issue.area === id).length;
    Object.assign(input, { type: "radio", name: "area", value: id, checked: id === area, disabled: !size && id !== area });
    label.append(input, make("span", size && id ? `${title} (${count(size)})` : title));
    return label;
  }));
}

function renderList(shown) {
  const parts = Object.entries(WEIGHTS).flatMap(([weight, title]) => {
    const rows = shown.filter((issue) => issue.weight === weight).map(issueRow);
    return rows.length ? [make("h2", title), ...rows] : [];
  });
  if (!parts.length) {
    parts.push(make("p", answer.diagnosis.ready ? "Nic tu nie ma." : "Czytam Event Log.", "dim"));
  }
  element("list").replaceChildren(marker, ...parts);
  const row = element("list").querySelector("[aria-current]");
  marker.hidden = !row;
  if (!row) return;
  const next = { top: row.offsetTop, height: row.offsetHeight };
  marker.style.top = `${next.top}px`;
  marker.style.height = `${next.height}px`;
  glide(marker, place, next);
  place = next;
}

export function issueRow(issue) {
  const { id, title, weight, count: size } = issue;
  const time = when(issue.times[0]);
  const row = make("a", "", "issue");
  row.href = `#issues/${encodeURIComponent(id)}`;
  row.toggleAttribute("aria-current", id === selected);
  const text = make("div");
  text.append(make("b", title), make("small", size > 1 ? `${time}, razem ${plural(size, "raz", "razy", "razy")}` : time));
  const dot = make("i", "", `dot ${weight}`);
  dot.title = WEIGHTS[weight];
  row.append(dot, text);
  return row;
}

function renderIssue(issue) {
  const pane = element("issue");
  if (!issue) {
    pane.replaceChildren();
    opened = "";
    return;
  }
  const { title, meaning, times, until, facts, causes, steps, unknown, records } = issue;
  const actions = make("p", "", "actions");
  const onTape = make("a", "Pokaż na Timeline", "button main");
  onTape.href = `#timeline/${times[0]}-${until}`;
  const report = make("button", "Przygotuj raport");
  report.type = "button";
  report.addEventListener("click", () => openReport(issue.id));
  actions.append(onTape, report);

  const list = (tag, items) => {
    const result = make(tag);
    result.append(...items.map((item) => (typeof item === "string" ? make("li", item) : item)));
    return result;
  };
  const details = technical(records);
  details.open = raw();
  pane.replaceChildren(
    make("h1", title),
    ...(raw() ? [] : [make("p", meaning, "meaning")]),
    make("p", glance(causes), "glance"),
    actions,
    ...(raw() ? [details] : []),
    block("Co wiadomo na pewno", list("ul", facts)),
    block("Co mogło być przyczyną", causes.length ? list("ul", causes.map(causeRow)) : make("p", "Te dane nie wskazują żadnej przyczyny."), make("p", unknown, "unknown")),
    ...(issue.onset ? [began(issue.onset)] : []),
    ...(issue.id.startsWith("blue-screen") && answer.diagnosis.crashes ? [dumps(answer.diagnosis.crashes)] : []),
    block("Co możesz zrobić", list("ol", steps)),
    ...(raw() ? [] : [details]),
  );
  if (issue.id.startsWith("blue-screen") && !facts.some((fact) => /^(Według|Deep scan)/.test(fact))) pane.querySelector(".actions").append(deepLink());
  if (issue.id === opened) return;
  opened = issue.id;
  pane.scrollTop = 0;
  enter(pane, { y: 10 });
  for (const [i, bar] of [...pane.querySelectorAll(".strength .on")].entries()) {
    animate(bar, [{ transform: "scaleY(0)" }, { transform: "none" }], { delay: 160 + i * 45, duration: 320 });
  }
}

function deepLink() {
  const link = make("a", "Odczytaj minidump", "button");
  link.href = "#settings/access";
  return link;
}

/** Najważniejsze na początek, ale bez udawania, że wiadomo więcej niż wiadomo. */
function glance(causes) {
  const strong = causes.filter(({ strength }) => strength === "strong");
  return strong.length ? `Najmocniejsza poszlaka: ${strong[0].text}.` : "Nic nie wskazuje wyraźnie na jedną przyczynę.";
}

function block(title, ...content) {
  const result = make("section", "", "block");
  result.append(make("h2", title), ...content);
  return result;
}

/** Od kiedy to się dzieje i co zmieniło się tuż przedtem, z argumentami w obie strony. */
function began({ at, quiet, after, days: lasting, suspects, note }) {
  const lead = make("p", `Pierwszy raz ${when(at).toLowerCase()}, po co najmniej ${plural(quiet, "spokojnym dniu", "spokojnych dniach", "spokojnych dniach")}. Od tamtej pory ${plural(after, "raz", "razy", "razy")} w ${plural(lasting, "dzień", "dni", "dni")}.`);
  const rows = suspects.map((suspect) => {
    const row = causeRow({ text: suspect.title, strength: suspect.strength, why: `Zmiana: ${when(suspect.time).toLowerCase()}` });
    const sides = make("div", "", "sides");
    for (const [title, points] of [["Za", suspect.for], ["Przeciw", suspect.against]]) {
      const side = make("div");
      const items = make("ul");
      items.append(...(points.length ? points : ["Nic."]).map((text) => make("li", text)));
      side.append(make("b", title), items);
      sides.append(side);
    }
    row.append(sides);
    return row;
  });
  const items = make("ul");
  items.append(...rows);
  return block("Od kiedy", lead, items, make("p", note, "unknown"));
}

function dumps({ title, lines, dumps: files }) {
  const table = make("table");
  const head = make("tr");
  head.append(...["Kiedy", "Kod", "Błąd w", "Na stosie"].map((text) => make("th", text)));
  table.append(head, ...files.map(({ time, code, module, kernel, stack }) => {
    const row = make("tr");
    row.append(make("td", when(Date.parse(time))), make("td", code), make("td", module ? `${module}${kernel ? " (Windows)" : ""}` : "nie podano"), make("td", stack?.join(", ") || "tylko Windows"));
    return row;
  }));
  return block("Porównanie minidumpów", make("p", title, "glance"), ...lines.map((line) => make("p", line)), table);
}

function causeRow({ text, strength, why }) {
  const [name, level] = STRENGTHS[strength];
  const row = make("li", "", "cause");
  const meter = make("span", "", "strength");
  meter.append(...[1, 2, 3].map((step) => make("i", "", step <= level ? "on" : "")), name);
  row.append(make("b", text), meter, make("p", why));
  return row;
}

function technical(records) {
  const box = make("details");
  box.append(make("summary", `Dane techniczne (${plural(records.length, "wpis", "wpisy", "wpisów")})`));
  for (const { time, source, fields } of records) {
    const at = Date.parse(time);
    const table = make("dl");
    for (const { name, value } of fields) table.append(make("dt", name), make("dd", value));
    box.append(make("p", `${day(at)}, ${exactClock(at)}. Źródło: ${source || "Event Log"}`), table);
  }
  return box;
}

async function openReport(id) {
  const { from, to } = answer.diagnosis;
  const text = element("report-text");
  text.value = "Przygotowuję raport";
  element("report").showModal();
  try {
    text.value = await ask("report", { id, from, to });
  } catch (error) {
    text.value = error.message;
  }
  text.scrollTop = 0;
}

element("copy").addEventListener("click", async ({ target }) => {
  const text = element("report-text");
  try {
    await navigator.clipboard.writeText(text.value);
    target.textContent = "Skopiowane";
  } catch { // przeglądarka może odmówić, wtedy zostaje zaznaczenie i Ctrl+C
    text.select();
    target.textContent = "Naciśnij Ctrl+C";
  }
  setTimeout(() => (target.textContent = "Kopiuj"), COPIED_MS);
});
element("areas").addEventListener("change", ({ target }) => {
  area = target.value;
  render();
});
element("reachback").addEventListener("change", ({ target }) => {
  days = Number(target.value);
  showIssues();
});
