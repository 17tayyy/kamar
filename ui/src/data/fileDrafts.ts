import { useEffect, useState } from "react";
import type { Attached } from "~/chat/files";

// The captures of what the user writes stay on this device until kamar has them, as its text does, in IndexedDB: they do
// not fit where the text goes. A browser without it keeps them until the page closes.
const memory = new Map<string, Attached[]>();

function files<T>(mode: IDBTransactionMode, ask: (s: IDBObjectStore) => IDBRequest<T>): Promise<T> {
  return new Promise((done, failed) => {
    const opening = indexedDB.open("kamar.drafts", 1);
    opening.onupgradeneeded = () => opening.result.createObjectStore("files");
    opening.onerror = () => failed(opening.error);
    opening.onsuccess = () => {
      const db = opening.result;
      const asked = ask(db.transaction("files", mode).objectStore("files"));
      asked.onsuccess = () => done(asked.result);
      asked.onerror = () => failed(asked.error);
      asked.transaction!.oncomplete = asked.transaction!.onabort = () => db.close();
    };
  });
}

async function keep(key: string, all: Attached[]) {
  memory.set(key, all);
  watchers.forEach((w) => w());
  try {
    await files("readwrite", (s): IDBRequest<unknown> => (all.length ? s.put(all, key) : s.delete(key)) as IDBRequest<unknown>);
  } catch {
    // They stay in memory.
  }
}

async function filesOf(key: string): Promise<Attached[]> {
  if (!memory.has(key)) {
    // The ids start again with the page, and those attached since would have the same.
    const kept = await files<Attached[] | undefined>("readonly", (s) => s.get(key)).then(
      (all) => (all ?? []).map((f, i) => ({ ...f, id: `kept${i}` })),
      () => [],
    );
    if (!memory.has(key)) memory.set(key, kept);
  }
  return memory.get(key)!;
}

const watchers = new Set<() => void>();
// going are the captures on their way to kamar, each by the box it is of and its id.
const going = new Set<string>();

export async function addFiles(key: string, added: Attached[]) {
  await filesOf(key);
  await keep(key, [...memory.get(key)!, ...added]);
}

export async function removeFiles(key: string, gone: Attached[]) {
  await filesOf(key);
  await keep(
    key,
    memory.get(key)!.filter((f) => !gone.some((g) => g.id === f.id)),
  );
}

// sendFiles has these captures stay in their box, out of sight, until kamar takes them: a box has again those it did not
// take, and those that were on their way when the app closed.
export async function sendFiles<T>(key: string, sent: Attached[], run: () => Promise<T>): Promise<T> {
  if (!sent.length) return run();
  await filesOf(key);
  const had = memory.get(key)!;
  sent.forEach((f) => going.add(key + f.id));
  void keep(key, [...had, ...sent.filter((f) => !had.some((h) => h.id === f.id))]);
  const took = await run();
  sent.forEach((f) => going.delete(key + f.id));
  if (took) void removeFiles(key, sent);
  else watchers.forEach((w) => w());
  return took;
}

// useKeptFiles are the captures in a box, without those on their way.
export function useKeptFiles(key: string): Attached[] {
  const [all, setAll] = useState<Attached[]>([]);
  useEffect(() => {
    let left = false;
    const read = () => void filesOf(key).then((kept) => !left && setAll(kept.filter((f) => !going.has(key + f.id))));
    read();
    watchers.add(read);
    return () => {
      left = true;
      watchers.delete(read);
    };
  }, [key]);
  return all;
}
