// Games: FPS without touching the game, reasons for stutters and a profile for each game. After the game everything goes back.

import { asIs, ask, button, confirm, count, duration, group, make, memory, plural, program, segments, send, toggle, when } from "./words.js";

const MOST_QUIET = 14;
const FANS = [["", "No changes"], ["silent", "Silent"], ["normal", asIs("Normal")], ["gaming", "Gaming"]];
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
    const done = [active.plan && "the power plan is faster", active.quiet?.length && `giving way: ${[...new Set(active.quiet.map(({ name }) => program(name)[0]))].join(", ")}`].filter(Boolean);
    parts.push(make("p", `${program(active.game)[0]} active since ${duration(Date.now() - Date.parse(active.since))}${done.length ? `, and ${done.join(" and ")}` : ""}. Everything goes back when you close the game.`, "unknown"));
  }
  parts.push(results(played, again));

  const names = [...new Set([...config.games, ...guessed])];
  const add = make("form", "", "adder");
  const field = make("input");
  Object.assign(field, { placeholder: "File name, e.g. cs2.exe", maxLength: 200, spellcheck: false });
  field.setAttribute("aria-label", "Game file name");
  field.setAttribute("list", "programs-known");
  const known = make("datalist");
  known.id = "programs-known";
  known.append(...usage.filter(({ used }) => used).map(({ name }) => Object.assign(make("option"), { value: name })));
  const plus = button("Add", async () => {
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
    if (canPlan && config.plan) rules.append(toggle("Fast power plan", "", !own.plan, except("plan")));
    if (canQuiet && config.quiet.length) rules.append(toggle("Background programs give way", "", !own.quiet, except("quiet")));
    if (played.fans) {
      const row = make("div", "", "toggle");
      const text = make("span");
      text.append(make("b", "Fans"));
      row.append(text, segments(`fans-${name}`, FANS, played.fans[name] ?? "", (profile) => send("games/fans", { game: name, profile }).catch((error) => text.append(make("small", error.message, "alarm")))));
      rules.append(row);
    }
    box.append(rules);
    return box;
  });
  parts.push(group("Game profiles", "They apply only to games you turned on, and only while you play. Blackbox doesn't touch the game itself. You gain the most when something in the background keeps the CPU busy. If the GPU is your limit, FPS won't change.",
    toggle("Game boost", guessed.length || config.games.length ? "Sets the computer up for the game and restores it afterwards." : "Blackbox will suggest games once you have played a little. You can also add them by file name.", config.on, async (on) => { await save({ on }); again(); }),
    ...(canPlan ? [toggle("Fast power plan", "The default for every game on the list.", config.plan, async (plan) => { await save({ plan }); again(); })] : []), ...rows, add));

  if (canQuiet) {
    const others = usage.filter(({ name }) => !config.games.includes(name)).slice(0, MOST_QUIET);
    const listed = [...new Set([...config.quiet, ...others.map(({ name }) => name)])];
    const cost = Object.fromEntries(usage.map((row) => [row.name, row.mem]));
    parts.push(group("What should give way", "They get Efficiency mode, which means CPU time only when the game doesn't need it. Don't pick your voice chat or recording program, because sound or video may stutter.",
      ...(listed.length ? listed.map((name) => toggle(program(name)[0], cost[name] ? `Usually ${memory(cost[name])} of RAM` : name, config.quiet.includes(name), (on) => save({ quiet: flip(config.quiet, name, on) }))) : [make("p", "The list appears after a few hours of recording.", "dim")])));
  }
  const [last] = played.sessions;
  show(active ? `${program(active.game)[0]} is running` : last ? `${program(last.game)[0]}: ${count(last.average)} FPS, and ${count(last.low1)} at its worst` : "Games", ...parts);
  if (played.once || played.running) watching = setTimeout(() => again()?.catch?.(() => {}), 5000);
}

/* FPS */

function results({ sessions, supported, on, running, denied, once, failure }, again) {
  const box = group("FPS", supported ? "Counts frames from events that Windows records anyway. Nothing goes into the game, so there is no overlay and nothing an anti-cheat could care about." : "On Linux only MangoHud reports frames. Turn on logging in it (output_folder and autostart_log), and Blackbox will show the results here and look for the causes of stutters.");
  if (failure) box.append(make("p", failure, "alarm"));
  if (supported) {
    if (once) {
      const row = make("div", "", "actions");
      row.append(make("p", "Measuring. Play, and the result will appear here when you leave the game.", "working"), button("Finish measuring", async () => { await send("games/measure", false); setTimeout(again, 1500); }));
      box.append(row);
    } else {
      box.append(toggle("Measure every game", running ? "Measuring now." : "Turns itself on for known games and off after them.", on, async (value) => { await send("settings", { frames: value }); again(); }));
      if (on && denied) {
        const row = make("div", "", "unknown");
        row.append(make("p", "Windows allows this only for administrators and the “Performance Log Users” group. You can add your account to it. It works after you sign in again and can be undone."), button("Add my account", async (node) => {
          await send("games/allow", true);
          node.textContent = "Done, sign out and back in";
        }));
        box.append(row);
      }
      const row = make("div", "", "actions");
      row.append(button("Measure just once", async () => { await send("games/measure", true); again(); }), make("small", "Once, with administrator approval."));
      box.append(row);
    }
  }
  if (!sessions.length) return box;
  opened = sessions.some(({ from }) => from === opened) ? opened : sessions[0].from;
  const table = make("table", "", "played");
  const head = make("tr");
  head.append(...["Game", "Average FPS", "1% low", "Stutters"].map((text) => make("th", text)));
  table.append(head);
  for (const session of sessions.slice(0, 30)) {
    const row = make("tr", "", session.from === opened ? "opened" : "");
    const name = make("td");
    const open = button(program(session.game)[0], async () => { opened = session.from; again(); }, "open");
    name.append(open, make("small", `${when(session.from)}, ${duration(session.played * 1000)}`));
    row.append(name, make("td", count(session.average)), make("td", count(session.low1)), make("td", session.many ? count(session.many) : "none"));
    table.append(row);
    if (sessions.indexOf(session) >= SHOWN && session.from !== opened) row.hidden = true;
  }
  box.append(table);
  if (sessions.length > SHOWN) {
    const more = button("Show older", async (node) => {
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
  box.append(make("h3", `${program(game)[0]}, ${when(session.from, true)}`));
  const facts = make("dl", "", "vitals");
  for (const [name, value] of [["Average", `${count(average)} FPS`], ["1% low", `${count(low1)} FPS`], ["0.1% low", `${count(low01)} FPS`], ["Stutters", many ? `${count(many)} (${count((many / played) * 600)} per 10 min)` : "none"]]) {
    const pair = make("div");
    pair.append(make("dt", name), make("dd", value));
    facts.append(pair);
  }
  box.append(facts, chart(line, stutters));
  const before = sessions.filter((one) => one.game === game && one.from < session.from).slice(0, 5);
  if (before.length) {
    const usual = before.reduce((sum, one) => sum + one.low1, 0) / before.length;
    const change = (low1 / usual - 1) * 100;
    box.append(make("p", Math.abs(change) < 8 ? `1% low is the same as usual in this game (${count(usual)}).` : `1% low is ${count(Math.abs(change))}% ${change > 0 ? "better" : "worse"} than the average of ${plural(before.length, "previous session", "previous sessions")} (${count(usual)}).`));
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
      row.append(make("span", stutters.some(({ known, cause }) => !known && !cause) ? "Unknown cause, Blackbox wasn't recording for some of these moments" : "Unknown cause. Nothing in the system stood out then, so it is most often the game itself: loading, shaders or its engine", "dim"), make("b", count(rest)));
      list.append(row);
    }
    box.append(make("h3", "What was happening during the stutters"), list, make("p", "This is a match in time, not proof. The system is measured every 2 seconds, so a brief culprit may have slipped through. “Catch a freeze” in Slowdown will show it more precisely.", "unknown"));
  }
  if (lost) box.append(make("p", `The system didn't deliver ${count(lost)} events in time, so the real FPS may have been a little higher.`, "dim"));
  box.append(make("p", "1% low is the average FPS of the slowest one percent of frames. Loading screens and pauses longer than 1.5 s don't count.", "dim"), button("Delete this result", async () => {
    if (!(await confirm("Delete this result?", "Only this result will be deleted.", "Delete"))) return;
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
  svg.setAttribute("aria-label", "FPS during the game");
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
  // A band from the worst frame to the average: the wider it is, the less smooth.
  add("spread", `${line.map(({ at, fps }, i) => `${i ? "L" : "M"}${x(at).toFixed(1)} ${y(fps).toFixed(1)}`).join("")}${[...line].reverse().map(({ at, worst }) => `L${x(at).toFixed(1)} ${y(worst).toFixed(1)}`).join("")}Z`);
  add("average", line.map(({ at, fps }, i) => `${i ? "L" : "M"}${x(at).toFixed(1)} ${y(fps).toFixed(1)}`).join(""));
  const marks = stutters.filter(({ took }) => took >= 50).slice(0, 80);
  if (marks.length) add("marks", marks.map(({ at }) => `M${x(at).toFixed(1)} ${height}v-9`).join(""));
  box.append(svg, make("span", `${count(most)}`), make("span", "0"), make("small", `The line is average FPS, the band reaches down to the worst frame${marks.length ? ", marks at the bottom are stutters of 50 ms or more" : ""}.`));
  return box;
}
