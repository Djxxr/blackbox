// Processes: co działa teraz i co zajmuje komputer na co dzień. Stąd można program zamknąć albo kazać mu ustąpić.

import { enter } from "./motion.js";
import { ask, button, confirm, day, make, memory, plural, program, segments, send, share, speed } from "./words.js";

const WEEK = 7 * 86_400_000;
const POLL_MS = 2000;
const ENOUGH = 20; // procent pomiarów, od których program naprawdę działa w tle, a nie mignął
const MOST_ROWS = 25;
const COLUMNS = [["cpu", "CPU", share], ["mem", "RAM", memory], ["disk", "Dysk", speed]];

let mode = "now";
let order = "cpu";
let opened = "";
let polling = 0;

export const hidePrograms = () => clearTimeout(polling);

export async function programs(show, alive) {
  clearTimeout(polling);
  const head = make("div", "", "row");
  head.append(segments("programs-mode", [["now", "Teraz"], ["week", "Średnio z tygodnia"]], mode, (value) => {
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
    // Pod kursorem wiersze stoją w miejscu, żeby nie uciekły w chwili kliknięcia.
    if (sorted || !(body.matches(":hover") || body.contains(document.activeElement))) {
      const wanted = list.map(({ name }) => rows.get(name));
      wanted.forEach((row, i) => body.children[i] !== row && body.insertBefore(row, body.children[i] ?? null));
    }
    const [first] = list;
    const heading = document.getElementById("advice");
    if (heading && first) heading.textContent = `Działa ${plural(list.length, "program", "programy", "programów")}`;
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
      box.replaceChildren(make("p", "Ten program jest potrzebny systemowi albo go chroni, więc Blackbox go nie rusza.", "dim"));
      return;
    }
    const note = make("p", item.count > 1 ? `Ma ${plural(item.count, "proces", "procesy", "procesów")}.` : "", "dim");
    const end = button("Zamknij", async () => {
      if (!(await confirm(`Zamknąć ${title}?`, "Program dostanie taką samą prośbę jak po kliknięciu krzyżyka, więc zdąży zapytać o zapis.", "Zamknij"))) return;
      const { left } = await send("programs", { name: item.name, action: "end" });
      await refresh();
      if (left) {
        note.textContent = "Nie zamknął się sam. Może czeka na odpowiedź o zapis albo działa bez okna.";
        force.hidden = false;
      }
    });
    const force = button("Wymuś zamknięcie", async () => {
      if (!(await confirm(`Wymusić zamknięcie ${title}?`, "Program skończy się natychmiast, a wszystko niezapisane przepadnie.", "Wymuś"))) return;
      const { left } = await send("programs", { name: item.name, action: "force" });
      if (left) note.textContent = "System nie pozwolił zamknąć wszystkich jego procesów.";
      await refresh();
    });
    force.hidden = true;
    const buttons = make("div", "", "actions");
    buttons.append(end, force);
    if (state.canQuiet) {
      buttons.append(button(item.quiet ? "Wyłącz Efficiency mode" : "Efficiency mode", async () => {
        await send("programs", { name: item.name, action: item.quiet ? "normal" : "quiet" });
        await refresh();
      }));
      note.textContent += ` ${item.quiet ? "Teraz ustępuje innym programom." : "Efficiency mode każe mu ustępować innym, aż go zamkniesz."}`;
    }
    box.replaceChildren(note, buttons);
    enter(box, { y: -6 });
  }

  show(" ", head, table);
  draw(true);
  const again = async () => {
    if (!alive() || mode !== "now") return;
    if (!document.hidden) await refresh().catch(() => {}); // o zamkniętym Blackboxie mówi już nagłówek
    if (alive() && mode === "now") polling = setTimeout(again, POLL_MS);
  };
  polling = setTimeout(again, POLL_MS);
}

async function week(show, alive, head) {
  const to = Date.now();
  const usage = (await ask("load", { from: to - WEEK, to })).filter(({ time }) => time >= ENOUGH);
  if (!alive() || mode !== "week") return;
  if (!usage.length) {
    show("Jeszcze za mało pomiarów", head, make("p", "Ta lista powstaje z nagrań z ostatnich 7 dni. Wróć, gdy Blackbox trochę popracuje."));
    return;
  }
  const table = make("table");
  const titles = make("tr");
  for (const title of ["Program", "RAM", "CPU", "Dysk", "Czas"]) titles.append(make("th", title));
  table.append(titles, ...usage.slice(0, MOST_ROWS).map((row) => {
    const line = make("tr");
    const [name, file] = program(row.name);
    const label = make("td", name);
    if (file) label.append(make("small", file));
    line.append(label, make("td", memory(row.mem)), make("td", row.cpu ? share(row.cpu) : ""), make("td", row.disk ? speed(row.disk) : ""), make("td", `${row.time}%`));
    return line;
  }));
  const [first] = usage;
  show(`Na co dzień najwięcej RAM-u zajmuje ${program(first.name)[0]}, średnio ${memory(first.mem)}`, head,
    make("p", `Średnie od ${day(to - WEEK)}. „Czas” to część pomiarów, w których program należał do najbardziej obciążających.`, "dim"), table);
}
