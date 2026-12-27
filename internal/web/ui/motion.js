// Motion in the window. Every animation shows something: where it came from, what changed or what is happening now.
// A setting in the system or in Settings turns it off, and then the final state shows right away.

const reduced = matchMedia("(prefers-reduced-motion: reduce)");
const EASE = "cubic-bezier(0.2, 0.8, 0.2, 1)";

let still = false;
export const calm = () => still || reduced.matches;
export function setStill(on) {
  still = on;
  document.documentElement.classList.toggle("still", on);
}

export function animate(node, frames, options = {}) {
  if (calm()) return;
  node.animate(frames, { duration: 240, easing: EASE, fill: "backwards", ...options });
}

/** New content slides in from the side it came from. */
export function enter(node, { x = 0, y = 0, ...options } = {}) {
  animate(node, [{ opacity: 0, transform: `translate(${x}px, ${y}px)` }, { opacity: 1, transform: "none" }], options);
}

/** Moves the selection from its previous place to the new one. */
export function glide(node, before, after) {
  if (!before || (before.top === after.top && before.height === after.height)) return;
  animate(node, [
    { transform: `translateY(${before.top - after.top}px)`, height: `${before.height}px` },
    { transform: "none", height: `${after.height}px` },
  ], { duration: 280 });
}

/** Calls `step` from 0 to 1. Returns a function that stops the motion. */
export function tween(duration, step) {
  if (calm()) {
    step(1);
    return () => {};
  }
  const start = performance.now();
  let frame = requestAnimationFrame(function next(now) {
    const t = Math.min(1, Math.max(0, (now - start) / duration));
    step(1 - (1 - t) ** 3);
    if (t < 1) frame = requestAnimationFrame(next);
  });
  return () => cancelAnimationFrame(frame);
}
