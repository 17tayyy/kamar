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

export async function keepFiles(key: string, all: Attached[]) {
  memory.set(key, all);
  try {
    await files("readwrite", (s): IDBRequest<unknown> => (all.length ? s.put(all, key) : s.delete(key)) as IDBRequest<unknown>);
  } catch {
    // They stay in memory.
  }
}

export async function filesOf(key: string): Promise<Attached[]> {
  const had = memory.get(key);
  if (had) return had;
  try {
    const kept = (await files<Attached[] | undefined>("readonly", (s) => s.get(key))) ?? [];
    // The ids start again with the page, and those attached since would have the same.
    return kept.map((f, i) => ({ ...f, id: `kept${i}` }));
  } catch {
    return [];
  }
}
