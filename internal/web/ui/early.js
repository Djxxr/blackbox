// Runs before anything is drawn: once in the head and once right after the update screen.
{
  // After an update the window opens on exactly the picture the previous version left, so the change can't be seen.
  const left = JSON.parse(sessionStorage.getItem("updated") ?? "null");
  const title = document.getElementById("updating-title");
  const { classList, style } = document.documentElement;
  if (left) classList.add("arriving");
  if (left && title) {
    title.textContent = left.title;
    document.getElementById("updating-step").textContent = left.step;
  }
  // The look from the last time, so that the first picture already has the right color.
  let look = {};
  try {
    look = JSON.parse(localStorage.getItem("look") ?? "{}");
  } catch { /* the usual look */ }
  if (["icons", "names"].includes(look.menu)) classList.add(`menu-${look.menu}`);
  if (/^#[0-9a-f]{6}$/.test(look.accent)) style.setProperty("--accent", look.accent);
  if (!title && !left && look.intro !== false && !sessionStorage.getItem("opened") && !matchMedia("(prefers-reduced-motion: reduce)").matches) classList.add("opening");
  sessionStorage.setItem("opened", "yes");
}
