// A map of the airflow. The computer from the side: cool air comes in on the left, warm air leaves on the right.
// Every motion is real RPM. Without RPM nothing moves, and a hidden window doesn't draw at all.

import { t } from "./language.js";
import { calm } from "./motion.js";
import { asIs, count, make } from "./words.js";

const WIDTH = 1000; // coordinates of the scene, scaled to the width of the window
const HEIGHT = 240; // without the bottom row
const FULL_HEIGHT = 292;
const WALLS = { left: 184, right: 816, top: 18, bottom: 218 };
const TURNS = 1 / 25; // a turn on the screen per turn of the fan; at natural speed only a blur would be visible
const FRAME_MS = 33;
const DRIFT = 0.055; // points per second for one turn per minute
const MOST_STREAKS = 60;
const RADIUS = 34;
const NAMES = { cpu: "CPU", gpu: "GPU", intake: "Intake", exhaust: "Exhaust", pump: "Pump", other: "No space" };

const spread = (n, i, from, to) => from + ((to - from) * (i + 0.5)) / n;

/** Places the fans. The place comes from the role a person has chosen. */
export function arrange(fans) {
  const by = (role) => fans.filter((fan) => fan.role === role);
  const places = new Map();
  const put = (list, at) => list.forEach((fan, i) => places.set(fan.id, at(i, list.length)));
  const { left, right, top, bottom } = WALLS;
  const column = (x) => (i, n) => ({ x, y: spread(n, i, top, bottom), r: Math.min(RADIUS, (bottom - top) / n / 2 - 4) });
  put(by("intake"), column(left));
  put(by("exhaust"), column(right));
  put(by("cpu"), (i, n) => ({ x: 470 + (i - (n - 1) / 2) * 84, y: 78, r: RADIUS }));
  put(by("gpu"), (i, n) => ({ x: 470 + (i - (n - 1) / 2) * 84, y: 172, r: RADIUS }));
  put(by("pump"), (i) => ({ x: 668 + i * 80, y: 78, r: 30 }));
  put(by("other"), (i, n) => ({ x: spread(n, i, 180, 820), y: 262, r: 22 }));
  return places;
}

export class Airflow {
  constructor(select) {
    this.select = select;
    this.node = make("div", "", "airflow");
    this.canvas = make("canvas");
    this.canvas.ariaHidden = "true";
    this.node.append(this.canvas);
    this.buttons = new Map();
    this.angles = new Map();
    this.places = new Map();
    this.streaks = [];
    this.fans = [];
    this.size = new ResizeObserver(() => this.resize());
    this.size.observe(this.node);
    this.seen = () => (document.hidden ? this.stop() : this.start());
    document.addEventListener("visibilitychange", this.seen);
  }

  /** `fans`: id, name, role, rpm, turns, duty, chosen, problem, found */
  update(fans, degrees) {
    this.fans = fans;
    this.degrees = degrees;
    const goal = arrange(fans);
    for (const fan of fans) {
      const to = goal.get(fan.id);
      if (!this.places.has(fan.id) || calm()) this.places.set(fan.id, { ...to });
      this.places.get(fan.id).to = to;
      let button = this.buttons.get(fan.id);
      if (!button) {
        button = make("button", "", "spot");
        button.type = "button";
        button.append(make("b"), make("span"));
        button.addEventListener("click", () => this.select(fan.id));
        this.buttons.set(fan.id, button);
        this.node.append(button);
      }
      const speed = fan.turns ? `${count(fan.rpm)} RPM` : fan.duty >= 0 ? `${count(fan.duty)}%` : "";
      const [title, value] = button.children;
      title.setAttribute("translate", "no");
      if (title.textContent !== fan.name) title.textContent = fan.name;
      if (value.textContent !== speed) value.textContent = speed;
      button.ariaLabel = `${asIs(fan.name)}, ${NAMES[fan.role]}, ${speed}${fan.problem ? `, ${fan.problem}` : ""}`;
      button.ariaPressed = String(fan.chosen);
      button.className = `spot ${fan.role}${fan.problem ? " trouble" : ""}${fan.turns && !fan.rpm ? " still" : ""}${fan.found ? " found" : ""}`;
    }
    for (const [id, button] of this.buttons) {
      if (fans.some((fan) => fan.id === id)) continue;
      button.remove();
      this.buttons.delete(id);
      this.places.delete(id);
    }
    const low = fans.some(({ role }) => role === "other");
    if (this.low !== low) {
      this.low = low;
      this.resize();
    }
    this.start();
    this.draw(0);
  }

  resize() {
    const scale = this.node.clientWidth / WIDTH;
    if (!scale) return;
    this.scale = scale;
    const density = Math.min(2, devicePixelRatio);
    const height = this.fans.some(({ role }) => role === "other") ? FULL_HEIGHT : HEIGHT;
    this.node.style.height = `${height * scale}px`;
    this.canvas.width = Math.round(WIDTH * scale * density);
    this.canvas.height = Math.round(FULL_HEIGHT * scale * density);
    this.canvas.style.width = `${WIDTH * scale}px`;
    this.density = density;
    this.draw(0);
  }

  start() {
    if (this.frame || calm() || document.hidden || !this.fans.some(({ rpm }) => rpm > 0)) return;
    this.last = performance.now();
    const next = (now) => {
      if (!this.node.isConnected && this.wasShown) return this.close();
      this.wasShown ||= this.node.isConnected;
      this.frame = requestAnimationFrame(next);
      if (now - this.last < FRAME_MS) return;
      this.draw(Math.min(0.1, (now - this.last) / 1000));
      this.last = now;
    };
    this.frame = requestAnimationFrame(next);
  }

  stop() {
    cancelAnimationFrame(this.frame);
    this.frame = 0;
  }

  close() {
    this.stop();
    this.size.disconnect();
    document.removeEventListener("visibilitychange", this.seen);
  }

  /** Paths of the air: from every intake through the middle to every exhaust. Without one of the sides it goes in or out through the gaps. */
  paths() {
    const at = (role) => this.fans.filter((fan) => fan.role === role).map((fan) => ({ ...this.places.get(fan.id), rpm: fan.turns ? fan.rpm : 0 }));
    const { left, right, top, bottom } = WALLS;
    const [inlets, outlets] = [at("intake"), at("exhaust")];
    if (!inlets.length && !outlets.length) return [];
    const middle = (top + bottom) / 2;
    const froms = inlets.length ? inlets : [{ x: left, y: middle, r: 60, rpm: 0 }];
    const tos = outlets.length ? outlets : [{ x: right, y: middle, r: 60, rpm: 0 }];
    return froms.flatMap((from) => tos.map((to) => ({ from, to, rpm: from.rpm / tos.length + to.rpm / froms.length }))).filter(({ rpm }) => rpm > 0);
  }

  draw(seconds) {
    if (!this.scale || !this.canvas.width) return;
    const c = this.canvas.getContext("2d");
    c.setTransform(this.scale * this.density, 0, 0, this.scale * this.density, 0, 0);
    c.clearRect(0, 0, WIDTH, FULL_HEIGHT);
    for (const [id, place] of this.places) {
      const { to } = place;
      const step = seconds ? 1 - Math.exp(-seconds * 7) : 0;
      for (const axis of ["x", "y", "r"]) place[axis] = Math.abs(to[axis] - place[axis]) < 0.3 ? to[axis] : place[axis] + (to[axis] - place[axis]) * step;
      const button = this.buttons.get(id);
      if (!button) continue;
      const box = place.r + 5;
      button.style.transform = `translate(${(place.x - box) * this.scale}px, ${(place.y - box) * this.scale}px)`;
      button.style.width = button.style.height = `${2 * box * this.scale}px`;
    }
    this.case(c);
    this.air(c, seconds);
    this.parts(c);
    for (const fan of this.fans) this.fan(c, fan, seconds);
  }

  case(c) {
    const { left, right, top, bottom } = WALLS;
    c.strokeStyle = "#3d3935";
    c.lineWidth = 2;
    c.beginPath();
    c.roundRect(left, top - 14, right - left, bottom - top + 28, 10);
    c.stroke();
    // The wall has an opening where a fan is.
    c.fillStyle = "#000";
    for (const fan of this.fans) {
      if (fan.role !== "intake" && fan.role !== "exhaust") continue;
      const { x, y, r } = this.places.get(fan.id);
      c.fillRect(x - 3, y - r - 2, 6, 2 * r + 4);
    }
  }

  air(c, seconds) {
    const paths = this.paths();
    const total = paths.reduce((sum, { rpm }) => sum + rpm, 0);
    if (calm()) { // without motion only the paths stay, so that the direction is still visible
      c.strokeStyle = "#4a4540";
      c.lineWidth = 1.5;
      for (const path of paths) {
        c.beginPath();
        for (let t = 0; t <= 1.001; t += 0.05) c.lineTo(...point(path, t, 0));
        c.stroke();
        const [x, y] = point(path, 0.62, 0);
        c.beginPath();
        c.moveTo(x - 7, y - 5);
        c.lineTo(x, y);
        c.lineTo(x - 7, y + 5);
        c.stroke();
      }
      return;
    }
    const wanted = Math.min(MOST_STREAKS, Math.round(total / 70));
    while (this.streaks.length < wanted) this.streaks.push({ t: Math.random(), lane: Math.random() * 2 - 1, pick: Math.random() });
    if (this.streaks.length > wanted) this.streaks.length = wanted;
    if (!total) return;
    c.lineCap = "round";
    c.lineWidth = 1.6;
    c.strokeStyle = getComputedStyle(document.documentElement).getPropertyValue("--accent");
    for (const streak of this.streaks) {
      let left = streak.pick * total;
      const path = paths.find(({ rpm }) => (left -= rpm) <= 0) ?? paths.at(-1);
      const pace = (path.rpm * DRIFT) / 100;
      streak.t += pace * seconds * (0.8 + 0.4 * Math.abs(streak.lane));
      if (streak.t > 1) Object.assign(streak, { t: 0, lane: Math.random() * 2 - 1, pick: Math.random() });
      const tail = Math.max(0, streak.t - 0.004 - pace * 0.055);
      c.globalAlpha = 0.5 * Math.min(1, streak.t * 7, (1 - streak.t) * 7);
      c.beginPath();
      c.moveTo(...point(path, tail, streak.lane));
      c.lineTo(...point(path, streak.t, streak.lane));
      c.stroke();
    }
    c.globalAlpha = 1;
  }

  /** The CPU and GPU as places of heat, with the temperature the curve really sees. */
  parts(c) {
    const has = (role) => this.fans.some((fan) => fan.role === role);
    c.font = "500 15px Archivo, sans-serif";
    c.textBaseline = "middle";
    for (const [role, y] of [["cpu", 78], ["gpu", 172]]) {
      const value = this.degrees?.[role];
      if (value === undefined) continue;
      const x = has(role) ? 470 - 42 * this.fans.filter((fan) => fan.role === role).length - 14 : 470;
      c.textAlign = has(role) ? "right" : "center";
      c.fillStyle = "#000";
      const text = `${NAMES[role]} ${Math.round(value)}°C`;
      const width = c.measureText(t(text)).width + 14;
      c.fillRect(has(role) ? x - width + 7 : x - width / 2, y - 12, width, 24);
      c.fillStyle = value >= 90 ? "#ff5b1f" : "#f3f0ea";
      c.fillText(t(text), x, y);
    }
  }

  fan(c, fan, seconds) {
    const { x, y, r } = this.places.get(fan.id);
    const angle = (this.angles.get(fan.id) ?? 0) + (fan.turns ? (fan.rpm / 60) * TURNS * seconds * 2 * Math.PI : 0);
    this.angles.set(fan.id, angle % (2 * Math.PI));
    const ink = fan.problem ? "#ff5b1f" : fan.turns && !fan.rpm ? "#6a645c" : "#f3f0ea";
    c.save();
    c.translate(x, y);
    c.lineWidth = fan.chosen ? 3 : 2;
    c.strokeStyle = ink;
    c.fillStyle = "#000";
    if (fan.role === "pump") { // a pump isn't a fan: a square block, an impeller and water instead of blades
      c.beginPath();
      c.roundRect(-r, -r, 2 * r, 2 * r, 9);
      c.fill();
      c.stroke();
      c.beginPath();
      c.arc(0, 0, r * 0.62, 0, 2 * Math.PI);
      c.stroke();
      c.rotate(angle);
      c.beginPath();
      for (let i = 0; i < 3; i++) {
        c.moveTo(0, 0);
        c.lineTo(Math.cos((i * 2 * Math.PI) / 3) * r * 0.42, Math.sin((i * 2 * Math.PI) / 3) * r * 0.42);
      }
      c.stroke();
    } else {
      c.beginPath();
      c.arc(0, 0, r, 0, 2 * Math.PI);
      c.fill();
      if (fan.role === "other") c.setLineDash([4, 5]);
      c.stroke();
      c.setLineDash([]);
      c.rotate(angle);
      c.lineWidth = 2;
      for (let i = 0; i < 7; i++) {
        c.rotate((2 * Math.PI) / 7);
        c.beginPath();
        c.moveTo(r * 0.24, 0);
        c.quadraticCurveTo(r * 0.62, -r * 0.34, r * 0.84, r * 0.16);
        c.stroke();
      }
      c.beginPath();
      c.arc(0, 0, r * 0.22, 0, 2 * Math.PI);
      c.fill();
      c.stroke();
    }
    c.restore();
    if (fan.role === "pump" && this.fans.some(({ role }) => role === "cpu" || role === "pump")) {
      // The water loop to the CPU. The dashes flow as fast as the pump spins.
      c.save();
      c.strokeStyle = "#6a645c";
      c.lineWidth = 3;
      c.setLineDash([9, 9]);
      this.water = ((this.water ?? 0) + (fan.rpm * seconds) / 60) % 18;
      c.lineDashOffset = -this.water;
      c.beginPath();
      const block = 470 + 14;
      for (const [from, to, height] of [[x + 9, block, 14], [block + 18, x - 9, 26]]) { // there and back
        c.moveTo(from, from === x + 9 ? y - r - 2 : 48);
        c.arcTo(from, height, (from + to) / 2, height, 10);
        c.arcTo(to, height, to, 60, 10);
        c.lineTo(to, to === block ? 46 : y - r - 2);
      }
      c.stroke();
      c.restore();
    }
  }
}

/** A point on the path of the air. `lane` from -1 to 1 is the place in the stream. */
function point({ from, to }, t, lane) {
  const middle = (WALLS.top + WALLS.bottom) / 2;
  const [start, end] = [from.x - 96, to.x + 96];
  const x = start + (end - start) * t;
  const inside = Math.min(1, Math.max(0, (x - from.x) / (to.x - from.x)));
  const ease = inside * inside * (3 - 2 * inside);
  const swell = Math.sin(Math.PI * inside);
  const width = (from.r * (1 - ease) + to.r * ease) * 0.8 * (1 - swell) + 88 * swell;
  return [x, (from.y * (1 - ease) + to.y * ease) * (1 - swell * 0.75) + middle * swell * 0.75 + lane * width];
}
