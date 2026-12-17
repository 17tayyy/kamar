import { useSyncExternalStore, type MouseEvent } from "react";

// The app is served under this path until it takes the place of the web at /. Its own paths leave it out.
const base = import.meta.env.BASE_URL.replace(/\/$/, "");

const listeners = new Set<() => void>();
const notify = () => listeners.forEach((l) => l());
window.addEventListener("popstate", notify);

// path is the page the app is at.
export function path(): string {
  const p = location.pathname;
  return (p === base || p.startsWith(base + "/") ? p.slice(base.length) : p) || "/";
}

// navigate opens a page of the app, in the place of the one open when replace says so, for Back not to lead there.
export function navigate(to: string, replace = false) {
  if (to === path()) return;
  if (replace) history.replaceState(null, "", base + to);
  else history.pushState(null, "", base + to);
  notify();
}

export function usePath(): string {
  return useSyncExternalStore((l) => {
    listeners.add(l);
    return () => listeners.delete(l);
  }, path);
}

// link makes an anchor navigate inside the app, and still open in a new tab with a modifier key.
export function link(to: string) {
  return {
    href: base + to,
    onClick: (e: MouseEvent) => {
      if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
      e.preventDefault();
      navigate(to);
    },
  };
}
