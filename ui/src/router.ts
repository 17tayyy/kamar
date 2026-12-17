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

// own are the addresses this app has a page for; the others open in the web at / until their page is made.
const own = [
  /^\/$/,
  /^\/(tasks|pulls|review|schedules|guards|memory|settings|chat)$/,
  /^\/(tasks|chat)\/[^/]+$/,
  /^\/pulls\/[^/]+\/[^/]+\/\d+$/,
  /^\/settings\/(repos|secrets|computers|devices|appearance)$/,
  /^\/settings\/repos\/[^/]+(\/(general|agents|quality|secrets|deploy))?$/,
];

function inApp(to: string): boolean {
  const [page, search] = to.split("#")[0].split("?");
  const asks = new URLSearchParams(search);
  return own.some((o) => o.test(page)) && !(page === "/tasks" && asks.has("tab")) && !(page === "/memory" && asks.has("note"));
}

// navigate opens a page of the app, in the place of the one open when replace says so, for Back not to lead there.
export function navigate(to: string, replace = false) {
  if (!inApp(to)) return location.assign(to);
  if (to === path() + location.search + location.hash) return;
  if (replace) history.replaceState(null, "", base + to);
  else history.pushState(null, "", base + to);
  notify();
}

export function query(name: string): string {
  return new URLSearchParams(location.search).get(name) || "";
}

function watch(l: () => void) {
  listeners.add(l);
  return () => listeners.delete(l);
}

export function usePath(): string {
  return useSyncExternalStore(watch, path);
}

// useAddress is the path with what follows it, such as the tab that is open.
export function useAddress(): string {
  return useSyncExternalStore(watch, () => path() + location.search);
}

// useHash is what the address points at within its page.
export function useHash(): string {
  return useSyncExternalStore(watch, () => location.hash);
}

// link makes an anchor navigate inside the app, and still open in a new tab with a modifier key.
export function link(to: string) {
  if (!inApp(to)) return { href: to };
  return {
    href: base + to,
    onClick: (e: MouseEvent) => {
      // A button inside the link that took the press for itself.
      if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
      e.preventDefault();
      navigate(to);
    },
  };
}
