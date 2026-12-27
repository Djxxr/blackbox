// Disks: stan dysków z historią i pomiar prędkości.

import { ask, button, bytes, confirm, count, duration, group, make, segments, send, when } from "./words.js";

const POLL_MS = 500;
const SVG = "http://www.w3.org/2000/svg";
let polling = 0;
let volume = "";

export const hideDisks = () => clearTimeout(polling);

export async function disks(show, alive) {
  clearTimeout(polling);
  const state = await ask("disks");
  if (!alive()) return;
  const again = () => alive() && disks(show, alive);
  const bad = state.disks.filter(({ notes }) => notes.some(({ tone }) => tone === "bad"));
  const known = state.disks.filter(readable);
  const title = bad.length ? `${bad.length === 1 ? bad[0].name : `${bad.length} dyski`}: zrób kopię danych`
    : !state.disks.length ? "Nie widać żadnego dysku" : !known.length ? "Stanu dysków jeszcze nie znam" : known.length < state.disks.length ? `${count(known.length)} z ${count(state.disks.length)} dysków jest w porządku, reszty nie znam` : "Dyski są w porządku";
  const parts = state.disks.map(card);
  if (known.length < state.disks.length) parts.unshift(access(state, again));
  parts.push(speed(state, again));
  if (Date.parse(state.at) > 0) {
    const last = make("p", `Ostatni odczyt: ${when(Date.parse(state.at))}. Blackbox zagląda tu kilka razy na dobę i ostrzeże, gdy coś zacznie się psuć. `, "dim");
    // Dysk ze starszą datą niż reszta przeczytał administrator, więc odświeży go też tylko on.
    const old = state.disks.some(({ at }) => Date.parse(state.at) - Date.parse(at) > 60_000);
    if (known.length === state.disks.length) parts.push(last, button("Odczytaj teraz", async () => { await send(old ? "disks/all" : "disks/refresh", true); again(); }));
    else parts.push(last);
  }
  show(title, ...parts);
  if (state.speed.running || state.reading) polling = setTimeout(() => again()?.catch?.(() => {}), POLL_MS);
}

const readable = ({ wear, hours, errors, moved, failing }) => failing || [wear, hours, errors, moved].some((value) => value !== null);

function card(disk) {
  const box = make("article", "", disk.notes.some(({ tone }) => tone === "bad") ? "drive bad" : "drive");
  const heading = make("div", "", "row");
  heading.append(make("h2", disk.name), make("span", [disk.kind, bytes(disk.size)].join(", "), "dim"));
  box.append(heading);
  for (const { tone, text } of disk.notes) box.append(make("p", text[0].toUpperCase() + text.slice(1) + ".", tone === "bad" ? "alarm" : ""));
  if (!readable(disk)) {
    box.append(make("p", disk.reason ? `Nawet administrator nie dostał odczytu: ${disk.reason}.` : disk.temperature === null ? "Czeka na odczyt administratora." : `${disk.temperature}°C, reszty stanu nie podaje.`, "dim"));
    return box;
  }
  if (disk.wear !== null) {
    const gauge = make("div", "", disk.wear >= 90 ? "gauge tight" : "gauge");
    const used = make("i");
    used.style.transform = `scaleX(${Math.min(1, disk.wear / 100)})`;
    gauge.append(used);
    box.append(make("p", `Zużycie ${disk.wear}% zapasu przewidzianego przez producenta. ${disk.outlook}`), gauge);
  }
  const facts = [
    ["Działa łącznie", disk.hours, (value) => `${count(value)} godz.`], ["Temperatura", disk.temperature, (value) => `${value}°C`],
    ["Zapisane", disk.written, (value) => `${count(value)} TB`], ["Zapasowe bloki", disk.spare, (value) => `${value}%`],
    ["Błędy danych", disk.errors, count], ["Odłożone sektory", disk.moved, count], ["Nieczytelne sektory", disk.pending, count],
    ["Błędy kabla", disk.cable, count], ["Nagłe wyłączenia", disk.unsafe, count],
  ].filter(([, value]) => value !== null);
  if (Date.now() - Date.parse(disk.at) > 12 * 3_600_000) box.append(make("p", `Odczyt: ${when(Date.parse(disk.at)).toLowerCase()}`, "dim"));
  const grid = make("dl", "", "vitals");
  for (const [name, value, say] of facts) {
    const pair = make("div");
    pair.append(make("dt", name), make("dd", say(value)));
    grid.append(pair);
  }
  box.append(grid);
  const track = history(disk);
  if (track) box.append(track);
  return box;
}

/** Linia zużycia albo liczby uszkodzeń, zależnie od tego, co dysk podaje i co się zmieniało. */
function history({ history: records }) {
  const span = records.length > 1 ? Date.parse(records.at(-1).at) - Date.parse(records[0].at) : 0;
  if (span < 3 * 86_400_000) return null;
  const [name, pick] = [["Odłożone sektory", (one) => one.moved], ["Błędy danych", (one) => one.errors], ["Zużycie, %", (one) => one.wear], ["Zapisane, TB", (one) => one.written]]
    .find(([, value]) => value(records[0]) !== null && value(records.at(-1)) > value(records[0])) ?? [];
  if (!name) return make("p", `Od ${when(Date.parse(records[0].at)).split(" o ")[0].toLowerCase()} nic się nie pogorszyło.`, "dim");
  const values = records.map(pick);
  const [low, high] = [Math.min(...values), Math.max(...values)];
  const svg = document.createElementNS(SVG, "svg");
  svg.setAttribute("viewBox", "0 0 1000 60");
  svg.setAttribute("preserveAspectRatio", "none");
  const line = document.createElementNS(SVG, "path");
  line.setAttribute("d", records.map(({ at }, i) => `${i ? "L" : "M"}${((Date.parse(at) - Date.parse(records[0].at)) / span) * 1000} ${57 - ((values[i] - low) / Math.max(1e-9, high - low)) * 54}`).join(""));
  svg.append(line);
  const box = make("div", "", "drive-line");
  const digits = (value) => (value < 10 ? value.toFixed(1).replace(/\.0$/, "").replace(".", ",") : count(value));
  box.append(make("span", `${name}: ${digits(low)} → ${digits(high)}`, "dim"), svg);
  return box;
}

function access({ driver, reading, refused }, again) {
  if (reading) return group("Czytam dyski", "System zapyta o zgodę. Odczyt trwa kilka sekund.", make("p", "Czekam na wynik", "working"));
  const buttons = make("div", "", "actions");
  buttons.append(button("Odczytaj wszystkie dyski", async () => { await send("disks/all", true); again(); }, "main"));
  if (driver.supported && (driver.service === "missing" || driver.outdated)) {
    const link = make("a", driver.service === "missing" ? "Zainstaluj Blackbox Sensors" : "Zaktualizuj Blackbox Sensors", "button");
    link.href = "#settings/sensors";
    buttons.append(link);
  }
  const box = group("Dyski, które milczą", driver.supported ? "Dyski SATA pokazują swój stan tylko administratorowi. Wystarczy jedna zgoda, całego Blackboxa nie trzeba tak uruchamiać. Usługa Blackbox Sensors czyta je potem sama co kilka godzin." : "Na Linuksie stan dysków czyta smartctl z pakietu smartmontools, za zgodą administratora.", buttons);
  if (refused) box.append(make("p", refused[0].toUpperCase() + refused.slice(1), "alarm"));
  return box;
}

function speed({ speed: test, volumes }, again) {
  volume ||= volumes[0];
  const box = group("Prędkość", "Pomiar na pliku 1 GB, z pominięciem pamięci podręcznej. Zapisze na dysku kilka gigabajtów i posprząta po sobie.");
  if (test.running) {
    const gauge = make("div", "", "gauge");
    const fill = make("i");
    fill.style.transform = `scaleX(${test.percent / 100})`;
    gauge.append(fill);
    box.append(make("p", `${test.phase}, ${test.volume}`, "working"), gauge);
  }
  if (test.failure) box.append(make("p", test.failure, "alarm"));
  if (test.results.length) {
    const most = Math.max(...test.results.map(({ mb }) => mb));
    for (const { name, mb, per, latency } of test.results) {
      const row = make("div", "", "check");
      const line = make("div", "", "bar-line");
      const fill = make("i");
      fill.style.transform = `scaleX(${mb / most})`;
      line.append(fill);
      row.append(make("span", name), line, make("b", `${count(mb)} MB/s`), make("small", per ? `${count(per)} na sekundę, ${count(latency)} µs` : ""));
      box.append(row);
    }
    if (!test.running) box.append(make("p", `${test.volume}, ${when(Date.parse(test.at))}. Zapełniony albo rozgrzany dysk i programy w tle obniżają wynik.`, "dim"));
  }
  const actions = make("div", "", "actions");
  if (test.running) actions.append(button("Przerwij", async () => { await send("disks/speed", ""); again(); }));
  else {
    if (volumes.length > 1) actions.append(segments("speed-volume", volumes.map((one) => [one, one.replace(/\\$/, "")]), volume, (value) => (volume = value)));
    actions.append(button(test.results.length ? "Zmierz jeszcze raz" : "Zmierz", async () => {
      if (!(await confirm(`Zmierzyć ${volume}?`, `Potrwa około ${duration(30_000)}. Zamknij gry i pobieranie, bo zaniżą wynik.`, "Zmierz"))) return;
      await send("disks/speed", volume);
      again();
    }));
  }
  box.append(actions);
  return box;
}
