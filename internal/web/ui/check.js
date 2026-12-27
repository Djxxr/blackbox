// Check: co na tym komputerze naprawdę warto poprawić, a co jest w porządku.

import { ask, button, group, make, plural, send } from "./words.js";

export async function check(show, alive) {
  show("Checking the computer");
  const [findings, { history }] = await Promise.all([ask("check"), ask("tune")]);
  if (!alive()) return;
  const by = (...tones) => findings.filter(({ tone }) => tones.includes(tone));
  const todo = by("first", "advice");
  const parts = [];
  if (todo.length) parts.push(group("What's worth doing", "Most important first. Every item comes from what is on this computer, not from a generic list of tips.", ...todo.map(finding)));
  const info = by("info");
  if (info.length) parts.push(group("Good to know", "", ...info.map(finding)));
  const good = by("good");
  if (good.length) parts.push(group("All fine", "", ...good.map(finding)));
  const active = new Set(history.filter(({ undone }) => undone.startsWith("0001")).map(({ item }) => item));
  if (active.size) {
    const link = make("a", "View and undo in Tuning");
    link.href = "#optimize/tuning";
    parts.push(group("Your changes", `Changed by Blackbox: ${plural(active.size, "setting", "settings")}.`, link));
  }
  show(todo.length ? `${plural(todo.length, "thing", "things")} to improve` : "Nothing urgent to improve", ...parts);
}

function finding({ tone, title, text, link, label }) {
  const row = make("div", "", `finding ${tone}`);
  const body = make("div");
  body.append(make("b", title), make("p", text));
  row.append(body);
  if (link.startsWith("#")) {
    const go = make("a", label, "button");
    go.href = link;
    row.append(go);
  } else if (link) {
    row.append(button(label, () => send("screen", link)));
  }
  return row;
}
