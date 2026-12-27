// Maintenance: narzędzia samego systemu, które sprawdzają go, naprawiają i sprzątają.

import { ask, button, confirm, duration, group, make, send, when } from "./words.js";

const POLL_MS = 2000;
const KINDS = [
  ["check", "Sprawdź", "Dobry początek po Blue Screen albo nagłym wyłączeniu."],
  ["repair", "Napraw", "Gdy sprawdzenie coś znalazło. Najpierw zapas, potem pliki."],
  ["tidy", "Porządki", ""],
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
    const start = button(now ? "Trwa" : "Uruchom", async () => {
      if (ASK.has(job.id) && !(await confirm(`${job.title}?`, job.note, "Uruchom"))) return;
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
      line.append(gauge, make("small", percent < 0 ? "Pracuje. To okno możesz zamknąć, a wynik i tak się zapisze." : `${percent}%`));
    } else if (results[job.id]) {
      line.append(outcome(job, results[job.id], wide.has(job.id)));
    }
    return line;
  };
  const parts = KINDS.map(([kind, title, note]) => [title, note, jobs.filter((job) => job.kind === kind)])
    .filter(([, , list]) => list.length).map(([title, note, list]) => group(title, note, ...list.map(row)));
  if (failure) parts.unshift(make("p", failure, "alarm"));
  parts.push(make("p", "Wszystkie te narzędzia są częścią systemu i potrzebują administratora, więc system za każdym razem zapyta o zgodę.", "dim"));
  show(running ? `Trwa: ${jobs.find(({ id }) => id === name)?.title ?? ""}` : "Sprawdzanie i naprawa systemu", ...parts);
  if (running) polling = setTimeout(() => again()?.catch?.(() => {}), POLL_MS);
}

function outcome(job, { at, took, ok, verdict, output }, open) {
  const box = make("details", "", "outcome");
  box.dataset.job = job.id;
  box.open = open;
  const summary = make("summary", verdict || (ok ? "Skończone, wynik w środku" : "Narzędzie zgłosiło problem"));
  summary.append(make("small", `${when(Date.parse(at))}, trwało ${duration(took)}`));
  box.append(summary, make("pre", output || "Narzędzie nic nie wypisało."));
  return box;
}
