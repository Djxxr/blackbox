// Check: co na tym komputerze naprawdę warto poprawić, a co jest w porządku.

import { ask, button, group, make, plural, send } from "./words.js";

export async function check(show, alive) {
  show("Sprawdzam komputer");
  const [findings, { history }] = await Promise.all([ask("check"), ask("tune")]);
  if (!alive()) return;
  const by = (...tones) => findings.filter(({ tone }) => tones.includes(tone));
  const todo = by("first", "advice");
  const parts = [];
  if (todo.length) parts.push(group("Co warto zrobić", "Od najważniejszego. Każdy punkt wynika z tego, co jest na tym komputerze, a nie z ogólnej listy porad.", ...todo.map(finding)));
  const info = by("info");
  if (info.length) parts.push(group("Dobrze wiedzieć", "", ...info.map(finding)));
  const good = by("good");
  if (good.length) parts.push(group("W porządku", "", ...good.map(finding)));
  const active = new Set(history.filter(({ undone }) => undone.startsWith("0001")).map(({ item }) => item));
  if (active.size) {
    const link = make("a", "Zobacz i cofnij w Tuning");
    link.href = "#optimize/tuning";
    parts.push(group("Twoje zmiany", `Przez Blackboxa zmienione: ${plural(active.size, "ustawienie", "ustawienia", "ustawień")}.`, link));
  }
  show(todo.length ? `${plural(todo.length, "rzecz", "rzeczy", "rzeczy")} do poprawy` : "Nie ma nic pilnego do poprawy", ...parts);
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
