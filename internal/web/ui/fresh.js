// Fresh install: zapis komputera do jednego pliku przed formatem i postawienie go z powrotem.

import { bar, pickRow } from "./apps.js";
import { asIs, ask, button, bytes, confirm, count, element, group, make, plural, send, toggle, when } from "./words.js";

const POLL_MS = 700;
const KINDS = [["app", "Programs"], ["tuning", "System settings"], ["folder", "Configuration folders"], ["startup", "Startup"], ["own", "Blackbox"]];
const NOW = { waiting: "waiting", working: "running", done: "done", failed: "failed", skipped: "skipped" };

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
  show("Your computer in one file", ...[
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
    row.append(text, button("Show plan", () => load(path), "main"));
    return row;
  });
  const input = make("input");
  Object.assign(input, { type: "file", accept: ".blackbox", hidden: true });
  const choose = button("Choose file", () => input.click());
  input.addEventListener("change", async () => {
    if (!input.files[0]) return;
    choose.textContent = "Loading";
    const response = await fetch("/api/fresh/upload", { method: "POST", body: input.files[0] });
    if (response.ok) again(); else choose.textContent = (await response.text()).trim();
  });
  return group("After a format", rows.length ? "You will see the plan first. Nothing starts without a click." : "Connect the drive with the .blackbox file or point to it yourself. You will see the plan first, nothing starts without a click.", ...rows, choose, input);
}

function saving(targets, save, again) {
  let target = targets[0]?.path;
  const box = group("Before a format", "Saves your list of programs and settings to one file. It holds no passwords, keys, sessions or browser profiles.");
  if (save.running) {
    box.append(make("p", `Saving: ${save.now}`, "working"));
    return box;
  }
  if (save.failure) box.append(make("p", save.failure, "alarm"));
  if (save.path) box.append(saved(save));
  const part = (id, title, note) => toggle(title, note, wanted[id], async (on) => { wanted[id] = on; });
  box.append(
    part("apps", "Programs", "The list they are installed from again. The programs themselves and their data aren't copied."),
    part("tuning", "Settings from Tuning", "Power plan, Game Mode, services and the rest."),
    part("startup", "Startup", "What should not start with the system."),
    part("own", "Blackbox", "Window, recording and Game boost settings."),
  );
  const list = make("div", "", "picks");
  const draw = () => list.replaceChildren(...[...folders].map(([path, on]) => pickRow(asIs(path), "", "", on, (now) => folders.set(path, now))));
  draw();
  const field = make("input");
  Object.assign(field, { type: "text", placeholder: "Full path to the folder", ariaLabel: "Settings folder", autocomplete: "off", spellcheck: false });
  const adder = make("div", "", "adder");
  adder.append(field, button("Add folder", async () => {
    const path = field.value.trim().replace(/^"|"$/g, "");
    if (!path) return;
    folders.set(path, true);
    field.value = "";
    draw();
  }));
  box.append(make("h3", "Settings folders"), make("p", "Files that look like passwords or keys are skipped and listed after saving.", "dim"), list, adder, make("h3", "Where to save"));
  for (const { path, name, survives } of targets) {
    const row = make("label", "", "pick");
    const radio = make("input");
    Object.assign(radio, { type: "radio", name: "target", checked: path === target });
    radio.addEventListener("change", () => (target = path));
    const text = make("span");
    text.append(make("b", name), make("small", survives ? "Survives a format of the system disk." : "This location is wiped by a format. Copy the file to a USB stick or the cloud afterwards."));
    row.append(radio, text);
    box.append(row);
  }
  box.append(button("Save profile", async () => {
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
  text.append(make("b", "What is still missing"), make("small", "Drivers, updates, monitor refresh rate and RAM speed. Blackbox checks and tells you what to do. It changes nothing here by itself."));
  const link = make("a", "Check", "button");
  link.href = "#optimize/check";
  row.append(text, link);
  return row;
}

function saved({ path, size, apps, files, skipped }) {
  const box = make("div", "", "unknown");
  box.append(make("b", "Profile saved"), make("p", `${path}, ${bytes(size)}`), make("p", `${plural(apps, "program", "programs")} and ${plural(files, "file", "files")} of settings.`));
  if (skipped.length) {
    const details = make("details");
    details.append(make("summary", `Skipped: ${count(skipped.length)}`));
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
  const action = button("Tick programs", async () => { await send("fresh/pick", [...chosen.values()]); element("bench").scrollTop = 0; again(); }, "main");
  action.disabled = true;
  const label = () => {
    action.disabled = !chosen.size;
    action.textContent = chosen.size ? `Show plan: ${plural(chosen.size, "program", "programs")}` : "Tick programs";
  };
  const parts = sets.flatMap(({ title, note, apps }) => {
    const rows = apps.map(({ app, note: hint }) => pickRow(asIs(app.name), hint, app.source, false, (on) => {
      if (on) chosen.set(app.id, app); else chosen.delete(app.id);
      label();
    }));
    const all = button("Tick all", async () => {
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
  return group("Without a file: starter sets", "Suggestions you can change as you like.", ...parts, action);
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
    box.append(gauge, make("p", `${resumed ? "Resumed after a restart. " : ""}You can close the window or restart the computer, Blackbox will finish the rest.`, "dim"), button("Stop after the current one", () => send("fresh/stop", true)));
    parts.push(box);
  }
  for (const [kind, title] of KINDS) {
    const rows = steps.flatMap((step, i) => {
      if (step.kind !== kind) return [];
      const settled = step.status !== "waiting" || running;
      const side = settled && (step.on || step.status === "done") ? NOW[step.status] : "";
      const again_ = step.status === "failed" || step.status === "skipped" || step.status === "waiting";
      const row = pickRow(asIs(step.title), step.problem || step.detail, side, running ? step.on : chosen.has(i), (on) => {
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
    if (steps.some(({ kind }, i) => kind === "folder" && chosen.has(i)) && !(await confirm("Restore folders too?", "Existing folders with the same names will go to the bin. Close the programs they belong to first.", "Start"))) return;
    await send("fresh/start", { steps: [...chosen], finish: !autostart && finish.checked });
    again();
  }, "main");
  const label = () => {
    run.textContent = chosen.size ? `${finished ? "Try again" : "Start"}: ${count(chosen.size)}` : "Nothing ticked";
    run.disabled = !chosen.size;
  };
  label();
  if (!running) {
    const close = button(finished ? "Close plan" : "Cancel", async () => { await send("fresh/pick", []); again(); });
    const line = [make("span", computer ? `${computer}, ${when(Date.parse(made))}` : "")];
    if (!autostart) {
      const after = make("label", "", "together");
      after.append(finish, "Finish after a restart (turns on Blackbox autostart)");
      line[0] = after;
    }
    parts.push(bar(...line, close, run));
  }
  if (finished) parts.push(rest());
  show(running ? `Setting up the computer: ${count(done + failed)} of ${count(asked.length)}` : finished ? (failed ? `${plural(failed, "item failed", "items failed")}` : "All done") : "The plan, before anything starts", ...parts);
}
