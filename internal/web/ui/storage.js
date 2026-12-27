// Storage: co można zwolnić, co zajmuje dysk i duplikaty. To, co stąd znika, trafia do kosza, a systemu i zainstalowanych programów nie da się ruszyć.
//
// Każde miejsce ma adres, także folder, więc „Wstecz” wraca dokładnie tam, skąd się przyszło. Klik wchodzi dalej, a ⋯ i prawy przycisk
// pokazują, co z czymś zrobić.

import { bar, pickRow } from "./apps.js";
import { enter } from "./motion.js";
import { ask, button, bytes, confirm, count, day, duration, make, plural, segments, send } from "./words.js";

const DAY = 86_400_000;
const POLL_MS = 400;
const TIGHT = 0.1;
const GAP = 3;
const NEST = 74; // mniejsze pole nie ma miejsca na swoją zawartość
const FEW = 40;
const PARTS = [["free", "Zwolnij miejsce"], ["disk", "Co zajmuje dysk"], ["twins", "Duplikaty"]];

let polling = 0;
let twinPolling = 0;
let volume = "";
let page = null; // zostaje w pamięci, żeby chodzenie po folderach nie czekało na nic

export function hideStorage() {
  clearTimeout(polling);
  clearTimeout(twinPolling);
}

const address = (part, where = "") => `#optimize/storage/${part}${where ? `/${encodeURIComponent(where)}` : ""}`;

export async function storage(show, alive, place = "", moved = true) {
  const [part, ...rest] = place.split("/");
  const next = { part: PARTS.some(([id]) => id === part) ? part : "free", where: rest.join("/") };
  if (!moved && page?.box.isConnected) {
    const before = page.where;
    Object.assign(page, next, { open: "", from: before, alive });
    draw();
    page.box.closest(".scroll").scrollTop = 0; // przy „Wstecz” dawne miejsce przywraca app.js
    enter(page.box.lastElementChild, before && page.where.length < before.length ? { x: -14, duration: 160 } : { x: 14, duration: 160 });
    return;
  }
  const to = Date.now();
  const [{ volumes }, cleanups, state, twins] = await Promise.all([ask("issues", { from: to - DAY, to }), ask("cleanup"), ask("storage"), ask("twins")]);
  if (!alive()) return;
  volume ||= state.scan.volume || state.volumes[0];
  page = { ...next, alive, volumes, cleanups, state, twins, open: "", from: "", box: make("article", "", "storage") };
  const [{ free, total } = { free: 0, total: 0 }] = volumes;
  show(!total ? "Storage" : free < total * TIGHT ? `Wolne ${bytes(free)} z ${bytes(total)}, to mało` : `Wolne ${bytes(free)} z ${bytes(total)}`, page.box);
  draw();
}

function draw() {
  if (!page.alive()) return;
  hideStorage();
  const { scan } = page.state;
  const content = make("div", "", page.part === "free" ? "freeing" : page.part === "twins" ? "doubles" : "scanner");
  page.box.replaceChildren(heading(), content);
  if (page.part === "twins") return drawTwins(content, page.twins, page.alive);
  if (scan.running) {
    progress(content);
    return;
  }
  if (page.part === "free") drawFreeing(content); else drawDisk(content);
}

/** Trzy części Storage i skan, zawsze w tym samym miejscu. */
function heading() {
  const { scan, volumes } = page.state;
  const row = make("div", "", "row parts");
  const parts = make("nav", "", "twins");
  parts.ariaLabel = "Storage";
  parts.append(...PARTS.map(([id, title]) => {
    const link = make("a", title);
    link.href = address(id);
    link.toggleAttribute("aria-current", id === page.part);
    return link;
  }));
  row.append(parts);
  if (page.part === "twins") return row;
  const side = make("div", "", "buttons");
  if (volumes.length > 1 && !scan.running) side.append(segments("volume", volumes.map((one) => [one, one.replace(/\\$/, "")]), volume, (value) => { volume = value; scanNow(true); }));
  side.append(button(scan.running ? "Przerwij" : scan.root ? "Skanuj ponownie" : "Skanuj", () => scanNow(!scan.running), scan.running || scan.root ? "" : "main"));
  row.append(side);
  return row;
}

async function scanNow(start) {
  outcome = "";
  page.state = await send("storage", { start, volume });
  page.open = page.from = "";
  if (page.where) { // stary folder mógł być na innym dysku
    page.where = "";
    history.replaceState(history.state, "", address(page.part));
  }
  draw();
}

function progress(content) {
  const line = make("p", "", "progress");
  const where = make("p", "", "dim path");
  const say = ({ files, size, current }) => {
    line.textContent = files ? `${plural(files, "plik", "pliki", "plików")}, ${bytes(size)}` : "Zaczynam skan";
    where.textContent = current;
  };
  say(page.state.scan);
  content.append(line, where);
  polling = setTimeout(async function next() {
    const state = await ask("storage");
    if (!page.alive()) return;
    page.state = state;
    if (!state.scan.running) return draw();
    say(state.scan);
    polling = setTimeout(next, POLL_MS);
  }, POLL_MS);
}

/* Co można zwolnić */

const ticked = new Set();
let outcome = "";

/** Tylko rzeczy, które program odtworzy sam. Wszystko inne trzeba wskazać niżej ręcznie. */
function drawFreeing(box) {
  const { cleanups, state: { scan, busy } } = page;
  const spares = scan.spares ?? [];
  for (const id of ticked) if (!spares.some((one) => one.id === id) || busy.includes(id)) ticked.delete(id);
  const sum = (list) => list.reduce((all, { size }) => all + size, 0);
  const parts = [make("h2", spares.length ? `Możesz spokojnie zwolnić ${bytes(sum(spares))}` : "Co można zwolnić")];
  if (!scan.root) parts.push(make("p", "Skan znajdzie cache programów i gier, czyli pliki, które zrobią albo pobiorą się od nowa.", "dim"));
  else if (!spares.length) parts.push(make("p", "Na tym dysku nie ma większych plików cache.", "dim"));
  else {
    parts.push(make("p", "To kopie i cache. Programy zrobią je albo pobiorą od nowa. Nie ma tu Twoich plików, ustawień ani niczego z systemu.", "dim"));
    const action = button("", async (node) => {
      const list = spares.filter(({ id }) => ticked.has(id));
      if (!(await confirm(`Przenieść do kosza ${bytes(sum(list))}?`, `${list.map(({ title }) => title).join(", ")}. Miejsce zwolni się po opróżnieniu kosza.`, "Do kosza"))) return;
      node.textContent = "Przenoszę";
      await free(list.map(({ id }) => id));
    }, "main");
    const every = button("Zaznacz wszystko", async () => {
      const open = spares.filter(({ id }) => !busy.includes(id));
      const all = open.every(({ id }) => ticked.has(id));
      for (const { id } of open) ticked[all ? "delete" : "add"](id);
      drawFreeing(box);
    });
    const label = () => {
      const size = sum(spares.filter(({ id }) => ticked.has(id)));
      action.textContent = ticked.size ? `Do kosza ${bytes(size)}` : "Nic nie zaznaczone";
      action.disabled = !ticked.size;
      every.textContent = ticked.size && ticked.size === spares.length - busy.length ? "Odznacz wszystko" : "Zaznacz wszystko";
    };
    parts.push(...spares.map(({ id, title, note, size, paths }) => {
      const row = pickRow(title, note, bytes(size), ticked.has(id), (on) => { ticked[on ? "add" : "delete"](id); label(); }, busy.includes(id) ? "Ten program teraz działa. Zamknij go, żeby zwolnić to miejsce." : "");
      row.title = paths.join("\n");
      return row;
    }));
    label();
    const actions = make("div", "", "actions");
    actions.append(action, every);
    parts.push(actions);
  }
  if (outcome) parts.push(make("p", outcome, "outcome-note"));
  const places = make("div", "", "places");
  places.append(...cleanups.map((one) => cleanupRow(one, box)));
  box.replaceChildren(gauges(), ...parts, places);
}

function gauges() {
  const disks = make("div", "", "disks");
  disks.append(...page.volumes.map((one) => {
    const row = make("div");
    const gauge = make("div", "", one.free < one.total * TIGHT ? "gauge tight" : "gauge");
    const used = make("i");
    used.style.transform = `scaleX(${1 - one.free / one.total})`;
    gauge.append(used);
    row.append(make("b", one.name), gauge, make("span", `wolne ${bytes(one.free)} z ${bytes(one.total)}`));
    return row;
  }));
  return disks;
}

async function free(ids) {
  const { freed, kept, failures } = await send("storage/free", ids);
  ticked.clear();
  outcome = [freed ? `W koszu jest ${bytes(freed)} więcej. Opróżnij go, żeby odzyskać miejsce.` : "", kept ? `${plural(kept, "rzecz była", "rzeczy były", "rzeczy było")} w użyciu, więc zostało na miejscu.` : "", ...failures.map((text) => `${text}.`)].filter(Boolean).join(" ");
  await refresh();
}

async function refresh() {
  const [cleanups, state] = await Promise.all([ask("cleanup"), ask("storage")]);
  page.cleanups = cleanups;
  page.state = state;
  page.open = "";
  draw();
}

function cleanupRow({ id, title, note, size, count: files }, box) {
  const row = make("div", "", "toggle");
  const text = make("span");
  text.append(make("b", title), make("small", id === "trash" ? note : `${note} Znikają od razu, bez kosza.`));
  const clean = button(files ? `${id === "trash" ? "Opróżnij" : "Wyczyść"} ${bytes(size)}` : "Pusto", async (node) => {
    const sure = await confirm(`${title}: usunąć ${plural(files, "plik", "pliki", "plików")}?`, `Zwolni się około ${bytes(size)}. Tych plików nie da się przywrócić.`, "Usuń na stałe");
    if (!sure) return;
    node.textContent = "Usuwam";
    const { freed, kept } = await send("cleanup", id);
    outcome = `Zwolnione ${bytes(freed)}${kept ? `, ${plural(kept, "plik był zajęty", "pliki były zajęte", "plików było zajętych")}` : ""}`;
    page.cleanups = await ask("cleanup");
    drawFreeing(box);
  }, id === "trash" && files && outcome.startsWith("W koszu") ? "main" : "");
  clean.disabled = !files;
  row.append(text, clean);
  return row;
}

/* Co zajmuje dysk */

const SVG = "http://www.w3.org/2000/svg";
// Znaczek i słowo stoją zawsze razem, żeby nikt nie musiał zgadywać z samego koloru.
const KINDS = {
  system: ["System", "M5 9V6.5a3 3 0 0 1 6 0V9M3.5 9h9v5.500h-9z", "Część systemu. Bez niej komputer może nie wstać, więc stąd nie da się jej usunąć."],
  program: ["Program", "M2 3h12v10H2zM2 6h12", ""],
  data: ["Dane programu", "M2 3h12v10H2zM2 6h12M5 9.500h6", ""],
  cache: ["Można zwolnić", "M13 8a5 5 0 1 1-1.500-3.500M13 2v3h-3", "Program zrobi albo pobierze to od nowa."],
  yours: ["Twoje pliki", "M4 2h5l3 3v9H4zM9 2v3h3", ""],
  hub: ["Wspólny folder", "M2 4h4l1.500 1.500H14V13H2z", "Leżą tu rzeczy wielu programów. Wejdź i wybierz coś ze środka."],
  "": ["Nie wiem, co to", "M5.300 5.800a2.700 2.700 0 1 1 3.600 2.500c-.6.2-.9.6-.9 1.400M8 12.700v.01", "Blackbox nie zna tego miejsca. Zajrzyj do środka, zanim coś usuniesz."],
};
const SHARES = [["system", ["system"], "System"], ["program", ["program", "data"], "Programy i gry"], ["yours", ["yours"], "Twoje pliki"], ["cache", ["cache"], "Można zwolnić"], ["", ["", "hub"], "Inne"]];

function mark(kind) {
  const icon = document.createElementNS(SVG, "svg");
  icon.setAttribute("viewBox", "0 0 16 16");
  icon.setAttribute("class", "mark");
  icon.setAttribute("aria-hidden", "true");
  const line = document.createElementNS(SVG, "path");
  line.setAttribute("d", KINDS[kind][1]);
  icon.append(line);
  return icon;
}

const tone = (kind) => `is-${kind || "other"}`;

/** Cały dysk na jednym pasku. */
function shares({ kinds, size }) {
  const strip = make("div", "", "shares");
  const legend = make("div", "", "shares-key");
  for (const [kind, all, name] of SHARES) {
    const part = all.reduce((sum, one) => sum + (kinds[one] ?? 0), 0);
    if (part < size * 0.002) continue;
    const piece = make("i", "", tone(kind));
    piece.style.flexGrow = part;
    piece.title = `${name}, ${bytes(part)}`;
    strip.append(piece);
    const label = make("span");
    label.append(make("i", "", tone(kind)), make("b", name), make("em", bytes(part)));
    legend.append(label);
  }
  return [strip, legend];
}

const VIEWS = [["most", "Największe"], ["list", "Foldery"], ["map", "Mapa"]];
let view = "most";

const cut = (where) => where.replace(/[\\/][^\\/]+$/, "") || "/";
const under = (where, folder) => where === folder || where.startsWith(`${folder.replace(/[\\/]$/, "")}${folder.includes("\\") ? "\\" : "/"}`);

function drawDisk(box) {
  const { scan } = page.state;
  if (!scan.root) {
    box.append(make("p", "Skan tylko czyta rozmiary plików. Zwykle trwa od kilku do kilkudziesięciu sekund.", "dim"));
    return;
  }
  const trail = steps(scan.root, page.where);
  const open = trail.at(-1);
  const line = make("div", "", trail.length > 1 ? "row where deep" : "row where");
  line.append(crumbs(trail), finder(scan, box), segments("view", VIEWS, view, (value) => { view = value; page.open = ""; draw(); }));
  const top = open === scan.root;
  const parts = [...(top ? shares(scan) : []), line, ...(top ? [] : [about(scan, open, true)])];
  parts.push(view === "map" ? treemap(scan, open) : rows(scan, view === "most" ? flat(open) : open.children, view === "most", open));
  if (top) parts.push(...growth(scan), biggest(scan), make("p", `Policzone w ${duration(scan.took)}.${scan.skipped ? ` ${plural(scan.skipped, "katalog był niedostępny", "katalogi były niedostępne", "katalogów było niedostępnych")} dla zwykłego konta, więc suma może być mniejsza niż zajęte miejsce. Folder WinSxS w Windowsie pokazuje z kolei więcej, niż naprawdę zajmuje.` : ""}`, "dim"));
  box.replaceChildren(...parts);
}

/** Droga od dysku do otwartego folderu. Gdy ktoś go właśnie usunął, kończy się na najbliższym, który jeszcze jest. */
function steps(root, where) {
  const trail = [root];
  for (let at = root; at.path !== where;) {
    at = at.children.find(({ path }) => under(where, path));
    if (!at) break;
    trail.push(at);
  }
  return trail;
}

function crumbs(trail) {
  const line = make("nav", "", "crumbs");
  line.ariaLabel = "Folder";
  line.append(...trail.map((folder, i) => {
    const link = make("a", i ? folder.name : folder.path);
    link.href = address("disk", i ? folder.path : "");
    link.toggleAttribute("aria-current", i === trail.length - 1);
    return link;
  }));
  return line;
}

/** Wspólne foldery, takie jak AppData, same nic nie mówią, więc zamiast nich widać od razu to, co w nich leży. */
function flat(folder) {
  const list = [];
  const visit = (one) => { for (const child of one.children) if (child.kind === "hub") visit(child); else list.push(child); };
  visit(folder);
  // Jeden folder w środku, w którym siedzi prawie wszystko, to tylko dodatkowe kliknięcie.
  while (list.length === 1 && list[0].kind !== "cache" && list[0].children.length && list[0].size > folder.size * 0.85) visit(list.pop());
  return list.sort((a, b) => b.size - a.size);
}

/** Paczki ze Store mają w nazwie wydawcę i losową końcówkę. */
const nice = (name) => /^(?:[^._]+\.)?([^_]+)_[a-z0-9]{13}$/.exec(name)?.[1] ?? name;
const home = (where) => where.replace(/^([A-Z]:\\Users\\[^\\]+|\/home\/[^/]+|\/root)[\\/]/, "");

function rows(scan, items, wide, open) {
  const list = make("div", "", "hoards");
  const most = items[0]?.size ?? 1;
  const all = items.map((item) => row(scan, item, most, wide));
  list.append(...all.slice(0, FEW));
  if (all.length > FEW) {
    const more = button(`Pokaż jeszcze ${count(all.length - FEW)}`, async () => more.replaceWith(...all.slice(FEW)));
    list.append(more);
  }
  if (!all.length) list.append(make("p", "Nie ma tu nic większego niż 100 MB.", "dim"));
  const rest = open ? open.size - open.children.reduce((sum, { size }) => sum + size, 0) : 0;
  if (rest > 1e6 && !wide) list.append(make("p", `Drobne pliki i foldery poniżej 100 MB: razem ${bytes(rest)}`, "dim"));
  list.addEventListener("keydown", (event) => {
    const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
    if (!step || event.altKey) return;
    const heads = [...list.querySelectorAll(".hoard-head")];
    const next = heads[heads.indexOf(document.activeElement) + step];
    if (next) { event.preventDefault(); next.focus(); }
  });
  // Po powrocie zaznaczone jest to, z czego się wyszło, więc strzałkami idzie się dalej od tego miejsca.
  const back = page.from ? items.findIndex(({ path }) => under(page.from, path)) : -1;
  if (back > -1 && back < FEW && page.from !== page.where) requestAnimationFrame(() => all[back].firstElementChild.focus({ preventScroll: true }));
  return list;
}

function row(scan, item, most, wide) {
  const on = page.open === item.path;
  const inside = item.children.length > 0;
  const box = make("div", "", `hoard ${tone(item.kind)}${on ? " open" : ""}`);
  const head = make(inside ? "a" : "button", "", "hoard-head");
  const name = make("span", "", "name");
  const facts = make("small");
  facts.append(make("span", KINDS[item.kind][0]));
  if (wide) facts.append(make("span", `w ${home(cut(item.path).replace(/:$/, ":\\"))}`, "at"));
  if (item.free && item.kind !== "cache") facts.append(make("span", `do zwolnienia ${bytes(item.free)}`, "spare"));
  name.append(make("b", wide ? nice(item.name) : item.name), facts);
  const gauge = make("span", "", "takes");
  const used = make("i");
  used.style.transform = `scaleX(${item.size / most})`;
  gauge.append(used);
  if (item.free && item.kind !== "cache") { // jasny kawałek to ta część, którą można oddać
    const spare = make("i", "", "spare");
    spare.style.transform = `scaleX(${item.free / most})`;
    gauge.append(spare);
  }
  head.append(mark(item.kind), name, gauge, make("em", bytes(item.size)), make("i", "", inside ? "go" : ""));
  head.title = item.path;
  const toggle = () => {
    const now = box.classList.toggle("open");
    page.open = now ? item.path : "";
    more.ariaExpanded = String(now);
    for (const other of box.parentElement.querySelectorAll(".hoard.open")) if (other !== box) { other.classList.remove("open"); other.querySelector(".about")?.remove(); }
    if (now) box.append(about(scan, item)); else box.querySelector(".about")?.remove();
  };
  if (inside) {
    head.href = address("disk", item.path);
    head.addEventListener("click", (event) => { if (event.detail > 1) event.preventDefault(); }); // drugi klik z dwukliku trafiłby już w coś innego
  } else {
    head.type = "button";
    head.addEventListener("click", toggle);
  }
  const more = make("button", "⋯", "more");
  Object.assign(more, { type: "button", title: "Co to jest i co można z tym zrobić", ariaLabel: `Co zrobić z ${item.name}`, ariaExpanded: String(on) });
  more.addEventListener("click", toggle);
  box.addEventListener("contextmenu", (event) => { if (!event.target.closest(".about")) { event.preventDefault(); toggle(); } });
  box.append(head, more);
  if (on) box.append(about(scan, item));
  return box;
}

/** Szuka folderu w całym skanie, żeby nie trzeba było pamiętać, gdzie leży. */
function finder(scan, box) {
  const field = make("input");
  Object.assign(field, { type: "search", placeholder: "Znajdź folder", ariaLabel: "Znajdź folder", autocomplete: "off", spellcheck: false });
  field.addEventListener("input", () => {
    const words = field.value.toLowerCase().split(/\s+/).filter(Boolean);
    const found = [];
    const visit = (one) => { for (const child of one.children) { if (words.every((word) => child.name.toLowerCase().includes(word))) found.push(child); visit(child); } };
    if (words.length) visit(scan.root);
    box.querySelector(".found")?.remove();
    const rest = [...box.children].slice([...box.children].indexOf(field.closest(".row")) + 1);
    for (const node of rest) node.hidden = words.length > 0;
    if (!words.length) return;
    const list = found.length ? rows(scan, found.sort((a, b) => b.size - a.size), true) : make("p", "W skanie nie ma takiego folderu od 100 MB w górę.", "dim");
    list.classList.add("found");
    box.append(list);
  });
  return field;
}

function growth(scan) {
  if (!(Date.parse(scan.since) > 0)) return [make("p", "Następny skan, zrobiony co najmniej pół doby później, pokaże, które foldery rosną.", "dim")];
  if (!scan.grown.length) return [make("p", `Od ${day(Date.parse(scan.since))} żaden folder nie urósł o 100 MB albo więcej.`, "dim")];
  const list = make("div", "", "grown");
  list.append(make("h3", `Urosło od ${day(Date.parse(scan.since))}`), ...scan.grown.map(({ path, more, size }) => fileRow(path, path, `+${bytes(more)}`, `Teraz ${bytes(size)}`)));
  return [list];
}

/** Wiersz ze ścieżką, który prowadzi do jej folderu. */
function fileRow(path, folder, side, title) {
  const link = make("a", "", "file");
  link.href = address("disk", folder);
  link.title = title;
  link.append(make("span", path), make("b", side));
  return link;
}

function biggest({ biggest: files }) {
  const box = make("details");
  box.append(make("summary", `Największe pliki (${count(files.length)})`));
  for (const { path, size, kind } of files) {
    const link = fileRow(path, cut(path), bytes(size), KINDS[kind][0]);
    link.firstChild.prepend(mark(kind));
    box.append(link);
  }
  return box;
}

/** Co to jest i co można z tym zrobić. W otwartym folderze stoi na górze, a na liście rozwija się pod wierszem. */
function about(scan, one, whole = false) {
  const box = make("div", "", whole ? "about whole" : "about");
  const change = one.before === undefined ? 0 : one.size - one.before;
  const stay = one.locked && one.kind === "yours" ? "To Twój główny folder. Wybierz coś ze środka." : "";
  const facts = [stay || one.note || KINDS[one.kind][2], Math.abs(change) > 1e8 ? `${change > 0 ? "Urosło" : "Zmalało"} o ${bytes(Math.abs(change))} od ${day(Date.parse(scan.since))}.` : ""].filter(Boolean).join(" ");
  const text = make("div");
  if (whole) {
    const title = make("p", "", "what");
    title.append(mark(one.kind), make("b", one.name), make("span", KINDS[one.kind][0]), make("span", bytes(one.size)));
    text.append(title);
  }
  if (facts) text.append(make("p", facts));
  if (!whole) text.append(make("p", one.path, "dim path"));
  const actions = make("div", "", "buttons");
  // W cache oddaje się cały jego program, a w zwykłym folderze tylko te, które w całości w nim leżą.
  const spares = scan.spares.filter(({ paths }) => (one.kind === "cache" ? paths.some((where) => under(one.path, where)) : paths.every((where) => under(where, one.path))));
  const spare = spares.reduce((sum, { size }) => sum + size, 0);
  if (spares.length && (one.kind === "cache" || one.kind === "data")) actions.append(button(one.kind === "cache" ? `Zwolnij ${bytes(spare)}` : `Zwolnij tylko cache, ${bytes(spare)}`, async () => {
    if (await confirm(`Przenieść do kosza ${bytes(spare)}?`, `${spares.map(({ title, note }) => `${title}. ${note}`).join(" ")} Miejsce zwolni się po opróżnieniu kosza.`, "Do kosza")) {
      await free(spares.map(({ id }) => id));
      location.hash = address("free");
    }
  }, "main"));
  if (one.link) actions.append(button(one.action, async () => { if (one.link.startsWith("#")) location.hash = one.link; else await send("screen", one.link); }));
  if (!one.locked && !(one.kind === "cache" && spares.length)) actions.append(button("Do kosza", async () => {
    const risk = one.kind === "data" ? "To dane programu, więc możesz stracić jego ustawienia, zapisy albo konto. Jeśli chcesz się go pozbyć, lepiej odinstaluj go w Apps."
      : one.kind === "" ? "Blackbox nie wie, co to jest. Usuń to tylko wtedy, gdy sam wiesz." : "";
    if (!(await confirm(`Przenieść do kosza ${one.name}?`, `To ${bytes(one.size)}${one.file ? "" : " razem ze wszystkim w środku"}. ${risk} Miejsce zwolni się dopiero po opróżnieniu kosza.`.replace("  ", " "), "Do kosza"))) return;
    await send("storage/remove", one.path);
    outcome = `W koszu jest ${bytes(one.size)} więcej. Opróżnij go, żeby odzyskać miejsce.`;
    await refresh();
  }));
  actions.append(button("Pokaż na dysku", () => send("open", one.file ? cut(one.path) : one.path)));
  box.append(text, actions);
  return box;
}

/** Układa prostokąty tak, żeby były jak najbliższe kwadratów. */
function squares(items, box) {
  const total = items.reduce((sum, { size }) => sum + size, 0);
  const placed = [];
  let { x, y, w, h } = box;
  const scale = (w * h) / Math.max(1, total);
  let row = [];
  const worst = (list, side) => {
    const sum = list.reduce((all, one) => all + one.size * scale, 0);
    return Math.max(...list.map(({ size }) => Math.max((side * side * size * scale) / (sum * sum), (sum * sum) / (side * side * size * scale))));
  };
  const lay = () => {
    const sum = row.reduce((all, { size }) => all + size * scale, 0);
    const wide = w >= h;
    const thick = sum / (wide ? h : w);
    let at = wide ? y : x;
    for (const item of row) {
      const long = (item.size * scale) / thick;
      placed.push([item, wide ? { x, y: at, w: thick, h: long } : { x: at, y, w: long, h: thick }]);
      at += long;
    }
    if (wide) [x, w] = [x + thick, w - thick]; else [y, h] = [y + thick, h - thick];
    row = [];
  };
  for (const item of items) {
    const side = Math.min(w, h);
    if (row.length && worst([...row, item], side) > worst(row, side)) lay();
    row.push(item);
  }
  if (row.length) lay();
  return placed;
}

function treemap(scan, open) {
  const box = make("div");
  const map = make("div", "", "treemap");
  const told = make("div");
  const tell = (item) => told.replaceChildren(about(scan, item, true));
  const draw = () => {
    const size = { x: 0, y: 0, w: map.clientWidth, h: map.clientHeight };
    if (!size.w) return;
    map.replaceChildren();
    fillMap(map, open, size, 0, tell);
  };
  new ResizeObserver(draw).observe(map);
  box.append(map, told);
  return box;
}

function fillMap(map, folder, box, depth, tell) {
  const listed = folder.children.reduce((sum, { size }) => sum + size, 0);
  const rest = folder.size - listed;
  const items = [...folder.children, ...(rest > folder.size * 0.01 ? [{ name: "Reszta", size: rest, rest: true, children: [] }] : [])].filter(({ size }) => size > 0).sort((a, b) => b.size - a.size);
  for (const [item, at] of squares(items, box)) {
    if (at.w < 4 || at.h < 4) continue;
    const inner = depth < 1 && item.children.length && at.w > NEST && at.h > NEST;
    const inside = item.children.length > 0;
    const tile = make(item.rest ? "div" : inside ? "a" : "button", "", `tile ${item.rest ? "" : tone(item.kind)}${inner ? " holder" : ""}${item.file ? " single" : ""}${item.rest ? " rest" : ""}${depth ? " deep" : ""}`);
    Object.assign(tile.style, { left: `${at.x}px`, top: `${at.y}px`, width: `${at.w - GAP}px`, height: `${at.h - GAP}px` });
    tile.title = item.rest ? `Reszta, ${bytes(item.size)}` : `${item.path}, ${bytes(item.size)}, ${KINDS[item.kind][0]}`;
    if (at.w > 58 && at.h > 24) {
      if (!item.rest) tile.append(mark(item.kind));
      tile.append(make("b", item.name));
    }
    if (at.w > 58 && (at.h > 50 || inner)) tile.append(make("span", bytes(item.size)));
    if (inside) {
      tile.href = address("disk", item.path);
      tile.addEventListener("click", (event) => { if (event.detail > 1) event.preventDefault(); });
    } else if (!item.rest) {
      tile.type = "button";
      tile.addEventListener("click", () => tell(item));
    }
    if (!item.rest) tile.addEventListener("contextmenu", (event) => { event.preventDefault(); tell(item); });
    map.append(tile);
    if (inner) fillMap(map, item, { x: at.x + 6, y: at.y + 32, w: at.w - 12 - GAP + 3, h: at.h - 38 - GAP + 3 }, depth + 1, tell);
  }
}

/* Duplikaty */

const chosen = new Set();

function drawTwins(box, state, alive) {
  clearTimeout(twinPolling);
  page.twins = state;
  const again = (next) => alive() && drawTwins(box, next, alive);
  const heading = make("div", "", "row");
  heading.append(make("h2", state.done ? (state.groups.length ? `Duplikaty zajmują ${bytes(state.wasted)}` : "Nie ma duplikatów") : "Duplikaty"));
  const parts = [heading];
  if (state.running) {
    heading.append(button("Przerwij", async () => again(await send("twins", { start: false }))));
    parts.push(make("p", state.left ? `Porównuję, zostało ${bytes(state.left)}` : `Oglądam pliki: ${count(state.files)}`, "working"));
    twinPolling = setTimeout(async () => again(await ask("twins")), POLL_MS);
    box.replaceChildren(...parts);
    return;
  }
  const field = make("input");
  Object.assign(field, { type: "text", placeholder: "Twój folder użytkownika", value: state.folder ?? "", ariaLabel: "Gdzie szukać", autocomplete: "off", spellcheck: false });
  const adder = make("div", "", "adder");
  adder.append(field, button(state.done ? "Szukaj ponownie" : "Szukaj", async () => {
    chosen.clear();
    again(await send("twins", { start: true, folder: field.value.trim().replace(/^"|"$/g, "") }));
  }));
  parts.push(make("p", "Pliki od 1 MB o dokładnie tej samej treści, niezależnie od nazwy. Foldery programów, gier i repozytoriów są pomijane, bo tam kopie są potrzebne.", "dim"), adder);
  if (state.groups.length) {
    const summary = make("span");
    const remove = button("Do kosza", async () => {
      const paths = [...chosen];
      if (!(await confirm(`Przenieść do kosza ${plural(paths.length, "plik", "pliki", "plików")}?`, "Z każdej grupy zostanie co najmniej jedna kopia.", "Do kosza"))) return;
      const { freed, failure } = await send("twins/remove", paths);
      chosen.clear();
      again(await ask("twins"));
      if (failure) box.append(make("p", failure, "alarm"));
      else if (freed) box.append(make("p", `W koszu jest ${bytes(freed)} więcej.`, "dim"));
    });
    const actions = bar(summary, button("Zostaw najstarsze", async () => {
      chosen.clear();
      for (const { files } of state.groups) for (const { path: file } of files.slice(1)) chosen.add(file);
      again(state);
    }), remove);
    const label = () => {
      const size = state.groups.reduce((sum, { size: one, files }) => sum + one * files.filter(({ path: file }) => chosen.has(file)).length, 0);
      summary.textContent = chosen.size ? `${plural(chosen.size, "zaznaczony", "zaznaczone", "zaznaczonych")}, ${bytes(size)}` : "Nic nie zaznaczone";
      remove.disabled = !chosen.size;
    };
    for (const { size, files } of state.groups.slice(0, 60)) {
      const set = make("div", "", "twin");
      set.append(make("p", `${bytes(size)}, ${plural(files.length, "kopia", "kopie", "kopii")}`, "dim"));
      const boxes = files.map(({ path: file, time }) => pickRow(file, "", day(Date.parse(time)), chosen.has(file), (on) => {
        if (on && files.filter((one) => chosen.has(one.path)).length === files.length - 1) { // ostatnia kopia zostaje
          boxes.find((row) => row.querySelector("b").textContent === file).querySelector("input").checked = false;
          return;
        }
        chosen[on ? "add" : "delete"](file);
        label();
      }));
      set.append(...boxes);
      parts.push(set);
    }
    if (state.groups.length > 60) parts.push(make("p", `I jeszcze ${plural(state.groups.length - 60, "mniejsza grupa", "mniejsze grupy", "mniejszych grup")}.`, "dim"));
    label();
    parts.push(actions);
  }
  box.replaceChildren(...parts);
}
