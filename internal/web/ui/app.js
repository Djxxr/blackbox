import { t } from "./language.js";
import { countIssues, showIssues } from "./issues.js";
import { grow, grows } from "./grow.js";
import { introduce } from "./intro.js";
import { applyLook } from "./look.js";
import { calm, enter } from "./motion.js";
import { hideOptimize, showOptimize } from "./optimize.js";
import { hideOverview, showOverview } from "./overview.js";
import { openPalette, visited } from "./palette.js";
import { showSettings } from "./settings.js";
import { askAboutUpdates, offerDriver, openSetup } from "./setup.js";
import { watchStability } from "./stability.js";
import { resolve } from "./places.js";
import { hideSystem, showSystem } from "./system.js";
import { refreshTimeline, showTimeline } from "./timeline.js";
import { arrive, offerRelease, openRelease } from "./update.js";
import { ask, element } from "./words.js";

arrive();

const REFRESH_MS = 5000;
const STARTING_MS = 500;
const NEWS_MS = 60_000;
const STALE_MS = 20_000;
const VIEWS = {
  overview: showOverview, issues: showIssues, timeline: showTimeline,
  system: showSystem, optimize: showOptimize, settings: showSettings,
};

let shown = "";
let shownTab = "";
let address = "";
const last = {};
const scrolled = new Map();
let back = false;
let depth = 0;

function fitMenu() {
  const header = document.querySelector("header");
  const recorder = element("recorder");
  header.classList.remove("tight");
  header.classList.toggle("tight", header.scrollWidth > header.clientWidth + 1 || recorder.scrollWidth > recorder.clientWidth + 1);
}

function moveTab() {
  fitMenu();
  const link = document.querySelector("header nav a[aria-current]");
  const { style } = element("tab");
  style.opacity = link ? 1 : 0;
  if (!link) return;
  if (!shown || calm()) style.transition = "none";
  style.transform = `translateX(${link.offsetLeft}px) scaleX(${link.offsetWidth / 100})`;
  requestAnimationFrame(() => (style.transition = ""));
}

async function open() {
  const [from, to] = [address, location.hash];
  address = to;
  if (shown && grows(from, to, element(resolve(to).view))) await grow(from, to, () => change(true));
  else await change(false);
}

async function change(growing) {
  const { tab, view, target } = resolve(location.hash);
  const names = [...document.querySelectorAll("header nav a")].map(({ dataset }) => dataset.tab);
  for (const id of Object.keys(VIEWS)) element(id).hidden = id !== view;
  last[tab] = location.hash;
  const start = { system: "changes", settings: "general" }[view] ?? "";
  visited(`#${view === "timeline" ? view : tab}/${target || start}`.replace(/\/$/, ""));
  for (const link of document.querySelectorAll("header a")) {
    const here = link.dataset.tab === tab;
    link.toggleAttribute("aria-current", here);
    link.href = here ? `#${tab}` : last[link.dataset.tab] || `#${link.dataset.tab}`;
  }
  moveTab();
  if (shown && shownTab !== tab && !growing) enter(element(view), { x: Math.sign(names.indexOf(tab) - names.indexOf(shownTab)) * 28 });
  if (view !== "overview") hideOverview();
  if (view !== "system") hideSystem();
  if (view !== "optimize") hideOptimize();
  [shown, shownTab] = [view, tab];
  const place = spot();
  await guarded(() => VIEWS[view](target));
  if (place !== spot()) return;
  const marks = back ? scrolled.get(place) : null;
  for (const [id, top] of marks ?? []) if (element(id)) element(id).scrollTop = top;
}

const spot = () => `${depth}${location.hash}`;

function say(text, off = false) {
  element("recorder").classList.toggle("off", off);
  element("recorder").querySelector("span").textContent = text;
}

async function status() {
  const now = await ask("now");
  const late = now.time > 0 && Date.now() - now.time > STALE_MS;
  if (!now.time) setTimeout(() => guarded(status), STARTING_MS);
  say(late ? "Measurements have stopped" : now.time ? "Recording" : "Starting to record", late);
  element("recorder").title = `Measured every ${now.interval} s. The data stays on this computer.`;
}

async function news() {
  const { fresh, skipped } = await ask("setup");
  element("news").hidden = !fresh || skipped;
  element("news").textContent = fresh ? `Update to ${fresh}` : "";
  moveTab();
}

async function guarded(action) {
  try {
    await action();
  } catch (error) {
    say(error.message, true);
    console.error(error);
  }
}

element("news").addEventListener("click", () => guarded(openRelease));
element("back").addEventListener("click", () => history.back());
element("search").addEventListener("click", () => guarded(openPalette));
addEventListener("keydown", (event) => {
  if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "k") {
    event.preventDefault();
    guarded(openPalette);
    return;
  }
  if (document.querySelector("dialog[open]") || event.target.closest("input:not([type=radio], [type=checkbox]), textarea, select")) return;
  if (event.key === "Backspace" && depth) {
    event.preventDefault();
    history.back();
  } else if (event.altKey && /^[1-7]$/.test(event.key)) {
    event.preventDefault();
    document.querySelectorAll("header a")[event.key - 1]?.click();
  }
});
document.addEventListener("scroll", ({ target }) => {
  if (!target.id) return;
  if (!scrolled.has(spot())) scrolled.set(spot(), new Map());
  scrolled.get(spot()).set(target.id, target.scrollTop);
}, { capture: true, passive: true });
addEventListener("hashchange", () => {
  back = history.state?.depth !== undefined;
  if (!back) history.replaceState({ depth: ++depth }, "");
  else depth = history.state.depth;
  element("back").disabled = depth === 0;
  open();
});
addEventListener("resize", moveTab);
new ResizeObserver(moveTab).observe(document.querySelector("header nav"));
document.fonts.ready.then(moveTab);

setInterval(() => {
  if (document.hidden) return;
  guarded(async () => {
    await status();
    if (shown === "timeline") await refreshTimeline();
  });
}, REFRESH_MS);

history.replaceState({ depth: 0 }, "");
guarded(status);
guarded(news);
setInterval(() => document.hidden || guarded(news), NEWS_MS);
addEventListener("news", () => guarded(news));
guarded(watchStability);
guarded(async () => {
  const { settings } = await ask("settings");
  applyLook(settings);
  if (!location.hash && settings.start !== "overview") history.replaceState({ depth: 0 }, "", `#${settings.start}`);
  if (location.hash && !location.hash.startsWith("#overview")) guarded(countIssues);
  const first = open();
  await introduce(first);
  await first;
  if (sessionStorage.getItem("setup") || !settings.setup) {
    sessionStorage.removeItem("setup");
    await openSetup();
  }
  else if (!settings.offered) await offerDriver();
  else if (!settings.asked && !settings.updates) await askAboutUpdates();
  else await offerRelease();
});
