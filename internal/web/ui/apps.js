// Apps: programs on this computer. Installing, updating and removing together with leftovers.

import { asIs, ask, button, bytes, confirm, count, group, make, plural, send } from "./words.js";

const POLL_MS = 700;
const MOST = 300;
const SOURCE = { winget: "winget", msstore: "Microsoft Store", pacman: "pacman", apt: "apt", dnf: "dnf", flatpak: "Flatpak", "": "outside the package manager" };
const VERB = { install: ["Installing", "installed"], update: ["Updating", "updated"], remove: ["Removing", "removed"] };
const NOW = { waiting: "waiting", done: "done", failed: "failed", skipped: "skipped" };

let polling = 0;
let typing = 0;

export function hideApps() {
  clearTimeout(polling);
  clearTimeout(typing);
}

const key = ({ source, id }) => `${source}:${id}`;

/** A row with a checkbox. The selection is in `chosen`, so a filter or refresh doesn't lose it. */
export function pickRow(title, note, side, on, change, blocked = "") {
  const row = make("label", "", blocked ? "pick blocked" : "pick");
  const box = make("input");
  Object.assign(box, { type: "checkbox", checked: on, disabled: Boolean(blocked) });
  box.addEventListener("change", () => change(box.checked));
  const text = make("span");
  text.append(make("b", title), make("small", blocked || note));
  row.append(box, text, make("em", side));
  return row;
}

/** A bar with the number of selected items and the action. It sticks to the bottom when the list is long. */
export function bar(...parts) {
  const node = make("div", "", "pending");
  node.append(...parts);
  return node;
}

/** The work queue with progress. Returns null when nothing has happened since Blackbox was opened. */
function queueBox({ tasks, busy }, again) {
  if (!tasks.length) return null;
  const done = tasks.filter(({ status }) => status === "done").length;
  const failed = tasks.filter(({ status }) => status === "failed").length;
  const at = tasks.find(({ status }) => status === "working") ?? tasks.find(({ status }) => status === "waiting");
  const [doing, past] = VERB[tasks[0].operation];
  const box = make("article", "", "queue");
  const heading = make("div", "", "row");
  heading.append(make("h2", busy ? `${doing} ${asIs(at?.app.name ?? "")}` : failed ? `${count(done)} of ${count(tasks.length)} done` : `Done, ${count(done)} ${past}`));
  if (busy) heading.append(button("Don't start the next ones", () => send("apps/stop", true)));
  box.append(heading);
  if (busy) {
    const gauge = make("div", "", tasks.length === 1 ? "gauge waiting" : "gauge");
    const fill = make("i");
    if (tasks.length > 1) fill.style.transform = `scaleX(${(done + failed) / tasks.length})`;
    gauge.append(fill);
    box.append(gauge);
  }
  for (const { app, status, problem } of tasks) {
    const row = make("div", "", `task ${status}`);
    row.append(make("b", asIs(app.name || app.id)), make("span", status === "working" ? doing.toLowerCase() : NOW[status]));
    if (problem) row.append(make("p", problem));
    box.append(row);
  }
  if (busy) box.append(make("p", "An installation that has started can't be stopped safely halfway. You can close this window, the work will go on.", "dim"));
  const left = tasks.flatMap((task) => task.left ?? []);
  if (left.length) box.append(leftovers(left, again));
  return box;
}

function leftovers(left, again) {
  const chosen = new Set();
  const action = button("Tick what to delete", async () => {
    const paths = [...chosen];
    const size = left.filter(({ path }) => chosen.has(path)).reduce((sum, one) => sum + one.size, 0);
    if (!(await confirm(`Move ${plural(paths.length, "folder", "folders")} to the bin?`, `That's ${bytes(size)}. They may hold game saves or settings. You can still restore them from the bin.`, "Move to bin"))) return;
    await send("apps/clean", paths);
    again();
  });
  action.disabled = true;
  const rows = left.map(({ path, size }) => pickRow(asIs(path), "", bytes(size), false, (on) => {
    chosen[on ? "add" : "delete"](path);
    action.disabled = !chosen.size;
    action.textContent = chosen.size ? `Move to bin: ${plural(chosen.size, "folder", "folders")}` : "Tick what to delete";
  }));
  const box = group("Left behind", "Folders named exactly like the program or its publisher. Blackbox can't tell whether you still need them, so nothing is ticked.", ...rows, action);
  box.className = "left";
  return box;
}

/** The common beginning: the queue and refreshing it. When the work is done, the list is read again. */
async function withQueue(alive, draw) {
  clearTimeout(polling);
  const queue = await ask("apps/queue");
  if (!alive()) return;
  await draw(queue);
  const follow = async () => {
    if (!alive()) return;
    const next = await ask("apps/queue").catch(() => null);
    if (!alive() || !next) return;
    if (!next.busy) return withQueue(alive, draw);
    const old = document.querySelector("#bench .queue");
    old?.replaceWith(queueBox(next, () => {}));
    polling = setTimeout(follow, POLL_MS);
  };
  if (queue.busy) polling = setTimeout(follow, POLL_MS);
}

const start = async (operation, list, once = false) => send("apps/do", { operation, once, apps: list.map(({ id, name, source }) => ({ id, name, source })) });

function loading(show, text) {
  if (!document.querySelector("#bench").childElementCount) show(text, make("p", "The package manager is putting the list together. This usually takes a few seconds.", "working"));
}

function nothing(managers, failure) {
  if (!managers.length) return make("p", "This computer has no package manager that Blackbox knows. On Windows that is winget, part of App Installer from the Microsoft Store.");
  return failure ? make("p", failure, "alarm") : null;
}

export async function installed(show, alive) {
  loading(show, "Reading the list of programs");
  const { apps, managers, failure } = await ask("apps");
  await withQueue(alive, async (queue) => {
    const again = () => alive() && installed(show, alive);
    const list = queue.tasks.length && !queue.busy ? (await ask("apps")).apps : apps;
    if (!alive()) return;
    const chosen = new Map();
    const own = list.filter(({ system }) => !system);
    const rows = make("div", "", "picks");
    const summary = make("span");
    const remove = button("Uninstall", async () => {
      const names = [...chosen.values()];
      if (!(await confirm(`Uninstall ${plural(names.length, "program", "programs")}?`, `${names.slice(0, 6).map(({ name }) => asIs(name)).join(", ")}${names.length > 6 ? ` and ${names.length - 6} more` : ""}. Each one is removed by its own uninstaller.`, "Uninstall"))) return;
      await start("remove", names);
      again();
    });
    const actions = bar(summary, button("Untick", () => { chosen.clear(); draw(); }), remove);
    const filter = make("input");
    Object.assign(filter, { type: "search", placeholder: "Filter", ariaLabel: "Filter", autocomplete: "off", spellcheck: false });
    const draw = () => {
      const words = filter.value.toLowerCase().split(/\s+/).filter(Boolean);
      const found = own.filter(({ name, id, publisher }) => words.every((word) => `${name} ${id} ${publisher}`.toLowerCase().includes(word)));
      rows.replaceChildren(...found.slice(0, MOST).map((app) => pickRow(asIs(app.name), [app.publisher, app.version, SOURCE[app.source] ?? app.source].filter(Boolean).join(", "),
        app.size > 1 << 20 ? bytes(app.size) : "", chosen.has(key(app)), (on) => {
          if (on) chosen.set(key(app), app); else chosen.delete(key(app));
          count_();
        })));
      if (!found.length) rows.append(make("p", "Nothing like that here.", "dim"));
      if (found.length > MOST) rows.append(make("p", `And ${count(found.length - MOST)} more. Narrow it down with the filter.`, "dim"));
      count_();
    };
    const count_ = () => {
      actions.hidden = !chosen.size;
      const size = [...chosen.values()].reduce((sum, app) => sum + app.size, 0);
      summary.textContent = `${plural(chosen.size, "ticked", "ticked")}${size ? `, about ${bytes(size)}` : ""}`;
      remove.disabled = queue.busy;
    };
    filter.addEventListener("input", draw);
    const order = make("div", "", "row");
    order.append(filter, button("Refresh list", async () => { await ask("apps", { again: 1 }); again(); }));
    draw();
    const hidden = list.length - own.length;
    show(own.length ? plural(own.length, "program", "programs") : "Programs", ...[
      nothing(managers, failure), queueBox(queue, again), order, rows,
      hidden ? make("p", `${plural(hidden, "system component is hidden", "system components are hidden")}, because removing them could break something.`, "dim") : null, actions,
    ].filter(Boolean));
  });
}

export async function updates(show, alive) {
  loading(show, "Looking for newer versions");
  await withQueue(alive, async (queue) => {
    const again = () => alive() && updates(show, alive);
    const { apps, managers, failure } = await ask("apps");
    if (!alive()) return;
    const list = apps.filter(({ available }) => available);
    // pacman can't stand updating package by package, so it has one item: the whole system.
    const whole = managers.includes("pacman") ? list.filter(({ source }) => source === "pacman") : [];
    const single = list.filter((app) => !whole.includes(app));
    const chosen = new Set(single.map(key));
    let system = whole.length > 0;
    const once = make("input");
    Object.assign(once, { type: "checkbox", checked: false });
    const run = button("", async () => {
      const picked = single.filter((app) => chosen.has(key(app)));
      if (system && whole.length) picked.unshift({ id: "", name: "The whole system", source: "pacman" });
      await start("update", picked, once.checked);
      again();
    }, "main");
    const label = () => {
      const size = chosen.size + (system ? 1 : 0);
      run.textContent = size ? `Update ${size === list.length ? "everything" : count(size)}` : "Nothing ticked";
      run.disabled = !size || queue.busy;
    };
    label();
    const rows = single.map((app) => pickRow(asIs(app.name), `${app.version || "unknown version"} → ${app.available}`, SOURCE[app.source] ?? app.source, true, (on) => {
      chosen[on ? "add" : "delete"](key(app));
      label();
    }));
    if (whole.length) rows.unshift(pickRow("The whole system", `${plural(whole.length, "package", "packages")}. pacman doesn't update them one by one, because that breaks the system.`, "pacman", true, (on) => { system = on; label(); }));
    const together = make("label", "", "together");
    together.append(once, "One administrator approval for everything");
    show(list.length ? plural(list.length, "program has a newer version", "programs have a newer version") : "Everything is up to date", ...[
      nothing(managers, failure), queueBox(queue, again),
      list.length ? group("To update", "No bundled offers and no clicking through installers. A program that is open may close during the update.", ...rows) : null,
      list.length ? bar(together, run) : button("Check again", async () => { await ask("apps", { again: 1 }); again(); }),
    ].filter(Boolean));
  });
}

export async function install(show, alive) {
  await withQueue(alive, async (queue) => {
    const again = () => alive() && install(show, alive);
    const [{ sets }, { managers }] = await Promise.all([ask("fresh"), ask("apps")]);
    if (!alive()) return;
    const field = make("input");
    Object.assign(field, { type: "search", placeholder: "Program name, e.g. Firefox", ariaLabel: "Search for a program", autocomplete: "off", spellcheck: false });
    const results = make("div", "", "picks");
    let round = 0;
    const search = async () => {
      const text = field.value.trim();
      const mine = ++round;
      if (text.length < 2) return results.replaceChildren();
      results.replaceChildren(make("p", "Searching", "working"));
      try {
        const found = await send("apps/search", text);
        if (mine !== round || !alive()) return;
        results.replaceChildren(...found.slice(0, 40).map((app) => {
          const row = make("div", "", "finding");
          const words = make("div");
          words.append(make("b", asIs(app.name)), make("p", [app.id, app.version, SOURCE[app.source]].filter(Boolean).join(", ")));
          row.append(words, button("Install", async () => { await start("install", [app]); again(); }));
          return row;
        }));
        if (!found.length) results.append(make("p", "No package like that. Check the spelling or try the publisher's name.", "dim"));
      } catch (error) {
        if (mine === round) results.replaceChildren(make("p", error.message, "alarm"));
      }
    };
    field.addEventListener("input", () => {
      clearTimeout(typing);
      typing = setTimeout(search, 500);
    });
    const finder = make("div", "", "adder");
    finder.append(field);
    const link = make("a", "Starter sets and restoring after a format", "button");
    link.href = "#apps/fresh";
    show("Install a program", ...[
      nothing(managers, ""), queueBox(queue, again), finder, results,
      sets.length ? group("Fresh system?", "Ready-made sets for gaming, work and coding. You can untick any item.", link) : null,
    ].filter(Boolean));
    field.focus();
  });
}
