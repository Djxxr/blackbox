// Other languages of the window. The rest of the files is in English, and this one swaps finished sentences for translated
// ones before they are drawn. The rules are the same as in internal/language/language.go. In English none of this runs.

const LANGUAGE = document.documentElement.lang;
export const LOCALE = { pl: "pl-PL", de: "de-DE" }[LANGUAGE] ?? "en-GB";
const at = { pl: "o", de: "um" }[LANGUAGE];
const nouns = LANGUAGE === "de"; // nouns are capitalized, so the first letter can't be lowered blindly

const exact = new Map();
const patterns = [];
const done = new Map(); // already translated, because many sentences come back every second
const KNOWN = 4000;
const letter = /\p{L}/u;
const decimal = /(\d)\.(\d{1,2}\s?(?:s|ms|V|W|MB|GB|TB|%|°C|GHz)(?:\P{L}|$))/gu;
const sentence = /[.!?] (?=\p{Lu})/u;

function prepare(dictionary) {
  for (const [key, text] of Object.entries(dictionary)) {
    const parts = key.split("{}");
    if (parts.length === 1) exact.set(key, text);
    else if (letter.test(parts.join(""))) {
      patterns.push({
        key, text, short: parts.join("").replace(/\P{L}/gu, "").length < 5 && !/[“(]/.test(key), weight: [...parts.join("")].length, piece: parts.reduce((a, b) => (b.length > a.length ? b : a)),
        expression: new RegExp(`^${parts.map((part) => part.replace(/[\\^$.*+?()[\]{}|/-]/g, "\\$&")).join("([\\s\\S]*?)")}$`),
      });
    }
  }
  patterns.sort((a, b) => b.weight - a.weight || (a.key < b.key ? -1 : 1));
}

const upper = (text) => text.charAt(0).toUpperCase() + text.slice(1);
const lower = (text) => text.charAt(0).toLowerCase() + text.slice(1);

/** Picks one of "few|many" by the number. Without a number the first one fits best. */
function form(text, amount = "") {
  if (!text?.includes("|")) return text;
  const [few, many] = text.split("|");
  const digits = amount.replace(/\s/g, "");
  if (!/^\d+$/.test(digits)) return few;
  return digits % 10 >= 2 && digits % 10 <= 4 && (digits % 100 < 12 || digits % 100 > 14) ? few : many;
}

const known = (text) => form(exact.get(text));

function match(text, depth, whole, wanted = false) {
  for (const { piece, expression, short, text: result } of patterns) {
    if (short !== wanted || !text.includes(piece)) continue;
    const parts = expression.exec(text);
    if (!parts || (whole && parts.slice(1).some((part) => sentence.test(part)))) continue;
    let next = 0;
    const amount = parts.slice(1).map((part) => /^[\d \u00a0]+/.exec(part)?.[0]).find(Boolean);
    return form(result, amount).replace(/\{(\d?)\}/g, (_, index) => {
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

/** Joins neighbouring sentences that are one text in the dictionary. */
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
  if (exact.has(text)) return known(text);
  if (exact.has(upper(text))) return nouns ? known(upper(text)) : lower(known(upper(text)));
  if (exact.has(lower(text))) return upper(known(lower(text)));
  if (text.endsWith(".") && exact.has(text.slice(0, -1))) return `${known(text.slice(0, -1))}.`;
  const number = /^([\d\s.,–-]+)(\s)(\S.*)$/.exec(text);
  if (number && exact.has(number[3])) return number[1] + number[2] + form(exact.get(number[3]), number[1]);
  const clock = /^(.*) at (\d{1,2}:\d\d(?::\d\d)?)$/.exec(text);
  if (clock) return `${translate(clock[1], depth - 1)} ${at} ${clock[2]}`;
  const counted = /^(.*) \((\d+)\)$/.exec(text);
  if (counted) return `${translate(counted[1], depth - 1)} (${counted[2]})`;
  const aside = /^(.*) \(([^()]*)\)$/.exec(text);
  if (aside && exact.has(aside[1])) return `${known(aside[1])} (${translate(aside[2], depth - 1)})`;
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
  if (!core || !depth || !letter.test(core) || whole.test(core)) return text;
  const start = text.indexOf(core);
  return text.slice(0, start) + (find(core.replaceAll("\u00a0", " "), depth) ?? core).replace(decimal, "$1,$2") + text.slice(start + core.length);
}

const [FROM, TO] = ["\u2063", "\u2064"]; // invisible marks around a text that has to stay as it is
const whole = new RegExp(`^${FROM}[^${TO}]*${TO}$`);

/** The name of a file, program or tab: it stays the same in every language, also inside a translated sentence. */
export const asIs = (text) => (at && text ? `${FROM}${text}${TO}` : text);

/** A sentence in the language of the window. Needed where the text doesn't go into the document, e.g. on a chart or in search. */
export function t(text) {
  if (!at || !text) return text;
  let result = done.get(text);
  if (result === undefined) {
    if (done.size > KNOWN) done.clear();
    done.set(text, (result = translate(text).replace(/[\u2063\u2064]/g, "")));
  }
  return result;
}

const ATTRIBUTES = ["title", "aria-label", "placeholder", "aria-valuetext"];
const foreign = (node) => node.closest?.("pre, textarea, script, style, [lang]:not(html), [translate=no]"); // text from the system stays as it was

// A translation may itself look like an English text, so what was written here is never translated again.
const written = new WeakMap();
const remember = (node, name, text) => written.set(node, { ...written.get(node), [name]: text });

function change(node) {
  if (node.nodeType === Node.TEXT_NODE) {
    if (node.parentElement && foreign(node.parentElement)) return;
    if (written.get(node)?.text === node.data) return;
    const text = t(node.data);
    if (text === node.data) return;
    remember(node, "text", text);
    node.data = text;
    return;
  }
  if (node.nodeType !== Node.ELEMENT_NODE) return;
  for (const name of ATTRIBUTES) attribute(node, name);
  if (foreign(node)) return;
  node.childNodes.forEach(change);
}

function attribute(node, name) {
  const now = node.getAttribute(name);
  if (!now || written.get(node)?.[name] === now || t(now) === now) return;
  remember(node, name, t(now));
  node.setAttribute(name, t(now));
}

if (at) {
  prepare(await (await fetch("language.json")).json());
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
