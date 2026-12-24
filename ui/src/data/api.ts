import { useCallback, useEffect, useRef, useSyncExternalStore } from "react";
import { locale } from "~/i18n";
import { catchUp } from "~/version";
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

const zone = Intl.DateTimeFormat().resolvedOptions().timeZone || "";

// api asks kamar for a path, or sends it a body when there is one.
export async function api<T>(path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = zone ? { "X-Kamar-Zone": zone } : {};
  if (body !== undefined) headers["Content-Type"] = "application/json";
  const res = await fetch("/api" + path, {
    method: body === undefined ? "GET" : "POST",
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
    credentials: "same-origin",
    redirect: "manual",
  });
  // kamar never redirects its API: a redirect is of the login in front of it, which a reload takes the user to.
  if (res.type === "opaqueredirect") {
    location.reload();
    throw new ApiError(401, "signed out");
  }
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new ApiError(res.status, data.error || res.statusText, data);
  return data as T;
}

const live = new Live((path) => api(path));

// Paces, in milliseconds: what moves while the user looks, and what changes a few times a day.
export const often = 2_000;
export const seldom = 20_000;

// useLive is what a path of the API answers, kept up to date.
export function useLive<T>(path: string, pace: number): Loaded<T> {
  const watch = useCallback((changed: () => void) => live.watch(path, pace, changed), [path, pace]);
  return useSyncExternalStore(watch, () => live.get(path)) as Loaded<T>;
}

const nothing: Loaded = {};

// useData is useLive for a path that may not be known yet.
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

let connected = true;
const watchers = new Set<() => void>();

function setConnected(now: boolean) {
  if (connected === now) return;
  connected = now;
  watchers.forEach((w) => w());
}

// useConnected says whether kamar's events reach the page.
export function useConnected(): boolean {
  return useSyncExternalStore(
    (w) => {
      watchers.add(w);
      return () => watchers.delete(w);
    },
    () => connected,
  );
}

let listening = false;

// startLive listens to kamar's events, for the whole page and while the user is on it. A page the browser keeps for
// Back would keep its stream too, and a few of them take all the connections a browser opens to kamar. It listens once,
// however many times it is called.
export function startLive() {
  if (listening) return;
  listening = true;
  let greeted = false;
  let source: EventSource;
  let again: number | undefined;
  document.addEventListener("visibilitychange", () => live.shown());
  const open = () => {
    source = new EventSource("/api/events?lang=" + encodeURIComponent(locale));
    source.onopen = () => setConnected(true);
    source.onerror = () => {
      setConnected(false);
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
