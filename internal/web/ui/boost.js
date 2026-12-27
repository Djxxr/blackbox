// Games: FPS bez dotykania gry, powody przycięć i profil każdej gry. Po grze wszystko wraca.

import { ask, button, confirm, count, duration, group, make, memory, plural, program, segments, send, toggle, when } from "./words.js";

const MOST_QUIET = 14;
const FANS = [["", "Bez zmian"], ["silent", "Silent"], ["normal", "Normal"], ["gaming", "Gaming"]];
const SVG = "http://www.w3.org/2000/svg";
const SHOWN = 5;

let opened = 0;
let watching = 0;

export const hideBoost = () => clearTimeout(watching);

export async function boost(show, alive) {
  clearTimeout(watching);
  const [{ config, active, games: guessed, usage, canQuiet, canPlan }, played] = await Promise.all([ask("boost"), ask("games")]);
  if (!alive()) return;
  config.games ??= [];
  config.quiet ??= [];
  config.except ??= {};
  const again = () => alive() && boost(show, alive);
  const save = async (change) => {
    await send("boost", { ...config, ...change });
    Object.assign(config, change);
  };
  const flip = (list, name, on) => (on ? [...new Set([...list, name])] : list.filter((other) => other !== name));

  const parts = [];
  if (active) {
    const done = [active.plan && "plan zasilania jest szybszy", active.quiet?.length && `ustępują: ${[...new Set(active.quiet.map(({ name }) => program(name)[0]))].join(", ")}`].filter(Boolean);
    parts.push(make("p", `${program(active.game)[0]} działa od ${duration(Date.now() - Date.parse(active.since))}${done.length ? `, a ${done.join(" i ")}` : ""}. Po zamknięciu gry wszystko wróci.`, "unknown"));
  }
  parts.push(results(played, again));

  const names = [...new Set([...config.games, ...guessed])];
  const add = make("form", "", "adder");
  const field = make("input");
  Object.assign(field, { placeholder: "Nazwa pliku, np. cs2.exe", maxLength: 200, spellcheck: false });
  field.setAttribute("aria-label", "Nazwa pliku gry");
  field.setAttribute("list", "programs-known");
  const known = make("datalist");
  known.id = "programs-known";
  known.append(...usage.filter(({ used }) => used).map(({ name }) => Object.assign(make("option"), { value: name })));
  const plus = button("Dodaj", async () => {
    const name = field.value.trim();
    if (!name) return;
    await save({ games: flip(config.games, name, true), quiet: flip(config.quiet, name, false) });
    again();
  });
  add.addEventListener("submit", (event) => {
    event.preventDefault();
    plus.click();
  });
  add.append(field, known, plus);

  const rows = names.map((name) => {
    const on = config.games.includes(name);
    const box = make("div", "", "game");
    box.append(toggle(program(name)[0], name, on, async (value) => {
      await save({ games: flip(config.games, name, value), quiet: flip(config.quiet, name, false) });
      again();
    }));
    if (!on) return box;
    const own = config.except[name] ?? {};
    const except = (key) => async (value) => save({ except: { ...config.except, [name]: { ...config.except[name], [key]: !value } } });
    const rules = make("div", "", "rules");
    if (canPlan && config.plan) rules.append(toggle("Szybki plan zasilania", "", !own.plan, except("plan")));
    if (canQuiet && config.quiet.length) rules.append(toggle("Programy w tle ustępują", "", !own.quiet, except("quiet")));
    if (played.fans) {
      const row = make("div", "", "toggle");
      const text = make("span");
      text.append(make("b", "Wentylatory"));
      row.append(text, segments(`fans-${name}`, FANS, played.fans[name] ?? "", (profile) => send("games/fans", { game: name, profile }).catch((error) => text.append(make("small", error.message, "alarm")))));
      rules.append(row);
    }
    box.append(rules);
    return box;
  });
  parts.push(group("Profile gier", "Działają tylko dla włączonych gier i tylko w trakcie grania. Samej gry Blackbox nie dotyka. Najwięcej zyskasz, gdy CPU jest zajęty przez coś w tle. Jeśli ogranicza Cię GPU, FPS się nie zmieni.",
    toggle("Game boost", guessed.length || config.games.length ? "Przestawia komputer na czas gry i przywraca go po niej." : "Blackbox podpowie gry, gdy trochę pograsz. Możesz też dodać je po nazwie pliku.", config.on, async (on) => { await save({ on }); again(); }),
    ...(canPlan ? [toggle("Szybki plan zasilania", "Domyślnie dla każdej gry z listy.", config.plan, async (plan) => { await save({ plan }); again(); })] : []), ...rows, add));

  if (canQuiet) {
    const others = usage.filter(({ name }) => !config.games.includes(name)).slice(0, MOST_QUIET);
    const listed = [...new Set([...config.quiet, ...others.map(({ name }) => name)])];
    const cost = Object.fromEntries(usage.map((row) => [row.name, row.mem]));
    parts.push(group("Co ma ustępować", "Dostaną Efficiency mode, czyli CPU dopiero wtedy, gdy gra go nie potrzebuje. Nie wybieraj programu do rozmów ani nagrywania, bo dźwięk albo obraz może się przycinać.",
      ...(listed.length ? listed.map((name) => toggle(program(name)[0], cost[name] ? `Zwykle ${memory(cost[name])} RAM-u` : name, config.quiet.includes(name), (on) => save({ quiet: flip(config.quiet, name, on) }))) : [make("p", "Lista pojawi się po kilku godzinach nagrywania.", "dim")])));
  }
  const [last] = played.sessions;
  show(active ? `${program(active.game)[0]} działa` : last ? `${program(last.game)[0]}: ${count(last.average)} FPS, a w najgorszych chwilach ${count(last.low1)}` : "Gry", ...parts);
  if (played.once || played.running) watching = setTimeout(() => again()?.catch?.(() => {}), 5000);
}

/* FPS */

function results({ sessions, supported, on, running, denied, once, failure }, again) {
  const box = group("FPS", supported ? "Liczy klatki ze zdarzeń, które Windows i tak zapisuje. Nic nie trafia do gry, więc nie ma overlaya ani niczego, co mogłoby zainteresować anti-cheat." : "Na Linuksie klatki podaje tylko MangoHud. Włącz w nim logowanie (output_folder i autostart_log), a Blackbox pokaże tu wyniki i poszuka powodów przycięć.");
  if (failure) box.append(make("p", failure, "alarm"));
  if (supported) {
    if (once) {
      const row = make("div", "", "actions");
      row.append(make("p", "Mierzę. Zagraj, a po wyjściu z gry wynik pojawi się tutaj.", "working"), button("Zakończ pomiar", async () => { await send("games/measure", false); setTimeout(again, 1500); }));
      box.append(row);
    } else {
      box.append(toggle("Mierz każdą grę", running ? "Teraz mierzy." : "Sam włącza się przy znanych grach i wyłącza po nich.", on, async (value) => { await send("settings", { frames: value }); again(); }));
      if (on && denied) {
        const row = make("div", "", "unknown");
        row.append(make("p", "Windows pozwala na to tylko administratorom i grupie „Użytkownicy dzienników wydajności”. Możesz dopisać do niej swoje konto. Zadziała po ponownym zalogowaniu i da się to cofnąć."), button("Dopisz moje konto", async (node) => {
          await send("games/allow", true);
          node.textContent = "Gotowe, wyloguj się i zaloguj";
        }));
        box.append(row);
      }
      const row = make("div", "", "actions");
      row.append(button("Zmierz tylko teraz", async () => { await send("games/measure", true); again(); }), make("small", "Jednorazowo, za zgodą administratora."));
      box.append(row);
    }
  }
  if (!sessions.length) return box;
  opened = sessions.some(({ from }) => from === opened) ? opened : sessions[0].from;
  const table = make("table", "", "played");
  const head = make("tr");
  head.append(...["Gra", "Średni FPS", "1% low", "Przycięcia"].map((text) => make("th", text)));
  table.append(head);
  for (const session of sessions.slice(0, 30)) {
    const row = make("tr", "", session.from === opened ? "opened" : "");
    const name = make("td");
    const open = button(program(session.game)[0], async () => { opened = session.from; again(); }, "open");
    name.append(open, make("small", `${when(session.from)}, ${duration(session.played * 1000)}`));
    row.append(name, make("td", count(session.average)), make("td", count(session.low1)), make("td", session.many ? count(session.many) : "brak"));
    table.append(row);
    if (sessions.indexOf(session) >= SHOWN && session.from !== opened) row.hidden = true;
  }
  box.append(table);
  if (sessions.length > SHOWN) {
    const more = button("Pokaż starsze", async (node) => {
      for (const row of table.querySelectorAll("tr[hidden]")) row.hidden = false;
      node.remove();
    });
    box.append(more);
  }
  box.append(detail(sessions.find(({ from }) => from === opened), sessions, again));
  return box;
}

function detail(session, sessions, again) {
  const { game, average, low1, low01, line, stutters, many, causes, lost, played } = session;
  const box = make("div", "", "session");
  box.append(make("h3", `${program(game)[0]}, ${when(session.from).toLowerCase()}`));
  const facts = make("dl", "", "vitals");
  for (const [name, value] of [["Średnio", `${count(average)} FPS`], ["1% low", `${count(low1)} FPS`], ["0,1% low", `${count(low01)} FPS`], ["Przycięcia", many ? `${count(many)} (${count((many / played) * 600)} na 10 min)` : "brak"]]) {
    const pair = make("div");
    pair.append(make("dt", name), make("dd", value));
    facts.append(pair);
  }
  box.append(facts, chart(line, stutters));
  const before = sessions.filter((one) => one.game === game && one.from < session.from).slice(0, 5);
  if (before.length) {
    const usual = before.reduce((sum, one) => sum + one.low1, 0) / before.length;
    const change = (low1 / usual - 1) * 100;
    box.append(make("p", Math.abs(change) < 8 ? `1% low jest takie jak zwykle w tej grze (${count(usual)}).` : `1% low jest o ${count(Math.abs(change))}% ${change > 0 ? "lepsze" : "gorsze"} niż średnio w ${plural(before.length, "poprzedniej grze", "poprzednich grach", "poprzednich grach")} (${count(usual)}).`));
  }
  if (many) {
    const found = causes.reduce((sum, one) => sum + one.count, 0);
    const list = make("ul", "", "facts");
    for (const { text, count: size } of causes) {
      const row = make("li");
      row.append(make("span", text[0].toUpperCase() + text.slice(1)), make("b", count(size)));
      list.append(row);
    }
    const rest = stutters.length - found;
    if (rest > 0) {
      const row = make("li");
      row.append(make("span", stutters.some(({ known, cause }) => !known && !cause) ? "Nieznany powód, w części tych chwil Blackbox nie nagrywał" : "Nieznany powód. W systemie nic wtedy nie odstawało, więc najczęściej to sama gra: ładowanie, shadery albo jej silnik", "dim"), make("b", count(rest)));
      list.append(row);
    }
    box.append(make("h3", "Co działo się podczas przycięć"), list, make("p", "To zbieżność w czasie, a nie dowód. Pomiar systemu jest co 2 sekundy, więc krótki winny mógł umknąć. Dokładniej pokaże go „Złap freeze” w Slowdown.", "unknown"));
  }
  if (lost) box.append(make("p", `System nie zdążył oddać ${count(lost)} zdarzeń, więc prawdziwy FPS mógł być trochę wyższy.`, "dim"));
  box.append(make("p", "1% low to średni FPS z najwolniejszego procenta klatek. Ładowania i pauzy dłuższe niż 1,5 s się nie liczą.", "dim"), button("Usuń ten pomiar", async () => {
    if (!(await confirm("Usunąć pomiar?", "Zniknie tylko ten wynik.", "Usuń"))) return;
    await send("games/forget", { game, from: session.from });
    again();
  }));
  return box;
}

function chart(line, stutters) {
  const [width, height] = [1000, 150];
  const box = make("div", "", "fps");
  const svg = document.createElementNS(SVG, "svg");
  svg.setAttribute("viewBox", `0 0 ${width} ${height}`);
  svg.setAttribute("preserveAspectRatio", "none");
  svg.setAttribute("role", "img");
  svg.setAttribute("aria-label", "FPS w trakcie gry");
  const most = Math.max(...line.map(({ fps }) => fps)) * 1.08;
  const [from, to] = [line[0].at, line.at(-1).at];
  const x = (at) => ((at - from) / Math.max(1, to - from)) * width;
  const y = (fps) => height - (fps / most) * height;
  const add = (name, d) => {
    const path = document.createElementNS(SVG, "path");
    path.setAttribute("class", name);
    path.setAttribute("d", d);
    svg.append(path);
  };
  // Pas od najgorszej klatki do średniej: im szerszy, tym mniej płynnie.
  add("spread", `${line.map(({ at, fps }, i) => `${i ? "L" : "M"}${x(at).toFixed(1)} ${y(fps).toFixed(1)}`).join("")}${[...line].reverse().map(({ at, worst }) => `L${x(at).toFixed(1)} ${y(worst).toFixed(1)}`).join("")}Z`);
  add("average", line.map(({ at, fps }, i) => `${i ? "L" : "M"}${x(at).toFixed(1)} ${y(fps).toFixed(1)}`).join(""));
  const marks = stutters.filter(({ took }) => took >= 50).slice(0, 80);
  if (marks.length) add("marks", marks.map(({ at }) => `M${x(at).toFixed(1)} ${height}v-9`).join(""));
  box.append(svg, make("span", `${count(most)}`), make("span", "0"), make("small", `Linia to średni FPS, pas sięga do najgorszej klatki${marks.length ? ", kreski na dole to przycięcia od 50 ms" : ""}.`));
  return box;
}
