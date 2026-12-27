// Appearance and language from Settings. The rest of the window asks here whether to explain or show raw entries.

import { setStill } from "./motion.js";
import { setSimple } from "./places.js";

let style = "plain";

export const technical = () => style === "technical";

export function applyLook(settings) {
  style = settings.style;
  setSimple(settings.mode === "simple");
  setStill(settings.motion === "reduced");
  const { classList } = document.documentElement;
  classList.toggle("large", settings.text === "large");
  classList.toggle("technical", technical());
  dispatchEvent(new Event("resize")); // the line under the tab and the charts have to be worked out again
}
