import { useEffect, useState } from "react";
import type { Attached } from "~/chat/files";
import { arrive, giveBackAll, leave } from "./onItsWay";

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

const watchers = new Set<() => void>();
const read = (key: string) =>
  files<Attached[] | undefined>("readonly", (s) => s.get(key)).then(
    (all) => all ?? [],
    () => [],
  );
// write keeps them where they are there when the app opens again. Where it cannot, they stay in memory.
const write = (key: string, all: Attached[]) =>
  files("readwrite", (s): IDBRequest<unknown> => (all.length ? s.put(all, key) : s.delete(key)) as IDBRequest<unknown>).catch(() => {});

function keep(key: string, all: Attached[]) {
  memory.set(key, all);
  watchers.forEach((w) => w());
  return write(key, all);
}

// Those of before the app closed have ids of their own: the others start again with the page.
let came = 0;
const fromBefore = (all: Attached[]) => all.map((f) => ({ ...f, id: `kept${came++}` }));
export const isFromBefore = (f: Attached) => f.id.startsWith("kept");

async function filesOf(key: string): Promise<Attached[]> {
  if (!memory.has(key)) {
    const kept = fromBefore(await read(key));
    if (!memory.has(key)) memory.set(key, kept);
  }
  return memory.get(key)!;
}

const without = (all: Attached[], gone: Attached[]) => all.filter((f) => !gone.some((g) => g.id === f.id));

export async function addFiles(key: string, added: Attached[]) {
  await filesOf(key);
  await keep(key, [...memory.get(key)!, ...added]);
}

export async function removeFiles(key: string, gone: Attached[]) {
  await filesOf(key);
  await keep(key, without(memory.get(key)!, gone));
}

// sendFiles takes these captures out of their box, and keeps them apart until kamar has them: a box has again those it
// did not take, and those that were on their way when the app closed.
const onTheirWay = "kamar.sendingFiles:";
export async function sendFiles<T>(key: string, sent: Attached[], run: () => Promise<T>): Promise<T> {
  if (!sent.length) return run();
  await filesOf(key);
  const at = leave(onTheirWay, { key });
  memory.set(key, without(memory.get(key)!, sent));
  watchers.forEach((w) => w());
  const apart = write(at, sent).then(() => write(key, memory.get(key)!));
  const took = await run();
  const back = took ? undefined : [...sent, ...memory.get(key)!];
  if (back) memory.set(key, back);
  watchers.forEach((w) => w());
  void apart
    .then(() => back && write(key, memory.get(key)!))
    .then(() => write(at, []))
    .then(() => arrive(at));
  return took;
}
giveBackAll<{ key: string }>(onTheirWay, async ({ key }, at) => {
  const left = await read(at);
  await filesOf(key);
  if (left.length) await keep(key, [...fromBefore(left), ...memory.get(key)!]);
  await write(at, []);
});

// useKeptFiles are the captures in a box, without those on their way.
export function useKeptFiles(key: string): Attached[] {
  const [all, setAll] = useState<Attached[]>([]);
  useEffect(() => {
    let left = false;
    const look = () => void filesOf(key).then((kept) => !left && setAll(kept));
    look();
    watchers.add(look);
    return () => {
      left = true;
      watchers.delete(look);
    };
  }, [key]);
  return all;
}
