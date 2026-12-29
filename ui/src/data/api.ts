import { useCallback, useEffect, useRef, useSyncExternalStore } from "react";
import { locale, t } from "~/i18n";
import { catchUp, hold, letIn, signIn, whenFreed } from "~/version";
import { Live, type Change, type LiveEvent, type Loaded, type Pending } from "./live";

export class ApiError extends Error {
  constructor(
    public status: number,
    message: string,
    public data: Record<string, unknown> = {},
  ) {
    super(message);
  }
}

let outliving = false;

// outlive has what run asks kamar at once reach it even when the page goes away before the answer.
export function outlive<T>(run: () => T): T {
  outliving = true;
  try {
    return run();
  } finally {
    outliving = false;
  }
}

// signedOut is the status of what the login in front of kamar kept from it, once it ended there: the device is still
// paired with kamar, which did not refuse anything.
export const signedOut = 511;

// atLogin says whether the login in front of kamar answered in its place, and takes the user to it: kamar never
// redirects its API.
export function atLogin(res: Response): boolean {
  if (res.type !== "opaqueredirect") return false;
  setEnded(true);
  signIn();
  // While kamar's events still come, nothing else would find out when it is in again, or the user done writing.
  window.clearTimeout(lookAgain);
  lookAgain = window.setTimeout(look, 5_000);
  return true;
}
let lookAgain: number | undefined;

// flag is a yes or no of the whole page, with the hook that wakes on its changes.
function flag(now: boolean): [set: (to: boolean) => void, use: () => boolean, get: () => boolean, watch: (changed: () => void) => () => void] {
  const watchers = new Set<() => void>();
  const watch = (w: () => void) => {
    watchers.add(w);
    return () => void watchers.delete(w);
  };
  const get = () => now;
  const set = (to: boolean) => {
    if (now === to) return;
    now = to;
    watchers.forEach((w) => w());
  };
  return [set, () => useSyncExternalStore(watch, get), get, watch];
}

// useSignedOut says whether the login in front of kamar ended, until kamar answers again.
const [setEnded, useSignedOut, isSignedOut, watchEnded] = flag(false);
// useConnected says whether kamar's events reach the page.
const [setConnected, useConnected, isConnected, watchConnected] = flag(true);
export { isSignedOut, useConnected, useSignedOut };

// hears says whether what kamar tells surely reaches the page: once the login in front of it ended, its stream may
// still be open and bring nothing.
export const hears = () => isConnected() && !isSignedOut();

// whenHears calls changed each time hears may say something else, until what it returns is called.
export function whenHears(changed: () => void): () => void {
  const stops = [watchConnected(changed), watchEnded(changed)];
  return () => stops.forEach((stop) => stop());
}

// What found out that the login ended may be what the user just sent, which holds the page until it is back.
whenFreed(() => isSignedOut() && signIn());

const zone = Intl.DateTimeFormat().resolvedOptions().timeZone || "";

// api asks kamar for a path, or sends it a body when there is one.
export function api<T>(path: string, body?: unknown): Promise<T> {
  return ask<T>(t("gate.unreachableTitle"), path, body);
}

// ask is api, saying silent when kamar does not answer.
async function ask<T>(silent: string, path: string, body?: unknown): Promise<T> {
  const done = body === undefined ? undefined : hold();
  try {
    return await request<T>(silent, path, body);
  } finally {
    done?.();
  }
}

async function request<T>(silent: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = zone ? { "X-Kamar-Zone": zone } : {};
  if (body !== undefined) headers["Content-Type"] = "application/json";
  const res = await fetch("/api" + path, {
    method: body === undefined ? "GET" : "POST",
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
    credentials: "same-origin",
    redirect: "manual",
    ...(outliving && { keepalive: true }),
  }).catch((e) => {
    // The browser says why in words of its own.
    throw new Error(silent, { cause: e });
  });
  if (atLogin(res)) throw new ApiError(signedOut, t("gate.signedOut"));
  const data = await res.json().catch(() => ({}));
  if (res.ok || data?.error) {
    setEnded(false);
    letIn();
  }
  // Without words of kamar's, what is in front of it answered, or the network did.
  if (!res.ok) throw new ApiError(res.status, data?.error || (res.status >= 500 ? silent : res.statusText || t("gate.failed", { status: res.status })), data ?? {});
  return data as T;
}

// What the page shows is asked for again until kamar answers, and says so; what is asked for once is not.
const live = new Live((path) => ask(t("gate.away"), path));

// Paces, in milliseconds: what moves while the user looks, and what changes a few times a day.
export const often = 2_000;
export const seldom = 20_000;

const nothing: Loaded = {};

// useData is what a path of the API answers, kept up to date; the path may not be known yet.
export function useData<T>(path: string | null, pace = often): Loaded<T> & { reload: () => void } {
  const watch = useCallback((changed: () => void) => (path ? live.watch(path, pace, changed) : () => {}), [path, pace]);
  const loaded = useSyncExternalStore(watch, () => (path ? live.get(path) : nothing)) as Loaded<T>;
  return { ...loaded, reload: changed };
}

// peek is what a path last answered, without asking for it.
export function peek(path: string): Loaded {
  return live.get(path);
}

// answers says whether data is what kamar last answered to a path, and has nothing over it that is still on its way.
export function answers(path: string | null, data: unknown): boolean {
  return !!path && live.answers(path, data);
}

// loaded is what the paths that start so have answered, the last one asked for first.
export const loaded = <T>(page: string) => live.loaded(page) as T[];

// load is what a path answers, asked for once unless the app has it already.
export function load(path: string): Promise<Loaded> {
  const now = live.get(path);
  if (now.data !== undefined) return Promise.resolve(now);
  return new Promise((done) => {
    const stop = live.watch(path, seldom, () => {
      stop();
      done(live.get(path));
    });
  });
}

// watchAll keeps several paths up to date until the function it returns is called.
export function watchAll(paths: string[], pace: number, changed: () => void): () => void {
  const stop = paths.map((p) => live.watch(p, pace, changed));
  return () => stop.forEach((s) => s());
}

// changed asks again for all the page shows, as after the user did something.
export function changed() {
  live.changed(true);
}

// again asks for a path the page shows now, as when the user tries one that failed once more.
export function again(path: string) {
  live.again(path);
}

// apply shows what the user did before kamar takes it.
export function apply(change: Change): Pending {
  return live.apply(change);
}

const listeners = new Set<(e: LiveEvent) => void>();

// useEvents hears kamar's events as they come.
export function useEvents(listener: (e: LiveEvent) => void) {
  const ref = useRef(listener);
  ref.current = listener;
  useEffect(() => {
    const l = (e: LiveEvent) => ref.current(e);
    listeners.add(l);
    return () => void listeners.delete(l);
  }, []);
}

let listening = false;
let looking = false;

// look asks kamar for the least while its events do not reach a page the user has in front, or the login in front of it
// ended: the stream does not say so, and may go on after that. api takes the user to the login.
function look() {
  if (hears() || looking || document.hidden) return;
  looking = true;
  api("/me")
    .catch(() => {})
    .finally(() => (looking = false));
}

// startLive listens to kamar's events, for the whole page and while the user is on it. A page the browser keeps for
// Back would keep its stream too, and a few of them take all the connections a browser opens to kamar. It listens once,
// however many times it is called.
export function startLive() {
  if (listening) return;
  listening = true;
  let greeted = false;
  let source: EventSource;
  let again: number | undefined;
  document.addEventListener("visibilitychange", () => {
    live.shown();
    look();
  });
  const open = () => {
    source = new EventSource("/api/events?lang=" + encodeURIComponent(locale));
    source.onopen = () => {
      setConnected(true);
      setEnded(false);
    };
    source.onerror = () => {
      setConnected(false);
      look();
      if (source.readyState === EventSource.CLOSED) again = window.setTimeout(open, 5_000);
    };
    source.onmessage = (m) => {
      let e: LiveEvent;
      try {
        e = JSON.parse(m.data);
      } catch {
        return;
      }
      // The first hello comes with the lists just asked for; a later one, after events that may have been missed. Each
      // says the version kamar runs, which may be newer than the page's.
      if (e.type === "hello") {
        catchUp((e.data as { version?: string } | undefined)?.version);
        if (greeted) live.changed(true);
        greeted = true;
      } else live.take(e);
      listeners.forEach((l) => l(e));
    };
  };
  open();
  window.addEventListener("pagehide", () => {
    window.clearTimeout(again);
    source.close();
  });
  window.addEventListener("pageshow", (e) => {
    if (e.persisted) open();
  });
}
