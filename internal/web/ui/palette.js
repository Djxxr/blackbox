// Ctrl+K: one field from which everything can be reached.

import { t } from "./language.js";
import { asIs, ask, element, make } from "./words.js";

const MOST = 9;
const PLACES = [
  ["Overview", "", "#overview"], [asIs("CPU"), "processor usage temperature chart", "#overview/cpu"], [asIs("RAM"), "memory usage chart", "#overview/ram"], [asIs("GPU"), "graphics card usage temperature chart", "#overview/gpu"], [asIs("Issues"), "", "#issues"], ["Timeline", "", "#timeline"],
  [asIs("Changes"), "system changes", "#system/changes"],
  [asIs("Sensors"), "sensors temperature voltage fans battery", "#hardware/sensors"], ["Event Log", "event log errors warnings", "#system/log"],
  ["Cooling", "fans pump curve fancontrol rpm quiet noise", "#hardware/cooling"],
  [asIs("Phone"), "phone android adb cable battery crash app usb debugging", "#hardware/phone"],
  [asIs("Disks"), "disks smart health wear ssd speed crystaldiskinfo", "#hardware/disks"],
  [asIs("Network"), "network internet lag ping router dns wifi provider connections", "#system/network"],
  [asIs("Stability"), "stability test stress test ram cpu gpu xmp blue screen", "#hardware/stability"],
  [asIs("Check"), "what to improve speed up optimize refresh rate ram", "#optimize/check"],
  ["Slowdown", "why slow stutter lag", "#optimize/slowdown"],
  [asIs("Installed"), "uninstall remove program apps", "#apps/installed"], [asIs("Updates"), "program updates winget pacman", "#apps/updates"],
  [asIs("Install"), "install program winget flatpak set", "#apps/install"], ["Fresh install", "format profile move backup settings new computer", "#apps/fresh"],
  ["Startup", "program autostart", "#apps/startup"], ["Storage", "disk space cleanup map duplicates wiztree largest files", "#optimize/storage"],
  ["Tuning", "windows settings services game mode power plan telemetry undo changes", "#optimize/tuning"],
  [asIs("Games"), "games fps 1% low stutters game boost profile efficiency mode", "#optimize/boost"], [asIs("Processes"), "task manager close program background load cpu ram", "#apps/processes"],
  ["Maintenance", "sfc dism chkdsk trim dns windows repair", "#optimize/maintenance"],
  ["General", "settings autostart language notifications setup", "#settings/general"], ["Look", "settings color accent theme animations opening text size heat", "#settings/look"], [asIs("Recording"), "settings history delete data", "#settings/recording"],
  [asIs("Settings: Sensors"), "driver pawnio cpu temperature voltages fans", "#settings/sensors"],
  ["Access", "permissions deep scan administrator smart minidump", "#settings/access"], ["About", "version license", "#settings/about"],
];

const recent = [];

/** An empty search begins with the places visited last. */
export function visited(hash) {
  const at = PLACES.findLast(([, , href]) => hash === href || hash.startsWith(`${href}/`));
  if (!at) return;
  if (recent.includes(at)) recent.splice(recent.indexOf(at), 1);
  recent.unshift(at);
}

let entries = [];
let found = [];
let chosen = 0;

export async function openPalette() {
  const dialog = element("palette");
  if (dialog.open) return;
  const others = recent.slice(1); // the first is the current place
  entries = [...others, ...PLACES.filter((one) => !others.includes(one))].map(([title, words, href]) => ({ title, words, href, kind: href.startsWith("#settings") ? asIs("Settings") : "View" }));
  element("query").value = "";
  dialog.showModal();
  render();
  const to = Date.now();
  const [{ diagnosis }, { categories, snapshot }] = await Promise.all([ask("issues", { from: to - 30 * 86_400_000, to }), ask("state")]);
  const titles = Object.fromEntries(categories.map(({ id, title }) => [id, title]));
  entries.push(
    ...diagnosis.issues.map(({ id, title }) => ({ title, words: "", href: `#issues/${encodeURIComponent(id)}`, kind: asIs("Issue") })),
    ...(snapshot.items ?? []).map(({ name, value, category }) => ({
      title: name, words: value, href: `#system/${category}/${encodeURIComponent(name)}`, kind: titles[category],
    })),
  );
  render();
}

function render() {
  const words = element("query").value.toLowerCase().split(/\s+/).filter(Boolean);
  const rank = ({ title, words: extra }) => {
    const [name, all] = [t(title).toLowerCase(), `${t(title)} ${t(extra)}`.toLowerCase()];
    if (!words.every((word) => all.includes(word))) return 0;
    return name.startsWith(words[0]) ? 3 : name.includes(words[0]) ? 2 : 1;
  };
  found = words.length
    ? entries.map((entry) => [rank(entry), entry]).filter(([score]) => score).sort((a, b) => b[0] - a[0]).slice(0, MOST).map(([, entry]) => entry)
    : entries.slice(0, MOST);
  chosen = Math.min(chosen, Math.max(0, found.length - 1));
  element("hits").replaceChildren(...found.map(({ title, kind, href }, i) => {
    const row = make("a", "", "hit");
    row.href = href;
    row.role = "option";
    row.ariaSelected = String(i === chosen);
    row.append(make("b", title), make("span", kind));
    row.addEventListener("click", () => element("palette").close());
    return row;
  }));
  if (!found.length) element("hits").replaceChildren(make("p", "Nothing like that here.", "dim"));
}

element("query").addEventListener("input", () => {
  chosen = 0;
  render();
});
element("query").addEventListener("keydown", (event) => {
  const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
  if (step) {
    event.preventDefault();
    chosen = (chosen + step + found.length) % Math.max(1, found.length);
    render();
  } else if (event.key === "Enter" && found[chosen]) {
    event.preventDefault();
    location.hash = found[chosen].href;
    element("palette").close();
  }
});
element("palette").addEventListener("click", ({ target }) => {
  if (target === element("palette")) target.close(); // a click outside
});
