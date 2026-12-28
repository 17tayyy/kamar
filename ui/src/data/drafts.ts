import { useEffect, useRef, useSyncExternalStore } from "react";
import { store, stored } from "~/lib/stored";
import { arrive, giveBackAll, isAfter, leave, left } from "./onItsWay";

// What the user writes to a task is kept here and not in its box: the box leaves as the answer is sent, and the one that
// comes back when kamar does not take it has what they wrote.
const drafts = new Map<string, string>();
const watchers = new Set<() => void>();
// Another tab may write in the same boxes, or give back what a third one left.
window.addEventListener("storage", () => watchers.forEach((w) => w()));

// lasting is the key of a draft that stays on this device when the app closes.
const prefix = "kamar.draft:";
export const lasting = (key: string) => prefix + key;

// offDevice are the lasting drafts kept only in memory until they are sent or emptied: what they say must not stay on this
// device, such as a password.
const offDevice = new Set<string>();

export const draftOf = (key: string) => drafts.get(key) ?? (key.startsWith(prefix) ? stored(key) : "");

export function setDraft(key: string, text: string) {
  if (key.startsWith(prefix) && !offDevice.has(key)) store(key, text);
  else if (text) drafts.set(key, text);
  else {
    drafts.delete(key);
    offDevice.delete(key);
  }
  watchers.forEach((w) => w());
}

// keepOff takes a lasting draft, and what comes back to its box, off this device. It stays in its box while the app is open.
export function keepOff(key: string) {
  const text = draftOf(key);
  offDevice.add(key);
  store(key, "");
  if (text) setDraft(key, text);
}

// unsent are the texts of boxes in memory that left them and kamar does not have yet: their time to undo it is not over, or
// it has not answered. Only this page has them.
const unsent = new Set<{ key: string; text: string }>();

// The drafts in memory stay with the tab while its page loads again, as when it goes to the login in front of kamar and
// back, with what was not sent yet back in its box, but for those that must not stay on this device.
const inTab = "kamar.tabDrafts";
try {
  for (const [key, text] of JSON.parse(sessionStorage.getItem(inTab) || "[]") as [string, string][]) drafts.set(key, text);
  sessionStorage.removeItem(inTab);
} catch {
  // What cannot be read is not given back.
}
window.addEventListener("pagehide", () => {
  const boxes = new Map(drafts);
  // The page may still come back and send them, so its own boxes stay as they are.
  for (const { key, text } of [...unsent].reverse()) boxes.set(key, before(text, boxes.get(key)));
  const all = [...boxes].filter(([key]) => !offDevice.has(key));
  try {
    if (all.length) sessionStorage.setItem(inTab, JSON.stringify(all));
    else sessionStorage.removeItem(inTab);
  } catch {
    // The browser keeps nothing: they go with the page.
  }
});

// before is what was sent and not taken, before anything the user wrote in its box since, if it is not the same.
const before = (text: string, now = "") => (now === text ? text : [text, now].filter(Boolean).join("\n\n"));

// giveBack returns to its box what was sent and not taken.
export function giveBack(key: string, text: string) {
  if (draftOf(key) !== text) setDraft(key, before(text, draftOf(key)));
}

// moveDraft takes what is in a box to another one, before what that one has.
export function moveDraft(from: string, to: string) {
  const text = draftOf(from);
  if (offDevice.has(from) && text) keepOff(to);
  setDraft(from, "");
  if (text) giveBack(to, text);
}

// What is on its way to kamar waits apart from its box until kamar has it.
const onItsWay = "kamar.sending:";
// As is what a text is to the others of its box: a version of what a field says, of which only the last one counts; one
// more of a list; a thing apart, as each idea noted in the same panel; or what goes with one of those, as its project.
export type As = "version" | "more" | "apart" | "with";
interface Sent {
  key: string;
  text: string;
  as: As;
}
// last is the last thing this page sent from each box.
const last = new Map<string, string>();

const nextOf = (key: string) => key.replace(/:new\d+$/, ":new");

// isWaiting says whether one more of a list waits already in one of its boxes, but for the one given.
const isWaiting = (key: string, text: string, but?: string) => draftsUnder(nextOf(key)).some((k) => k !== but && draftOf(k) === text);

// beside is a free box beside the one of the next of a list.
function beside(key: string): string {
  const next = nextOf(key);
  let n = 2;
  while (draftOf(next + n)) n++;
  return next + n;
}

// setAside leaves what waits in the box of the next of a list beside it, once, for another to be written there.
export function setAside(key: string) {
  const text = draftOf(key);
  if (!text) return;
  if (!isWaiting(key, text, key)) setDraft(beside(key), text);
  setDraft(key, "");
}

// isOld says whether a later version left the same box, from here or from another tab: it was written over this one.
const isOld = (key: string, at: string) => isAfter(last.get(key) ?? "", at) || left<Sent>(onItsWay).some((other) => other.what.key === key && isAfter(other.at, at));

// comeBack returns to its box what kamar did not take. What is in the box by then was written after it left, or left
// after it and came back before.
function comeBack({ key, text, as }: Sent, at: string) {
  const now = draftOf(key);
  if (now === text || (now && as === "with") || (as === "version" && (now || isOld(key, at)))) return;
  // One more of a list waits by itself, beside the next one: kamar may have taken one of them and not the other.
  if (as === "more" && isWaiting(key, text)) return;
  if (as === "more" && now) setDraft(beside(key), text);
  else giveBack(key, text);
}

// send empties a box whose text goes to kamar, and keeps it here meanwhile: on this device, or with the tab when its draft
// is only in memory. What it gives is told whether kamar took it: what it did not take is back in its box, but for a
// version of a field with a later one.
export function send(key: string, text: string, as: As = "version"): (took: boolean) => void {
  if (!key.startsWith(prefix)) {
    const sent = { key, text };
    if (text) unsent.add(sent);
    setDraft(key, "");
    return (took) => {
      if (unsent.delete(sent) && !took) giveBack(key, text);
    };
  }
  const sent: Sent = { key, text, as };
  const off = offDevice.has(key);
  const at = leave(onItsWay, off ? { ...sent, text: "" } : sent);
  last.set(key, at);
  setDraft(key, "");
  return (took) => {
    arrive(at);
    if (took) return;
    if (off) keepOff(key);
    comeBack(sent, at);
  };
}

// cameBack are the boxes with something that was on its way when the app closed: kamar may not have it.
const cameBack = new Set<string>();
giveBackAll<Sent>(onItsWay, (sent, at) => {
  cameBack.add(sent.key);
  comeBack(sent, at);
});

// useCameBack says once that something came back to a box.
export function useCameBack(key: string, say: () => void) {
  const saying = useRef(say);
  saying.current = say;
  useEffect(() => {
    const look = () => void (cameBack.delete(key) && saying.current());
    look();
    watchers.add(look);
    return () => void watchers.delete(look);
  }, [key]);
}

// draftsUnder are the lasting drafts whose keys start so, as they are kept.
export function draftsUnder(start: string): string[] {
  try {
    return Object.keys(localStorage)
      .filter((k) => k.startsWith(start))
      .sort();
  } catch {
    return [];
  }
}

export function useDraftsUnder(start: string): string[] {
  const all = useSyncExternalStore(
    (w) => {
      watchers.add(w);
      return () => watchers.delete(w);
    },
    () => draftsUnder(start).join("\0"),
  );
  return all ? all.split("\0") : [];
}

export function useDraft(key: string): string {
  return useSyncExternalStore(
    (w) => {
      watchers.add(w);
      return () => watchers.delete(w);
    },
    () => draftOf(key),
  );
}
