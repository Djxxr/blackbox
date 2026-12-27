// Liczby, daty i nazwy po ludzku.

import { LOCALE, asIs } from "./language.js";

export { LOCALE, asIs };

const formatter = (options) => {
  const format = new Intl.DateTimeFormat(LOCALE, options);
  return (time) => format.format(time).replace(/(\d)\. /g, "$1.\u202f"); // "23. Dezember" must not look like the end of a sentence
};
export const clock = formatter({ hour: "2-digit", minute: "2-digit" });
export const exactClock = formatter({ hour: "2-digit", minute: "2-digit", second: "2-digit" });
export const day = formatter({ day: "numeric", month: "long" });
export const shortDay = formatter({ weekday: "short", day: "numeric" });

const whole = new Intl.NumberFormat(LOCALE, { maximumFractionDigits: 0 });
const tenths = new Intl.NumberFormat(LOCALE, { maximumFractionDigits: 1 });
export const count = (value) => whole.format(value);
export const share = (permille) => `${permille < 100 ? tenths.format(permille / 10) : whole.format(permille / 10)}%`;
export const memory = (megabytes) => (megabytes < 1000 ? `${whole.format(megabytes)} MB` : `${tenths.format(megabytes / 1024)} GB`);
export const speed = (kilobytes) =>
  kilobytes < 1000 ? `${whole.format(kilobytes)} KB/s` : `${tenths.format(kilobytes / 1024)} MB/s`;

export function duration(milliseconds) {
  const seconds = Math.max(1, Math.round(milliseconds / 1000));
  if (seconds < 60) return `${seconds} s`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 10 && seconds % 60) return `${minutes} min ${seconds % 60} s`;
  if (minutes < 60) return `${minutes} min`;
  return `${Math.floor(minutes / 60)} h ${minutes % 60 ? `${minutes % 60} min` : ""}`.trim();
}

/** "Today at 21:40", "Yesterday at 21:40" or "20 December at 21:40". `inside` is for the middle of a sentence. */
export function when(time, inside = false) {
  const date = new Date(time).setHours(0, 0, 0, 0);
  const today = new Date().setHours(0, 0, 0, 0);
  const days = Math.round((today - date) / 86_400_000);
  const name = days === 0 ? "Today" : days === 1 ? "Yesterday" : day(time);
  return `${inside && days < 2 ? name.toLowerCase() : name} at ${clock(time)}`;
}

export const plural = (n, one, many) => `${count(n)}\u00a0${n === 1 ? one : many}`; // the number never stays alone at the end of a line

// Programy systemowe, których nazwa nic nie mówi komuś, kto akurat szuka, co zajmowało komputer.
const KNOWN = {
  "MsMpEng.exe": "Windows Defender",
  "System": "Windows kernel",
  "Other accounts and the system": "Other accounts and the system",
  "svchost.exe": "Windows services",
  "TiWorker.exe": "Windows Update",
  "TrustedInstaller.exe": "Windows Update",
  "SearchIndexer.exe": "Windows Search",
  "CompatTelRunner.exe": "Windows telemetry",
  "dwm.exe": "Desktop Window Manager",
  "explorer.exe": "File Explorer",
  "Memory Compression": "Memory Compression",
  "vmmem": "Virtual machine",
  "vmmemWSL": "WSL",
  "msedge.exe": "Microsoft Edge",
  "chrome.exe": "Google Chrome",
  "brave.exe": "Brave",
  "steam.exe": "Steam",
  "audiodg.exe": "Windows Audio",
  "msedgewebview2.exe": "Program windows (WebView2)",
  "blackbox.exe": "Blackbox",
  "blackbox": "Blackbox",
  "skrzynka.exe": "Blackbox",
  "kswapd0": "Freeing memory",
  "baloo_file": "File indexing",
  "kwin_wayland": "Desktop drawing",
  "gnome-shell": "GNOME desktop",
};

/** Nazwa programu i, jeśli się różni, nazwa pliku. */
export function program(name) {
  if (!name) return ["Unknown program", ""];
  if (KNOWN[name]) return [KNOWN[name], KNOWN[name] === name ? "" : asIs(name)];
  return [asIs(name.replace(/\.exe$/i, "")), ""];
}

export const element = (id) => document.getElementById(id);

export function make(tag, text = "", name = "") {
  const node = document.createElement(tag);
  if (text) node.textContent = text;
  if (name) node.className = name;
  return node;
}

export async function ask(path, query = {}) {
  const response = await fetch(`/api/${path}?${new URLSearchParams(query)}`).catch(() => {
    throw new Error("Blackbox is closed and isn't recording");
  });
  if (!response.ok) throw new Error((await response.text()).trim() || `Error ${response.status}`);
  return response.json();
}

export async function send(path, body) {
  const response = await fetch(`/api/${path}`, { method: "POST", body: JSON.stringify(body) }).catch(() => {
    throw new Error("Blackbox is closed and isn't recording");
  });
  if (!response.ok) throw new Error((await response.text()).trim() || `Error ${response.status}`);
  return response.json();
}

export const bytes = (value) => memory(value / 1024 ** 2);

/** Pyta przed czymś, czego nie da się cofnąć. Bezpieczna odpowiedź ma fokus od razu. */
export function confirm(title, text, yes) {
  const dialog = element("confirm");
  element("confirm-title").textContent = title;
  element("confirm-text").textContent = text;
  element("confirm-yes").textContent = yes;
  dialog.returnValue = "";
  dialog.showModal();
  return new Promise((resolve) => dialog.addEventListener("close", () => resolve(dialog.returnValue === "yes"), { once: true }));
}

/** Przełącznik z nazwą i wyjaśnieniem. Gdy zapis się nie uda, wraca do poprzedniego stanu i mówi dlaczego. */
export function toggle(title, note, on, change) {
  const label = make("label", "", "toggle");
  const input = make("input");
  Object.assign(input, { type: "checkbox", checked: on });
  input.role = "switch";
  const text = make("span");
  const small = make("small", note);
  text.append(make("b", title), small);
  label.append(text, input);
  input.addEventListener("change", async () => {
    input.disabled = true;
    try {
      await change(input.checked);
      small.textContent = note;
      small.classList.remove("alarm");
    } catch (error) {
      input.checked = !input.checked;
      small.textContent = error.message;
      small.classList.add("alarm");
    }
    input.disabled = false;
  });
  return label;
}

/** Nagłówek z opisem i tym, co pod nim. */
export function group(title, note, ...rows) {
  const result = make("article");
  result.append(make("h2", title));
  if (note) result.append(make("p", note, "dim"));
  result.append(...rows);
  return result;
}

/** Przycisk, który na czas pracy się blokuje, a po błędzie mówi, co poszło nie tak. */
export function button(text, action, name = "") {
  const node = make("button", text, name);
  node.type = "button";
  node.addEventListener("click", async () => {
    node.disabled = true;
    try {
      await action(node);
      node.disabled = false;
    } catch (error) {
      node.disabled = false;
      node.textContent = error.message;
      setTimeout(() => (node.textContent = text), 5000);
    }
  });
  return node;
}

/** Kilka wartości obok siebie, z których wybrana jest jedna. */
export function choice(title, note, name, options, chosen, change) {
  const row = make("fieldset", "", "toggle");
  const text = make("span");
  text.append(make("b", title), make("small", note));
  row.append(make("legend", title), text, segments(name, options, chosen, change));
  return row;
}

export function segments(name, options, chosen, change) {
  const list = make("span", "", "segments");
  for (const [value, label] of options) {
    const option = make("label");
    const input = make("input");
    Object.assign(input, { type: "radio", name, checked: value === chosen });
    input.addEventListener("change", () => change(value));
    option.append(input, make("span", label));
    list.append(option);
  }
  return list;
}
