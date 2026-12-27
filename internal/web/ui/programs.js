// Processes: what is running now and what keeps the computer busy every day. A program can be closed or made to give way from here.

import { enter } from "./motion.js";
import { ask, button, confirm, day, make, memory, plural, program, segments, send, share, speed } from "./words.js";

const WEEK = 7 * 86_400_000;
const POLL_MS = 2000;
const ENOUGH = 20; // percent of samples from which a program really works in the background instead of just flashing by
const MOST_ROWS = 25;
const COLUMNS = [["cpu", "CPU", share], ["mem", "RAM", memory], ["disk", "Disk", speed]];

let mode = "now";
let order = "cpu";
let opened = "";
let polling = 0;

export const hidePrograms = () => clearTimeout(polling);

export async function programs(show, alive) {
  clearTimeout(polling);
  const head = make("div", "", "row");
  head.append(segments("programs-mode", [["now", "Now"], ["week", "Weekly average"]], mode, (value) => {
    mode = value;
    programs(show, alive);
  }));
  await (mode === "now" ? live : week)(show, alive, head);
}

async function live(show, alive, head) {
  opened = "";
  const table = make("table", "", "programs");
  const titles = make("tr");
  const body = make("tbody");
  const rows = new Map();
  let state = await ask("programs");
  if (!alive() || mode !== "now") return;
  const heads = COLUMNS.map(([key, name]) => {
    const cell = make("th");
    const sort = make("button", name, "sort");
    sort.type = "button";
    sort.addEventListener("click", () => {
      order = key;
      draw(true);
    });
    cell.append(sort);
    return [key, cell];
  });
  titles.append(make("th", "Program"), ...heads.map(([, cell]) => cell));
  const top = make("thead");
  top.append(titles);
  table.append(top, body);

  const draw = (sorted) => {
    for (const [key, cell] of heads) cell.ariaSort = key === order ? "descending" : "none";
    const list = [...state.programs].sort((a, b) => b[order] - a[order] || b.mem - a.mem || a.name.localeCompare(b.name));
    const present = new Set(list.map(({ name }) => name));
    for (const [name, row] of rows) {
      if (present.has(name)) continue;
      row.remove();
      rows.delete(name);
    }
    for (const item of list) {
      if (!rows.has(item.name)) {
        rows.set(item.name, line(item.name));
        body.append(rows.get(item.name));
      }
      fill(rows.get(item.name), item);
    }
    // Rows stay in place under the cursor, so as not to run away at the moment of a click.
    if (sorted || !(body.matches(":hover") || body.contains(document.activeElement))) {
      const wanted = list.map(({ name }) => rows.get(name));
      wanted.forEach((row, i) => body.children[i] !== row && body.insertBefore(row, body.children[i] ?? null));
    }
    const [first] = list;
    const heading = document.getElementById("advice");
    if (heading && first) heading.textContent = `Running for ${plural(list.length, "program", "programs")}`;
  };

  const refresh = async () => {
    const fresh = await ask("programs");
    if (!alive() || mode !== "now") return;
    state = fresh;
    draw(false);
  };

  function line(name) {
    const row = make("tr");
    const [title, file] = program(name);
    const label = make("td");
    const open = make("button", title, "open");
    open.type = "button";
    if (file) open.append(make("small", file));
    open.append(make("small", "", "state"));
    label.append(open, make("div", "", "tools"));
    row.append(label, ...COLUMNS.map(() => make("td")));
    open.addEventListener("click", () => {
      opened = opened === name ? "" : name;
      for (const [other, node] of rows) tools(node, state.programs.find((item) => item.name === other));
    });
    return row;
  }

  function fill(row, item) {
    COLUMNS.forEach(([key, , format], i) => {
      const cell = row.children[i + 1];
      cell.textContent = item[key] || key === "mem" ? format(item[key]) : "";
      cell.classList.toggle("most", key === order);
    });
    row.querySelector(".state").textContent = [item.quiet && "Efficiency mode"].filter(Boolean).join();
    if (opened === item.name && row.dataset.quiet !== String(item.quiet)) tools(row, item);
  }

  function tools(row, item) {
    const box = row.querySelector(".tools");
    const on = item && opened === item.name;
    row.querySelector(".open").ariaExpanded = String(Boolean(on));
    row.classList.toggle("opened", Boolean(on));
    if (!on) {
      box.replaceChildren();
      return;
    }
    row.dataset.quiet = String(item.quiet);
    const [title] = program(item.name);
    if (item.protected) {
      box.replaceChildren(make("p", "The system needs this program or it protects the system, so Blackbox leaves it alone.", "dim"));
      return;
    }
    const note = make("p", item.count > 1 ? `It has ${plural(item.count, "process", "processes")}.` : "", "dim");
    const end = button("Close", async () => {
      if (!(await confirm(`Close ${title}?`, "The program gets the same request as when you click the X, so it has time to ask about saving.", "Close"))) return;
      const { left } = await send("programs", { name: item.name, action: "end" });
      await refresh();
      if (left) {
        note.textContent = "It didn't close by itself. It may be waiting for an answer about saving, or it runs without a window.";
        force.hidden = false;
      }
    });
    const force = button("Force close", async () => {
      if (!(await confirm(`Force ${title} to close?`, "The program ends immediately and everything unsaved is lost.", "Force"))) return;
      const { left } = await send("programs", { name: item.name, action: "force" });
      if (left) note.textContent = "The system didn't allow all of its processes to be closed.";
      await refresh();
    });
    force.hidden = true;
    const buttons = make("div", "", "actions");
    buttons.append(end, force);
    if (state.canQuiet) {
      buttons.append(button(item.quiet ? "Turn off Efficiency mode" : "Efficiency mode", async () => {
        await send("programs", { name: item.name, action: item.quiet ? "normal" : "quiet" });
        await refresh();
      }));
      note.textContent += ` ${item.quiet ? "It now gives way to other programs." : "Efficiency mode makes it give way to others until you close it."}`;
    }
    box.replaceChildren(note, buttons);
    enter(box, { y: -6 });
  }

  show(" ", head, table);
  draw(true);
  const again = async () => {
    if (!alive() || mode !== "now") return;
    if (!document.hidden) await refresh().catch(() => {}); // the header already says that Blackbox is closed
    if (alive() && mode === "now") polling = setTimeout(again, POLL_MS);
  };
  polling = setTimeout(again, POLL_MS);
}

async function week(show, alive, head) {
  const to = Date.now();
  const usage = (await ask("load", { from: to - WEEK, to })).filter(({ time }) => time >= ENOUGH);
  if (!alive() || mode !== "week") return;
  if (!usage.length) {
    show("Not enough measurements yet", head, make("p", "This list is built from recordings of the last 7 days. Come back when Blackbox has worked for a while."));
    return;
  }
  const table = make("table");
  const titles = make("tr");
  for (const title of ["Program", "RAM", "CPU", "Disk", "Time"]) titles.append(make("th", title));
  table.append(titles, ...usage.slice(0, MOST_ROWS).map((row) => {
    const line = make("tr");
    const [name, file] = program(row.name);
    const label = make("td", name);
    if (file) label.append(make("small", file));
    line.append(label, make("td", memory(row.mem)), make("td", row.cpu ? share(row.cpu) : ""), make("td", row.disk ? speed(row.disk) : ""), make("td", `${row.time}%`));
    return line;
  }));
  const [first] = usage;
  show(`Day to day, ${program(first.name)[0]} uses the most RAM, ${memory(first.mem)} on average`, head,
    make("p", `Averages from ${day(to - WEEK)}. “Time” is the share of measurements in which the program was among the most demanding.`, "dim"), table);
}
