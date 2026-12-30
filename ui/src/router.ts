import { useSyncExternalStore, type MouseEvent } from "react";
import { moved } from "./data/addresses";

export { moved };

const listeners = new Set<() => void>();
const notify = () => listeners.forEach((l) => l());
window.addEventListener("popstate", notify);

// path is the page the app is at.
export function path(): string {
  return location.pathname || "/";
}

// own are the addresses this app has a page for; the others are of no page of kamar's, such as what its API serves.
const own = [/^\/$/, /^\/(board|tasks|pulls|schedules|guards|brain)$/, /^\/(tasks|pages)\/[^/]+$/, /^\/pulls\/[^/]+\/[^/]+\/\d+$/, /^\/settings\/[^/]+$/];

export function hasPage(to: string): boolean {
  const page = to.split("#")[0].split("?")[0];
  return own.some((o) => o.test(page));
}

// navigate opens a page of the app, in the place of the one open when replace says so, for Back not to lead there. The
// state is what the browser keeps with the page.
export function navigate(address: string, replace = false, state: unknown = null) {
  const to = moved(address);
  if (!hasPage(to)) return location.assign(to);
  if (to === path() + location.search + location.hash) return;
  if (replace) history.replaceState(state, "", to);
  else history.pushState(state, "", to);
  notify();
}

// ownAddress is a path as an address of this kamar, and nothing when it leads to another site.
export function ownAddress(to: unknown): string | undefined {
  if (typeof to !== "string" || !to.startsWith("/")) return undefined;
  try {
    const url = new URL(to, location.origin);
    return url.origin === location.origin ? url.pathname + url.search + url.hash : undefined;
  } catch {
    return undefined;
  }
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

// useQuery is one of the values of the address's query, and wakes only those it changes for.
export function useQuery(name: string): string {
  return useSyncExternalStore(watch, () => query(name));
}

// useHash is what the address points at within its page.
export function useHash(): string {
  return useSyncExternalStore(watch, () => location.hash);
}

// link makes an anchor navigate inside the app, and still open in a new tab with a modifier key.
export function link(address: string) {
  const to = moved(address);
  if (!hasPage(to)) return { href: to };
  return {
    href: to,
    onClick: (e: MouseEvent) => {
      // A button inside the link that took the press for itself.
      if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
      e.preventDefault();
      navigate(to);
    },
  };
}
