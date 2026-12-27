// Settings: how to record, what may be read and what happens with it.

import { driverCard } from "./driver.js";
import { ACCENTS, applyLook, usable } from "./look.js";
import { enter } from "./motion.js";
import { openSetup } from "./setup.js";
import { openRelease, runUpdate } from "./update.js";
import { asIs, ask, button, bytes, choice, confirm, count, element, group, make, memory, plural, send, share, toggle, when } from "./words.js";

const TABS = { general, look, recording, sensors, access, about };
const POLL_MS = 700;
const SOURCES = {
  smart: ["SMART", "Disk health: wear, temperature, errors. Warns you before a disk fails."],
  dumps: ["Minidumps", "Files left by a Blue Screen. They can point to the driver where the error occurred."],
  boot: ["Boot log", "How long the system took to boot and what slowed it down."],
};

let tab = "";
let state = null;
let system = "";
let polling = 0;

export async function showSettings(target) {
  const next = target in TABS ? target : "general";
  const moved = next !== tab;
  tab = next;
  clearTimeout(polling);
  for (const link of document.querySelectorAll("#settings .side a")) link.toggleAttribute("aria-current", link.hash === `#settings/${tab}`);
  const [settings, now] = await Promise.all([ask("settings"), ask("now")]);
  [state, system] = [settings, now.system];
  await TABS[tab](now);
  if (moved) enter(element("form"), { y: 10 });
}

const show = (...parts) => element("form").replaceChildren(...parts);

async function save(change) {
  state.settings = await send("settings", change);
  applyLook(state.settings);
}

function general() {
  const { settings } = state;
  const pick = (title, note, name, options) => choice(title, note, name, options, settings[name], async (value) => {
    await save({ [name]: value });
    if (name === "language") location.reload();
  });
  const again = make("button", "Open setup");
  again.type = "button";
  again.addEventListener("click", () => openSetup().catch((error) => (again.textContent = error.message)));
  const wizard = make("div", "", "toggle");
  const text = make("span");
  text.append(make("b", "Setup"), make("small", "The same questions as on first launch."));
  wizard.append(text, again);

  show(
    group("The window", "",
      pick("Scope", "Simple shows the most important places. It turns nothing off, and search still finds the rest.", "mode", [["simple", "Simple"], ["full", "Full"]]),
      pick("Language", "The window, notifications and terminal.", "language", [["en", "English"], ["pl", "Polski"], ["de", "Deutsch"], ["auto", "Same as the system"]]),
      pick("Descriptions", "Technical means source, ID and the original text of an entry, with no explanations up front.", "style", [["plain", "In plain words"], ["technical", "Technical"]]),
      pick("Start view", "Where the window opens.", "start", [["overview", "Overview"], ["issues", asIs("Issues")], ["timeline", "Timeline"], ["hardware/sensors", asIs("Sensors")]])),
    group("At work", "",
      toggle("Autostart", "Blackbox only sees what happens while it runs. Without autostart there may be no measurements after a crash.", state.autostart, (on) => send("autostart", on)),
      pick("Notifications", "“Important” means a Blue Screen, a sudden power-off, a disk error or CPU overheating. “All” adds program crashes.", "alert", [["off", "None"], ["serious", "Important"], ["all", "All"]]),
      wizard));
}

/** Everything here changes at once, so the window itself is the preview. */
function look() {
  const { settings } = state;
  const again = make("button", "Play it");
  again.type = "button";
  again.addEventListener("click", () => {
    sessionStorage.removeItem("opened");
    location.replace("/");
  });
  const intro = toggle("Opening", "The line from the logo runs through the window and turns into the diagram. It takes about a second and holds nothing up.", settings.intro, async (on) => {
    await save({ intro: on });
    again.disabled = !on;
  });
  again.disabled = !settings.intro || settings.motion !== "full";
  const replay = make("p");
  replay.append(again);
  show(
    group("Color", "Buttons, lines and charts. Text stays white, and orange always means an issue.", palette()),
    group("Menu", "", choice("Top of the window", "With icons only, the name appears when you point at one.", "menu", [["both", "Icons and names"], ["icons", "Icons"], ["names", "Names"]], settings.menu, (menu) => save({ menu }))),
    group("Motion", "",
      toggle("Animations", "When off, everything appears at once. It also lowers usage while the window is open.", settings.motion === "full", async (on) => {
        await save({ motion: on ? "full" : "reduced" });
        again.disabled = !on || !state.settings.intro;
      }),
      intro, replay),
    group("Diagram", "",
      toggle("Heat", "Parts on Overview glow from below the closer they get to their temperature limit.", settings.warmth, (on) => save({ warmth: on }))),
    group("Text", "", choice("Size", "Larger enlarges the whole window.", "text", [["normal", "Normal"], ["large", "Larger"]], settings.text, (text) => save({ text }))));
}

function palette() {
  const box = make("div", "", "palette");
  box.role = "radiogroup";
  box.ariaLabel = "Color";
  const note = make("p", "", "dim");
  note.role = "status";
  const own = make("input");
  const chosen = () => {
    const now = state.settings.accent;
    const ready = ACCENTS.some(([value]) => value === now);
    for (const input of box.querySelectorAll("input[type=radio]")) input.checked = input.value === now;
    box.lastChild.classList.toggle("chosen", !ready);
    box.lastChild.style.setProperty("--swatch", ready ? "transparent" : now);
    own.value = now;
  };
  for (const [value, name] of ACCENTS) {
    const label = make("label");
    label.style.setProperty("--swatch", value);
    const input = make("input");
    Object.assign(input, { type: "radio", name: "accent", value });
    input.addEventListener("change", async () => {
      note.textContent = "";
      await save({ accent: value });
      chosen();
    });
    label.append(input, make("i"), make("span", name));
    box.append(label);
  }
  const label = make("label", "", "own");
  own.type = "color";
  own.addEventListener("input", () => document.documentElement.style.setProperty("--accent", usable(own.value) ?? state.settings.accent));
  own.addEventListener("change", async () => {
    const accent = usable(own.value);
    note.textContent = accent === null ? "Orange and red are taken: they mean an issue. Pick another one."
      : accent === own.value ? "" : "This one was too dark to read black text on it, so it got lighter.";
    if (accent) await save({ accent });
    applyLook(state.settings);
    chosen();
  });
  label.append(own, make("i"), make("span", "Your own"));
  box.append(label);
  chosen();
  const whole = make("div");
  whole.append(box, note);
  return whole;
}

function recording(now) {
  const { settings, directory, size } = state;
  const open = make("button", "Open folder");
  open.type = "button";
  open.addEventListener("click", () => send("open", directory).catch((error) => (open.textContent = error.message)));
  const erase = make("button", "Delete history");
  erase.type = "button";
  erase.addEventListener("click", async () => {
    if (!await confirm("Delete the whole history?", "Measurements, system snapshots and the Deep scan result will be deleted. Settings stay. This can't be undone.", "Delete history")) return;
    erase.disabled = true;
    try {
      await send("erase", true);
      erase.textContent = "Deleted";
    } catch (error) {
      erase.textContent = error.message;
    }
  });
  const data = make("div", "", "toggle");
  const text = make("span");
  text.append(make("b", `The history takes up ${bytes(size)}`), make("small", directory));
  const buttons = make("span", "", "buttons");
  buttons.append(open, erase);
  data.append(text, buttons);

  show(group(asIs("Recording"), `Since it started, Blackbox has used ${share(now.selfCpu)} CPU on average, and now takes ${memory(now.selfMem)} of RAM. An open window counts separately, because the browser draws it.`,
    choice("Frequency", "Eco measures less often, so it is lighter for a laptop on battery, but short freezes may slip through.", "interval",
      state.intervals.map((seconds) => [seconds, seconds === 2 ? "Standard, every 2 s" : `Eco, every ${seconds} s`]), settings.interval, (interval) => save({ interval })),
    choice("Freeze sensitivity", "High also shows small stutters. Low keeps only those you really feel.", "slow",
      [["low", "Low"], ["normal", "Medium"], ["high", "High"]], settings.slow, (slow) => save({ slow })),
    choice("How much to keep", "Older measurements are deleted automatically. System changes and events stay for 120 days.", "keep",
      state.keeps.map((days) => [days, `${days} days`]), settings.keep, async (keep) => {
        if (keep < state.settings.keep && !await confirm(`Keep only ${keep} days?`, "Older measurements will be deleted right away.", "Delete older")) return showSettings("recording");
        await save({ keep });
      }),
    data));
}

function sensors() {
  const { settings } = state;
  const windows = system === "windows";
  const own = (name, title, note) => toggle(title, note, settings[name], (on) => save({ [name]: on }));
  const view = make("a", "See sensors");
  view.href = "#hardware/sensors";
  const link = make("p");
  link.append(view);
  const cards = [...new Set(state.cards ?? [])];
  const main = cards.length > 1 ? [group("GPU", "",
    choice("Main card", "Load and temperature come from this card. The automatic choice is the dedicated card, not the one built into the processor.", "card",
      [["", "Automatic"], ...cards.toSorted().map((name) => [name, name])], cards.includes(settings.card) ? settings.card : "", (card) => save({ card })))] : [];
  show(
    ...main,
    group(asIs("Sensors"), "", own("sensors", "Record sensors", "After a crash this shows the last temperatures and voltages."), link),
    ...(windows ? [
      group("CPU temperature, voltages and fans", "", driverCard()),
      group("Other programs", "", own("outside", "Read from LibreHardwareMonitor and HWiNFO", "Works instead of the driver when one of these programs is running on this computer. LibreHardwareMonitor needs its Remote Web Server on, and HWiNFO its Shared Memory Support option.")),
    ] : [make("p", "On Linux the system itself reports the sensors, so there is nothing to install.", "dim")]));
}

async function access() {
  const { settings } = state;
  const windows = system === "windows";
  const own = (name, title, note) => toggle(title, note, settings[name], (on) => save({ [name]: on }));
  const basic = group("Standard account", "Runs in the background all the time. No password and no administrator rights.",
    own("eventLog", windows ? "Event Log" : "Journal", "Crashes, Blue Screens, disk errors. Without it Blackbox sees only load and freezes."),
    own("sensors", "Sensors", "Temperatures, voltages, fans, power draw and battery, every dozen seconds or so."),
    own("inventory", "List of programs, drivers and settings", "Makes it possible to say what changed before a failure."),
    own("window", "Program in the foreground", "Records only the program's name, never the window title. This shows what the freeze happened in."),
    own("network", "Network checks", "Every few seconds it pings the router, 1.1.1.1 and 8.8.8.8, and asks DNS for example.com. This shows whether the network or the computer is lagging. This goes out to the internet."));

  const deep = await ask("deep");
  if (tab !== "access") return;
  const run = make("button", "", "main");
  run.type = "button";
  const answer = make("div", "", "answer");
  const paint = ({ running, failure, report }) => {
    const any = Object.keys(SOURCES).some((name) => state.settings[name]);
    run.disabled = running || !any;
    run.textContent = running ? "Waiting for system approval" : "Run Deep scan";
    answer.replaceChildren(...(failure ? [make("p", `It didn't work: ${failure}.`.replace(/\.\.$/, "."))] : []), ...(report ? result(report) : []));
    clearTimeout(polling);
    if (running) polling = setTimeout(async () => tab === "access" && paint(await ask("deep")), POLL_MS);
  };
  const sources = Object.entries(SOURCES).filter(([name]) => windows || name !== "dumps").map(([name, [title, note]]) =>
    toggle(title, note, settings[name], async (on) => {
      await save({ [name]: on });
      paint(await ask("deep"));
    }));
  run.addEventListener("click", async () => {
    try {
      await send("deep", true);
      paint(await ask("deep"));
    } catch (error) {
      paint({ running: false, failure: error.message, report: deep.report });
    }
  });
  const promise = make("ul", "", "promise");
  promise.append(
    make("li", `${windows ? "Windows" : "System"} will ask for approval every time. Blackbox doesn't see the password and doesn't remember the approval.`),
    make("li", "A separate process reads only what you turn on and closes right away. It changes and installs nothing."),
    make("li", "The result stays on this computer with the rest of the history."));
  const scan = group("Administrator: Deep scan", "A deeper reading on request. Everything is off by default.", ...sources, promise, run, answer);
  const never = group("What Blackbox doesn't read", "File contents, passwords, keystrokes, browser history, window titles or the screen. There is no switch for it, because the program can't do it.");
  show(basic, scan, never);
  paint(deep);
}

function result({ time, disks, dumps, boots, problems, read }) {
  const rows = [make("h3", `Last Deep scan: ${when(Date.parse(time), true)}`)];
  const line = (name, text, alarm) => {
    const row = make("p", "", alarm ? "file alarm" : "file");
    row.append(make("span", name), make("b", text));
    rows.push(row);
  };
  for (const { name, status, wear, temperature, hours, errors } of disks) {
    const facts = [status === "Healthy" || status === "OK" ? "SMART OK" : status];
    if (wear !== null) facts.push(`wear ${wear}%`);
    if (temperature !== null) facts.push(`${temperature}°C`);
    if (hours !== null) facts.push(`${count(hours)} h of use`);
    if (errors) facts.push(plural(errors, "error", "errors"));
    line(name, facts.join(", "), !["Healthy", "OK"].includes(status) || errors > 0 || wear >= 90);
  }
  for (const { file, code, module, kernel } of dumps) {
    line(file, `${code}, ${module ? `${module}${kernel ? " (part of Windows)" : ""}` : "no driver named"}`);
  }
  if (read.includes("dumps") && !dumps.length && system === "windows") line("Minidumps", "Windows hasn't saved any");
  if (boots[0]) line("System boot", `${count(boots[0].total / 1000)} s`);
  else if (read.includes("boot")) line("System boot", "no entries");
  for (const [source, problem] of Object.entries(problems)) line(SOURCES[source][0], problem, true);
  return rows;
}

function about(now) {
  const facts = make("dl");
  for (const [term, text] of [
    ["Version", now.version],
    ["What it's for", "Helps find out why something crashed, froze or slowed down. It gives facts from the Event Log and measurements, and describes causes as leads."],
    ["What it isn't", "It isn't an antivirus and doesn't replace one. It doesn't look for malware or tell you whether something is safe."],
    ["Network", state.settings.network ? "Network checks are on, so Blackbox pings the router, 1.1.1.1 and 8.8.8.8, and asks DNS for example.com. It sends nothing else." : "It never connects anywhere by itself. The window talks only to this computer, and only what you turn on or click goes to the internet."],
    ["License", "GNU GPL 3 or later, with no warranty. Copyright (C) 2026 djxxr."],
  ]) facts.append(make("dt", term), make("dd", text));
  const place = make("article");
  show(place, group("Blackbox", asIs("Open source system diagnostics"), facts));
  installation(place).catch((error) => place.replaceChildren(make("p", error.message, "alarm")));
}

let following = 0;

/** Installing and new versions. Every step begins with a click. */
async function installation(box) {
  clearTimeout(following);
  const { setup, version, available, fresh, at, step, percent, failure } = await ask("setup");
  if (!box.isConnected) return;
  dispatchEvent(new Event("news"));
  const again = () => box.isConnected && installation(box);
  const act = (action) => async () => { await send("setup", action); again(); };
  const parts = [make("h2", "Installation and updates")];
  if (step) {
    parts.push(make("p", percent >= 0 ? `${step}, ${percent}%` : step, "working"));
    following = setTimeout(() => again()?.catch?.(() => {}), 1000);
  }
  if (failure) parts.push(make("p", failure, "alarm"));
  if (setup.managed) parts.push(make("p", "A package manager installed the program and keeps it up to date, with the rest of the system or in Apps.", "dim"));
  else if (setup.here) parts.push(make("p", `Version ${version} is installed in the system. You can uninstall it like any other program.`, "dim"));
  else {
    const row = make("div", "", "toggle");
    const text = make("span");
    text.append(make("b", setup.version ? `Version ${setup.version} is installed, but ${version} is running` : "This file runs from where it lies"),
      make("small", "Installing moves it to a place only an administrator can write to, so nobody can swap it. It also adds the program to the menu and to the list of programs. Recordings and settings stay."));
    row.append(text, button(setup.version ? "Replace with this version" : "Install", () => runUpdate("install", version), setup.version || fresh ? "" : "main"));
    parts.push(row);
  }
  if (available && !setup.managed) {
    parts.push(toggle("Check for new versions", "Asks the release server when you open Blackbox and once a day. It doesn't send the version number or anything about the computer. It installs only after a click.", state.settings.updates, async (on) => {
      await save({ updates: on, asked: true });
      if (on) await act("check")();
    }));
    const row = make("div", "", "toggle");
    const text = make("span");
    text.append(make("b", fresh ? `Version ${fresh} is available` : "New version"), make("small", fresh ? `${version} is running now.` : Date.parse(at) > 0 ? `Checked ${when(Date.parse(at), true)}. You have the latest.` : "Not checked yet."));
    row.append(text, fresh ? button("See what's new", openRelease, "main") : button("Check now", act("check")));
    parts.push(row);
  } else if (!setup.managed) parts.push(make("p", "This build has no release address, so it never checks by itself. Just run the newer file and click “Replace with this version” here.", "dim"));
  box.replaceChildren(...parts);
}
