// Tuning: ustawienia systemu z opisem, uczciwym efektem i cofaniem.
// Zmiany najpierw się zbierają, a zapisują razem, więc Windows pyta o zgodę najwyżej raz.

import { enter } from "./motion.js";
import { LOCALE, ask, button, choice, group, make, plural, segments, send, share, toggle, when } from "./words.js";

const EFFECTS = { real: "Odczuwalny efekt", small: "Mały efekt", taste: "Kwestia gustu", steady: "Dla stabilności" };
const FILTERS = [["all", "Wszystkie"], ["hints", "Sugerowane"], ["real", "Odczuwalne"]];
const NEVER = [
  ["Czyszczenie RAM-u i rejestru", "Wolny RAM niczego nie przyspiesza, a rejestr nie zwalnia od liczby wpisów. Za to łatwo coś zepsuć."],
  ["Wyłączanie Defendera, aktualizacji i Memory Integrity", "Zysk jest mały, a komputer zostaje bez ochrony."],
  ["Sekretne wpisy na ping i FPS", "TCP tweaks, wyłączanie HPET czy „priorytet dla gier” w testach nie dają różnicy albo szkodzą."],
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
      changed.some(({ admin }) => admin) && "System zapyta o zgodę administratora.",
      changed.some(({ needs }) => needs === "restart") && "Część zadziała po restarcie.",
    ].filter(Boolean);
    const text = make("span", `${plural(pending.size, "zmiana czeka", "zmiany czekają", "zmian czeka")} na zapisanie. ${notes.join(" ")}`);
    const drop = button("Odrzuć", () => {
      pending.clear();
      render(show, alive, state);
    });
    const save = button("Zapisz", async () => {
      save.textContent = "Zapisuję";
      try {
        const fresh = await send("tune", [...pending].map(([id, value]) => ({ id, value })));
        pending.clear();
        redraw(fresh);
      } catch (error) {
        // Część zmian mogła się udać, więc lista jest czytana na nowo.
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
    head.append(button(`Zaznacz sugerowane (${hints.length})`, () => {
      for (const { id, suggested } of hints) pending.set(id, suggested);
      render(show, alive, state);
    }));
  }
  const parts = [head];
  for (const [title, members] of groups) parts.push(group(title, title === "Usługi" ? "Programy, które Windows uruchamia w tle bez okna. Są tu tylko takie, które można bezpiecznie wyłączyć." : "", ...members.map((item) => row(item, stage))));
  if (!visible.length) parts.push(make("p", filter === "hints" ? "Wszystkie sugerowane ustawienia są już włączone." : "Nic tu nie ma.", "dim"));
  if (history.length) parts.push(past(history, redraw));
  parts.push(never(), bar);
  const active = new Set(history.filter(({ undone }) => undone.startsWith("0001")).map(({ item }) => item)).size;
  show(active ? `Zmienione przez Blackboxa: ${plural(active, "ustawienie", "ustawienia", "ustawień")}` : "Ustawienia, które coś zmieniają", ...parts);
  refresh(false);
}

function row(item, stage) {
  const { id, title, note, cost, effect, options, current, suggested, needs } = item;
  const chosen = pending.get(id) ?? current;
  const label = (value) => options.find((option) => option.value === value)?.label ?? "inna wartość";
  const text = [note, cost].filter(Boolean).join(" ");
  const line = options.length === 2 && options[0].value === "on" && !current.startsWith("raw:")
    ? toggle(title, text, chosen === "on", async (on) => stage(item, on ? "on" : "off"))
    : choice(title, text, `tune-${id}`, options.map(({ value, label: name }) => [value, name]), chosen, (value) => stage(item, value));
  line.classList.toggle("tall", options.length > 2);
  const facts = [
    EFFECTS[effect], suggested && suggested !== current && `Sugerowane: ${label(suggested).toLowerCase()}`,
    current.startsWith("raw:") && "Teraz ustawione inaczej, przez inny program", needs === "restart" && "Wymaga restartu",
  ].filter(Boolean);
  const tags = make("em", "", "tags");
  tags.append(...facts.map((fact, i) => make("span", fact, i === 0 && effect === "real" ? "strong" : "")));
  line.querySelector("span").append(tags);
  return line;
}

function past(history, redraw) {
  const active = history.filter(({ undone }) => undone.startsWith("0001"));
  const box = group("Historia zmian", "Blackbox pamięta wartość sprzed każdej zmiany i potrafi do niej wrócić.");
  const undo = async (ids) => redraw(await send("tune/undo", ids));
  if (active.length > 1) box.append(button("Cofnij wszystko", () => undo(active.map(({ id }) => id))));
  for (const { id, title, at, labels, undone } of history) {
    const line = make("div", "", "toggle");
    const text = make("span");
    const back = !undone.startsWith("0001");
    text.append(make("b", title), make("small", `${when(Date.parse(at))}, z „${labels[0]}” na „${labels[1]}”${back ? `. Cofnięte: ${when(Date.parse(undone)).toLowerCase()}` : ""}`));
    const tools = make("span", "", "buttons");
    if (!back) {
      tools.append(button("Przed i po", async (node) => {
        const answer = compare(await ask("effect", { at: Date.parse(at) }));
        text.querySelector(".effect")?.remove();
        text.append(answer);
        enter(answer, { y: -6 });
        node.hidden = true;
      }), button("Cofnij", () => undo([id])));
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
    box.append(make("p", "Za mało nagrań. Potrzebne jest około pół godziny pracy przed zmianą i drugie tyle po niej."));
    return box;
  }
  const table = make("table");
  const head = make("tr");
  head.append(...["Średnio", "Przed", "Po"].map((name) => make("th", name)));
  table.append(head, ...[
    ["RAM", share(before.mem), share(after.mem)], ["CPU", share(before.cpu), share(after.cpu)],
    ["Dysk", share(before.disk), share(after.disk)], ["Freeze na 10 godzin", freezes(before.freezes), freezes(after.freezes)],
  ].map((cells) => {
    const line = make("tr");
    line.append(...cells.map((cell) => make("td", cell)));
    return line;
  }));
  box.append(table, make("p", "Do 3 dni przed zmianą i do 3 dni po niej. Różnica może też wynikać z tego, że komputer robił wtedy co innego.", "dim"));
  return box;
}

function never() {
  const box = make("details");
  box.append(make("summary", "Czego tu nie ma i dlaczego"));
  for (const [title, why] of NEVER) {
    const line = make("p");
    line.append(make("b", title), make("span", ` ${why}`));
    box.append(line);
  }
  return box;
}
