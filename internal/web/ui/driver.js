// The sensor driver: one card with one button, the same in setup, Settings and Sensors.

import { enter } from "./motion.js";
import { ask, confirm, make, plural, send } from "./words.js";

const POLL_MS = 600;
const CALM_MS = 5000;

/** Draws the card and refreshes it while it is in the window. `changed` is called when what is running changes. */
export function driverCard(changed = () => {}) {
  const box = make("div", "", "driver");
  let polling = 0;
  let last = "";
  let kind = "";

  const act = (label, action, look = "", before = async () => true) => {
    const button = make("button", label, look);
    button.type = "button";
    button.addEventListener("click", async () => {
      if (!await before()) return;
      button.disabled = true;
      try {
        paint(await send("driver", action));
      } catch (error) {
        button.disabled = false;
        button.after(make("small", error.message, "alarm"));
      }
    });
    return button;
  };
  const install = (label) => act(label, "install", "main");
  const remove = () => act("Delete", "remove", "", () => confirm("Remove CPU temperature and voltage readings?",
    "The Blackbox Sensors service will be removed. Recorded sensors stay. The PawnIO driver stays in Windows, because other programs may use it.", "Remove service"));

  function content(state) {
    const { driver, service, outdated, chip, readings, problem, step, failure } = state;
    if (step) {
      const line = make("p", step, "working");
      line.setAttribute("role", "status");
      return ["step", [line]];
    }
    const buttons = make("p", "", "actions");
    const parts = [];
    const say = (title, text) => parts.push(make("h3", title), make("p", text, "dim"));
    let name = "missing";
    if (service === "running" && outdated) {
      name = "old";
      say("The service comes from a different Blackbox version", "It works, but it's worth replacing so it matches the rest of the program.");
      buttons.append(install("Update now"), remove());
    } else if (service === "running" && readings) {
      name = "works";
      say(`Working: ${plural(readings, "sensor", "sensors")}`, [chip && `Chip on the board: ${chip}.`, driver && `PawnIO driver ${driver}.`].filter(Boolean).join(" "));
      buttons.append(remove());
    } else if (service !== "missing") {
      name = "stuck";
      say("Installed, but not reading", problem ? `${problem[0].toUpperCase()}${problem.slice(1)}.` : "The Blackbox Sensors service is stopped.");
      buttons.append(driver ? act("Try again", "retry", "main") : install("Install driver"), remove());
    } else {
      parts.push(make("p", "Windows doesn't show these numbers to ordinary programs. It takes PawnIO, a free, signed, open source driver, and a small service that only reads."));
      const facts = make("ul", "", "promise");
      facts.append(
        make("li", driver ? `PawnIO ${driver} is already here. Only the service will be added, and Windows will ask for approval.` : "Winget, the Windows package manager, will download PawnIO from its official source. By clicking you accept its license. Windows will ask for approval twice."),
        make("li", "The service runs as administrator, but it takes no commands and doesn't change fan or voltage settings."),
        make("li", "Some anti-cheats, such as FACEIT, may block this driver. You can remove the service here with one click."));
      parts.push(facts);
      buttons.append(install(driver ? "Add readings" : "Install driver"));
    }
    if (failure) {
      parts.push(make("p", `It didn't work: ${failure}.`.replace(/\.\.$/, "."), "alarm"));
      if (!driver) buttons.append(act("Open pawnio.eu", "site"));
    }
    parts.push(buttons);
    if (service === "missing" && driver) {
      const apps = act("Uninstall PawnIO in Windows Settings", "apps", "quiet");
      buttons.append(apps);
    }
    return [name, parts];
  }

  function paint(state) {
    clearTimeout(polling);
    const key = JSON.stringify({ ...state, readings: Boolean(state.readings), step: state.step });
    if (key !== last) {
      const [next, parts] = content(state);
      box.replaceChildren(...parts);
      if (last && next !== kind) {
        enter(box, { y: 8 });
        changed(state);
      }
      [last, kind] = [key, next];
    }
    box.hidden = !state.supported;
    if (state.supported) polling = setTimeout(refresh, state.step ? POLL_MS : CALM_MS);
  }

  async function refresh() {
    if (last && !box.isConnected) return;
    try {
      paint(await ask("driver"));
    } catch { /* the header already says that Blackbox is closed */ }
  }
  refresh();
  return box;
}
