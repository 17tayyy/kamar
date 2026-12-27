import { useSyncExternalStore, type MouseEvent } from "react";
import { historyAddress, releaseId } from "./data/history";
import { newAppKey, stored } from "./lib/stored";
import { brainHome } from "./data/brainPage";
import { settingsMoved } from "./data/settingsAt";
import { brainMoved, brainPath, notesMoved, servingMoved } from "./work/notes";

const listeners = new Set<() => void>();
const notify = () => listeners.forEach((l) => l());
window.addEventListener("popstate", notify);

// path is the page the app is at.
export function path(): string {
  return location.pathname || "/";
}

// own are the addresses this app has a page for; the others are of no page of kamar's, such as what its API serves.
const own = [
  /^\/$/,
  /^\/(tasks|pulls|pages|review|inbox|schedules|guards|settings|chat|brain)$/,
  /^\/(tasks|chat|pages)\/[^/]+$/,
  /^\/pulls\/[^/]+\/[^/]+\/\d+$/,
  /^\/settings\/[^/]+$/,
  /^\/settings\/repos\/[^/]+(\/(general|agents|quality|secrets|deploy))?$/,
];

// The addresses of kamar's first web whose page has another one here, as links of kamar's server and old ones still use them.
const pagesMoved: Record<string, string> = {
  "/metrics": "/settings/performance",
  "/agents": "/settings/agents",
  "/settings/keys": "/settings/github",
  "/settings/review": "/settings/inbox",
  "/settings/routines": "/schedules",
};

// plain is a part of a path as it was before it was written in one.
function plain(part: string): string {
  try {
    return decodeURIComponent(part);
  } catch {
    return part;
  }
}

// releaseMoved is where the page of a release opens in the new app, and that of the next one of a repository.
function releaseMoved(page: string): string {
  if (/^\/releases\/next(\/|$)/.test(page)) return historyAddress({ filter: "to_release" });
  const [, repo, name] = /^\/releases\/([^/]+\/[^/]+)\/(.+)$/.exec(page) || [];
  return historyAddress({}, { work: repo && releaseId(repo, plain(name)) });
}

// moved is where an address opens here. The new app has the settings in a window over the page.
export function moved(to: string): string {
  const at = pageMoved(to);
  return (stored(newAppKey) === "on" && (settingsMoved(to) ?? settingsMoved(at))) || at;
}

function pageMoved(to: string): string {
  const [, page, search = "", hash = ""] = /^([^?#]*)(?:\?([^#]*))?(#.*)?$/.exec(to) || ["", to];
  if (page === "/memory" || page.startsWith("/memory/")) return brainMoved(page, search);
  if (page === brainPath || page === brainHome) return notesMoved(to);
  if (page === "/releases" || page.startsWith("/releases/")) return stored(newAppKey) === "on" ? releaseMoved(page) : "/pulls";
  const q = new URLSearchParams(search);
  if (page === "/tasks" && q.get("tab") === "schedules") {
    const guard = q.get("guard");
    const schedule = q.get("schedule");
    return guard ? "/guards?open=" + encodeURIComponent(guard) : "/schedules" + (schedule ? "?open=" + encodeURIComponent(schedule) : "");
  }
  return servingMoved(pagesMoved[page] ? pagesMoved[page] + (search && "?" + search) + hash : to);
}

function inApp(to: string): boolean {
  const page = to.split("#")[0].split("?")[0];
  return own.some((o) => o.test(page));
}

// navigate opens a page of the app, in the place of the one open when replace says so, for Back not to lead there. The
// state is what the browser keeps with the page.
export function navigate(address: string, replace = false, state: unknown = null) {
  const to = moved(address);
  if (!inApp(to)) return location.assign(to);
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
  if (!inApp(to)) return { href: to };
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
