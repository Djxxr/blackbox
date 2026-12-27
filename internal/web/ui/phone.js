// Phone: crashes, battery and space of an Android phone on a cable. Everything here only reads.

import { asIs, ask, button, bytes, count, duration, group, make, plural, send, when } from "./words.js";

const POLL_MS = 1500;
const WAIT_MS = 4000;
const STATES = {
  ask: "Unlock the phone and tap “Allow” on its screen.",
  blocked: "The system doesn't let your account talk to this phone. Install the android-udev or android-sdk-platform-tools-common package and plug the phone in again.",
  offline: "The phone doesn't answer. Unplug the cable and plug it in again.",
};
let polling = 0;

export const hidePhone = () => clearTimeout(polling);

export async function phone(show, alive) {
  clearTimeout(polling);
  const state = await ask("phone");
  if (!alive()) return;
  const again = () => alive() && phone(show, alive);
  const { report, running, phones } = state;
  const parts = [];
  if (state.failure) parts.push(make("p", state.failure, "alarm"));
  if (!state.adb) parts.push(...missing(state, again));
  else if (running) parts.push(make("p", "Reading the phone. This takes up to a minute. Keep it plugged in and unlocked.", "working"));
  else {
    parts.push(...phones.map((one) => row(one, report, again)));
    if (!phones.length && !report) parts.push(howTo());
    else if (!phones.length) parts.push(make("p", "The phone is no longer connected. This is what it said before.", "dim"));
  }
  if (report && !running) parts.push(...told(report, again));
  show(title(state), ...parts);
  if (state.adb && !(report && !running)) polling = setTimeout(() => again()?.catch?.(() => {}), running ? POLL_MS : WAIT_MS);
}

function title({ adb, running, report, phones }) {
  if (!adb) return "Connect an Android phone";
  if (running) return "Reading the phone";
  if (report) {
    const all = report.troubles.reduce((sum, one) => sum + one.count, 0);
    return all ? `${asIs(report.name)}: ${plural(all, "crash or hang", "crashes and hangs")}` : `${asIs(report.name)}: no crashes on record`;
  }
  return phones.length ? "The phone is connected" : "Connect an Android phone";
}

function missing({ package: tool }, again) {
  const parts = [make("p", "Blackbox can read an Android phone over a USB cable: why apps crash, how worn the battery is and how much space is left. Nothing gets installed on the phone and nothing is changed there."),
    make("p", "It needs adb, a small free tool from Google. It works on the computer only while you use this page.", "dim")];
  if (!tool) return [...parts, make("p", "Install Android platform tools with your package manager and come back here.")];
  const install = button("Install adb", async () => {
    await send("apps/do", { operation: "install", once: false, apps: [tool] });
    install.disabled = true;
    install.textContent = "Installing";
    const follow = async () => {
      const queue = await ask("apps/queue").catch(() => null);
      if (!queue?.busy) return again();
      polling = setTimeout(follow, POLL_MS);
    };
    polling = setTimeout(follow, POLL_MS);
  }, "main");
  return [...parts, install];
}

function howTo() {
  const steps = make("ol");
  steps.append(...[
    "On the phone open Settings, About phone, and tap “Build number” seven times. That shows the developer options.",
    "In the developer options turn on “USB debugging”.",
    "Plug the phone in with a cable that also carries data and tap “Allow” on its screen.",
  ].map((text) => make("li", text)));
  return group("How to connect", "The names may differ a little between phones. Turn USB debugging off again when you are done, because some banking apps don't like it.", steps,
    make("p", "Waiting for a phone.", "working"), make("p", "iPhones don't share this data over a cable, so only Android works here.", "dim"));
}

function row({ serial, state, model }, report, again) {
  const box = make("div", "", "toggle");
  const text = make("span");
  text.append(make("b", asIs(model || serial)), make("small", STATES[state] ?? "Connected and ready to read."));
  box.append(text);
  if (state === "ready") box.append(button(report ? "Read again" : "Read the phone", async () => { await send("phone", serial); again(); }, report ? "" : "main"));
  return box;
}

function told(report, again) {
  const { battery } = report;
  const parts = [];
  if (report.findings.length) {
    const list = make("ul", "", "known");
    list.append(...report.findings.map(({ tone, text }) => make("li", text, tone === "bad" ? "alarm" : "")));
    parts.push(list);
  }
  const grid = make("dl", "", "vitals");
  for (const [name, value] of [
    ["Android", report.android && asIs(report.android)], ["Security update", report.patch && asIs(report.patch)],
    ["Battery", battery.level >= 0 && `${battery.level}%`], ["Battery temperature", battery.temperature > 0 && `${battery.temperature}°C`],
    ["Free space", report.total && `${bytes(report.free)} of ${bytes(report.total)}`], ["On since the last start", report.uptime && duration(report.uptime * 1000)],
  ]) {
    if (!value) continue;
    const pair = make("div");
    pair.append(make("dt", name), make("dd", value));
    grid.append(pair);
  }
  parts.push(grid);
  parts.push(group("Crashes and hangs", report.troubles.length ? "From what the phone itself remembers. It usually keeps the last days or weeks." : "The phone has no record of any. It may have been cleared by a restart or an update.", ...report.troubles.map(trouble)));
  if (report.killed > 5) parts.push(make("p", `Android closed background apps ${plural(report.killed, "time", "times")} to free RAM. That's normal, unless apps keep starting over when you switch between them.`, "dim"));
  if (report.silent.length) parts.push(make("p", `This phone didn't say: ${report.silent.join(", ")}.`, "dim"));
  parts.push(make("p", "Blackbox keeps this only in memory. It disappears when you close Blackbox.", "dim"), button("Forget it now", async () => { await send("phone", ""); again(); }));
  return parts;
}

function trouble({ app, version, kind, title: name, meaning, step, count: size, last, first, reason, lines }) {
  const box = make("details", "", "entry-log");
  const head = make("summary");
  const text = make("span");
  text.append(make("b", kind === "system" ? name : asIs(app)), make("small", kind === "system" ? "" : name));
  head.append(make("i", "", "dot notable"), text, make("span", size > 1 ? `${when(last)}, ${plural(size, "time", "times")} in total` : when(last), "dim"));
  const body = make("div", "", "body");
  body.append(make("p", meaning), make("p", step));
  if (size > 1) body.append(make("p", `First seen ${when(first, true)}.`, "dim"));
  if (version) body.append(make("p", `App version: ${asIs(version)}`, "dim"));
  if (reason) body.append(make("pre", asIs(lines?.length ? lines.join("\n") : reason)));
  box.append(head, body);
  return box;
}
