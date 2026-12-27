// Fresh install: zapis komputera do jednego pliku przed formatem i postawienie go z powrotem.

import { bar, pickRow } from "./apps.js";
import { ask, button, bytes, confirm, count, element, group, make, plural, send, toggle, when } from "./words.js";

const POLL_MS = 700;
const KINDS = [["app", "Programy"], ["tuning", "Ustawienia systemu"], ["folder", "Foldery z konfiguracją"], ["startup", "Startup"], ["own", "Blackbox"]];
const NOW = { waiting: "czeka", working: "trwa", done: "gotowe", failed: "nie udało się", skipped: "pominięte" };

let polling = 0;
const wanted = { apps: true, tuning: true, startup: true, own: true };
let folders = null; // ścieżka → czy zaznaczona

export const hideFresh = () => clearTimeout(polling);

export async function fresh(show, alive) {
  clearTimeout(polling);
  const answer = await ask("fresh");
  if (!alive()) return;
  const again = () => alive() && fresh(show, alive);
  if (answer.state.steps?.length) plan(show, answer, again);
  else start(show, answer, again);
  if (answer.state.running || answer.save.running) polling = setTimeout(() => again()?.catch?.(() => {}), POLL_MS);
}

/* Bez planu: zapis, wczytanie albo zestaw */

function start(show, { sets, folders: suggested, targets, found, save }, again) {
  folders ??= new Map(suggested.map((path) => [path, true]));
  show("Komputer w jednym pliku", ...[
    found.length || !save.path ? restore(found, again) : null,
    saving(targets, save, again),
    sets.length ? starter(sets, again) : null, rest(),
  ].filter(Boolean));
}

function restore(found, again) {
  const load = async (path) => { await send("fresh/load", path); element("bench").scrollTop = 0; again(); };
  const rows = found.slice(0, 5).map(({ path, made, size }) => {
    const row = make("div", "", "finding");
    const text = make("div");
    text.append(make("b", when(Date.parse(made))), make("p", `${path}, ${bytes(size)}`));
    row.append(text, button("Pokaż plan", () => load(path), "main"));
    return row;
  });
  const input = make("input");
  Object.assign(input, { type: "file", accept: ".blackbox", hidden: true });
  const choose = button("Wybierz plik", () => input.click());
  input.addEventListener("change", async () => {
    if (!input.files[0]) return;
    choose.textContent = "Wczytuję";
    const response = await fetch("/api/fresh/upload", { method: "POST", body: input.files[0] });
    if (response.ok) again(); else choose.textContent = (await response.text()).trim();
  });
  return group("Po formacie", rows.length ? "Najpierw zobaczysz plan. Nic nie rusza bez kliknięcia." : "Podłącz dysk z plikiem .blackbox albo wskaż go ręcznie. Najpierw zobaczysz plan, nic nie rusza bez kliknięcia.", ...rows, choose, input);
}

function saving(targets, save, again) {
  let target = targets[0]?.path;
  const box = group("Przed formatem", "Zapisuje listę programów i ustawienia do jednego pliku. Haseł, kluczy, sesji ani profili przeglądarek w nim nie ma.");
  if (save.running) {
    box.append(make("p", `Zapisuję: ${save.now}`, "working"));
    return box;
  }
  if (save.failure) box.append(make("p", save.failure, "alarm"));
  if (save.path) box.append(saved(save));
  const part = (id, title, note) => toggle(title, note, wanted[id], async (on) => { wanted[id] = on; });
  box.append(
    part("apps", "Programy", "Lista, z której instalują się od nowa. Same programy ani ich dane się nie kopiują."),
    part("tuning", "Ustawienia z Tuning", "Plan zasilania, Game Mode, usługi i reszta."),
    part("startup", "Startup", "Co ma nie startować z systemem."),
    part("own", "Blackbox", "Ustawienia okna, nagrywania i Game boost."),
  );
  const list = make("div", "", "picks");
  const draw = () => list.replaceChildren(...[...folders].map(([path, on]) => pickRow(path, "", "", on, (now) => folders.set(path, now))));
  draw();
  const field = make("input");
  Object.assign(field, { type: "text", placeholder: "Pełna ścieżka do folderu", ariaLabel: "Folder z ustawieniami", autocomplete: "off", spellcheck: false });
  const adder = make("div", "", "adder");
  adder.append(field, button("Dodaj folder", async () => {
    const path = field.value.trim().replace(/^"|"$/g, "");
    if (!path) return;
    folders.set(path, true);
    field.value = "";
    draw();
  }));
  box.append(make("h3", "Foldery z ustawieniami"), make("p", "Pliki, które wyglądają na hasła albo klucze, są pomijane i wymienione po zapisie.", "dim"), list, adder, make("h3", "Gdzie zapisać"));
  for (const { path, name, survives } of targets) {
    const row = make("label", "", "pick");
    const radio = make("input");
    Object.assign(radio, { type: "radio", name: "target", checked: path === target });
    radio.addEventListener("change", () => (target = path));
    const text = make("span");
    text.append(make("b", name), make("small", survives ? "Przetrwa format dysku systemowego." : "Zniknie przy formacie. Skopiuj potem plik na pendrive albo do chmury."));
    row.append(radio, text);
    box.append(row);
  }
  box.append(button("Zapisz profil", async () => {
    const { apps, tuning, startup, own } = wanted;
    await send("fresh/save", { target, apps, tuning, startup, own, folders: [...folders].filter(([, on]) => on).map(([path]) => path) });
    again();
  }, "main"));
  return box;
}

/** Po programach zostaje to, czego żaden menedżer pakietów nie załatwi. */
function rest() {
  const row = make("div", "", "toggle");
  const text = make("span");
  text.append(make("b", "Czego jeszcze brakuje"), make("small", "Sterowniki, aktualizacje, odświeżanie monitora i prędkość RAM-u. Blackbox sprawdzi i powie, co zrobić. Sam niczego tu nie zmienia."));
  const link = make("a", "Sprawdź", "button");
  link.href = "#optimize/check";
  row.append(text, link);
  return row;
}

function saved({ path, size, apps, files, skipped }) {
  const box = make("div", "", "unknown");
  box.append(make("b", "Profil zapisany"), make("p", `${path}, ${bytes(size)}`), make("p", `${plural(apps, "program", "programy", "programów")} i ${plural(files, "plik", "pliki", "plików")} z ustawieniami.`));
  if (skipped.length) {
    const details = make("details");
    details.append(make("summary", `Pominięte: ${count(skipped.length)}`));
    for (const { path: file, why } of skipped.slice(0, 200)) {
      const row = make("p", "", "file");
      row.append(make("span", file), make("span", why));
      details.append(row);
    }
    box.append(details);
  }
  return box;
}

function starter(sets, again) {
  const chosen = new Map();
  const action = button("Zaznacz programy", async () => { await send("fresh/pick", [...chosen.values()]); element("bench").scrollTop = 0; again(); }, "main");
  action.disabled = true;
  const label = () => {
    action.disabled = !chosen.size;
    action.textContent = chosen.size ? `Pokaż plan: ${plural(chosen.size, "program", "programy", "programów")}` : "Zaznacz programy";
  };
  const parts = sets.flatMap(({ title, note, apps }) => {
    const rows = apps.map(({ app, note: hint }) => pickRow(app.name, hint, app.source, false, (on) => {
      if (on) chosen.set(app.id, app); else chosen.delete(app.id);
      label();
    }));
    const all = button("Zaznacz wszystko", async () => {
      const boxes = rows.map((row) => row.querySelector("input"));
      const on = !boxes.every(({ checked }) => checked);
      for (const box of boxes) if (box.checked !== on) box.click();
    });
    const heading = make("div", "", "row");
    const words = make("div");
    words.append(make("h3", title), make("p", note, "dim"));
    heading.append(words, all);
    return [heading, ...rows];
  });
  return group("Bez pliku: zestawy startowe", "Propozycje, które można dowolnie zmieniać.", ...parts, action);
}

/* Plan */

function plan(show, { state, autostart }, again) {
  const { steps, running, ended, computer, made, resumed } = state;
  const finished = Date.parse(ended) > 0;
  const chosen = new Set(steps.flatMap(({ on, status }, i) => (on && status !== "done" ? [i] : [])));
  const asked = steps.filter(({ on }) => on);
  const done = asked.filter(({ status }) => status === "done").length;
  const failed = asked.filter(({ status }) => status === "failed").length;
  const parts = [];
  if (running) {
    const gauge = make("div", "", "gauge");
    const fill = make("i");
    fill.style.transform = `scaleX(${(done + failed) / Math.max(1, asked.length)})`;
    gauge.append(fill);
    const box = make("article");
    box.append(gauge, make("p", `${resumed ? "Wznowione po restarcie. " : ""}Możesz zamknąć okno albo zrestartować komputer, Blackbox dokończy resztę.`, "dim"), button("Zatrzymaj po bieżącym", () => send("fresh/stop", true)));
    parts.push(box);
  }
  for (const [kind, title] of KINDS) {
    const rows = steps.flatMap((step, i) => {
      if (step.kind !== kind) return [];
      const settled = step.status !== "waiting" || running;
      const side = settled && (step.on || step.status === "done") ? NOW[step.status] : "";
      const again_ = step.status === "failed" || step.status === "skipped" || step.status === "waiting";
      const row = pickRow(step.title, step.problem || step.detail, side, running ? step.on : chosen.has(i), (on) => {
        chosen[on ? "add" : "delete"](i);
        label();
      }, step.blocked);
      if (running || !again_) row.querySelector("input").disabled = true;
      if (step.status === "failed") row.classList.add("failed");
      if (step.status === "working") row.classList.add("doing");
      return [row];
    });
    if (rows.length) parts.push(group(title, "", ...rows));
  }
  const finish = make("input");
  Object.assign(finish, { type: "checkbox", checked: true });
  const run = button("", async () => {
    if (steps.some(({ kind }, i) => kind === "folder" && chosen.has(i)) && !(await confirm("Odtworzyć też foldery?", "Obecne foldery o tych samych nazwach trafią do kosza. Zamknij najpierw programy, których dotyczą.", "Zaczynaj"))) return;
    await send("fresh/start", { steps: [...chosen], finish: !autostart && finish.checked });
    again();
  }, "main");
  const label = () => {
    run.textContent = chosen.size ? `${finished ? "Spróbuj jeszcze raz" : "Zaczynaj"}: ${count(chosen.size)}` : "Nic nie zaznaczone";
    run.disabled = !chosen.size;
  };
  label();
  if (!running) {
    const close = button(finished ? "Zamknij plan" : "Anuluj", async () => { await send("fresh/pick", []); again(); });
    const line = [make("span", computer ? `${computer}, ${when(Date.parse(made))}` : "")];
    if (!autostart) {
      const after = make("label", "", "together");
      after.append(finish, "Dokończ po restarcie (włącza autostart Blackboxa)");
      line[0] = after;
    }
    parts.push(bar(...line, close, run));
  }
  if (finished) parts.push(rest());
  show(running ? `Stawiam komputer: ${count(done + failed)} z ${count(asked.length)}` : finished ? (failed ? `${plural(failed, "pozycja się nie udała", "pozycje się nie udały", "pozycji się nie udało")}` : "Wszystko gotowe") : "Plan, zanim cokolwiek ruszy", ...parts);
}
