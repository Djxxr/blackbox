// Issues: the list on the left, the explanation on the right. Facts and assumptions always stand apart.

import { playable } from "./film.js";
import { technical as raw } from "./look.js";
import { animate, enter, glide } from "./motion.js";
import { asIs, ask, button, confirm, count, day, element, exactClock, make, plural, send, when } from "./words.js";

const DAY = 86_400_000;
export const WEIGHTS = { serious: "Serious", notable: "Worth checking", minor: "Minor" };
export const STRENGTHS = { strong: ["Strong lead", 3], possible: ["Possible", 2], weak: ["Weak lead", 1] };
const COPIED_MS = 2000;

let answer = null;  // Blackbox's last answer
let days = 30;
let area = "";      // empty means all kinds
let selected = "";
let requested = 0;
let opened = "";    // the issue that is on the right now
let place = null;   // where the selection stood on the list
const marker = make("span", "", "marker");

export async function fetchIssues(period) {
  const to = Date.now();
  return ask("issues", { from: to - period * DAY, to });
}

/** The counter next to the tab. Minor things don't count, because there are almost always some. */
export async function countIssues(diagnosis) {
  const { issues } = diagnosis ?? (await fetchIssues(30)).diagnosis;
  element("open-issues").textContent = issues.filter(({ weight }) => weight !== "minor").length || "";
}

export async function showIssues(target) {
  if (target) {
    // An issue opened from another view has to be on the list, even if the filter would hide it.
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
  const options = [{ id: "", title: "All" }, ...answer.areas];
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
    parts.push(make("p", answer.diagnosis.ready ? "Nothing here." : "Reading the Event Log.", "dim"));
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
  text.append(make("b", title), make("small", size > 1 ? `${time}, ${plural(size, "time", "times")} in total` : time));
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
  const onTape = make("a", "Show on Timeline", "button main");
  onTape.href = `#timeline/${times[0]}-${until}`;
  const report = make("button", "Prepare report");
  report.type = "button";
  report.addEventListener("click", () => openReport(issue.id));
  actions.append(onTape, report);
  playable(issue).then((ready) => {
    if (!ready || !actions.isConnected) return;
    const replay = make("a", "Replay", "button");
    replay.href = `#overview/replay/${encodeURIComponent(issue.id)}`;
    replay.title = "Plays the minute before it happened on the diagram";
    onTape.after(replay);
  });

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
    block("What is certain", list("ul", facts)),
    block("What may have caused it", causes.length ? list("ul", causes.map(causeRow)) : make("p", "This data doesn't point to any cause."), make("p", unknown, "unknown")),
    ...(issue.onset ? [began(issue.onset)] : []),
    ...(answer.diagnosis.rollbacks?.[issue.id] ? [goBack(issue, answer.diagnosis.rollbacks[issue.id])] : []),
    ...(issue.id.startsWith("blue-screen") && answer.diagnosis.crashes ? [dumps(answer.diagnosis.crashes)] : []),
    block("What you can do", list("ol", steps)),
    ...(raw() || !issue.records.length ? [] : [details]),
  );
  if (issue.id.startsWith("blue-screen") && !facts.some((fact) => /^(According|Deep scan)/.test(fact))) pane.querySelector(".actions").append(deepLink());
  if (issue.id === opened) return;
  opened = issue.id;
  pane.scrollTop = 0;
  enter(pane, { y: 10 });
  for (const [i, bar] of [...pane.querySelectorAll(".strength .on")].entries()) {
    animate(bar, [{ transform: "scaleY(0)" }, { transform: "none" }], { delay: 160 + i * 45, duration: 320 });
  }
}

function deepLink() {
  const link = make("a", "Read minidump", "button");
  link.href = "#settings/access";
  return link;
}

/** The most important first, but without pretending to know more than is known. */
function glance(causes) {
  const strong = causes.filter(({ strength }) => strength === "strong");
  return strong.length ? `Strongest lead: ${strong[0].text}.` : "Nothing clearly points to a single cause.";
}

function block(title, ...content) {
  const result = make("section", "", "block");
  result.append(make("h2", title), ...content);
  return result;
}

/** Since when this has been happening and what changed just before, with arguments both ways. */
function began({ at, quiet, after, days: lasting, suspects, note }) {
  const lead = make("p", `First seen ${when(at, true)}, after at least ${plural(quiet, "quiet day", "quiet days")}. Since then ${plural(after, "time", "times")} in ${plural(lasting, "day", "days")}.`);
  const rows = suspects.map((suspect) => {
    const row = causeRow({ text: suspect.title, strength: suspect.strength, why: `Change: ${when(suspect.time, true)}` });
    const sides = make("div", "", "sides");
    for (const [title, points] of [["For", suspect.for], ["Against", suspect.against]]) {
      const side = make("div");
      const items = make("ul");
      items.append(...(points.length ? points : ["Nothing."]).map((text) => make("li", text)));
      side.append(make("b", title), items);
      sides.append(side);
    }
    row.append(sides);
    return row;
  });
  const items = make("ul");
  items.append(...rows);
  return block("Since when", lead, items, make("p", note, "unknown"));
}

/** Going back to the previous driver, and later whether it helped. */
function goBack(issue, { device, version, undone, helped, note }) {
  const name = asIs(device);
  if (undone) {
    const restart = undone.restart && helped === "" ? make("p", "Windows needs a restart to finish this.", "alarm") : "";
    const forget = button("Clear this note", async () => { await send("rollback", { issue: issue.id, forget: true }); showIssues(); });
    return block("Previous driver", make("p", `${name}: ${asIs(undone.before)} → ${asIs(undone.after)}`), make("p", when(Date.parse(undone.at), true), "dim"), restart, make("p", note, helped ? "glance" : "unknown"), forget);
  }
  const line = make("p");
  line.role = "status";
  const back = button("Go back to the previous driver", async () => {
    const text = `${name} has version ${asIs(version)} now. Windows will put back the one it had before. The screen or the network may go out for a moment, and a restart may be needed. You can always install the newer version again.`;
    if (!(await confirm("Go back to the previous driver?", text, "Go back"))) return;
    await send("rollback", { issue: issue.id, device });
    line.className = "working";
    line.textContent = "Windows is changing the driver. It will ask for approval first.";
    for (;;) {
      await new Promise((next) => setTimeout(next, 1500));
      const { running, failure } = await ask("rollback");
      if (running) continue;
      if (!failure) break;
      line.className = "alarm";
      line.textContent = failure;
      return;
    }
    showIssues();
  });
  return block("Previous driver", make("p", `This started after a driver changed: ${name}. Going back to the previous version is the quickest way to check whether it's to blame. After that Blackbox watches whether the issue comes back and tells you.`), back, line);
}

function dumps({ title, lines, dumps: files }) {
  const table = make("table");
  const head = make("tr");
  head.append(...["When", "Code", "Error in", "On the stack"].map((text) => make("th", text)));
  table.append(head, ...files.map(({ time, code, module, kernel, stack }) => {
    const row = make("tr");
    row.append(make("td", when(Date.parse(time))), make("td", code), make("td", module ? `${module}${kernel ? " (Windows)" : ""}` : "not given"), make("td", stack?.join(", ") || "Windows only"));
    return row;
  }));
  return block("Minidump comparison", make("p", title, "glance"), ...lines.map((line) => make("p", line)), table);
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
  box.append(make("summary", `Technical data (${plural(records.length, "entry", "entries")})`));
  for (const { time, source, fields } of records) {
    const at = Date.parse(time);
    const table = make("dl");
    const keep = source === "Blackbox measurement" ? (text) => text : asIs; // what the system wrote stays in its own words
    for (const { name, value } of fields) table.append(make("dt", keep(name)), make("dd", keep(value)));
    box.append(make("p", `${day(at)}, ${exactClock(at)}. Source: ${source || "Event Log"}`), table);
  }
  return box;
}

async function openReport(id) {
  const { from, to } = answer.diagnosis;
  const text = element("report-text");
  text.value = "Preparing the report";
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
    target.textContent = "Copied";
  } catch { // the browser may refuse, then the selection and Ctrl+C remain
    text.select();
    target.textContent = "Press Ctrl+C";
  }
  setTimeout(() => (target.textContent = "Copy"), COPIED_MS);
});
element("areas").addEventListener("change", ({ target }) => {
  area = target.value;
  render();
});
element("reachback").addEventListener("change", ({ target }) => {
  days = Number(target.value);
  showIssues();
});
