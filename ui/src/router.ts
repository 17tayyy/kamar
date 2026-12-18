import { useSyncExternalStore, type MouseEvent } from "react";
import { brainMoved, brainPath } from "./work/notes";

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

// own are the addresses this app has a page for; the others are of no page of kamar's, such as what its API serves.
const own = [
  /^\/$/,
  /^\/(tasks|pulls|pages|review|schedules|guards|settings|chat)$/,
  /^\/(tasks|chat|pages)\/[^/]+$/,
  /^\/pulls\/[^/]+\/[^/]+\/\d+$/,
  /^\/settings\/[^/]+$/,
  /^\/settings\/repos\/[^/]+(\/(general|agents|quality|secrets|deploy))?$/,
];

// The addresses of the web at / whose page has another one here, as links of kamar's server and old ones still use them.
const pagesMoved: Record<string, string> = {
  "/metrics": "/settings/performance",
  "/agents": "/settings/agents",
  "/settings/keys": "/settings/github",
  "/settings/review": "/settings/inbox",
  "/settings/routines": "/schedules",
};

// moved is where an address opens here.
export function moved(to: string): string {
  const [, page, search = "", hash = ""] = /^([^?#]*)(?:\?([^#]*))?(#.*)?$/.exec(to) || ["", to];
  if (page === "/memory" || page.startsWith("/memory/")) return brainMoved(page, search);
  if (page === brainPath) return to;
  if (page === "/releases" || page.startsWith("/releases/")) return "/pulls";
  const q = new URLSearchParams(search);
  if (page === "/tasks" && q.get("tab") === "schedules") {
    const guard = q.get("guard");
    const schedule = q.get("schedule");
    return guard ? "/guards?open=" + encodeURIComponent(guard) : "/schedules" + (schedule ? "?open=" + encodeURIComponent(schedule) : "");
  }
  return pagesMoved[page] ? pagesMoved[page] + (search && "?" + search) + hash : to;
}

function inApp(to: string): boolean {
  const page = to.split("#")[0].split("?")[0];
  return own.some((o) => o.test(page));
}

// navigate opens a page of the app, in the place of the one open when replace says so, for Back not to lead there.
export function navigate(address: string, replace = false) {
  const to = moved(address);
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
export function link(address: string) {
  const to = moved(address);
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
