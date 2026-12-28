import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { t } from "~/i18n";
import { page } from "~/version";
import { api, load, outlive, signedOut, startLive } from "./api";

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
  vi.stubGlobal("fetch", async () => Response.json({ error: "there is no such task" }, { status: 404 }));
  await expect(api("/tasks/gone")).rejects.toMatchObject({ status: 404, message: "there is no such task" });
});

test("an answer without words says that kamar does not answer, and never nothing", async () => {
  for (const [status, statusText, words] of [
    [502, "", t("gate.unreachableTitle")],
    [502, "Bad Gateway", t("gate.unreachableTitle")],
    [404, "", t("gate.failed", { status: 404 })],
  ] as const) {
    vi.stubGlobal("fetch", async () => new Response("<html>", { status, statusText }));
    await expect(api("/frame")).rejects.toMatchObject({ status, message: words });
  }
  vi.stubGlobal("fetch", async () => Promise.reject(new TypeError("Failed to fetch")));
  await expect(api("/tasks", {})).rejects.toThrow(t("gate.unreachableTitle"));
  // Only what is asked for again until kamar answers says that it comes by itself.
  await expect(api("/settings/found")).rejects.toThrow(t("gate.unreachableTitle"));
  expect((await load("/kept-up-to-date")).error).toBe(t("gate.away"));
});

test("a login in front of kamar that ended goes to it once and is no device without pairing", async () => {
  sessionStorage.clear();
  const reload = vi.spyOn(page, "reload").mockImplementation(() => {});
  vi.stubGlobal("fetch", async () => ({ type: "opaqueredirect", status: 0 }));
  const asks = [api("/me"), api("/frame")];
  for (const asked of asks) await expect(asked).rejects.toMatchObject({ status: signedOut, message: t("gate.signedOut") });
  expect(signedOut).not.toBe(401);
  expect(reload).toHaveBeenCalledTimes(1);
});
