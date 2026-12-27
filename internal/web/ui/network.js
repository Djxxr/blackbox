// Network: czy zawodzi sieć, czy komputer, i na którym odcinku.

import { enter } from "./motion.js";
import { LOCALE, ask, button, count, duration, group, make, plural, program, segments, send, share, speed, when } from "./words.js";

const HOUR = 3_600_000;
const POLL_MS = 5000;
const PERIODS = [[1, "Godzina"], [24, "Doba"], [168, "Tydzień"]];
const [WIDE, HIGH] = [960, 150];
const LINKS = { wifi: "Wi-Fi", cable: "Kabel", tunnel: "VPN", none: "Brak połączenia" };
const BLAME = { home: "Dom: router albo Wi-Fi", internet: "Za routerem, po stronie operatora", dns: "DNS", link: "Brak połączenia", unclear: "Nie wiadomo, router nie odpowiada na pingi" };
const STRENGTHS = { strong: "Mocna poszlaka", possible: "Możliwe", weak: "Słaba poszlaka" };

const one = new Intl.NumberFormat(LOCALE, { maximumFractionDigits: 1 });
const ms = (tenths) => `${one.format(tenths < 100 ? tenths / 10 : Math.round(tenths / 10))} ms`;

let hours = 24;
let polling = 0;
let shown = null;

export function hideNetwork() {
  clearTimeout(polling);
  shown = null;
}

export async function showNetwork(say, place, tools) {
  hideNetwork();
  const token = (shown = {});
  const load = async (moved = false) => {
    clearTimeout(polling);
    const to = Date.now();
    const state = await ask("network", { from: to - hours * HOUR, to });
    if (shown !== token) return;
    render(state, say, place, load, to);
    if (moved) enter(place, { y: 10 });
    if (state.on) polling = setTimeout(function next() {
      if (document.hidden) polling = setTimeout(next, POLL_MS);
      else load().catch(() => {});
    }, POLL_MS);
  };
  tools.replaceChildren(segments("network-period", PERIODS, hours, (value) => {
    hours = value;
    load(true).catch(() => {});
  }));
  await load();
  programs(place, token);
}

const change = (on, load) => async () => {
  await send("settings", { network: on });
  await load(true);
};

function offer(load) {
  const box = group("Net czy komp?", "Gdy gra laguje albo strona się nie otwiera, Blackbox powie, czy winny jest router, operator, DNS, czy sam komputer. Potrzebuje do tego małych pomiarów w tle.");
  const facts = make("ul", "", "promise");
  facts.append(
    make("li", "Co 5 sekund pinguje Twój router i dwa adresy w internecie: 1.1.1.1 (Cloudflare) i 8.8.8.8 (Google). Co 30 sekund pyta DNS o example.com."),
    make("li", "Ping to pusta wiadomość. Nie ma w niej niczego o Tobie ani o komputerze, ale jak przy każdym połączeniu widać Twój adres IP."),
    make("li", "To jedyna rzecz, którą Blackbox wysyła do internetu, dlatego sam jej nie włącza. Zużywa około 6 MB na dobę."),
    make("li", "Nie zapisuje, z czym łączą się programy."));
  box.append(facts, button("Włącz sprawdzanie sieci", change(true, load), "main"));
  return box;
}

function render({ on, state, verdict, base, points, episodes, measured }, say, place, load, to) {
  const from = to - hours * HOUR;
  const old = place.querySelector("[data-programs]");
  const top = place.scrollTop;
  const parts = [];
  if (!on) {
    say("Sprawdzanie sieci jest wyłączone");
    parts.push(offer(load));
  } else if (!state.known) {
    say("Pierwszy pomiar właśnie trwa");
  } else {
    say(verdict.title);
    parts.push(route(state, base), ...explain(verdict));
  }
  if (points.some(Boolean)) {
    parts.push(chart(points, base, from, to), falls(episodes, measured));
  }
  if (old) parts.push(old);
  if (on) parts.push(foot(load));
  place.replaceChildren(...parts);
  place.scrollTop = top;
}

/** Droga od komputera do internetu. Odcinek, na którym coś się psuje, jest pomarańczowy. */
function route({ culprit, link, speed: fast, signal, router, internet, dns }, base) {
  const way = make("div", "", "way");
  const stop = (name, value, note, bad) => {
    const node = make("div", "", bad ? "stop bad" : "stop");
    node.append(make("span", name), make("b", value), make("small", note));
    return node;
  };
  const lost = ({ asked, lost: gone }) => (!asked ? "Nie da się zapytać" : gone ? `Zgubione: ${gone} z ${asked}` : "Nic nie ginie");
  const answer = (one) => (one.asked === 0 ? "?" : one.lost === one.asked ? "Cisza" : ms(one.time));
  const about = [LINKS[link], signal && `sygnał ${signal}%`, fast && link !== "none" && (fast >= 1000 ? `${one.format(fast / 1000)} Gb/s` : `${fast} Mb/s`)].filter(Boolean).join(", ");
  way.append(
    stop("Komputer", culprit === "computer" ? "Nie nadąża" : "OK", about, culprit === "computer" || culprit === "link"),
    stop("Router", base.talks ? answer(router) : "?", base.talks ? lost(router) : "Nie odpowiada na pingi", culprit === "home"),
    stop("Internet", answer(internet), lost(internet), ["internet", "unclear"].includes(culprit)),
    stop("DNS", answer(dns), "Zamienia nazwy na adresy", culprit === "dns"));
  return way;
}

function explain({ text, causes, steps, unknown }) {
  const box = make("article", "", "result");
  box.append(make("p", text, "lead"));
  if (causes.length) {
    box.append(make("h3", "Możliwe przyczyny"));
    for (const cause of causes) {
      const line = make("p", "", "guess");
      line.append(make("b", cause.text), make("small", STRENGTHS[cause.strength]), make("span", cause.why));
      box.append(line);
    }
  }
  if (steps.length) {
    const list = make("ol", "", "todo");
    list.append(...steps.map((step) => make("li", step)));
    box.append(make("h3", "Co zrobić"), list);
  }
  if (unknown) box.append(make("p", unknown, "unknown"));
  return [box];
}

function chart(points, base, from, to) {
  const space = "http://www.w3.org/2000/svg";
  const draw = (name, attributes) => {
    const node = document.createElementNS(space, name);
    for (const [key, value] of Object.entries(attributes)) node.setAttribute(key, value);
    return node;
  };
  const measured = points.filter(Boolean);
  const most = Math.max(300, base.internet * 3, ...measured.map(({ internet, router }) => Math.max(internet, router))) * 1.1;
  const x = (i) => ((i + 0.5) / points.length) * WIDE;
  const y = (value) => HIGH - (value / most) * (HIGH - 8);
  const picture = draw("svg", { viewBox: `0 0 ${WIDE} ${HIGH}`, preserveAspectRatio: "none", role: "img", "aria-label": "Czas odpowiedzi routera i internetu" });
  points.forEach((point, i) => {
    if (point?.lost) picture.append(draw("rect", { class: "gone", x: x(i) - WIDE / points.length / 2, y: 0, width: WIDE / points.length + 0.4, height: HIGH, opacity: 0.25 + 0.6 * (point.lost / 100) }));
  });
  for (const key of ["router", "internet"]) {
    let path = "";
    let open = false;
    points.forEach((point, i) => {
      if (!point || point[key] < 0) {
        open = false;
        return;
      }
      path += `${open ? "L" : "M"}${x(i).toFixed(1)} ${y(point[key]).toFixed(1)}`;
      if (!open && (!points[i + 1] || points[i + 1][key] < 0)) path += "h2";
      open = true;
    });
    picture.append(draw("path", { class: key, d: path }));
  }
  const frame = make("figure", "", "ping");
  const spot = make("figcaption", "");
  const usual = `Zwykle: router ${base.talks ? ms(base.router) : "nie odpowiada"}, internet ${ms(base.internet)}. Pomarańczowe miejsca to zgubione odpowiedzi.`;
  spot.textContent = usual;
  const scale = make("div", "", "scale");
  scale.append(make("span", when(from)), make("span", ms(Math.round(most))), make("span", "Teraz"));
  picture.addEventListener("pointermove", (event) => {
    const { left, width } = picture.getBoundingClientRect();
    const i = Math.min(points.length - 1, Math.max(0, Math.floor(((event.clientX - left) / width) * points.length)));
    const point = points[i];
    const time = when(from + ((i + 0.5) / points.length) * (to - from));
    spot.textContent = point
      ? `${time}: router ${point.router < 0 ? "bez odpowiedzi" : ms(point.router)}, internet ${point.internet < 0 ? "bez odpowiedzi" : `${ms(point.internet)}, najwolniej ${ms(point.worst)}`}${point.lost ? `, zgubione ${point.lost}%` : ""}`
      : `${time}: bez pomiaru`;
  });
  picture.addEventListener("pointerleave", () => (spot.textContent = usual));
  const legend = make("p", "", "legend");
  legend.append(make("span", "Internet", "internet"), make("span", "Router", "router"));
  frame.append(legend, picture, scale, spot);
  const box = group("Czas odpowiedzi", "");
  box.append(frame);
  return box;
}

const lasted = ({ from, to }) => duration(Math.max(5000, to - from + 5000));

function falls(episodes, measured) {
  const period = { 1: "ostatniej godzinie", 24: "ostatniej dobie", 168: "ostatnim tygodniu" }[hours];
  const box = group("Problemy z połączeniem", episodes.length ? `W ${period}: ${plural(episodes.length, "raz", "razy", "razy")}. Zmierzone jest ${duration(measured)}.` : `W ${period} nie było żadnych. Zmierzone jest ${duration(Math.max(1000, measured))}.`);
  if (!episodes.length) return box;
  for (const fall of episodes) {
    const line = make("div", "", "fall");
    const facts = [fall.lost ? (fall.lost === fall.tried ? "Internet w ogóle nie odpowiadał" : `Bez odpowiedzi ${fall.lost} z ${fall.tried} prób`) : fall.worst ? `Najwolniejsza odpowiedź ${ms(fall.worst)}` : "", fall.own > 1024 ? (fall.busy ? `ten komputer przesyłał wtedy ${speed(fall.own)}, czyli mógł sam zapchać łącze` : `ten komputer przesyłał wtedy ${speed(fall.own)}`) : ""].filter(Boolean);
    const text = make("div");
    text.append(make("b", BLAME[fall.culprit] ?? ""), make("small", facts.join(", ")));
    const time = make("span", when(fall.from));
    time.append(make("small", lasted(fall)));
    line.append(time, text);
    box.append(line);
  }
  box.append(button("Kopiuj listę dla operatora", async (node) => {
    await navigator.clipboard.writeText(letter(episodes, measured));
    node.textContent = "Skopiowane";
    setTimeout(() => (node.textContent = "Kopiuj listę dla operatora"), 2000);
  }));
  return box;
}

function letter(episodes, measured) {
  const stamp = new Intl.DateTimeFormat(LOCALE, { dateStyle: "short", timeStyle: "medium" });
  const outer = episodes.filter(({ culprit }) => culprit === "internet").reverse();
  const lines = outer.map((fall) => `${stamp.format(fall.from)}, trwało ${lasted(fall)}, ${fall.lost ? `brak odpowiedzi w ${fall.lost} próbach` : `odpowiedź do ${ms(fall.worst)}`}`);
  return [`Problemy z internetem za routerem: ${outer.length}`, `Pomiar co kilka sekund, łącznie ${duration(measured)}. Router w tym czasie odpowiadał prawidłowo, a adresy 1.1.1.1 i 8.8.8.8 nie.`, "", ...lines].join("\n");
}

/** Liczba połączeń bywa ważniejsza od transferu: gdy skończą się porty, nowe połączenia nie działają. */
async function programs(place, token) {
  const { programs: list, used, limit } = await ask("connections");
  if (shown !== token) return;
  const box = group("Kto ma ile połączeń", `Zajęte porty wychodzące: ${count(used)} z ${count(limit)}, czyli ${share(Math.round((used / limit) * 1000))}. Gdy się skończą, nowe połączenia przestają działać, nawet na szybkim łączu.`);
  box.dataset.programs = "";
  const table = make("table");
  const head = make("tr");
  head.append(...["Program", "TCP", "UDP"].map((title) => make("th", title)));
  table.append(head, ...list.slice(0, 10).map(({ name, tcp, udp }) => {
    const row = make("tr");
    const [title, file] = program(name);
    const cell = make("td", title);
    if (file) cell.append(make("small", file));
    row.append(cell, make("td", tcp ? count(tcp) : ""), make("td", udp ? count(udp) : ""));
    return row;
  }));
  box.append(table);
  const foot = place.querySelector("[data-foot]");
  foot ? foot.before(box) : place.append(box);
}

function foot(load) {
  const line = make("p", "Pomiary idą tylko do routera, 1.1.1.1, 8.8.8.8 i serwera DNS. ", "dim");
  line.dataset.foot = "";
  line.append(button("Wyłącz sprawdzanie sieci", change(false, load)));
  return line;
}
