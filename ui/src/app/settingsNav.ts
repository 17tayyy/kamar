import { useSyncExternalStore, type MouseEvent } from "react";
import { placeAt, settingsOver, whole, withoutSettings } from "~/data/settingsAt";
import { navigate, path, query } from "~/router";

const address = () => path() + location.search + location.hash;

// depth is how many pages of the browser's history the window took, for closing it to go back to the page behind.
const depth = () => (history.state as { settings?: number } | null)?.settings ?? 0;

// asked is how many times a section or a setting was asked for, which the address does not say when it is the one it has.
let asked = 0;
const hearing = new Set<() => void>();
const hear = (then: () => void) => {
  hearing.add(then);
  return () => void hearing.delete(then);
};
export const useAsked = () => useSyncExternalStore(hear, () => asked);

// openSettings opens the window over the page the user is at, or takes the one open to another section. Only going from
// the list of a phone to a section, or from Connections to one of them, is a step that Back undoes.
export function openSettings(section: string = whole, row = "") {
  const now = query("settings");
  const to = settingsOver(address(), section, row);
  if (!now) navigate(to, false, { settings: 1 });
  else if (now === whole && section !== whole) navigate(to, false, { settings: depth() + 1 });
  else if (now === "connections" && placeAt(section)?.inside) navigate(to, false, { settings: depth() + 1, inside: true });
  else navigate(to, true, history.state);
  asked++;
  hearing.forEach((then) => then());
}

// settingsLink makes an anchor open a setting over the page the user is at, and still open in a new tab with a modifier key.
export const settingsLink = (section: string, row = "") => ({
  href: settingsOver(address(), section, row),
  onClick: (e: MouseEvent) => {
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
    e.preventDefault();
    openSettings(section, row);
  },
});

export function closeSettings() {
  const back = depth();
  if (back) history.go(-back);
  else navigate(withoutSettings(address()), true);
}

// toList goes from a section to the list, on a phone.
export function toList() {
  if (depth() > 1) history.back();
  else navigate(settingsOver(address(), whole), true, history.state);
}

// toConnections goes from one of the connections to all of them.
export function toConnections() {
  if ((history.state as { inside?: boolean } | null)?.inside) history.back();
  else navigate(settingsOver(address(), "connections"), true, history.state);
}

// cameBack is how connecting GitHub went, when the address says it as its last step comes back, and takes it off.
export function cameBack(): string {
  const how = query("github");
  if (!how) return "";
  const kept = location.search
    .slice(1)
    .split("&")
    .filter((p) => p && !p.startsWith("github="))
    .join("&");
  history.replaceState(history.state, "", path() + (kept && "?" + kept) + location.hash);
  return how;
}

// toGeneral is the window of a computer, which always has a section open.
export const toGeneral = () => navigate(settingsOver(address(), "general"), true, history.state);

// putBehind leaves the page behind in the browser's history when the window opened by its address, for Back to close it.
export function putBehind() {
  if (depth()) return;
  const at = address();
  history.replaceState(null, "", withoutSettings(at));
  history.pushState({ settings: 1 }, "", at);
}

// inWindow says whether what the address opens is in the window, and not in a page of before.
export const inWindow = (section: string) => section === whole || !!placeAt(section);
