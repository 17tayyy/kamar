import { useEffect, useState } from "react";
import { ofThisPage, type Attached } from "~/chat/files";
import { store } from "~/lib/stored";
import { arrive, giveBackAll, leave } from "./onItsWay";

// The captures of what the user writes stay on this device until kamar has them, as its text does, in IndexedDB: they do
// not fit where the text goes. A browser without it keeps them until the page closes.
const memory = new Map<string, Attached[]>();

function files<T>(mode: IDBTransactionMode, ask: (s: IDBObjectStore, done: (x: T) => void, failed: (e: unknown) => void) => void): Promise<T> {
  return new Promise((done, failed) => {
    const opening = indexedDB.open("kamar.drafts", 1);
    opening.onupgradeneeded = () => opening.result.createObjectStore("files");
    opening.onerror = () => failed(opening.error);
    opening.onsuccess = () => {
      const db = opening.result;
      const within = db.transaction("files", mode);
      within.oncomplete = within.onabort = () => {
        db.close();
        // Nothing is left to say after it was done.
        failed(within.error);
      };
      ask(within.objectStore("files"), done, failed);
    };
  });
}

const read = (key: string) =>
  files<Attached[]>("readonly", (s, done, failed) => {
    const had = s.get(key);
    had.onsuccess = () => done((had.result as Attached[] | undefined) ?? []);
    had.onerror = () => failed(had.error);
  }).catch((): Attached[] => []);

// rewrite changes what is kept as it is now, which may not be what this page last read: another tab writes there too.
const rewrite = (key: string, to: (all: Attached[]) => Attached[]) =>
  files<Attached[]>("readwrite", (s, done, failed) => {
    const had = s.get(key);
    had.onerror = () => failed(had.error);
    had.onsuccess = () => {
      const now = to((had.result as Attached[] | undefined) ?? []);
      const kept: IDBRequest = now.length ? s.put(now, key) : s.delete(key);
      kept.onsuccess = () => done(now);
      kept.onerror = () => failed(kept.error);
    };
  });

const watchers = new Set<() => void>();
const show = (key: string, all: Attached[]) => {
  memory.set(key, all);
  watchers.forEach((w) => w());
};

async function filesOf(key: string): Promise<Attached[]> {
  if (!memory.has(key)) {
    const kept = await read(key);
    if (!memory.has(key)) memory.set(key, kept);
  }
  return memory.get(key)!;
}

// told has the other tabs read a box again.
const told = "kamar.files:";
const changes = new Map<string, number>();

// change shows a box changed at once and then keeps it so, once first is done. A browser that cannot keep it has it in
// memory.
async function change(key: string, to: (all: Attached[]) => Attached[], first?: Promise<unknown>) {
  const turn = (changes.get(key) ?? 0) + 1;
  changes.set(key, turn);
  show(key, to(await filesOf(key)));
  await first;
  try {
    const now = await rewrite(key, to);
    if (changes.get(key) === turn) show(key, now);
  } catch {
    return;
  }
  store(told + key, "1");
  store(told + key, "");
}

window.addEventListener("storage", (e) => {
  if (!e.newValue || !e.key?.startsWith(told)) return;
  const key = e.key.slice(told.length);
  const turn = changes.get(key);
  // A change of this page on its way reads it again by itself.
  void read(key).then((now) => changes.get(key) === turn && show(key, now));
});

const without = (all: Attached[], gone: Attached[]) => all.filter((f) => !gone.some((g) => g.id === f.id));

export const addFiles = (key: string, added: Attached[]) => change(key, (all) => [...all, ...added]);
export const removeFiles = (key: string, gone: Attached[]) => change(key, (all) => without(all, gone));

// sendFiles takes these captures out of their box, and keeps them apart until kamar has them: a box has again those it
// did not take, and those that were on their way when the app closed.
const onTheirWay = "kamar.sendingFiles:";
const putBack = (key: string, sent: Attached[], first?: Promise<unknown>) => change(key, (all) => [...sent, ...without(all, sent)], first);
export async function sendFiles<T>(key: string, sent: Attached[], run: () => Promise<T>): Promise<T> {
  if (!sent.length) return run();
  const at = leave(onTheirWay, { key });
  const apart = change(
    key,
    (all) => without(all, sent),
    rewrite(at, () => sent).catch(() => {}),
  );
  const took = await run();
  const settled = took ? apart : putBack(key, sent, apart);
  void settled
    .then(() => rewrite(at, () => []))
    .catch(() => {})
    .then(() => arrive(at));
  return took;
}
giveBackAll<{ key: string }>(onTheirWay, async ({ key }, at) => {
  const left = await read(at);
  if (left.length) await putBack(key, left);
  await rewrite(at, () => []).catch(() => {});
});

// isFromBefore says whether another page kept a capture: this one does not know whether kamar took it.
export const isFromBefore = (f: Attached) => !ofThisPage(f);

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
