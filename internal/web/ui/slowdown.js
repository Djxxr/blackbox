// Slowdown: czemu komputer muli teraz i kiedy mulił ostatnio.

import { STRENGTHS } from "./issues.js";
import { LOCALE, ask, button, count, duration, segments, send, make, plural, program, when } from "./words.js";

const WEEK = 7 * 86_400_000;
const POLL_MS = 10_000;
const FEW = 12;
const FOLLOW_MS = 1500;
const REASONS = { cpu: "CPU na 100%", memory: "RAM prawie pełny", disk: "Dysk na 100%", lag: "Freeze" };

let polling = 0;

let following = 0;
let minutes = 5;

export function hideSlowdown() {
  clearTimeout(polling);
  clearTimeout(following);
}

export async function showSlowdown(show, alive) {
  const to = Date.now();
  const [verdict, times] = await Promise.all([ask("slowdown"), ask("slowtimes", { from: to - WEEK, to })]);
  if (!alive()) return;
  const box = make("article");
  const past = make("article");
  const hunt = make("article", "", "hunt");
  show(verdict.title, box, hunt, past);
  freeze(hunt, alive).catch((error) => hunt.replaceChildren(make("p", error.message, "alarm")));
  render(box, verdict);
  history(past, times);
  const again = async () => {
    if (!alive()) return;
    if (!document.hidden) {
      try {
        const fresh = await ask("slowdown");
        if (!alive()) return;
        document.getElementById("advice").textContent = fresh.title;
        render(box, fresh);
      } catch { /* o zamkniętym Blackboxie mówi już nagłówek */ }
    }
    polling = setTimeout(again, POLL_MS);
  };
  clearTimeout(polling);
  polling = setTimeout(again, POLL_MS);
}

function render(box, { meaning, checks, culprits, causes, steps, unknown }) {
  const parts = [make("p", meaning, "meaning")];
  if (checks.length) {
    const table = make("div", "", "checks");
    // Paski zostają te same między odświeżeniami, więc zmiana jest ruchem, a nie mignięciem.
    const old = box.querySelector(".checks");
    table.append(...checks.map((check, i) => row(check, old?.children[i])));
    parts.push(table);
  }
  if (culprits.length) {
    parts.push(make("h3", "Kto używa tego najwięcej"));
    const list = make("ul", "", "facts");
    list.append(...culprits.map(({ name, uses, usual, front }) => {
      const item = make("li");
      const label = make("span", program(name)[0]);
      if (front) label.append(make("small", " na pierwszym planie"));
      const value = make("b", uses);
      if (usual) value.append(make("small", ` zwykle ${usual}`));
      item.append(label, value);
      return item;
    }));
    const more = make("p");
    const link = make("a", "Zamknij coś w Processes");
    link.href = "#apps/processes";
    more.append(link);
    parts.push(list, more);
  }
  if (causes.length) {
    parts.push(make("h3", "Co może być przyczyną"));
    parts.push(...causes.map(({ text, strength, why }) => {
      const item = make("p", "", "reason");
      item.append(make("b", text), make("small", STRENGTHS[strength][0]), make("span", why));
      return item;
    }));
  }
  if (steps.length) {
    parts.push(make("h3", "Co możesz zrobić"));
    const list = make("ol");
    list.append(...steps.map((step) => make("li", step)));
    parts.push(list);
  }
  if (unknown) parts.push(make("p", unknown, "unknown"));
  box.replaceChildren(...parts);
  requestAnimationFrame(() => {
    for (const bar of box.querySelectorAll(".checks i[data-to]")) bar.style.transform = `scaleX(${bar.dataset.to})`;
  });
}

function row({ title, value, usual, level, full, note }, before) {
  const line = make("div", "", full ? "check full" : "check");
  const bar = make("span", "", "bar-line");
  if (level >= 0) {
    const fill = make("i");
    fill.dataset.to = Math.min(1, level / 1000);
    fill.style.transform = before?.querySelector("i")?.style.transform || "scaleX(0)";
    bar.append(fill);
  } else {
    bar.classList.add("none");
  }
  line.append(make("span", title), bar, make("b", value), make("small", [usual && `zwykle ${usual}`, note].filter(Boolean).join(", ")));
  return line;
}

function history(box, times) {
  box.append(make("h2", times.length ? `Ostatnie 7 dni: ${plural(times.length, "raz", "razy", "razy")}` : "Ostatnie 7 dni"));
  if (!times.length) {
    box.append(make("p", "Blackbox nie zmierzył żadnej chwili, w której komputer by nie nadążał.", "dim"));
    return;
  }
  const rows = times.map(({ from, to, reason, culprit, front, lag }) => {
    const link = make("a", "", "moment");
    link.href = `#timeline/${from}-${to}`;
    const text = make("span");
    text.append(make("b", culprit && reason !== "lag" ? `${REASONS[reason]}: ${program(culprit)[0]}` : REASONS[reason]));
    const facts = [lag >= 500 && `opóźnienie ${(lag / 1000).toFixed(1).replace(".", ",")} s`, front && `na ekranie ${program(front)[0]}`].filter(Boolean);
    if (facts.length) text.append(make("small", facts.join(", ")));
    link.append(make("time", when(from)), text, make("span", to - from >= 1000 ? duration(to - from) : "chwila", "dim"));
    return link;
  });
  box.append(...rows.slice(0, FEW));
  if (rows.length > FEW) {
    const more = make("button", `Pokaż ${plural(rows.length - FEW, "wcześniejszą", "wcześniejsze", "wcześniejszych")}`);
    more.type = "button";
    more.addEventListener("click", () => more.replaceWith(...rows.slice(FEW)));
    box.append(more);
  }
}

/* Złap freeze */

const small = (value) => value.toLocaleString(LOCALE, { maximumFractionDigits: value < 10 ? 1 : 0 });

async function freeze(box, alive) {
  clearTimeout(following);
  const { running, percent, failure, minutes: lengths, admin, report } = await ask("freeze");
  if (!alive()) return;
  const again = () => alive() && freeze(box, alive);
  const parts = [make("h2", "Złap freeze na gorącym uczynku")];
  if (running) {
    const gauge = make("div", "", percent < 0 ? "gauge waiting" : "gauge");
    const fill = make("i");
    if (percent >= 0) fill.style.transform = `scaleX(${percent / 100})`;
    gauge.append(fill);
    parts.push(make("p", percent < 0 ? "Czekam na zgodę administratora." : "Nagrywam. Rób teraz to, przy czym zwykle pojawia się freeze. Okno możesz zamknąć.", "working"), gauge, button("Zakończ i pokaż wynik", async () => { await send("freeze", 0); again(); }));
    box.replaceChildren(...parts);
    following = setTimeout(() => again()?.catch?.(() => {}), FOLLOW_MS);
    return;
  }
  parts.push(make("p", `Przez parę minut mierzy sterowniki i dyski dużo dokładniej niż zwykle i podaje nazwę tego, co blokowało komputer.${admin ? " Windows zapyta o zgodę administratora." : ""}`, "dim"));
  if (failure) parts.push(make("p", failure, "alarm"));
  const row = make("div", "", "actions");
  row.append(segments("freeze-minutes", lengths.map((value) => [value, `${value} min`]), minutes, (value) => (minutes = value)), button(report ? "Nagraj jeszcze raz" : "Nagraj", async () => { await send("freeze", minutes); again(); }));
  parts.push(row);
  if (report) parts.push(caught(report));
  box.replaceChildren(...parts);
}

function caught({ at, seconds, drivers, disks, programs, stalls, problem, lost, verdict }) {
  const box = make("div", "", "caught");
  box.append(make("h3", verdict.title), make("small", `${when(Date.parse(at))}, ${duration(seconds * 1000)}`));
  const facts = make("ul", "", "known");
  facts.append(...verdict.facts.map((fact) => make("li", fact)));
  box.append(facts, make("p", verdict.guess, "unknown"));
  if (verdict.steps.length) {
    const steps = make("ol");
    steps.append(...verdict.steps.map((step) => make("li", step)));
    box.append(steps);
  }
  const details = make("details");
  details.append(make("summary", "Wszystkie pomiary"));
  const table = (title, head, rows) => {
    if (!rows.length) return;
    const node = make("table");
    const top = make("tr");
    top.append(...head.map((text) => make("th", text)));
    node.append(top, ...rows.map((cells) => {
      const line = make("tr");
      line.append(...cells.map((text) => make("td", text)));
      return line;
    }));
    details.append(make("h3", title), node);
  };
  table("Zacięcia", ["Kiedy", "Jak długo", "Co wtedy trwało"], stalls.map((stall) => [new Date(stall.at).toLocaleTimeString(LOCALE), `${small(stall.took)} ms`, stall.with.join("; ") || "nic z mierzonych rzeczy"]));
  table("Sterowniki", ["Plik", "Najdłużej", "Ponad 1 ms", "CPU"], drivers.map((one) => [one.name, `${small(one.longest)} ms`, count(one.late), `${small(one.share)}%`]));
  table("Dyski", ["Dysk", "Najdłużej", "Średnio", "Kto czekał"], disks.map((one) => [one.name, `${small(one.longest)} ms`, `${small(one.average)} ms`, one.program || ""]));
  table("Czekały na dysk", ["Program", "Łącznie"], programs.map((one) => [one.name, `${small(one.waits)} s`]));
  if (problem) details.append(make("p", problem));
  if (lost) details.append(make("p", `System nie zdążył przekazać ${count(lost)} zdarzeń, więc coś mogło umknąć.`));
  box.append(details);
  return box;
}
