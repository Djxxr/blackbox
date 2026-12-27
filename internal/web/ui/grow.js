// What is clicked grows into what it opens, and folds back into its place on return.
// The thing to click has data-grow with the address it opens, and the view it opens has data-hero.
// Parts marked data-piece with the same name travel on their own, so a title or a number doesn't blur on the way.

import { calm } from "./motion.js";

const PATIENCE = 400; // the picture stands still while the new view is being prepared, so it can't take long

const visible = (node) => node?.checkVisibility() ?? false;
const find = (selector, within = document) => [...within.querySelectorAll(selector)].find(visible);
const source = (address, within) => (address ? find(`[data-grow="${CSS.escape(address)}"]`, within) : undefined);

function name(node, on) {
  if (!node) return;
  node.classList.toggle("moving", on);
  document.documentElement.classList.toggle("framed", on && node.matches(".part, #part-page"));
  node.style.viewTransitionName = on ? "grown" : "";
  for (const piece of node.querySelectorAll("[data-piece]")) if (piece.closest("[data-grow], [data-hero]") === node) piece.style.viewTransitionName = on ? `piece-${piece.dataset.piece}` : "";
}

/** Whether going from one address to another has something to grow from or fold into. `view` is the section being opened. */
export function grows(from, to, view) {
  if (calm() || !document.startViewTransition || document.hidden || from === to) return false;
  const place = (address) => view.querySelector(`[data-grow="${CSS.escape(address)}"]`);
  return Boolean(source(to)) || Boolean(find("[data-hero]") && place(from) && !place(to)); // from one part straight to another nothing folds
}

/** Runs `change`, which returns a promise of the new view, and shows how one becomes the other. */
export function grow(from, to, change) {
  const opened = source(to);
  const before = opened ?? find("[data-hero]");
  name(before, true);
  let after;
  let ready;
  const motion = document.startViewTransition(async () => {
    ready = change();
    await Promise.race([ready.catch(() => {}), new Promise((resolve) => setTimeout(resolve, PATIENCE))]);
    name(before, false);
    after = opened ? find("[data-hero]") : source(from);
    name(after, true);
  });
  motion.ready.catch(() => {}); // the motion can be skipped, for example by the next click, and the view changes anyway
  motion.finished.catch(() => {}).finally(() => name(after, false));
  return motion.updateCallbackDone.then(() => ready);
}
