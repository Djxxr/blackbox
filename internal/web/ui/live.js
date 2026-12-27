// A live trace of one measurement: the last minute and a half, drawn like the pen of a recorder.

import { calm } from "./motion.js";
import { ask, share } from "./words.js";

const SPAN = 90_000;
const FRAME_MS = 33;
const SMALLEST_SCALE = 250; // per mille, with little movement a full scale would show a flat line
const NEEDLE = 10;
const TOP = 10;
const HISTORY = 45;

const css = getComputedStyle(document.documentElement);
const color = (name) => css.getPropertyValue(`--${name}`).trim();
const smooth = (t) => t * t * (3 - 2 * t);

export class Trace {
  points = [];
  behind = 2600; // the pen follows just behind the samples, so the line flows instead of jumping
  scale = SMALLEST_SCALE;
  drawn = 0;

  attach(key, canvas) {
    this.key = key;
    this.canvas = canvas;
    this.scale = this.target;
    this.draw();
  }

  async start() {
    this.running = true;
    const to = Date.now();
    const from = to - SPAN - this.behind;
    const { buckets } = await ask("tape", { from, to, count: HISTORY });
    const first = this.points[0]?.time ?? Infinity;
    const old = buckets.flatMap((bucket, i) => (bucket ? [{ ...bucket, time: from + ((i + 0.5) / HISTORY) * (to - from) }] : []));
    this.points = [...old.filter(({ time }) => time < first - 500), ...this.points];
    this.scale = this.target;
    cancelAnimationFrame(this.frame);
    if (this.running) this.frame = requestAnimationFrame((time) => this.tick(time));
  }

  stop() {
    this.running = false;
    this.points = [];
    cancelAnimationFrame(this.frame);
  }

  add(point) {
    if (point.time <= (this.points.at(-1)?.time ?? 0)) return;
    this.behind = point.interval * 1000 + 600;
    this.points.push(point);
    this.points = this.points.filter(({ time }) => time > point.time - SPAN - 4 * this.behind);
    if (calm()) this.draw();
  }

  tick(now) {
    this.frame = requestAnimationFrame((time) => this.tick(time));
    if (calm() || now - this.drawn < FRAME_MS) return;
    this.drawn = now;
    this.draw();
  }

  get target() {
    const most = Math.max(0, ...this.points.map((point) => point[this.key] ?? 0));
    return Math.min(1000, Math.max(SMALLEST_SCALE, Math.ceil((most * 1.2) / 250) * 250));
  }

  draw() {
    const { canvas, key, points } = this;
    if (!canvas?.clientWidth) return;
    const [width, height, density] = [canvas.clientWidth, canvas.clientHeight, devicePixelRatio];
    if (canvas.width !== Math.round(width * density) || canvas.height !== Math.round(height * density)) {
      canvas.width = Math.round(width * density);
      canvas.height = Math.round(height * density);
    }
    const c = canvas.getContext("2d");
    c.setTransform(density, 0, 0, density, 0, 0);
    c.clearRect(0, 0, width, height);
    this.scale += (this.target - this.scale) * (calm() ? 1 : 0.08);

    const edge = Date.now() - this.behind;
    const right = width - NEEDLE;
    const bottom = height - 1;
    const x = (time) => right - ((edge - time) / SPAN) * right;
    const y = (value) => bottom - (Math.max(0, value) / this.scale) * (bottom - TOP);

    // The marks every 10 seconds move together with the recording, so time is seen to pass also with a flat line.
    c.fillStyle = color("rule");
    c.fillRect(0, bottom, width, 1);
    for (let time = Math.floor(edge / 10_000) * 10_000; x(time) > 0; time -= 10_000) c.fillRect(x(time), bottom - 6, 1, 6);
    c.fillStyle = color("dim");
    c.font = '14px Archivo, "Segoe UI", sans-serif';
    c.textBaseline = "top";
    c.fillText(share(this.target), 0, 0);

    const last = points.findLast(({ time }) => time <= edge);
    if (!last) return;
    const next = points.find(({ time }) => time > edge);
    const part = next ? smooth((edge - last.time) / (next.time - last.time)) : 1;
    const needle = y(last[key] + ((next ?? last)[key] - last[key]) * part);
    const path = [...points.filter(({ time }) => time <= edge).map((point) => [x(point.time), y(point[key])]), [right, needle]];
    const line = new Path2D();
    path.forEach(([px, py], i) => {
      if (!i) return line.moveTo(px, py);
      const [bx, by] = path[i - 1];
      const middle = (bx + px) / 2;
      line.bezierCurveTo(middle, by, middle, py, px, py);
    });
    const fade = c.createLinearGradient(0, 0, right, 0);
    fade.addColorStop(0, `${color("accent")}00`);
    fade.addColorStop(0.35, `${color("accent")}bf`);
    fade.addColorStop(1, color("accent"));
    Object.assign(c, { strokeStyle: fade, lineWidth: 2, lineJoin: "round", fillStyle: color("accent") });
    c.stroke(line);
    c.beginPath();
    c.arc(right, needle, 4.5, 0, 7);
    c.fill();
  }
}
