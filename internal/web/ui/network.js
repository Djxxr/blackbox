// Network: whether the network or the computer is failing, and in which section.

import { enter } from "./motion.js";
import { LOCALE, ask, button, count, duration, group, make, plural, program, segments, send, share, speed, when } from "./words.js";

const HOUR = 3_600_000;
const POLL_MS = 5000;
const PERIODS = [[1, "Hour"], [24, "Day"], [168, "Week"]];
const [WIDE, HIGH] = [960, 150];
const LINKS = { wifi: "Wi-Fi", cable: "Cable", tunnel: "VPN", none: "No connection" };
const BLAME = { home: "Home: router or Wi-Fi", internet: "Beyond the router, on the provider's side", dns: "DNS", link: "No connection", unclear: "Unknown, the router doesn't answer pings" };
const STRENGTHS = { strong: "Strong lead", possible: "Possible", weak: "Weak lead" };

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
  const box = group("Network or computer?", "When a game lags or a page won't open, Blackbox tells you whether the router, the provider, DNS or the computer itself is to blame. It needs small background measurements for that.");
  const facts = make("ul", "", "promise");
  facts.append(
    make("li", "Every 5 seconds it pings your router and two internet addresses: 1.1.1.1 (Cloudflare) and 8.8.8.8 (Google). Every 30 seconds it asks DNS for example.com."),
    make("li", "A ping is an empty message. It carries nothing about you or your computer, but as with any connection your IP address is visible."),
    make("li", "This is the only thing Blackbox sends to the internet, so it never turns it on by itself. It uses about 6 MB a day."),
    make("li", "It doesn't record what your programs connect to."));
  box.append(facts, button("Turn on network checks", change(true, load), "main"));
  return box;
}

function render({ on, state, verdict, base, points, episodes, measured }, say, place, load, to) {
  const from = to - hours * HOUR;
  const old = place.querySelector("[data-programs]");
  const top = place.scrollTop;
  const parts = [];
  if (!on) {
    say("Network checks are off");
    parts.push(offer(load));
  } else if (!state.known) {
    say("The first measurement is running");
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

/** The way from the computer to the internet. The section where something breaks is orange. */
function route({ culprit, link, speed: fast, signal, router, internet, dns }, base) {
  const way = make("div", "", "way");
  const stop = (name, value, note, bad) => {
    const node = make("div", "", bad ? "stop bad" : "stop");
    node.append(make("span", name), make("b", value), make("small", note));
    return node;
  };
  const lost = ({ asked, lost: gone }) => (!asked ? "Can't ask" : gone ? `Lost: ${gone} of ${asked}` : "Nothing is lost");
  const answer = (one) => (one.asked === 0 ? "?" : one.lost === one.asked ? "Silence" : ms(one.time));
  const about = [LINKS[link], signal && `signal ${signal}%`, fast && link !== "none" && (fast >= 1000 ? `${one.format(fast / 1000)} Gb/s` : `${fast} Mb/s`)].filter(Boolean).join(", ");
  way.append(
    stop("Computer", culprit === "computer" ? "Can't keep up" : "OK", about, culprit === "computer" || culprit === "link"),
    stop("Router", base.talks ? answer(router) : "?", base.talks ? lost(router) : "Doesn't answer pings", culprit === "home"),
    stop("Internet", answer(internet), lost(internet), ["internet", "unclear"].includes(culprit)),
    stop("DNS", answer(dns), "Turns names into addresses", culprit === "dns"));
  return way;
}

function explain({ text, causes, steps, unknown }) {
  const box = make("article", "", "result");
  box.append(make("p", text, "lead"));
  if (causes.length) {
    box.append(make("h3", "Possible causes"));
    for (const cause of causes) {
      const line = make("p", "", "guess");
      line.append(make("b", cause.text), make("small", STRENGTHS[cause.strength]), make("span", cause.why));
      box.append(line);
    }
  }
  if (steps.length) {
    const list = make("ol", "", "todo");
    list.append(...steps.map((step) => make("li", step)));
    box.append(make("h3", "What to do"), list);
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
  const picture = draw("svg", { viewBox: `0 0 ${WIDE} ${HIGH}`, preserveAspectRatio: "none", role: "img", "aria-label": "Response time of the router and the internet" });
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
  const usual = `Usually: router ${base.talks ? ms(base.router) : "not responding"}, internet ${ms(base.internet)}. Orange marks are lost replies.`;
  spot.textContent = usual;
  const scale = make("div", "", "scale");
  scale.append(make("span", when(from)), make("span", ms(Math.round(most))), make("span", "Now"));
  picture.addEventListener("pointermove", (event) => {
    const { left, width } = picture.getBoundingClientRect();
    const i = Math.min(points.length - 1, Math.max(0, Math.floor(((event.clientX - left) / width) * points.length)));
    const point = points[i];
    const time = when(from + ((i + 0.5) / points.length) * (to - from));
    spot.textContent = point
      ? `${time}: router ${point.router < 0 ? "no reply" : ms(point.router)}, internet ${point.internet < 0 ? "no reply" : `${ms(point.internet)}, najwolniej ${ms(point.worst)}`}${point.lost ? `, ${point.lost}% lost` : ""}`
      : `${time}: not measured`;
  });
  picture.addEventListener("pointerleave", () => (spot.textContent = usual));
  const legend = make("p", "", "legend");
  legend.append(make("span", "Internet", "internet"), make("span", "Router", "router"));
  frame.append(legend, picture, scale, spot);
  const box = group("Response time", "");
  box.append(frame);
  return box;
}

const lasted = ({ from, to }) => duration(Math.max(5000, to - from + 5000));

function falls(episodes, measured) {
  const period = { 1: "the last hour", 24: "the last day", 168: "the last week" }[hours];
  const box = group("Connection problems", episodes.length ? `In ${period}: ${plural(episodes.length, "time", "times")}. Time measured: ${duration(measured)}.` : `None in ${period}. Time measured: ${duration(Math.max(1000, measured))}.`);
  if (!episodes.length) return box;
  for (const fall of episodes) {
    const line = make("div", "", "fall");
    const facts = [fall.lost ? (fall.lost === fall.tried ? "The internet didn't respond at all" : `No reply to ${fall.lost} of ${fall.tried} attempts`) : fall.worst ? `Slowest reply ${ms(fall.worst)}` : "", fall.own > 1024 ? (fall.busy ? `this computer was transferring ${speed(fall.own)} at the time, so it may have filled the connection itself` : `this computer was transferring ${speed(fall.own)} at the time`) : ""].filter(Boolean);
    const text = make("div");
    text.append(make("b", BLAME[fall.culprit] ?? ""), make("small", facts.join(", ")));
    const time = make("span", when(fall.from));
    time.append(make("small", lasted(fall)));
    line.append(time, text);
    box.append(line);
  }
  box.append(button("Copy list for the provider", async (node) => {
    await navigator.clipboard.writeText(letter(episodes, measured));
    node.textContent = "Copied";
    setTimeout(() => (node.textContent = "Copy list for the provider"), 2000);
  }));
  return box;
}

function letter(episodes, measured) {
  const stamp = new Intl.DateTimeFormat(LOCALE, { dateStyle: "short", timeStyle: "medium" });
  const outer = episodes.filter(({ culprit }) => culprit === "internet").reverse();
  const lines = outer.map((fall) => `${stamp.format(fall.from)}, lasted ${lasted(fall)}, ${fall.lost ? `no reply in ${fall.lost} attempts` : `replies up to ${ms(fall.worst)}`}`);
  return [`Internet problems beyond the router: ${outer.length}`, `Measured every few seconds, ${duration(measured)} in total. The router responded normally during that time, while 1.1.1.1 and 8.8.8.8 did not.`, "", ...lines].join("\n");
}

/** The number of connections may matter more than the transfer: when ports run out, new connections don't work. */
async function programs(place, token) {
  const { programs: list, used, limit } = await ask("connections");
  if (shown !== token) return;
  const box = group("Who has how many connections", `Outgoing ports in use: ${count(used)} of ${count(limit)}, which is ${share(Math.round((used / limit) * 1000))}. When they run out, new connections stop working, even on a fast line.`);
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
  const line = make("p", "Measurements go only to the router, 1.1.1.1, 8.8.8.8 and the DNS server. ", "dim");
  line.dataset.foot = "";
  line.append(button("Turn off network checks", change(false, load)));
  return line;
}
