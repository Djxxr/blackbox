// Konfigurator przy pierwszym uruchomieniu. Nic nie zapisuje, dopóki nie dojdzie się do końca albo go nie pominie.

import { driverCard } from "./driver.js";
import { Trace } from "./live.js";
import { applyLook } from "./look.js";
import { enter } from "./motion.js";
import { asIs, ask, confirm, element, make, send, toggle } from "./words.js";

const ALL = [tongue, hello, voice, reading, hardware, running, deeper];
const UPDATES = "Once a day, Blackbox asks GitHub for the latest version number. It sends nothing about you or the computer, but GitHub sees the IP address. It installs only when you click.";
const TONGUES = [["en", "English", "Choose your language"], ["pl", "Polski", "Wybierz język"], ["de", "Deutsch", "Wähle deine Sprache"]];
let steps = ALL;

let step = 0;
let draft = {};
let autostart = false;
let windows = true;
let releases = false; // czy ta kompilacja wie, gdzie szukać nowych wersji
let trace = null; // żywy zapis CPU na pierwszej stronie
let polling = 0;

/** Kto ma konfigurator za sobą, a nie widział pytania o sterownik, dostaje raz tylko tę jedną stronę. */
export async function offerDriver() {
  const { supported, service } = await ask("driver");
  if (supported && service === "missing") await openSetup([hardware]);
  else await send("settings", { offered: true });
}

/** Kto ma konfigurator za sobą, dostaje to pytanie raz. Bez zgody Blackbox o nic nie pyta internetu. */
export async function askAboutUpdates() {
  const { available, setup } = await ask("setup");
  if (!available || setup.managed) return;
  const updates = await confirm("Check for new versions?", UPDATES, "Check daily");
  await send("settings", { updates, asked: true });
  if (updates) await send("setup", "check");
}

export async function openSetup(only = null) {
  const dialog = element("setup");
  if (dialog.open) return;
  const [state, now, { available, setup }] = await Promise.all([ask("settings"), ask("now"), ask("setup")]);
  releases = available && !setup.managed;
  draft = { ...state.settings };
  autostart = state.autostart;
  windows = now.system === "windows";
  steps = only ?? ALL.filter((page) => windows || page !== hardware); // Linux ma czujniki bez sterownika
  step = 0;
  dialog.showModal();
  render(0);
}

/** Zapisuje tylko to, co człowiek zobaczył. Pominięcie zostawia ustawienia takie, jakie są. */
async function finish(whole) {
  const dialog = element("setup");
  quiet();
  try {
    const everything = whole && steps.length > 1;
    if (everything) await send("autostart", autostart);
    applyLook(await send("settings", { ...(everything ? draft : {}), setup: true, offered: true, ...(everything ? { asked: true } : {}) }));
    dialog.close();
    if (everything && releases && draft.updates) await send("setup", "check");
    if (whole) dispatchEvent(new Event("hashchange"));
  } catch (error) {
    element("setup-problem").textContent = error.message;
  }
}

function quiet() {
  clearInterval(polling);
  trace?.stop();
  trace = null;
}

function render(direction) {
  quiet();
  const page = element("setup-page");
  const [title, ...content] = steps[step]();
  const heading = make("h1", title);
  heading.tabIndex = -1;
  page.replaceChildren(heading, ...content);
  page.scrollTop = 0;
  const canvas = page.querySelector("canvas");
  if (canvas) {
    trace = new Trace();
    trace.attach("cpu", canvas);
    trace.start().catch(() => {});
    const measure = async () => trace?.add(await ask("now"));
    measure().catch(() => {});
    polling = setInterval(() => measure().catch(() => {}), 2000);
  }
  heading.focus({ preventScroll: true });
  if (direction) enter(page, { x: direction * 44, duration: 320 });
  element("setup-problem").textContent = "";
  element("setup-back").hidden = !step;
  element("setup-next").textContent = steps.length === 1 ? "Close" : step === steps.length - 1 ? "Done" : "Next";
  element("setup-skip").hidden = steps.length === 1;
  element("setup-count").textContent = steps.length > 1 ? `${step + 1} of ${steps.length}` : "";
  element("setup-line").style.transform = `scaleX(${(step + 1) / steps.length})`;
}

const change = (name) => async (value) => { draft[name] = value; };

/** The first question has to be readable for everyone, so it stands in all three languages at once. */
function tongue() {
  const options = make("div", "", "voices three");
  for (const [value, name, question] of TONGUES) {
    const label = make("label");
    label.lang = value;
    const input = make("input");
    Object.assign(input, { type: "radio", name: "tongue", value, checked: document.documentElement.lang === value });
    input.addEventListener("change", async () => {
      sessionStorage.setItem("setup", "open"); // the window comes back in the new language, on the same page
      await send("settings", { language: value });
      location.reload();
    });
    const body = make("span");
    body.append(make("b", name), make("small", question));
    label.append(input, body);
    options.append(label);
  }
  return ["Choose your language", options, make("p", "You can change it later in Settings, General.", "dim")];
}

function hello() {
  const facts = make("ul", "", "plain-list");
  facts.append(
    row("Recording", "Every 2 seconds it records what the CPU, RAM, disk and GPU are doing. After a crash you can go back and see what was happening a moment earlier."),
    row("Explains", "Turns Blue Screens, freezes and Event Log entries into plain sentences. Facts always stand apart from guesses."),
    row("Stays with you", "No account and no cloud. Nothing leaves this computer unless you copy the report yourself."),
  );
  return ["Blackbox remembers what happened to your computer", facts,
    make("p", "This isn't an antivirus and doesn't replace one. It also repairs nothing without asking.", "dim"),
    make("p", "Your CPU right now:", "live-title"), make("canvas")];
}

function row(name, text) {
  const item = make("li");
  item.append(make("b", name), make("span", text));
  return item;
}

function voice() {
  const options = make("div", "", "voices");
  const add = (value, name, note, sample) => {
    const label = make("label");
    const input = make("input");
    Object.assign(input, { type: "radio", name: "voice", checked: draft.style === value });
    input.addEventListener("change", () => (draft.style = value));
    const body = make("span");
    body.append(make("b", name), make("small", note), sample);
    label.append(input, body);
    options.append(label);
  };
  const plain = make("span", "", "sample");
  plain.append(make("strong", "The disk responded too slowly"), "Windows had to repeat a write or a read. The computer may have frozen at that moment.");
  const raw = make("span", "", "sample");
  raw.append(make("strong", asIs("disk, ID 153")), "The IO operation at logical block address 0x2a4c10 for Disk 0 was retried.");
  add("plain", "In plain words", "Every known entry comes with an explanation and a hint about what to do next.", plain);
  add("technical", "Technical", "Source, ID and original text. No explanations up front.", raw);
  const large = toggle("Larger text", "Enlarges the whole window.", draft.text === "large", async (on) => {
    draft.text = on ? "large" : "normal";
    applyLook({ ...draft, style: "plain" });
  });
  const whole = toggle("Show everything right away", "Without this the menu has only the most important places. The “Show everything” button reveals the rest.", draft.mode === "full", async (on) => { draft.mode = on ? "full" : "simple"; });
  return ["How should it talk to you?", options, large, whole];
}

function reading() {
  const own = (name, title, note) => toggle(title, note, draft[name], change(name));
  return ["What may it read?", make("p", "Everything works on a standard account, without an administrator. Turn off what you don't want.", "dim"),
    own("eventLog", windows ? "Event Log" : "Journal", "Crashes, Blue Screens and disk errors. Without it Blackbox sees only load and freezes."),
    own("sensors", "Sensors", "Temperatures, voltages, fans and battery. They help tell overheating from a fault."),
    own("inventory", "List of programs, drivers and settings", "Makes it possible to say what changed before a failure."),
    own("window", "Name of the program in the foreground", "Only the name, never the window title."),
    own("network", "Network checks", "Tells you whether the network or the computer is lagging. It pings the router, 1.1.1.1 and 8.8.8.8, and asks DNS for example.com. This goes out to the internet, so it stays off until you decide otherwise."),
    ...(releases ? [own("updates", "Check for new versions", UPDATES)] : [])];
}

function hardware() {
  return ["Add CPU temperature and voltages?",
    make("p", "They help when the computer turns itself off: you can see whether it overheated or the power supply was sagging.", "dim"),
    driverCard(),
    make("p", "Nothing gets installed without a click. You can come back to this in Settings, Sensors.")];
}

function segments(title, note, name, options) {
  const box = make("fieldset", "", "toggle");
  const text = make("span");
  text.append(make("b", title), make("small", note));
  const list = make("span", "", "segments");
  for (const [value, label] of options) {
    const option = make("label");
    const input = make("input");
    Object.assign(input, { type: "radio", name: `setup-${name}`, checked: draft[name] === value });
    input.addEventListener("change", () => (draft[name] = value));
    option.append(input, make("span", label));
    list.append(option);
  }
  box.append(make("legend", title), text, list);
  return box;
}

function running() {
  return ["When should it run?",
    toggle("Autostart", "Recommended. Blackbox only sees what happens while it runs, so without autostart there may be no measurements after a crash.", autostart, async (on) => { autostart = on; }),
    segments("Frequency", "Eco is lighter for a laptop on battery, but a short freeze may slip through.", "interval", [[2, "Standard"], [5, "Eco"]]),
    segments("How much to keep", "A month usually takes less than 200 MB.", "keep", [[7, "7 days"], [30, "30 days"], [90, "90 days"]]),
    segments("Notifications", "“Important” means a Blue Screen, a sudden power-off, a disk error or overheating.", "alert", [["off", "None"], ["serious", "Important"], ["all", "All"]])];
}

function deeper() {
  const own = (name, title, note) => toggle(title, note, draft[name], change(name));
  return ["A deeper reading, only when you ask",
    make("p", `These sources need an administrator. Turning them on here starts nothing: reading begins only after you click Deep scan in Settings, and ${windows ? "Windows" : "system"} asks for approval every time.`, "dim"),
    own("smart", "SMART", "Disk health: wear, temperature, errors. Warns you before a disk fails."),
    ...(windows ? [own("dumps", "Minidumps", "Files left by a Blue Screen. They can point to the driver where the error occurred.")] : []),
    own("boot", "Boot log", "How long the system took to boot and what slowed it down."),
    make("p", "You can change all of this later in Settings.")];
}

element("setup-next").addEventListener("click", () => {
  if (step === steps.length - 1) return finish(true);
  step++;
  render(1);
});
element("setup-back").addEventListener("click", () => {
  step--;
  render(-1);
});
element("setup-skip").addEventListener("click", () => finish(false));
element("setup").addEventListener("cancel", (event) => {
  event.preventDefault(); // Esc działa jak pominięcie, żeby konfigurator nie wracał przy każdym otwarciu
  finish(false);
});
