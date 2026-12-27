// Slowdown: why the computer is slow now and when it was slow recently.

import { STRENGTHS } from "./issues.js";
import { LOCALE, asIs, ask, button, count, duration, make, plural, program, segments, send, toggle, when } from "./words.js";

const WEEK = 7 * 86_400_000;
const POLL_MS = 10_000;
const FEW = 12;
const FOLLOW_MS = 1500;
const REASONS = { cpu: "CPU at 100%", memory: "RAM almost full", disk: "Disk at 100%", lag: "Freeze" };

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
      } catch { /* the header already says that Blackbox is closed */ }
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
    // The bars stay the same between refreshes, so a change is a motion, not a flicker.
    const old = box.querySelector(".checks");
    table.append(...checks.map((check, i) => row(check, old?.children[i])));
    parts.push(table);
  }
  if (culprits.length) {
    parts.push(make("h3", "Who uses it the most"));
    const list = make("ul", "", "facts");
    list.append(...culprits.map(({ name, uses, usual, front }) => {
      const item = make("li");
      const label = make("span", program(name)[0]);
      if (front) label.append(make("small", " in the foreground"));
      const value = make("b", uses);
      if (usual) value.append(make("small", ` usually ${usual}`));
      item.append(label, value);
      return item;
    }));
    const more = make("p");
    const link = make("a", "Close something in Processes");
    link.href = "#apps/processes";
    more.append(link);
    parts.push(list, more);
  }
  if (causes.length) {
    parts.push(make("h3", "What may be causing it"));
    parts.push(...causes.map(({ text, strength, why }) => {
      const item = make("p", "", "reason");
      item.append(make("b", text), make("small", STRENGTHS[strength][0]), make("span", why));
      return item;
    }));
  }
  if (steps.length) {
    parts.push(make("h3", "What you can do"));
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
  line.append(make("span", title), bar, make("b", value), make("small", [usual && `usually ${usual}`, note].filter(Boolean).join(", ")));
  return line;
}

function history(box, times) {
  box.append(make("h2", times.length ? `Last 7 days: ${plural(times.length, "time", "times")}` : "Last 7 days"));
  if (!times.length) {
    box.append(make("p", "Blackbox hasn't recorded a moment when the computer couldn't keep up.", "dim"));
    return;
  }
  const rows = times.map(({ from, to, reason, culprit, front, lag }) => {
    const link = make("a", "", "moment");
    link.href = `#timeline/${from}-${to}`;
    const text = make("span");
    text.append(make("b", culprit && reason !== "lag" ? `${REASONS[reason]}: ${program(culprit)[0]}` : REASONS[reason]));
    const facts = [lag >= 500 && `${small(lag / 1000)} s delay`, front && `${program(front)[0]} on screen`].filter(Boolean);
    if (facts.length) text.append(make("small", facts.join(", ")));
    link.append(make("time", when(from)), text, make("span", to - from >= 1000 ? duration(to - from) : "moment", "dim"));
    return link;
  });
  box.append(...rows.slice(0, FEW));
  if (rows.length > FEW) {
    const more = make("button", `Show ${plural(rows.length - FEW, "earlier one", "earlier ones")}`);
    more.type = "button";
    more.addEventListener("click", () => more.replaceWith(...rows.slice(FEW)));
    box.append(more);
  }
}

/* Catch a freeze */

const small = (value) => value.toLocaleString(LOCALE, { maximumFractionDigits: value < 10 ? 1 : 0 });

async function freeze(box, alive) {
  clearTimeout(following);
  const { running, percent, failure, minutes: lengths, admin, report, watch } = await ask("freeze");
  if (!alive()) return;
  const again = () => alive() && freeze(box, alive);
  const parts = [make("h2", "Catch a freeze in the act")];
  if (running) {
    const gauge = make("div", "", percent < 0 ? "gauge waiting" : "gauge");
    const fill = make("i");
    if (percent >= 0) fill.style.transform = `scaleX(${percent / 100})`;
    gauge.append(fill);
    parts.push(make("p", percent < 0 ? "Waiting for administrator approval." : "Recording. Now do what usually brings on the freeze. You can close the window.", "working"), gauge, button("Finish and show the result", async () => { await send("freeze", 0); again(); }));
    box.replaceChildren(...parts);
    following = setTimeout(() => again()?.catch?.(() => {}), FOLLOW_MS);
    return;
  }
  if (watch) parts.push(...always(watch, again));
  parts.push(make("h3", "Record by hand"));
  parts.push(make("p", `For a few minutes it measures drivers and disks far more closely than usual and names what was blocking the computer.${admin ? " Windows will ask for administrator approval." : ""}`, "dim"));
  if (failure) parts.push(make("p", failure, "alarm"));
  const row = make("div", "", "actions");
  row.append(segments("freeze-minutes", lengths.map((value) => [value, `${value} min`]), minutes, (value) => (minutes = value)), button(report ? "Record again" : "Record", async () => { await send("freeze", minutes); again(); }));
  parts.push(row);
  if (report) parts.push(caught(report));
  box.replaceChildren(...parts);
  if (watch?.state.step) following = setTimeout(() => again()?.catch?.(() => {}), FOLLOW_MS);
}

/** Catching freezes by itself, like a flight recorder: the last seconds stay in memory and only a real freeze is written down. */
function always({ state, caught: size }, again) {
  const { on, running, admin, outdated, problem, step, failure } = state;
  const parts = [];
  const note = admin ? "A small service listens all the time and writes something down only when the computer really stops. It names the driver or disk that was working then. Windows asks for approval once."
    : "Blackbox listens all the time and writes something down only when the computer really stops. It names the program or disk that was working then.";
  const line = toggle("Catch freezes by itself", note, on, async (value) => { await send("freeze/watch", value); again(); });
  if (step) for (const input of line.querySelectorAll("input")) input.disabled = true;
  parts.push(line);
  if (step) parts.push(make("p", step, "working"));
  if (failure) parts.push(make("p", failure, "alarm"));
  if (on && !step) {
    if (problem) parts.push(make("p", problem, "alarm"));
    if (outdated) parts.push(make("p", "The service comes from a different Blackbox version."), button("Update it", async () => { await send("freeze/watch", true); again(); }));
    if (size) {
      const found = make("p", `Caught so far: ${count(size)}. `);
      const link = make("a", "See them in Issues");
      link.href = "#issues";
      found.append(link);
      parts.push(found);
    } else if (running) parts.push(make("p", "It is listening. Nothing has frozen so far.", "dim"));
  }
  return parts;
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
  details.append(make("summary", "All measurements"));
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
  table("Hitches", ["When", "How long", "What was running then"], stalls.map((stall) => [new Date(stall.at).toLocaleTimeString(LOCALE), `${small(stall.took)} ms`, stall.with.join("; ") || "none of the things measured"]));
  table("Drivers", ["File", "Longest", "Over 1 ms", "CPU"], drivers.map((one) => [asIs(one.name), `${small(one.longest)} ms`, count(one.late), `${small(one.share)}%`]));
  table("Disks", ["Disk", "Longest", "Average", "Who was waiting"], disks.map((one) => [asIs(one.name), `${small(one.longest)} ms`, `${small(one.average)} ms`, one.program || ""]));
  table("Waiting for the disk", ["Program", "Total"], programs.map((one) => [asIs(one.name), `${small(one.waits)} s`]));
  if (problem) details.append(make("p", problem));
  if (lost) details.append(make("p", `The system didn't deliver ${count(lost)} events in time, so something may have slipped through.`));
  box.append(details);
  return box;
}
