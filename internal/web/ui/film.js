// The last minute before an event, played back sample by sample. The line runs like a pulse and ends where the recording does.

import { animate, calm } from "./motion.js";
import { t } from "./language.js";
import { ask, element, exactClock, share } from "./words.js";

const PLAYS = { 60: 13_000, 600: 24_000 }; // how long playing a minute and ten minutes takes
const SMALLEST_SCALE = 250;
const [TOP, LOW, EDGE] = [20, 8, 7];
const BREAK = 0.93; // when the recording broke off, some empty tape is left after it
const RING_MS = 900;
const NAMES = { cpu: "CPU", mem: "RAM", gpu: "GPU", disk: "Disk" };

const css = getComputedStyle(document.documentElement);
const color = (name) => css.getPropertyValue(`--${name}`).trim();
const answers = new Map(); // whether there is anything to play, because it is asked with every look at an issue

const fetchReplay = (time, until, seconds) => ask("replay", { from: time, to: Math.max(time, until), seconds });

/** Whether the moment before the newest occurrence of an issue was recorded. */
export function playable({ id, times, until }) {
  const key = `${id} ${times[0]}`;
  if (!answers.has(key)) answers.set(key, fetchReplay(times[0], until, 60).then(({ steps }) => steps.length > 2, () => false));
  return answers.get(key);
}

export class Film {
  length = 60;
  key = "cpu";
  steps = [];
  at = 0;
  playing = false;

  /** @param {(moved: boolean) => void} onStep called with every new sample, and `onEnd` when the tape has run out. */
  constructor({ onStep, onEnd }) {
    Object.assign(this, { onStep, onEnd });
    this.canvas = element("film").querySelector("canvas");
    this.button = element("film-play");
    this.button.addEventListener("click", () => this.toggle());
    for (const input of element("film").querySelectorAll("input")) {
      input.addEventListener("change", () => {
        this.length = Number(input.value);
        this.load(this.event).then(() => this.play());
      });
    }
    const seek = ({ offsetX }) => this.seek(this.data.from + (offsetX - EDGE) / this.pixel);
    this.canvas.addEventListener("pointerdown", (event) => {
      this.pause();
      this.canvas.setPointerCapture(event.pointerId);
      seek(event);
    });
    this.canvas.addEventListener("pointermove", (event) => this.canvas.hasPointerCapture(event.pointerId) && seek(event));
    this.canvas.addEventListener("keydown", (event) => {
      const move = { ArrowLeft: -1, ArrowRight: 1 }[event.key];
      if (event.key === " ") this.toggle();
      else if (event.key === "Home") this.seek(this.data.from);
      else if (event.key === "End") this.seek(this.data.to);
      else if (move) this.seek(this.steps[Math.min(this.steps.length - 1, Math.max(0, this.index + move))].time);
      else return;
      event.preventDefault();
      if (move) this.pause();
    });
    new ResizeObserver(() => this.draw()).observe(this.canvas);
  }

  /** Puts in the tape of one event and stops at that event. Returns false when a newer one was asked for in the meantime. */
  async load(event) {
    this.event = event;
    const data = await fetchReplay(event.time, event.until, this.length);
    if (this.event !== event) return false;
    this.pause();
    this.data = data;
    this.steps = data.steps;
    this.ring = 0;
    this.at = data.at;
    this.canvas.closest("#film").hidden = !this.steps.length;
    this.update();
    return true;
  }

  close() {
    this.pause();
    this.event = null;
    this.steps = [];
    element("film").hidden = true;
  }

  get index() {
    return Math.max(0, this.steps.findLastIndex(({ time }) => time <= this.at));
  }

  get step() {
    return this.steps[this.index];
  }

  get readings() {
    return (this.data?.senses.findLast(({ time }) => time <= this.at) ?? this.data?.senses[0])?.readings ?? [];
  }

  /** The end of a recording that broke off: from here on nothing is known. */
  get over() {
    return this.data.stopped && this.at >= this.data.to;
  }

  get before() {
    return this.at < this.data.at;
  }

  get pixel() {
    return (this.canvas.clientWidth * (this.data.stopped ? BREAK : 1) - 2 * EDGE) / Math.max(1, this.data.to - this.data.from);
  }

  toggle() {
    if (this.playing) this.pause();
    else this.play();
  }

  play() {
    if (this.steps.length < 2 || this.playing) return;
    if (this.at >= this.data.to || this.at === this.data.at) this.seek(this.data.from);
    this.playing = true;
    this.label();
    const pace = (this.data.to - this.data.from) / PLAYS[this.length];
    let last = performance.now();
    const next = (now) => {
      if (!this.playing) return;
      this.seek(this.at + (now - last) * pace);
      last = now;
      if (this.at < this.data.to) this.frame = requestAnimationFrame(next);
      else this.finish();
    };
    this.frame = requestAnimationFrame(next);
  }

  pause() {
    cancelAnimationFrame(this.frame);
    const was = this.playing;
    this.playing = false;
    this.label();
    if (was) this.onStep();
  }

  finish() {
    this.playing = false;
    this.label();
    if (this.data.stopped && !calm()) {
      this.ring = performance.now();
      const spread = () => {
        this.draw();
        if (performance.now() - this.ring < RING_MS) this.frame = requestAnimationFrame(spread);
      };
      spread();
    }
    this.onEnd();
  }

  label() {
    this.button.classList.toggle("playing", this.playing);
    this.button.ariaLabel = this.button.title = this.playing ? "Pause" : "Play";
  }

  seek(time) {
    this.ring = 0;
    this.at = Math.min(this.data.to, Math.max(this.data.from, time));
    this.update();
  }

  update() {
    this.draw();
    if (!this.steps.length) return this.onStep();
    const [index, over] = [this.index, this.over];
    const second = Math.floor((this.at - this.data.at) / 1000);
    if (this.told === `${this.data.from} ${index} ${over} ${second}`) return;
    this.told = `${this.data.from} ${index} ${over} ${second}`;
    this.canvas.setAttribute("aria-valuemax", Math.round((this.data.to - this.data.from) / 1000));
    this.canvas.setAttribute("aria-valuenow", Math.round((this.at - this.data.from) / 1000));
    this.canvas.setAttribute("aria-valuetext", exactClock(this.at));
    this.onStep();
  }

  /** The line shows the chosen part, and for one that isn't measured, the processor. */
  follow(key) {
    this.key = key ?? "cpu";
    if (this.steps.length) this.draw();
  }

  draw() {
    const { canvas, steps, data } = this;
    if (!canvas.clientWidth || !steps.length) return;
    const [width, height, density] = [canvas.clientWidth, canvas.clientHeight, devicePixelRatio];
    if (canvas.width !== Math.round(width * density) || canvas.height !== Math.round(height * density)) {
      canvas.width = Math.round(width * density);
      canvas.height = Math.round(height * density);
    }
    const c = canvas.getContext("2d");
    c.setTransform(density, 0, 0, density, 0, 0);
    c.clearRect(0, 0, width, height);
    const key = steps.some((step) => step[this.key] >= 0) ? this.key : "cpu";
    const scale = Math.min(1000, Math.max(SMALLEST_SCALE, Math.ceil((Math.max(...steps.map((step) => step[key])) * 1.1) / 250) * 250));
    const bottom = height - LOW;
    const x = (time) => EDGE + (time - data.from) * this.pixel;
    const y = (value) => bottom - (Math.max(0, value) / scale) * (bottom - TOP);

    const tick = this.length > 60 ? 60_000 : 10_000;
    c.fillStyle = color("rule");
    c.fillRect(0, bottom, x(data.to), 1);
    for (let time = data.at; time > data.from; time -= tick) c.fillRect(x(time), bottom - 5, 1, 5);
    c.font = '14px Archivo, "Segoe UI", sans-serif';
    c.textBaseline = "top";
    c.fillStyle = color("dim");
    c.fillText(`${t(NAMES[key])}, 0–${share(scale)}`, 0, 0);

    const line = new Path2D();
    steps.forEach((step, i) => {
      const [px, py] = [x(step.time), y(step[key])];
      if (!i) return line.moveTo(px, py);
      const middle = (x(steps[i - 1].time) + px) / 2;
      line.bezierCurveTo(middle, y(steps[i - 1][key]), middle, py, px, py);
    });
    const head = x(this.at);
    Object.assign(c, { lineWidth: 2, lineJoin: "round", strokeStyle: color("edge") });
    c.stroke(line);
    // The event itself, unless the tape simply ends there.
    if (!data.stopped || data.at < data.to) {
      c.fillStyle = color("alarm");
      c.fillRect(x(data.at) - 1, TOP - 4, 2, bottom - TOP + 4);
    }
    c.save();
    c.beginPath();
    c.rect(0, 0, head, height);
    c.clip();
    Object.assign(c, { strokeStyle: color("accent"), lineWidth: 2.5 });
    c.stroke(line);
    c.restore();

    const at = heightAt(steps, key, this.at, y);
    const end = this.over;
    c.fillStyle = color(end ? "alarm" : "accent");
    if (this.playing) Object.assign(c, { shadowColor: color("accent"), shadowBlur: 14 });
    c.beginPath();
    c.arc(head, at, end ? 5.5 : 5, 0, 7);
    c.fill();
    c.shadowBlur = 0;
    const spread = (performance.now() - this.ring) / RING_MS;
    if (this.ring && spread < 1) {
      Object.assign(c, { strokeStyle: color("alarm"), lineWidth: 2, globalAlpha: 1 - spread });
      c.beginPath();
      c.arc(head, at, 6 + 34 * (1 - (1 - spread) ** 3), 0, 7);
      c.stroke();
      c.globalAlpha = 1;
    }
  }
}

/** The height of the smoothed line at a given moment, so the point runs exactly along it. */
function heightAt(steps, key, time, y) {
  const last = Math.max(0, steps.findLastIndex((step) => step.time <= time));
  const next = steps[last + 1];
  if (!next) return y(steps[last][key]);
  const wanted = (time - steps[last].time) / (next.time - steps[last].time);
  let [low, high] = [0, 1];
  for (let i = 0; i < 12; i++) {
    const s = (low + high) / 2;
    if (1.5 * s * (1 - s) + s ** 3 < wanted) low = s;
    else high = s;
  }
  const [from, to] = [y(steps[last][key]), y(next[key])];
  return from + (to - from) * (3 * low ** 2 - 2 * low ** 3);
}

/** The bar comes up from below when a past moment is opened. */
export const rise = () => animate(element("film"), [{ opacity: 0, transform: "translateY(16px)" }, { opacity: 1, transform: "none" }], { duration: 320 });
