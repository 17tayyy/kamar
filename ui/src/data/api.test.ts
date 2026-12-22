import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { api, outlive, startLive } from "./api";

// Streams are the event streams the page opened, which the test closes and speaks through.
class Stream {
  static readonly CLOSED = 2;
  static opened: Stream[] = [];
  readyState = 1;
  onopen?: () => void;
  onerror?: () => void;
  onmessage?: (m: { data: string }) => void;
  constructor() {
    Stream.opened.push(this);
  }
  close() {
    this.readyState = Stream.CLOSED;
  }
}
const open = () => Stream.opened.filter((s) => s.readyState !== Stream.CLOSED).length;
const shown = (persisted: boolean) => window.dispatchEvent(Object.assign(new Event("pageshow"), { persisted }));

beforeEach(() => {
  vi.useFakeTimers();
  vi.stubGlobal("EventSource", Stream);
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

test("a page left keeps no stream open, and has one again when Back brings it", async () => {
  startLive();
  shown(false);
  expect(Stream.opened).toHaveLength(1);

  window.dispatchEvent(new Event("pagehide"));
  expect(open()).toBe(0);
  shown(true);
  expect(open()).toBe(1);

  // One that was lost, and waits to be tried again, is not opened behind the user's back either.
  Stream.opened.at(-1)!.close();
  Stream.opened.at(-1)!.onerror?.();
  window.dispatchEvent(new Event("pagehide"));
  await vi.advanceTimersByTimeAsync(60_000);
  expect(open()).toBe(0);
  expect(Stream.opened).toHaveLength(2);
});

test("what is asked as the page goes away outlives it", async () => {
  const asked = vi.fn(async (_path: string, _init?: RequestInit) => Response.json({}));
  vi.stubGlobal("fetch", asked);
  await outlive(() => Promise.all([api("/tasks/a/delete", {}), api("/tasks/b/delete", {})]));
  await api("/tasks/c/delete", {});
  expect(asked.mock.calls.map((c) => c[1]?.keepalive)).toEqual([true, true, undefined]);
});

test("an answer that fails says its status", async () => {
  vi.stubGlobal("fetch", async () => Response.json({ error: "there is no such conversation" }, { status: 404 }));
  await expect(api("/chats/gone")).rejects.toMatchObject({ status: 404, message: "there is no such conversation" });
});
