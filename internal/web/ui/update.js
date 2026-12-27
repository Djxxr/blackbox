// A new version: the question when the window opens, and the screen that stays from the click until the new version takes over.
//
// The bar is the line from the logo. It moves only when something really happens: 0 to 0.7 is the download, then the approval and
// installing, and the end belongs to the new version. While the length of a step can't be known, only the pulse runs along the line.

import { animate, calm, setStill, tween } from "./motion.js";
import { asIs, ask, element, make, send } from "./words.js";

const LOOK_MS = 150;
const KNOCK_MS = 250;
const PATIENCE_MS = 60_000; // the new version has this long to answer
const DOWNLOADED = 0.7;
const INSTALLED = 0.86;
const [LEFT, IN, OUT, RIGHT, LINE] = [276, 290, 430, 720, 105]; // the ends of the line and the sides of the logo in the drawing
const BEAT = [[0, 0], [10, 0], [16, -20], [25, 26], [31, -9], [35, 0], [44, 0]];
const BEAT_MS = 1500;
const SPEED = 0.62; // of the width in a millisecond

let working = false;

/** When the window opens: a question, if there is something to ask about. */
export async function offerRelease() {
  await send("setup", "look");
  dispatchEvent(new Event("news"));
  const { fresh, skipped, later, step } = await ask("setup");
  if (fresh && !skipped && !later && !step && !document.querySelector("dialog[open]")) await openRelease();
}

export async function openRelease() {
  const { fresh, version, notes, code } = await ask("setup");
  if (!fresh || working) return;
  const dialog = element("release");
  element("release-title").textContent = `Blackbox ${fresh} is available`;
  element("release-from").textContent = `You have ${version}.`;
  element("release-news").replaceChildren(...notes.map((note) => make("li", asIs(note))));
  element("release-code").hidden = !code;
  dialog.returnValue = "";
  dialog.showModal();
  dialog.focus(); // not the button, so that a stray Enter agrees to nothing
  await new Promise((resolve) => dialog.addEventListener("close", resolve, { once: true }));
  if (dialog.returnValue === "update") return runUpdate("update", fresh);
  await (dialog.returnValue === "skip" ? send("settings", { skipped: fresh }) : send("setup", "later"));
  dispatchEvent(new Event("news"));
}

element("release-code").addEventListener("click", () => send("setup", "code").catch(console.error));

/** The whole way from the click to the new version. `action` is "update" or "install". */
export async function runUpdate(action, version) {
  if (working) return;
  working = true;
  const dialog = element("updating");
  const line = drawLine(0);
  element("updating-title").textContent = action === "update" ? `Updating to ${version}` : `Installing ${version}`;
  element("updating-way").hidden = true;
  const say = (text) => (element("updating-step").textContent = text);
  say(action === "update" ? "Downloading" : "Starting");
  if (!dialog.open) {
    dialog.showModal();
    animate(element("pulse-logo"), [{ opacity: 0, transform: "scale(0.86)" }, { opacity: 1, transform: "none" }], { duration: 600 });
    animate(dialog.querySelector(".road"), [{ opacity: 0, transform: "scaleX(0)" }, { opacity: 1, transform: "none" }], { duration: 800, delay: 150 });
  }
  let handed = false; // from here on the previous version is already gone
  try {
    const pass = await send("setup", action);
    await follow(line, say, action === "update" ? DOWNLOADED : 0);
    handed = true;
    say("Starting the new version");
    line.to(INSTALLED);
    await knock(pass);
    await line.reached();
    sessionStorage.setItem("updated", JSON.stringify({ version, still: calm(), title: element("updating-title").textContent, step: element("updating-step").textContent }));
    location.replace("/");
  } catch (error) {
    line.stop();
    dialog.classList.add("failed");
    element("updating-title").textContent = handed ? "The new version is installed but didn't start" : "Stopped, nothing has changed";
    say(error.message);
    element("updating-way").hidden = false;
    element("updating-again").onclick = () => { dialog.classList.remove("failed"); runUpdate(action, version); };
    working = false;
  }
}

element("updating").addEventListener("cancel", (event) => working && event.preventDefault());
element("updating").addEventListener("close", () => element("updating").classList.remove("failed"));

/** Follows the steps until this version hands over. When it falls silent during the last one, it has already been replaced. */
async function follow(line, say, downloaded) {
  for (let stage = ""; ; await rest(LOOK_MS)) {
    const now = await ask("setup").catch((error) => {
      if (stage === "install") return null;
      throw error;
    });
    if (!now) return;
    if (now.failure) throw new Error(now.failure);
    stage = now.stage;
    if (stage === "start") return;
    if (stage === "download") {
      line.to((Math.max(0, now.percent) / 100) * downloaded);
      say(now.percent > 0 ? `Downloading, ${now.percent}%` : "Downloading");
    } else if (stage === "install") {
      line.to(downloaded);
      say("Installing. The system will ask for approval.");
    }
  }
}

/** Knocks until the new version opens the door. The pass gives this window its cookie, so no other window is needed. */
async function knock(pass) {
  for (const start = Date.now(); Date.now() - start < PATIENCE_MS; await rest(KNOCK_MS)) {
    const answer = await fetch(`/enter?ticket=${encodeURIComponent(pass)}`).catch(() => null);
    if (answer?.ok) return;
  }
  throw new Error("Open Blackbox from its icon.");
}

const rest = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

/** The first moments of the new version: the line reaches the end, the logo beats once and the black screen lifts. */
export async function arrive() {
  const saved = sessionStorage.getItem("updated");
  if (!saved) return;
  sessionStorage.removeItem("updated");
  const { version, still } = JSON.parse(saved);
  if (still) setStill(true);
  working = true;
  const dialog = element("updating");
  const line = drawLine(INSTALLED); // index.html has the same position drawn from the start
  element("updating-title").textContent = `Blackbox ${version}`;
  element("updating-step").textContent = "Ready";
  dialog.classList.add("instant");
  dialog.showModal();
  line.to(1);
  await line.reached();
  line.stop();
  dialog.classList.add("ready");
  animate(element("pulse-logo"), [{ transform: "none" }, { transform: "scale(1.09)", offset: 0.22 }, { transform: "scale(0.985)", offset: 0.5 }, { transform: "none" }], { duration: 700 });
  dialog.querySelectorAll(".rings rect").forEach((ring, i) => animate(ring,
    [{ opacity: 0.9, transform: "none", strokeWidth: 5 }, { opacity: 0, transform: "scale(2.6)", strokeWidth: 0.5 }], { duration: 1100, delay: 90 + i * 170 }));
  await rest(calm() ? 700 : 1250);
  document.documentElement.classList.remove("arriving");
  for (const part of [document.querySelector("header"), document.querySelector("main")]) animate(part, [{ opacity: 0, transform: "scale(0.985)" }, { opacity: 1, transform: "none" }], { duration: 520 });
  dialog.classList.remove("instant");
  dialog.close();
  working = false;
}

/** The line with the pulse. `to` sets where it is heading, and the way there is smooth no matter how unevenly the news comes. */
function drawLine(start) {
  let [now, goal, speed, last, frame] = [start, start, 0, performance.now(), 0];
  let arrived = () => {};
  const began = last;
  const quiet = calm();
  const draw = (time) => {
    const x = now * RIGHT;
    // Beats start at the left edge one after another and disappear in the head of the line.
    const beats = quiet ? [] : [0, 1].map((i) => ((time - began - i * BEAT_MS) % (2 * BEAT_MS)) * SPEED).filter((at) => at > 0);
    element("pulse-left").setAttribute("d", stroke(0, Math.min(x, LEFT), beats));
    element("pulse-right").setAttribute("d", x > OUT + 14 ? stroke(OUT + 14, x, beats) : "");
    element("pulse-fill").firstElementChild.setAttribute("width", Math.max(0, Math.min(x, OUT) - IN));
    const inside = x > LEFT && x < OUT + 14;
    for (const id of ["pulse-head", "pulse-glow"]) {
      element(id).setAttribute("transform", `translate(${x} ${LINE})`);
      element(id).style.opacity = inside || x < 1 || now >= 1 ? 0 : 1;
    }
    const near = x > IN && beats.some((at) => at > IN + 20 && at < OUT - 40);
    element("pulse-logo").classList.toggle("beat", near);
  };
  const step = (time) => {
    const passed = Math.min(50, time - last) / 1000;
    last = time;
    // A critically damped spring: no jumps, no swinging back. The top speed lets the eye follow even a very fast download.
    speed += (70 * (goal - now) - 17 * speed) * passed;
    speed = Math.max(0, Math.min(speed, 0.62));
    now = Math.min(goal, now + speed * passed);
    if (quiet || goal - now < 0.002) now = goal;
    draw(time);
    if (now === goal) arrived();
    frame = requestAnimationFrame(step);
  };
  frame = requestAnimationFrame(step);
  draw(last);
  return {
    to(value) { goal = Math.max(goal, value); },
    reached: () => new Promise((resolve) => (arrived = resolve)),
    stop() {
      cancelAnimationFrame(frame);
      draw(began); // without beats
    },
  };
}

/** The line from `a` to `b` with the beats that are on it at the moment. */
function stroke(a, b, beats) {
  if (b <= a) return "";
  let path = `M${a} ${LINE}`;
  for (const at of beats.toSorted((x, y) => x - y)) {
    if (at < a || at + 44 > b) continue;
    // A beat grows out of the line and goes back into it, so nothing appears suddenly at the ends.
    const size = Math.min(1, (at - a) / 40, (b - at - 44) / 40);
    for (const [x, y] of BEAT) path += `L${(at + x).toFixed(1)} ${(LINE + y * size).toFixed(1)}`;
  }
  return `${path}H${b.toFixed(1)}`;
}
