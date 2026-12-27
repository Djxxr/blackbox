// Maintenance: narzędzia samego systemu, które sprawdzają go, naprawiają i sprzątają.

import { ask, button, confirm, duration, group, make, send, when } from "./words.js";

const POLL_MS = 2000;
const KINDS = [
  ["check", "Check", "A good start after a Blue Screen or a sudden power-off."],
  ["repair", "Repair", "When a check has found something. Component store first, then files."],
  ["tidy", "Tidying up", ""],
];
const ASK = new Set(["components", "journal", "files-repair", "image-repair"]);

let polling = 0;

export const hideMaintenance = () => clearTimeout(polling);

export async function maintenance(show, alive) {
  clearTimeout(polling);
  const state = await ask("maintenance");
  if (!alive()) return;
  const { jobs, running, name, percent, failure, results } = state;
  const again = () => alive() && maintenance(show, alive);
  // Otwarte szczegóły mają zostać otwarte, gdy lista się odświeża.
  const wide = new Set([...document.querySelectorAll("#bench details[open]")].map(({ dataset }) => dataset.job));

  const row = (job) => {
    const line = make("div", "", "job");
    const text = make("div");
    text.append(make("b", job.title), make("p", job.note), make("small", `${job.tool}, ${job.took}`));
    const now = running && name === job.id;
    const start = button(now ? "Running" : "Run", async () => {
      if (ASK.has(job.id) && !(await confirm(`${job.title}?`, job.note, "Run"))) return;
      await send("maintenance", job.id);
      again();
    });
    start.disabled = running;
    line.append(text, start);
    if (now) {
      const gauge = make("div", "", percent < 0 ? "gauge waiting" : "gauge");
      const bar = make("i");
      if (percent >= 0) bar.style.transform = `scaleX(${percent / 100})`;
      gauge.append(bar);
      line.append(gauge, make("small", percent < 0 ? "Working. You can close this window, the result will be saved anyway." : `${percent}%`));
    } else if (results[job.id]) {
      line.append(outcome(job, results[job.id], wide.has(job.id)));
    }
    return line;
  };
  const parts = KINDS.map(([kind, title, note]) => [title, note, jobs.filter((job) => job.kind === kind)])
    .filter(([, , list]) => list.length).map(([title, note, list]) => group(title, note, ...list.map(row)));
  if (failure) parts.unshift(make("p", failure, "alarm"));
  parts.push(make("p", "All these tools are part of the system and need an administrator, so the system will ask for approval every time.", "dim"));
  show(running ? `Running: ${jobs.find(({ id }) => id === name)?.title ?? ""}` : "System check and repair", ...parts);
  if (running) polling = setTimeout(() => again()?.catch?.(() => {}), POLL_MS);
}

function outcome(job, { at, took, ok, verdict, output }, open) {
  const box = make("details", "", "outcome");
  box.dataset.job = job.id;
  box.open = open;
  const summary = make("summary", verdict || (ok ? "Finished, see the result inside" : "The tool reported a problem"));
  summary.append(make("small", `${when(Date.parse(at))}, took ${duration(took)}`));
  box.append(summary, make("pre", output || "The tool printed nothing."));
  return box;
}
