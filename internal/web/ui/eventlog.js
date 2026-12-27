// Event Log: all warnings and errors of the system. Known ones have a description, unknown ones stay in the original.

import { t } from "./language.js";
import { technical } from "./look.js";
import { asIs, ask, count, day, element, exactClock, make, plural, when } from "./words.js";

const PERIODS = [[1, "Day"], [7, "7 days"], [30, "30 days"]];
const WORRIES = {
  act: ["Worth looking into", "serious"],
  watch: ["Matters if it keeps coming back", "notable"],
  unknown: ["No description", "minor"],
  ignore: ["Safe to ignore", "minor"],
};
const LEVELS = { 1: "Critical", 2: asIs("Error"), 3: "Warning" };
const MOST = 150;
const MOST_TIMES = 12;

let days = 7;
let answer = null;
let token = null;

export function hideLog() { token = null; }

export async function showLog(say, place, tools) {
  const own = (token = {});
  const list = make("div", "", "choices");
  list.setAttribute("role", "radiogroup");
  list.setAttribute("aria-label", "Period");
  for (const [value, title] of PERIODS) {
    const option = make("label");
    const input = make("input");
    Object.assign(input, { type: "radio", name: "log-period", checked: value === days });
    input.addEventListener("change", () => {
      days = value;
      load().catch((error) => own === token && say(error.message));
    });
    option.append(input, make("span", title));
    list.append(option);
  }
  tools.replaceChildren(list);

  async function load() {
    const wanted = days;
    say("Reading the Event Log");
    place.replaceChildren(make("p", "A long period may take a dozen seconds or more.", "dim"));
    const fresh = await ask("log", { days });
    if (own !== token || wanted !== days) return;
    answer = fresh;
    renderLog(say, place);
  }
  await load();
}

export function renderLog(say, place) {
  if (!answer) return;
  const { groups, cut, off } = answer;
  if (off) {
    say("Reading the Event Log is turned off");
    const note = make("p", "You can turn it on in ");
    const link = make("a", asIs("Settings, Access"));
    link.href = "#settings/access";
    note.append(link, ".");
    place.replaceChildren(note);
    return;
  }
  const words = element("filter").value.toLowerCase().split(/\s+/).filter(Boolean);
  const found = groups.filter((group) => {
    const text = [t(group.title), t(group.meaning), group.message, group.source, group.id].join(" ").toLowerCase();
    return words.every((word) => text.includes(word));
  });
  const important = groups.filter(({ worry }) => worry === "act").length;
  say(!groups.length ? "The system recorded no warnings in this period"
    : important ? `${plural(important, "thing", "things")} in the Event Log ${important === 1 ? "is worth" : "are worth"} attention`
      : "Nothing urgent in the Event Log");
  const parts = [];
  if (technical()) {
    const rows = [...found].sort((a, b) => b.last - a.last).slice(0, MOST).map(entry);
    if (rows.length) parts.push(section("Newest first", rows, found.length));
  } else {
    for (const [worry, [title]] of Object.entries(WORRIES)) {
      const own = found.filter((group) => group.worry === worry);
      if (own.length) parts.push(section(title, own.slice(0, MOST).map(entry), own.length));
    }
  }
  if (!found.length && words.length) parts.push(make("p", "Nothing like that here.", "dim"));
  if (cut) parts.push(make("p", "There are more entries than Blackbox reads at once, so the oldest are missing. A shorter period will show all of them.", "dim"));
  place.replaceChildren(...parts);
}

function section(title, rows, size) {
  const result = make("article");
  const heading = make("h2", title);
  heading.append(make("i", count(size)));
  result.append(heading, ...rows);
  return result;
}

const firstLine = (text) => text.split(/\r?\n/)[0].trim();

function entry(group) {
  const { title, meaning, step, message, source, id, level, log, worry, last, times, count: size } = group;
  const name = `${source}${id ? `, ID ${id}` : ""}`;
  const raw = technical();
  const box = make("details", "", "entry-log");
  const head = make("summary");
  const dot = make("i", "", `dot ${WORRIES[worry][1]}`);
  const text = make("span");
  text.append(make("b", raw ? asIs(name) : title || asIs(firstLine(message) || name)), make("small", asIs(raw ? firstLine(message) : title ? source.replace(/^Microsoft-Windows-/, "") : name)));
  const time = make("span", size > 1 ? `${plural(size, "time", "times")}, most recently ${when(last, true)}` : when(last), "dim");
  head.append(dot, text, time);
  box.append(head);
  // The content is made only after opening, because there may be a few hundred entries.
  box.addEventListener("toggle", () => {
    if (!box.open || box.childElementCount > 1) return;
    const body = make("div", "", "body");
    if (!raw) {
      body.append(make("p", meaning || "Blackbox doesn't know this entry, so it doesn't guess what it means. The system's own text is below."));
      if (step) body.append(make("p", step));
    }
    body.append(make("pre", message || "The program left no description."));
    const facts = make("dl");
    facts.append(
      make("dt", "Source"), make("dd", asIs(name)), make("dt", "Level"), make("dd", `${LEVELS[level]}, ${asIs(log)}`),
      make("dt", size > 1 ? "When" : "Time"), make("dd", times.slice(0, MOST_TIMES).map((at) => `${day(at)}, ${exactClock(at)}`).join("; ") + (size > MOST_TIMES ? " and earlier" : "")));
    const onTape = make("a", "Show on Timeline", "button");
    onTape.href = `#timeline/${last}-${last}`;
    body.append(facts, onTape);
    box.append(body);
  });
  return box;
}
