// The opening: the line from the logo runs through the window and turns into the diagram of the computer.
// The first half is pure CSS and covers the time the window needs anyway. The second one starts only when the content is ready.

import { animate } from "./motion.js";
import { element } from "./words.js";

const AT_LEAST = 620; // the line has to reach the logo first
const AT_MOST = 2600; // the content can come later, but nobody waits for the animation
const root = document.documentElement;
const began = performance.now();

export const opening = root.classList.contains("opening");

/** `ready` is a promise of the first view. */
export async function introduce(ready) {
  if (!opening) return;
  const skip = new Promise((resolve) => ["pointerdown", "keydown"].forEach((name) => addEventListener(name, resolve, { once: true })));
  const rest = (ms) => new Promise((resolve) => setTimeout(resolve, Math.max(0, ms - (performance.now() - began))));
  await Promise.race([Promise.all([ready.catch(() => {}), rest(AT_LEAST)]), rest(AT_MOST), skip]);
  const intro = element("intro");
  root.classList.remove("opening");
  intro.classList.add("leaving");
  setTimeout(() => intro.remove(), 700);
  animate(document.querySelector("header"), [{ opacity: 0, transform: "translateY(-14px)" }, { opacity: 1, transform: "none" }], { duration: 420, delay: 120 });
  if (element("overview").hidden) {
    animate(document.querySelector("main"), [{ opacity: 0, transform: "translateY(12px)" }, { opacity: 1, transform: "none" }], { duration: 460, delay: 100 });
    return;
  }
  unfold();
}

/** The case and the wires draw themselves, and the parts come out from the middle one after another. */
function unfold() {
  const wires = element("wires");
  for (const line of wires.querySelectorAll(".case, .track path")) {
    line.setAttribute("pathLength", 1);
    line.style.strokeDasharray = 1;
    animate(line, [{ strokeDashoffset: 1 }, { strokeDashoffset: 0 }], { duration: 620, easing: "cubic-bezier(0.5, 0, 0.2, 1)" });
    setTimeout(() => { line.style.strokeDasharray = ""; line.removeAttribute("pathLength"); }, 700);
  }
  for (const flow of wires.querySelectorAll(".flow, .screws")) animate(flow, [{ opacity: 0 }, { opacity: 1 }], { duration: 300, delay: 520 });
  const middle = [380, 200];
  for (const part of document.querySelectorAll("#machine .part, #case-fans a")) {
    const [x, y] = [part.offsetLeft + part.offsetWidth / 2 - middle[0], part.offsetTop + part.offsetHeight / 2 - middle[1]];
    animate(part, [{ opacity: 0, transform: `translate(${-x * 0.16}px, ${-y * 0.16}px) scale(0.94)` }, { opacity: 1, transform: "none" }], { duration: 480, delay: 60 + Math.hypot(x, y) * 0.55 });
  }
  const rest = [document.querySelector("#overview .top"), element("panel"), document.querySelector("#overview footer")];
  rest.forEach((part, i) => animate(part, [{ opacity: 0, transform: i === 1 ? "translateX(18px)" : "translateY(10px)" }, { opacity: 1, transform: "none" }], { duration: 460, delay: 240 + i * 70 }));
}
