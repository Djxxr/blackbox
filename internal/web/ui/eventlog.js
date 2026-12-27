// Event Log: wszystkie ostrzeżenia i błędy systemu. Znane mają opis, nieznane zostają w oryginale.

import { t } from "./language.js";
import { technical } from "./look.js";
import { ask, count, element, exactClock, day, make, plural, when } from "./words.js";

const PERIODS = [[1, "Doba"], [7, "7 dni"], [30, "30 dni"]];
const WORRIES = {
  act: ["Warto się tym zająć", "serious"],
  watch: ["Ma znaczenie, gdy wraca", "notable"],
  unknown: ["Bez opisu", "minor"],
  ignore: ["Można pominąć", "minor"],
};
const LEVELS = { 1: "Critical", 2: "Error", 3: "Warning" };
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
  list.setAttribute("aria-label", "Okres");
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
    say("Czytam Event Log");
    place.replaceChildren(make("p", "Przy długim okresie może to potrwać kilkanaście sekund.", "dim"));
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
    say("Czytanie Event Logu jest wyłączone");
    const note = make("p", "Włączysz je w ");
    const link = make("a", "Settings, Access");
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
  say(!groups.length ? "W tym czasie system nie zapisał żadnych ostrzeżeń"
    : important ? `${plural(important, "rzecz", "rzeczy", "rzeczy")} w Event Logu ${important === 1 ? "jest warta" : "są warte"} uwagi`
      : "Nic pilnego w Event Logu");
  const parts = [];
  if (technical()) {
    const rows = [...found].sort((a, b) => b.last - a.last).slice(0, MOST).map(entry);
    if (rows.length) parts.push(section("Najnowsze najpierw", rows, found.length));
  } else {
    for (const [worry, [title]] of Object.entries(WORRIES)) {
      const own = found.filter((group) => group.worry === worry);
      if (own.length) parts.push(section(title, own.slice(0, MOST).map(entry), own.length));
    }
  }
  if (!found.length && words.length) parts.push(make("p", "Nic takiego tu nie ma.", "dim"));
  if (cut) parts.push(make("p", "Wpisów jest więcej, niż Blackbox czyta naraz, więc najstarszych tu nie ma. Krótszy okres pokaże wszystkie.", "dim"));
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
  text.append(make("b", raw ? name : title || firstLine(message) || name), make("small", raw ? firstLine(message) : title ? source.replace(/^Microsoft-Windows-/, "") : name));
  const time = make("span", size > 1 ? `${plural(size, "raz", "razy", "razy")}, ostatnio ${when(last).toLowerCase()}` : when(last), "dim");
  head.append(dot, text, time);
  box.append(head);
  // Treść powstaje dopiero po otwarciu, bo wpisów bywa kilkaset.
  box.addEventListener("toggle", () => {
    if (!box.open || box.childElementCount > 1) return;
    const body = make("div", "", "body");
    if (!raw) {
      body.append(make("p", meaning || "Blackbox nie zna tego wpisu, więc nie zgaduje, co znaczy. Poniżej jest treść z systemu."));
      if (step) body.append(make("p", step));
    }
    body.append(make("pre", message || "Program nie zostawił opisu."));
    const facts = make("dl");
    facts.append(
      make("dt", "Źródło"), make("dd", name), make("dt", "Poziom"), make("dd", `${LEVELS[level]}, ${log}`),
      make("dt", size > 1 ? "Kiedy" : "Czas"), make("dd", times.slice(0, MOST_TIMES).map((at) => `${day(at)}, ${exactClock(at)}`).join("; ") + (size > MOST_TIMES ? " i wcześniej" : "")));
    const onTape = make("a", "Pokaż na Timeline", "button");
    onTape.href = `#timeline/${last}-${last}`;
    body.append(facts, onTape);
    box.append(body);
  });
  return box;
}
