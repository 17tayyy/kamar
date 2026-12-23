import { store, stored } from "~/lib/stored";

// What is on its way to kamar waits on this device until kamar has it. If the app closes before, it is given back the
// next time it opens, but not while another tab is still sending it: each page holds a lock of its own from the first
// thing it sends until it closes, and what it left is given back once nobody holds it. A browser has no locks where the
// app comes without HTTPS, and there all of it is given back.
const me = Date.now().toString(36) + Math.random().toString(36).slice(2);
const lockOf = (page: string) => "kamar.page:" + page;
const pageOf = (at: string) => at.slice(at.lastIndexOf(".") + 1);
let holds = false;
let sends = 0;

// leave writes down something that goes to kamar, under a name that starts so, and returns it for arrive.
export function leave(start: string, what: object): string {
  if (!holds) {
    holds = true;
    navigator.locks?.request(lockOf(me), () => new Promise<never>(() => {})).catch(() => {});
  }
  const at = `${start}${Date.now()}.${sends++}.${me}`;
  store(at, JSON.stringify(what));
  return at;
}

export const arrive = (at: string) => store(at, "");

function written(start: string): string[] {
  try {
    // The latest first: what goes before it comes after.
    return Object.keys(localStorage)
      .filter((k) => k.startsWith(start))
      .sort()
      .reverse();
  } catch {
    // A browser that keeps nothing has nothing to give back.
    return [];
  }
}

// giveBackAll hands to back each thing that a page now closed left on its way, and later what other tabs leave when they
// close.
export function giveBackAll<T>(start: string, back: (what: T, at: string) => void | Promise<void>) {
  const waits = new Set<string>();
  const wait = (page: string) => {
    if (waits.has(page)) return;
    waits.add(page);
    const all = async () => {
      waits.delete(page);
      for (const at of written(start).filter((k) => pageOf(k) === page)) {
        const taking = back(JSON.parse(stored(at)) as T, at);
        // Without a wait, all that needs none is back before the app is drawn.
        if (taking) await taking;
        arrive(at);
      }
    };
    if (navigator.locks) void navigator.locks.request(lockOf(page), all);
    else void all();
  };
  new Set(written(start).map(pageOf)).forEach(wait);
  window.addEventListener("storage", (e) => {
    if (navigator.locks && e.newValue && e.key?.startsWith(start)) wait(pageOf(e.key));
  });
}
