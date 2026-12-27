// The curve editor: temperature across, speed up. The mouse, the keyboard and exact numbers do the same thing.

import { make } from "./words.js";

const [LEAST_T, MOST_T] = [20, 100];
const [LEFT, RIGHT, TOP, BOTTOM] = [50, 18, 16, 36];
const MOST_POINTS = 12;
const HOT = [[70, 20], [80, 60], [90, 100], [100, 100]]; // the service holds the same minimum, here it is only drawn
const SVG = "http://www.w3.org/2000/svg";

const shape = (tag, name = "", attributes = {}) => {
  const node = document.createElementNS(SVG, tag);
  if (name) node.setAttribute("class", name);
  for (const [key, value] of Object.entries(attributes)) node.setAttribute(key, value);
  return node;
};
const line = (points) => points.map(([x, y], i) => `${i ? "L" : "M"}${x.toFixed(1)} ${y.toFixed(1)}`).join("");

export const floorAt = (t) => {
  if (t < HOT[0][0]) return 0;
  const i = HOT.findIndex(([at]) => t < at);
  if (i < 0) return 100;
  const [[a, from], [b, to]] = [HOT[i - 1], HOT[i]];
  return from + ((to - from) * (t - a)) / (b - a);
};

export function readCurve(curve, t) {
  const i = curve.findIndex((point) => t < point.t);
  if (i === 0) return curve[0].p;
  if (i < 0) return curve.at(-1).p;
  const [a, b] = [curve[i - 1], curve[i]];
  return a.p + ((b.p - a.p) * (t - a.t)) / (b.t - a.t);
}

/** The lowest allowed speed, computed the same way as in the service. */
export function leastOf({ role, calibration, mayStop }) {
  const measured = calibration ? Math.max(calibration.start, calibration.stall) : 0;
  if (role === "pump") return Math.max(70, measured);
  if (role === "cpu") return Math.max(20, measured);
  return calibration || mayStop ? measured : 20;
}

export class Curve {
  /** `change(points, done)`: done is true when the movement has ended and can be remembered for undo. */
  constructor(change) {
    this.change = change;
    this.chosen = 0;
    this.node = make("div", "", "curve");
    this.svg = shape("svg", "", { role: "group", "aria-label": "Curve: temperature and speed" });
    this.layers = Object.fromEntries(["zones", "grid", "other", "real", "own", "trail", "points", "now"].map((name) => [name, shape("g", name)]));
    this.svg.append(...Object.values(this.layers));
    this.node.append(this.svg);
    this.size = new ResizeObserver(() => this.data && this.draw());
    this.size.observe(this.node);
    this.svg.addEventListener("dblclick", (event) => this.add(event));
  }

  /** `data`: points, fan, other (druga krzywa albo null), trail [[t, p]], now [t, p] albo null, locked */
  show(data) {
    this.data = data;
    this.chosen = Math.min(this.chosen, data.points.length - 1);
    this.draw();
  }

  /** Only the movement of the dot, without drawing everything. */
  live(now, trail) {
    if (!this.data) return;
    Object.assign(this.data, { now, trail });
    this.drawNow();
  }

  x(t) { return LEFT + ((t - LEAST_T) / (MOST_T - LEAST_T)) * (this.width - LEFT - RIGHT); }
  y(p) { return TOP + (1 - p / 100) * (this.height - TOP - BOTTOM); }
  back(event) {
    const box = this.svg.getBoundingClientRect();
    const t = LEAST_T + ((event.clientX - box.left - LEFT) / (this.width - LEFT - RIGHT)) * (MOST_T - LEAST_T);
    const p = (1 - (event.clientY - box.top - TOP) / (this.height - TOP - BOTTOM)) * 100;
    return [t, p];
  }

  /** Moves a point, but not past its neighbours, because the curve can't go back or fall. */
  move(i, t, p, done) {
    const points = this.data.points.map((point) => ({ ...point }));
    const [before, after] = [points[i - 1], points[i + 1]];
    const limit = (value, low, high) => Math.min(high, Math.max(low, Math.round(value)));
    points[i].t = limit(t, before ? before.t + 1 : 0, after ? after.t - 1 : 110);
    points[i].p = limit(p, before ? before.p : 0, after ? after.p : 100);
    this.change(points, done);
  }

  remove(i) {
    if (this.data.points.length <= 2) return;
    this.chosen = Math.max(0, i - 1);
    this.change(this.data.points.filter((_, at) => at !== i), true);
  }

  add(event) {
    if (this.data.locked || this.data.points.length >= MOST_POINTS || event.target.closest(".point")) return;
    this.insert(Math.round(this.back(event)[0]));
  }

  insert(t) {
    const { points } = this.data;
    if (points.length >= MOST_POINTS || points.some((point) => point.t === t)) return;
    const next = [...points, { t, p: Math.round(readCurve(points, t)) }].sort((a, b) => a.t - b.t);
    this.chosen = next.findIndex((point) => point.t === t);
    this.change(next, true);
    this.focus();
  }

  focus() { this.layers.points.children[this.chosen]?.focus(); }

  draw() {
    this.width = this.node.clientWidth;
    this.height = this.node.clientHeight;
    if (!this.width || !this.height) return;
    this.svg.setAttribute("viewBox", `0 0 ${this.width} ${this.height}`);
    this.drawFrame();
    this.drawCurves();
    this.drawPoints();
    this.drawNow();
  }

  drawFrame() {
    const { fan } = this.data;
    const least = leastOf(fan);
    const { grid, zones } = this.layers;
    const label = (text, x, y, anchor = "start", name = "") => {
      const node = shape("text", name, { x, y, "text-anchor": anchor });
      node.textContent = text;
      return node;
    };
    grid.replaceChildren();
    for (let p = 0; p <= 100; p += 25) grid.append(shape("path", "", { d: `M${LEFT} ${this.y(p)}H${this.width - RIGHT}` }), label(`${p}%`, LEFT - 10, this.y(p) + 5, "end"));
    for (let t = 20; t <= 100; t += 10) grid.append(label(`${t}°`, this.x(t), this.height - 10, "middle"));

    // What Blackbox won't do anyway: below the fan's minimum and below the minimum for hot hardware.
    const hot = [[this.x(70), this.y(0)], ...HOT.map(([t, p]) => [this.x(t), this.y(p)]), [this.x(100), this.y(0)]];
    zones.replaceChildren(shape("path", "unsafe", { d: `${line(hot)}Z` }));
    if (least) zones.append(shape("rect", "stall", { x: LEFT, y: this.y(least), width: this.width - LEFT - RIGHT, height: this.y(0) - this.y(least) }), shape("path", fan.role === "pump" ? "limit pump" : "limit", { d: `M${LEFT} ${this.y(least)}H${this.width - RIGHT}` }));
    const words = fan.role === "pump" ? `The pump will never go below ${least}%`
      : fan.calibration?.stall ? `Below ${least}% it may not start. Stalls at ${fan.calibration.stall}%`
      : fan.calibration ? "Doesn't stop even at the lowest speed" : fan.mayStop ? "" : `Minimum ${least}%, because the stall point hasn't been measured`;
    if (words) zones.append(label(words, LEFT + 12, this.y(0) - 12, "start", "words"));
    zones.append(label("Speeds up by itself here", this.x(100) - 10, this.y(0) - 12, "end", "words"));
  }

  drawCurves() {
    const { points, other, fan } = this.data;
    const least = leastOf(fan);
    const path = (curve) => line([[LEFT, this.y(readCurve(curve, LEAST_T))], ...curve.filter(({ t }) => t > LEAST_T && t < MOST_T).map(({ t, p }) => [this.x(t), this.y(p)]), [this.width - RIGHT, this.y(readCurve(curve, MOST_T))]]);
    const target = (t) => {
      const wanted = Math.max(readCurve(points, t), floorAt(t));
      return wanted < least ? (fan.mayStop && wanted < least / 2 + 0.5 && t < 70 ? 0 : least) : wanted;
    };
    const real = [];
    for (let t = LEAST_T; t <= MOST_T; t += 0.5) real.push([this.x(t), this.y(target(t))]);
    this.layers.other.replaceChildren(...(other ? [shape("path", "", { d: path(other) })] : []));
    this.layers.real.replaceChildren(shape("path", "", { d: line(real) }));
    this.layers.own.replaceChildren(shape("path", "", { d: path(points) }));
  }

  drawPoints() {
    const { points, locked } = this.data;
    const group = this.layers.points;
    group.toggleAttribute("hidden", Boolean(locked));
    if (locked) return group.replaceChildren();
    while (group.children.length > points.length) group.lastChild.remove();
    while (group.children.length < points.length) group.append(this.handle(group.children.length));
    points.forEach(({ t, p }, i) => {
      const node = group.children[i];
      node.setAttribute("transform", `translate(${this.x(Math.max(LEAST_T, Math.min(MOST_T, t)))} ${this.y(p)})`);
      node.setAttribute("aria-label", `Point ${i + 1} of ${points.length}`);
      node.setAttribute("aria-valuetext", `${t} degrees, ${p} percent`);
      node.setAttribute("aria-valuenow", p);
      node.classList.toggle("chosen", i === this.chosen);
    });
  }

  handle(i) {
    const node = shape("g", "point", { tabindex: 0, role: "slider", "aria-valuemin": 0, "aria-valuemax": 100, "aria-orientation": "vertical" });
    node.append(shape("circle", "grip", { r: 20 }), shape("circle", "", { r: 7 }));
    node.addEventListener("focus", () => this.pick(i));
    node.addEventListener("pointerdown", (event) => {
      if (event.button) return;
      node.setPointerCapture(event.pointerId);
      this.pick(i);
      const drag = (moved) => this.move(i, ...this.back(moved), false);
      const drop = () => {
        node.removeEventListener("pointermove", drag);
        this.change(this.data.points, true);
      };
      node.addEventListener("pointermove", drag);
      node.addEventListener("lostpointercapture", drop, { once: true });
    });
    node.addEventListener("keydown", (event) => {
      const step = event.shiftKey ? 5 : 1;
      const by = { ArrowLeft: [-step, 0], ArrowRight: [step, 0], ArrowUp: [0, step], ArrowDown: [0, -step] }[event.key];
      const { t, p } = this.data.points[i];
      if (by && !event.altKey) this.move(i, t + by[0], p + by[1], true);
      else if (event.key === "Delete" || event.key === "Backspace") {
        this.remove(i);
        this.focus();
      } else if (event.key === "Insert" || event.key === "+") {
        const after = this.data.points[i + 1];
        this.insert(Math.round(after ? (t + after.t) / 2 : (t + MOST_T) / 2));
      } else return;
      event.preventDefault();
    });
    return node;
  }

  pick(i) {
    this.chosen = i;
    this.drawPoints();
    this.picked?.(i);
  }

  drawNow() {
    const { now, trail } = this.data;
    if (!this.width) return;
    const inside = ([t, p]) => [this.x(Math.max(LEAST_T, Math.min(MOST_T, t))), this.y(p)];
    const parts = [];
    const pieces = 4; // older pieces of the trail are darker
    for (let i = 0; i < pieces; i++) {
      const piece = trail.slice(Math.floor((trail.length * i) / pieces), Math.floor((trail.length * (i + 1)) / pieces) + 1);
      if (piece.length > 1) parts.push(shape("path", "", { d: line(piece.map(inside)), opacity: 0.2 + 0.2 * i }));
    }
    this.layers.trail.replaceChildren(...parts);
    if (!now) return this.layers.now.replaceChildren();
    const [x, y] = inside(now);
    if (!this.layers.now.firstChild) this.layers.now.append(shape("circle", "halo", { r: 13 }), shape("circle", "", { r: 5 }));
    this.layers.now.style.transform = `translate(${x}px, ${y}px)`;
  }
}

/** A small chart of the week: what the new curve will do and, for comparison, what the current one does. */
export function weekChart(lines) {
  const [width, height] = [1000, 120];
  const svg = shape("svg", "week", { viewBox: `0 0 ${width} ${height}`, preserveAspectRatio: "none", role: "img", "aria-label": "Speed on last week's temperatures" });
  const all = lines.flatMap(({ line: dots }) => dots.map(({ at }) => at));
  const [from, to] = [Math.min(...all), Math.max(...all)];
  const gap = (to - from) / 60;
  lines.forEach(({ line: dots, name }) => {
    let path = "";
    dots.forEach(({ at, p }, i) => {
      const fresh = !i || at - dots[i - 1].at > gap; // a computer that is off is a gap, not a line
      path += `${fresh ? "M" : "L"}${(((at - from) / Math.max(1, to - from)) * width).toFixed(1)} ${(height - 2 - (p / 100) * (height - 4)).toFixed(1)}`;
    });
    svg.append(shape("path", name, { d: path }));
  });
  return svg;
}
