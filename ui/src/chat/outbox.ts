import type { JSONContent } from "@tiptap/core";
import { useSyncExternalStore } from "react";
import { store, stored } from "~/lib/stored";
import type { Attached } from "./files";

// Going is a message on its way to kamar: what it says, its files, and its paragraphs in the box it left.
export interface Going {
  text: string;
  files: Attached[];
  content: JSONContent[];
}

// Box is what the box of a draft holds besides its text while the app is open, whatever page shows: the files attached,
// the message on its way, and why the last one did not go, with whether the user saw it.
export interface Box {
  files: Attached[];
  going?: Going;
  failed: string;
  seen?: boolean;
}

const nothing: Box = { files: [], failed: "" };
const boxes = new Map<string, Box>();
const listeners = new Set<() => void>();

export const boxOf = (draft: string): Box => boxes.get(draft) || nothing;

export function change(draft: string, to: Partial<Box>) {
  boxes.set(draft, { ...boxOf(draft), ...to });
  listeners.forEach((l) => l());
}

export function useBox(draft: string): Box {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => boxOf(draft),
  );
}

const keyOf = (draft: string) => "kamar.draft." + draft;

// writtenIn is what the box of a draft has to show: what this device keeps of it, without the message on its way.
export function writtenIn(draft: string): JSONContent[] {
  let kept: JSONContent[] = [];
  try {
    kept = JSON.parse(stored(keyOf(draft)) || "{}").content || [];
  } catch {
    // What cannot be read starts again.
  }
  return kept.slice(boxOf(draft).going?.content.length || 0);
}

// write keeps on this device what the box of a draft says, after the message on its way, which stays until it got there.
export function write(draft: string, content: JSONContent[]) {
  const all = [...(boxOf(draft).going?.content || []), ...content];
  store(keyOf(draft), all.length ? JSON.stringify({ type: "doc", content: all }) : "");
}

// move gives what the box of a draft holds to the box of another, such as that of the conversation that goes on with it.
export function move(from: string, to: string) {
  write(to, writtenIn(from));
  change(to, { files: boxOf(from).files });
  write(from, []);
  change(from, { files: [] });
}

// forget empties the box of a draft, also of why its message did not go.
export function forget(draft: string) {
  write(draft, []);
  boxes.delete(draft);
  listeners.forEach((l) => l());
}

// send has deliver take a message out of the box of a draft. One that does not go is back in the box, with its files and
// before what was written since, also when the page of the box closed in the meantime.
export async function send(draft: string, going: Going, deliver: () => Promise<void>) {
  change(draft, { going, files: [], failed: "", seen: undefined });
  write(draft, []);
  let failed = "";
  try {
    await deliver();
  } catch (e) {
    failed = (e as Error).message;
  }
  const since = writtenIn(draft);
  if (failed) {
    change(draft, { going: undefined, files: [...going.files, ...boxOf(draft).files], failed });
    return;
  }
  change(draft, { going: undefined });
  write(draft, since);
}
