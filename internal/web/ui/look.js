// Wygląd i język z Settings. Reszta okna pyta tutaj, czy ma tłumaczyć, czy pokazywać surowe wpisy.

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
  dispatchEvent(new Event("resize")); // kreska pod zakładką i wykresy muszą się przeliczyć
}
