import { useEffect, useRef, useSyncExternalStore } from "react";
import { store, stored } from "~/lib/stored";
import { arrive, giveBackAll, leave } from "./onItsWay";

// What the user writes to a task is kept here and not in its box: the box leaves as the answer is sent, and the one that
// comes back when kamar does not take it has what they wrote.
const drafts = new Map<string, string>();
const watchers = new Set<() => void>();
// Another tab may write in the same boxes, or give back what a third one left.
window.addEventListener("storage", () => watchers.forEach((w) => w()));

// lasting is the key of a draft that stays on this device when the app closes.
const prefix = "kamar.draft:";
export const lasting = (key: string) => prefix + key;

export const draftOf = (key: string) => drafts.get(key) ?? (key.startsWith(prefix) ? stored(key) : "");

export function setDraft(key: string, text: string) {
  if (key.startsWith(prefix)) store(key, text);
  else if (text) drafts.set(key, text);
  else drafts.delete(key);
  watchers.forEach((w) => w());
}

// giveBack returns to its box what was sent and not taken, before anything the user wrote there since.
export function giveBack(key: string, text: string) {
  setDraft(key, [text, draftOf(key)].filter(Boolean).join("\n\n"));
}

// What is on its way to kamar waits apart from its box until kamar has it.
const onItsWay = "kamar.sending:";
interface Sent {
  key: string;
  text: string;
  // joins says that it is put before what was written since, and not left for it: they are two things and not one.
  joins: boolean;
}

const fields = (text: string): Record<string, string> | undefined => {
  try {
    const all = JSON.parse(text) as unknown;
    return all && typeof all === "object" ? (all as Record<string, string>) : undefined;
  } catch {
    return undefined;
  }
};

// beside is a free box beside the one of the next of a list.
function beside(key: string): string {
  let n = 2;
  while (draftOf(key + n)) n++;
  return key + n;
}

// setAside leaves what waits in the box of the next of a list beside it, for another to be written there.
export function setAside(key: string) {
  const text = draftOf(key);
  if (!text) return;
  setDraft(beside(key), text);
  setDraft(key, "");
}

function comeBack({ key, text, joins }: Sent) {
  const since = draftOf(key);
  if (!since) return setDraft(key, text);
  // One more of a list waits by itself, beside the next one: kamar may have taken one of them and not the other.
  if (key.endsWith(":new")) return setDraft(beside(key), text);
  if (!joins) return;
  const [a, b] = [fields(text), fields(since)];
  // A draft of several fields joins each with its own.
  if (a && b) setDraft(key, JSON.stringify(Object.fromEntries(Object.keys(a).map((k) => [k, [a[k], b[k]].filter(Boolean).join("\n\n")]))));
  else giveBack(key, text);
}

// send empties a box whose text goes to kamar, and keeps it here meanwhile. What it gives is told whether kamar took it:
// what it did not take is back in its box.
export function send(key: string, text: string, joins = false): (took: boolean) => void {
  const sent: Sent = { key, text, joins };
  const at = leave(onItsWay, sent);
  setDraft(key, "");
  return (took) => {
    arrive(at);
    if (!took) comeBack(sent);
  };
}

// cameBack are the boxes with something that was on its way when the app closed: kamar may not have it.
const cameBack = new Set<string>();
giveBackAll<Sent>(onItsWay, (sent) => {
  cameBack.add(sent.key);
  comeBack(sent);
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

// useDraftsUnder are the lasting drafts whose keys start so, as they are kept.
export function useDraftsUnder(start: string): string[] {
  const all = useSyncExternalStore(
    (w) => {
      watchers.add(w);
      return () => watchers.delete(w);
    },
    () => {
      try {
        return Object.keys(localStorage)
          .filter((k) => k.startsWith(start))
          .sort()
          .join("\0");
      } catch {
        return "";
      }
    },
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
