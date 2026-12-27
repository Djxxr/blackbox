// Angielska wersja okna. Reszta plików pisze po polsku, a ten zamienia gotowe zdania na angielskie, zanim zostaną narysowane.
// Zasady są te same co w internal/language/language.go. Po polsku nic z tego nie działa.

export const english = document.documentElement.lang === "en";

const exact = new Map();
const patterns = [];
const known = new Map(); // już przetłumaczone, bo wiele zdań wraca co sekundę
const KNOWN = 4000;
const letter = /\p{L}/u;
const decimal = /(\d),(\d{1,2}\s?(?:s|ms|V|W|MB|GB|TB|%|°C|GHz)(?:\P{L}|$))/gu;
const sentence = /[.!?] (?=\p{Lu})/u;

function prepare(dictionary) {
  for (const [key, text] of Object.entries(dictionary)) {
    const polish = key.replaceAll("\u00a0", " ");
    const parts = polish.split("{}");
    if (parts.length === 1) exact.set(polish, text);
    else if (letter.test(parts.join(""))) {
      patterns.push({
        text, short: parts.join("").replace(/\P{L}/gu, "").length < 5 && !/[„(]/.test(polish), weight: [...parts.join("")].length, piece: parts.reduce((a, b) => (b.length > a.length ? b : a)),
        expression: new RegExp(`^${parts.map((part) => part.replace(/[\\^$.*+?()[\]{}|/-]/g, "\\$&")).join("([\\s\\S]*?)")}$`),
      });
    }
  }
  patterns.sort((a, b) => b.weight - a.weight || (a.text < b.text ? -1 : 1));
}

const upper = (text) => text.charAt(0).toUpperCase() + text.slice(1);
const lower = (text) => text.charAt(0).toLowerCase() + text.slice(1);

function match(text, depth, whole, wanted = false) {
  for (const { piece, expression, short, text: result } of patterns) {
    if (short !== wanted || !text.includes(piece)) continue;
    const parts = expression.exec(text);
    if (!parts || (whole && parts.slice(1).some((part) => sentence.test(part)))) continue;
    let next = 0;
    return result.replace(/\{(\d?)\}/g, (_, index) => {
      next++;
      return translate(parts[index || next] ?? "", depth - 1);
    });
  }
}

function split(text, depth, parts) {
  if (parts.length < 2) return undefined;
  const result = parts.map((part) => {
    const core = part.replace(/[,:; \n]+$/, "");
    return translate(core, depth - 1) + part.slice(core.length);
  }).join("");
  return result === text ? undefined : result;
}

/** Skleja sąsiednie zdania, które w słowniku są jednym tekstem. */
function group(parts) {
  const result = [];
  for (let i = 0; i < parts.length;) {
    let next = parts.length;
    for (; next > i + 1; next--) {
      const together = parts.slice(i, next).join("").trim();
      if (exact.has(together) || match(together, 1, true) !== undefined) break;
    }
    result.push(parts.slice(i, next).join(""));
    i = next;
  }
  return result;
}

function find(text, depth) {
  if (exact.has(text)) return exact.get(text);
  if (exact.has(upper(text))) return lower(exact.get(upper(text)));
  if (exact.has(lower(text))) return upper(exact.get(lower(text)));
  if (text.endsWith(".") && exact.has(text.slice(0, -1))) return `${exact.get(text.slice(0, -1))}.`;
  const number = /^([\d\s.,–-]+)(\s)(\S.*)$/.exec(text);
  if (number && exact.has(number[3])) return number[1] + number[2] + exact.get(number[3]);
  const clock = /^(.*) o (\d{1,2}:\d\d(?::\d\d)?)$/.exec(text);
  if (clock) return `${translate(clock[1], depth - 1)} at ${clock[2]}`;
  const counted = /^(.*) \((\d+)\)$/.exec(text);
  if (counted) return `${translate(counted[1], depth - 1)} (${counted[2]})`;
  const aside = /^(.*) \(([^()]*)\)$/.exec(text);
  if (aside && exact.has(aside[1])) return `${exact.get(aside[1])} (${translate(aside[2], depth - 1)})`;
  const found = match(text, depth, true) ?? split(text, depth, group(text.split(/(?<=[.!?] )(?=\p{Lu})/u))) ?? match(text, depth, false);
  if (found !== undefined) return found;
  if (aside) return `${translate(aside[1], depth - 1)} (${translate(aside[2], depth - 1)})`;
  for (const separator of ["; ", ": ", ", ", "\n"]) {
    if (!text.includes(separator)) continue;
    const pieces = text.split(separator);
    const result = split(text, depth, pieces.map((piece, i) => (i < pieces.length - 1 ? piece + separator : piece)));
    if (result !== undefined) return result;
  }
  return match(text, depth, false, true);
}

function translate(text, depth = 8) {
  const core = text.trim();
  if (!core || !depth || !letter.test(core)) return text;
  const start = text.indexOf(core);
  return text.slice(0, start) + (find(core.replaceAll("\u00a0", " "), depth) ?? core).replace(decimal, "$1.$2") + text.slice(start + core.length);
}

/** Zdanie w języku okna. Potrzebne tam, gdzie tekst nie trafia do dokumentu, np. na wykres albo do wyszukiwarki. */
export function t(text) {
  if (!english || !text) return text;
  let result = known.get(text);
  if (result === undefined) {
    if (known.size > KNOWN) known.clear();
    known.set(text, (result = translate(text)));
  }
  return result;
}

const ATTRIBUTES = ["title", "aria-label", "placeholder", "aria-valuetext"];
const foreign = (node) => node.closest?.("pre, textarea, script, style"); // treść z systemu zostaje, jaka była

function change(node) {
  if (node.nodeType === Node.TEXT_NODE) {
    if (node.parentElement && foreign(node.parentElement)) return;
    const text = t(node.data);
    if (text !== node.data) node.data = text;
    return;
  }
  if (node.nodeType !== Node.ELEMENT_NODE) return;
  for (const name of ATTRIBUTES) attribute(node, name);
  if (foreign(node)) return;
  node.childNodes.forEach(change);
}

function attribute(node, name) {
  const now = node.getAttribute(name);
  if (now && t(now) !== now) node.setAttribute(name, t(now));
}

if (english) {
  prepare(await (await fetch("en.json")).json());
  change(document.body);
  new MutationObserver((records) => {
    for (const { type, target, attributeName, addedNodes } of records) {
      if (type === "childList") addedNodes.forEach(change);
      else if (type === "attributes") attribute(target, attributeName);
      else change(target);
    }
  }).observe(document.body, { subtree: true, childList: true, characterData: true, attributes: true, attributeFilter: ATTRIBUTES });
}
document.documentElement.classList.add("ready");
