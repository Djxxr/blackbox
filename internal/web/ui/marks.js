// Znaki zdarzeń, wspólne dla taśmy i list. Pomarańczowe są tylko kłopoty.

import { clock, day, exactClock, make } from "./words.js";

export const SIGNS = { crash: "×", power: "●", hardware: "▲", update: "↓", boot: "○", change: "◆" };
const TROUBLE = new Set(["crash", "power", "hardware"]);
export const isTrouble = ({ kind, type }) => TROUBLE.has(kind) && type !== "hardware-fixed";

/** Seria takich samych wpisów, np. sto pakietów z jednej aktualizacji, zwija się w jeden. */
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
    const what = { update: "Instalacje i aktualizacje", crash: "Crashe", change: "Zmiany w systemie" }[group[0].kind];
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
