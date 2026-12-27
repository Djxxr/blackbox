// The tape: several traces under a common time axis. It draws and reports what was pointed at, something else looks for data.

import { t } from "./language.js";
import { SIGNS, isTrouble } from "./marks.js";
import { tween } from "./motion.js";
import { clock, exactClock, share, shortDay, speed } from "./words.js";

const LANES = [
  { key: "cpu", title: "CPU", read: share },
  { key: "mem", title: "RAM", read: share },
  { key: "disk", title: "Disk", read: share },
  { key: "gpu", title: "GPU", read: share },
  { key: "net", title: "Network", read: speed },
];
const LEFT = 92;
const EVENTS = 26;
const AXIS = 26;
const GAP = 8;
const DRAG_PX = 5;
const SHORTEST = 5 * 60_000;
const STEPS = [1, 2, 5, 10, 15, 30, 60, 120, 180, 360, 720, 1440, 2880, 7200].map((minutes) => minutes * 60_000);

const css = getComputedStyle(document.documentElement);
const color = (name) => css.getPropertyValue(`--${name}`).trim();

export class Tape {
  /** @param {{onPick: (from: number, to: number) => void, onView: (from: number, to: number) => void}} actions */
  constructor(container, actions) {
    this.canvas = container.querySelector("canvas");
    this.context = this.canvas.getContext("2d");
    this.actions = actions;
    this.picked = null; // [from, to], the same time twice is a single moment
    this.hover = null;
    this.revealed = 1; // which part of the recording is already unrolled
    this.stop = () => {};
    new ResizeObserver(() => this.draw()).observe(container);
    this.canvas.addEventListener("pointerdown", (event) => this.press(event));
    this.canvas.addEventListener("pointermove", (event) => this.move(event));
    this.canvas.addEventListener("pointerup", (event) => this.release(event));
    this.canvas.addEventListener("pointerleave", () => { this.hover = null; this.draw(); });
    this.canvas.addEventListener("wheel", (event) => this.zoom(event), { passive: false });
    this.canvas.addEventListener("keydown", (event) => this.key(event));
  }

  /** How many pieces of time fit on the screen. */
  get detail() {
    return Math.min(1600, Math.max(200, Math.round((this.canvas.clientWidth - LEFT) / 1.5)));
  }

  show(data) {
    this.data = data;
    this.draw();
  }

  /** Unrolls the tape from the left, the way it was made. */
  play() {
    this.stop();
    this.stop = tween(750, (part) => {
      this.revealed = part;
      this.draw();
    });
  }

  /** The pointer slides to the new place, to show which way and how far. */
  pick(from, to = from) {
    const old = this.picked ?? [from, to];
    this.moving?.();
    this.moving = tween(320, (part) => {
      this.picked = part === 1 ? [from, to] : [old[0] + (from - old[0]) * part, old[1] + (to - old[1]) * part];
      this.draw();
    });
    this.picked = [from, to];
  }

  clear() {
    this.moving?.();
    this.picked = null;
    this.draw();
  }

  x(time) {
    const { from, to } = this.data;
    return LEFT + ((time - from) / (to - from)) * (this.width - LEFT);
  }

  time(x) {
    const { from, to } = this.data;
    return from + Math.min(1, Math.max(0, (x - LEFT) / (this.width - LEFT))) * (to - from);
  }

  press(event) {
    if (!this.data || event.button) return;
    this.moving?.();
    this.canvas.setPointerCapture(event.pointerId);
    this.pressed = this.place(event);
  }

  /** The place of the pointer in pixels of the drawing, also when the whole window is zoomed. */
  place({ clientX }) {
    const { left, width } = this.canvas.getBoundingClientRect();
    return ((clientX - left) * this.canvas.clientWidth) / width;
  }

  move(event) {
    const x = this.place(event);
    if (!this.data) return;
    this.hover = x;
    if (this.pressed !== undefined && Math.abs(x - this.pressed) > DRAG_PX) {
      this.picked = [this.time(this.pressed), this.time(x)].sort((a, b) => a - b);
    }
    this.draw();
  }

  release(event) {
    const x = this.place(event);
    if (this.pressed === undefined) return;
    if (Math.abs(x - this.pressed) <= DRAG_PX) this.picked = [this.time(x), this.time(x)];
    this.pressed = undefined;
    this.draw();
    this.actions.onPick(...this.picked);
  }

  zoom(event) {
    if (!this.data) return;
    event.preventDefault();
    const { from, to } = this.data;
    const center = this.time(this.place(event));
    const factor = Math.exp(Math.sign(event.deltaY) * 0.35);
    const length = Math.min(30 * 86_400_000, Math.max(SHORTEST, (to - from) * factor));
    const start = Math.min(Date.now() - length, center - ((center - from) / (to - from)) * length);
    this.actions.onView(Math.round(start), Math.round(start + length));
  }

  key(event) {
    const direction = { ArrowLeft: -1, ArrowRight: 1 }[event.key];
    if (!direction || !this.data) return;
    event.preventDefault();
    const { from, to, buckets } = this.data;
    const step = (to - from) / buckets.length;
    const at = Math.min(to, Math.max(from, (this.picked?.[0] ?? to) + direction * step * (event.shiftKey ? 10 : 1)));
    this.pick(at);
    this.actions.onPick(at, at);
  }

  draw() {
    const { canvas, context: c, data } = this;
    const width = (this.width = canvas.clientWidth);
    const height = canvas.clientHeight;
    const density = devicePixelRatio;
    if (!data || !width) return;
    canvas.width = Math.round(width * density);
    canvas.height = Math.round(height * density);
    c.setTransform(density, 0, 0, density, 0, 0);
    c.font = '16px Archivo, "Segoe UI", sans-serif';
    c.textBaseline = "middle";

    const lanes = LANES.filter(({ key }) => key !== "gpu" || data.buckets.some((bucket) => bucket && bucket.gpu >= 0));
    const lane = (height - EVENTS - AXIS) / lanes.length;
    this.drawTime(height);
    this.drawTitles(lanes, lane);
    const front = LEFT + this.revealed * (width - LEFT);
    c.save();
    c.beginPath();
    c.rect(LEFT - 8, 0, front - LEFT + (this.revealed === 1 ? 16 : 8), height);
    c.clip();
    this.drawTrouble(height);
    lanes.forEach((definition, i) => this.drawLane(definition, EVENTS + i * lane + GAP, lane - GAP));
    this.drawEvents();
    c.restore();
    if (this.revealed < 1) {
      c.fillStyle = color("accent");
      c.fillRect(front, EVENTS, 2, height - EVENTS - AXIS);
    }
    this.drawPointer(lanes, lane, height);
  }

  drawTitles(lanes, lane) {
    const { context: c } = this;
    c.textAlign = "left";
    c.fillStyle = color("dim");
    c.fillText(t("Events"), 0, EVENTS / 2);
    lanes.forEach(({ title }, i) => {
      c.fillStyle = color("dim");
      c.fillText(t(title), 0, EVENTS + i * lane + GAP + (lane - GAP) / 2);
      c.fillStyle = color("rule");
      c.fillRect(LEFT, Math.round(EVENTS + (i + 1) * lane), this.width - LEFT, 1);
    });
  }

  drawTime(height) {
    const { context: c, data } = this;
    const fits = Math.max(2, (this.width - LEFT) / 90);
    const step = STEPS.find((candidate) => (data.to - data.from) / candidate <= fits) ?? STEPS.at(-1);
    const offset = new Date(data.from).getTimezoneOffset() * 60_000;
    c.textAlign = "center";
    for (let time = Math.ceil((data.from - offset) / step) * step + offset; time < data.to; time += step) {
      const x = Math.round(this.x(time)) + 0.5;
      const midnight = new Date(time).getHours() === 0 && new Date(time).getMinutes() === 0;
      c.fillStyle = color("rule");
      c.fillRect(x - 0.5, EVENTS, 1, height - EVENTS - AXIS);
      const half = 34;
      if (x < LEFT + half || x > this.width - half) continue;
      c.fillStyle = color("dim");
      c.fillText(midnight || step >= 1440 * 60_000 ? shortDay(time) : clock(time), x, height - AXIS / 2 + 2);
    }
  }

  drawTrouble(height) {
    const { context: c, data } = this;
    c.fillStyle = color("alarm");
    for (const { from, to } of data.episodes) {
      const x = this.x(from);
      const wide = Math.max(2, this.x(to) - x);
      c.globalAlpha = 0.24;
      c.fillRect(x, EVENTS, wide, height - EVENTS - AXIS);
      c.globalAlpha = 1;
      c.fillRect(x, EVENTS - 3, wide, 3);
    }
  }

  drawLane({ key }, top, height) {
    const { context: c, data } = this;
    const bottom = top + height;
    const values = data.buckets.map((bucket) => (bucket && bucket[key] >= 0 ? bucket[key] : null));
    // Shares have a fixed scale, and the network fits the largest traffic on the screen.
    const most = key === "net" ? Math.max(500, ...values) : 1000;
    const step = (this.width - LEFT) / values.length;
    const y = (value) => bottom - (value / most) * (height - 2);

    c.lineJoin = "round";
    if (key === "cpu") {
      // Peaks of the processor, so that the average doesn't hide a short freeze.
      c.fillStyle = "#3d3a35";
      c.beginPath();
      data.buckets.forEach((bucket, i) => {
        const left = LEFT + i * step;
        const top = bucket ? y(bucket.cpuTop) : bottom;
        if (!i) c.moveTo(left, bottom);
        c.lineTo(left, top);
        c.lineTo(left + step, top);
      });
      c.lineTo(this.width, bottom);
      c.fill();
    }
    c.strokeStyle = color("accent");
    c.lineWidth = 1.5;
    c.beginPath();
    let drawing = false;
    values.forEach((value, i) => {
      if (value === null) {
        drawing = false;
        return;
      }
      const x = LEFT + (i + 0.5) * step;
      if (drawing) c.lineTo(x, y(value));
      else {
        c.moveTo(x - step / 2, y(value));
        c.lineTo(x, y(value));
      }
      drawing = true;
    });
    c.stroke();
  }

  drawEvents() {
    const { context: c, data } = this;
    c.fillStyle = color("dim");
    c.textAlign = "center";
    // Ordinary entries first, so that an issue never disappears under an update.
    let last = -Infinity;
    for (const mark of data.marks.filter((mark) => !isTrouble(mark))) {
      const x = this.x(mark.time);
      if (x - last < 9) continue;
      last = x;
      c.fillText(SIGNS[mark.kind], x, EVENTS / 2);
    }
    c.fillStyle = color("alarm");
    c.font = '700 18px Archivo, "Segoe UI", sans-serif';
    for (const mark of data.marks.filter(isTrouble)) {
      const x = this.x(mark.time);
      c.fillStyle = color("black");
      c.fillRect(x - 7, 2, 14, EVENTS - 6);
      c.fillStyle = color("alarm");
      c.fillText(SIGNS[mark.kind], x, EVENTS / 2);
    }
    c.font = '16px Archivo, "Segoe UI", sans-serif';
  }

  drawPointer(lanes, lane, height) {
    const { context: c, data, picked, hover } = this;
    if (picked) {
      const [from, to] = picked.map((time) => this.x(time));
      if (to >= LEFT && from <= this.width) {
        c.fillStyle = color("accent");
        if (to - from > 2) {
          c.globalAlpha = 0.14;
          c.fillRect(Math.max(LEFT, from), EVENTS, to - Math.max(LEFT, from), height - EVENTS - AXIS);
          c.globalAlpha = 1;
          c.fillRect(to - 1, EVENTS, 2, height - EVENTS - AXIS);
        }
        if (from >= LEFT) c.fillRect(from - 1, EVENTS, 2, height - EVENTS - AXIS);
      }
    }
    if (hover === null || hover < LEFT) return;
    const bucket = data.buckets[Math.min(data.buckets.length - 1, Math.floor(((hover - LEFT) / (this.width - LEFT)) * data.buckets.length))];
    c.fillStyle = color("dim");
    c.fillRect(hover, EVENTS, 1, height - EVENTS - AXIS);
    const right = hover > this.width - 110;
    c.textAlign = right ? "right" : "left";
    const label = (text, y) => {
      const wide = c.measureText(t(text)).width + 12;
      const x = right ? hover - 6 : hover + 6;
      c.fillStyle = color("black");
      c.fillRect(right ? x - wide + 4 : x - 4, y - 11, wide, 22);
      c.fillStyle = color("ink");
      c.fillText(t(text), x + (right ? -2 : 2), y + 1);
    };
    label(exactClock(this.time(hover)), height - AXIS / 2 + 1);
    lanes.forEach(({ key, read }, i) => {
      if (bucket && bucket[key] >= 0) label(read(bucket[key]), EVENTS + i * lane + GAP + 14);
    });
  }
}
