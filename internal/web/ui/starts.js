// How long the computer takes to start, start by start. Shown above the list of what starts with it.

import { asIs, duration, group, make, memory, program, when } from "./words.js";

const KINDS = { program: "program", driver: "driver", service: "service", device: "device" };
const NOTES = {
  total: "From loading the system until the computer has nothing more to do. Windows measures it itself, without the BIOS screen and typing a password.",
  systemd: "From loading the system until all its services are running. The system measures it itself, without the BIOS and the boot menu.",
  settled: "From signing in until the processor and disks rest for 10 seconds. Blackbox measures it itself.",
};
const FEW = 2;

export function starting({ starts, slower, autostart, windows }) {
  const metric = slower?.metric ?? (starts.filter(({ total }) => total > 0).length >= FEW ? "total" : "settled");
  const all = starts.filter((one) => one[metric] > 0);
  if (!all.length) return waiting(starts, autostart);
  const kind = slower?.kind ?? all.at(-1).kind; // Fast Startup is quicker by nature, so it isn't mixed with full starts
  const list = all.filter((one) => one.kind === kind);
  const last = list.at(-1);
  const took = duration(last[metric]);
  const parts = [];
  if (slower) {
    const line = make("p", `Since ${when(slower.since, true)} it takes longer: ${duration(slower.after)} instead of ${duration(slower.before)}.`);
    const link = make("a", "See what may be behind it");
    link.href = "#issues/slower-start";
    line.append(" ", link);
    parts.push(line);
  }
  if (list.length > FEW) parts.push(chart(list, metric, slower));
  parts.push(...blame(last, metric));
  if (last.update) parts.push(make("p", "This start finished installing an update, so it doesn't count in comparisons.", "dim"));
  if (kind === "fast") parts.push(make("p", "These are starts with Fast Startup. Full ones take longer and are compared separately.", "dim"));
  if (windows && metric === "settled") parts.push(make("p", "Windows also measures the whole start, but shows it only to an administrator. Blackbox gets it after a Deep scan with “Boot log” on, or by itself when “Catch freezes by itself” is on in Slowdown.", "dim"));
  return group(metric === "total" ? `The last start took ${took}` : `After the last sign-in the computer was ready in ${took}`, NOTES[metric === "total" && !windows ? "systemd" : metric], ...parts);
}

function waiting(starts, autostart) {
  return group("How long the computer takes to start", autostart
    ? "The first result appears about six minutes after the next start. When starts get longer one day, Blackbox says since when and what may be behind it."
    : "Blackbox can measure this only when it starts with the system. You can turn that on in Settings, General.");
}

/** One bar for each start. The usual value from before is a line, and starts since the slowdown are orange. */
function chart(list, metric, slower) {
  const most = Math.max(...list.map((one) => one[metric]));
  const box = make("figure", "", "starts");
  box.style.maxWidth = `${list.length * 28}px`; // a few bars don't need the whole width
  const bars = make("div", "", "bars");
  bars.role = "img";
  bars.ariaLabel = `Starts: ${list.length}. The longest took ${duration(most)}.`;
  bars.append(...list.map((one) => {
    const bar = make("i", "", slower && one.at >= slower.since ? "worse" : "");
    bar.style.height = `${Math.max(2, (100 * one[metric]) / most)}%`;
    bar.dataset.at = one.at;
    return bar;
  }));
  if (slower) {
    const line = make("span", "", "usual");
    line.style.bottom = `${(100 * slower.before) / most}%`;
    line.append(make("small", `usually ${duration(slower.before)}`));
    bars.append(line);
  }
  const caption = make("figcaption");
  const rest = () => caption.replaceChildren(make("span", when(list[0].at)), make("span", when(list.at(-1).at)));
  rest();
  bars.addEventListener("pointermove", ({ clientX }) => {
    const { left, width } = bars.getBoundingClientRect();
    const i = Math.min(list.length - 1, Math.max(0, Math.floor(((clientX - left) / width) * list.length)));
    bars.querySelectorAll("i").forEach((bar, at) => bar.classList.toggle("here", at === i));
    caption.replaceChildren(make("span", when(list[i].at)), make("b", duration(list[i][metric])));
  });
  bars.addEventListener("pointerleave", () => {
    bars.querySelector(".here")?.classList.remove("here");
    rest();
  });
  box.append(bars, caption);
  return box;
}

/** What took the most in the last start. */
function blame(last, metric) {
  const list = make("ul", "", "facts");
  const row = (name, value) => {
    const item = make("li");
    item.append(make("span", name), make("b", value));
    return item;
  };
  if (metric === "total") list.append(...last.slow.slice(0, 5).map(({ kind, name, took }) => row(`${asIs(name)}, ${KINDS[kind] ?? kind}`, duration(took))));
  else list.append(...last.busy.slice(0, 5).map(({ name, cpu, disk }) => row(program(name)[0], disk ? `${duration(cpu)} of CPU, ${memory(disk)} of disk` : `${duration(cpu)} of CPU`)));
  if (!list.children.length) return [make("p", metric === "total" ? "The system didn't name anything that slowed it down." : "Nothing stood out after signing in.", "dim")];
  return [make("h3", "What took the most then"), list];
}
