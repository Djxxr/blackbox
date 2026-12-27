// Appearance and language from Settings. The rest of the window asks here whether to explain or show raw entries.

import { setStill } from "./motion.js";
import { setSimple } from "./places.js";

/** Black text has to be readable on each of these, and none may look like orange, because orange means an issue. */
export const ACCENTS = [["#f3f0ea", "White"], ["#8fd0ff", "Blue"], ["#7fe5d2", "Teal"], ["#a8ec8a", "Green"], ["#c3b1ff", "Violet"], ["#ffa9d4", "Pink"]];
const LEAST_LIGHT = 0.78; // in OKLCH, about 9:1 against black
const [ORANGE_FROM, ORANGE_TO] = [18, 78]; // hue in OKLCH
const GRAYISH = 0.05;

let style = "plain";
let heat = true;

export const technical = () => style === "technical";
export const warm = () => heat;

export function applyLook(settings) {
  style = settings.style;
  heat = settings.warmth;
  setSimple(settings.mode === "simple");
  setStill(settings.motion === "reduced");
  const { classList, style: own } = document.documentElement;
  classList.toggle("large", settings.text === "large");
  classList.toggle("technical", technical());
  own.setProperty("--accent", settings.accent);
  for (const kind of ["icons", "names"]) classList.toggle(`menu-${kind}`, settings.menu === kind);
  try { // early.js needs this before the settings arrive
    localStorage.setItem("look", JSON.stringify({ accent: settings.accent, menu: settings.menu, intro: settings.intro && settings.motion !== "reduced" }));
  } catch { /* then the next opening simply starts with the usual look */ }
  dispatchEvent(new Event("resize")); // the line under the tab and the charts have to be worked out again
}

/** Makes any chosen color usable: a dark one gets lighter. Orange and red come back as null, because they already mean something. */
export function usable(hex) {
  let [light, chroma, hue] = toOklch(hex);
  if (chroma > GRAYISH && (hue > ORANGE_FROM && hue < ORANGE_TO)) return null;
  if (light >= LEAST_LIGHT) return hex;
  light = LEAST_LIGHT;
  for (; chroma > 0; chroma -= 0.005) { // not every light color exists with that much saturation
    const rgb = fromOklch(light, chroma, hue);
    if (rgb.every((value) => value >= -0.001 && value <= 1.001)) return toHex(rgb);
  }
  return toHex(fromOklch(light, 0, 0));
}

const linear = (value) => (value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4);
const encoded = (value) => (value <= 0.0031308 ? 12.92 * value : 1.055 * value ** (1 / 2.4) - 0.055);
const toHex = (rgb) => `#${rgb.map((value) => Math.round(Math.min(1, Math.max(0, value)) * 255).toString(16).padStart(2, "0")).join("")}`;

function toOklch(hex) {
  const [r, g, b] = [1, 3, 5].map((at) => linear(parseInt(hex.slice(at, at + 2), 16) / 255));
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b);
  const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b);
  const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b);
  const a = 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s;
  const c = 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s;
  return [0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s, Math.hypot(a, c), ((Math.atan2(c, a) * 180) / Math.PI + 360) % 360];
}

function fromOklch(light, chroma, hue) {
  const [a, b] = [chroma * Math.cos((hue * Math.PI) / 180), chroma * Math.sin((hue * Math.PI) / 180)];
  const l = (light + 0.3963377774 * a + 0.2158037573 * b) ** 3;
  const m = (light - 0.1055613458 * a - 0.0638541728 * b) ** 3;
  const s = (light - 0.0894841775 * a - 1.291485548 * b) ** 3;
  return [4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s, -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s, -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s].map(encoded);
}
