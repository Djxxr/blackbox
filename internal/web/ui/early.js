// Runs before anything is drawn: once in the head and once right after the update screen. After an update the window opens
// on exactly the picture the previous version left, so the change can't be seen.
{
  const left = JSON.parse(sessionStorage.getItem("updated") ?? "null");
  const title = document.getElementById("updating-title");
  if (left) document.documentElement.classList.add("arriving");
  if (left && title) {
    title.textContent = left.title;
    document.getElementById("updating-step").textContent = left.step;
  }
}
