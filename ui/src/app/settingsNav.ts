import { useSyncExternalStore, type MouseEvent } from "react";
import { insideOf, isHere, settingsOver, whole, withoutSettings, type Inside } from "~/data/settingsAt";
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

// fromList says the project that is open was opened from the list of them, which Back goes to.
const fromList = () => !!(history.state as { list?: boolean } | null)?.list;

// openSettings opens the window over the page the user is at, or takes the one open to another section. Going from the list
// of a phone to a section, and from the list of the projects to one, are the steps that Back undoes.
export function openSettings(section: string = whole, row = "", inside: Inside = {}) {
  const now = query("settings");
  const was = insideOf(address());
  const to = settingsOver(address(), section, row, inside);
  const intoOne = now === "projects" && !was.project && !was.repo && !!inside.project;
  if (!now) navigate(to, false, { settings: 1 });
  else if ((now === whole && section !== whole) || intoOne) navigate(to, false, { settings: depth() + 1, list: intoOne });
  else navigate(to, true, fromList() && !inside.project ? { settings: depth() } : history.state);
  asked++;
  hearing.forEach((then) => then());
}

// settingsLink makes an anchor open a setting over the page the user is at, and still open in a new tab with a modifier key.
export const settingsLink = (section: string, row = "", inside: Inside = {}) => ({
  href: settingsOver(address(), section, row, inside),
  onClick: (e: MouseEvent) => {
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
    e.preventDefault();
    openSettings(section, row, inside);
  },
});

// toProjects goes from a project to the list of them.
export function toProjects() {
  if (fromList()) history.back();
  else navigate(settingsOver(address(), "projects"), true, history.state);
}

// stayAt says in the address which project and which repository are open, without a step more.
export const stayAt = (inside: Inside, row = "") => navigate(settingsOver(address(), "projects", row, inside), true, history.state);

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
export const inWindow = (section: string) => section === whole || isHere(section);
