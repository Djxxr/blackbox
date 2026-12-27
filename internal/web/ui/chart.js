// A large chart of one measurement: it unrolls from the left, has a time axis and reads out what the pointer is over.

import { animate } from "./motion.js";
import { clock, exactClock, make, shortDay } from "./words.js";

const [WIDE, HIGH] = [1000, 100];
const DAY = 86_400_000;
const STEPS = [1, 2, 5, 10, 15, 30, 60, 120, 180, 360, 720, 1440].map((minutes) => minutes * 60_000);
const MOST_TICKS = 6;
const SPACE = "http://www.w3.org/2000/svg";

/** The path of a line in a picture `wide` × `high`. Where nothing was recorded there is a gap. */
export function path(line, bottom, top, wide, high, edge = 3) {
  let result = "";
  let open = false;
  for (const [i, value] of line.entries()) {
    if (value === null) {
      open = false;
      continue;
    }
    const [x, y] = [(i / (line.length - 1)) * wide, high - edge - ((value - bottom) / (top - bottom)) * (high - 2 * edge)];
    result += `${open ? "L" : "M"}${x.toFixed(1)} ${y.toFixed(1)}`;
    if (!open && line[i + 1] == null) result += "h2"; // a lone point has to be visible too
    open = true;
  }
  return result;
}

/** `say` turns a value into text. `still` leaves out the unrolling when only new data has come. */
export function chart({ line, from, to, bottom = 0, top, say, still = false }) {
  const box = make("div", "", "chart");
  box.translate = false; // numbers and hours only
  const picture = document.createElementNS(SPACE, "svg");
  picture.setAttribute("viewBox", `0 0 ${WIDE} ${HIGH}`);
  picture.setAttribute("preserveAspectRatio", "none");
  picture.setAttribute("aria-hidden", "true");
  const trace = document.createElementNS(SPACE, "path");
  trace.setAttribute("d", path(line, bottom, top, WIDE, HIGH, 0));
  picture.append(trace);

  const field = make("div", "", "field");
  const hair = make("i", "", "hair");
  const dot = make("i", "", "spotted");
  const note = make("small", "", "note");
  hair.hidden = dot.hidden = note.hidden = true;
  field.append(picture, make("small", say(top), "most"), make("small", say(bottom), "least"), hair, dot, note);

  const axis = make("div", "", "axis");
  const step = STEPS.find((size) => (to - from) / size <= MOST_TICKS) ?? DAY;
  const shift = new Date(from).getTimezoneOffset() * 60_000;
  for (let time = Math.ceil((from - shift) / step) * step + shift; time < to; time += step) {
    const part = (time - from) / (to - from);
    if (part < 0.03 || part > 0.97) continue; // it would stick out
    const tick = make("small", step >= DAY ? shortDay(time) : clock(time));
    tick.style.left = `${part * 100}%`;
    axis.append(tick);
  }
  box.append(field, axis);

  field.addEventListener("pointermove", ({ clientX }) => {
    const { left, width } = field.getBoundingClientRect();
    const wanted = ((clientX - left) / width) * (line.length - 1);
    let nearest = -1;
    line.forEach((value, i) => { if (value !== null && (nearest < 0 || Math.abs(i - wanted) < Math.abs(nearest - wanted))) nearest = i; });
    hair.hidden = dot.hidden = note.hidden = nearest < 0;
    if (nearest < 0) return;
    const part = nearest / (line.length - 1);
    const time = from + part * (to - from);
    hair.style.left = dot.style.left = `${part * 100}%`;
    dot.style.top = `${100 - ((line[nearest] - bottom) / (top - bottom)) * 100}%`;
    note.textContent = `${to - from > DAY * 1.5 ? `${shortDay(time)}, ` : ""}${to - from < DAY / 12 ? exactClock(time) : clock(time)}  ${say(line[nearest])}`;
    note.classList.toggle("left", part > 0.6);
    note.style.left = `${part * 100}%`;
  });
  field.addEventListener("pointerleave", () => { hair.hidden = dot.hidden = note.hidden = true; });
  if (!still) animate(picture, [{ clipPath: "inset(-4px 100% -4px 0)" }, { clipPath: "inset(-4px 0 -4px 0)" }], { duration: 640, delay: 120 });
  return box;
}
