import { useSyncExternalStore } from "react";

// Theme is how kamar looks on this device: as the system does, light or dark. The choice stays in this browser;
// public/theme.js puts it on <html> as data-theme before the first paint, and this keeps it there afterwards.
export type Theme = "system" | "light" | "dark";

export const themes: Theme[] = ["system", "light", "dark"];

const key = "kamar:theme";
const systemDark = matchMedia("(prefers-color-scheme: dark)");
const listeners = new Set<() => void>();
// unsaved holds the choice when the browser could not keep it, until the page reloads.
let unsaved: Theme | undefined;

export function theme(): Theme {
  if (unsaved) return unsaved;
  try {
    const v = localStorage.getItem(key);
    return v === "light" || v === "dark" ? v : "system";
  } catch {
    return "system";
  }
}

// shown is the theme the page has: the chosen one, or the system's.
export function shown(): "light" | "dark" {
  const c = theme();
  if (c !== "system") return c;
  return systemDark.matches ? "dark" : "light";
}

function apply() {
  const now = shown();
  document.documentElement.dataset.theme = now;
  for (const m of document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]')) m.content = now === "dark" ? "#0c0b0a" : "#f1f0ed";
  for (const f of listeners) f();
}

export function setTheme(next: Theme) {
  try {
    if (next === "system") localStorage.removeItem(key);
    else localStorage.setItem(key, next);
    unsaved = undefined;
  } catch {
    unsaved = next;
  }
  apply();
}

// onTheme calls f whenever the theme the page has may have changed, and returns how to stop.
export function onTheme(f: () => void): () => void {
  listeners.add(f);
  return () => listeners.delete(f);
}

export function useTheme(): Theme {
  return useSyncExternalStore(onTheme, theme);
}

systemDark.addEventListener("change", () => theme() === "system" && apply());
window.addEventListener("storage", (e) => (e.key === key || e.key === null) && apply());
apply();
