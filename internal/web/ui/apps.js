// Apps: programy na tym komputerze. Instalowanie, aktualizacje i usuwanie razem z resztkami.

import { ask, button, bytes, confirm, count, group, make, plural, send } from "./words.js";

const POLL_MS = 700;
const MOST = 300;
const SOURCE = { winget: "winget", msstore: "Microsoft Store", pacman: "pacman", apt: "apt", dnf: "dnf", flatpak: "Flatpak", "": "spoza menedżera" };
const VERB = { install: ["Instaluję", "zainstalowany"], update: ["Aktualizuję", "zaktualizowany"], remove: ["Usuwam", "usunięty"] };
const NOW = { waiting: "czeka", done: "gotowe", failed: "nie udało się", skipped: "pominięty" };

let polling = 0;
let typing = 0;

export function hideApps() {
  clearTimeout(polling);
  clearTimeout(typing);
}

const key = ({ source, id }) => `${source}:${id}`;

/** Wiersz z kratką. Zaznaczenie siedzi w `chosen`, więc filtr i odświeżenie go nie gubią. */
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

/** Pasek z liczbą zaznaczonych i czynnością. Trzyma się dołu, gdy lista jest długa. */
export function bar(...parts) {
  const node = make("div", "", "pending");
  node.append(...parts);
  return node;
}

/** Kolejka pracy z postępem. Zwraca null, gdy nic nie działo się od otwarcia Blackboxa. */
function queueBox({ tasks, busy }, again) {
  if (!tasks.length) return null;
  const done = tasks.filter(({ status }) => status === "done").length;
  const failed = tasks.filter(({ status }) => status === "failed").length;
  const at = tasks.find(({ status }) => status === "working") ?? tasks.find(({ status }) => status === "waiting");
  const [doing, past] = VERB[tasks[0].operation];
  const box = make("article", "", "queue");
  const heading = make("div", "", "row");
  heading.append(make("h2", busy ? `${doing} ${at?.app.name ?? ""}` : failed ? `${count(done)} z ${count(tasks.length)} gotowe` : `Gotowe, ${plural(done, past, `${past.slice(0, -1)}e`, `${past.slice(0, -1)}ych`)}`));
  if (busy) heading.append(button("Nie zaczynaj następnych", () => send("apps/stop", true)));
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
    row.append(make("b", app.name || app.id), make("span", status === "working" ? doing.toLowerCase() : NOW[status]));
    if (problem) row.append(make("p", problem));
    box.append(row);
  }
  if (busy) box.append(make("p", "Trwającej instalacji nie da się bezpiecznie przerwać w połowie. Okno możesz zamknąć, praca potrwa dalej.", "dim"));
  const left = tasks.flatMap((task) => task.left ?? []);
  if (left.length) box.append(leftovers(left, again));
  return box;
}

function leftovers(left, again) {
  const chosen = new Set();
  const action = button("Zaznacz, co usunąć", async () => {
    const paths = [...chosen];
    const size = left.filter(({ path }) => chosen.has(path)).reduce((sum, one) => sum + one.size, 0);
    if (!(await confirm(`Przenieść do kosza ${plural(paths.length, "folder", "foldery", "folderów")}?`, `To ${bytes(size)}. Mogą tam być zapisy gier albo ustawienia. Z kosza da się je jeszcze przywrócić.`, "Do kosza"))) return;
    await send("apps/clean", paths);
    again();
  });
  action.disabled = true;
  const rows = left.map(({ path, size }) => pickRow(path, "", bytes(size), false, (on) => {
    chosen[on ? "add" : "delete"](path);
    action.disabled = !chosen.size;
    action.textContent = chosen.size ? `Do kosza: ${plural(chosen.size, "folder", "foldery", "folderów")}` : "Zaznacz, co usunąć";
  }));
  const box = group("Zostało po nich", "Foldery nazwane dokładnie jak program albo jego producent. Blackbox nie wie, czy ich jeszcze potrzebujesz, dlatego nic nie jest zaznaczone.", ...rows, action);
  box.className = "left";
  return box;
}

/** Wspólny początek: kolejka i jej odświeżanie. Po skończonej pracy lista jest czytana od nowa. */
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
  if (!document.querySelector("#bench").childElementCount) show(text, make("p", "Menedżer pakietów składa listę. Zwykle trwa to kilka sekund.", "working"));
}

function nothing(managers, failure) {
  if (!managers.length) return make("p", "Na tym komputerze nie ma menedżera pakietów, którego Blackbox zna. Na Windowsie to winget, który jest częścią App Installer z Microsoft Store.");
  return failure ? make("p", failure, "alarm") : null;
}

export async function installed(show, alive) {
  loading(show, "Czytam listę programów");
  const { apps, managers, failure } = await ask("apps");
  await withQueue(alive, async (queue) => {
    const again = () => alive() && installed(show, alive);
    const list = queue.tasks.length && !queue.busy ? (await ask("apps")).apps : apps;
    if (!alive()) return;
    const chosen = new Map();
    const own = list.filter(({ system }) => !system);
    const rows = make("div", "", "picks");
    const summary = make("span");
    const remove = button("Odinstaluj", async () => {
      const names = [...chosen.values()];
      if (!(await confirm(`Odinstalować ${plural(names.length, "program", "programy", "programów")}?`, `${names.slice(0, 6).map(({ name }) => name).join(", ")}${names.length > 6 ? ` i ${names.length - 6} więcej` : ""}. Każdy usunie jego własny deinstalator.`, "Odinstaluj"))) return;
      await start("remove", names);
      again();
    });
    const actions = bar(summary, button("Odznacz", () => { chosen.clear(); draw(); }), remove);
    const filter = make("input");
    Object.assign(filter, { type: "search", placeholder: "Filtruj", ariaLabel: "Filtruj", autocomplete: "off", spellcheck: false });
    const draw = () => {
      const words = filter.value.toLowerCase().split(/\s+/).filter(Boolean);
      const found = own.filter(({ name, id, publisher }) => words.every((word) => `${name} ${id} ${publisher}`.toLowerCase().includes(word)));
      rows.replaceChildren(...found.slice(0, MOST).map((app) => pickRow(app.name, [app.publisher, app.version, SOURCE[app.source] ?? app.source].filter(Boolean).join(", "),
        app.size > 1 << 20 ? bytes(app.size) : "", chosen.has(key(app)), (on) => {
          if (on) chosen.set(key(app), app); else chosen.delete(key(app));
          count_();
        })));
      if (!found.length) rows.append(make("p", "Nic takiego tu nie ma.", "dim"));
      if (found.length > MOST) rows.append(make("p", `I jeszcze ${count(found.length - MOST)}. Zawęź filtrem.`, "dim"));
      count_();
    };
    const count_ = () => {
      actions.hidden = !chosen.size;
      const size = [...chosen.values()].reduce((sum, app) => sum + app.size, 0);
      summary.textContent = `${plural(chosen.size, "zaznaczony", "zaznaczone", "zaznaczonych")}${size ? `, około ${bytes(size)}` : ""}`;
      remove.disabled = queue.busy;
    };
    filter.addEventListener("input", draw);
    const order = make("div", "", "row");
    order.append(filter, button("Odśwież listę", async () => { await ask("apps", { again: 1 }); again(); }));
    draw();
    const hidden = list.length - own.length;
    show(own.length ? plural(own.length, "program", "programy", "programów") : "Programy", ...[
      nothing(managers, failure), queueBox(queue, again), order, rows,
      hidden ? make("p", `${plural(hidden, "część systemu jest ukryta", "części systemu są ukryte", "części systemu jest ukrytych")}, bo ich usunięcie mogłoby coś zepsuć.`, "dim") : null, actions,
    ].filter(Boolean));
  });
}

export async function updates(show, alive) {
  loading(show, "Szukam nowszych wersji");
  await withQueue(alive, async (queue) => {
    const again = () => alive() && updates(show, alive);
    const { apps, managers, failure } = await ask("apps");
    if (!alive()) return;
    const list = apps.filter(({ available }) => available);
    // pacman nie znosi aktualizowania po jednym pakiecie, więc jego pozycja jest jedna: cały system.
    const whole = managers.includes("pacman") ? list.filter(({ source }) => source === "pacman") : [];
    const single = list.filter((app) => !whole.includes(app));
    const chosen = new Set(single.map(key));
    let system = whole.length > 0;
    const once = make("input");
    Object.assign(once, { type: "checkbox", checked: false });
    const run = button("", async () => {
      const picked = single.filter((app) => chosen.has(key(app)));
      if (system && whole.length) picked.unshift({ id: "", name: "Cały system", source: "pacman" });
      await start("update", picked, once.checked);
      again();
    }, "main");
    const label = () => {
      const size = chosen.size + (system ? 1 : 0);
      run.textContent = size ? `Aktualizuj ${size === list.length ? "wszystko" : count(size)}` : "Nic nie zaznaczone";
      run.disabled = !size || queue.busy;
    };
    label();
    const rows = single.map((app) => pickRow(app.name, `${app.version || "nieznana wersja"} → ${app.available}`, SOURCE[app.source] ?? app.source, true, (on) => {
      chosen[on ? "add" : "delete"](key(app));
      label();
    }));
    if (whole.length) rows.unshift(pickRow("Cały system", `${plural(whole.length, "pakiet", "pakiety", "pakietów")}. Pojedynczo pacman ich nie aktualizuje, bo to psuje system.`, "pacman", true, (on) => { system = on; label(); }));
    const together = make("label", "", "together");
    together.append(once, "Jedna zgoda administratora na wszystko");
    show(list.length ? plural(list.length, "program ma nowszą wersję", "programy mają nowszą wersję", "programów ma nowszą wersję") : "Wszystko jest aktualne", ...[
      nothing(managers, failure), queueBox(queue, again),
      list.length ? group("Do aktualizacji", "Bez dodatkowych ofert i bez klikania w instalatorach. Otwarty program może się przy tym zamknąć.", ...rows) : null,
      list.length ? bar(together, run) : button("Sprawdź jeszcze raz", async () => { await ask("apps", { again: 1 }); again(); }),
    ].filter(Boolean));
  });
}

export async function install(show, alive) {
  await withQueue(alive, async (queue) => {
    const again = () => alive() && install(show, alive);
    const [{ sets }, { managers }] = await Promise.all([ask("fresh"), ask("apps")]);
    if (!alive()) return;
    const field = make("input");
    Object.assign(field, { type: "search", placeholder: "Nazwa programu, np. Firefox", ariaLabel: "Szukaj programu", autocomplete: "off", spellcheck: false });
    const results = make("div", "", "picks");
    let round = 0;
    const search = async () => {
      const text = field.value.trim();
      const mine = ++round;
      if (text.length < 2) return results.replaceChildren();
      results.replaceChildren(make("p", "Szukam", "working"));
      try {
        const found = await send("apps/search", text);
        if (mine !== round || !alive()) return;
        results.replaceChildren(...found.slice(0, 40).map((app) => {
          const row = make("div", "", "finding");
          const words = make("div");
          words.append(make("b", app.name), make("p", [app.id, app.version, SOURCE[app.source]].filter(Boolean).join(", ")));
          row.append(words, button("Zainstaluj", async () => { await start("install", [app]); again(); }));
          return row;
        }));
        if (!found.length) results.append(make("p", "Nic takiego nie ma w pakietach. Sprawdź pisownię albo poszukaj nazwy producenta.", "dim"));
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
    const link = make("a", "Zestawy startowe i odtwarzanie po formacie", "button");
    link.href = "#apps/fresh";
    show("Zainstaluj program", ...[
      nothing(managers, ""), queueBox(queue, again), finder, results,
      sets.length ? group("Świeży system?", "Gotowe zestawy do gier, pracy i programowania. Każdą pozycję da się odznaczyć.", link) : null,
    ].filter(Boolean));
    field.focus();
  });
}
