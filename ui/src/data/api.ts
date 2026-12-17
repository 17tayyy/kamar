import { useCallback, useSyncExternalStore } from "react";
import { locale } from "~/i18n";
import { Live, type LiveEvent, type Loaded } from "./live";

export class ApiError extends Error {
  constructor(
    public status: number,
    message: string,
  ) {
    super(message);
  }
}

const zone = Intl.DateTimeFormat().resolvedOptions().timeZone || "";

// api asks kamar for a path, or with a body, has it do something.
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
  if (!res.ok) throw new ApiError(res.status, data.error || res.statusText);
  return data as T;
}

const live = new Live(api);

// Paces, in milliseconds: what moves while the user looks, and what changes a few times a day.
export const often = 2_000;
export const seldom = 20_000;

const unasked: Loaded<never> = {};

// useLive is what a path of the API answers, kept up to date. Nothing is asked for while there is no path.
export function useLive<T>(path: string | null, pace: number): Loaded<T> {
  const watch = useCallback((changed: () => void) => (path === null ? () => {} : live.watch(path, pace, changed)), [path, pace]);
  return useSyncExternalStore(watch, () => (path === null ? unasked : live.get(path))) as Loaded<T>;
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

// startLive listens to kamar's events, for the whole page and while the user is on it. A page the browser keeps for
// Back would keep its stream too, and a few of them take all the connections a browser opens to kamar.
export function startLive() {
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
      // The first hello comes with the lists just asked for; a later one, after events that may have been missed.
      if (e.type === "hello") {
        if (greeted) live.changed(true);
        greeted = true;
      } else live.take(e);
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
