// Tuning: system settings with a description, an honest effect and undo.
// Changes are gathered first and saved together, so Windows asks for approval at most once.

import { enter } from "./motion.js";
import { LOCALE, ask, button, choice, group, make, plural, segments, send, share, toggle, when } from "./words.js";

const EFFECTS = { real: "Noticeable effect", small: "Small effect", taste: "Matter of taste", steady: "For stability" };
const FILTERS = [["all", "All"], ["hints", "Suggested"], ["real", "Noticeable"]];
const NEVER = [
  ["Cleaning RAM and the registry", "Free RAM speeds nothing up, and the registry doesn't slow down with more entries. But it's easy to break something."],
  ["Turning off Defender, updates and Memory Integrity", "The gain is small, and the computer is left unprotected."],
  ["Secret tweaks for ping and FPS", "TCP tweaks, disabling HPET or “priority for games” make no difference in tests, or do harm."],
];

let filter = "all";
const pending = new Map();

export async function tuning(show, alive) {
  pending.clear();
  const state = await ask("tune");
  if (alive()) render(show, alive, state);
}

function render(show, alive, state) {
  const { items, history } = state;
  const hints = items.filter(({ suggested, current }) => suggested && suggested !== current);
  const bar = make("div", "", "pending");
  bar.hidden = true;
  const redraw = (fresh) => alive() && render(show, alive, fresh);

  const refresh = (animated = true) => {
    const was = bar.hidden;
    bar.hidden = !pending.size;
    if (!pending.size) return;
    const changed = [...pending.keys()].map((id) => items.find((item) => item.id === id));
    const notes = [
      changed.some(({ admin }) => admin) && "The system will ask for administrator approval.",
      changed.some(({ needs }) => needs === "restart") && "Some of it works only after a restart.",
    ].filter(Boolean);
    const text = make("span", `${plural(pending.size, "change is waiting", "changes are waiting")} to be saved. ${notes.join(" ")}`);
    const drop = button("Discard", () => {
      pending.clear();
      render(show, alive, state);
    });
    const save = button("Save", async () => {
      save.textContent = "Saving";
      try {
        const fresh = await send("tune", [...pending].map(([id, value]) => ({ id, value })));
        pending.clear();
        redraw(fresh);
      } catch (error) {
        // Some of the changes may have succeeded, so the list is read again.
        const fresh = await ask("tune");
        pending.clear();
        redraw(fresh);
        document.querySelector("#bench .trouble-note")?.remove();
        const note = make("p", error.message, "trouble-note alarm");
        document.getElementById("bench").prepend(note);
      }
    }, "main");
    bar.replaceChildren(text, drop, save);
    if (was && animated) enter(bar, { y: 24 });
  };

  const stage = (item, value) => {
    if (value === item.current) pending.delete(item.id);
    else pending.set(item.id, value);
    refresh();
  };

  const visible = items.filter((item) => filter === "all" || (filter === "hints" ? hints.includes(item) : item.effect === "real"));
  const groups = Map.groupBy(visible, (item) => item.group);
  const head = make("div", "", "row");
  head.append(segments("tuning-filter", FILTERS, filter, (value) => {
    filter = value;
    render(show, alive, state);
    refresh(false);
  }));
  if (hints.length) {
    head.append(button(`Tick suggested (${hints.length})`, () => {
      for (const { id, suggested } of hints) pending.set(id, suggested);
      render(show, alive, state);
    }));
  }
  const parts = [head];
  for (const [title, members] of groups) parts.push(group(title, title === "Services" ? "Programs that Windows runs in the background without a window. Only those that are safe to turn off are listed." : "", ...members.map((item) => row(item, stage))));
  if (!visible.length) parts.push(make("p", filter === "hints" ? "All suggested settings are already on." : "Nothing here.", "dim"));
  if (history.length) parts.push(past(history, redraw));
  parts.push(never(), bar);
  const active = new Set(history.filter(({ undone }) => undone.startsWith("0001")).map(({ item }) => item)).size;
  show(active ? `Changed by Blackbox: ${plural(active, "setting", "settings")}` : "Settings that make a difference", ...parts);
  refresh(false);
}

function row(item, stage) {
  const { id, title, note, cost, effect, options, current, suggested, needs } = item;
  const chosen = pending.get(id) ?? current;
  const label = (value) => options.find((option) => option.value === value)?.label ?? "other value";
  const text = [note, cost].filter(Boolean).join(" ");
  const line = options.length === 2 && options[0].value === "on" && !current.startsWith("raw:")
    ? toggle(title, text, chosen === "on", async (on) => stage(item, on ? "on" : "off"))
    : choice(title, text, `tune-${id}`, options.map(({ value, label: name }) => [value, name]), chosen, (value) => stage(item, value));
  line.classList.toggle("tall", options.length > 2);
  const facts = [
    EFFECTS[effect], suggested && suggested !== current && `Suggested: ${label(suggested).toLowerCase()}`,
    current.startsWith("raw:") && "Set differently now, by another program", needs === "restart" && "Needs a restart",
  ].filter(Boolean);
  const tags = make("em", "", "tags");
  tags.append(...facts.map((fact, i) => make("span", fact, i === 0 && effect === "real" ? "strong" : "")));
  line.querySelector("span").append(tags);
  return line;
}

function past(history, redraw) {
  const active = history.filter(({ undone }) => undone.startsWith("0001"));
  const box = group("Change history", "Blackbox remembers the value from before every change and can bring it back.");
  const undo = async (ids) => redraw(await send("tune/undo", ids));
  if (active.length > 1) box.append(button("Undo all", () => undo(active.map(({ id }) => id))));
  for (const { id, title, at, labels, undone } of history) {
    const line = make("div", "", "toggle");
    const text = make("span");
    const back = !undone.startsWith("0001");
    text.append(make("b", title), make("small", `${when(Date.parse(at))}, from “${labels[0]}” to “${labels[1]}”${back ? `. Undone: ${when(Date.parse(undone), true)}` : ""}`));
    const tools = make("span", "", "buttons");
    if (!back) {
      tools.append(button("Before and after", async (node) => {
        const answer = compare(await ask("effect", { at: Date.parse(at) }));
        text.querySelector(".effect")?.remove();
        text.append(answer);
        enter(answer, { y: -6 });
        node.hidden = true;
      }), button("Undo", () => undo([id])));
    }
    line.append(text, tools);
    box.append(line);
  }
  return box;
}

const freezes = (value) => value.toLocaleString(LOCALE, { maximumFractionDigits: value < 10 ? 1 : 0 });

function compare({ before, after, ready }) {
  const box = make("div", "", "effect");
  if (!ready) {
    box.append(make("p", "Not enough recordings. It takes about half an hour of use before the change and as much after it."));
    return box;
  }
  const table = make("table");
  const head = make("tr");
  head.append(...["Average", "Before", "After"].map((name) => make("th", name)));
  table.append(head, ...[
    ["RAM", share(before.mem), share(after.mem)], ["CPU", share(before.cpu), share(after.cpu)],
    ["Disk", share(before.disk), share(after.disk)], ["Freezes per 10 hours", freezes(before.freezes), freezes(after.freezes)],
  ].map((cells) => {
    const line = make("tr");
    line.append(...cells.map((cell) => make("td", cell)));
    return line;
  }));
  box.append(table, make("p", "Up to 3 days before the change and up to 3 days after it. The difference may also come from the computer doing something else then.", "dim"));
  return box;
}

function never() {
  const box = make("details");
  box.append(make("summary", "What isn't here and why"));
  for (const [title, why] of NEVER) {
    const line = make("p");
    line.append(make("b", title), make("span", ` ${why}`));
    box.append(line);
  }
  return box;
}
