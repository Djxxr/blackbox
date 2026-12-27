// Event marks, shared by the tape and the lists. Only issues are orange.

import { clock, day, exactClock, make } from "./words.js";

export const SIGNS = { crash: "×", power: "●", hardware: "▲", update: "↓", boot: "○", change: "◆" };
const TROUBLE = new Set(["crash", "power", "hardware"]);
export const isTrouble = ({ kind, type }) => TROUBLE.has(kind) && type !== "hardware-fixed";

/** A series of identical entries, e.g. a hundred packages from one update, folds into one. */
export function gather(marks, apart = 10 * 60_000, atLeast = 5) {
  const groups = [];
  for (const mark of marks) {
    const last = groups.at(-1);
    if (last && last[0].kind === mark.kind && mark.time - last.at(-1).time < apart) last.push(mark);
    else groups.push([mark]);
  }
  return groups.flatMap((group) => {
    if (group.length < atLeast) return group;
    const names = group.map(({ title }) => title.replace(/^[^:]*: /, ""));
    const what = { update: "Installs and updates", crash: "Crashes", change: "System changes" }[group[0].kind];
    return [{ ...group[0], title: `${what ?? group[0].title}: ${group.length}`, detail: names.join(", ") }];
  });
}

export function logEntry(mark, withDay = false) {
  const item = make("li", "", isTrouble(mark) ? "trouble" : "");
  const time = make("time", withDay ? `${day(mark.time)}, ${clock(mark.time)}` : exactClock(mark.time));
  item.append(time, make("span", SIGNS[mark.kind], "sign"), make("span", mark.title));
  if (mark.detail) {
    const detail = make("small", mark.detail);
    detail.title = mark.detail;
    item.append(detail);
  }
  return item;
}
