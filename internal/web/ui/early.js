{
  const left = JSON.parse(sessionStorage.getItem("updated") ?? "null");
  const title = document.getElementById("updating-title");
  const { classList, style } = document.documentElement;
  if (left) classList.add("arriving");
  if (left && title) {
    title.textContent = left.title;
    document.getElementById("updating-step").textContent = left.step;
  }
  let look = {};
  try {
    look = JSON.parse(localStorage.getItem("look") ?? "{}");
  } catch { }
  if (["icons", "names"].includes(look.menu)) classList.add(`menu-${look.menu}`);
  if (/^#[0-9a-f]{6}$/.test(look.accent)) style.setProperty("--accent", look.accent);
  if (!title && !left && look.intro !== false && !sessionStorage.getItem("opened") && !matchMedia("(prefers-reduced-motion: reduce)").matches) classList.add("opening");
  sessionStorage.setItem("opened", "yes");
}
