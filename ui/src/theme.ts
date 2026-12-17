import { store, useStored } from "./lib/stored";

// Theme is how kamar looks on this device: as the system does, light or dark. The web at / keeps it under the same key.
export type Theme = "system" | "light" | "dark";

export const themes: Theme[] = ["system", "light", "dark"];

const key = "kamar:theme";
const systemDark = matchMedia("(prefers-color-scheme: dark)");

const asTheme = (v: string): Theme => (v === "light" || v === "dark" ? v : "system");

function apply() {
  let chosen: Theme = "system";
  try {
    chosen = asTheme(localStorage.getItem(key) || "");
  } catch {
    /* shown as the system does where storage does not work */
  }
  show(chosen);
}

function show(theme: Theme) {
  document.documentElement.dataset.theme = theme === "system" ? (systemDark.matches ? "dark" : "light") : theme;
}

export function setTheme(theme: Theme) {
  store(key, theme === "system" ? "" : theme);
  show(theme);
}

export function useTheme(): Theme {
  return asTheme(useStored(key));
}

systemDark.addEventListener("change", apply);
window.addEventListener("storage", apply);
