// Puts the theme chosen on this device on the page before its first paint, so it never flashes the other one;
// src/theme.ts keeps it up to date afterwards. It is a file because the page's policy allows no inline script.
(function () {
  var chosen = "";
  try {
    chosen = localStorage.getItem("kamar:theme") || "";
  } catch (e) {}
  if (chosen !== "light" && chosen !== "dark") chosen = matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  document.documentElement.dataset.theme = chosen;
})();
